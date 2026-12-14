package smartops

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/jackc/pgx/v5"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/smartops/modeltrace"
	log "github.com/sirupsen/logrus"
)

type job struct {
	id, run, account string
	spec             Spec
	qs               []Question
}

func (s *Service) start(ctx context.Context) {
	workers := s.cfg.Scheduler.Workers
	if !s.cfg.Intelligence.Enabled {
		workers = 0
	}
	for range workers {
		s.wg.Go(func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !s.ready(ctx) {
						continue
					}
					j, err := s.claim(ctx)
					if err == nil {
						s.process(ctx, j)
					} else if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
						log.Warn("Smart Ops could not claim a sample")
					}
				}
			}
		})
	}
	s.wg.Go(func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		var next time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if !s.ready(ctx) {
					continue
				}
				if now.After(next) {
					if err := s.cleanup(ctx); err != nil {
						log.Warn("Smart Ops retention pass failed")
					}
					next = now.Add(time.Minute)
				}
				if workers > 0 && s.cfg.Scheduler.Enabled {
					for range 32 {
						if err := s.tickPlan(ctx); err != nil {
							if !errors.Is(err, pgx.ErrNoRows) {
								log.Warn("Smart Ops plan check failed")
							}
							break
						}
					}
				}
			}
		}
	})
}

func (s *Service) choose(ctx context.Context, tx pgx.Tx, p Spec, exclude []string) (string, error) {
	ids, err := s.candidates(ctx, tx, p)
	if err != nil {
		return "", err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(exclude, id) })
	if len(ids) == 0 {
		return "", nil
	}
	// The transaction-level claim lock serializes capacity checks across instances.
	priority := false
	if p.Group != "" {
		h, err := readPolicy(ctx, tx, p.Group)
		if err != nil {
			return "", err
		}
		priority = h[0].Applied && h[0].Priority
	}
	var best string
	err = tx.QueryRow(ctx, `SELECT c.id FROM unnest($1::text[]) WITH ORDINALITY AS c(id,ord)
 LEFT JOIN ops_test_samples a ON a.account_id=c.id AND a.state='running'
 GROUP BY c.id,c.ord HAVING count(a.id)<$2 ORDER BY CASE WHEN $3 THEN 0 ELSE count(a.id) END,c.ord LIMIT 1`, ids, s.cfg.Scheduler.PerAccount, priority).Scan(&best)
	return best, err
}

func (s *Service) claim(ctx context.Context) (j job, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(45310462)`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT a.id,a.run_id,r.spec,r.question FROM ops_test_samples a JOIN ops_test_runs r ON r.id=a.run_id WHERE a.state='queued' AND r.state IN ('queued','running') AND ($1 OR r.scheduled_at IS NULL) ORDER BY r.created_at,a.ordinal LIMIT 64 FOR UPDATE OF r SKIP LOCKED`, s.cfg.Scheduler.Enabled)
		if err != nil {
			return err
		}
		jobs := []job{}
		for rows.Next() {
			var cur job
			var p, q []byte
			if err := rows.Scan(&cur.id, &cur.run, &p, &q); err != nil {
				rows.Close()
				return err
			}
			if json.Unmarshal(p, &cur.spec) != nil || json.Unmarshal(q, &cur.qs) != nil {
				rows.Close()
				return invalid
			}
			jobs = append(jobs, cur)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, cur := range jobs {
			id, err := s.choose(ctx, tx, cur.spec, nil)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			j = cur
			j.account = id
			if _, err := tx.Exec(ctx, `UPDATE ops_test_samples SET state='running',account_id=$2,lease=now()+interval '2 minutes' WHERE id=$1`, j.id, id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE ops_test_runs SET state='running' WHERE id=$1 AND state='queued'`, j.run)
			return err
		}
		return pgx.ErrNoRows
	})
	return
}

func (s *Service) reserve(ctx context.Context, j job) (id string, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT true FROM ops_test_samples WHERE id=$1 AND state='running' AND lease>now() FOR UPDATE`, j.id).Scan(&ok); err != nil {
			return err
		}
		if j.spec.Group != "" {
			ids, err := s.candidates(ctx, tx, j.spec)
			if err != nil {
				return err
			}
			if !slices.Contains(ids, j.account) {
				return unavailable
			}
		}
		if err := reserveScopes(ctx, tx, j); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO ops_daily_costs(day,calls) VALUES(current_date,1) ON CONFLICT(day) DO UPDATE SET calls=ops_daily_costs.calls+1 WHERE ops_daily_costs.calls<$1`, s.cfg.Scheduler.DailyCalls)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return budget
		}
		return tx.QueryRow(ctx, `INSERT INTO ops_test_attempts(sample_id,account_id) VALUES($1,$2) RETURNING id`, j.id, j.account).Scan(&id)
	})
	return
}

func (s *Service) record(ctx context.Context, id string, m Metrics) error {
	_, err := s.db.Exec(ctx, `WITH done AS (UPDATE ops_test_attempts SET outcome=$2,metrics=$3,cost_usd=$4 WHERE id=$1 AND metrics IS NULL RETURNING created_at::date AS day,cost_usd,sample_id), scoped AS (
        UPDATE ops_scoped_costs c SET known_calls=c.known_calls+1,cost_usd=c.cost_usd+done.cost_usd
        FROM done JOIN ops_test_samples a ON a.id=done.sample_id JOIN ops_test_runs r ON r.id=a.run_id
        WHERE c.day=done.day AND done.cost_usd IS NOT NULL AND ((c.scope='plan' AND c.target=r.plan_id) OR (c.scope='group' AND c.target=(r.spec->>'group_id')::uuid))
    ) UPDATE ops_daily_costs d SET known_calls=d.known_calls+1,cost_usd=d.cost_usd+done.cost_usd FROM done WHERE d.day=done.day AND done.cost_usd IS NOT NULL`, id, m.Outcome, bytesOf(m), m.Cost)
	return err
}

func (s *Service) process(parent context.Context, j job) {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() {
		defer close(done)
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tag, err := s.db.Exec(ctx, `UPDATE ops_test_samples SET lease=now()+interval '2 minutes' WHERE id=$1 AND state='running' AND lease>now()`, j.id)
				if err != nil || tag.RowsAffected() != 1 {
					cancel()
					return
				}
			}
		}
	}()
	r, state := s.assess(ctx, j)
	if parent.Err() != nil {
		return
	}
	if err := s.finish(parent, j, r, state); err != nil {
		log.WithField("sample", j.id).Warn("Smart Ops could not finalize sample")
	}
}

func (s *Service) assess(ctx context.Context, j job) (Result, string) {
	if j.account == "" {
		return Result{Outcome: "unavailable"}, "failed"
	}
	tried := []string{j.account}
	outputs := []modeltrace.Output{}
	for _, q := range j.qs {
		for {
			id, err := s.reserve(ctx, j)
			if err != nil {
				if errors.Is(err, unavailable) {
					return Result{Outcome: "unavailable"}, "failed"
				}
				if errors.Is(err, budget) {
					return Result{Outcome: "daily_limit"}, "failed"
				}
				return Result{Outcome: "interrupted"}, "interrupted"
			}
			text, m := s.call(ctx, j.account, j.spec, q)
			if err := s.record(ctx, id, m); err != nil {
				return Result{Outcome: "interrupted"}, "interrupted"
			}
			if m.Outcome == "transient" && j.spec.Group != "" && len(tried) < 3 && len(outputs) == 0 {
				err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(45310462)`); err != nil {
						return err
					}
					next, err := s.choose(ctx, tx, j.spec, tried)
					if err != nil {
						return err
					}
					if next == "" {
						return pgx.ErrNoRows
					}
					j.account = next
					_, err = tx.Exec(ctx, `UPDATE ops_test_samples SET account_id=$2 WHERE id=$1 AND state='running'`, j.id, next)
					return err
				})
				if err == nil {
					tried = append(tried, j.account)
					continue
				}
			}
			if m.Outcome != "ok" {
				if len(outputs) > 0 {
					if analysis, err := modeltrace.Analyze(outputs); err == nil {
						return Result{Outcome: "insufficient", Analysis: analysis}, "partial"
					}
				}
				return Result{Outcome: m.Outcome}, "failed"
			}
			if j.spec.Kind != "modeltrace" {
				r := evaluate(j.spec.Kind, text)
				if r.Outcome == "invalid_artwork" {
					return r, "failed"
				}
				return r, "succeeded"
			}
			outputs = append(outputs, modeltrace.Output{Text: text, ExpectedCount: q.Expected})
			break
		}
	}
	analysis, err := modeltrace.Analyze(outputs)
	if err != nil {
		return Result{Outcome: "insufficient"}, "failed"
	}
	if analysis.UsedOutputs < 3 {
		return Result{Outcome: "insufficient", Analysis: analysis}, "partial"
	}
	return Result{Outcome: "ranked", Analysis: analysis}, "succeeded"
}

const aggregate = `UPDATE ops_test_runs r SET state=CASE WHEN a.success=a.n THEN 'succeeded' WHEN a.success+a.partial>0 THEN 'partial' WHEN a.interrupted>0 THEN 'interrupted' ELSE 'failed' END,finished_at=now() FROM (SELECT run_id,count(*) n,count(*) FILTER (WHERE state='succeeded') AS success,count(*) FILTER (WHERE state='partial') AS partial,count(*) FILTER (WHERE state='interrupted') AS interrupted FROM ops_test_samples WHERE run_id=$1 GROUP BY run_id HAVING bool_and(state NOT IN ('running','queued'))) a WHERE r.id=a.run_id AND r.state IN ('queued','running')`

func (s *Service) finish(ctx context.Context, j job, r Result, state string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT id FROM ops_test_runs WHERE id=$1 FOR UPDATE`, j.run); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE ops_test_samples SET state=$2,result=$3,lease=NULL WHERE id=$1 AND state='running' AND lease>now()`, j.id, state, bytesOf(r))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if j.spec.Group != "" && r.Outcome == "review" && len(j.qs) > 0 {
			var enabled bool
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT (value->>'enabled')::boolean FROM ops_settings WHERE name='showcase'),$1)`, s.cfg.Showcase.Enabled).Scan(&enabled); err != nil {
				return err
			}
			if enabled {
				if _, err := tx.Exec(ctx, `INSERT INTO ops_showcase_items(group_id,title,model,artwork) SELECT id,$2,$3,$4 FROM ops_groups WHERE id=$1`, j.spec.Group, j.qs[0].Title, j.spec.Model, r.Text); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(ctx, aggregate, j.run)
		return err
	})
}

func (s *Service) cleanup(ctx context.Context) error {
	v, err := s.settings(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH expired AS (SELECT r.id FROM ops_test_runs r WHERE EXISTS (SELECT 1 FROM ops_test_samples a WHERE a.run_id=r.id AND a.state='running' AND a.lease<=now()) FOR UPDATE SKIP LOCKED)
 UPDATE ops_test_samples a SET state='interrupted',lease=NULL FROM expired WHERE a.run_id=expired.id AND a.state='running' AND a.lease<=now() RETURNING run_id`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.Exec(ctx, aggregate, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ops_test_runs WHERE id IN (SELECT id FROM (SELECT id,created_at,row_number() OVER (PARTITION BY coalesce(spec->>'account_id',spec->>'group_id') ORDER BY created_at DESC) n FROM ops_test_runs WHERE finished_at IS NOT NULL) ranked WHERE n>$1 OR created_at<now()-make_interval(days=>$2))`, s.cfg.Intelligence.Results, s.cfg.Intelligence.Days); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ops_showcase_items WHERE id IN (SELECT id FROM (SELECT id,created_at,row_number() OVER (PARTITION BY group_id ORDER BY created_at DESC,id) n FROM ops_showcase_items) ranked WHERE n>$1 OR ($2>0 AND created_at<now()-make_interval(days=>$2)))`, v.Items, v.Days); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM ops_question_rounds WHERE created_at<now()-interval '24 hours'; DELETE FROM ops_audit_events WHERE created_at<now()-interval '90 days'`)
		return err
	})
}
