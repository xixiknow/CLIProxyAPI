package api

import (
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/managementasset"
	"golang.org/x/crypto/bcrypt"
)

func (s *Server) registerShowcase() {
	s.smartOps.Public(s.engine, func(r *http.Request, key string) bool {
		cfg := s.getConfig()
		if cfg == nil || cfg.Home.Enabled || s.accessManager == nil || key == s.localPassword || key == strings.TrimSpace(os.Getenv("MANAGEMENT_PASSWORD")) {
			return false
		}
		res, err := s.accessManager.Authenticate(r.Context(), r)
		if err != nil || res == nil {
			return false
		}
		secret := cfg.RemoteManagement.SecretKey
		return key != secret && (secret == "" || bcrypt.CompareHashAndPassword([]byte(secret), []byte(key)) != nil)
	}, func(c *gin.Context) {
		cfg := s.getConfig()
		if cfg == nil || cfg.Home.Enabled || cfg.RemoteManagement.DisableControlPanel {
			c.Status(404)
			return
		}
		file := managementasset.FilePath(s.configFilePath)
		if file == "" {
			c.Status(404)
			return
		}
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cache-Control", "no-store")
		c.File(file)
	})
}
