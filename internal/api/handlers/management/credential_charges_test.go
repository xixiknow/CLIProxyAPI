package management

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/usageledger"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
)

func TestCredentialChargesV8(t *testing.T) {
	mgr := coreauth.NewManager(&memoryAuthStore{}, nil, nil)
	auth := &coreauth.Auth{ID: "account.json", FileName: "account.json", Provider: "codex"}
	if _, err := mgr.Register(context.Background(), auth); err != nil {
		t.Fatal(err)
	}
	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, mgr)
	previous := usageledger.Global()
	l := usageledger.New("", nil)
	usageledger.SetGlobal(l)
	t.Cleanup(func() { usageledger.SetGlobal(previous); l.Close() })
	for _, id := range []string{auth.ID, "other.json"} {
		l.HandleUsage(context.Background(), usage.Record{AuthID: id, Model: "gpt-5.5", APIKey: "private-client-key", Detail: usage.Detail{InputTokens: 1000}})
	}
	for query, want := range map[string]int{"": 400, "name=missing": 404, "name=account.json": 200, "auth_index=" + lockedAuthIndex(auth): 200} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/v8/management/credentials/charges?"+query, nil)
		h.GetCredentialChargesV8(c)
		if w.Code != want {
			t.Fatalf("%s: %d: %s", query, w.Code, w.Body)
		}
		if want != 200 {
			continue
		}
		var body struct {
			Charges []usageledger.Charge `json:"charges"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Charges) != 1 || body.Charges[0].InputUSD != 0.005 || strings.Contains(w.Body.String(), "private-client-key") {
			t.Fatalf("unexpected response %s (%v)", w.Body, err)
		}
	}
}
