package service

import (
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"

	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mfncanvas/internal/platform/secret"
	"strings"
	"time"

	"gorm.io/gorm"
)

type CanvasShareRequest struct {
	ExpiresDays int  `json:"expiresDays"`
	Rotate      bool `json:"rotate"`
}

type CanvasShareStatus struct {
	Enabled   bool       `json:"enabled"`
	Token     string     `json:"token,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
}

// PublicCanvasProject 是公开分享画布的显式白名单投影 DTO：
// 顶层字段与节点/连线字段逐项固定，metadata 经白名单键与敏感键剥离后再输出。
type PublicCanvasProjectView struct {
	ID             any                      `json:"id"`
	Title          any                      `json:"title"`
	CreatedAt      any                      `json:"createdAt"`
	UpdatedAt      any                      `json:"updatedAt"`
	BackgroundMode any                      `json:"backgroundMode"`
	ShowImageInfo  any                      `json:"showImageInfo"`
	Viewport       map[string]any           `json:"viewport"`
	ChatSessions   []any                    `json:"chatSessions"`
	ActiveChatID   any                      `json:"activeChatId"`
	Nodes          []PublicCanvasNode       `json:"nodes"`
	Connections    []PublicCanvasConnection `json:"connections"`
}

type PublicCanvasNode struct {
	ID       any            `json:"id"`
	Type     any            `json:"type"`
	Title    any            `json:"title"`
	Position any            `json:"position"`
	Width    any            `json:"width"`
	Height   any            `json:"height"`
	ParentID any            `json:"parentId"`
	Metadata map[string]any `json:"metadata"`
}

type PublicCanvasConnection struct {
	ID           any `json:"id"`
	FromNodeID   any `json:"fromNodeId"`
	ToNodeID     any `json:"toNodeId"`
	FromHandleID any `json:"fromHandleId"`
	ToHandleID   any `json:"toHandleId"`
}

type PublicCanvasShare struct {
	Project   PublicCanvasProjectView `json:"project"`
	ExpiresAt *time.Time              `json:"expiresAt,omitempty"`
}

// isPublicCanvasMetadataKey 判断节点 metadata 字段是否允许出现在公开分享中。
func isPublicCanvasMetadataKey(key string) bool {
	switch key {
	case "content", "textFormat", "composerContent", "prompt", "status", "fontSize",
		"generationMode", "generationType", "model", "size", "quality", "transparentBackground",
		"count", "seconds", "vquality", "generateAudio", "watermark",
		"audioVoice", "audioFormat", "audioSpeed", "audioInstructions",
		"naturalWidth", "naturalHeight", "freeResize", "isBatchRoot",
		"batchRootId", "batchChildIds", "batchUsesReferenceImages", "primaryImageId",
		"imageBatchExpanded", "mimeType", "bytes", "durationMs", "hasAudio", "assetTags",
		"workflowKind", "workflowTitle", "workflowDescription",
		"storageKey":
		return true
	default:
		return false
	}
}

// isPublicCanvasForbiddenKey 判断公开分享时需要剥离的敏感字段。
func isPublicCanvasForbiddenKey(key string) bool {
	switch key {
	case "apiKey", "storageKey", "taskId", "taskStatus", "taskProgress",
		"taskStage", "taskCreatedAt", "taskUpdatedAt",
		"errorDetails", "references":
		return true
	default:
		return false
	}
}

func SharedCanvasProject(store *gorm.DB, token string) (*canvasmodel.CanvasShare, canvasmodel.CanvasProject, error) {
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 128 {
		return nil, canvasmodel.CanvasProject{}, gorm.ErrRecordNotFound
	}
	share, err := canvasrepository.NewStore(store).CanvasShareByTokenHash(CanvasShareTokenHash(token))
	if err != nil {
		return nil, canvasmodel.CanvasProject{}, err
	}
	// 分享必须显式启用且未过期；禁用或过期一律按不存在处理。
	if !share.Enabled || (share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now())) {
		return nil, canvasmodel.CanvasProject{}, gorm.ErrRecordNotFound
	}
	project, found, err := canvasrepository.NewStore(store).FindUserCanvasProject(share.OwnerKey, share.ProjectID)
	if err != nil {
		return nil, canvasmodel.CanvasProject{}, err
	}
	if !found || project.DeletedAt != "" {
		return nil, canvasmodel.CanvasProject{}, gorm.ErrRecordNotFound
	}
	return share, project, nil
}

func CanvasShareStatusView(share *canvasmodel.CanvasShare) (CanvasShareStatus, error) {
	if share == nil || !share.Enabled || (share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now())) {
		return CanvasShareStatus{Enabled: false}, nil
	}
	token, err := secret.DecryptFor(secret.DomainCanvasShareToken, share.TokenCipher)
	if err != nil {
		return CanvasShareStatus{}, err
	}
	createdAt := share.CreatedAt
	return CanvasShareStatus{Enabled: true, Token: token, ExpiresAt: share.ExpiresAt, CreatedAt: &createdAt}, nil
}

func NewCanvasShareToken() (string, error) {
	payload := make([]byte, 32)
	if _, err := rand.Read(payload); err != nil {
		return "", fmt.Errorf("生成分享令牌失败：%w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func CanvasShareTokenHash(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func PublicCanvasProject(project canvasmodel.CanvasProject, token string) (PublicCanvasProjectView, map[string]bool, error) {
	var source map[string]any
	if json.Unmarshal([]byte(project.ProjectData), &source) != nil {
		return PublicCanvasProjectView{}, nil, errors.New("分享画布数据格式无效")
	}
	allowedResources := map[string]bool{}
	result := PublicCanvasProjectView{
		ID: source["id"], Title: source["title"], CreatedAt: source["createdAt"], UpdatedAt: source["updatedAt"],
		BackgroundMode: source["backgroundMode"], ShowImageInfo: source["showImageInfo"],
		Viewport: normalizeCanvasViewport(source["viewport"]), Connections: publicCanvasConnections(source["connections"]),
		ChatSessions: []any{}, ActiveChatID: nil,
	}
	rawNodes, _ := source["nodes"].([]any)
	nodes := make([]PublicCanvasNode, 0, len(rawNodes))
	for _, rawNode := range rawNodes {
		if node, ok := publicCanvasNode(rawNode, token, allowedResources); ok {
			nodes = append(nodes, node)
		}
	}
	result.Nodes = nodes
	return result, allowedResources, nil
}

func publicCanvasNode(value any, token string, allowedResources map[string]bool) (PublicCanvasNode, bool) {
	node, _ := value.(map[string]any)
	if node == nil || strings.TrimSpace(fmt.Sprint(node["id"])) == "" || strings.TrimSpace(fmt.Sprint(node["type"])) == "" {
		return PublicCanvasNode{}, false
	}
	result := PublicCanvasNode{
		ID: node["id"], Type: node["type"], Title: node["title"], Position: node["position"],
		Width: node["width"], Height: node["height"], ParentID: node["parentId"],
	}
	metadata, _ := node["metadata"].(map[string]any)
	publicMetadata := map[string]any{}
	for key, item := range metadata {
		if !isPublicCanvasMetadataKey(key) {
			continue
		}
		publicMetadata[key] = scrubPublicCanvasValue(item)
	}
	resourceID := firstCanvasResourceID(fmt.Sprint(metadata["storageKey"]), fmt.Sprint(metadata["content"]))
	if resourceID != "" {
		allowedResources[resourceID] = true
		publicMetadata["content"] = sharedCanvasResourceURL(token, resourceID)
	} else if nodeType := fmt.Sprint(node["type"]); nodeType == "image" || nodeType == "video" || nodeType == "audio" || nodeType == "panorama" {
		delete(publicMetadata, "content")
	}
	delete(publicMetadata, "storageKey")
	result.Metadata = publicMetadata
	return result, true
}

func publicCanvasConnections(value any) []PublicCanvasConnection {
	rawConnections, _ := value.([]any)
	result := make([]PublicCanvasConnection, 0, len(rawConnections))
	for _, raw := range rawConnections {
		connection, _ := raw.(map[string]any)
		if connection == nil {
			continue
		}
		result = append(result, PublicCanvasConnection{
			ID: connection["id"], FromNodeID: connection["fromNodeId"], ToNodeID: connection["toNodeId"],
			FromHandleID: connection["fromHandleId"], ToHandleID: connection["toHandleId"],
		})
	}
	return result
}

func scrubPublicCanvasValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(item))
		for key, child := range item {
			if isPublicCanvasForbiddenKey(key) {
				continue
			}
			result[key] = scrubPublicCanvasValue(child)
		}
		return result
	case []any:
		result := make([]any, len(item))
		for index, child := range item {
			result[index] = scrubPublicCanvasValue(child)
		}
		return result
	default:
		return value
	}
}

func sharedCanvasResourceURL(token, resourceID string) string {
	return "/api/public/canvas-shares/" + token + "/resources/" + resourceID + "/file"
}

func normalizeCanvasViewport(value any) map[string]any {
	fallback := map[string]any{"x": float64(0), "y": float64(0), "k": float64(1)}
	raw, _ := value.(map[string]any)
	if raw == nil {
		return fallback
	}
	x, okX := viewportFiniteNumber(raw["x"])
	y, okY := viewportFiniteNumber(raw["y"])
	k, okK := viewportFiniteNumber(raw["k"])
	if !okX || !okY || !okK || k <= 0 {
		return fallback
	}
	return map[string]any{"x": x, "y": y, "k": k}
}

func viewportFiniteNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	case float32:
		return viewportFiniteNumber(float64(v))
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}
