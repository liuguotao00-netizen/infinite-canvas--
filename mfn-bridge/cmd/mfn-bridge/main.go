package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/skillinstall"
)

const version = skillinstall.BundleVersion

func main() {
	opts, rawArgs := extractGlobalFlags(os.Args[1:])
	if len(rawArgs) < 1 {
		printUsage()
		os.Exit(cloudapi.ExitInvalidArgs)
	}
	cmd := rawArgs[0]
	args := rawArgs[1:]
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "help", "--help", "-h":
		printUsage()
	case "version", "--version", "-v":
		if opts.JSON {
			err = printJSON(map[string]any{"version": version, "os": runtime.GOOS, "arch": runtime.GOARCH})
		} else {
			fmt.Printf("mfn-bridge %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		}
	case "login":
		err = runLogin(ctx, args, opts)
	case "logout":
		err = runLogout(ctx, args, opts)
	case "account":
		err = runAccount(ctx, args, opts)
	case "whoami":
		err = runWhoAmI(ctx, opts)
	case "balance":
		err = runBalance(ctx, opts)
	case "context":
		err = runContext(args, opts)
	case "canvas":
		err = runCanvas(ctx, args, opts)
	case "resource":
		err = runResource(ctx, args, opts)
	case "asset":
		err = runAsset(ctx, args, opts)
	case "model":
		err = runModel(ctx, args, opts)
	case "task":
		err = runTask(ctx, args, opts)
	case "tool", "tools":
		err = runTool(ctx, args, opts)
	case "skill":
		err = runSkill(ctx, args, opts)
	case "mcp":
		err = runMCP(ctx, args)
	case "mcp-config":
		err = runMCPConfig(args, opts)
	case "start":
		err = runDaemon(ctx, false)
	case "desktop-serve":
		err = runDaemon(ctx, true)
	case "comfy-worker":
		err = runComfyWorker(ctx, args)
	case "status":
		err = runStatus(opts)
	case "doctor":
		err = runDoctor(ctx, opts)
	case "update":
		err = runUpdate(ctx, args, opts)
	default:
		printUsage()
		os.Exit(cloudapi.ExitInvalidArgs)
	}
	if err != nil {
		code := cloudapi.ExitCodeOf(err)
		if opts.JSON {
			_ = printJSON(map[string]any{"error": err.Error(), "exitCode": code})
		} else {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		}
		os.Exit(code)
	}
}

func printUsage() {
	fmt.Println(`mfn-bridge (mfn) - 没烦恼无限画布本地桥接与云端工作台 CLI (v2.1.0)

全局选项:
  --json                                输出结构化 JSON（供脚本与 AI Agent 解析）
  -q, --quiet                           仅输出核心 ID 或数值（适合 shell 变量捕获）

账号与上下文:
  mfn login [--server <https://domain>] [--name <设备名>] [--no-browser]
  mfn logout [--remote]                 清除本地绑定（--remote 同步吊销云端授权）
  mfn whoami / mfn account whoami       查看当前登录账号、设备、算力余额与功能开关
  mfn balance / mfn account balance     查看当前可用算力积分与冻结积分
  mfn context <show|clear>              查看或重置默认画布 ID 与外部协作会话 ID

画布与 13 类一等节点:
  mfn canvas list [--search kw] [--page 1] [--limit 20]
  mfn canvas create --title <标题> [--desc <说明>] [--use]
  mfn canvas use <canvasId>
  mfn canvas get [canvasId] [--summary | --full] [--out file]
  mfn canvas node get [canvasId] <nodeId>
  mfn canvas node add [canvasId] --type <image|panorama|text|config|video|audio|colorgrade|media-conversion|director|group|note|character|product>
                      --title <标题> [--content "..."] [--content-file f] [--upload file] [--resource resId]
                      [--metadata '{...}'] [--after nodeId] [--connect-from nodeId] [--auto-layout] [--rev N]
  mfn canvas node update [canvasId] <nodeId> [--title "..."] [--content "..."] [--content-file f] [--metadata '{...}']
  mfn canvas node delete [canvasId] <nodeId> [--rev N]
  mfn canvas connect [canvasId] --from <nodeA> --to <nodeB> [--rev N]
  mfn canvas disconnect [canvasId] --from <nodeA> --to <nodeB> [--id <edgeId>] [--rev N]
  mfn canvas batch [canvasId] --file <ops.json|-> [--rev N]

单源外部平台工具（零退化知识库、角色/商品卡、受控生图/生视频提案）:
  mfn tool list
  mfn tool query --name <toolName> [--args '{...}'] [--args-file f] [--canvas id]
  mfn tool propose --name <toolName> [--args '{...}'] [--args-file f] [--canvas id] [--budget N]
  mfn tool work [canvasId] [--op read|propose|acknowledge] [--payload '{...}']

资源、素材、模型与任务:
  mfn resource list [--kind image|video|audio|file] [--limit 20]
  mfn resource get <resourceId>
  mfn resource download <resourceId> [-o <dir|file>]
  mfn resource upload <localFile> [--kind image|video|audio|file]
  mfn asset [list] [--limit 20]
  mfn model list [--capability text|image|video|audio] [--search kw]
  mfn model schema <modelId>
  mfn task get <taskId> [--wait] [--interval 3s] [--timeout 10m]

Agent 武装、MCP、守护进程与共享算力桥:
  mfn skill install [--target <claude|codex|cursor|antigravity|windsurf|openclaw|all>] [--server <url>]
  mfn skill status / mfn skill install-cli
  mfn mcp [--transport stdio|http] [--addr 127.0.0.1:8765] [--path /mcp] [--auth-token <token>]
                                        以 stdio 或纯 IP Loopback 零信任 HTTP 暴露统一精简 MCP 工具面
  mfn mcp-config [--install <claude|codex|cursor|antigravity|windsurf>]
  mfn start / desktop-serve / comfy-worker / status / doctor / update / version`)
}

func openStore() (*identity.Store, error) {
	return identity.NewStore(identity.DefaultDir())
}
