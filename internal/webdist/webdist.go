package webdist

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/config"
)

const (
	indexCacheControl  = "no-cache, no-store, must-revalidate"
	hashedCacheControl = "public, max-age=31536000, immutable"
)

// compressibleTextContentType 返回支持预压缩 .gz 或实时 gzip 压缩的文本类静态资源 MIME 类型。
func compressibleTextContentType(ext string) (string, bool) {
	switch ext {
	case ".html":
		return "text/html; charset=utf-8", true
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8", true
	case ".css":
		return "text/css; charset=utf-8", true
	case ".svg":
		return "image/svg+xml", true
	case ".json":
		return "application/json; charset=utf-8", true
	default:
		return "", false
	}
}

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

	indexPath := filepath.Join(absDist, "index.html")

	router.NoRoute(func(c *gin.Context) {
		urlPath := c.Request.URL.Path
		if urlPath == "/api" || strings.HasPrefix(urlPath, "/api/") {
			apiNotFound(c)
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			apiNotFound(c)
			return
		}

		// 所有静态资源与 SPA HTML 响应统一写入安全响应头。
		applySecurityHeaders(c.Writer.Header())

		if urlPath == "/" || urlPath == "" || urlPath == "/index.html" {
			serveStaticFile(c, absDist, indexPath, indexCacheControl)
			return
		}

		rel := strings.TrimPrefix(urlPath, "/")
		full := filepath.Join(absDist, filepath.FromSlash(rel))
		cleanFull := filepath.Clean(full)
		if !isPathWithinDir(cleanFull, absDist) {
			c.Header("Cache-Control", "no-store")
			c.String(http.StatusNotFound, "404 page not found")
			return
		}

		if info, err := os.Stat(cleanFull); err == nil && !info.IsDir() {
			cacheControl := ""
			if strings.HasPrefix(urlPath, "/assets/") || strings.HasPrefix(urlPath, "/static/") {
				cacheControl = hashedCacheControl
			} else if cleanFull == indexPath {
				cacheControl = indexCacheControl
			}
			serveStaticFile(c, absDist, cleanFull, cacheControl)
			return
		}

		// URL 路径最后一段含扩展名即视为静态资源，文件缺失严格返回 404，防止发版旧 chunk 拿到 200 HTML 导致解析错与无限刷新。
		if isStaticAssetRequest(urlPath) {
			c.Header("Cache-Control", "no-store")
			c.String(http.StatusNotFound, "404 page not found")
			return
		}

		serveStaticFile(c, absDist, indexPath, indexCacheControl)
	})
}

func applySecurityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

func isPathWithinDir(target, baseDir string) bool {
	return target == baseDir || strings.HasPrefix(target, baseDir+string(os.PathSeparator))
}

// isStaticAssetRequest 单一规则判定静态资源：
// URL 路径最后一段含扩展名（path.Ext 非空且不含空白）即视为静态资源，文件缺失严格返回 404；
// 无扩展名路径（如 /assets、/assets/、/canvas/xxx）均走 SPA index.html。
func isStaticAssetRequest(urlPath string) bool {
	if strings.HasSuffix(urlPath, "/") {
		return false
	}
	ext := path.Ext(path.Base(urlPath))
	return ext != "" && ext != "." && !strings.ContainsAny(ext, " \t\r\n")
}

// acceptsGzip 按 RFC 9110 解析 Accept-Encoding，正确处理权重 q=0 拒绝。
func acceptsGzip(header string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		segments := strings.Split(strings.TrimSpace(part), ";")
		if len(segments) == 0 {
			continue
		}
		coding := strings.ToLower(strings.TrimSpace(segments[0]))
		if coding != "gzip" {
			continue
		}
		accepted := true
		for _, param := range segments[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) != 2 || strings.ToLower(strings.TrimSpace(kv[0])) != "q" {
				continue
			}
			q, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64)
			if err != nil || q <= 0 {
				accepted = false
			}
		}
		if accepted {
			return true
		}
	}
	return false
}

func appendVary(h http.Header, value string) {
	for _, existing := range h.Values("Vary") {
		for _, item := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(item), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

func serveStaticFile(c *gin.Context, absDist, fullPath, cacheControl string) {
	if cacheControl != "" {
		c.Header("Cache-Control", cacheControl)
	}

	ext := strings.ToLower(filepath.Ext(fullPath))
	textContentType, isCompressible := compressibleTextContentType(ext)
	if isCompressible {
		appendVary(c.Writer.Header(), "Accept-Encoding")
		if acceptsGzip(c.GetHeader("Accept-Encoding")) {
			if servePrecompressedGzip(c, absDist, fullPath, textContentType) {
				return
			}
			if serveLiveGzip(c, fullPath, textContentType) {
				return
			}
		}
	}

	// 使用 http.ServeContent 直接输出文件，避免 http.ServeFile 对 /index.html 做 301 重定向。
	file, err := os.Open(fullPath)
	if err != nil {
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	if textContentType != "" {
		c.Header("Content-Type", textContentType)
	}
	http.ServeContent(c.Writer, c.Request, filepath.Base(fullPath), info.ModTime(), file)
}

func servePrecompressedGzip(c *gin.Context, absDist, fullPath, contentType string) bool {
	gzPath := filepath.Clean(fullPath + ".gz")
	if !isPathWithinDir(gzPath, absDist) {
		return false
	}
	info, err := os.Stat(gzPath)
	if err != nil || info.IsDir() {
		return false
	}
	file, err := os.Open(gzPath)
	if err != nil {
		return false
	}
	defer file.Close()

	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(fullPath))
	}
	if contentType != "" {
		c.Header("Content-Type", contentType)
	}
	c.Header("Content-Encoding", "gzip")
	http.ServeContent(c.Writer, c.Request, filepath.Base(fullPath), info.ModTime(), file)
	return true
}

func serveLiveGzip(c *gin.Context, fullPath, contentType string) bool {
	file, err := os.Open(fullPath)
	if err != nil {
		return false
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return false
	}

	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(fullPath))
	}
	if contentType != "" {
		c.Header("Content-Type", contentType)
	}
	c.Header("Content-Encoding", "gzip")
	c.Writer.Header().Del("Content-Length")

	if c.Request.Method == http.MethodHead {
		c.Status(http.StatusOK)
		return true
	}

	c.Status(http.StatusOK)
	gz := gzip.NewWriter(c.Writer)
	_, _ = io.Copy(gz, file)
	_ = gz.Close()
	return true
}
