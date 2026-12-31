package service

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/repository"
)

// PurgeUserKnowledgeTx 在删号/注销外层事务内删除指定用户的全部私有知识源与知识条目。
func PurgeUserKnowledgeTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		return errors.New("删号清理私有知识库缺少事务连接")
	}
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	return repository.NewStore(tx).DeleteUserKnowledgeTx(ctx, tx, userID)
}
