package smartops

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func TestScoreExcludesUnknownEvidence(t *testing.T) {
	p := defaults()
	o := Observation{}
	o.evaluate(p)
	if o.Score != nil {
		t.Fatal("empty evidence received a score")
	}
	first, tps, quality, rate := 1500., 30., 1., .2
	o = Observation{First: &first, TPS: &tps, Quality: &quality, ErrorRate: &rate, Judged: 3}
	o.evaluate(p)
	if *o.Score != 58.82 {
		t.Fatalf("score %.2f", *o.Score)
	}
	quality = .2
	p.QualityFloor = 50
	o.evaluate(p)
	if o.Reason != "quality" {
		t.Fatal("missing quality decision")
	}
	o.Judged = 2
	o.Reason = ""
	o.evaluate(p)
	if o.Reason != "" {
		t.Fatal("insufficient evidence must not exclude accounts")
	}
}

func TestGroupPolicyApproval(t *testing.T) {
	s := isolated(t)
	e := gin.New()
	s.Register(e.Group("/v8/management"))
	ctx := t.Context()
	call := func(method, path string, v any, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/v8/management/smart-ops/groups"+path, strings.NewReader(string(bytesOf(v))))
		w := httptest.NewRecorder()
		e.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	group := ojson.Get(call("POST", "", gin.H{"name": "internal", "public_name": "Studio", "members": []string{"private-A", "private-B"}}, 200), "id").String()
	path := "/" + group + "/policy"
	call("GET", path, nil, 200)
	selectAccount := func(want string) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			id, err := s.choose(ctx, tx, Spec{Group: group, Model: "gpt-5"}, nil)
			if id != want {
				t.Fatalf("selected %q, expected %q", id, want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	p := defaults()
	p.Paused = []string{"private-A"}
	p.Applied = true
	p.Priority = true
	call("POST", path+"/preview", p, 200)
	selectAccount("private-A")
	call("PUT", path, p, 400)
	type request struct {
		Policy
		Confirm bool `json:"confirm"`
	}
	call("PUT", path, request{p, true}, 200)
	selectAccount("private-B")
	call("PUT", path, request{p, true}, 409)
	p.Revision = 1
	p.Stopped = true
	call("PUT", path, request{p, true}, 200)
	selectAccount("")
	call("PUT", path, gin.H{"revision": 2, "rollback_revision": 0, "confirm": true}, 200)
	selectAccount("private-A")
	var calls int
	if err := s.db.QueryRow(context.Background(), `SELECT count(*) FROM ops_test_attempts`).Scan(&calls); err != nil || calls != 0 {
		t.Fatal("policy operation triggered inference")
	}
}
