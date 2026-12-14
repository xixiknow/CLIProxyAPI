package smartops

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"
)

// The reservation and the global counter commit in the same transaction.
func reserveScopes(ctx context.Context, tx pgx.Tx, j job) error {
	var plan string
	var limit int
	if err := tx.QueryRow(ctx, `SELECT coalesce(r.plan_id::text,''),coalesce(p.daily_limit,0) FROM ops_test_runs r LEFT JOIN ops_test_plans p ON p.id=r.plan_id WHERE r.id=$1`, j.run).Scan(&plan, &limit); err != nil {
		return err
	}
	if plan != "" {
		if limit < 1 {
			return budget
		}
		tag, err := tx.Exec(ctx, `INSERT INTO ops_scoped_costs(scope,target,day,calls) VALUES('plan',$1,current_date,1)
            ON CONFLICT(scope,target,day) DO UPDATE SET calls=ops_scoped_costs.calls+1 WHERE ops_scoped_costs.calls<$2`, plan, limit)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return budget
		}
	}
	if j.spec.Group != "" {
		_, err := tx.Exec(ctx, `INSERT INTO ops_scoped_costs(scope,target,day,calls) VALUES('group',$1,current_date,1)
            ON CONFLICT(scope,target,day) DO UPDATE SET calls=ops_scoped_costs.calls+1`, j.spec.Group)
		return err
	}
	return nil
}

func (s *Service) costs(c *gin.Context) {
	n, off := page(c)
	group := c.Query("group_id")
	if group != "" && !validID(group) {
		failure(c, invalid)
		return
	}
	respond(c, s.db.QueryRow(c.Request.Context(), `WITH daily AS (
        SELECT day,calls,known_calls,cost_usd FROM ops_daily_costs WHERE $3::text=''
        UNION ALL SELECT day,calls,known_calls,cost_usd FROM ops_scoped_costs WHERE scope='group' AND target=nullif($3,'')::uuid
    ), page AS (SELECT day,calls,known_calls,calls-known_calls unknown_calls,cost_usd FROM daily ORDER BY day DESC LIMIT $1 OFFSET $2)
    SELECT jsonb_build_object('items',coalesce((SELECT jsonb_agg(page ORDER BY day DESC) FROM page),'[]'),
        'total',jsonb_build_object('calls',coalesce(sum(calls),0),'unknown_calls',coalesce(sum(calls-known_calls),0),'cost_usd',coalesce(sum(cost_usd),0))) FROM daily`, n, off, group))
}

func pausePlan(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	id := c.Param("id")
	if err := tx.QueryRow(ctx, `UPDATE ops_test_plans SET enabled=false,next_at=NULL WHERE id=$1 RETURNING id`, id).Scan(&id); err != nil {
		return nil, err
	}
	return gin.H{"id": id}, audit(ctx, tx, "plan.pause", id)
}

func nextDayRuns(sc cron.Schedule, now time.Time) (time.Time, int) {
	next, end := sc.Next(now), now.Add(24*time.Hour)
	count := 0
	for t := next; !t.IsZero() && !t.After(end) && count < 1440; t = sc.Next(t) {
		count++
	}
	return next, count
}

func (s *Service) previewPlan(c *gin.Context) {
	var input struct {
		Cron string `json:"cron"`
	}
	if body(c, &input) != nil {
		failure(c, invalid)
		return
	}
	sc, err := schedule(input.Cron)
	if err != nil {
		failure(c, invalid)
		return
	}
	next, count := nextDayRuns(sc, time.Now().In(s.zone))
	if next.IsZero() {
		failure(c, invalid)
		return
	}
	c.JSON(200, gin.H{"next_at": next, "runs_24h": count})
}
