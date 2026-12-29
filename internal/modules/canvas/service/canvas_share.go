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
	sharedassets "mfncanvas/internal/shared/assets"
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
	ID              any                      `json:"id"`
	Title           any                      `json:"title"`
	CreatedAt       any                      `json:"createdAt"`
	UpdatedAt       any                      `json:"updatedAt"`
	BackgroundMode  any                      `json:"backgroundMode"`
	ConnectionStyle any                      `json:"connectionStyle,omitempty"`
	ShowImageInfo   any                      `json:"showImageInfo"`
	Viewport        map[string]any           `json:"viewport"`
	ChatSessions    []any                    `json:"chatSessions"`
	ActiveChatID    any                      `json:"activeChatId"`
	Nodes           []PublicCanvasNode       `json:"nodes"`
	Connections     []PublicCanvasConnection `json:"connections"`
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
// 样片字段（videoDraft / videoDraftStage）不走无条件透传，由 projectPublicVideoDraftBadge
// 严格仅对已就绪样片投影只读徽标，绝不暴露进行中态、错误或源任务 ID。
func isPublicCanvasMetadataKey(key string) bool {
	switch key {
	case "content", "previewContent", "videoPreview", "richText", "textFormat", "composerContent", "prompt", "status", "fontSize",
		"generationMode", "generationType", "model", "size", "quality", "transparentBackground",
		"imageResolution", "imageParameters", "imageOutputFormat",
		"count", "seconds", "vquality", "mode", "negativePrompt", "generateAudio", "watermark",
		"multiShot", "shotType", "cameraControl", "videoReferenceMode", "videoEditOperation",
		"audioVoice", "audioFormat", "audioSpeed", "audioInstructions",
		"naturalWidth", "naturalHeight", "freeResize", "isBatchRoot",
		"batchRootId", "batchChildIds", "batchUsesReferenceImages", "primaryImageId",
		"imageBatchExpanded", "mimeType", "bytes", "durationMs", "hasAudio", "assetTags",
		"workflowKind", "workflowTitle", "workflowDescription",
		"groupId", "collapsed", "accentColor", "expandedHeight",
		"storageKey":
		return true
	default:
		return false
	}
}

// isPublicCanvasForbiddenKey 判断公开分享时需要剥离的敏感字段。
func isPublicCanvasForbiddenKey(key string) bool {
	switch key {
	case "apiKey", "assetId", "storageKey", "taskId", "taskBackend", "taskStatus", "taskProgress",
		"taskStage", "taskCreatedAt", "taskUpdatedAt",
		"videoDraftSourceTaskId", "videoDraftError",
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
	if !found {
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
		BackgroundMode: source["backgroundMode"], ConnectionStyle: source["connectionStyle"], ShowImageInfo: source["showImageInfo"],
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
	nodeType := canvasStringValue(node["type"])
	if isCanvasMediaKind(nodeType) {
		resourceID := ""
		for _, candidate := range []string{
			canvasStringValue(metadata["storageKey"]),
			canvasStringValue(metadata["resourceKey"]),
			canvasStringValue(metadata["content"]),
		} {
			if ids := sharedassets.ExtractResourceIDsFromDirectValues(candidate); len(ids) > 0 {
				resourceID = ids[0]
				break
			}
		}
		if resourceID != "" {
			allowedResources[resourceID] = true
			publicMetadata["content"] = sharedCanvasResourceURL(token, resourceID)
		} else {
			delete(publicMetadata, "content")
		}
	}
	rewritePublicCanvasPreviewMetadata(metadata, publicMetadata, token, allowedResources)
	projectPublicVideoDraftBadge(nodeType, metadata, publicMetadata)
	delete(publicMetadata, "storageKey")
	delete(publicMetadata, "resourceKey")
	// 收集已通过白名单净化的公开 metadata 中内嵌的全部合法资源 ID（如多 URL Markdown、richText 内 resourceKey/resourceId），
	// 供公开分享资源访问与跨账号克隆单源复用。
	for _, id := range sharedassets.ExtractResourceIDsFromAny(publicMetadata) {
		allowedResources[id] = true
	}
	result.Metadata = publicMetadata
	return result, true
}

// projectPublicVideoDraftBadge 在公开分享视图中仅为已就绪视频样片投影只读徽标字段，
// 绝不透传 draft_generating / final_generating / final_ready、videoDraftError 或 videoDraftSourceTaskId。
func projectPublicVideoDraftBadge(nodeType string, rawMeta, publicMeta map[string]any) {
	if strings.ToLower(strings.TrimSpace(nodeType)) != "video" || rawMeta == nil || publicMeta == nil {
		return
	}
	rawDraft, _ := rawMeta["videoDraft"].(bool)
	rawStage := strings.TrimSpace(canvasStringValue(rawMeta["videoDraftStage"]))
	switch rawStage {
	case "draft_ready":
		if rawDraft {
			publicMeta["videoDraft"] = true
			publicMeta["videoDraftStage"] = "draft_ready"
		}
	case "":
		if rawDraft && strings.TrimSpace(canvasStringValue(publicMeta["content"])) != "" {
			publicMeta["videoDraft"] = true
			publicMeta["videoDraftStage"] = "draft_ready"
		}
	}
}

// rewritePublicCanvasPreviewMetadata 将视频封面字段（previewContent / videoPreview）中的站内资源引用重写为公开分享资源 URL，
// 既保证公开分享浏览与跨账号克隆保留视频封面，又绝不泄露源账号 storageKey/assetId。
func rewritePublicCanvasPreviewMetadata(rawMeta, publicMeta map[string]any, token string, allowedResources map[string]bool) {
	if rawPreview := canvasStringValue(rawMeta["previewContent"]); rawPreview != "" {
		if ids := sharedassets.ExtractResourceIDsFromDirectValues(rawPreview); len(ids) > 0 {
			allowedResources[ids[0]] = true
			publicMeta["previewContent"] = sharedCanvasResourceURL(token, ids[0])
		}
	}
	switch rawVP := rawMeta["videoPreview"].(type) {
	case string:
		if ids := sharedassets.ExtractResourceIDsFromDirectValues(rawVP); len(ids) > 0 {
			allowedResources[ids[0]] = true
			publicMeta["videoPreview"] = sharedCanvasResourceURL(token, ids[0])
		}
	case map[string]any:
		publicVP, _ := publicMeta["videoPreview"].(map[string]any)
		if publicVP == nil {
			return
		}
		delete(publicVP, "resourceKey")
		delete(publicVP, "resource_key")
		resourceID := ""
		for _, field := range []string{"storageKey", "resourceKey", "content", "url", "posterUrl", "coverUrl"} {
			if ids := sharedassets.ExtractResourceIDsFromDirectValues(canvasStringValue(rawVP[field])); len(ids) > 0 {
				resourceID = ids[0]
				break
			}
		}
		if resourceID != "" {
			allowedResources[resourceID] = true
			sharedURL := sharedCanvasResourceURL(token, resourceID)
			rewroteField := false
			for _, field := range []string{"content", "url", "posterUrl", "coverUrl"} {
				if canvasStringValue(rawVP[field]) != "" {
					publicVP[field] = sharedURL
					rewroteField = true
				}
			}
			if !rewroteField {
				publicVP["content"] = sharedURL
			}
		}
	}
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
