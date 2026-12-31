// Package ipc 暴露面向 mfn-bridge-desktop（Tauri 2）的零 CORS、强鉴权本地 IPC 控制服务（22 个路由）。
package ipc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mfncanvas/bridge/internal/adapters"
	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/gate"
	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/protocol"
	"mfncanvas/bridge/internal/runners/mcphost"
	"mfncanvas/bridge/internal/runners/probe"
	"mfncanvas/bridge/internal/skillinstall"
	"mfncanvas/bridge/internal/transport"
)

// Server 为 Tauri 桌面端提供本地 Unix Socket (0600) 或 Loopback HTTP 控制面。
// 零 CORS 响应头且拦截任意非空 Origin，确保网页脚本绝无法跨源探测或调用本机 IPC。
type Server struct {
	store        *identity.Store
	ledger       *ledger.Ledger
	gate         *gate.Gate
	transport    *transport.Client
	cloud        *cloudapi.Client
	secret       string
	onPair       func(serverOrigin string) (map[string]any, error)
	cloudMu      sync.Mutex
	cloudCache   map[string]any
	cloudCacheAt time.Time
}

func NewServer(store *identity.Store, l *ledger.Ledger, g *gate.Gate, tr *transport.Client, secret string, onPair func(string) (map[string]any, error)) *Server {
	return &Server{
		store:     store,
		ledger:    l,
		gate:      g,
		transport: tr,
		cloud:     cloudapi.New(store),
		secret:    secret,
		onPair:    onPair,
	}
}

type Handshake struct {
	Network string `json:"network"` // unix | tcp
	Address string `json:"address"`
	Secret  string `json:"secret"`
}

func (s *Server) Listen(ctx context.Context, homeDir string) (Handshake, error) {
	var (
		ln  net.Listener
		hs  Handshake
		err error
	)
	if runtime.GOOS != "windows" {
		sockPath := filepath.Join(homeDir, "ipc.sock")
		_ = os.Remove(sockPath)
		ln, err = net.Listen("unix", sockPath)
		if err != nil {
			return Handshake{}, err
		}
		_ = os.Chmod(sockPath, 0o600)
		hs = Handshake{Network: "unix", Address: sockPath, Secret: s.secret}
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return Handshake{}, err
		}
		hs = Handshake{Network: "tcp", Address: ln.Addr().String(), Secret: s.secret}
	}
	srv := &http.Server{Handler: s.Routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(cctx)
		if hs.Network == "unix" {
			_ = os.Remove(hs.Address)
		}
	}()
	go func() { _ = srv.Serve(ln) }()
	return hs, nil
}

// Routes 返回完整兼容桌面端 22 个 IPC 端点的路由处理器。
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Origin") != "" {
				http.Error(w, `{"error":"browser origin forbidden"}`, http.StatusForbidden)
				return
			}
			got := r.Header.Get("X-Bridge-IPC-Secret")
			if len(s.secret) == 0 || subtle.ConstantTimeCompare([]byte(got), []byte(s.secret)) != 1 {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			next(w, r)
		}
	}

	// 1. GET /status
	mux.HandleFunc("GET /status", auth(func(w http.ResponseWriter, r *http.Request) {
		_ = s.gate.SweepExpiredElevations(time.Now().UTC())
		binding, _ := s.store.LoadBinding()
		rows, _ := s.ledger.ListRecentAttempts(60)
		elevations := s.gate.PendingElevations()
		var runningCount, pendingCount, completedCount, failedCount int
		for _, row := range rows {
			switch row.ExecutionPhase {
			case protocol.PhaseStarting, protocol.PhaseSubmitted, protocol.PhaseRunning, protocol.PhaseStartAuthorized:
				runningCount++
			case protocol.PhaseQueued, protocol.PhaseOffered, protocol.PhasePrepared:
				pendingCount++
			case protocol.PhaseSucceeded:
				completedCount++
			case protocol.PhaseFailed, protocol.PhaseRejected, protocol.PhaseCancelled:
				failedCount++
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"connection": s.transport.Status(),
			"binding":    binding,
			"elevations": elevations,
			"stats": map[string]int{
				"running":    runningCount,
				"pending":    pendingCount + len(elevations),
				"elevations": len(elevations),
				"completed":  completedCount,
				"failed":     failedCount,
			},
		})
	}))

	// 2. POST /pair/start
	mux.HandleFunc("POST /pair/start", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ServerOrigin string `json:"serverOrigin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		res, err := s.onPair(req.ServerOrigin)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	}))

	// 3. POST /unpair
	mux.HandleFunc("POST /unpair", auth(func(w http.ResponseWriter, r *http.Request) {
		s.transport.Unpair(r.Context())
		s.cloudMu.Lock()
		s.cloudCache = nil
		s.cloudMu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))

	// 4. GET /mcp
	mux.HandleFunc("GET /mcp", auth(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := mcphost.LoadConfig(s.store.Dir())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(cfg)
	}))

	// 7. PUT /mcp
	mux.HandleFunc("PUT /mcp", auth(func(w http.ResponseWriter, r *http.Request) {
		var cfg mcphost.ConfigFile
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		for i := range cfg.Servers {
			if cfg.Servers[i].Revision <= 0 {
				cfg.Servers[i].Revision = 1
			}
			if cfg.Servers[i].ServerID == "" {
				cfg.Servers[i].ServerID = "srv_" + cfg.Servers[i].Alias
			}
		}
		if err := mcphost.SaveConfig(s.store.Dir(), cfg); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		snap := s.gate.BuildSnapshot(r.Context())
		_ = s.transport.SendMessage(protocol.MsgCapabilitiesSnapshot, snap)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "servers": snap.MCPServers})
	}))

	// 8. GET /attempts
	mux.HandleFunc("GET /attempts", auth(func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.ledger.ListRecentAttempts(60)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		views := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			live := s.gate.LiveProgress(row.AttemptID)
			item := map[string]any{
				"AttemptID":       row.AttemptID,
				"JobID":           row.JobID,
				"Command":         row.Command,
				"ExecutionPhase":  row.ExecutionPhase,
				"GrantRevision":   row.GrantRevision,
				"TimeoutSec":      row.TimeoutSec,
				"ArgumentsJSON":   row.ArgumentsJSON,
				"CancelRequested": row.CancelRequested,
				"Acked":           row.Acked,
				"ElevationReason": row.ElevationReason,
				"ElevationDetail": row.ElevationDetail,
				"UpdatedAt":       row.UpdatedAt,
				"ProgressPct":     live.Pct,
				"ProgressMessage": live.Message,
				"OutputTail":      live.OutputTail,
				"Truncated":       live.Truncated,
			}
			if !live.StartedAt.IsZero() {
				item["StartedAt"] = live.StartedAt
			}
			if row.ReceiptJSON != "" {
				var receipt protocol.JobReceiptPayload
				if json.Unmarshal([]byte(row.ReceiptJSON), &receipt) == nil {
					item["Outcome"] = receipt.Outcome
					item["EffectState"] = receipt.EffectState
					item["CancelStatus"] = receipt.CancelStatus
					item["ExitCode"] = receipt.ExitCode
					if receipt.OutputTail != "" {
						item["OutputTail"] = receipt.OutputTail
						item["Truncated"] = receipt.Truncated
					}
					item["ErrorReason"] = receipt.ErrorReason
					item["ErrorMessage"] = receipt.ErrorMessage
					if len(receipt.ResultJSON) > 0 {
						item["ResultJSON"] = string(receipt.ResultJSON)
					}
					if !receipt.FinishedAt.IsZero() {
						item["FinishedAt"] = receipt.FinishedAt
					}
				}
			}
			views = append(views, item)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"attempts": views})
	}))

	// 9. GET /logs
	mux.HandleFunc("GET /logs", auth(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"logs": s.gate.RecentLogs(0, 250)})
	}))

	// 10. POST /elevations/resolve
	mux.HandleFunc("POST /elevations/resolve", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AttemptID string `json:"attemptId"`
			Decision  string `json:"decision"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		ok, err := s.gate.ResolveElevation(req.AttemptID, req.Decision)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": ok})
	}))

	// 11. POST /jobs/cancel
	mux.HandleFunc("POST /jobs/cancel", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AttemptID string `json:"attemptId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		s.gate.CancelLocal(req.AttemptID)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))

	// 12. GET /adapters
	mux.HandleFunc("GET /adapters", auth(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := adapters.LoadConfig(s.store.Dir())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(cfg)
	}))

	// 13. PUT /adapters
	mux.HandleFunc("PUT /adapters", auth(func(w http.ResponseWriter, r *http.Request) {
		var cfg adapters.Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if err := adapters.SaveConfig(s.store.Dir(), cfg); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		snap := s.gate.BuildSnapshot(r.Context())
		_ = s.transport.SendMessage(protocol.MsgCapabilitiesSnapshot, snap)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "config": cfg})
	}))

	// 14. GET /adapters/detect
	mux.HandleFunc("GET /adapters/detect", auth(func(w http.ResponseWriter, r *http.Request) {
		cfg, _ := adapters.LoadConfig(s.store.Dir())
		_ = json.NewEncoder(w).Encode(adapters.DetectWithConfig(r.Context(), cfg))
	}))

	// 15. GET /doctor
	mux.HandleFunc("GET /doctor", auth(func(w http.ResponseWriter, r *http.Request) {
		binding, _ := s.store.LoadBinding()
		ks := ""
		if binding != nil {
			ks = s.store.KeystoreStatus(binding.ServerOrigin)
		}
		_ = json.NewEncoder(w).Encode(probe.DetectWithHome(r.Context(), s.store.Dir(), ks))
	}))

	// 16. GET /cloud/overview (注意：严禁请求已废弃的 /dramas！)
	mux.HandleFunc("GET /cloud/overview", auth(func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1"
		s.cloudMu.Lock()
		if !force && s.cloudCache != nil && time.Since(s.cloudCacheAt) < 30*time.Second {
			cached := s.cloudCache
			s.cloudMu.Unlock()
			_ = json.NewEncoder(w).Encode(cached)
			return
		}
		s.cloudMu.Unlock()

		res := s.fetchCloudOverview(r.Context())
		if ok, _ := res["connected"].(bool); ok {
			s.cloudMu.Lock()
			s.cloudCache = res
			s.cloudCacheAt = time.Now()
			s.cloudMu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(res)
	}))

	// 17. GET /agent-setup/status
	mux.HandleFunc("GET /agent-setup/status", auth(func(w http.ResponseWriter, r *http.Request) {
		agents, _ := skillinstall.DetectAgents("")
		cli := skillinstall.CheckCLIPath()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cli":           cli,
			"agents":        agents,
			"bundleVersion": skillinstall.BundleVersion,
		})
	}))

	// 18. POST /agent-setup/install-cli
	mux.HandleFunc("POST /agent-setup/install-cli", auth(func(w http.ResponseWriter, r *http.Request) {
		st, err := skillinstall.InstallCLIPath()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "cli": st})
	}))

	// 19. POST /agent-setup/install-skill
	mux.HandleFunc("POST /agent-setup/install-skill", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.Target) == "" {
			req.Target = "all"
		}
		installed, err := skillinstall.InstallSkillPack(r.Context(), s.store, "", req.Target, "")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "installed": installed})
	}))

	// 20. POST /agent-setup/install-mcp
	mux.HandleFunc("POST /agent-setup/install-mcp", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		cfgPath, err := skillinstall.InstallMCPConfig("", req.Target, "")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "configPath": cfgPath})
	}))

	// 21. POST /agent-setup/test-cloud
	mux.HandleFunc("POST /agent-setup/test-cloud", auth(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var whoami map[string]any
		err := s.cloud.DoJSON(r.Context(), http.MethodGet, "/whoami", nil, &whoami)
		latencyMs := time.Since(start).Milliseconds()
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "latencyMs": latencyMs, "error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "latencyMs": latencyMs, "whoami": whoami})
	}))

	// 22. POST /open-url
	mux.HandleFunc("POST /open-url", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		target := strings.TrimSpace(req.URL)
		binding, err := s.store.LoadBinding()
		if err != nil || binding == nil || binding.ServerOrigin == "" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "未绑定没烦恼工作台站点"})
			return
		}
		origin := strings.TrimRight(binding.ServerOrigin, "/")
		if !strings.HasPrefix(target, origin+"/") && target != origin {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "仅允许打开当前已绑定的工作台站点链接"})
			return
		}
		if err := OpenSystemBrowser(target); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))

	return mux
}

func (s *Server) fetchCloudOverview(ctx context.Context) map[string]any {
	binding, err := s.store.LoadBinding()
	if err != nil || binding == nil || binding.DeviceID == "" {
		return map[string]any{"connected": false, "reason": "unpaired"}
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var whoami map[string]any
	if err := s.cloud.DoJSON(cctx, http.MethodGet, "/whoami", nil, &whoami); err != nil {
		return map[string]any{
			"connected":    false,
			"serverOrigin": binding.ServerOrigin,
			"error":        err.Error(),
		}
	}

	var canvasRes struct {
		Canvases []map[string]any `json:"canvases"`
		Total    int64            `json:"total"`
	}
	_ = s.cloud.DoJSON(cctx, http.MethodGet, "/canvases?limit=5", nil, &canvasRes)

	return map[string]any{
		"connected":    true,
		"serverOrigin": binding.ServerOrigin,
		"whoami":       whoami,
		"wallet":       whoami["wallet"],
		"canvases":     canvasRes.Canvases,
		"canvasTotal":  canvasRes.Total,
		"context":      cloudapi.LoadContext(s.store.Dir()),
		"fetchedAt":    time.Now().UTC().Format(time.RFC3339),
	}
}

// OpenSystemBrowser 强校验目标地址必须为合法的 http/https URL 后再调用系统浏览器打开，
// 防止 file://、javascript:、自定义协议或命令行参数注入风险。
func OpenSystemBrowser(target string) error {
	trimmed := strings.TrimSpace(target)
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("安全策略拒绝打开非 http(s) 链接: %q", target)
	}
	safeURL := u.String()
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", safeURL).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", safeURL).Start()
	default:
		return exec.Command("xdg-open", safeURL).Start()
	}
}
