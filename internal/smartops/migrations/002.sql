ALTER TABLE ops_test_plans ADD COLUMN daily_limit integer NOT NULL DEFAULT 100 CHECK (daily_limit BETWEEN 1 AND 1000000);
ALTER TABLE ops_test_plans ALTER COLUMN daily_limit DROP DEFAULT;
CREATE INDEX ops_runs_active_plans ON ops_test_runs(plan_id) WHERE finished_at IS NULL;
CREATE TABLE ops_scoped_costs (
    scope text NOT NULL CHECK(scope IN ('group','plan')),
    target uuid NOT NULL,
    day date NOT NULL,
    calls integer NOT NULL,
    known_calls integer NOT NULL DEFAULT 0,
    cost_usd numeric(20,8) NOT NULL DEFAULT 0,
    PRIMARY KEY(scope,target,day)
);
INSERT INTO ops_scoped_costs(scope,target,day,calls,known_calls,cost_usd)
SELECT target.scope,target.id,t.created_at::date,count(*),count(t.cost_usd),coalesce(sum(t.cost_usd),0)
FROM ops_test_attempts t JOIN ops_test_samples s ON s.id=t.sample_id JOIN ops_test_runs r ON r.id=s.run_id
CROSS JOIN LATERAL (VALUES ('group',(r.spec->>'group_id')::uuid),('plan',r.plan_id)) target(scope,id)
WHERE target.id IS NOT NULL GROUP BY target.scope,target.id,t.created_at::date;
