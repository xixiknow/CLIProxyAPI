package smartops

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

type Account struct {
	Expires *time.Time `json:"expires_at,omitempty"`
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	Models  []string   `json:"models"`
	Index   string     `json:"index"`
}

type Question struct {
	Title    string   `json:"title"`
	Prompt   string   `json:"prompt"`
	Criteria []string `json:"criteria"`
	Expected int      `json:"expected,omitempty"`
}

type Spec struct {
	Account string `json:"account_id,omitempty"`
	Group   string `json:"group_id,omitempty"`
	Kind    string `json:"question_kind"`
	Mode    string `json:"prompt_mode,omitempty"`
	Round   string `json:"round_id,omitempty"`
	Model   string `json:"model"`
	Effort  string `json:"reasoning_effort,omitempty"`
	Count   int    `json:"parallel_count"`
	Custom  string `json:"prompt,omitempty"`
}

type Settings struct {
	Enabled bool `json:"enabled"`
	API     bool `json:"api_enabled"`
	Items   int  `json:"max_items_per_group"`
	Days    int  `json:"retention_days"`
}

type Service struct {
	db       *pgxpool.Pool
	cfg      config.SmartOpsConfig
	prices   map[string]config.ModelPriceConfig
	zone     *time.Location
	stop     context.CancelFunc
	wg       sync.WaitGroup
	accounts func() []Account
	infer    func(context.Context, string, string, []byte) (*executor.StreamResult, error)
}

func bound(v, def, hi int) int {
	if v <= 0 {
		return def
	}
	return min(v, hi)
}

func bytesOf(v any) []byte { b, _ := json.Marshal(v); return b }
func digest(v any) string  { return fmt.Sprintf("%x", sha256.Sum256(bytesOf(v))) }
func eligible(a *auth.Auth) string {
	if a == nil || a.Disabled || a.ID == "" || a.Status == auth.StatusDisabled {
		return ""
	}
	if a.Provider == "codex" && a.AuthKind() == auth.AuthKindOAuth {
		if auth.IsCodexUseSIWC(a) {
			return "siwc"
		}
		return "codex"
	}
	if a.AuthKind() == auth.AuthKindAPIKey && strings.TrimRight(a.Attributes["base_url"], "/") == "https://api.openai.com/v1" {
		return "openai"
	}
	return ""
}

func catalog(m *auth.Manager) []Account {
	out := []Account{}
	if m == nil {
		return out
	}
	for _, a := range m.List() {
		kind := eligible(a)
		if kind == "" {
			continue
		}
		name := a.FileName
		if name == "" || kind == "openai" {
			name = kind + " · " + digest(a.ID)[:8]
		}
		models := []string{}
		for _, model := range registry.GetGlobalRegistry().GetModelsForClient(a.ID) {
			if model != nil && model.ID != "" {
				models = append(models, model.ID)
			}
		}
		slices.Sort(models)
		var expires *time.Time
		if kind != "openai" {
			expiry, ok := a.ExpirationTime()
			if kind == "siwc" {
				expiry, ok = a.SIWCExpirationTime()
			}
			if ok && !expiry.IsZero() {
				expires = &expiry
			}
		}
		out = append(out, Account{Expires: expires, ID: a.ID, Name: name, Kind: kind, Models: slices.Compact(models), Index: a.Index})
	}
	slices.SortFunc(out, func(a, b Account) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func New(cfg *config.Config, m *auth.Manager) *Service {
	if cfg == nil || cfg.Home.Enabled || !cfg.SmartOps.Enabled {
		return nil
	}
	s := &Service{cfg: cfg.SmartOps, prices: cfg.ModelPricing, accounts: func() []Account { return catalog(m) }}
	if m != nil {
		s.infer = m.ExecuteDiagnosticStream
	}
	p := &s.cfg.Scheduler
	p.Workers = bound(p.Workers, 4, 32)
	p.PerAccount = bound(p.PerAccount, 2, 8)
	p.DailyCalls = bound(p.DailyCalls, 100, 1000000)
	if p.Timezone == "" {
		p.Timezone = "UTC"
	}
	var err error
	s.zone, err = time.LoadLocation(p.Timezone)
	if err != nil {
		return s
	}
	i := &s.cfg.Intelligence
	i.Samples = bound(i.Samples, 8, 8)
	i.Days = bound(i.Days, 7, 90)
	i.Results = bound(i.Results, 100, 100)
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	s.db, err = database(ctx)
	if err != nil {
		cancel()
		return s
	}
	if m != nil {
		s.start(ctx)
	}
	return s
}

func (s *Service) Close() {
	if s == nil || s.db == nil {
		return
	}
	s.stop()
	s.wg.Wait()
	s.db.Close()
}

func (s *Service) ready(ctx context.Context) bool {
	if s == nil || s.db == nil {
		return false
	}
	var v int
	return s.db.QueryRow(ctx, `SELECT coalesce(max(version),0) FROM ops_schema_migrations`).Scan(&v) == nil && v == len(migrations)
}

func (s *Service) settings(ctx context.Context) (Settings, error) {
	c := s.cfg.Showcase
	v := Settings{c.Enabled, c.API, bound(c.Items, 20, 100), bound(c.Days, 7, 90)}
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT coalesce((SELECT value FROM ops_settings WHERE name='showcase'),'{}')`).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &v)
	}
	return v, err
}
