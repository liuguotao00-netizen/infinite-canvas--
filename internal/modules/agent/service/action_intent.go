package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/modules/agent/dto"
	"time"

	"github.com/google/uuid"
)

const (
	ApprovalTTL = 10 * time.Minute
)

func ApprovalExpiresAt(now time.Time) time.Time { return now.Add(ApprovalTTL) }

func fingerprint(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }

// FreezeAction 只接受由应用层预检生成的命令；摘要不含创建时钟和随机数据库主键。
func FreezeAction(i dto.ActionIntent, now time.Time) (dto.ActionCard, error) {
	if i.UserID == "" || i.ProjectID == "" || i.ConversationID == "" || i.RunID == "" || i.CallID == "" || i.Version < 1 || i.Revision < 1 || i.PolicyRevision < 1 || !IsWriteTool(i.Tool) || (i.Runtime != "api" && i.Runtime != "external") || (i.Stage != "canvas" && i.Stage != "media" && i.Stage != "bridge") || !json.Valid([]byte(i.Command)) {
		return dto.ActionCard{}, errors.New("操作意图缺少归属、版本或合法命令")
	}
	i.ActionKey = fingerprint([]any{i.UserID, i.ProjectID, i.ConversationID, i.Runtime, i.RunID, i.CallID, i.Stage, i.Version})
	i.Digest = fingerprint([]any{i.ActionKey, i.Tool, i.Revision, i.PolicyRevision, i.PermissionVersion, i.StepID, i.StepVersion, i.Command})
	i.ID = uuid.NewString()
	i.CreatedAt = now
	return dto.ActionCard{Intent: i, Approval: dto.Approval{ID: uuid.NewString(), IntentID: i.ID, State: "pending", ExpiresAt: ApprovalExpiresAt(now)}, Attempt: dto.ExecutionAttempt{StepID: i.StepID, StepVersion: i.StepVersion, ID: i.ActionKey, IntentID: i.ID, State: "waiting"}}, nil
}
