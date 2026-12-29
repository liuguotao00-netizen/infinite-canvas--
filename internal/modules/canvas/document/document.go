package document

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"mfncanvas/internal/modules/canvas/contract"
	"mfncanvas/internal/platform/kernel"
)

// Operation 操作（journal 增量）。
type Operation struct {
	Type        string                     `json:"type"`
	ID          string                     `json:"id,omitempty"`
	Field       string                     `json:"field,omitempty"`
	Value       json.RawMessage            `json:"value,omitempty"`
	BeforeValue json.RawMessage            `json:"beforeValue,omitempty"`
	Node        json.RawMessage            `json:"node,omitempty"`
	Connection  json.RawMessage            `json:"connection,omitempty"`
	Expected    json.RawMessage            `json:"expected,omitempty"`
	Patch       map[string]json.RawMessage `json:"patch,omitempty"`
	Before      map[string]json.RawMessage `json:"before,omitempty"`
	Project     json.RawMessage            `json:"project,omitempty"`
}

// operationFields 返回允许通过 set_field/create_canvas 写入的白名单字段，
// 是服务端与前端增量协议的唯一字段清单；viewport 一并保存以支持多端恢复视角。
func operationFields() []string {
	return []string{
		"title", "chatSessions", "activeChatId", "agentConfig", "backgroundMode",
		"connectionStyle", "showImageInfo", "sidePanel", "agentPanel", "autoTitlePending", "pendingAgentRequest",
		"viewport",
	}
}

// optionalOperationField 标记字段允许缺省 value/beforeValue（按 null 处理）。
func optionalOperationField(field string) bool {
	switch field {
	case "agentConfig", "connectionStyle", "sidePanel", "agentPanel", "autoTitlePending", "pendingAgentRequest":
		return true
	default:
		return false
	}
}

// ValidateFieldValue 校验顶层可写画布字段的值约束，供 set_field 与 create_canvas 共用。
// 目前对 connectionStyle 执行严格枚举校验：允许 null/空值，非空仅允许 "bezier" / "step" / "straight"。
func ValidateFieldValue(field string, value json.RawMessage) error {
	if field != "connectionStyle" {
		return nil
	}
	trimmed := strings.TrimSpace(string(value))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var style string
	if err := json.Unmarshal(value, &style); err != nil {
		return kernel.NewBusinessError(kernel.ReasonInvalidArgument, "不支持的连线样式")
	}
	switch style {
	case "bezier", "step", "straight":
		return nil
	default:
		return kernel.NewBusinessError(kernel.ReasonInvalidArgument, "不支持的连线样式")
	}
}

// StripTransientNodeMetadata 在节点落库前无条件剥离纯前端瞬态进度字段（fileUploadProgress 与 progress），
// 确保 JSONB 永久干净；严禁触碰 taskUpdatedAt / taskId / clientTaskId / startedAt / status / generationEffectKeys
// 等刷新恢复与三方合并逻辑时钟字段。
func StripTransientNodeMetadata(metadata map[string]any) {
	if metadata == nil {
		return
	}
	delete(metadata, "fileUploadProgress")
	delete(metadata, "progress")
}

// IsRuntimeTransientNodeMetadataKey 标记节点 metadata 中不应被复制到副本、跨账号克隆、
// 历史回滚、Agent 语义撤销或主媒体强删复位的运行态、瞬态进度、任务绑定与交付回执键（全后端唯一权威清单）。
// 注意：普通画布保存（ApplyOperationsParsed）仅调用 StripTransientNodeMetadata 剥离纯前端进度键，
// 不触碰此清单，确保已就绪样片的 videoDraft / videoDraftStage: "draft_ready" / videoDraftSourceTaskId 完整落库保留；
// 而克隆/回滚/撤销/强删主媒体因 taskId 已清除，必须一并清空 taskBackend 与全部 videoDraft* 字段，
// 防止残留 videoDraftStage="final_generating"/"draft_generating" 永久锁死或无源任务误露升级条。
func IsRuntimeTransientNodeMetadataKey(key string) bool {
	switch key {
	case "fileUploadProgress", "progress", "startedAt", "fileUpload",
		"taskId", "taskBackend", "taskStatus", "taskError", "taskErrorCode", "taskProgress",
		"taskStage", "taskMediaStage", "taskCanRecoverMedia", "taskProvider",
		"taskStartedAt", "taskCompletedAt", "taskDurationMs", "taskOfficialStatus",
		"taskReceiptRecorded", "taskCreatedAt", "taskUpdatedAt", "taskClientOperationId",
		"clientTaskId", "deliveryReceipt", "retryOf", "attemptGroupId",
		"error", "errorDetails", "generationErrorCode", "generationOutputCount",
		"generationFailure", "generationEffectKeys",
		"failedPromptFingerprint", "resourceReloadAvailable", "agentGenerationContinuation",
		"videoDraft", "videoDraftStage", "videoDraftSourceTaskId",
		"videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly":
		return true
	default:
		return false
	}
}

// ResetClonedNodeRuntimeState 在画布复制、分享克隆与历史回滚时统一清理节点运行态与瞬态进度，
// 并将进行中/停止/错误或历史非法状态复位为合法前端枚举 "success"（已有媒体）或 "idle"（无媒体）。
func ResetClonedNodeRuntimeState(metadata map[string]any) {
	if metadata == nil {
		return
	}
	for key := range metadata {
		if IsRuntimeTransientNodeMetadataKey(key) {
			delete(metadata, key)
		}
	}
	rawStatus, ok := metadata["status"].(string)
	if !ok {
		return
	}
	switch strings.ToLower(strings.TrimSpace(rawStatus)) {
	case "loading", "stopping", "stopped", "error", "failed",
		"generating", "running", "queued", "pending", "processing",
		"submitting", "uploading", "cancelling", "cancelled", "completed":
		if hasMaterializedNodeMedia(metadata) {
			metadata["status"] = "success"
		} else {
			metadata["status"] = "idle"
		}
	}
}

func hasMaterializedNodeMedia(metadata map[string]any) bool {
	for _, field := range []string{"storageKey", "content"} {
		if text, ok := metadata[field].(string); ok && strings.TrimSpace(text) != "" {
			return true
		}
	}
	return false
}

func sanitizeTransientNodeMetadata(node map[string]any) {
	if node == nil {
		return
	}
	metadata, ok := node["metadata"].(map[string]any)
	if !ok || metadata == nil {
		return
	}
	StripTransientNodeMetadata(metadata)
}

// isStrippedTransientMetadataPath 判断路径是否因服务端无条件瞬态进度剥离而在库中缺失，
// 避免老/脏客户端基于本地残留瞬态值发起后续补丁时误触发 409 冲突。
func isStrippedTransientMetadataPath(_ map[string]any, path string, exists bool) bool {
	if exists {
		return false
	}
	return path == "metadata.fileUploadProgress" || path == "metadata.progress"
}

// isNodeBookkeepingField 标记节点顶层簿记字段，不参与冲突基线比较。
func isNodeBookkeepingField(field string) bool {
	return field == "updatedAt"
}

// nodeLocked 读取节点锁定状态；锁定节点只允许修改 metadata.locked 本身（解锁），
// 其他写入（含任务迟到回写）必须由客户端保留待接收或先显式解锁，服务端不信任客户端声明。
// 锁值不是布尔时的损坏文档按锁定处理，避免绕过锁定保护。
func nodeLocked(node map[string]any) bool {
	value, exists := canvasPathValue(node, "metadata.locked")
	if !exists || value == nil {
		return false
	}
	locked, ok := value.(bool)
	if !ok {
		return true
	}
	return locked
}

// onlyNodeLockPatch 仅允许锁定节点执行合法解锁：补丁必须只包含 metadata.locked 且值为布尔 false。
func onlyNodeLockPatch(patch map[string]json.RawMessage) bool {
	if len(patch) != 1 {
		return false
	}
	raw, ok := patch["metadata.locked"]
	if !ok || !validLockValue(raw) {
		return false
	}
	var locked bool
	if err := json.Unmarshal(raw, &locked); err != nil {
		return false
	}
	return !locked
}

// validLockValue 校验直接写入 metadata.locked 的值必须为 JSON 布尔。
func validLockValue(raw json.RawMessage) bool {
	var value bool
	return json.Unmarshal(raw, &value) == nil && strings.TrimSpace(string(raw)) != "null"
}

func isJSONBool(value any) bool {
	_, ok := value.(bool)
	return ok
}

// nodeInputReferences 判断其他节点是否把目标节点作为节点引用（帧/蒙版/音频/结构化绑定/图层/派生来源/提示词引用等），
// 引用字段清单与用途统一由 canvas contract 节点引用契约声明，删除来源前必须拒绝悬空引用。
func nodeInputReferences(node map[string]any, targetID string) bool {
	return contract.NodeReferencesTarget(node, targetID, contract.NodeReferencePurposeDelete)
}

// DiffDocuments 把完整文档变成对象级操作。已有节点按叶子路径打补丁，
// 并发写入才能合并互不相关的字段，而不是整节点覆盖。
func DiffDocuments(before, after map[string]any) []Operation {
	operations := make([]Operation, 0)
	beforeNodes := indexedCanvasObjects(before["nodes"])
	afterNodes := indexedCanvasObjects(after["nodes"])
	for _, node := range orderedCanvasObjects(after["nodes"]) {
		id := canvasString(node["id"])
		previous, exists := beforeNodes[id]
		if !exists {
			operations = append(operations, Operation{Type: "create_node", Node: JSONRawValue(node)})
			continue
		}
		patch, previousValues := diffObject(previous, node, "")
		if len(patch) > 0 {
			operations = append(operations, Operation{Type: "patch_node", ID: id, Patch: patch, Before: previousValues})
		}
	}
	for _, node := range orderedCanvasObjects(before["nodes"]) {
		id := canvasString(node["id"])
		if _, exists := afterNodes[id]; !exists {
			operations = append(operations, Operation{Type: "remove_node", ID: id, Expected: JSONRawValue(node)})
		}
	}
	beforeEdges := indexedCanvasObjects(before["connections"])
	afterEdges := indexedCanvasObjects(after["connections"])
	for _, edge := range orderedCanvasObjects(after["connections"]) {
		id := canvasString(edge["id"])
		if previous, exists := beforeEdges[id]; !exists {
			operations = append(operations, Operation{Type: "create_connection", Connection: JSONRawValue(edge)})
		} else if !jsonEqual(previous, edge) {
			operations = append(operations, Operation{Type: "update_connection", ID: id, Connection: JSONRawValue(edge), Expected: JSONRawValue(previous)})
		}
	}
	for _, edge := range orderedCanvasObjects(before["connections"]) {
		id := canvasString(edge["id"])
		if _, exists := afterEdges[id]; !exists {
			operations = append(operations, Operation{Type: "remove_connection", ID: id, Expected: JSONRawValue(edge)})
		}
	}
	for _, field := range operationFields() {
		if !jsonEqual(before[field], after[field]) {
			operations = append(operations, Operation{
				Type:        "set_field",
				Field:       field,
				Value:       JSONRawValue(after[field]),
				BeforeValue: JSONRawValue(before[field]),
			})
		}
	}
	return operations
}

func diffObject(before, after map[string]any, prefix string) (map[string]json.RawMessage, map[string]json.RawMessage) {
	patch, previous := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		oldValue, oldExists := before[key]
		newValue, newExists := after[key]
		if oldExists && newExists {
			oldObject, oldOK := oldValue.(map[string]any)
			newObject, newOK := newValue.(map[string]any)
			if oldOK && newOK {
				nested, nestedBefore := diffObject(oldObject, newObject, path)
				for k, v := range nested {
					patch[k] = v
				}
				for k, v := range nestedBefore {
					previous[k] = v
				}
				continue
			}
			if jsonEqual(oldValue, newValue) {
				continue
			}
		}
		if oldExists {
			previous[path] = JSONRawValue(oldValue)
		} else {
			previous[path] = json.RawMessage("null")
		}
		if newExists {
			patch[path] = JSONRawValue(newValue)
		} else {
			patch[path] = json.RawMessage("null")
		}
	}
	return patch, previous
}

// AppliedCanvasState 保存 ApplyOperationsParsed 解析并应用操作后的内存节点与连线切片，
// 供写路径下游直接复用（摘要提取、租约检查、断链修复、语义哈希），消除重复整树反序列化。
type AppliedCanvasState struct {
	Nodes       []map[string]any
	Connections []map[string]any
}

// ApplyOperations 按顺序应用操作到文档 payload。所有校验均为原子语义：
// 返回错误时调用方不得落库；幂等重放、字段基线冲突与画布节点/连线能力边界都会在此处按统一契约处理。
func ApplyOperations(payload map[string]json.RawMessage, operations []Operation) error {
	_, err := ApplyOperationsParsed(payload, operations)
	return err
}

// ApplyOperationsParsed 应用整批画布操作并返回已解析更新后的内存节点与连线，供高频写路径零二次反序列化复用。
func ApplyOperationsParsed(payload map[string]json.RawMessage, operations []Operation) (AppliedCanvasState, error) {
	nodes := unmarshalCanvasObjects(payload["nodes"])
	connections := unmarshalCanvasObjects(payload["connections"])
	// 共同删除引用者与被引用者按整批操作后的最终节点集合判断，不受操作输入顺序影响；
	// 单删仍拒绝悬空引用；同批后续重新创建的节点 ID 视为最终存在，不能跳过其引用校验。
	batchRemoved := map[string]bool{}
	for _, op := range operations {
		switch op.Type {
		case "remove_node":
			if strings.TrimSpace(op.ID) != "" {
				batchRemoved[op.ID] = true
			}
		case "create_node":
			var node map[string]any
			if err := json.Unmarshal(op.Node, &node); err == nil {
				if id := strings.TrimSpace(canvasString(node["id"])); id != "" {
					delete(batchRemoved, id)
				}
			}
		}
	}
	// 记录进入本批次时已锁定的节点：锁定节点只允许独立解锁请求，禁止在同一批次内先解锁再修改或删除。
	unlockedInBatch := map[string]bool{}
	// 记录本批次最终被删除的节点 ID，整批执行结束后再校验最终存活节点不引入对已删节点的悬空引用。
	removedIDs := map[string]bool{}
	for _, op := range operations {
		switch op.Type {
		case "create_node":
			var node map[string]any
			if err := json.Unmarshal(op.Node, &node); err != nil || canvasString(node["id"]) == "" {
				return AppliedCanvasState{}, kernel.NewAppError(400, "create_node 缺少有效节点")
			}
			if err := validateCreateNodeCapability(node); err != nil {
				return AppliedCanvasState{}, err
			}
			id := canvasString(node["id"])
			if locked, exists := canvasPathValue(node, "metadata.locked"); exists && !isJSONBool(locked) {
				return AppliedCanvasState{}, kernel.NewAppError(400, "节点锁定状态必须为布尔值")
			}
			sanitizeTransientNodeMetadata(node)
			if index := indexOfCanvasObject(nodes, id); index >= 0 {
				if jsonEqual(withoutCanvasBookkeeping(nodes[index]), withoutCanvasBookkeeping(node)) {
					continue
				}
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 已存在，显式新增不能覆盖已有节点", id))
			}
			delete(removedIDs, id)
			nodes = append(nodes, node)
		case "patch_node":
			if strings.TrimSpace(op.ID) == "" {
				return AppliedCanvasState{}, kernel.NewAppError(400, "节点补丁缺少 ID")
			}
			if len(op.Patch) == 0 || len(op.Before) == 0 {
				return AppliedCanvasState{}, kernel.NewAppError(400, "节点补丁缺少字段基线")
			}
			keys := make([]string, 0, len(op.Patch))
			for key := range op.Patch {
				if key == "id" {
					return AppliedCanvasState{}, kernel.NewAppError(400, "节点 ID 不可修改")
				}
				if !isNodeBookkeepingField(key) {
					if _, declared := op.Before[key]; !declared {
						return AppliedCanvasState{}, kernel.NewAppError(400, fmt.Sprintf("节点补丁字段 %q 缺少基线声明", key))
					}
				}
				keys = append(keys, key)
			}
			sort.Strings(keys)
			if err := validatePatchNodePaths(keys); err != nil {
				return AppliedCanvasState{}, err
			}
			for i := 0; i < len(keys); i++ {
				prefix := keys[i] + "."
				for j := i + 1; j < len(keys); j++ {
					if strings.HasPrefix(keys[j], prefix) {
						return AppliedCanvasState{}, kernel.NewAppError(400, fmt.Sprintf("节点补丁禁止同时修改祖先路径 %q 与子路径 %q", keys[i], keys[j]))
					}
					if !strings.HasPrefix(keys[j], keys[i]) {
						break
					}
				}
			}
			index := indexOfCanvasObject(nodes, op.ID)
			if index < 0 {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasObjectMissing, fmt.Sprintf("节点 %q 已删除，迟到更新未应用", op.ID))
			}
			wasLocked := nodeLocked(nodes[index])
			if (wasLocked || unlockedInBatch[op.ID]) && !onlyNodeLockPatch(op.Patch) {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 已锁定，禁止修改", op.ID))
			}
			mergeTaskTimestamp := hasTaskIdentityFence(nodes[index], op.Before) && taskTimestampPatchIsMergeable(op.Patch, op.Before)
			for path, expected := range op.Before {
				if path == "id" {
					return AppliedCanvasState{}, kernel.NewAppError(400, "节点 ID 不可修改")
				}
				if isNodeBookkeepingField(path) {
					continue
				}
				if path == "metadata.taskUpdatedAt" && mergeTaskTimestamp {
					continue
				}
				actual, exists := canvasPathValue(nodes[index], path)
				if !canvasExpectedValueMatches(actual, exists, expected) {
					if canvasPatchAlreadyApplied(nodes[index], op.Patch, path) || isStrippedTransientMetadataPath(nodes[index], path, exists) {
						continue
					}
					return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 的字段 %q 已被其他写入修改", op.ID, path))
				}
			}
			for _, key := range keys {
				if key == "metadata.locked" && !validLockValue(op.Patch[key]) {
					return AppliedCanvasState{}, kernel.NewAppError(400, "节点锁定状态必须为布尔值")
				}
			}
			for _, path := range keys {
				if path == "metadata.taskUpdatedAt" && mergeTaskTimestamp {
					if err := mergeTaskUpdatedAtMonotonically(nodes[index], op.Patch[path]); err != nil {
						return AppliedCanvasState{}, kernel.NewAppError(400, err.Error())
					}
					continue
				}
				if err := setCanvasPath(nodes[index], path, op.Patch[path]); err != nil {
					return AppliedCanvasState{}, kernel.NewAppError(400, err.Error())
				}
			}
			if err := validatePatchedNodeCapability(nodes[index], keys); err != nil {
				return AppliedCanvasState{}, err
			}
			// 防止通过整块替换 Patch["metadata"] 绕过 metadata.locked 的布尔类型校验。
			if locked, exists := canvasPathValue(nodes[index], "metadata.locked"); exists && !isJSONBool(locked) {
				return AppliedCanvasState{}, kernel.NewAppError(400, "节点锁定状态必须为布尔值")
			}
			sanitizeTransientNodeMetadata(nodes[index])
			if wasLocked && onlyNodeLockPatch(op.Patch) {
				unlockedInBatch[op.ID] = true
			}
		case "remove_node":
			if strings.TrimSpace(op.ID) == "" {
				return AppliedCanvasState{}, kernel.NewAppError(400, "删除节点缺少 ID")
			}
			if len(op.Expected) == 0 {
				return AppliedCanvasState{}, kernel.NewAppError(400, "删除节点缺少对象基线")
			}
			index := indexOfCanvasObject(nodes, op.ID)
			if index < 0 {
				continue
			}
			if !canvasObjectExpectedMatches(nodes[index], op.Expected) {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 已被其他写入修改，拒绝删除", op.ID))
			}
			if nodeLocked(nodes[index]) || unlockedInBatch[op.ID] {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 已锁定，拒绝删除", op.ID))
			}
			for _, other := range nodes {
				otherID := canvasString(other["id"])
				if otherID == op.ID || batchRemoved[otherID] {
					continue
				}
				if nodeInputReferences(other, op.ID) {
					return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 仍被其他节点引用，拒绝删除", op.ID))
				}
			}
			removedIDs[op.ID] = true
			nodes = append(nodes[:index], nodes[index+1:]...)
			next := connections[:0]
			for _, edge := range connections {
				if canvasString(edge["fromNodeId"]) != op.ID && canvasString(edge["toNodeId"]) != op.ID {
					next = append(next, edge)
				}
			}
			connections = next
		case "create_connection":
			var edge map[string]any
			if err := json.Unmarshal(op.Connection, &edge); err != nil || canvasString(edge["id"]) == "" {
				return AppliedCanvasState{}, kernel.NewAppError(400, "create_connection 无效")
			}
			if err := validateConnectionCapability(nodes, edge); err != nil {
				return AppliedCanvasState{}, err
			}
			id := canvasString(edge["id"])
			if index := indexOfCanvasObject(connections, id); index >= 0 {
				if canvasObjectExpectedMatches(connections[index], op.Connection) {
					continue
				}
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("连线 %q 已存在，显式新增不能覆盖已有连线", id))
			}
			connections = append(connections, edge)
		case "update_connection":
			var edge map[string]any
			if err := json.Unmarshal(op.Connection, &edge); err != nil || canvasString(edge["id"]) == "" {
				return AppliedCanvasState{}, kernel.NewAppError(400, "update_connection 无效")
			}
			if strings.TrimSpace(op.ID) == "" || op.ID != canvasString(edge["id"]) {
				return AppliedCanvasState{}, kernel.NewAppError(400, "连线操作 ID 与对象 ID 不一致")
			}
			if len(op.Expected) == 0 {
				return AppliedCanvasState{}, kernel.NewAppError(400, "连线更新缺少对象基线")
			}
			if err := validateConnectionCapability(nodes, edge); err != nil {
				return AppliedCanvasState{}, err
			}
			index := indexOfCanvasObject(connections, op.ID)
			if index < 0 {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasObjectMissing, "连线不存在："+op.ID)
			}
			if !canvasObjectExpectedMatches(connections[index], op.Expected) && !canvasObjectExpectedMatches(connections[index], op.Connection) {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("连线 %q 已被其他写入修改，拒绝覆盖", op.ID))
			}
			connections[index] = edge
		case "remove_connection":
			if strings.TrimSpace(op.ID) == "" {
				return AppliedCanvasState{}, kernel.NewAppError(400, "删除连线缺少 ID")
			}
			if len(op.Expected) == 0 {
				return AppliedCanvasState{}, kernel.NewAppError(400, "删除连线缺少对象基线")
			}
			index := indexOfCanvasObject(connections, op.ID)
			if index < 0 {
				continue
			}
			if !canvasObjectExpectedMatches(connections[index], op.Expected) {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("连线 %q 已被其他写入修改，拒绝删除", op.ID))
			}
			connections = append(connections[:index], connections[index+1:]...)
		case "set_field":
			if !AllowedField(op.Field) {
				return AppliedCanvasState{}, kernel.NewAppError(400, "不支持的画布字段操作："+op.Field)
			}
			value := op.Value
			if len(value) == 0 {
				if !optionalOperationField(op.Field) {
					return AppliedCanvasState{}, kernel.NewAppError(400, "画布字段操作缺少 value："+op.Field)
				}
				value = json.RawMessage("null")
			}
			beforeValue := op.BeforeValue
			if len(beforeValue) == 0 {
				if !optionalOperationField(op.Field) {
					return AppliedCanvasState{}, kernel.NewAppError(400, "画布字段操作缺少 beforeValue："+op.Field)
				}
				beforeValue = json.RawMessage("null")
			}
			if err := ValidateFieldValue(op.Field, value); err != nil {
				return AppliedCanvasState{}, err
			}
			current, exists := rawJSON(payload[op.Field]), payload[op.Field] != nil
			if !canvasExpectedValueMatches(current, exists, beforeValue) && !canvasExpectedValueMatches(current, exists, value) {
				return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, "字段已变化："+op.Field)
			}
			if strings.TrimSpace(string(value)) == "null" {
				delete(payload, op.Field)
			} else {
				payload[op.Field] = append(json.RawMessage(nil), value...)
			}
		default:
			return AppliedCanvasState{}, kernel.NewAppError(400, "不支持的画布操作："+op.Type)
		}
	}
	// 整批应用结束后复核最终存活节点，防止 [remove_node(src), create_node/patch_node(ref->src)] 留下悬空引用。
	if len(removedIDs) > 0 {
		orderedRemoved := make([]string, 0, len(removedIDs))
		for id := range removedIDs {
			orderedRemoved = append(orderedRemoved, id)
		}
		sort.Strings(orderedRemoved)
		for _, removedID := range orderedRemoved {
			for _, other := range nodes {
				if nodeInputReferences(other, removedID) {
					return AppliedCanvasState{}, NewConflictError(kernel.ReasonCanvasFieldConflict, fmt.Sprintf("节点 %q 仍被其他节点引用，拒绝删除", removedID))
				}
			}
		}
	}
	payload["nodes"], _ = json.Marshal(nodes)
	payload["connections"], _ = json.Marshal(connections)
	return AppliedCanvasState{Nodes: nodes, Connections: connections}, nil
}
