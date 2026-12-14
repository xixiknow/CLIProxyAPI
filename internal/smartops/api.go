package smartops

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func failure(c *gin.Context, err error) {
	status, code := 503, "smart_ops_unavailable"
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, invalid), errors.Is(err, denied):
		status, code = 400, err.Error()
	case errors.Is(err, pgx.ErrNoRows):
		status, code = 404, "not_found"
	case errors.Is(err, conflict), errors.As(err, &dbErr) && (dbErr.Code == "23505" || dbErr.Code == "23503"):
		status, code = 409, "conflict"
	case errors.Is(err, budget):
		status, code = 429, budget.Error()
	case errors.Is(err, unavailable):
		status, code = 403, "disabled"
	}
	c.AbortWithStatusJSON(status, gin.H{"error": code, "code": code})
}

func body(c *gin.Context, v any) error {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 5<<20))
	if err != nil || json.Unmarshal(raw, v) != nil {
		return invalid
	}
	return nil
}

func page(c *gin.Context) (int, int) {
	p, _ := strconv.Atoi(c.Query("page"))
	n, _ := strconv.Atoi(c.Query("limit"))
	n = bound(n, 20, 100)
	return n, (bound(p, 1, 1000000) - 1) * n
}

func respond(c *gin.Context, row pgx.Row) {
	var b []byte
	if err := row.Scan(&b); err != nil {
		failure(c, err)
		return
	}
	c.Data(200, "application/json; charset=utf-8", b)
}

func (s *Service) list(c *gin.Context, query string, args ...any) {
	n, off := page(c)
	respond(c, s.db.QueryRow(c.Request.Context(), `SELECT jsonb_build_object('items',coalesce(jsonb_agg(t),'[]')) FROM (`+query+` LIMIT $1 OFFSET $2) t`, append([]any{n, off}, args...)...))
}

type action func(context.Context, pgx.Tx, *gin.Context) (any, error)

func (s *Service) write(fn action) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		var out any
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { var err error; out, err = fn(ctx, tx, c); return err })
		if err != nil {
			failure(c, err)
			return
		}
		status := 200
		if strings.HasSuffix(c.FullPath(), "/runs") || strings.HasSuffix(c.FullPath(), "/run") {
			status = 202
		}
		c.JSON(status, out)
	}
}

func (s *Service) Register(v8 *gin.RouterGroup) {
	g := v8.Group("/smart-ops")
	g.GET("/capabilities", func(c *gin.Context) {
		ready := s.ready(c.Request.Context())
		v := gin.H{"enabled": s != nil, "ready": ready}
		if ready {
			v["intelligence"] = s.cfg.Intelligence.Enabled && s.infer != nil
			v["scheduler"] = s.cfg.Scheduler.Enabled
			v["max_samples"] = s.cfg.Intelligence.Samples
			v["daily_limit"] = s.cfg.Scheduler.DailyCalls
			v["timezone"] = s.zone.String()
		}
		c.JSON(200, v)
	})
	g.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if !s.ready(c.Request.Context()) {
			failure(c, unavailableDB)
			return
		}
		if id := c.Param("id"); id != "" && !strings.Contains(c.FullPath(), "/accounts/") && !validID(id) {
			failure(c, invalid)
			return
		}
		c.Next()
	})
	g.GET("/accounts", func(c *gin.Context) { c.JSON(200, gin.H{"items": s.accounts()}) })
	g.GET("/accounts/:id/models", func(c *gin.Context) {
		for _, a := range s.accounts() {
			if a.ID == c.Param("id") {
				c.JSON(200, gin.H{"items": a.Models})
				return
			}
		}
		failure(c, pgx.ErrNoRows)
	})
	g.GET("/groups", func(c *gin.Context) {
		s.list(c, `SELECT g.id,g.name,g.public_name,(SELECT count(*) FROM ops_test_plans p WHERE p.group_id=g.id) plans,(SELECT count(*) FROM ops_showcase_items i WHERE i.group_id=g.id) artworks,array_agg(m.account_id ORDER BY m.account_id) members FROM ops_groups g JOIN ops_group_members m ON m.group_id=g.id GROUP BY g.id ORDER BY g.name`)
	})
	g.POST("/groups", s.write(s.saveGroup))
	g.GET("/groups/:id/policy", s.write(s.policy))
	g.POST("/groups/:id/policy/preview", s.write(s.policy))
	g.PUT("/groups/:id/policy", s.write(s.policy))
	g.PUT("/groups/:id", s.write(s.saveGroup))
	g.DELETE("/groups/:id", s.write(remove("ops_groups", "")))
	g.POST("/iq-tests/prepare", s.write(func(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
		id, q, err := draw(ctx, tx, nil)
		return gin.H{"round_id": id, "question": q}, err
	}))
	g.POST("/iq-tests/runs", s.write(s.run))
	g.GET("/iq-tests/runs/:id", s.detail)
	g.POST("/iq-tests/runs/:id/cancel", s.write(cancelRun))
	for _, path := range []string{"/iq-tests/results", "/pelican/results"} {
		g.GET(path, s.results)
		g.GET(path+"/:id", s.detail)
	}
	g.DELETE("/iq-tests/results/:id", s.write(remove("ops_test_runs", " AND finished_at IS NOT NULL")))
	g.GET("/pelican/question-bank", func(c *gin.Context) {
		respond(c, s.db.QueryRow(c.Request.Context(), `SELECT to_jsonb(b)-'id' FROM ops_question_banks b WHERE id=1`))
	})
	g.PUT("/pelican/question-bank", s.write(bank))
	g.GET("/pelican/plans", func(c *gin.Context) {
		s.list(c, `SELECT p.*, coalesce(d.calls,0) AS calls_today FROM ops_test_plans p LEFT JOIN ops_scoped_costs d ON d.scope='plan' AND d.target=p.id AND d.day=current_date ORDER BY p.created_at DESC,p.id`)
	})
	g.POST("/pelican/plans/preview", s.previewPlan)
	g.POST("/pelican/plans/:id/pause", s.write(pausePlan))
	g.POST("/pelican/plans", s.write(s.savePlan))
	g.PUT("/pelican/plans/:id", s.write(s.savePlan))
	g.DELETE("/pelican/plans/:id", s.write(remove("ops_test_plans", "")))
	g.POST("/pelican/plans/:id/run", s.write(s.run))
	g.GET("/pelican/costs", s.costs)
	g.GET("/pelican/showcase/settings", func(c *gin.Context) {
		v, err := s.settings(c.Request.Context())
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, v)
	})
	g.PUT("/pelican/showcase/settings", s.write(saveSettings))
	g.GET("/pelican/showcase/items", s.adminGallery)
	g.GET("/pelican/showcase/items/:id", s.adminGallery)
	g.DELETE("/pelican/showcase/items/:id", s.write(remove("ops_showcase_items", "")))
}

var unavailableDB = errors.New("database unavailable")

func remove(table, extra string) action {
	return func(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
		id := c.Param("id")
		if table == "ops_test_plans" || table == "ops_groups" {
			var busy bool
			if _, err := tx.Exec(ctx, "SELECT id FROM "+table+" WHERE id=$1 FOR UPDATE", id); err != nil {
				return nil, err
			}
			check := `SELECT EXISTS(SELECT FROM ops_test_runs WHERE plan_id=$1 AND finished_at IS NULL)`
			if table == "ops_groups" {
				check = `SELECT EXISTS(SELECT FROM ops_test_runs WHERE spec->>'group_id'=$1 AND finished_at IS NULL) OR EXISTS(SELECT FROM ops_showcase_items WHERE group_id=$1::text::uuid)`
			}
			if err := tx.QueryRow(ctx, check, id).Scan(&busy); err != nil {
				return nil, err
			}
			if busy {
				return nil, conflict
			}
		}
		tag, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE id=$1"+extra, id)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, pgx.ErrNoRows
		}
		if table == "ops_groups" {
			if _, err := tx.Exec(ctx, `DELETE FROM ops_settings WHERE name=$1`, "policy:"+id); err != nil {
				return nil, err
			}
		}
		return gin.H{"id": id}, audit(ctx, tx, table+".delete", id)
	}
}

func (s *Service) saveGroup(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	var v struct {
		Name    string   `json:"name"`
		Public  string   `json:"public_name"`
		Members []string `json:"members"`
	}
	if body(c, &v) != nil || !nameOK(v.Name) || !nameOK(v.Public) || len(v.Members) == 0 || len(v.Members) > 1000 {
		return nil, invalid
	}
	eligible := map[string]bool{}
	for _, a := range s.accounts() {
		eligible[a.ID] = true
	}
	for _, id := range v.Members {
		if !eligible[id] {
			return nil, invalid
		}
		delete(eligible, id)
	}
	id := c.Param("id")
	if id == "" {
		if err := tx.QueryRow(ctx, `INSERT INTO ops_groups(name,public_name) VALUES($1,$2) RETURNING id`, v.Name, v.Public).Scan(&id); err != nil {
			return nil, err
		}
	} else {
		if err := tx.QueryRow(ctx, `UPDATE ops_groups SET name=$2,public_name=$3 WHERE id=$1 RETURNING id`, id, v.Name, v.Public).Scan(&id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ops_group_members WHERE group_id=$1`, id); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ops_group_members(group_id,account_id) SELECT $1,unnest($2::text[])`, id, v.Members); err != nil {
		return nil, err
	}
	return gin.H{"id": id}, audit(ctx, tx, "group.save", id)
}

func nameOK(v string) bool {
	return strings.TrimSpace(v) != "" && len(v) <= 128 && !strings.ContainsRune(v, 0)
}

func (s *Service) run(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	var v struct {
		Spec
		Confirm bool `json:"confirm_usage"`
	}
	if body(c, &v) != nil {
		return nil, invalid
	}
	if !v.Confirm {
		return nil, denied
	}
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if key == "" || len(key) > 128 {
		return nil, invalid
	}
	plan := c.Param("id")
	if plan != "" {
		var b []byte
		if err := tx.QueryRow(ctx, `SELECT spec FROM ops_test_plans WHERE id=$1 FOR UPDATE`, plan).Scan(&b); err != nil {
			return nil, err
		}
		v.Spec = Spec{}
		if json.Unmarshal(b, &v.Spec) != nil {
			return nil, invalid
		}
	}
	id, err := s.enqueue(ctx, tx, v.Spec, "manual:"+key, plan, nil)
	return gin.H{"run_id": id}, err
}

func cancelRun(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	id := c.Param("id")
	tag, err := tx.Exec(ctx, `UPDATE ops_test_runs SET state='cancelled',finished_at=now() WHERE id=$1 AND state IN ('queued','running')`, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, conflict
	}
	if _, err := tx.Exec(ctx, `UPDATE ops_test_samples SET state='cancelled',lease=NULL WHERE run_id=$1 AND state IN ('queued','running')`, id); err != nil {
		return nil, err
	}
	return gin.H{"id": id}, audit(ctx, tx, "run.cancel", id)
}

func (s *Service) results(c *gin.Context) {
	kind := c.Query("kind")
	if strings.Contains(c.FullPath(), "/pelican/") {
		kind = "pelican"
	}
	day := c.Query("date")
	if day != "" {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			failure(c, invalid)
			return
		}
	}
	plan := c.Query("plan_id")
	if plan != "" && !validID(plan) {
		failure(c, invalid)
		return
	}
	s.list(c, `SELECT r.id,r.created_at,r.finished_at,r.state,r.spec-'prompt' AS spec,r.plan_id,r.question->0->>'title' title,(SELECT count(*) FROM ops_test_samples a WHERE a.run_id=r.id AND a.state NOT IN ('queued','running')) completed FROM ops_test_runs r WHERE ($3='' OR spec->>'question_kind'=$3) AND ($4='' OR spec->>'account_id'=$4) AND ($5='' OR spec->>'group_id'=$5) AND ($6='' OR r.plan_id=nullif($6,'')::uuid) AND ($7='' OR spec->>'model'=$7) AND ($8='' OR r.state=$8) AND ($9='' OR r.created_at::date=nullif($9,'')::date) ORDER BY r.created_at DESC,r.id`, kind, c.Query("account_id"), c.Query("group_id"), plan, c.Query("model"), c.Query("state"), day)
}

func (s *Service) detail(c *gin.Context) {
	respond(c, s.db.QueryRow(c.Request.Context(), `SELECT (to_jsonb(r)-'idem'-'fingerprint')||jsonb_build_object('samples',(SELECT jsonb_agg((to_jsonb(a)-'lease')||jsonb_build_object('attempts',coalesce((SELECT jsonb_agg(to_jsonb(t)-'sample_id' ORDER BY created_at) FROM ops_test_attempts t WHERE t.sample_id=a.id),'[]')) ORDER BY ordinal) FROM ops_test_samples a WHERE a.run_id=r.id)) FROM ops_test_runs r WHERE r.id=$1 AND (NOT $2 OR r.spec->>'question_kind'='pelican')`, c.Param("id"), strings.Contains(c.FullPath(), "/pelican/")))
}

func bank(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	var b struct {
		Revision  int        `json:"revision"`
		Questions []Question `json:"questions"`
	}
	if body(c, &b) != nil || len(b.Questions) < 1 || len(b.Questions) > 100 {
		return nil, invalid
	}
	for _, q := range b.Questions {
		if !nameOK(q.Title) || strings.TrimSpace(q.Prompt) == "" || len(q.Prompt) > 32000 || len(q.Criteria) > 16 || q.Expected != 0 || slices.ContainsFunc(q.Criteria, func(v string) bool { return strings.TrimSpace(v) == "" || len(v) > 512 }) {
			return nil, invalid
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE ops_question_banks SET questions=$1,revision=revision+1 WHERE revision=$2`, bytesOf(b.Questions), b.Revision)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, conflict
	}
	return gin.H{"revision": b.Revision + 1}, audit(ctx, tx, "bank.update", strconv.Itoa(b.Revision))
}

func (s *Service) savePlan(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	var v struct {
		Daily   int    `json:"daily_limit"`
		Name    string `json:"name"`
		Cron    string `json:"cron"`
		Enabled bool   `json:"enabled"`
		Confirm bool   `json:"confirm_usage"`
		Spec    Spec   `json:"spec"`
	}
	if body(c, &v) != nil || !nameOK(v.Name) || v.Spec.Round != "" || v.Daily < 1 || v.Daily > s.cfg.Scheduler.DailyCalls {
		return nil, invalid
	}
	if v.Enabled && (!v.Confirm || !s.cfg.Scheduler.Enabled) {
		return nil, denied
	}
	if err := s.validate(ctx, tx, v.Spec); err != nil {
		return nil, err
	}
	sc, err := schedule(v.Cron)
	if err != nil {
		return nil, err
	}
	var next *time.Time
	if v.Enabled {
		t := sc.Next(time.Now().In(s.zone))
		if t.IsZero() {
			return nil, invalid
		}
		next = &t
	}
	id := c.Param("id")
	query := `INSERT INTO ops_test_plans(name,cron,spec,enabled,next_at,group_id,daily_limit) VALUES($1,$2,$3,$4,$5,nullif($6,'')::uuid,$7) RETURNING id`
	args := []any{v.Name, v.Cron, bytesOf(v.Spec), v.Enabled, next, v.Spec.Group, v.Daily}
	if id != "" {
		query = `UPDATE ops_test_plans SET name=$1,cron=$2,spec=$3,enabled=$4,next_at=$5,group_id=nullif($6,'')::uuid,daily_limit=$7 WHERE id=$8 RETURNING id`
		args = append(args, id)
	}
	if err := tx.QueryRow(ctx, query, args...).Scan(&id); err != nil {
		return nil, err
	}
	return gin.H{"id": id}, audit(ctx, tx, "plan.save", id)
}
