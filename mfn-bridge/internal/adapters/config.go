// Package adapters 管理本机能力配置（~/.mfn-bridge/adapters.json）与探测即就绪检查。
package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultComfyUIEndpoint 为本机 ComfyUI 默认回环地址。
const DefaultComfyUIEndpoint = "http://127.0.0.1:8188"

type ComfyUIConfig struct {
	Endpoint string `json:"endpoint,omitempty"`
	Paused   bool   `json:"paused,omitempty"`
}

type JianyingConfig struct {
	DraftsDir string `json:"draftsDir,omitempty"`
	Paused    bool   `json:"paused,omitempty"`
}

type RAGConfig struct {
	Folders []string `json:"folders,omitempty"` // 仅保存在本机，绝不上报云端
	Paused  bool     `json:"paused,omitempty"`
}

type Config struct {
	ComfyUI  ComfyUIConfig  `json:"comfyui"`
	Jianying JianyingConfig `json:"jianying"`
	RAG      RAGConfig      `json:"rag"`
}

type DetectReport struct {
	JianyingDraftsDir   string `json:"jianyingDraftsDir,omitempty"`
	JianyingDraftsCount int    `json:"jianyingDraftsCount"`
	ComfyUIOnline       bool   `json:"comfyuiOnline"`
	FFmpegAvailable     bool   `json:"ffmpegAvailable"`
}

// DefaultConfig 返回 V2 探测即就绪默认配置（默认均未暂停）。
func DefaultConfig() Config {
	return Config{
		ComfyUI:  ComfyUIConfig{Endpoint: DefaultComfyUIEndpoint, Paused: false},
		Jianying: JianyingConfig{Paused: false},
		RAG:      RAGConfig{Paused: false},
	}
}

func ConfigPath(homeDir string) string {
	return filepath.Join(homeDir, "adapters.json")
}

func LoadConfig(homeDir string) (Config, error) {
	raw, err := os.ReadFile(ConfigPath(homeDir))
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return DefaultConfig(), err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return DefaultConfig(), err
	}
	if strings.TrimSpace(cfg.ComfyUI.Endpoint) == "" {
		cfg.ComfyUI.Endpoint = DefaultComfyUIEndpoint
	}
	return cfg, nil
}

func SaveConfig(homeDir string, cfg Config) error {
	if strings.TrimSpace(cfg.ComfyUI.Endpoint) == "" {
		cfg.ComfyUI.Endpoint = DefaultComfyUIEndpoint
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := ConfigPath(homeDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, ConfigPath(homeDir)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(ConfigPath(homeDir), 0o600)
}

// PingComfyUI 探测指定本机 ComfyUI Endpoint 是否在线。
func PingComfyUI(ctx context.Context, endpoint string) bool {
	base := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if base == "" {
		base = DefaultComfyUIEndpoint
	}
	return ping(ctx, base+"/system_stats")
}

// ResolveJianyingDraftsDir 返回有效的剪映草稿目录（优先显式配置，否则自动探测）。
func ResolveJianyingDraftsDir(cfg JianyingConfig) string {
	if dir := strings.TrimSpace(cfg.DraftsDir); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		return ""
	}
	dir, _ := DetectJianyingDraftsDir()
	return dir
}

// ReadyNames 返回未暂停且当前已探测就绪的本机能力列表。
func ReadyNames(ctx context.Context, homeDir string) []string {
	cfg, err := LoadConfig(homeDir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, 3)
	if !cfg.Jianying.Paused && ResolveJianyingDraftsDir(cfg.Jianying) != "" {
		out = append(out, "jianying")
	}
	if !cfg.RAG.Paused && hasNonEmptyFolder(cfg.RAG.Folders) {
		out = append(out, "rag")
	}
	if !cfg.ComfyUI.Paused && PingComfyUI(ctx, cfg.ComfyUI.Endpoint) {
		out = append(out, "comfyui")
	}
	return out
}

func hasNonEmptyFolder(folders []string) bool {
	for _, f := range folders {
		if strings.TrimSpace(f) != "" {
			return true
		}
	}
	return false
}

func DetectJianyingDraftsDir() (string, int) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", 0
	}
	candidates := []string{
		filepath.Join(home, "Movies", "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
		filepath.Join(home, "Movies", "CapCut", "User Data", "Projects", "com.lveditor.draft"),
	}
	if runtime.GOOS == "windows" {
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidates = append([]string{
				filepath.Join(localApp, "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
				filepath.Join(localApp, "CapCut", "User Data", "Projects", "com.lveditor.draft"),
			}, candidates...)
		}
	}
	for _, dir := range candidates {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		count := 0
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				count++
			}
		}
		return dir, count
	}
	return "", 0
}

func countDrafts(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			count++
		}
	}
	return count
}

// DetectWithConfig 按当前本机配置探测剪映草稿目录、ComfyUI 与 FFmpeg 就绪状态。
func DetectWithConfig(ctx context.Context, cfg Config) DetectReport {
	dir := ResolveJianyingDraftsDir(cfg.Jianying)
	count := 0
	if dir != "" {
		count = countDrafts(dir)
	}
	_, ffmpegErr := exec.LookPath("ffmpeg")
	return DetectReport{
		JianyingDraftsDir:   dir,
		JianyingDraftsCount: count,
		ComfyUIOnline:       PingComfyUI(ctx, cfg.ComfyUI.Endpoint),
		FFmpegAvailable:     ffmpegErr == nil,
	}
}

func ping(ctx context.Context, rawURL string) bool {
	cctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false
	}
	resp, err := (&http.Client{Timeout: 600 * time.Millisecond}).Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 400
}
