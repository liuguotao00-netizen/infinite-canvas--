package webdist

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/config"
)

// ResolveDir returns the SPA dist directory when present.
// WEB_DIST_DIR wins; otherwise common local/Docker paths are probed.
func ResolveDir() string {
	if v := strings.TrimSpace(config.Cfg.WebDistDir); v != "" {
		if hasIndex(v) {
			return v
		}
		return ""
	}
	for _, candidate := range []string{"web/dist", "/app/web/dist"} {
		if hasIndex(candidate) {
			return candidate
		}
	}
	return ""
}

func hasIndex(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil && !info.IsDir()
}

// Mount registers NoRoute: serve static files from dist, else SPA index.html.
// API misses still return JSON 404 via apiNotFound.
func Mount(router *gin.Engine, dist string, apiNotFound gin.HandlerFunc) {
	if dist == "" {
		router.NoRoute(apiNotFound)
		return
	}

	absDist, err := filepath.Abs(dist)
	if err != nil {
		router.NoRoute(apiNotFound)
		return
	}

	router.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if path == "/api" || strings.HasPrefix(path, "/api/") {
			apiNotFound(c)
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			apiNotFound(c)
			return
		}

		rel := path
		if rel == "/" || rel == "" {
			c.File(filepath.Join(absDist, "index.html"))
			return
		}
		rel = strings.TrimPrefix(rel, "/")
		full := filepath.Join(absDist, filepath.FromSlash(rel))
		cleanFull := filepath.Clean(full)
		if !strings.HasPrefix(cleanFull, absDist+string(os.PathSeparator)) && cleanFull != absDist {
			apiNotFound(c)
			return
		}
		if info, err := os.Stat(cleanFull); err == nil && !info.IsDir() {
			c.File(cleanFull)
			return
		}
		c.File(filepath.Join(absDist, "index.html"))
	})
}
