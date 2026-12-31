package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/protocol"
)

func runTool(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: mfn tool <list|query|propose|work>")
	}
	switch args[0] {
	case "list", "ls":
		return runToolList(ctx, args[1:], opts)
	case "query":
		return runToolInvoke(ctx, true, args[1:], opts)
	case "propose":
		return runToolInvoke(ctx, false, args[1:], opts)
	case "work":
		return runToolWork(ctx, args[1:], opts)
	default:
		return badArgs("未知 tool 子命令: %s（可选：list | query | propose | work）", args[0])
	}
}

func runToolList(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("tool list", flag.ContinueOnError)
	domain := fs.String("domain", "", "按工具域过滤：read | vision | prepare | canvas_write | media")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/tools", nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}

	var wrapped struct {
		Tools []map[string]any `json:"tools"`
	}
	tools := wrapped.Tools
	if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Tools) > 0 {
		tools = wrapped.Tools
	} else {
		_ = json.Unmarshal(raw, &tools)
	}
	filterDom := strings.ToLower(strings.TrimSpace(*domain))
	tw := newTabWriter()
	fmt.Fprintln(tw, "TOOL NAME\t域\t模式\t说明")
	for _, t := range tools {
		dom := strFromMap(t, "domain")
		if filterDom != "" && !strings.EqualFold(dom, filterDom) {
			continue
		}
		name := strFromMap(t, "name")
		if opts.Quiet {
			fmt.Println(name)
			continue
		}
		mode := "propose"
		if pol, ok := t["policy"].(map[string]any); ok {
			if ro, _ := pol["readOnly"].(bool); ro {
				mode = "query"
			}
		} else if dom == "read" || dom == "vision" {
			mode = "query"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, dom, mode, truncateDisplay(strFromMap(t, "description"), 44))
	}
	if !opts.Quiet {
		_ = tw.Flush()
	}
	return nil
}

func runToolInvoke(ctx context.Context, readOnly bool, args []string, opts outputOpts) error {
	cmdLabel := "tool propose"
	if readOnly {
		cmdLabel = "tool query"
	}
	fs := flag.NewFlagSet(cmdLabel, flag.ContinueOnError)
	name := fs.String("name", "", "单源外部工具名称（如 knowledge_search / place_anchor_card / generate_image）")
	argsInline := fs.String("args", "", "工具输入参数 JSON 对象（传 - 从 stdin 读取）")
	argsFile := fs.String("args-file", "", "包含工具输入参数 JSON 对象的文件路径")
	canvasID := fs.String("canvas", "", "画布项目 ID（省略时自动使用本地默认画布）")
	conversationID := fs.String("conversation", "", "协作会话 ID（省略时自动复用本地默认会话）")
	callID := fs.String("call-id", "", "可选幂等调用 ID")
	budget := fs.Float64("budget", 0, "可选单轮积分预算收紧上限")
	maxTasks := fs.Int("max-tasks", 0, "可选最大媒体任务数上限")
	maxVideoSec := fs.Int("max-video-sec", 0, "可选最大视频秒数上限")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	toolName := strings.TrimSpace(*name)
	if toolName == "" && fs.NArg() > 0 {
		toolName = strings.TrimSpace(fs.Arg(0))
	}
	if toolName == "" {
		return badArgs("请通过 --name <toolName> 指定要调用的平台工具名")
	}
	toolArgs, err := parseJSONObjectSource(*argsInline, *argsFile)
	if err != nil {
		return err
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	pid := cloudapi.ResolveCanvasID(store.Dir(), *canvasID)
	convID := cloudapi.EnsureConversationID(store.Dir(), *conversationID)
	cid := strings.TrimSpace(*callID)
	if cid == "" {
		cid, _ = protocol.GenerateOpaqueToken("call_", 10)
	}
	payload := map[string]any{
		"projectId":      pid,
		"conversationId": convID,
		"execution":      "mfn-bridge-cli",
		"callId":         cid,
		"name":           toolName,
		"args":           toolArgs,
	}
	if *budget > 0 {
		payload["budget"] = *budget
	}
	if *maxTasks > 0 {
		payload["maxGenerationTasks"] = *maxTasks
	}
	if *maxVideoSec > 0 {
		payload["maxVideoSeconds"] = *maxVideoSec
	}
	endpoint := "/tools/propose"
	if readOnly {
		endpoint = "/tools/query"
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return err
	}
	return printRawJSON(raw)
}

func runToolWork(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("tool work", flag.ContinueOnError)
	op := fs.String("op", "read", "操作类型：read | propose | acknowledge")
	canvasID := fs.String("canvas", "", "画布项目 ID")
	conversationID := fs.String("conversation", "", "协作会话 ID")
	payloadInline := fs.String("payload", "", "POST /tools/work 附加请求 JSON")
	payloadFile := fs.String("payload-file", "", "POST /tools/work 附加请求 JSON 文件")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := strings.TrimSpace(*canvasID)
	if explicit == "" && fs.NArg() > 0 {
		explicit = strings.TrimSpace(fs.Arg(0))
	}
	pid := cloudapi.ResolveCanvasID(store.Dir(), explicit)
	if pid == "" {
		return badArgs("请指定画布 ID（传参 --canvas <id> 或先运行 `mfn canvas use <id>`）")
	}
	convID := cloudapi.EnsureConversationID(store.Dir(), *conversationID)
	opNorm := strings.ToLower(strings.TrimSpace(*op))
	if opNorm == "" || opNorm == "read" {
		q := url.Values{}
		q.Set("projectId", pid)
		q.Set("conversationId", convID)
		raw, err := client.DoRaw(ctx, http.MethodGet, "/tools/work?"+q.Encode(), nil)
		if err != nil {
			return err
		}
		_ = opts
		return printRawJSON(raw)
	}
	extra, err := parseJSONObjectSource(*payloadInline, *payloadFile)
	if err != nil {
		return err
	}
	extra["op"] = opNorm
	extra["projectId"] = pid
	extra["conversationId"] = convID
	if _, ok := extra["runtime"]; !ok {
		extra["runtime"] = "external"
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/tools/work", extra)
	if err != nil {
		return err
	}
	return printRawJSON(raw)
}
