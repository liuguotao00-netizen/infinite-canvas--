package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

func buildProfileView(userID, canvasID string, userProfile, canvasProfile *agentmodel.AgentProfile) agentdto.AgentProfileView {
	layers := make([]agentdto.AgentProfileLayerView, 0, 2)
	userLayer := agentdto.AgentProfileLayerView{Scope: agentdto.AgentProfileScopeUser}
	if userProfile != nil {
		userLayer.Content, userLayer.Revision, userLayer.Hash, userLayer.UpdatedAt = userProfile.Content, userProfile.Revision, userProfile.Hash, userProfile.UpdatedAt
	}
	layers = append(layers, userLayer)
	if strings.TrimSpace(canvasID) != "" {
		canvasLayer := agentdto.AgentProfileLayerView{Scope: agentdto.AgentProfileScopeCanvas, CanvasID: strings.TrimSpace(canvasID)}
		if canvasProfile != nil {
			canvasLayer.Content, canvasLayer.Revision, canvasLayer.Hash, canvasLayer.UpdatedAt = canvasProfile.Content, canvasProfile.Revision, canvasProfile.Hash, canvasProfile.UpdatedAt
		}
		layers = append(layers, canvasLayer)
	}
	raw, _ := json.Marshal(layers)
	sum := sha256.Sum256(raw)
	parts := make([]string, 0, len(layers))
	for _, layer := range layers {
		parts = append(parts, fmt.Sprintf("%s:%s:%d", layer.Scope, layer.CanvasID, layer.Revision))
	}
	return agentdto.AgentProfileView{Revision: strings.Join(parts, "|"), Hash: hex.EncodeToString(sum[:]), Layers: layers}
}

// isUniqueViolation 识别数据库唯一键冲突（PostgreSQL SQLSTATE 23505 / duplicate key / 哨兵错误），
// 避免将连接断开等非冲突数据库错误误报为 409。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrDuplicateKey) {
		return true
	}
	type sqlStateError interface {
		SQLState() string
	}
	var stateErr sqlStateError
	if errors.As(err, &stateErr) && stateErr.SQLState() == "23505" {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "23505") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique constraint")
}

// Profile 返回当前用户及可选画布的分层长期偏好视图。
func (s *Service) Profile(ctx context.Context, userID, canvasID string) (agentdto.AgentProfileView, error) {
	userProfile, _, err := s.store.GetProfile(ctx, userID, agentdto.AgentProfileScopeUser, "")
	if err != nil {
		return agentdto.AgentProfileView{}, err
	}
	var canvasProfile *agentmodel.AgentProfile
	if strings.TrimSpace(canvasID) != "" {
		canvasProfile, _, err = s.store.GetProfile(ctx, userID, agentdto.AgentProfileScopeCanvas, strings.TrimSpace(canvasID))
		if err != nil {
			return agentdto.AgentProfileView{}, err
		}
	}
	return buildProfileView(userID, canvasID, userProfile, canvasProfile), nil
}

// UpdateProfile 更新用户级或画布级长期偏好；配置了 CanvasAccessPort 时直接承担画布归属校验，
// 仅在唯一键冲突时映射为 409，其他存储错误原样返回。
func (s *Service) UpdateProfile(ctx context.Context, userID string, input agentdto.AgentProfileUpdateRequest) (agentdto.AgentProfileView, error) {
	scope := strings.TrimSpace(input.Scope)
	canvasID := strings.TrimSpace(input.CanvasID)
	switch scope {
	case agentdto.AgentProfileScopeUser:
		if canvasID != "" {
			return agentdto.AgentProfileView{}, kernel.BadRequest("用户级长期偏好不能带 canvasId")
		}
	case agentdto.AgentProfileScopeCanvas:
		if canvasID == "" {
			return agentdto.AgentProfileView{}, kernel.BadRequest("画布级长期偏好缺少 canvasId")
		}
		if s.canvasAccess != nil {
			if err := s.canvasAccess.CheckProjectAccess(ctx, userID, canvasID); err != nil {
				return agentdto.AgentProfileView{}, kernel.NotFound("画布不存在或无权访问")
			}
		}
	default:
		return agentdto.AgentProfileView{}, kernel.BadRequest("长期偏好作用域无效")
	}
	content := strings.TrimSpace(input.Content)
	if err := agentservice.ValidateProfileContent(content); err != nil {
		return agentdto.AgentProfileView{}, badRequest(err)
	}
	var view agentdto.AgentProfileView
	err := s.store.Transaction(ctx, func(tx Store) error {
		existing, found, err := tx.GetProfileForUpdate(ctx, userID, scope, canvasID)
		if err != nil {
			return err
		}
		now := nowUTC()
		if !found || existing == nil {
			if input.ExpectedRevision != 0 {
				return conflict("长期偏好已被其他操作修改，请刷新后重试")
			}
			if content == "" {
				return nil
			}
			profile := &agentmodel.AgentProfile{
				ID: uuid.NewString(), UserID: strings.TrimSpace(userID), Scope: scope, CanvasID: canvasID,
				Content: content, Revision: 1, Hash: agentservice.HashProfileContent(content), CreatedAt: now, UpdatedAt: now,
			}
			if err := tx.CreateProfile(ctx, profile); err != nil {
				if isUniqueViolation(err) {
					return conflict("长期偏好已被其他操作创建，请刷新后重试")
				}
				return err
			}
		} else {
			if existing.Revision != input.ExpectedRevision {
				return conflict("长期偏好已被其他操作修改，请刷新后重试")
			}
			existing.Content = content
			existing.Revision++
			existing.Hash = agentservice.HashProfileContent(content)
			existing.UpdatedAt = now
			if err := tx.SaveProfile(ctx, existing); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.record("profile_update", "error")
		return agentdto.AgentProfileView{}, err
	}
	view, err = s.Profile(ctx, userID, canvasID)
	if err != nil {
		return agentdto.AgentProfileView{}, err
	}
	s.record("profile_update", "ok")
	s.logger.Info("agent profile updated", "user_id", userID, "scope", scope, "canvas_id", canvasID)
	return view, nil
}

func profileSnapshotLayers(view agentdto.AgentProfileView) []agentservice.ProfileLayerContent {
	layers := make([]agentservice.ProfileLayerContent, 0, len(view.Layers))
	for _, layer := range view.Layers {
		if strings.TrimSpace(layer.Content) == "" {
			continue
		}
		layers = append(layers, agentservice.ProfileLayerContent{
			Scope: layer.Scope, CanvasID: layer.CanvasID, Content: layer.Content, Revision: layer.Revision, Hash: layer.Hash,
		})
	}
	return layers
}

func decodeProfileSnapshot(raw string) (agentservice.ProfileSnapshotPayload, error) {
	payload := agentservice.ProfileSnapshotPayload{}
	if strings.TrimSpace(raw) == "" {
		return payload, nil
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return agentservice.ProfileSnapshotPayload{}, err
	}
	if payload.Layers == nil {
		payload.Layers = []agentservice.ProfileLayerContent{}
	}
	return payload, nil
}
