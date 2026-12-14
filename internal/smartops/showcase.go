package smartops

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func saveSettings(ctx context.Context, tx pgx.Tx, c *gin.Context) (any, error) {
	var v Settings
	if body(c, &v) != nil || v.Items < 1 || v.Items > 100 || v.Days < 0 || v.Days > 90 {
		return nil, invalid
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ops_settings VALUES ('showcase',$1) ON CONFLICT(name) DO UPDATE SET value=excluded.value`, bytesOf(v)); err != nil {
		return nil, err
	}
	return v, audit(ctx, tx, "showcase.settings", "showcase")
}

func (s *Service) adminGallery(c *gin.Context) { s.gallery(c, false, false) }
func (s *Service) gallery(c *gin.Context, client, api bool) {
	ctx := c.Request.Context()
	if !s.ready(ctx) {
		failure(c, unavailableDB)
		return
	}
	v, err := s.settings(ctx)
	if err != nil {
		failure(c, err)
		return
	}
	if client && (!v.Enabled || api && !v.API) {
		failure(c, unavailable)
		return
	}
	id := c.Param("id")
	if id != "" && !validID(id) {
		failure(c, invalid)
		return
	}
	n, off := page(c)
	const visible = `WITH ranked AS (SELECT i.id,g.public_name AS group_name,i.title,i.model,i.created_at,row_number() OVER (PARTITION BY i.group_id ORDER BY i.created_at DESC,i.id) AS position FROM ops_showcase_items i JOIN ops_groups g ON i.group_id=g.id WHERE $1=0 OR i.created_at>=now()-make_interval(days=>$1)) `
	var raw []byte
	if id != "" {
		err = s.db.QueryRow(ctx, visible+`SELECT (to_jsonb(r)-'position')||jsonb_build_object('response_text',i.artwork) FROM ranked r JOIN ops_showcase_items i ON i.id=r.id WHERE r.position<=$2 AND r.id=$3`, v.Days, v.Items, id).Scan(&raw)
	} else {
		err = s.db.QueryRow(ctx, visible+`SELECT jsonb_build_object('api_enabled',$5::boolean,'items',coalesce(jsonb_agg(to_jsonb(t)-'position'),'[]')) FROM (SELECT * FROM ranked WHERE position<=$2 ORDER BY created_at DESC,id LIMIT $3 OFFSET $4) t`, v.Days, v.Items, n, off, v.API).Scan(&raw)
	}
	if err != nil {
		failure(c, err)
		return
	}
	if client {
		etag := fmt.Sprintf(`"%x"`, sha256.Sum256(raw))
		c.Header("ETag", etag)
		c.Header("Vary", "Authorization, X-API-Key, X-Goog-API-Key")
		c.Header("Cache-Control", "private, no-cache")
		if c.GetHeader("If-None-Match") == etag {
			c.Status(304)
			return
		}
	}
	c.Header("X-Content-Type-Options", "nosniff")
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Type", "application/json")
		c.Status(200)
		return
	}
	c.Data(200, "application/json; charset=utf-8", raw)
}

func (s *Service) Public(engine *gin.Engine, authorize func(*http.Request, string) bool, html func(*gin.Context)) {
	engine.GET("/pelican-showcase", func(c *gin.Context) {
		if !s.ready(c.Request.Context()) {
			c.AbortWithStatus(404)
			return
		}
		v, err := s.settings(c.Request.Context())
		if err != nil || !v.Enabled {
			c.AbortWithStatus(404)
			return
		}
		html(c)
	})
	serve := func(c *gin.Context) {
		q := c.Request.URL.Query()
		key := ""
		valid := !q.Has("key") && !q.Has("auth_token") && !q.Has("api_key") && c.GetHeader("X-Management-Key") == ""
		for _, h := range []string{"Authorization", "X-Api-Key", "X-Goog-Api-Key"} {
			for _, value := range c.Request.Header.Values(h) {
				if key != "" {
					valid = false
				}
				if h == "Authorization" {
					if !strings.HasPrefix(value, "Bearer ") {
						valid = false
					}
					value = strings.TrimPrefix(value, "Bearer ")
				}
				key = strings.TrimSpace(value)
			}
		}
		if !valid || key == "" || authorize == nil || !authorize(c.Request, key) {
			c.AbortWithStatusJSON(401, gin.H{"error": "client_key_required", "code": "client_key_required"})
			return
		}
		s.gallery(c, true, strings.HasPrefix(c.FullPath(), "/api/"))
	}
	for _, path := range []string{"/pelican-showcase/data", "/pelican-showcase/data/items/:id", "/pelican-showcase/items/:id", "/api/v1/public/pelican-showcase", "/api/v1/public/pelican-showcase/items/:id"} {
		engine.GET(path, serve)
		engine.HEAD(path, serve)
	}
}
