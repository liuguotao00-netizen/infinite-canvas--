package contract

import (
	"encoding/json"
	"regexp"
	"strings"
)

// NodeReferenceShape 描述节点引用字段在文档中的容器形态：
// - value：字段值是单个节点 ID 字符串；
// - list：字段值是节点 ID 字符串数组；
// - records：字段值是对象数组，按 Keys 取节点 ID；
// - mentions：字段值是提示词文本，按 NodeReferenceMentionPattern 提取 `@[node:<id>]`；
// - jsonContains：字段值是任意 JSON，任意字符串值等于目标节点 ID 即构成引用。
const (
	NodeReferenceShapeValue        = "value"
	NodeReferenceShapeList         = "list"
	NodeReferenceShapeRecords      = "records"
	NodeReferenceShapeMentions     = "mentions"
	NodeReferenceShapeJSONContains = "jsonContains"
)

// NodeReferenceMentionPattern 是提示词显式引用节点的唯一正则，前后端共用同一样例对账。
const NodeReferenceMentionPattern = `@\[node:([^\]]+)\]`

// NodeReferencePurpose 区分同一引用字段清单的不同用途：
// - all：前端撤销/重做保护等需要识别全部引用的场景；
// - delete：服务端删除节点与前端删除保护（阻止悬空引用）；
// - dependency：依赖分析、重算排序与上游阻断。
type NodeReferencePurpose string

const (
	NodeReferencePurposeAll        NodeReferencePurpose = "all"
	NodeReferencePurposeDelete     NodeReferencePurpose = "delete"
	NodeReferencePurposeDependency NodeReferencePurpose = "dependency"
)

// NodeReferenceField 是节点引用字段契约的一项，服务端删除校验、前端历史保护与依赖分析共用。
type NodeReferenceField struct {
	Path         string   `json:"path"`
	Shape        string   `json:"shape"`
	Keys         []string `json:"keys,omitempty"`
	DependsOn    bool     `json:"dependsOn"`
	BlocksDelete bool     `json:"blocksDelete"`
}

// nodeReferenceFields 是节点引用形式的唯一权威清单，由 go generate 同步到前端生成契约。
// 每次调用返回独立切片，避免包级可变切片被误改。
func nodeReferenceFields() []NodeReferenceField {
	return []NodeReferenceField{
		{Path: "metadata.firstFrameNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.lastFrameNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.regionMaskNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.referenceAudioNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.videoFrameSourceNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.references", Shape: NodeReferenceShapeList, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.imageLayerGroup.layers", Shape: NodeReferenceShapeRecords, Keys: []string{"nodeId"}, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.generationSpec.referenceBindings", Shape: NodeReferenceShapeRecords, Keys: []string{"nodeId"}, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.audioVoiceBindings", Shape: NodeReferenceShapeRecords, Keys: []string{"characterNodeId", "audioNodeId"}, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.videoEnhance.sourceNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.videoDepth.sourceNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.layerDecomposition.sourceNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.imageLayerWorkflow.sourceNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.experimentalLayerPlan.sourceNodeId", Shape: NodeReferenceShapeValue, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.experimentalLayerPlan.requests", Shape: NodeReferenceShapeRecords, Keys: []string{"nodeId"}, DependsOn: false, BlocksDelete: true},
		{Path: "metadata.groupId", Shape: NodeReferenceShapeValue, DependsOn: false, BlocksDelete: true},
		{Path: "metadata.batchRootId", Shape: NodeReferenceShapeValue, DependsOn: false, BlocksDelete: true},
		{Path: "metadata.primaryImageId", Shape: NodeReferenceShapeValue, DependsOn: false, BlocksDelete: true},
		{Path: "metadata.batchChildIds", Shape: NodeReferenceShapeList, DependsOn: false, BlocksDelete: true},
		{Path: "metadata.directorProject", Shape: NodeReferenceShapeJSONContains, DependsOn: false, BlocksDelete: true},
		{Path: "metadata.prompt", Shape: NodeReferenceShapeMentions, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.composerContent", Shape: NodeReferenceShapeMentions, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.generationSpec.prompt", Shape: NodeReferenceShapeMentions, DependsOn: true, BlocksDelete: true},
		{Path: "metadata.versionOfNodeId", Shape: NodeReferenceShapeValue, DependsOn: false, BlocksDelete: false},
		{Path: "metadata.copiedFromNodeId", Shape: NodeReferenceShapeValue, DependsOn: false, BlocksDelete: false},
	}
}

// NodeReferenceFields 返回节点引用字段清单副本，避免调用方修改权威契约。
func NodeReferenceFields() []NodeReferenceField {
	return nodeReferenceFields()
}

// MatchesPurpose 判断字段是否参与指定用途的引用分析。
func (f NodeReferenceField) MatchesPurpose(purpose NodeReferencePurpose) bool {
	switch purpose {
	case NodeReferencePurposeAll:
		return true
	case NodeReferencePurposeDelete:
		return f.BlocksDelete
	case NodeReferencePurposeDependency:
		return f.DependsOn
	default:
		return false
	}
}

var nodeReferenceMentionRegex = regexp.MustCompile(NodeReferenceMentionPattern)

// NodeReferenceIDs 提取节点在指定用途下的节点引用 ID（保持字段与出现顺序并去重）。
// jsonContains 形态只参与目标匹配，不在此枚举全部字符串，避免把导演工程中的任意文本当作引用。
func NodeReferenceIDs(node map[string]any, purpose NodeReferencePurpose) []string {
	ids := make([]string, 0)
	seen := map[string]bool{}
	for _, field := range NodeReferenceFields() {
		if !field.MatchesPurpose(purpose) || field.Shape == NodeReferenceShapeJSONContains {
			continue
		}
		value, exists := nodeReferencePathValue(node, field.Path)
		if !exists {
			continue
		}
		for _, id := range nodeReferenceFieldIDs(value, field) {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// NodeReferencesTarget 判断节点是否在指定用途下引用了 targetID。
func NodeReferencesTarget(node map[string]any, targetID string, purpose NodeReferencePurpose) bool {
	if strings.TrimSpace(targetID) == "" {
		return false
	}
	for _, field := range NodeReferenceFields() {
		if !field.MatchesPurpose(purpose) {
			continue
		}
		value, exists := nodeReferencePathValue(node, field.Path)
		if !exists {
			continue
		}
		if field.Shape == NodeReferenceShapeJSONContains {
			if nodeJSONContainsString(value, targetID) {
				return true
			}
			continue
		}
		for _, id := range nodeReferenceFieldIDs(value, field) {
			if id == targetID {
				return true
			}
		}
	}
	return false
}

func nodeReferencePathValue(node map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var current any = node
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, exists := object[part]
		if !exists {
			return nil, false
		}
		current = value
	}
	return current, true
}

func nodeReferenceFieldIDs(value any, field NodeReferenceField) []string {
	switch field.Shape {
	case NodeReferenceShapeValue:
		if id, ok := value.(string); ok && id != "" {
			return []string{id}
		}
	case NodeReferenceShapeList:
		ids := make([]string, 0)
		switch list := value.(type) {
		case []any:
			for _, item := range list {
				if id, ok := item.(string); ok && id != "" {
					ids = append(ids, id)
				}
			}
		case []string:
			for _, id := range list {
				if id != "" {
					ids = append(ids, id)
				}
			}
		}
		return ids
	case NodeReferenceShapeRecords:
		ids := make([]string, 0)
		records, ok := value.([]any)
		if !ok {
			return ids
		}
		for _, item := range records {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			for _, key := range field.Keys {
				if id, ok := record[key].(string); ok && id != "" {
					ids = append(ids, id)
				}
			}
		}
		return ids
	case NodeReferenceShapeMentions:
		text, ok := value.(string)
		if !ok || text == "" {
			return nil
		}
		matches := nodeReferenceMentionRegex.FindAllStringSubmatch(text, -1)
		ids := make([]string, 0, len(matches))
		for _, match := range matches {
			if len(match) > 1 && match[1] != "" {
				ids = append(ids, match[1])
			}
		}
		return ids
	}
	return nil
}

func nodeJSONContainsString(value any, targetID string) bool {
	switch item := value.(type) {
	case string:
		return item == targetID
	case []any:
		for _, child := range item {
			if nodeJSONContainsString(child, targetID) {
				return true
			}
		}
	case map[string]any:
		for _, child := range item {
			if nodeJSONContainsString(child, targetID) {
				return true
			}
		}
	case json.Number:
		return string(item) == targetID
	}
	return false
}
