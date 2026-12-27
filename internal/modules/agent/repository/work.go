package repository

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"time"
)

// WorkReceipts 计划不受审批卡片分页上限影响，但仍施加硬上限防止超长会话全表扫描爆内存。
func (s *Store) WorkReceipts(ctx context.Context, u, p, c string, since time.Time) ([]dto.ActionCard, error) {
	db := s.db.WithContext(ctx)
	var intents []agentmodel.ActionIntent
	if err := db.Where("user_id=? AND project_id=? AND conversation_id=? AND created_at>=?", u, p, c, since).Order("created_at DESC, id DESC").Limit(500).Find(&intents).Error; err != nil {
		return nil, err
	}
	if len(intents) == 0 {
		return nil, nil
	}
	ids := []string{}
	for _, i := range intents {
		ids = append(ids, i.ID)
	}
	var attempts []agentmodel.ExecutionAttempt
	var approvals []agentmodel.Approval
	if err := db.Where("intent_id IN ?", ids).Find(&attempts).Error; err != nil {
		return nil, err
	}
	if err := db.Where("intent_id IN ?", ids).Find(&approvals).Error; err != nil {
		return nil, err
	}
	am := map[string]dto.Approval{}
	em := map[string]dto.ExecutionAttempt{}
	for _, v := range approvals {
		am[v.IntentID] = dto.Approval(v)
	}
	for _, v := range attempts {
		em[v.IntentID] = dto.ExecutionAttempt(v)
	}
	out := []dto.ActionCard{}
	for _, i := range intents {
		out = append(out, dto.ActionCard{Intent: dto.ActionIntent(i), Approval: am[i.ID], Attempt: em[i.ID]})
	}
	return out, nil
}
func (s *Store) ReadWork(ctx context.Context, user, project, conversation string) (dto.WorkSnapshot, error) {
	var row agentmodel.ConversationWork
	var out dto.WorkSnapshot
	e := s.db.WithContext(ctx).Where("user_id=? AND project_id=? AND conversation_id=?", user, project, conversation).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	if e = json.Unmarshal([]byte(row.Payload), &out); e != nil {
		return out, e
	}
	out.Version = row.Version
	return out, nil
}

// SaveWork 将版本与内容一次写入，禁止旧表单答案覆盖后续版本。
func (s *Store) SaveWork(ctx context.Context, user, project, conversation string, out dto.WorkSnapshot) (bool, error) {
	data, e := json.Marshal(out)
	if e != nil {
		return false, e
	}
	row := agentmodel.ConversationWork{UserID: user, ProjectID: project, ConversationID: conversation, Version: out.Version, Payload: string(data)}
	var saved bool
	err := s.Transaction(ctx, func(tx *Store) error {
		if err := ensureConversationNotDeletedTx(ctx, tx.db, user, project, conversation); err != nil {
			return err
		}
		db := tx.db.WithContext(ctx)
		var r *gorm.DB
		if row.Version == 1 {
			r = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		} else {
			r = db.Model(&row).Where("version=?", row.Version-1).Updates(map[string]any{"version": row.Version, "payload": row.Payload})
		}
		if r.Error != nil {
			return r.Error
		}
		saved = r.RowsAffected == 1
		return nil
	})
	return saved, err
}
