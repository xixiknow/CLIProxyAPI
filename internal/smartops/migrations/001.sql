CREATE TABLE ops_settings (name text PRIMARY KEY, value jsonb NOT NULL);
CREATE TABLE ops_groups (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text UNIQUE NOT NULL, public_name text NOT NULL, created_at timestamptz DEFAULT now());
CREATE TABLE ops_group_members (group_id uuid REFERENCES ops_groups ON DELETE CASCADE, account_id text NOT NULL, PRIMARY KEY(group_id, account_id));
CREATE TABLE ops_question_banks (id int PRIMARY KEY CHECK(id=1), revision int NOT NULL, questions jsonb NOT NULL);
INSERT INTO ops_question_banks VALUES (1,1,'[
 {"title":"Pelican","prompt":"Draw a pelican riding a bicycle on a coastal road at sunset.","criteria":["Recognizable pelican","Two bicycle wheels","Visible sunset"]},
 {"title":"Observatory","prompt":"Draw a mountain observatory beneath a starry sky, with a telescope pointing at the moon.","criteria":["Dome","Telescope","Moon"]},
 {"title":"Harbor","prompt":"Draw a harbor with a striped lighthouse, a sailing boat and reflections on the water.","criteria":["Striped tower","Sailboat","Reflection"]},
 {"title":"Greenhouse","prompt":"Draw a glass greenhouse with hanging plants and a sleeping orange cat.","criteria":["Glass panels","Hanging plants","Orange cat"]}
]');
CREATE TABLE ops_question_rounds (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), slot text UNIQUE, question jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE ops_test_plans (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text NOT NULL, spec jsonb NOT NULL, cron text NOT NULL, enabled boolean NOT NULL DEFAULT false, next_at timestamptz, group_id uuid REFERENCES ops_groups, created_at timestamptz DEFAULT now());
CREATE TABLE ops_test_runs (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), idem text UNIQUE NOT NULL, fingerprint text NOT NULL, spec jsonb NOT NULL, question jsonb NOT NULL, plan_id uuid, scheduled_at timestamptz, state text NOT NULL DEFAULT 'queued', created_at timestamptz NOT NULL DEFAULT now(), finished_at timestamptz, UNIQUE(plan_id,scheduled_at));
CREATE INDEX ops_runs_history ON ops_test_runs(created_at DESC);
CREATE TABLE ops_test_samples (id uuid PRIMARY KEY DEFAULT gen_random_uuid(),run_id uuid NOT NULL REFERENCES ops_test_runs ON DELETE CASCADE, ordinal int NOT NULL, state text NOT NULL DEFAULT 'queued', account_id text, lease timestamptz, result jsonb, UNIQUE(run_id,ordinal));
CREATE INDEX ops_samples_queue ON ops_test_samples(state,run_id);
CREATE TABLE ops_test_attempts (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), sample_id uuid NOT NULL REFERENCES ops_test_samples ON DELETE CASCADE, account_id text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), outcome text NOT NULL DEFAULT 'unknown', cost_usd numeric(20,8), metrics jsonb);
CREATE TABLE ops_daily_costs (day date PRIMARY KEY, calls int NOT NULL DEFAULT 0, known_calls int NOT NULL DEFAULT 0, cost_usd numeric(20,8) NOT NULL DEFAULT 0);
CREATE TABLE ops_showcase_items (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), group_id uuid NOT NULL REFERENCES ops_groups ON DELETE CASCADE, title text NOT NULL, model text NOT NULL, artwork text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX ops_gallery_order ON ops_showcase_items(group_id,created_at DESC);
CREATE TABLE ops_audit_events (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, event text NOT NULL, object_id text, created_at timestamptz DEFAULT now());
