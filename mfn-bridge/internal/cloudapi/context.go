package cloudapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/bridge/internal/protocol"
)

// WorkingContext 持久化本机 CLI / MCP 当前选中的默认画布与外部协作会话（~/.mfn-bridge/context.json，权限 0600）。
type WorkingContext struct {
	DefaultCanvasID       string    `json:"defaultCanvasId,omitempty"`
	DefaultConversationID string    `json:"defaultConversationId,omitempty"`
	UpdatedAt             time.Time `json:"updatedAt,omitempty"`
}

func contextPath(homeDir string) string {
	return filepath.Join(homeDir, "context.json")
}

func LoadContext(homeDir string) WorkingContext {
	raw, err := os.ReadFile(contextPath(homeDir))
	if err != nil {
		return WorkingContext{}
	}
	var ctx WorkingContext
	if err := json.Unmarshal(raw, &ctx); err != nil {
		return WorkingContext{}
	}
	return ctx
}

func SaveContext(homeDir string, ctx WorkingContext) error {
	ctx.UpdatedAt = time.Now().UTC()
	raw, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return err
	}
	tmp := contextPath(homeDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, contextPath(homeDir)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(contextPath(homeDir), 0o600)
}

// ResolveServerOrigin 按显式参数 -> 环境变量 MFN_SERVER 的顺序解析服务端地址。
func ResolveServerOrigin(explicit string) string {
	if v := strings.TrimRight(strings.TrimSpace(explicit), "/"); v != "" {
		return v
	}
	return strings.TrimRight(strings.TrimSpace(os.Getenv("MFN_SERVER")), "/")
}

// ResolveCanvasID 按显式参数 -> 环境变量 MFN_CANVAS_ID -> context.json 默认画布的顺序解析画布 ID。
func ResolveCanvasID(homeDir, explicit string) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("MFN_CANVAS_ID")); v != "" {
		return v
	}
	return strings.TrimSpace(LoadContext(homeDir).DefaultCanvasID)
}

// EnsureConversationID 获取或初始化与单源外部平台工具（/tools/query & /tools/propose）协作的稳定会话 ID。
func EnsureConversationID(homeDir, explicit string) string {
	if v := strings.TrimSpace(explicit); v != "" {
		return v
	}
	wc := LoadContext(homeDir)
	if v := strings.TrimSpace(wc.DefaultConversationID); v != "" {
		return v
	}
	id, err := protocol.GenerateOpaqueToken("ext_", 12)
	if err != nil {
		id = "ext_default"
	}
	wc.DefaultConversationID = id
	_ = SaveContext(homeDir, wc)
	return id
}
