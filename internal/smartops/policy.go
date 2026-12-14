package smartops

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

// Policy controls diagnostic group selection only. It never edits gateway credentials.
type Policy struct {
	Revision     int        `json:"revision"`
	Applied      bool       `json:"applied"`
	Stopped      bool       `json:"stopped"`
	Priority     bool       `json:"priority"`
	Models       []string   `json:"models"`
	Paused       []string   `json:"paused"`
	MinSamples   int        `json:"min_samples"`
	QualityFloor int        `json:"quality_floor"`
	TargetTTFT   int        `json:"target_ttft_ms"`
	TargetTPS    int        `json:"target_tps"`
	Weights      []int      `json:"weights"`
	Updated      *time.Time `json:"updated_at"`
}

type Observation struct {
	Account   string   `json:"account_id"`
	Calls     int      `json:"calls"`
	Judged    int      `json:"judged"`
	Quality   *float64 `json:"quality"`
	First     *float64 `json:"ttft_ms"`
	TPS       *float64 `json:"tps"`
	ErrorRate *float64 `json:"error_rate"`
	Score     *float64 `json:"score"`
	Reason    string   `json:"reason"`
}

func defaults() Policy {
	return Policy{Models: []string{}, Paused: []string{}, MinSamples: 3, QualityFloor: 0, TargetTTFT: 1500, TargetTPS: 30, Weights: []int{40, 25, 20, 15}}
}

func (p Policy) valid() bool {
	if len(p.Weights) != 4 || p.MinSamples < 1 || p.MinSamples > 100 || p.QualityFloor < 0 || p.QualityFloor > 100 || p.TargetTTFT < 1 || p.TargetTTFT > 60000 || p.TargetTPS < 1 || p.TargetTPS > 10000 || len(p.Models) > 500 || len(p.Paused) > 1000 {
		return false
	}
	sum := 0
	for _, n := range p.Weights {
		if n < 0 || n > 100 {
			return false
		}
		sum += n
	}
	return sum == 100 && p.Weights[3] < 100
}

func readPolicy(ctx context.Context, tx pgx.Tx, id string) ([]Policy, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT value FROM ops_settings WHERE name=$1`, "policy:"+id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return []Policy{defaults()}, nil
	}
	if err != nil {
		return nil, err
	}
	var h []Policy
	if err := json.Unmarshal(raw, &h); err != nil || len(h) == 0 || !h[0].valid() {
		return nil, unavailableDB
	}
	return h, nil
}

func (o *Observation) evaluate(p Policy) {
	// Unknown measurements, including unverified revenue, do not count as zero.
	sum, weight := 0.0, 0.0
	add := func(i int, x float64) { w := float64(p.Weights[i]); sum += x * w; weight += w }
	if o.Quality != nil {
		add(0, *o.Quality)
	}
	if o.First != nil {
		add(1, 1/(1+*o.First/float64(p.TargetTTFT)))
	}
	if o.TPS != nil {
		add(2, *o.TPS/(*o.TPS+float64(p.TargetTPS)))
	}
	if weight > 0 {
		score := 100 * sum / weight
		if o.ErrorRate != nil {
			score *= 1 - *o.ErrorRate
		}
		score = math.Round(score*100) / 100
		o.Score = &score
	}
	switch {
	case p.Stopped:
		o.Reason = "stopped"
	case slices.Contains(p.Paused, o.Account):
		o.Reason = "paused"
	case o.Judged >= p.MinSamples && o.Quality != nil && *o.Quality*100 < float64(p.QualityFloor):
		o.Reason = "quality"
	}
}

func observations(ctx context.Context, tx pgx.Tx, group string, p Policy) ([]Observation, error) {
	rows, err := tx.Query(ctx, `WITH sampled AS (
 SELECT a.account_id, count(*) AS judged,avg((a.result->>'outcome'='pass')::int)::float8 quality FROM ops_test_samples a JOIN ops_test_runs r ON r.id=a.run_id
 WHERE r.created_at>=now()-interval '7 days' AND a.state='succeeded' AND r.spec->>'question_kind' IN ('candy','ciallo') AND a.result->>'outcome' IN ('pass','unmatched','incorrect') GROUP BY a.account_id
 ), calls AS (
 SELECT account_id,count(*) n,avg((metrics->>'ttft_ms')::float8) FILTER (WHERE outcome='ok') first_ms,
 avg((metrics->>'output_tokens')::float8*1000/nullif((metrics->>'duration_ms')::float8-(metrics->>'ttft_ms')::float8,0)) FILTER (WHERE outcome='ok' AND (metrics->>'output_tokens')::int>0) tps,
 avg(((metrics->>'http_status')::int>=400)::int)::float8 failure FROM ops_test_attempts WHERE created_at>=now()-interval '7 days' GROUP BY account_id
 ) SELECT m.account_id,coalesce(c.n,0),coalesce(s.judged,0),s.quality,c.first_ms,c.tps,c.failure FROM ops_group_members m LEFT JOIN sampled s ON m.account_id=s.account_id LEFT JOIN calls c ON c.account_id=m.account_id WHERE m.group_id=$1 ORDER BY m.account_id`, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Observation{}
	for rows.Next() {
		var o Observation
		if err := rows.Scan(&o.Account, &o.Calls, &o.Judged, &o.Quality, &o.First, &o.TPS, &o.ErrorRate); err != nil {
			return nil, err
		}
		o.evaluate(p)
		out = append(out, o)
	}
	return out, rows.Err()
}

func rankGroup(ctx context.Context, tx pgx.Tx, spec Spec, ids []string) ([]string, error) {
	if spec.Group == "" {
		return ids, nil
	}
	history, err := readPolicy(ctx, tx, spec.Group)
	if err != nil {
		return nil, err
	}
	p := history[0]
	if p.Stopped {
		return nil, nil
	}
	if !p.Applied {
		return ids, nil
	}
	if len(p.Models) > 0 && !slices.Contains(p.Models, spec.Model) {
		return nil, nil
	}
	data, err := observations(ctx, tx, spec.Group, p)
	if err != nil {
		return nil, err
	}
	scores := map[string]float64{}
	for _, o := range data {
		if o.Reason != "" {
			continue
		}
		scores[o.Account] = -1
		if o.Score != nil {
			scores[o.Account] = *o.Score
		}
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { _, ok := scores[id]; return !ok })
	if p.Priority {
		slices.SortStableFunc(ids, func(a, b string) int {
			if scores[a] > scores[b] {
				return -1
			}
			if scores[a] < scores[b] {
				return 1
			}
			return 0
		})
	}
	return ids, nil
}

func (s *Service) policy(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	id := c.Param("id")
	var members []string
	if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT account_id FROM ops_group_members WHERE group_id=g.id) FROM ops_groups g WHERE g.id=$1 FOR UPDATE`, id).Scan(&members); err != nil {
		return nil, err
	}
	history, err := readPolicy(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	p := history[0]
	if c.Request.Method != "GET" {
		var v struct {
			Policy
			Confirm  bool `json:"confirm"`
			Rollback *int `json:"rollback_revision"`
		}
		if body(c, &v) != nil {
			return nil, invalid
		}
		if v.Revision != p.Revision {
			return nil, conflict
		}
		if v.Rollback != nil {
			index := slices.IndexFunc(history, func(x Policy) bool { return x.Revision == *v.Rollback })
			if index < 0 {
				return nil, invalid
			}
			v.Policy = history[index]
		}
		if !v.valid() {
			return nil, invalid
		}
		for _, a := range v.Paused {
			if !slices.Contains(members, a) {
				return nil, invalid
			}
		}
		for _, m := range v.Models {
			if strings.TrimSpace(m) == "" || len(m) > 512 {
				return nil, invalid
			}
		}
		if c.Request.Method == "PUT" {
			if (p.Applied || v.Applied || v.Stopped != p.Stopped || v.Rollback != nil) && !v.Confirm {
				return nil, denied
			}
			v.Revision = p.Revision + 1
			now := time.Now().UTC()
			v.Updated = &now
			history = append([]Policy{v.Policy}, history[:min(len(history), 19)]...)
			if _, err := tx.Exec(ctx, `INSERT INTO ops_settings(name,value) VALUES($1,$2) ON CONFLICT(name) DO UPDATE SET value=excluded.value`, "policy:"+id, bytesOf(history)); err != nil {
				return nil, err
			}
			if err := audit(ctx, tx, "group.policy", id); err != nil {
				return nil, err
			}
		}
		p = v.Policy
	}
	stats, err := observations(ctx, tx, id, p)
	return gin.H{"policy": p, "history": history, "observations": stats}, err
}
