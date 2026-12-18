package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/secret"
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

type PublicCanvasShare struct {
	Project   map[string]any `json:"project"`
	ExpiresAt *time.Time     `json:"expiresAt,omitempty"`
}

var publicCanvasMetadataKeys = map[string]bool{
	"content": true, "textFormat": true, "composerContent": true, "prompt": true, "status": true, "fontSize": true,
	"generationMode": true, "generationType": true, "model": true, "size": true, "quality": true, "transparentBackground": true,
	"count": true, "seconds": true, "vquality": true, "generateAudio": true, "watermark": true,
	"audioVoice": true, "audioFormat": true, "audioSpeed": true, "audioInstructions": true,
	"naturalWidth": true, "naturalHeight": true, "freeResize": true, "isBatchRoot": true,
	"batchRootId": true, "batchChildIds": true, "batchUsesReferenceImages": true, "primaryImageId": true,
	"imageBatchExpanded": true, "mimeType": true, "bytes": true, "durationMs": true, "hasAudio": true, "assetTags": true,
	"workflowKind": true, "workflowTitle": true, "workflowDescription": true,
	"storageKey": true,
}

var publicCanvasForbiddenKeys = map[string]bool{
	"apiKey": true, "storageKey": true, "taskId": true, "taskStatus": true, "taskProgress": true,
	"taskStage": true, "taskCreatedAt": true, "taskUpdatedAt": true,
	"errorDetails": true, "references": true,
}

func CanvasShareStatusForUser(userID, projectID string) (CanvasShareStatus, error) {
	if _, found, err := repository.FindUserCanvasProject(userID, projectID); err != nil {
		return CanvasShareStatus{}, err
	} else if !found {
		return CanvasShareStatus{}, kernel.NewAppError(404, "画布不存在")
	}
	share, err := repository.CanvasShareForProject(userID, projectID)
	if repository.IsCanvasShareNotFound(err) {
		return CanvasShareStatus{Enabled: false}, nil
	}
	if err != nil {
		return CanvasShareStatus{}, err
	}
	return canvasShareStatusView(share)
}

func CreateCanvasShare(userID, projectID string, req CanvasShareRequest) (CanvasShareStatus, error) {
	if req.ExpiresDays < 0 || req.ExpiresDays > 365 {
		return CanvasShareStatus{}, BadAuthRequest("分享有效期必须在 0 到 365 天之间")
	}
	project, found, err := repository.FindUserCanvasProject(userID, projectID)
	if err != nil {
		return CanvasShareStatus{}, err
	}
	if !found || project.DeletedAt != "" {
		return CanvasShareStatus{}, kernel.NewAppError(404, "画布不存在")
	}
	share, err := repository.CanvasShareForProject(userID, projectID)
	if repository.IsCanvasShareNotFound(err) {
		share = &model.CanvasShare{ID: uuid.NewString(), UserID: userID, ProjectID: projectID}
	} else if err != nil {
		return CanvasShareStatus{}, err
	}
	if req.Rotate || strings.TrimSpace(share.TokenCipher) == "" {
		token, tokenErr := newCanvasShareToken()
		if tokenErr != nil {
			return CanvasShareStatus{}, tokenErr
		}
		share.TokenHash = canvasShareTokenHash(token)
		cipher, encErr := secret.Encrypt(token)
		if encErr != nil {
			return CanvasShareStatus{}, encErr
		}
		share.TokenCipher = cipher
	}
	share.Enabled = true
	share.ExpiresAt = nil
	if req.ExpiresDays > 0 {
		expiresAt := time.Now().Add(time.Duration(req.ExpiresDays) * 24 * time.Hour)
		share.ExpiresAt = &expiresAt
	}
	if err := repository.SaveCanvasShare(share); err != nil {
		return CanvasShareStatus{}, err
	}
	return canvasShareStatusView(share)
}

func DeleteCanvasShare(userID, projectID string) error {
	if _, found, err := repository.FindUserCanvasProject(userID, projectID); err != nil {
		return err
	} else if !found {
		return kernel.NewAppError(404, "画布不存在")
	}
	return repository.DeleteCanvasShare(userID, projectID)
}

func PublicCanvasShareByToken(token string) (PublicCanvasShare, error) {
	share, project, err := sharedCanvasProject(token)
	if err != nil {
		return PublicCanvasShare{}, err
	}
	publicProject, _, err := publicCanvasProject(project, token)
	if err != nil {
		return PublicCanvasShare{}, err
	}
	return PublicCanvasShare{Project: publicProject, ExpiresAt: share.ExpiresAt}, nil
}

func SharedCanvasResource(token, resourceID string) (model.Resource, error) {
	share, project, err := sharedCanvasProject(token)
	if err != nil {
		return model.Resource{}, err
	}
	_, allowed, err := publicCanvasProject(project, token)
	if err != nil {
		return model.Resource{}, err
	}
	if !allowed[resourceID] {
		return model.Resource{}, gorm.ErrRecordNotFound
	}
	return GetReadyResource(share.UserID, resourceID)
}

func sharedCanvasProject(token string) (*model.CanvasShare, model.CanvasProject, error) {
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 128 {
		return nil, model.CanvasProject{}, gorm.ErrRecordNotFound
	}
	share, err := repository.CanvasShareByTokenHash(canvasShareTokenHash(token))
	if err != nil {
		return nil, model.CanvasProject{}, err
	}
	if share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now()) {
		return nil, model.CanvasProject{}, gorm.ErrRecordNotFound
	}
	project, found, err := repository.FindUserCanvasProject(share.UserID, share.ProjectID)
	if err != nil {
		return nil, model.CanvasProject{}, err
	}
	if !found || project.DeletedAt != "" {
		return nil, model.CanvasProject{}, gorm.ErrRecordNotFound
	}
	return share, project, nil
}

func canvasShareStatusView(share *model.CanvasShare) (CanvasShareStatus, error) {
	if share == nil || !share.Enabled || (share.ExpiresAt != nil && !share.ExpiresAt.After(time.Now())) {
		return CanvasShareStatus{Enabled: false}, nil
	}
	token, err := secret.Decrypt(share.TokenCipher)
	if err != nil {
		return CanvasShareStatus{}, err
	}
	createdAt := share.CreatedAt
	return CanvasShareStatus{Enabled: true, Token: token, ExpiresAt: share.ExpiresAt, CreatedAt: &createdAt}, nil
}

func newCanvasShareToken() (string, error) {
	payload := make([]byte, 32)
	if _, err := rand.Read(payload); err != nil {
		return "", fmt.Errorf("生成分享令牌失败：%w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func canvasShareTokenHash(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func publicCanvasProject(project model.CanvasProject, token string) (map[string]any, map[string]bool, error) {
	var source map[string]any
	if json.Unmarshal([]byte(project.ProjectData), &source) != nil {
		return nil, nil, errors.New("分享画布数据格式无效")
	}
	allowedResources := map[string]bool{}
	result := map[string]any{
		"id":             source["id"],
		"title":          source["title"],
		"createdAt":      source["createdAt"],
		"updatedAt":      source["updatedAt"],
		"backgroundMode": source["backgroundMode"],
		"showImageInfo":  source["showImageInfo"],
		"viewport":       normalizeCanvasViewport(source["viewport"]),
		"connections":    publicCanvasConnections(source["connections"]),
		"chatSessions":   []any{},
		"activeChatId":   nil,
	}
	rawNodes, _ := source["nodes"].([]any)
	nodes := make([]any, 0, len(rawNodes))
	for _, rawNode := range rawNodes {
		if node, ok := publicCanvasNode(rawNode, token, allowedResources); ok {
			nodes = append(nodes, node)
		}
	}
	result["nodes"] = nodes
	return result, allowedResources, nil
}

func publicCanvasNode(value any, token string, allowedResources map[string]bool) (map[string]any, bool) {
	node, _ := value.(map[string]any)
	if node == nil || strings.TrimSpace(fmt.Sprint(node["id"])) == "" || strings.TrimSpace(fmt.Sprint(node["type"])) == "" {
		return nil, false
	}
	result := map[string]any{
		"id": node["id"], "type": node["type"], "title": node["title"], "position": node["position"],
		"width": node["width"], "height": node["height"], "parentId": node["parentId"],
	}
	metadata, _ := node["metadata"].(map[string]any)
	publicMetadata := map[string]any{}
	for key, item := range metadata {
		if !publicCanvasMetadataKeys[key] {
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
	result["metadata"] = publicMetadata
	return result, true
}

func publicCanvasConnections(value any) []any {
	rawConnections, _ := value.([]any)
	result := make([]any, 0, len(rawConnections))
	for _, raw := range rawConnections {
		connection, _ := raw.(map[string]any)
		if connection == nil {
			continue
		}
		result = append(result, map[string]any{
			"id": connection["id"], "fromNodeId": connection["fromNodeId"], "toNodeId": connection["toNodeId"],
			"fromHandleId": connection["fromHandleId"], "toHandleId": connection["toHandleId"],
		})
	}
	return result
}

func scrubPublicCanvasValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(item))
		for key, child := range item {
			if publicCanvasForbiddenKeys[key] {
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
