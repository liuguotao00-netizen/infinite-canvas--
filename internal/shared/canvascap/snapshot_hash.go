package canvascap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// isNonSemanticTopLevelKey 判断画布文档顶层键是否属于非语义元信息、聊天会话或 UI 面板字段：
// 这些字段不参与语义哈希计算，且在 Agent 语义撤销回滚时必须完整保留当前最新值。
func isNonSemanticTopLevelKey(key string) bool {
	switch key {
	case "id", "createdAt", "updatedAt", "revision", "remoteContentHash",
		"viewport", "chatSessions", "activeChatId", "agentConfig",
		"autoTitlePending", "pendingAgentRequest", "backgroundMode",
		"connectionStyle", "showImageInfo", "sidePanel", "agentPanel":
		return true
	default:
		return false
	}
}

// IsValidSnapshotHash 校验字符串是否为规范的 64 位小写 SHA-256 十六进制哈希。
func IsValidSnapshotHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// SnapshotHash 计算画布文档的确定性语义哈希（64 位小写 hex）：
// 剥离顶层非画布语义键、空/纯空白 title 与 projectId、节点顶层 createdAt/updatedAt 及纯瞬态进度字段；
// 保留所有业务状态（含 metadata.locked/taskId/status）与未知业务字段（fail-closed）。
func SnapshotHash(doc map[string]any) string {
	canonical := canonicalSemanticDoc(doc)
	raw, err := json.Marshal(canonical)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ExtractSemanticSnapshot 仅提取画布语义字段（nodes、connections、非空 title/projectId 及未知业务字段），
// 排除全部非语义/聊天/视口/UI 面板白名单键，并保证其反序列化后的 SnapshotHash 与原文档严格一致。
func ExtractSemanticSnapshot(doc map[string]any) (json.RawMessage, error) {
	canonical := canonicalSemanticDoc(doc)
	raw, err := json.Marshal(canonical)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// MergeSemanticSnapshotIntoDoc 将已提取的语义快照原子合并回当前文档：
// 完整保留 currentDoc 当前最新的 chatSessions、viewport、agentPanel、sidePanel 等非语义字段，
// 仅替换语义字段（nodes、connections、title 及其他语义顶层键）。
func MergeSemanticSnapshotIntoDoc(currentDoc map[string]any, semanticRaw json.RawMessage) error {
	if currentDoc == nil {
		return errors.New("目标画布文档不能为空")
	}
	if len(semanticRaw) == 0 {
		return errors.New("语义快照内容不能为空")
	}
	var semanticDoc map[string]any
	if err := json.Unmarshal(semanticRaw, &semanticDoc); err != nil || semanticDoc == nil {
		return errors.New("语义快照 JSON 格式无效")
	}
	canonical := canonicalSemanticDoc(semanticDoc)
	// 先清除 currentDoc 上旧的语义键，完整保留全部非语义键。
	for key := range currentDoc {
		if !isNonSemanticTopLevelKey(key) {
			delete(currentDoc, key)
		}
	}
	// 再写入目标语义快照的全部规范化语义键。
	for key, val := range canonical {
		if isNonSemanticTopLevelKey(key) {
			continue
		}
		currentDoc[key] = val
	}
	return nil
}

func canonicalSemanticDoc(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc)+2)
	for key, val := range doc {
		if isNonSemanticTopLevelKey(key) {
			continue
		}
		switch key {
		case "title", "projectId":
			if val == nil {
				continue
			}
			if s, ok := val.(string); ok {
				if strings.TrimSpace(s) == "" {
					continue
				}
				out[key] = s
				continue
			}
			out[key] = deepCloneJSONValue(val)
		case "nodes":
			out["nodes"] = canonicalNodes(val)
		case "connections":
			out["connections"] = canonicalConnections(val)
		default:
			out[key] = deepCloneJSONValue(val)
		}
	}
	if _, ok := out["nodes"]; !ok {
		out["nodes"] = []any{}
	}
	if _, ok := out["connections"]; !ok {
		out["connections"] = []any{}
	}
	return out
}

func canonicalNodes(raw any) []any {
	switch items := raw.(type) {
	case nil:
		return []any{}
	case []any:
		out := make([]any, 0, len(items))
		for _, item := range items {
			if node, ok := item.(map[string]any); ok {
				out = append(out, canonicalNode(node))
			} else {
				out = append(out, deepCloneJSONValue(item))
			}
		}
		return out
	case []map[string]any:
		out := make([]any, 0, len(items))
		for _, node := range items {
			out = append(out, canonicalNode(node))
		}
		return out
	default:
		return []any{}
	}
}

func canonicalNode(node map[string]any) map[string]any {
	if node == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(node))
	for k, v := range node {
		if k == "createdAt" || k == "updatedAt" {
			continue
		}
		if k == "metadata" {
			if meta, ok := v.(map[string]any); ok && meta != nil {
				clonedMeta := make(map[string]any, len(meta))
				for mk, mv := range meta {
					if mk == "fileUploadProgress" || mk == "progress" {
						continue
					}
					clonedMeta[mk] = deepCloneJSONValue(mv)
				}
				out["metadata"] = clonedMeta
				continue
			}
		}
		out[k] = deepCloneJSONValue(v)
	}
	return out
}

func canonicalConnections(raw any) []any {
	switch items := raw.(type) {
	case nil:
		return []any{}
	case []any:
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, deepCloneJSONValue(item))
		}
		return out
	case []map[string]any:
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, deepCloneJSONValue(item))
		}
		return out
	default:
		return []any{}
	}
}

func deepCloneJSONValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		if typed == nil {
			return nil
		}
		out := make(map[string]any, len(typed))
		for k, item := range typed {
			out[k] = deepCloneJSONValue(item)
		}
		return out
	case []any:
		if typed == nil {
			return nil
		}
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = deepCloneJSONValue(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = deepCloneJSONValue(item)
		}
		return out
	default:
		return v
	}
}
