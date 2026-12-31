package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"mfncanvas/bridge/internal/localmcp"
	"mfncanvas/bridge/internal/skillinstall"
)

func runSkill(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: mfn skill <install|status|install-cli> [--target claude|codex|cursor|antigravity|windsurf|openclaw|all]")
	}
	switch args[0] {
	case "install", "install-self":
		fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
		target := fs.String("target", "all", "目标 Agent: claude | codex | cursor | antigravity | windsurf | openclaw | all")
		server := fs.String("server", "", "可选：指定工作台服务域名")
		if err := fs.Parse(args[1:]); err != nil {
			return badArgs("%v", err)
		}
		store, _ := openStore()
		results, err := skillinstall.InstallSkillPack(ctx, store, "", *target, *server)
		if err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{"installed": results})
		}
		if opts.Quiet {
			for _, r := range results {
				fmt.Println(r.SkillDir)
			}
			return nil
		}
		for _, r := range results {
			fmt.Printf("已安装 Skill (%s v%s, %d 个文件, 来源=%s): %s\n", r.Target, r.Version, r.FilesCount, r.Source, r.SkillDir)
		}
		return nil
	case "install-cli":
		st, err := skillinstall.InstallCLIPath()
		if err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(st)
		}
		fmt.Printf("已安装 mfn-bridge 与短命令 mfn 到目录: %s\n", st.InstalledDir)
		if st.NeedsShellPathHint {
			fmt.Printf("请将目录加入 PATH:\n  %s\n", st.PathHintCommand)
		}
		return nil
	case "status":
		statuses, err := skillinstall.DetectAgents("")
		if err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{"agents": statuses, "cli": skillinstall.CheckCLIPath()})
		}
		tw := newTabWriter()
		fmt.Fprintln(tw, "AGENT\t本机检测到\tSKILL 状态\tMCP 状态\tSKILL 目录")
		for _, s := range statuses {
			skillText := "未安装"
			if s.SkillInstalled {
				skillText = "v" + s.SkillVersion
			}
			mcpText := "-"
			if s.MCPSupported {
				if s.MCPConfigured {
					mcpText = "已配置 (" + skillinstall.MCPServerKey + ")"
				} else {
					mcpText = "未配置"
				}
			}
			fmt.Fprintf(tw, "%s\t%v\t%s\t%s\t%s\n", s.Name, s.Detected, skillText, mcpText, s.SkillDir)
		}
		_ = tw.Flush()
		return nil
	default:
		return badArgs("未知 skill 子命令: %s（可选：install | status | install-cli）", args[0])
	}
}

func runMCP(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	transportMode := fs.String("transport", "stdio", "MCP 传输模式: stdio（默认）| http")
	addr := fs.String("addr", localmcp.DefaultHTTPAddr, "HTTP 模式监听地址（仅允许纯 IP Loopback：127.0.0.1 或 ::1）")
	path := fs.String("path", localmcp.DefaultHTTPPath, "HTTP 模式路由路径（默认 /mcp）")
	authToken := fs.String("auth-token", "", "HTTP 模式 Bearer Token（留空自动持久化至 ~/.mfn-bridge/local_mcp_token）")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(*transportMode)) {
	case "", "stdio":
		return localmcp.ServeStdio(ctx, store)
	case "http", "streamable-http", "streamable_http":
		return localmcp.ServeHTTP(ctx, store, *addr, *path, *authToken)
	default:
		return badArgs("不支持的 --transport 值: %s（仅支持 stdio | http）", *transportMode)
	}
}

func runMCPConfig(args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("mcp-config", flag.ContinueOnError)
	installTarget := fs.String("install", "", "直接写入目标 Agent 的 MCP 配置：claude | codex | cursor | antigravity | windsurf | all")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "mfn-bridge"
	}
	target := strings.TrimSpace(*installTarget)
	if target != "" {
		if strings.EqualFold(target, "all") {
			written := map[string]string{}
			for _, a := range skillinstall.SupportedAgents() {
				if !a.MCPSupported {
					continue
				}
				if p, iErr := skillinstall.InstallMCPConfig("", a.ID, exe); iErr == nil {
					written[a.ID] = p
				}
			}
			if opts.JSON {
				return printJSON(map[string]any{"ok": true, "written": written})
			}
			for id, p := range written {
				fmt.Printf("已为 %s 写入 MCP 配置 (%s): %s\n", id, skillinstall.MCPServerKey, p)
			}
			return nil
		}
		cfgPath, err := skillinstall.InstallMCPConfig("", target, exe)
		if err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{"ok": true, "target": target, "serverKey": skillinstall.MCPServerKey, "configPath": cfgPath})
		}
		if !opts.Quiet {
			fmt.Printf("已为 %s 写入 MCP 配置 (%s): %s\n", target, skillinstall.MCPServerKey, cfgPath)
		}
		return nil
	}
	if opts.JSON {
		return printJSON(map[string]any{
			"serverKey":  skillinstall.MCPServerKey,
			"executable": exe,
			"args":       []string{"mcp"},
			"codex":      fmt.Sprintf(`codex mcp add %s -- %q mcp`, skillinstall.MCPServerKey, exe),
			"claude":     fmt.Sprintf(`claude mcp add --scope user --transport stdio %s -- %q mcp`, skillinstall.MCPServerKey, exe),
		})
	}
	fmt.Printf("Codex CLI:\n  codex mcp add %s -- %q mcp\n\nClaude Code:\n  claude mcp add --scope user --transport stdio %s -- %q mcp\n\n也可直接一键无损合并写入：\n  mfn mcp-config --install <claude|codex|cursor|antigravity|windsurf|all>\n",
		skillinstall.MCPServerKey, exe, skillinstall.MCPServerKey, exe)
	return nil
}
