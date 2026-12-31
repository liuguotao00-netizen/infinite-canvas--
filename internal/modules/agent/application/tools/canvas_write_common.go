package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

type writeOutcome struct {
	ops            []map[string]any
	result         map[string]any
	nodeIDs        []string
	renameTo       string
	anchorCardSync *agentdto.FrozenAnchorCardSync
}

func isCanvasConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, token := range []string{"冲突", "conflict", "revision", "已存在", "已被", "已删除", "已变化", "并发"} {
		if strings.Contains(msg, token) {
			return true
		}
	}
	return false
}

func (r *Registry) applyCanvasWrite(execCtx *ExecContext, build func(projectSnapshot) (writeOutcome, error)) (map[string]any, bool, error) {
	ctx := execCtx.Ctx
	// 批量工具在同一虚拟画布快照上顺序生成操作，最后只进入一次审批/提交。
	if execCtx.batch != nil {
		outcome, err := build(cloneProjectSnapshot(execCtx.batch.project))
		if err != nil {
			return map[string]any{"ok": false, "code": "invalid_arguments", "message": err.Error()}, false, nil
		}
		result := outcome.result
		if result == nil {
			result = map[string]any{"ok": true}
		}
		if len(outcome.ops) == 0 {
			return result, false, nil
		}
		if okValue, _ := result["ok"].(bool); !okValue {
			return result, false, nil
		}
		if err := execCtx.batch.apply(outcome.ops); err != nil {
			return map[string]any{"ok": false, "code": "invalid_arguments", "errorClass": "invalid_arguments", "message": err.Error()}, false, nil
		}
		if outcome.renameTo != "" {
			execCtx.batch.renameTo = outcome.renameTo
		}
		return cloneObject(result), false, nil
	}
	// 一次工具调用可能分多步写画布（如媒体工具先建 loading 节点、再回写 taskId、最后回写成功结果）；
	// 幂等键必须按写入步骤区分，否则画布回执会把后续写入当成重复请求而跳过。
	mutationID := fmt.Sprintf("agent:%s:%s:%d", execCtx.RunID, execCtx.CallID, execCtx.mutationSeq.Add(1))
	var lastRevision int64
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		fetched, err := r.deps.canvas.GetProject(ctx, execCtx.UserID, execCtx.ProjectID)
		if err != nil {
			return classifyCanvasProjectError(ctx, err), false, nil
		}
		project := projectSnapshot{
			ID: fetched.ID, Title: fetched.Title, Revision: fetched.Revision,
			Nodes: fetched.Nodes, Connections: fetched.Connections, Raw: fetched.Raw,
		}
		lastRevision = project.Revision
		outcome, err := build(project)
		if err != nil {
			return map[string]any{"ok": false, "code": "invalid_arguments", "message": err.Error()}, false, nil
		}
		result := outcome.result
		if result == nil {
			result = map[string]any{"ok": true}
		}
		if len(outcome.ops) == 0 {
			result["revision"] = project.Revision
			return result, false, nil
		}
		if execCtx.Preview != nil {
			effects := ToolSideEffects{
				AnchorCardSync:       outcome.anchorCardSync,
				RenameConversationTo: outcome.renameTo,
			}
			if err := execCtx.Preview(project.Revision, outcome.ops, result, effects); err != nil {
				return nil, false, err
			}
			if execCtx.PreparePayment != nil {
				return result, false, nil
			}
			return map[string]any{"ok": false, "code": "waiting_approval", "message": "待用户确认，尚未执行"}, false, nil
		}
		if outcome.anchorCardSync != nil {
			if syncErr := r.applyDirectAnchorCardSync(ctx, outcome.anchorCardSync); syncErr != nil {
				return map[string]any{"ok": false, "code": "anchor_card_sync_failed", "message": syncErr.Error()}, false, nil
			}
		}
		applied, err := r.deps.canvas.ApplyOperations(ctx, execCtx.UserID, execCtx.ProjectID, mutationID, project.Revision, outcome.ops)
		if err != nil {
			lastErr = err
			if isCanvasConflict(err) {
				continue
			}
			return map[string]any{"ok": false, "code": "canvas_write_failed", "message": err.Error()}, false, nil
		}
		result["ok"] = true
		result["revision"] = applied.Revision
		result["mutationId"] = applied.MutationID
		if outcome.renameTo != "" {
			if renameErr := r.deps.canvas.RenameProject(ctx, execCtx.UserID, execCtx.ProjectID, outcome.renameTo); renameErr == nil {
				result["projectTitle"] = outcome.renameTo
			}
		}
		if execCtx.OnCanvasChanged != nil {
			execCtx.OnCanvasChanged(applied.Revision, project.Revision, applied.MutationID, outcome.nodeIDs, outcome.ops)
		}
		return result, false, nil
	}
	message := "画布在写入期间被其他编辑修改"
	if lastErr != nil {
		message = lastErr.Error()
	}
	return stateConflictResult(message, lastRevision), false, nil
}

type projectSnapshot struct {
	ID          string
	Title       string
	Revision    int64
	Nodes       []map[string]any
	Connections []map[string]any
	Raw         map[string]any
}

type canvasBatch struct {
	project        projectSnapshot
	ops            []map[string]any
	results        []map[string]any
	createdNodeIDs []string
	refs           map[string]string
	renameTo       string
}

func (b *canvasBatch) apply(ops []map[string]any) error {
	for _, op := range ops {
		kind := stringValue(op["type"])
		switch kind {
		case "create_node":
			node, _ := op["node"].(map[string]any)
			if node == nil {
				return fmt.Errorf("批量操作缺少创建节点")
			}
			if id := stringValue(node["id"]); id != "" {
				b.createdNodeIDs = append(b.createdNodeIDs, id)
			}
			b.project.Nodes = append(b.project.Nodes, cloneObject(node))
		case "patch_node":
			id := stringValue(op["id"])
			node := findNode(b.project.Nodes, id)
			if node == nil {
				return fmt.Errorf("批量操作找不到节点 %s", id)
			}
			patch, _ := op["patch"].(map[string]any)
			for key, value := range patch {
				setPathValue(node, key, value)
			}
		case "remove_node":
			id := stringValue(op["id"])
			kept := b.project.Nodes[:0]
			for _, node := range b.project.Nodes {
				if stringValue(node["id"]) != id {
					kept = append(kept, node)
				}
			}
			b.project.Nodes = kept
		case "create_connection":
			connection, _ := op["connection"].(map[string]any)
			if connection == nil {
				return fmt.Errorf("批量操作缺少连线")
			}
			b.project.Connections = append(b.project.Connections, cloneObject(connection))
		case "remove_connection":
			id := stringValue(op["id"])
			kept := b.project.Connections[:0]
			for _, connection := range b.project.Connections {
				if stringValue(connection["id"]) != id {
					kept = append(kept, connection)
				}
			}
			b.project.Connections = kept
		}
	}
	b.ops = append(b.ops, ops...)
	return nil
}

func cloneProjectSnapshot(project projectSnapshot) projectSnapshot {
	out := project
	raw, err := json.Marshal(project)
	if err == nil {
		if err := json.Unmarshal(raw, &out); err != nil {
			out = project
		}
	}
	return out
}

func setPathValue(target map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, _ := current[part].(map[string]any)
		if next == nil {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	if value == nil {
		delete(current, parts[len(parts)-1])
		return
	}
	current[parts[len(parts)-1]] = cloneAny(value)
}

func cloneAny(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return value
	}
	return out
}

// batchRefResolver 只在节点/连线 ID 字段解析对象 {"$ref":"名称"}；字符串误用给出字段路径、期望与可用引用。
type batchRefResolver struct {
	refs     map[string]string
	declared map[string]int
	order    []string
}

func (r *batchRefResolver) available() []string {
	if len(r.order) == 0 {
		return []string{}
	}
	return append([]string(nil), r.order...)
}

func (r *batchRefResolver) availableText() string {
	available := r.available()
	if len(available) == 0 {
		return "[]"
	}
	return "[" + strings.Join(available, ", ") + "]"
}

func (r *batchRefResolver) idFieldSpec(tool string) map[string]string {
	switch tool {
	case "create_primary_script_node", "create_text_node", "place_anchor_card":
		return map[string]string{"sourceNodeIds": "array"}
	case "update_text_node", "update_node", "delete_node":
		return map[string]string{"nodeId": "single"}
	case "create_connection":
		return map[string]string{"fromNodeId": "single", "toNodeId": "single"}
	case "delete_connection":
		return map[string]string{"connectionId": "single"}
	case "create_group", "arrange_nodes":
		return map[string]string{"nodeIds": "array"}
	default:
		return map[string]string{}
	}
}

func (r *batchRefResolver) stringMisuseIssue(value, field string) *ValidationIssue {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "$ref") || strings.Contains(trimmed, "{$ref") {
		issue := newIssue(field, "invalid_ref_usage", "对象 {\"$ref\":\"前序ref\"}", "批量引用只接受对象 {\"$ref\":\"名称\"}；当前可用引用："+r.availableText())
		return &issue
	}
	if _, declared := r.declared[trimmed]; declared {
		issue := newIssue(field, "invalid_ref_usage", "对象 {\"$ref\":\""+trimmed+"\"}", "不能把 ref 名称当作字符串 ID；请写成 {\"$ref\":\""+trimmed+"\"}，当前可用引用："+r.availableText())
		return &issue
	}
	return nil
}

func (r *batchRefResolver) resolveReference(ref string, actionIndex int, field string) (string, *ValidationIssue) {
	if id, ok := r.refs[ref]; ok && ref != "" {
		return id, nil
	}
	if idx, declared := r.declared[ref]; declared && idx >= actionIndex {
		issue := newIssue(field, "forward_reference", "仅可引用前序动作的 ref", "ref "+ref+" 在后续动作才声明；当前可用引用："+r.availableText())
		return "", &issue
	}
	issue := newIssue(field, "invalid_reference", "已声明的可用 ref", "引用了不存在的中间结果 "+ref+"；当前可用引用："+r.availableText())
	return "", &issue
}

func (r *batchRefResolver) resolveSingle(value any, field string, actionIndex int) (any, *ValidationIssue) {
	switch typed := value.(type) {
	case string:
		if issue := r.stringMisuseIssue(typed, field); issue != nil {
			return nil, issue
		}
		return typed, nil
	case map[string]any:
		refValue, hasRef := typed["$ref"]
		if !hasRef {
			issue := newIssue(field, "invalid_ref_usage", "节点/连线 ID 字符串或对象 {\"$ref\":\"前序ref\"}", "ID 字段不能使用普通对象；当前可用引用："+r.availableText())
			return nil, &issue
		}
		if len(typed) != 1 {
			issue := newIssue(field, "invalid_ref_usage", "只包含 $ref 的对象 {\"$ref\":\"前序ref\"}", "引用对象不能携带其他字段；当前可用引用："+r.availableText())
			return nil, &issue
		}
		ref, ok := refValue.(string)
		if !ok || strings.TrimSpace(ref) == "" {
			issue := newIssue(field, "invalid_ref_usage", "非空字符串 $ref", "请提供前序动作的 ref 名称；当前可用引用："+r.availableText())
			return nil, &issue
		}
		return r.resolveReference(strings.TrimSpace(ref), actionIndex, field)
	default:
		issue := newIssue(field, "invalid_type", "节点/连线 ID 字符串或对象 {\"$ref\":\"前序ref\"}", "请提供真实 ID 或引用前序对象；当前可用引用："+r.availableText())
		return nil, &issue
	}
}

func (r *batchRefResolver) resolveIDValue(value any, kind, field string, actionIndex int) (any, *ValidationIssue) {
	if kind == "array" {
		switch typed := value.(type) {
		case []any:
			out := make([]any, len(typed))
			for index, item := range typed {
				resolved, issue := r.resolveSingle(item, fmt.Sprintf("%s[%d]", field, index), actionIndex)
				if issue != nil {
					return nil, issue
				}
				out[index] = resolved
			}
			return out, nil
		case []string:
			out := make([]any, len(typed))
			for index, item := range typed {
				resolved, issue := r.resolveSingle(item, fmt.Sprintf("%s[%d]", field, index), actionIndex)
				if issue != nil {
					return nil, issue
				}
				out[index] = resolved
			}
			return out, nil
		default:
			issue := newIssue(field, "invalid_type", "数组", "请提供 ID 数组；当前可用引用："+r.availableText())
			return nil, &issue
		}
	}
	return r.resolveSingle(value, field, actionIndex)
}

func (r *batchRefResolver) scanNonIDRefs(value any, field string) *ValidationIssue {
	switch typed := value.(type) {
	case map[string]any:
		if _, hasRef := typed["$ref"]; hasRef {
			issue := newIssue(field, "invalid_ref_usage", "普通字段值", "批量引用只能出现在节点/连线 ID 字段，且只接受对象 {\"$ref\":\"名称\"}；当前可用引用："+r.availableText())
			return &issue
		}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if issue := r.scanNonIDRefs(typed[key], joinField(field, key)); issue != nil {
				return issue
			}
		}
	case []any:
		for index, item := range typed {
			if issue := r.scanNonIDRefs(item, fmt.Sprintf("%s[%d]", field, index)); issue != nil {
				return issue
			}
		}
	case string:
		if strings.HasPrefix(strings.TrimSpace(typed), "$ref") {
			issue := newIssue(field, "invalid_ref_usage", "普通字段值", "批量引用只能出现在节点/连线 ID 字段，且文字应使用对象 {\"$ref\":\"名称\"}")
			return &issue
		}
	}
	return nil
}

func resolveBatchArgs(tool string, args map[string]any, basePath string, r *batchRefResolver, actionIndex int) (map[string]any, *ValidationIssue) {
	if args == nil {
		return map[string]any{}, nil
	}
	specs := r.idFieldSpec(tool)
	out := make(map[string]any, len(args))
	keys := make([]string, 0, len(args))
	for key := range args {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field := joinField(basePath, key)
		if kind, isID := specs[key]; isID {
			resolved, issue := r.resolveIDValue(args[key], kind, field, actionIndex)
			if issue != nil {
				return nil, issue
			}
			out[key] = resolved
			continue
		}
		if issue := r.scanNonIDRefs(args[key], field); issue != nil {
			return nil, issue
		}
		out[key] = args[key]
	}
	return out, nil
}

// executeCanvasBatch 把同一次低风险画布整理中的多个写入合并为一个冻结操作组，只生成一张审批卡和一次撤销记录。
func (r *Registry) executeCanvasBatch(ctx context.Context, execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	rawActions, _ := args["actions"].([]any)
	if len(rawActions) == 0 {
		return issueError("apply_canvas_batch", []ValidationIssue{newIssue("actions", "too_few_items", "至少 1 个动作", "请提交 1 到 12 个批量动作")}).Result("invalid_arguments"), false, nil
	}
	if len(rawActions) > 12 {
		return issueError("apply_canvas_batch", []ValidationIssue{newIssue("actions", "too_many_items", "最多 12 个动作", "请将批量动作拆分到每批不超过 12 个")}).Result("invalid_arguments"), false, nil
	}
	allowed := map[string]bool{
		"create_primary_script_node": true, "create_text_node": true, "update_text_node": true,
		"update_node": true, "delete_node": true, "create_connection": true, "delete_connection": true,
		"create_group": true, "arrange_nodes": true, "place_anchor_card": true,
	}
	resolver := &batchRefResolver{refs: map[string]string{}, declared: map[string]int{}}
	// 预扫描：重复 ref、未知工具与管理员已禁用工具先整体拒绝，避免部分执行或借批量包装绕过禁用策略。
	for index, rawAction := range rawActions {
		action, _ := rawAction.(map[string]any)
		path := fmt.Sprintf("actions[%d]", index)
		tool := stringArg(action, "tool")
		if !allowed[tool] {
			return issueError("apply_canvas_batch", []ValidationIssue{newIssue(path+".tool", "invalid_enum", "允许的低风险画布工具", "不支持的批量动作工具："+tool)}).Result("invalid_arguments"), false, nil
		}
		if execCtx.DisabledTools[tool] {
			return map[string]any{
				"ok":             false,
				"code":           "tool_disabled",
				"message":        "批量动作包含已被管理员禁用的工具：" + tool,
				"childTool":      tool,
				"errorClass":     "admission_failure",
				"retryable":      false,
				"requiredAction": "report_to_user",
			}, false, nil
		}
		if _, ok := action["arguments"].(map[string]any); !ok {
			return issueError("apply_canvas_batch", []ValidationIssue{newIssue(path+".arguments", "missing_required", "object", tool+" 需要 arguments 对象")}).Result("invalid_arguments"), false, nil
		}
		ref := stringArg(action, "ref")
		if ref != "" {
			if _, duplicate := resolver.declared[ref]; duplicate {
				return issueError("apply_canvas_batch", []ValidationIssue{newIssue(path+".ref", "duplicate_reference", "唯一的 ref 名称", "批量动作 ref 重复："+ref)}).Result("invalid_arguments"), false, nil
			}
			resolver.declared[ref] = index
		}
	}
	fetched, err := r.deps.canvas.GetProject(ctx, execCtx.UserID, execCtx.ProjectID)
	if err != nil {
		return classifyCanvasProjectError(ctx, err), false, nil
	}
	batch := &canvasBatch{
		project: projectSnapshot{ID: fetched.ID, Title: fetched.Title, Revision: fetched.Revision, Nodes: fetched.Nodes, Connections: fetched.Connections, Raw: fetched.Raw},
		refs:    map[string]string{},
	}
	execCtx.batch = batch
	defer func() { execCtx.batch = nil }()
	for index, rawAction := range rawActions {
		action, _ := rawAction.(map[string]any)
		path := fmt.Sprintf("actions[%d]", index)
		tool := stringArg(action, "tool")
		childArgs, _ := action["arguments"].(map[string]any)
		resolved, issue := resolveBatchArgs(tool, childArgs, path+".arguments", resolver, index)
		if issue != nil {
			return issueError("apply_canvas_batch", []ValidationIssue{*issue}).Result("invalid_arguments"), false, nil
		}
		if validationErr := ValidateArgumentsAt(tool, resolved, path+".arguments"); validationErr != nil {
			return validationErr.Result("invalid_arguments"), false, nil
		}
		result, _, err := r.executeCanvasWrite(ctx, execCtx, tool, resolved)
		if err != nil {
			return nil, false, err
		}
		if okValue, _ := result["ok"].(bool); !okValue {
			return result, false, nil
		}
		batch.results = append(batch.results, cloneObject(result))
		if ref := stringArg(action, "ref"); ref != "" {
			id := kernel.FirstNonBlankRaw(stringValue(result["nodeId"]), stringValue(result["connectionId"]), stringValue(result["groupId"]))
			if id == "" {
				return issueError("apply_canvas_batch", []ValidationIssue{newIssue(path+".ref", "invalid_reference", "可引用的节点/连线产物", "动作 "+tool+" 没有可供引用的产物")}).Result("invalid_arguments"), false, nil
			}
			resolver.refs[ref] = id
			resolver.order = append(resolver.order, ref)
			batch.refs[ref] = id
		}
	}
	merged := map[string]any{"ok": true, "results": batch.results}
	if len(batch.createdNodeIDs) > 0 {
		merged["nodeIds"] = batch.createdNodeIDs
		merged["nodeId"] = batch.createdNodeIDs[0]
	}
	batchRename := batch.renameTo
	if len(batch.ops) == 0 {
		if batchRename != "" {
			merged["projectTitle"] = batchRename
		}
		return merged, false, nil
	}
	if execCtx.Preview != nil {
		if err := execCtx.Preview(batch.project.Revision, batch.ops, merged, ToolSideEffects{RenameConversationTo: batchRename}); err != nil {
			return nil, false, err
		}
		if execCtx.PreparePayment != nil {
			return merged, false, nil
		}
		if batchRename != "" {
			merged["projectTitle"] = batchRename
		}
		return map[string]any{"ok": false, "code": "waiting_approval", "message": "待用户确认，尚未执行", "pending": true, "pendingCode": "waiting_approval"}, false, nil
	}
	mutationID := fmt.Sprintf("agent:%s:%s:%d", execCtx.RunID, execCtx.CallID, execCtx.mutationSeq.Add(1))
	applied, err := r.deps.canvas.ApplyOperations(ctx, execCtx.UserID, execCtx.ProjectID, mutationID, batch.project.Revision, batch.ops)
	if err != nil {
		if isCanvasConflict(err) {
			return stateConflictResult("画布在写入期间被其他编辑修改", batch.project.Revision), false, nil
		}
		return map[string]any{"ok": false, "code": "canvas_write_failed", "errorClass": "upstream_failure", "message": err.Error()}, false, nil
	}
	merged["revision"] = applied.Revision
	merged["mutationId"] = applied.MutationID
	if batchRename != "" {
		if renameErr := r.deps.canvas.RenameProject(ctx, execCtx.UserID, execCtx.ProjectID, batchRename); renameErr == nil {
			merged["projectTitle"] = batchRename
		}
	}
	if execCtx.OnCanvasChanged != nil {
		execCtx.OnCanvasChanged(applied.Revision, batch.project.Revision, applied.MutationID, batch.createdNodeIDs, batch.ops)
	}
	return merged, false, nil
}

func (r *Registry) executeCanvasWrite(ctx context.Context, execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	switch name {
	case "create_primary_script_node", "create_text_node":
		return r.createTextNode(execCtx, name, args)
	case "update_text_node":
		return r.updateTextNode(execCtx, args)
	case "update_node":
		return r.updateNode(execCtx, args)
	case "delete_node":
		return r.deleteNode(execCtx, args)
	case "create_connection":
		return r.createConnection(execCtx, args)
	case "delete_connection":
		return r.deleteConnection(execCtx, args)
	case "create_group":
		return r.createGroup(execCtx, args)
	case "arrange_nodes":
		return r.arrangeNodes(execCtx, args)
	case "place_anchor_card":
		return r.placeAnchorCard(execCtx, args)
	case "upsert_character_card_node":
		return r.upsertCharacterCardNode(execCtx, args)
	case "upsert_product_card_node":
		return r.upsertProductCardNode(execCtx, args)
	default:
		return errorResult("unsupported_tool", "未实现画布工具 "+name), false, nil
	}
}

func (r *Registry) applyDirectAnchorCardSync(ctx context.Context, sync *agentdto.FrozenAnchorCardSync) error {
	if sync == nil {
		return nil
	}
	if r.deps.anchorCards == nil {
		return fmt.Errorf("角色卡/商品卡库能力未配置")
	}
	switch sync.Kind {
	case "character":
		if sync.Character == nil {
			return fmt.Errorf("角色卡同步载荷损坏")
		}
		_, err := r.deps.anchorCards.SaveCharacterCard(ctx, *sync.Character)
		return err
	case "product":
		if sync.Product == nil {
			return fmt.Errorf("商品卡同步载荷损坏")
		}
		_, err := r.deps.anchorCards.SaveProductCard(ctx, *sync.Product)
		return err
	default:
		return fmt.Errorf("未知锚点卡同步类型")
	}
}

func existingValue(metadata map[string]any, key string) any {
	if metadata == nil {
		return nil
	}
	if value, exists := metadata[key]; exists {
		return value
	}
	return nil
}

func cloneObject(input map[string]any) map[string]any {
	raw, err := json.Marshal(input)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}
