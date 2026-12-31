package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"mfncanvas/bridge/internal/cloudapi"
)

func runCanvas(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: mfn canvas <list|create|use|get|node|connect|disconnect|batch>")
	}
	switch args[0] {
	case "list", "ls":
		return runCanvasList(ctx, args[1:], opts)
	case "create", "new":
		return runCanvasCreate(ctx, args[1:], opts)
	case "use":
		return runCanvasUse(args[1:], opts)
	case "get":
		return runCanvasGet(ctx, args[1:], opts)
	case "node":
		return runCanvasNode(ctx, args[1:], opts)
	case "connect":
		return runCanvasConnect(ctx, args[1:], opts)
	case "disconnect":
		return runCanvasDisconnect(ctx, args[1:], opts)
	case "batch":
		return runCanvasBatch(ctx, args[1:], opts)
	default:
		return badArgs("未知 canvas 子命令: %s", args[0])
	}
}

func runCanvasList(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas list", flag.ContinueOnError)
	search := fs.String("search", "", "按标题搜索")
	page := fs.Int("page", 1, "页码")
	limit := fs.Int("limit", 20, "数量上限")
	if err := parseCommandArgs(fs, args, 0); err != nil {
		return badArgs("%v", err)
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if s := strings.TrimSpace(*search); s != "" {
		q.Set("search", s)
	}
	if *page > 0 {
		q.Set("page", strconv.Itoa(*page))
	}
	if *limit > 0 {
		q.Set("limit", strconv.Itoa(*limit))
	}
	path := "/canvases"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res struct {
		Canvases []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			Revision  int64  `json:"revision"`
			NodeCount int    `json:"nodeCount"`
			UpdatedAt string `json:"updatedAt"`
		} `json:"canvases"`
		Total int64 `json:"total"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		for _, c := range res.Canvases {
			fmt.Println(c.ID)
		}
		return nil
	}
	if len(res.Canvases) == 0 {
		fmt.Println("暂无画布。")
		return nil
	}
	tw := newTabWriter()
	fmt.Fprintln(tw, "CANVAS ID\t标题\t节点数\tREV\t更新时间")
	for _, c := range res.Canvases {
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\n", c.ID, truncateDisplay(c.Title, 32), c.NodeCount, c.Revision, c.UpdatedAt)
	}
	_ = tw.Flush()
	return nil
}

func runCanvasCreate(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas create", flag.ContinueOnError)
	title := fs.String("title", "", "画布标题")
	desc := fs.String("desc", "", "画布描述")
	use := fs.Bool("use", false, "创建后设为默认画布")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	t := strings.TrimSpace(*title)
	if t == "" && fs.NArg() > 0 {
		t = strings.TrimSpace(fs.Arg(0))
	}
	if t == "" {
		return badArgs("请指定 --title <画布标题>")
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/canvases", map[string]any{
		"title":       t,
		"description": strings.TrimSpace(*desc),
	})
	if err != nil {
		return err
	}
	var created map[string]any
	_ = json.Unmarshal(raw, &created)
	id := strFromMap(created, "id")
	if *use && id != "" {
		wc := cloudapi.LoadContext(store.Dir())
		wc.DefaultCanvasID = id
		_ = cloudapi.SaveContext(store.Dir(), wc)
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	if opts.Quiet {
		fmt.Println(id)
		return nil
	}
	fmt.Printf("已创建画布: %s (%s) rev=%s\n", strFromMap(created, "title"), id, strFromMap(created, "revision"))
	if *use {
		fmt.Println("已设为当前默认画布。")
	}
	return nil
}

func runCanvasUse(args []string, opts outputOpts) error {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return badArgs("用法: mfn canvas use <canvasId>")
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	id := strings.TrimSpace(args[0])
	wc := cloudapi.LoadContext(store.Dir())
	wc.DefaultCanvasID = id
	if err := cloudapi.SaveContext(store.Dir(), wc); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(map[string]any{"defaultCanvasId": id})
	}
	if opts.Quiet {
		fmt.Println(id)
		return nil
	}
	fmt.Printf("默认画布已切换为: %s\n", id)
	return nil
}

func runCanvasGet(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas get", flag.ContinueOnError)
	summary := fs.Bool("summary", false, "摘要模式（默认）")
	full := fs.Bool("full", false, "全量模式（导出完整节点与连线）")
	outFile := fs.String("out", "", "将 JSON 写入指定文件")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if fs.NArg() > 0 {
		explicit = fs.Arg(0)
	}
	canvasID := cloudapi.ResolveCanvasID(store.Dir(), explicit)
	if canvasID == "" {
		return badArgs("未指定画布 ID（可传参或先运行 `mfn canvas use <canvasId>`）")
	}
	mode := "summary"
	if *full && !*summary {
		mode = "full"
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/canvases/"+url.PathEscape(canvasID)+"?mode="+mode, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*outFile) != "" {
		if err := os.WriteFile(*outFile, raw, 0o644); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{"canvasId": canvasID, "mode": mode, "out": *outFile})
		}
		if !opts.Quiet {
			fmt.Printf("已导出画布 %s (%s) 到 %s\n", canvasID, mode, *outFile)
		}
		return nil
	}
	if opts.JSON || mode == "full" {
		return printRawJSON(raw)
	}
	var res struct {
		ID              string           `json:"id"`
		Title           string           `json:"title"`
		Revision        int64            `json:"revision"`
		NodeCount       int              `json:"nodeCount"`
		ConnectionCount int              `json:"connectionCount"`
		Nodes           []map[string]any `json:"nodes"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(res.ID)
		return nil
	}
	fmt.Printf("画布: %s (%s) | rev=%d | 节点=%d | 连线=%d\n", res.Title, res.ID, res.Revision, res.NodeCount, res.ConnectionCount)
	if len(res.Nodes) > 0 {
		tw := newTabWriter()
		fmt.Fprintln(tw, "NODE ID\t类型\t标题\t资源/摘要")
		for _, n := range res.Nodes {
			extra := strFromMap(n, "resourceId")
			if extra == "" {
				extra = truncateDisplay(strFromMap(n, "content"), 48)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				strFromMap(n, "id"),
				strFromMap(n, "type"),
				truncateDisplay(strFromMap(n, "title"), 24),
				extra,
			)
		}
		_ = tw.Flush()
	}
	return nil
}

func runCanvasConnect(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas connect", flag.ContinueOnError)
	fromID := fs.String("from", "", "源节点 ID")
	toID := fs.String("to", "", "目标节点 ID")
	rev := fs.Int64("rev", 0, "可选：expectedRevision")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	if strings.TrimSpace(*fromID) == "" || strings.TrimSpace(*toID) == "" {
		return badArgs("用法: mfn canvas connect [canvasId] --from <nodeA> --to <nodeB>")
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if fs.NArg() > 0 {
		explicit = fs.Arg(0)
	}
	canvasID := cloudapi.ResolveCanvasID(store.Dir(), explicit)
	if canvasID == "" {
		return badArgs("未指定画布 ID")
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(canvasID)+"/ops", map[string]any{
		"expectedRevision": *rev,
		"ops": []map[string]any{
			{"type": "connect_nodes", "fromNodeId": strings.TrimSpace(*fromID), "toNodeId": strings.TrimSpace(*toID)},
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
	fmt.Printf("已连线 %s -> %s（rev=%s）\n", *fromID, *toID, strFromMap(res, "revision"))
	return nil
}

func runCanvasDisconnect(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas disconnect", flag.ContinueOnError)
	fromID := fs.String("from", "", "源节点 ID")
	toID := fs.String("to", "", "目标节点 ID")
	edgeID := fs.String("id", "", "可选：直接按连线 ID 删除")
	rev := fs.Int64("rev", 0, "可选：expectedRevision")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	cleanEdge := strings.TrimSpace(*edgeID)
	cleanFrom := strings.TrimSpace(*fromID)
	cleanTo := strings.TrimSpace(*toID)
	if cleanEdge == "" && (cleanFrom == "" || cleanTo == "") {
		return badArgs("用法: mfn canvas disconnect [canvasId] --from <nodeA> --to <nodeB> 或 --id <connectionId>")
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if fs.NArg() > 0 {
		explicit = fs.Arg(0)
	}
	canvasID := cloudapi.ResolveCanvasID(store.Dir(), explicit)
	if canvasID == "" {
		return badArgs("未指定画布 ID")
	}
	op := map[string]any{"type": "disconnect_nodes"}
	if cleanEdge != "" {
		op["connectionId"] = cleanEdge
	}
	if cleanFrom != "" && cleanTo != "" {
		op["fromNodeId"] = cleanFrom
		op["toNodeId"] = cleanTo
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
	if cleanEdge != "" {
		fmt.Printf("已断开连线 %s（rev=%s）\n", cleanEdge, strFromMap(res, "revision"))
	} else {
		fmt.Printf("已断开连线 %s -> %s（rev=%s）\n", cleanFrom, cleanTo, strFromMap(res, "revision"))
	}
	return nil
}

func runCanvasBatch(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("canvas batch", flag.ContinueOnError)
	filePath := fs.String("file", "", "包含 ops 数组的 JSON 文件路径（传 - 从 stdin 读取）")
	rev := fs.Int64("rev", 0, "可选：覆盖 expectedRevision")
	if err := parseCommandArgs(fs, args, 1); err != nil {
		return badArgs("%v", err)
	}
	if strings.TrimSpace(*filePath) == "" {
		return badArgs("请指定 --file <ops.json|->")
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if fs.NArg() > 0 {
		explicit = fs.Arg(0)
	}
	canvasID := cloudapi.ResolveCanvasID(store.Dir(), explicit)
	if canvasID == "" {
		return badArgs("未指定画布 ID")
	}
	text, err := readContentSource("", *filePath)
	if err != nil {
		return err
	}
	var payload struct {
		ExpectedRevision int64            `json:"expectedRevision"`
		Ops              []map[string]any `json:"ops"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		var arr []map[string]any
		if arrErr := json.Unmarshal([]byte(text), &arr); arrErr != nil {
			return badArgs("解析批量操作 JSON 失败: %v", err)
		}
		payload.Ops = arr
	}
	if *rev > 0 {
		payload.ExpectedRevision = *rev
	}
	if len(payload.Ops) == 0 {
		return badArgs("ops 不能为空")
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(canvasID)+"/ops", payload)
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
	fmt.Printf("批量操作成功: applied=%s rev=%s\n", strFromMap(res, "applied"), strFromMap(res, "revision"))
	return nil
}
