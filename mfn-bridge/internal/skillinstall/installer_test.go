package skillinstall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSkillPackSixAgentsOfflineAndDetect(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".cursor"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".codeium", "windsurf"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".gemini", "antigravity"), 0o755)

	if len(SupportedAgents()) != 6 {
		t.Fatalf("expected 6 supported agents, got %d", len(SupportedAgents()))
	}

	results, err := InstallSkillPack(context.Background(), nil, home, "all", "https://your-meifannao-domain")
	if err != nil {
		t.Fatalf("InstallSkillPack failed: %v", err)
	}
	if len(results) != 6 {
		t.Fatalf("expected 6 install results, got %d", len(results))
	}
	for _, r := range results {
		if filepath.Base(r.SkillDir) != "mfn-bridge" {
			t.Fatalf("skill dir basename must be mfn-bridge, got %s", r.SkillDir)
		}
	}

	statuses, err := DetectAgents(home)
	if err != nil {
		t.Fatalf("DetectAgents failed: %v", err)
	}
	byID := map[string]AgentStatus{}
	for _, st := range statuses {
		byID[st.ID] = st
	}
	for _, id := range []string{"claude", "cursor", "windsurf", "antigravity"} {
		st, ok := byID[id]
		if !ok || !st.Detected || !st.SkillInstalled || st.SkillVersion != BundleVersion {
			t.Fatalf("unexpected status for %s: %#v", id, st)
		}
	}

	// 验证离线技能包包含 13 类节点 note 及权威单源工具名，无虚构工具名
	bundle := offlineSkillBundle("https://studio.meifannao.cn")
	var allText strings.Builder
	for _, f := range bundle.Files {
		allText.WriteString(f.Content)
		allText.WriteByte('\n')
	}
	joined := allText.String()
	for _, must := range []string{"note", "list_models", "anchor_card_search", "place_anchor_card", "get_canvas_summary"} {
		if !strings.Contains(joined, must) {
			t.Fatalf("offline skill bundle missing token %q", must)
		}
	}
	for _, forbidden := range []string{"catalog_models", "anchor_card_get", "anchor_card_place"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("offline skill bundle still contains fictional tool %q", forbidden)
		}
	}
}

func TestInstallMCPConfigIdempotentMergeJSONAndCodexTOML(t *testing.T) {
	home := t.TempDir()

	// 1) JSON 无损合并（保留既有 MCP 服务，注册键名为 mfncanvas，覆盖 Claude / Cursor / Antigravity / Windsurf）
	cursorDir := filepath.Join(home, ".cursor")
	_ = os.MkdirAll(cursorDir, 0o755)
	_ = os.WriteFile(filepath.Join(cursorDir, "mcp.json"), []byte(`{"mcpServers":{"other":{"command":"other-bin"}}}`), 0o600)

	for _, target := range []string{"claude", "cursor", "antigravity", "windsurf"} {
		cfgPath, err := InstallMCPConfig(home, target, "/usr/local/bin/mfn-bridge")
		if err != nil {
			t.Fatalf("InstallMCPConfig %s failed: %v", target, err)
		}
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		servers := doc["mcpServers"].(map[string]any)
		entry, ok := servers["mfncanvas"].(map[string]any)
		if !ok {
			t.Fatalf("mfncanvas key missing for %s: %s", target, string(raw))
		}
		if entry["command"] != "/usr/local/bin/mfn-bridge" {
			t.Fatalf("unexpected command for %s: %#v", target, entry)
		}
		if target == "cursor" {
			if _, keep := servers["other"]; !keep {
				t.Fatalf("existing server entry lost in cursor mcp.json: %s", string(raw))
			}
		}
	}

	// 2) Codex CLI TOML 节幂等合并（不破坏前后其他 TOML 节）
	codexDir := filepath.Join(home, ".codex")
	_ = os.MkdirAll(codexDir, 0o755)
	initialTOML := "model = \"gpt-5\"\n\n[mcp_servers.existing]\ncommand = \"foo\"\n\n[shell_environment_policy]\ninherit = \"all\"\n"
	_ = os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(initialTOML), 0o600)

	codexPath, err := InstallMCPConfig(home, "codex", "/usr/local/bin/mfn-bridge")
	if err != nil {
		t.Fatalf("InstallMCPConfig codex #1 failed: %v", err)
	}
	// 第二次使用新路径覆盖，验证幂等且只存在唯一一个 [mcp_servers.mfncanvas] 节
	if _, err := InstallMCPConfig(home, "codex", "/opt/bin/mfn-bridge"); err != nil {
		t.Fatalf("InstallMCPConfig codex #2 failed: %v", err)
	}
	tomlBytes, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	tomlText := string(tomlBytes)
	if strings.Count(tomlText, "[mcp_servers.mfncanvas]") != 1 {
		t.Fatalf("expected exactly 1 [mcp_servers.mfncanvas] section:\n%s", tomlText)
	}
	if !strings.Contains(tomlText, `command = "/opt/bin/mfn-bridge"`) || !strings.Contains(tomlText, `args = ["mcp"]`) {
		t.Fatalf("updated command/args missing in config.toml:\n%s", tomlText)
	}
	if !strings.Contains(tomlText, "[mcp_servers.existing]") || !strings.Contains(tomlText, "[shell_environment_policy]") {
		t.Fatalf("existing TOML sections must be preserved:\n%s", tomlText)
	}

	statuses, err := DetectAgents(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range statuses {
		if st.MCPSupported && !st.MCPConfigured {
			t.Fatalf("expected MCPConfigured=true for %s", st.ID)
		}
	}
}
