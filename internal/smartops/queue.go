package smartops

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/smartops/modeltrace"
)

var invalid = errors.New("invalid_request")
var conflict = errors.New("conflict")
var denied = errors.New("confirmation_required")
var budget = errors.New("daily_limit")
var unavailable = errors.New("disabled")

func validID(id string) bool { return len(id) == 36 && uuid.Validate(id) == nil }
func (s *Service) candidates(ctx context.Context, tx pgx.Tx, p Spec) ([]string, error) {
	var members []string
	if p.Group != "" {
		if !validID(p.Group) {
			return nil, invalid
		}
		if err := tx.QueryRow(ctx, `SELECT array_agg(account_id) FROM ops_group_members WHERE group_id=$1`, p.Group).Scan(&members); err != nil {
			return nil, err
		}
	} else {
		members = []string{p.Account}
	}
	allowed := make(map[string]bool, len(members))
	for _, id := range members {
		allowed[id] = true
	}
	ids := []string{}
	for _, a := range s.accounts() {
		if allowed[a.ID] && slices.Contains(a.Models, p.Model) {
			ids = append(ids, a.ID)
		}
	}
	return rankGroup(ctx, tx, p, ids)
}

func (s *Service) validate(ctx context.Context, tx pgx.Tx, p Spec) error {
	if !s.cfg.Intelligence.Enabled || s.infer == nil {
		return unavailable
	}
	if (p.Account == "") == (p.Group == "") || p.Count < 1 || p.Count > s.cfg.Intelligence.Samples || !slices.Contains([]string{"", "low", "medium", "high", "xhigh", "minimal", "none"}, p.Effort) || !slices.Contains([]string{"pelican", "candy", "ciallo", "health", "modeltrace"}, p.Kind) {
		return invalid
	}
	if p.Kind == "pelican" {
		if !slices.Contains([]string{"", "fixed", "random", "custom"}, p.Mode) || p.Mode == "custom" && (strings.TrimSpace(p.Custom) == "" || len(p.Custom) > 32000) || p.Mode != "custom" && p.Custom != "" || p.Round != "" && p.Mode != "random" {
			return invalid
		}
	} else if p.Custom != "" || p.Round != "" || p.Mode != "" {
		return invalid
	}
	ids, err := s.candidates(ctx, tx, p)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return invalid
	}
	return nil
}

func draw(ctx context.Context, tx pgx.Tx, slot any) (string, Question, error) {
	var id string
	var raw []byte
	var q Question
	err := tx.QueryRow(ctx, `INSERT INTO ops_question_rounds(slot,question) SELECT $1,questions->floor(random()*jsonb_array_length(questions))::int FROM ops_question_banks WHERE id=1 ON CONFLICT(slot) DO UPDATE SET slot=excluded.slot RETURNING id,question`, slot).Scan(&id, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &q)
	}
	return id, q, err
}

func questions(ctx context.Context, tx pgx.Tx, p Spec, at *time.Time) ([]Question, error) {
	q := Question{Title: p.Kind}
	switch p.Kind {
	case "pelican":
		switch p.Mode {
		case "custom":
			q.Prompt = p.Custom
		case "random":
			if at != nil {
				_, q2, err := draw(ctx, tx, at.UTC().Format(time.RFC3339))
				return []Question{q2}, err
			}
			if !validID(p.Round) {
				return nil, invalid
			}
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT question FROM ops_question_rounds WHERE id=$1 AND created_at>now()-interval '24 hours'`, p.Round).Scan(&raw); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(raw, &q); err != nil {
				return nil, err
			}
		default:
			q.Prompt = "Draw a pelican riding a bicycle."
		}
	case "candy":
		q.Prompt = candyPrompt
	case "ciallo":
		q.Prompt = "ciallo"
	case "health":
		q.Prompt = "Reply with OK."
	case "modeltrace":
		cs, err := modeltrace.Challenges()
		if err != nil {
			return nil, err
		}
		out := []Question{}
		for _, c := range cs {
			out = append(out, Question{Title: c.ID, Prompt: c.Prompt, Expected: c.ExpectedCount})
		}
		return out, nil
	default:
		return nil, invalid
	}
	return []Question{q}, nil
}

func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, p Spec, key, plan string, at *time.Time) (string, error) {
	if key == "" || len(key) > 256 {
		return "", invalid
	}
	finger := digest([]any{p, plan, at})
	key = digest(key)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key); err != nil {
		return "", err
	}
	var id, prev string
	err := tx.QueryRow(ctx, `SELECT id,fingerprint FROM ops_test_runs WHERE idem=$1`, key).Scan(&id, &prev)
	if err == nil {
		if prev != finger {
			return "", conflict
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if plan != "" {
		// Callers hold the plan row lock through admission and insertion.
		var active, exhausted bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM ops_test_runs WHERE plan_id=p.id AND finished_at IS NULL),
            coalesce((SELECT calls FROM ops_scoped_costs WHERE scope='plan' AND target=p.id AND day=current_date),0)>=p.daily_limit
            FROM ops_test_plans p WHERE p.id=$1`, plan).Scan(&active, &exhausted); err != nil {
			return "", err
		}
		if active {
			return "", conflict
		}
		if exhausted {
			return "", budget
		}
	}
	if p.Group != "" && validID(p.Group) {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT true FROM ops_groups WHERE id=$1 FOR KEY SHARE`, p.Group).Scan(&exists); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", invalid
			}
			return "", err
		}
	}
	if err := s.validate(ctx, tx, p); err != nil {
		return "", err
	}
	if plan != "" && at == nil && p.Mode == "random" {
		p.Round, _, err = draw(ctx, tx, nil)
		if err != nil {
			return "", err
		}
	}
	qs, err := questions(ctx, tx, p, at)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `INSERT INTO ops_test_runs(idem,fingerprint,spec,question,plan_id,scheduled_at) VALUES($1,$2,$3,$4,nullif($5,'')::uuid,$6) RETURNING id`, key, finger, bytesOf(p), bytesOf(qs), plan, at).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ops_test_samples(run_id,ordinal) SELECT $1,generate_series(1,$2::int)`, id, p.Count)
	if err != nil {
		return "", err
	}
	return id, audit(ctx, tx, "run.create", id)
}

func audit(ctx context.Context, tx pgx.Tx, event, id string) error {
	_, err := tx.Exec(ctx, `INSERT INTO ops_audit_events(event,object_id) VALUES($1,$2)`, event, id)
	return err
}

func schedule(expr string) (cron.Schedule, error) {
	if len(strings.Fields(expr)) != 5 || strings.Contains(expr, "=") || strings.Contains(expr, "@") {
		return nil, invalid
	}
	v, err := cron.ParseStandard(expr)
	if err != nil {
		return nil, invalid
	}
	return v, nil
}

func (s *Service) tickPlan(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id, expr string
		var raw []byte
		var at time.Time
		if err := tx.QueryRow(ctx, `SELECT id,spec,cron,next_at FROM ops_test_plans WHERE enabled AND next_at<=now() ORDER BY next_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &raw, &expr, &at); err != nil {
			return err
		}
		var p Spec
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		sc, err := schedule(expr)
		if err != nil {
			return err
		}
		_, err = s.enqueue(ctx, tx, p, fmt.Sprintf("plan:%s:%d", id, at.Unix()), id, &at)
		if errors.Is(err, invalid) || errors.Is(err, conflict) || errors.Is(err, budget) {
			if err := audit(ctx, tx, "plan.skipped", id); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE ops_test_plans SET next_at=$2 WHERE id=$1`, id, sc.Next(time.Now().In(s.zone)))
		return err
	})
}
