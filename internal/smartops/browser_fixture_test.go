package smartops

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// TestBrowserFixture serves the production single-file build against an isolated
// database and a simulated model. No credential store or upstream is opened.
func TestBrowserFixture(t *testing.T) {
	dir := os.Getenv("CPA_SMARTOPS_BROWSER_FIXTURE")
	if dir == "" {
		t.Skip("opt-in local browser fixture")
	}
	s := isolated(t)
	ctx := t.Context()
	s.start(ctx)
	engine := gin.New()
	admin := engine.Group("/v8/management")
	admin.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer local-mock-admin" {
			c.AbortWithStatus(401)
		}
	})
	s.Register(admin)
	admin.GET("/config", func(c *gin.Context) { c.JSON(200, gin.H{"server": gin.H{}, "oauth": gin.H{}, "access": gin.H{}}) })
	file, err := filepath.Abs("../../../Cli-Proxy-API-Management-Center/dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	html := func(c *gin.Context) { c.File(file) }
	engine.GET("/management.html", html)
	s.Public(engine, func(_ *http.Request, k string) bool { return k == "local-mock-client" }, html)
	engine.NoRoute(func(c *gin.Context) { c.JSON(200, gin.H{}) })
	server := httptest.NewServer(engine)
	defer server.Close()
	if err := os.WriteFile(filepath.Join(dir, "ui-url"), []byte(server.URL), 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("local fixture ready")
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range 540 {
		<-tick.C
		if _, err := os.Stat(filepath.Join(dir, "ui-stop")); err == nil {
			return
		}
	}
}
