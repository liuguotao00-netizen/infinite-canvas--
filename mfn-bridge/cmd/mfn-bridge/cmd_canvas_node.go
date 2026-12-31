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

func runCanvasNode(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: mfn canvas node <get|add|update|delete>")
	}
	switch args[0] {
	case "get":
		return runCanvasNodeGet(ctx, args[1:], opts)
	case "add":
		return runCanvasNodeAdd(ctx, args[1:], opts)
	case "update":
		return runCanvasNodeUpdate(ctx, args[1:], opts)
	case "delete", "rm":
		return runCanvasNodeDelete(ctx, args[1:], opts)
	default:
		return badArgs("未知 canvas node 子命令: %s", args[0])
	}
}

func resolveCanvasAndNodeArgs(homeDir string, positional []string) (string, string, error) {
	switch len(positional) {
	case 1:
		cid := cloudapi.ResolveCanvasID(homeDir, "")
		if cid == "" {
			return "", "", badArgs("未指定画布 ID（请传入 <canvasId> <nodeId> 或先执行 `mfn canvas use <canvasId>`）")
		}
		return cid, strings.TrimSpace(positional[0]), nil
	case 2:
		return strings.TrimSpace(positional[0]), strings.TrimSpace(positional[1]), nil
	default:
		return "", "", badArgs("需要提供 <nodeId>（或 <canvasId> <nodeId>）")
	}
}

func runCanvasNodeGet(ctx context.Context, args []string, opts outputOpts) error {
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	canvasID, nodeID, err := resolveCanvasAndNodeArgs(store.Dir(), args)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/canvases/%s?nodeId=%s", url.PathEscape(canvasID), url.QueryEscape(nodeID))
	raw, err := client.DoRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res struct {
		CanvasID string         `json:"canvasId"`
		Revision int64          `json:"revision"`
		Node     map[string]any `json:"node"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(strFromMap(res.Node, "content"))
		return nil
	}
	fmt.Printf("节点: %s (%s) | 类型=%s | rev=%d\n", strFromMap(res.Node, "title"), strFromMap(res.Node, "id"), strFromMap(res.Node, "type"), res.Revision)
	if rid := strFromMap(res.Node, "resourceId"); rid != "" {
		fmt.Printf("资源 ID: %s\n", rid)
	}
	if content := strFromMap(res.Node, "content"); content != "" {
		fmt.Printf("\n%s\n", content)
	}
	return nil
}

func runCanvasNodeAdd(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas node add", flag.ContinueOnError)
	nodeID := fs.String("id", "", "可选：指定节点 ID")
	nodeType := fs.String("type", "", "13 类一等节点类型：image | panorama | text | config | video | audio | colorgrade | media-conversion | director | group | note | character | product")
	title := fs.String("title", "", "节点标题")
	content := fs.String("content", "", "节点文本或提示词内容（传 - 从 stdin 读取）")
	contentFile := fs.String("content-file", "", "从本地文件读取文本内容")
	metadataRaw := fs.String("metadata", "", "可选：节点扩展 metadata JSON 对象")
	resourceID := fs.String("resource", "", "绑定已存在的云端 resourceId")
	uploadPath := fs.String("upload", "", "自动上传本地文件并绑定到该节点")
	afterNode := fs.String("after", "", "排版到指定节点右侧")
	connectFrom := fs.String("connect-from", "", "创建节点后自动建立一条来自该节点的连线")
	autoLayout := fs.Bool("auto-layout", false, "自动计算不重叠位置（未传 x/y 时默认开启）")
	xPos := fs.Float64("x", 0, "可选：显式 X 坐标")
	yPos := fs.Float64("y", 0, "可选：显式 Y 坐标")
	width := fs.Float64("width", 0, "可选：节点宽度")
	height := fs.Float64("height", 0, "可选：节点高度")
	rev := fs.Int64("rev", 0, "可选：显式 expectedRevision")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	kind := strings.TrimSpace(*nodeType)
	if kind != "" && !protocol.IsValidCanvasNodeType(kind) {
		return badArgs("不支持的画布节点类型 %q（允许的 13 类节点：%s）", kind, strings.Join(protocol.ValidCanvasNodeTypes, " | "))
	}

	var metaMap map[string]any
	if strings.TrimSpace(*metadataRaw) != "" {
		parsedMeta, err := parseJSONObjectSource(*metadataRaw, "")
		if err != nil {
			return err
		}
		metaMap = parsedMeta
	}

	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicitCanvas := ""
	if fs.NArg() > 0 {
		explicitCanvas = fs.Arg(0)
	}
	canvasID := cloudapi.ResolveCanvasID(store.Dir(), explicitCanvas)
	if canvasID == "" {
		return badArgs("未指定画布 ID（可传参或先运行 `mfn canvas use <canvasId>`）")
	}

	resolvedResourceID := strings.TrimSpace(*resourceID)
	if strings.TrimSpace(*uploadPath) != "" {
		var uploaded map[string]any
		if err := client.UploadMultipart(ctx, "/resources/upload", "file", *uploadPath, nil, &uploaded); err != nil {
			return err
		}
		resolvedResourceID = strFromMap(uploaded, "id")
	}
	bodyText, err := readContentSource(*content, *contentFile)
	if err != nil {
		return err
	}

	op := map[string]any{
		"type":  "add_node",
		"title": strings.TrimSpace(*title),
	}
	if kind != "" {
		op["nodeType"] = kind
	}
	if strings.TrimSpace(*nodeID) != "" {
		op["nodeId"] = strings.TrimSpace(*nodeID)
	}
	if bodyText != "" {
		op["content"] = bodyText
	}
	if len(metaMap) > 0 {
		op["metadata"] = metaMap
	}
	if resolvedResourceID != "" {
		op["resourceId"] = resolvedResourceID
	}
	if strings.TrimSpace(*afterNode) != "" {
		op["afterNodeId"] = strings.TrimSpace(*afterNode)
	}
	if strings.TrimSpace(*connectFrom) != "" {
		op["connectFrom"] = strings.TrimSpace(*connectFrom)
	}
	if *width > 0 {
		op["width"] = *width
	}
	if *height > 0 {
		op["height"] = *height
	}
	hasXY := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "x" || f.Name == "y" {
			hasXY = true
		}
	})
	if hasXY && !*autoLayout {
		op["position"] = map[string]any{"x": *xPos, "y": *yPos}
	}

	raw, err := client.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(canvasID)+"/ops", map[string]any{
		"expectedRevision": *rev,
		"ops":              []map[string]any{op},
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res map[string]any
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(strFromMap(res, "revision"))
		return nil
	}
	fmt.Printf("已在画布 %s 新增节点（rev=%s）\n", canvasID, strFromMap(res, "revision"))
	return nil
}

func runCanvasNodeUpdate(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas node update", flag.ContinueOnError)
	title := fs.String("title", "", "新标题")
	content := fs.String("content", "", "新正文（传 - 从 stdin 读取）")
	contentFile := fs.String("content-file", "", "从文件读取新正文")
	metadataRaw := fs.String("metadata", "", "要合并更新的 metadata JSON 对象")
	xPos := fs.Float64("x", 0, "新 X 坐标")
	yPos := fs.Float64("y", 0, "新 Y 坐标")
	width := fs.Float64("width", 0, "新宽度")
	height := fs.Float64("height", 0, "新高度")
	rev := fs.Int64("rev", 0, "可选：expectedRevision")
	if err := parseCommandArgs(fs, args, 2); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	canvasID, nodeID, err := resolveCanvasAndNodeArgs(store.Dir(), fs.Args())
	if err != nil {
		return err
	}
	bodyText, err := readContentSource(*content, *contentFile)
	if err != nil {
		return err
	}
	op := map[string]any{
		"type":   "update_node",
		"nodeId": nodeID,
	}
	patch := map[string]any{}
	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	if setFlags["title"] {
		patch["title"] = *title
	}
	if setFlags["content"] || setFlags["content-file"] {
		patch["content"] = bodyText
	}
	if setFlags["metadata"] {
		metaMap, err := parseJSONObjectSource(*metadataRaw, "")
		if err != nil {
			return err
		}
		patch["metadata"] = metaMap
	}
	if setFlags["x"] || setFlags["y"] {
		position := map[string]any{}
		if setFlags["x"] {
			position["x"] = *xPos
		}
		if setFlags["y"] {
			position["y"] = *yPos
		}
		patch["position"] = position
	}
	if setFlags["width"] && *width > 0 {
		patch["width"] = *width
	}
	if setFlags["height"] && *height > 0 {
		patch["height"] = *height
	}
	op["patch"] = patch
	raw, err := client.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(canvasID)+"/ops", map[string]any{
		"expectedRevision": *rev,
		"ops":              []map[string]any{op},
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res map[string]any
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(strFromMap(res, "revision"))
		return nil
	}
	fmt.Printf("已更新节点 %s（rev=%s）\n", nodeID, strFromMap(res, "revision"))
	return nil
}

func runCanvasNodeDelete(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas node delete", flag.ContinueOnError)
	rev := fs.Int64("rev", 0, "可选：expectedRevision")
	if err := parseCommandArgs(fs, args, 2); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	canvasID, nodeID, err := resolveCanvasAndNodeArgs(store.Dir(), fs.Args())
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(canvasID)+"/ops", map[string]any{
		"expectedRevision": *rev,
		"ops": []map[string]any{
			{"type": "delete_node", "nodeId": nodeID},
		},
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res map[string]any
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(strFromMap(res, "revision"))
		return nil
	}
	fmt.Printf("已删除节点 %s（rev=%s）\n", nodeID, strFromMap(res, "revision"))
	return nil
}
