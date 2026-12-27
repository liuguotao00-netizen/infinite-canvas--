package application

import (
	"context"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// MemoryDocument 返回当前用户长期记忆视图。
func (s *Service) MemoryDocument(ctx context.Context, userID string) (agentdto.MemoryDocumentView, error) {
	return s.memory.Document(ctx, userID)
}

func (s *Service) SaveMemoryDocument(ctx context.Context, userID string, expectedRevision int64, entries []agentdto.MemoryEntryInput) (agentdto.MemoryDocumentView, error) {
	return s.memory.SaveEntries(ctx, userID, expectedRevision, entries)
}

func (s *Service) UpdateMemorySettings(ctx context.Context, userID, mode string) (agentdto.MemoryDocumentView, error) {
	return s.memory.UpdateMode(ctx, userID, mode)
}

func (s *Service) MemoryRevisions(ctx context.Context, userID, status string, limit int) ([]agentdto.MemoryRevisionView, error) {
	return s.memory.Revisions(ctx, userID, status, limit)
}

func (s *Service) UndoMemoryRevision(ctx context.Context, userID, revisionID string) (agentdto.MemoryDocumentView, error) {
	return s.memory.Undo(ctx, userID, revisionID)
}

func (s *Service) DecideMemoryRevision(ctx context.Context, userID, revisionID, decision string) (agentdto.MemoryDocumentView, error) {
	return s.memory.Decide(ctx, userID, revisionID, decision)
}

func (s *Service) AdminMemoryDocuments(ctx context.Context, actorRole, userID string, page, pageSize int) (agentdto.AdminMemoryDocumentListResponse, error) {
	if strings.TrimSpace(actorRole) != "admin" {
		return agentdto.AdminMemoryDocumentListResponse{}, kernel.Forbidden("权限不足")
	}
	return s.memory.AdminDocuments(ctx, userID, page, pageSize)
}

func (s *Service) AgentProfile(ctx context.Context, userID, canvasID string) (agentdto.AgentProfileView, error) {
	return s.memory.Profile(ctx, userID, canvasID)
}

func (s *Service) UpdateAgentProfile(ctx context.Context, userID string, input agentdto.AgentProfileUpdateRequest) (agentdto.AgentProfileView, error) {
	if input.Scope == agentdto.AgentProfileScopeCanvas {
		if s.ports.Canvas == nil {
			return agentdto.AgentProfileView{}, kernel.NewAppError(503, "画布服务尚未就绪")
		}
		if _, err := s.ports.Canvas.GetProject(ctx, userID, strings.TrimSpace(input.CanvasID)); err != nil {
			return agentdto.AgentProfileView{}, kernel.NotFound("画布不存在或无权访问")
		}
	}
	return s.memory.UpdateProfile(ctx, userID, input)
}

func (s *Service) DeleteUserMemoryData(ctx context.Context, userID string) error {
	return s.memory.DeleteUserData(ctx, userID)
}

func (s *Service) getRunContext(ctx context.Context, runID string) (*agentmodel.AgentRunContext, error) {
	runCtx, found, err := s.store.GetRunContext(ctx, runID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	return runCtx, nil
}

func (s *Service) runContextMessages(runCtx *agentmodel.AgentRunContext) []agentservice.RunContextMessage {
	if runCtx == nil {
		return nil
	}
	return agentservice.BuildRunContextMessages(runCtx.MemoryMode, runCtx.MemoryJSON, runCtx.WorkRecallJSON, runCtx.ProfileJSON)
}

// insertRunContextMessagesSourced 在插入时显式标注 memory 归属；即使关闭记忆，仍注入的偏好按真实内容计入。
func insertRunContextMessagesSourced(messages []map[string]any, sources []messageSource, contextMessages []agentservice.RunContextMessage) ([]map[string]any, []messageSource) {
	if len(contextMessages) == 0 {
		return messages, sources
	}
	insertAt := len(messages)
	for index := len(messages) - 1; index >= 0; index-- {
		if role, _ := messages[index]["role"].(string); role == "user" {
			insertAt = index
			break
		}
	}
	inserted := make([]map[string]any, 0, len(contextMessages))
	insertedSources := make([]messageSource, 0, len(contextMessages))
	// 长期记忆、偏好与工作回忆统一属于 memory 分类；不按 role=user 推断。
	for _, message := range contextMessages {
		inserted = append(inserted, map[string]any{"role": "user", "content": message.Content})
		insertedSources = append(insertedSources, messageSource{Category: agentservice.ContextCategoryMemory})
	}
	out := make([]map[string]any, 0, len(messages)+len(inserted))
	out = append(out, messages[:insertAt]...)
	out = append(out, inserted...)
	out = append(out, messages[insertAt:]...)
	if len(sources) == 0 {
		return out, nil
	}
	nextSources := make([]messageSource, 0, len(out))
	prefixEnd := insertAt
	if prefixEnd > len(sources) {
		prefixEnd = len(sources)
	}
	nextSources = append(nextSources, sources[:prefixEnd]...)
	nextSources = append(nextSources, insertedSources...)
	if insertAt < len(sources) {
		nextSources = append(nextSources, sources[insertAt:]...)
	}
	return out, nextSources
}
