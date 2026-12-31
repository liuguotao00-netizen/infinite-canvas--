// Package gate 实现本机反向任务安全门（两阶段 30s StartPermit、越界三态审批与重连对账）。
package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"mfncanvas/bridge/internal/adapters"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/protocol"
	"mfncanvas/bridge/internal/runners/mcphost"
	"mfncanvas/bridge/internal/runners/probe"
	"mfncanvas/bridge/internal/runners/rag"
)

type OutboundFunc func(msgType string, payload any) error

type transferRefs struct {
	inputs  []protocol.ArtifactRef
	uploads []protocol.ArtifactRef
}

type LiveProgress struct {
	Pct        int       `json:"progressPct,omitempty"`
	Message    string    `json:"progressMessage,omitempty"`
	OutputTail string    `json:"outputTail,omitempty"`
	Truncated  bool      `json:"truncated,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
}

type pendingElevation struct {
	item  ledger.ElevationItem
	offer protocol.JobOfferPayload
	timer *time.Timer
}

type Gate struct {
	mu           sync.Mutex
	homeDir      string
	serverOrigin string
	ledger       *ledger.Ledger
	bootID       string
	daemonID     string
	keystore     string
	send         OutboundFunc
	running      map[string]context.CancelFunc
	elevations   map[string]*pendingElevation
	overrides    map[string]string // attemptId -> approved callHash (单次越界批准)
	preparedAt   map[string]time.Time
	transfers    map[string]transferRefs
	progress     map[string]LiveProgress
	logs         *LogBuffer
}

func New(homeDir string, l *ledger.Ledger, bootID, daemonID, keystoreStatus string, send OutboundFunc) *Gate {
	return &Gate{
		homeDir:    homeDir,
		ledger:     l,
		bootID:     bootID,
		daemonID:   daemonID,
		keystore:   keystoreStatus,
		send:       send,
		running:    make(map[string]context.CancelFunc),
		elevations: make(map[string]*pendingElevation),
		overrides:  make(map[string]string),
		preparedAt: make(map[string]time.Time),
		transfers:  make(map[string]transferRefs),
		progress:   make(map[string]LiveProgress),
		logs:       NewLogBuffer(),
	}
}

func (g *Gate) Log(level, source, jobID, attemptID, command, message string) {
	g.logs.Add(level, source, jobID, attemptID, command, message)
}

func (g *Gate) RecentLogs(afterID int64, limit int) []LogEntry {
	return g.logs.List(afterID, limit)
}

func (g *Gate) LiveProgress(attemptID string) LiveProgress {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.progress[attemptID]
}

func (g *Gate) SetSender(send OutboundFunc) {
	g.mu.Lock()
	g.send = send
	g.mu.Unlock()
}

func (g *Gate) SetServerOrigin(origin string) {
	g.mu.Lock()
	g.serverOrigin = strings.TrimRight(strings.TrimSpace(origin), "/")
	g.mu.Unlock()
}

func (g *Gate) ServerOrigin() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.serverOrigin
}

// Shutdown 优雅停止安全门：取消所有正在执行的任务协程、清理等待提权定时器并终止全部托管子进程组。
func (g *Gate) Shutdown() {
	g.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(g.running))
	for id, fn := range g.running {
		cancels = append(cancels, fn)
		delete(g.running, id)
	}
	for id, pending := range g.elevations {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(g.elevations, id)
	}
	g.mu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	mcphost.Shutdown()
}

func (g *Gate) emit(msgType string, payload any) error {
	g.mu.Lock()
	fn := g.send
	g.mu.Unlock()
	if fn == nil {
		return errors.New("outbound sender not connected")
	}
	return fn(msgType, payload)
}

// BuildSnapshot 生成脱敏后的设备能力与本机信任轮廓快照（绝不包含真实物理路径或环境密钥）。
func (g *Gate) BuildSnapshot(ctx context.Context) protocol.CapabilitySnapshot {
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		grant = ledger.DefaultTrustProfile()
	}
	wl := make(map[string]map[string]bool)
	mcpGrants := make([]protocol.MCPServerGrantSummary, 0, len(grant.MCPServers))
	for _, srv := range grant.MCPServers {
		set := make(map[string]bool)
		for _, t := range srv.AllowedTools {
			set[t] = true
		}
		wl[srv.Alias] = set
		mcpGrants = append(mcpGrants, protocol.MCPServerGrantSummary{
			ServerID:     srv.ServerID,
			Alias:        srv.Alias,
			Revision:     srv.Revision,
			AllowedTools: append([]string(nil), srv.AllowedTools...),
		})
	}
	snap := protocol.CapabilitySnapshot{
		Protocol:      protocol.CapabilityProtocolVersion,
		GrantRevision: grant.GrantRevision,
		Probe:         probe.DetectWithHome(ctx, g.homeDir, g.keystore),
		TrustProfile: protocol.TrustProfileSummary{
			GrantRevision: grant.GrantRevision,
			MCPServers:    mcpGrants,
		},
		MCPServers: mcphost.DiscoverAll(ctx, g.homeDir, wl),
		ObservedAt: time.Now().UTC(),
	}
	snap.ManifestDigest = protocol.ComputeManifestDigest(snap)
	return snap
}

func (g *Gate) PendingElevations() []ledger.ElevationItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]ledger.ElevationItem, 0, len(g.elevations))
	for _, e := range g.elevations {
		out = append(out, e.item)
	}
	return out
}

// evaluateEnvelope 判定云端下发的任务请求是否完全落在本机当前信任包络内；返回非空 reason 表示需要本机用户确认。
func (g *Gate) evaluateEnvelope(grant ledger.LocalTrustProfile, offer protocol.JobOfferPayload) (string, string) {
	if !protocol.IsAllowedCommand(offer.Command) {
		return protocol.ReasonCapabilityMismatch, "不支持的命令: " + offer.Command
	}
	switch offer.Command {
	case protocol.CmdProbeSystem, protocol.CmdMCPListTools, protocol.CmdMediaInspect:
		return "", ""
	case protocol.CmdJianyingCreateDraft:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if cfg.Jianying.Paused {
			return protocol.ReasonAdapterDisabled, "本机已暂停「剪映草稿箱」能力，请在桌面端恢复后重试"
		}
		if adapters.ResolveJianyingDraftsDir(cfg.Jianying) == "" {
			return protocol.ReasonCapabilityMismatch, "未检测到本机剪映草稿目录，请在桌面端确认目录位置"
		}
		return "", ""
	case protocol.CmdRAGSearch:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if cfg.RAG.Paused {
			return protocol.ReasonAdapterDisabled, "本机已暂停「本地参考文件夹」检索能力，请在桌面端恢复后重试"
		}
		if len(cfg.RAG.Folders) == 0 {
			return protocol.ReasonCapabilityMismatch, "尚未配置本地参考文件夹，请在桌面端添加目录"
		}
		return "", ""
	case protocol.CmdRAGIngest:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if cfg.RAG.Paused {
			return protocol.ReasonAdapterDisabled, "本机已暂停「本地参考文件夹」能力，请在桌面端恢复后重试"
		}
		if len(cfg.RAG.Folders) == 0 {
			return protocol.ReasonCapabilityMismatch, "尚未配置本地参考文件夹，请在桌面端添加目录"
		}
		// 写入本机参考文件夹属于有持久化副作用的写操作，默认必须经过本机用户逐次确认。
		return protocol.ReasonDeniedByLocalPolicy, "向本机参考文件夹写入文档需要你在本机确认放行"
	case protocol.CmdComfyUIRun:
		cfg, _ := adapters.LoadConfig(g.homeDir)
		if cfg.ComfyUI.Paused {
			return protocol.ReasonAdapterDisabled, "本机已暂停「ComfyUI 算力」能力，请在桌面端恢复后重试"
		}
		if !adapters.PingComfyUI(context.Background(), cfg.ComfyUI.Endpoint) {
			return protocol.ReasonCapabilityMismatch, "本机 ComfyUI 未启动或端口不可达（默认 127.0.0.1:8188）"
		}
		return "", ""
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		if err := json.Unmarshal(offer.Arguments, &args); err != nil {
			return protocol.ReasonInvalidPayload, "MCP 参数无法解析"
		}
		for _, srv := range grant.MCPServers {
			if srv.Alias != args.ServerAlias {
				continue
			}
			if args.Revision > 0 && srv.Revision != args.Revision {
				return protocol.ReasonMCPRevisionChanged, fmt.Sprintf("本地 MCP %s 版本已变更（本机 %d，请求 %d）", srv.Alias, srv.Revision, args.Revision)
			}
			if !slices.Contains(srv.AllowedTools, args.ToolName) {
				return protocol.ReasonToolNotWhitelisted, fmt.Sprintf("本地 MCP 工具 %s/%s 未加入本机信任白名单", args.ServerAlias, args.ToolName)
			}
			return "", ""
		}
		return protocol.ReasonToolNotWhitelisted, fmt.Sprintf("本地 MCP 服务 %q 未加入本机信任范围", args.ServerAlias)
	default:
		return protocol.ReasonCapabilityMismatch, "不支持的命令: " + offer.Command
	}
}

func summarizeOffer(offer protocol.JobOfferPayload) string {
	switch offer.Command {
	case protocol.CmdRAGIngest:
		var args rag.IngestArgs
		_ = json.Unmarshal(offer.Arguments, &args)
		if strings.TrimSpace(args.Title) != "" {
			return "写入本地参考文档: " + strings.TrimSpace(args.Title)
		}
		return "写入本地参考文档"
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		_ = json.Unmarshal(offer.Arguments, &args)
		return fmt.Sprintf("MCP: %s / %s", args.ServerAlias, args.ToolName)
	default:
		return offer.Command
	}
}

// expandGrantForOffer 在用户点击 allow_and_trust 时按当前 Offer 最小化扩充本地 MCP 工具白名单。
func (g *Gate) expandGrantForOffer(grant *ledger.LocalTrustProfile, offer protocol.JobOfferPayload) error {
	switch offer.Command {
	case protocol.CmdMCPCallTool:
		var args mcphost.CallArgs
		if json.Unmarshal(offer.Arguments, &args) != nil {
			return errors.New("MCP 参数无效")
		}
		found := false
		for i := range grant.MCPServers {
			if grant.MCPServers[i].Alias == args.ServerAlias {
				if !slices.Contains(grant.MCPServers[i].AllowedTools, args.ToolName) {
					grant.MCPServers[i].AllowedTools = append(grant.MCPServers[i].AllowedTools, args.ToolName)
				}
				if args.Revision > 0 {
					grant.MCPServers[i].Revision = args.Revision
				}
				found = true
				break
			}
		}
		if !found {
			grant.MCPServers = append(grant.MCPServers, ledger.MCPServerGrant{
				ServerID:     "srv_" + args.ServerAlias,
				Alias:        args.ServerAlias,
				Revision:     max(args.Revision, 1),
				AllowedTools: []string{args.ToolName},
			})
		}
	}
	return nil
}
