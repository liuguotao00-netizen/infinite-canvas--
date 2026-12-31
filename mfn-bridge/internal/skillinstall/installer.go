// Package skillinstall 实现 mfn-bridge/mfn PATH 一键软链安装，以及 6 大终端/IDE AI Agent
// （Claude Code / Codex CLI / Cursor / Antigravity / Windsurf / OpenClaw）的 Skill Pack 与 stdio MCP 幂等无损合并安装。
package skillinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/identity"
)

const (
	BundleVersion = "2.1.0"
	SkillPackName = "mfn-bridge"
	MCPServerKey  = "mfncanvas"
)

type AgentDef struct {
	ID           string
	Name         string
	DetectDirs   []string
	SkillRelDir  string
	MCPSupported bool
	MCPRelPath   string
	MCPFormat    string // json | toml
}

var supportedAgents = []AgentDef{
	{
		ID:           "claude",
		Name:         "Claude Code",
		DetectDirs:   []string{".claude"},
		SkillRelDir:  filepath.Join(".claude", "skills", SkillPackName),
		MCPSupported: true,
		MCPRelPath:   ".claude.json",
		MCPFormat:    "json",
	},
	{
		ID:           "codex",
		Name:         "Codex CLI",
		DetectDirs:   []string{".codex", ".agents"},
		SkillRelDir:  filepath.Join(".agents", "skills", SkillPackName),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".codex", "config.toml"),
		MCPFormat:    "toml",
	},
	{
		ID:           "cursor",
		Name:         "Cursor",
		DetectDirs:   []string{".cursor"},
		SkillRelDir:  filepath.Join(".cursor", "skills", SkillPackName),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".cursor", "mcp.json"),
		MCPFormat:    "json",
	},
	{
		ID:           "antigravity",
		Name:         "Antigravity",
		DetectDirs:   []string{filepath.Join(".gemini", "antigravity")},
		SkillRelDir:  filepath.Join(".gemini", "antigravity", "skills", SkillPackName),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".gemini", "antigravity", "mcp_config.json"),
		MCPFormat:    "json",
	},
	{
		ID:           "windsurf",
		Name:         "Windsurf",
		DetectDirs:   []string{filepath.Join(".codeium", "windsurf")},
		SkillRelDir:  filepath.Join(".codeium", "windsurf", "skills", SkillPackName),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".codeium", "windsurf", "mcp_config.json"),
		MCPFormat:    "json",
	},
	{
		ID:           "openclaw",
		Name:         "OpenClaw",
		DetectDirs:   []string{".openclaw"},
		SkillRelDir:  filepath.Join(".openclaw", "skills", SkillPackName),
		MCPSupported: false,
	},
}

type AgentStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Detected       bool   `json:"detected"`
	SkillDir       string `json:"skillDir"`
	SkillInstalled bool   `json:"skillInstalled"`
	SkillVersion   string `json:"skillVersion,omitempty"`
	MCPSupported   bool   `json:"mcpSupported"`
	MCPConfigured  bool   `json:"mcpConfigured"`
	MCPConfigPath  string `json:"mcpConfigPath,omitempty"`
}

type InstallResult struct {
	Target     string   `json:"target"`
	SkillDir   string   `json:"skillDir"`
	Version    string   `json:"version"`
	Source     string   `json:"source"` // cloud | offline-fallback
	FilesCount int      `json:"filesCount"`
	Files      []string `json:"files"`
}

type CLIPathStatus struct {
	ExecutablePath     string `json:"executablePath"`
	BridgeInPath       string `json:"bridgeInPath,omitempty"`
	AliasMfnInPath     string `json:"aliasMfnInPath,omitempty"`
	InstalledDir       string `json:"installedDir,omitempty"`
	NeedsShellPathHint bool   `json:"needsShellPathHint"`
	PathHintCommand    string `json:"pathHintCommand,omitempty"`
}

func SupportedAgents() []AgentDef {
	return append([]AgentDef(nil), supportedAgents...)
}

func resolveHome(homeOverride string) (string, error) {
	if strings.TrimSpace(homeOverride) != "" {
		return homeOverride, nil
	}
	return os.UserHomeDir()
}

func findAgent(target string) (AgentDef, bool) {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "generic" {
		t = "codex"
	}
	for _, a := range supportedAgents {
		if a.ID == t {
			return a, true
		}
	}
	return AgentDef{}, false
}

// DetectAgents 检测本机用户目录下的 6 大 AI Agent、mfn-bridge 技能版本与 mfncanvas MCP 注册状态。
func DetectAgents(homeOverride string) ([]AgentStatus, error) {
	home, err := resolveHome(homeOverride)
	if err != nil {
		return nil, err
	}
	out := make([]AgentStatus, 0, len(supportedAgents))
	for _, a := range supportedAgents {
		detected := false
		for _, rel := range a.DetectDirs {
			if info, err := os.Stat(filepath.Join(home, rel)); err == nil && info.IsDir() {
				detected = true
				break
			}
		}
		skillDir := filepath.Join(home, a.SkillRelDir)
		skillInstalled := false
		skillVer := ""
		if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err == nil {
			skillInstalled = true
			if raw, rErr := os.ReadFile(filepath.Join(skillDir, ".version")); rErr == nil {
				skillVer = strings.TrimSpace(string(raw))
			} else {
				skillVer = "legacy"
			}
		}
		mcpPath := ""
		mcpConfigured := false
		if a.MCPSupported && a.MCPRelPath != "" {
			mcpPath = filepath.Join(home, a.MCPRelPath)
			mcpConfigured = hasMCPConfigured(mcpPath, a.MCPFormat)
		}
		out = append(out, AgentStatus{
			ID:             a.ID,
			Name:           a.Name,
			Detected:       detected,
			SkillDir:       skillDir,
			SkillInstalled: skillInstalled,
			SkillVersion:   skillVer,
			MCPSupported:   a.MCPSupported,
			MCPConfigured:  mcpConfigured,
			MCPConfigPath:  mcpPath,
		})
	}
	return out, nil
}

func hasMCPConfigured(path, format string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if format == "toml" {
		return strings.Contains(string(raw), "[mcp_servers."+MCPServerKey+"]")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return false
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := servers[MCPServerKey]
	return exists
}

// InstallSkillPack 从已绑定的云端热拉取 skill-bundle.json（离线自动回退内置多文件 Skill Pack）并安装到指定或全部 Agent。
func InstallSkillPack(ctx context.Context, store *identity.Store, homeOverride, target, serverOrigin string) ([]InstallResult, error) {
	home, err := resolveHome(homeOverride)
	if err != nil {
		return nil, err
	}
	origin := cloudapi.ResolveServerOrigin(serverOrigin)
	if origin == "" && store != nil {
		if b, bErr := store.LoadBinding(); bErr == nil && b != nil && b.ServerOrigin != "" {
			origin = strings.TrimRight(strings.TrimSpace(b.ServerOrigin), "/")
		}
	}

	var bundle *cloudapi.SkillBundle
	source := "offline-fallback"
	if origin != "" && (strings.HasPrefix(origin, "http://") || strings.HasPrefix(origin, "https://")) && !strings.Contains(origin, "your-meifannao-domain") {
		if fetched, fErr := cloudapi.FetchSkillBundle(ctx, origin); fErr == nil && fetched != nil && len(fetched.Files) > 0 {
			bundle = fetched
			source = "cloud"
		}
	}
	if bundle == nil {
		if origin == "" {
			origin = "https://your-meifannao-domain"
		}
		bundle = offlineSkillBundle(origin)
	}

	var targets []AgentDef
	if strings.EqualFold(strings.TrimSpace(target), "all") {
		targets = append(targets, supportedAgents...)
	} else {
		a, ok := findAgent(target)
		if !ok {
			return nil, fmt.Errorf("不支持的目标 Agent: %s（可选：claude | codex | cursor | antigravity | windsurf | openclaw | all）", target)
		}
		targets = []AgentDef{a}
	}

	results := make([]InstallResult, 0, len(targets))
	for _, a := range targets {
		destDir := filepath.Join(home, a.SkillRelDir)
		written, err := writeBundleFiles(destDir, bundle)
		if err != nil {
			return nil, err
		}
		results = append(results, InstallResult{
			Target:     a.ID,
			SkillDir:   destDir,
			Version:    bundle.Version,
			Source:     source,
			FilesCount: len(written),
			Files:      written,
		})
	}
	return results, nil
}

func writeBundleFiles(destDir string, bundle *cloudapi.SkillBundle) ([]string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	written := make([]string, 0, len(bundle.Files))
	absRoot, err := filepath.Abs(destDir)
	if err != nil {
		return nil, err
	}
	for _, f := range bundle.Files {
		rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(f.Path)))
		if rel == "." || rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("skill bundle contains unsafe path: %q", f.Path)
		}
		full := filepath.Join(absRoot, rel)
		if !strings.HasPrefix(full, absRoot+string(os.PathSeparator)) {
			return nil, fmt.Errorf("skill bundle path escapes target dir: %q", f.Path)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			return nil, err
		}
		written = append(written, f.Path)
	}
	ver := strings.TrimSpace(bundle.Version)
	if ver == "" {
		ver = BundleVersion
	}
	_ = os.WriteFile(filepath.Join(absRoot, ".version"), []byte(ver+"\n"), 0o644)
	return written, nil
}

// InstallMCPConfig 无损合并写入目标 Agent 的 MCP 配置文件（服务键名 mfncanvas，启动命令 <abs-path>/mfn-bridge mcp）。
func InstallMCPConfig(homeOverride, target, exePath string) (string, error) {
	home, err := resolveHome(homeOverride)
	if err != nil {
		return "", err
	}
	a, ok := findAgent(target)
	if !ok {
		return "", fmt.Errorf("不支持的目标 Agent: %s", target)
	}
	if !a.MCPSupported || a.MCPRelPath == "" {
		return "", fmt.Errorf("%s 暂不提供统一本地 MCP 配置文件，请直接使用 CLI 技能包", a.Name)
	}
	cmdBin := resolveExecutableForMCP(exePath)
	cfgPath := filepath.Join(home, a.MCPRelPath)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return "", err
	}
	if a.MCPFormat == "toml" {
		if err := upsertCodexTOMLMCP(cfgPath, cmdBin); err != nil {
			return "", err
		}
		return cfgPath, nil
	}
	if err := upsertJSONMCP(cfgPath, cmdBin); err != nil {
		return "", err
	}
	return cfgPath, nil
}

func resolveExecutableForMCP(exePath string) string {
	cmdBin := strings.TrimSpace(exePath)
	if cmdBin != "" {
		if abs, err := filepath.Abs(cmdBin); err == nil {
			return abs
		}
		return cmdBin
	}
	if p, err := exec.LookPath("mfn-bridge"); err == nil && p != "" {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	if cur, err := os.Executable(); err == nil && cur != "" {
		if abs, err := filepath.Abs(cur); err == nil {
			return abs
		}
		return cur
	}
	return "mfn-bridge"
}

func upsertJSONMCP(cfgPath, cmdBin string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(cfgPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("解析现有 MCP 配置失败 (%s): %w", cfgPath, err)
		}
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	servers[MCPServerKey] = map[string]any{
		"command": cmdBin,
		"args":    []string{"mcp"},
	}
	doc["mcpServers"] = servers
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := cfgPath + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cfgPath)
}

func upsertCodexTOMLMCP(cfgPath, cmdBin string) error {
	existing := ""
	if raw, err := os.ReadFile(cfgPath); err == nil {
		existing = string(raw)
	}
	escapedBin := strings.ReplaceAll(cmdBin, `\`, `\\`)
	escapedBin = strings.ReplaceAll(escapedBin, `"`, `\"`)
	sectionHeader := "[mcp_servers." + MCPServerKey + "]"
	block := fmt.Sprintf("%s\ncommand = \"%s\"\nargs = [\"mcp\"]\n", sectionHeader, escapedBin)

	lines := strings.Split(existing, "\n")
	var out []string
	skipping := false
	replaced := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == sectionHeader || strings.HasPrefix(trimmed, "[mcp_servers."+MCPServerKey+".") {
				if trimmed == sectionHeader && !replaced {
					replaced = true
					out = append(out, strings.TrimRight(block, "\n"))
				}
				skipping = true
				continue
			}
			skipping = false
		}
		if !skipping {
			out = append(out, line)
		}
	}
	content := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if !replaced {
		if content != "" {
			content += "\n\n"
		}
		content += strings.TrimRight(block, "\n")
	}
	content += "\n"
	tmp := cfgPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cfgPath)
}

// CheckCLIPath 检查 mfn-bridge 与短别名 mfn 是否已在系统 PATH 中可发现。
func CheckCLIPath() CLIPathStatus {
	exe, _ := os.Executable()
	bridgePath, _ := exec.LookPath("mfn-bridge")
	mfnPath, _ := exec.LookPath("mfn")
	st := CLIPathStatus{
		ExecutablePath: exe,
		BridgeInPath:   bridgePath,
		AliasMfnInPath: mfnPath,
	}
	if bridgePath != "" {
		st.InstalledDir = filepath.Dir(bridgePath)
	}
	return st
}

// InstallCLIPath 将当前二进制软链（或 Windows 复制 + mfn.cmd 垫片）安装到用户 PATH 目录。
func InstallCLIPath() (*CLIPathStatus, error) {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return nil, errors.New("无法定位当前 mfn-bridge 可执行文件路径")
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	if runtime.GOOS == "windows" {
		localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if localAppData == "" {
			home, _ := os.UserHomeDir()
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		binDir := filepath.Join(localAppData, "mfn-bridge", "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			return nil, err
		}
		dstExe := filepath.Join(binDir, "mfn-bridge.exe")
		if !strings.EqualFold(exe, dstExe) {
			if err := copyFile(exe, dstExe, 0o755); err != nil {
				return nil, err
			}
		}
		shim := "@echo off\r\n\"" + dstExe + "\" %*\r\n"
		if err := os.WriteFile(filepath.Join(binDir, "mfn.cmd"), []byte(shim), 0o755); err != nil {
			return nil, err
		}
		st := CheckCLIPath()
		st.InstalledDir = binDir
		if !strings.Contains(strings.ToLower(os.Getenv("PATH")), strings.ToLower(binDir)) {
			st.NeedsShellPathHint = true
			st.PathHintCommand = fmt.Sprintf(`setx PATH "%%PATH%%;%s"`, binDir)
		}
		return &st, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	targetDir := filepath.Join(home, ".local", "bin")
	if isDirWritable("/usr/local/bin") {
		targetDir = "/usr/local/bin"
	} else {
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"mfn-bridge", "mfn"} {
		linkPath := filepath.Join(targetDir, name)
		_ = os.Remove(linkPath)
		if err := os.Symlink(exe, linkPath); err != nil {
			return nil, fmt.Errorf("创建软链接 %s 失败: %w", linkPath, err)
		}
	}
	st := CheckCLIPath()
	st.InstalledDir = targetDir
	if st.BridgeInPath == "" {
		st.BridgeInPath = filepath.Join(targetDir, "mfn-bridge")
	}
	if st.AliasMfnInPath == "" {
		st.AliasMfnInPath = filepath.Join(targetDir, "mfn")
	}
	pathEnv := os.Getenv("PATH")
	inPath := false
	for _, seg := range filepath.SplitList(pathEnv) {
		if filepath.Clean(seg) == filepath.Clean(targetDir) {
			inPath = true
			break
		}
	}
	if !inPath {
		st.NeedsShellPathHint = true
		st.PathHintCommand = fmt.Sprintf(`export PATH="%s:$PATH"`, targetDir)
	}
	return &st, nil
}

func isDirWritable(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".mfn-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
