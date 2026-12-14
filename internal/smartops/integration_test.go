package smartops

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	"gopkg.in/yaml.v3"
)

func simulated(text string, complete bool) *executor.StreamResult {
	ch := make(chan executor.StreamChunk, 2)
	ch <- executor.StreamChunk{Payload: append([]byte("data: "), bytesOf(gin.H{"type": "response.output_text.delta", "delta": text})...)}
	if complete {
		ch <- executor.StreamChunk{Payload: []byte(`data: {"type":"response.completed","response":{"model":"gpt-5","status":"completed","usage":{"input_tokens":100,"output_tokens":20}}}`)}
	}
	close(ch)
	return &executor.StreamResult{Chunks: ch}
}

func TestAssessment(t *testing.T) {
	var cfg config.Config
	if err := yaml.Unmarshal([]byte("smart-ops:\n  enabled: true\n  scheduler:\n    workers: 7\n"), &cfg); err != nil || !cfg.SmartOps.Enabled || cfg.SmartOps.Scheduler.Workers != 7 {
		t.Fatalf("configuration: %v", err)
	}
	if evaluate("candy", "21").Outcome != "pass" || evaluate("candy", "121").Outcome != "incorrect" || evaluate("ciallo", "Ciallo～(∠・ω< )⌒☆ xxx").Text == "" || evaluate("ciallo", "just ciallo").Text != "" {
		t.Fatal("judge")
	}
	for _, expr := range []string{"@daily", "* * * * * *", "TZ=UTC * * * * *"} {
		if _, err := schedule(expr); err == nil {
			t.Fatal(expr)
		}
	}
	for _, complete := range []bool{true, false} {
		s := Service{infer: func(_ context.Context, id, model string, b []byte) (*executor.StreamResult, error) {
			if id != "fixed" || ojson.GetBytes(b, "input.0.content.0.text").String() != "ping" {
				t.Fatal("request")
			}
			return simulated("OK", complete), nil
		}}
		text, m := s.call(t.Context(), "fixed", Spec{Model: "gpt-5"}, Question{Prompt: "ping"})
		if (m.Outcome == "ok") != complete || (text == "OK") != complete || m.First == nil || complete && m.Cost == nil {
			t.Fatalf("%+v", m)
		}
	}
}

func isolated(t *testing.T) *Service {
	t.Helper()
	dsn := os.Getenv("CPA_SMARTOPS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CPA_SMARTOPS_TEST_DATABASE_URL for a temporary schema")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("loopback test database required")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "ops_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		if err := conn.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	t.Setenv("CPA_SMARTOPS_DATABASE_URL", u.String())
	for range 2 {
		if err := Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.Config{}
	cfg.SmartOps.Enabled = true
	cfg.SmartOps.Intelligence.Enabled = true
	cfg.SmartOps.Scheduler.Enabled = true
	s := New(cfg, nil)
	t.Cleanup(s.Close)
	s.accounts = func() []Account {
		return []Account{{ID: "private-A", Name: "Mock A", Kind: "codex", Models: []string{"gpt-5"}}, {ID: "private-B", Name: "Mock B", Kind: "openai", Models: []string{"gpt-5"}}}
	}
	s.infer = func(context.Context, string, string, []byte) (*executor.StreamResult, error) {
		return simulated(`<svg viewBox="0 0 40 30"><circle cx="20" cy="15" r="10" fill="teal"/></svg>`, true), nil
	}
	return s
}

func TestSmartOpsIntegration(t *testing.T) {
	s := isolated(t)
	ctx := t.Context()
	e := gin.New()
	s.Register(e.Group("/v8/management"))
	s.Public(e, func(_ *http.Request, k string) bool { return k == "client" }, func(c *gin.Context) { c.Status(200) })
	req := func(method, path, key, data string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(data))
		r.Header.Set("Idempotency-Key", key)
		if key == "client" {
			r.Header.Set("Authorization", "Bearer client")
		}
		w := httptest.NewRecorder()
		e.ServeHTTP(w, r)
		return w
	}
	ask := func(m, p, key, b string, status int) string {
		t.Helper()
		if strings.HasPrefix(p, "/") {
			p = "/v8/management/smart-ops" + p
		} else {
			p = "/" + p
		}
		w := req(m, p, key, b)
		if w.Code != status {
			t.Fatalf("%s %s %d %s", m, p, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	ask("GET", "/accounts", "", "", 200)
	ask("PUT", "/pelican/showcase/settings", "", `{"enabled":true,"api_enabled":true,"max_items_per_group":20,"retention_days":7}`, 200)
	g := ojson.Get(ask("POST", "/groups", "", `{"name":"private-group","public_name":"Studio","members":["private-A","private-B"]}`, 200), "id").String()
	ask("GET", "/groups", "", "", 200)
	p := `{"group_id":"` + g + `","model":"gpt-5","question_kind":"pelican","parallel_count":2,"confirm_usage":true}`
	ask("POST", "/iq-tests/runs", "k", strings.Replace(p, "true", "false", 1), 400)
	ask("POST", "/iq-tests/runs", "", p, 400)
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			w := req("POST", "/v8/management/smart-ops/iq-tests/runs", "k", p)
			if w.Code != 202 {
				t.Errorf("enqueue %d %s", w.Code, w.Body.String())
			}
			ids <- ojson.Get(w.Body.String(), "run_id").String()
		})
	}
	wg.Wait()
	close(ids)
	id := <-ids
	for other := range ids {
		if other != id {
			t.Fatal("duplicate run")
		}
	}
	ask("POST", "/iq-tests/runs", "k", strings.Replace(p, "gpt-5", "different", 1), 409)
	for range 2 {
		j, err := s.claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		s.process(ctx, j)
	}
	if _, err := s.claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	detail := ask("GET", "/iq-tests/runs/"+id, "", "", 200)
	if ojson.Get(detail, "state").String() != "succeeded" {
		t.Fatal(detail)
	}
	ask("GET", "/iq-tests/results", "", "", 200)
	ask("GET", "/pelican/results/"+id, "", "", 200)
	ask("GET", "/pelican/costs", "", "", 200)
	ask("GET", "api/v1/public/pelican-showcase", "", "", 401)
	ask("GET", "pelican-showcase/data?key=bad", "client", "", 401)
	ask("HEAD", "api/v1/public/pelican-showcase", "client", "", 200)
	list := ask("GET", "pelican-showcase/data", "client", "", 200)
	if strings.Contains(list, "private") || strings.Contains(list, "<svg") || !strings.Contains(list, "Studio") {
		t.Fatal(list)
	}
	item := ojson.Get(list, "items.0.id").String()
	ask("GET", "pelican-showcase/data/items/"+item, "client", "", 200)
	ask("DELETE", "/groups/"+g, "", "", 409)
	ask("DELETE", "/iq-tests/results/"+id, "", "", 200)
	if data := ask("GET", "/pelican/costs?group_id="+g, "", "", 200); ojson.Get(data, "total.calls").Int() != 2 || ojson.Get(data, "total.unknown_calls").Int() != 0 {
		t.Fatal(data)
	}
	ask("PUT", "/pelican/showcase/settings", "", `{"enabled":true,"api_enabled":true,"max_items_per_group":20,"retention_days":0}`, 200)
	if _, err := s.db.Exec(ctx, `UPDATE ops_showcase_items SET created_at=now()-interval '120 days'`); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ask("GET", "api/v1/public/pelican-showcase/items/"+item, "client", "", 200), "response_text") {
		t.Fatal("missing snapshot")
	}
	ask("POST", "/iq-tests/prepare", "", "{}", 200)
	bank := `{"revision":1,"questions":[{"title":"A","prompt":"Draw A"}]}`
	ask("PUT", "/pelican/question-bank", "", bank, 200)
	ask("PUT", "/pelican/question-bank", "", bank, 409)
	plan := ojson.Get(ask("POST", "/pelican/plans", "", `{"name":"x","daily_limit":2,"cron":"0 9 * * *","spec":`+p+`}`, 200), "id").String()
	run := ojson.Get(ask("POST", "/pelican/plans/"+plan+"/run", "k2", `{"confirm_usage":true}`, 202), "run_id").String()
	ask("POST", "/iq-tests/runs/"+run+"/cancel", "", "", 200)
	if _, err := s.db.Exec(ctx, `UPDATE ops_test_plans SET enabled=true,next_at=$1`, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.tickPlan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(ctx, `UPDATE ops_test_samples SET lease=now()-interval '1 second' WHERE state='running'`); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	s.cfg.Scheduler.DailyCalls = 2
	j, err := s.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.process(ctx, j)
	if res := ask("GET", "/iq-tests/runs/"+j.run, "", "", 200); !strings.Contains(res, "daily_limit") || !strings.Contains(res, "interrupted") {
		t.Fatal(res)
	}
}

func TestCandyFinalAnswer(t *testing.T) {
	for _, v := range []string{"21", "**２１**", "答案是二十一颗糖。", "The answer is 21."} {
		if !candyCorrect(v) {
			t.Error(v)
		}
	}
	for _, v := range []string{"2 1", "121", "21.5", "21 or 22", "not 21"} {
		if candyCorrect(v) {
			t.Error(v)
		}
	}
}

func TestShowcaseRechecksAccessBeforeCache(t *testing.T) {
	s := isolated(t)
	e := gin.New()
	s.Public(e, func(_ *http.Request, key string) bool { return key == "sample-client" }, func(c *gin.Context) { c.Status(200) })
	if _, err := s.db.Exec(t.Context(), `INSERT INTO ops_settings(name,value) VALUES ('showcase','{"enabled":true,"api_enabled":true,"retention_days":7,"max_items_per_group":20}')`); err != nil {
		t.Fatal(err)
	}
	get := func(path, key, etag string, status int) string {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if key != "" {
			r.Header.Set("X-Api-Key", key)
		}
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		e.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("expected %d, got %d", status, w.Code)
		}
		return w.Header().Get("ETag")
	}
	const path = "/api/v1/public/pelican-showcase"
	etag := get(path, "sample-client", "", 200)
	if etag == "" {
		t.Fatal("missing etag")
	}
	get(path, "sample-client", etag, 304)
	get(path, "", etag, 401)
	get(path, "bad", etag, 401)
	get(path+"?auth_token=example", "sample-client", etag, 401)
	if _, err := s.db.Exec(t.Context(), `UPDATE ops_settings SET value='{"enabled":true,"api_enabled":false,"retention_days":7,"max_items_per_group":20}'`); err != nil {
		t.Fatal(err)
	}
	get(path, "sample-client", etag, 403)
	get("/pelican-showcase/data", "sample-client", "", 200)
}

func TestDisabledAndHomeAreIsolated(t *testing.T) {
	cfg := &config.Config{}
	if New(cfg, nil) != nil {
		t.Fatal("default should be off")
	}
	cfg.Home.Enabled = true
	cfg.SmartOps.Enabled = true
	if New(cfg, nil) != nil {
		t.Fatal("Home should be isolated")
	}
	var s *Service
	e := gin.New()
	s.Register(e.Group("/v8/management"))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, httptest.NewRequest("GET", "/v8/management/smart-ops/accounts", nil))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestPlanDailyReservation(t *testing.T) {
	s := isolated(t)
	ctx := t.Context()
	e := gin.New()
	s.Register(e.Group(""))
	send := func(path, key, data string, status int) string {
		t.Helper()
		method := "POST"
		if data == "" {
			method = "GET"
		}
		req := httptest.NewRequest(method, "/smart-ops/"+path, strings.NewReader(data))
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		e.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const spec = `{"name":"budget","cron":"* * * * *","spec":{"model":"gpt-5","question_kind":"health","parallel_count":2,"account_id":"private-A"}}`
	send("pelican/plans", "", spec, 400)
	plan := ojson.Get(send("pelican/plans", "", strings.Replace(spec, `"name"`, `"daily_limit":1,"name"`, 1), 200), "id").String()
	path := "pelican/plans/" + plan + "/run"
	const confirm = `{"confirm_usage":true}`
	id := send(path, "first", confirm, 202)
	if id != send(path, "first", confirm, 202) {
		t.Fatal("duplicate")
	}
	send(path, "second", confirm, 409)
	if _, err := s.db.Exec(ctx, `UPDATE ops_test_plans SET enabled=true,next_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if err := s.tickPlan(ctx); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 {
		j, err := s.claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() { s.process(ctx, j) })
	}
	wg.Wait()
	send(path, "next", confirm, 429)
	send("pelican/plans/"+plan+"/pause", "", "{}", 200)
	data := send("iq-tests/results?model=gpt-5&state=partial&plan_id="+plan, "", "", 200)
	if ojson.Get(data, "items.#").Int() != 1 {
		t.Fatal(data)
	}
	send("iq-tests/results?date=invalid", "", "", 400)
	if d := send("pelican/costs", "", "", 200); ojson.Get(d, "total.calls").Int() != 1 || ojson.Get(d, "total.unknown_calls").Int() != 0 {
		t.Fatal(d)
	}
	if d := send("pelican/plans", "", "", 200); ojson.Get(d, "items.0.calls_today").Int() != 1 || ojson.Get(d, "items.0.enabled").Bool() {
		t.Fatal(d)
	}
	if d := send("pelican/plans/preview", "", `{"cron":"*/15 * * * *"}`, 200); ojson.Get(d, "runs_24h").Int() != 96 {
		t.Fatal(d)
	}
}
