package service

import (
	"context"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type aiLogContextKey struct{}

// AICallLogMeta 保存一次任务执行期间所有上游调用的归属信息，由出站层统一写入 ai_call_logs。
type AICallLogMeta struct {
	UserID          string
	UserDisplayName string
	TaskID          string
	BillingOrderID  string
	ChannelID       string
	ChannelName     string
	Model           string
	Capability      string
	Credits         float64
}

func WithAICallLogMeta(ctx context.Context, meta AICallLogMeta) context.Context {
	return withAICallLogMeta(ctx, meta)
}

func withAICallLogMeta(ctx context.Context, meta AICallLogMeta) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	current, _ := ctx.Value(aiLogContextKey{}).(AICallLogMeta)
	merged := current
	if meta.UserID != "" {
		merged.UserID = meta.UserID
	}
	if meta.UserDisplayName != "" {
		merged.UserDisplayName = meta.UserDisplayName
	}
	if meta.TaskID != "" {
		merged.TaskID = meta.TaskID
	}
	if meta.BillingOrderID != "" {
		merged.BillingOrderID = meta.BillingOrderID
	}
	if meta.ChannelID != "" {
		merged.ChannelID = meta.ChannelID
	}
	if meta.ChannelName != "" {
		merged.ChannelName = meta.ChannelName
	}
	if meta.Model != "" {
		merged.Model = meta.Model
	}
	if meta.Capability != "" {
		merged.Capability = meta.Capability
	}
	if meta.Credits > 0 {
		merged.Credits = meta.Credits
	}
	return context.WithValue(ctx, aiLogContextKey{}, merged)
}

func aiLogMetaFromContext(ctx context.Context) AICallLogMeta {
	if ctx == nil {
		return AICallLogMeta{}
	}
	meta, _ := ctx.Value(aiLogContextKey{}).(AICallLogMeta)
	return meta
}

// taskAICallLogMeta 根据任务和执行信封构造日志归属；补全用户名和账单金额。
func taskAICallLogMeta(task *model.Task, channel model.ModelChannel, modelKey, capability string, credits float64) AICallLogMeta {
	meta := AICallLogMeta{
		ChannelID:   strings.TrimSpace(channel.ID),
		ChannelName: strings.TrimSpace(channel.Name),
		Model:       strings.TrimSpace(modelKey),
		Capability:  strings.TrimSpace(capability),
		Credits:     credits,
	}
	if task == nil {
		return meta
	}
	meta.UserID = strings.TrimSpace(task.UserID)
	meta.TaskID = strings.TrimSpace(task.ID)
	meta.BillingOrderID = strings.TrimSpace(task.BillingOrderID)
	if meta.UserID != "" {
		if user, ok, err := repository.GetUserByID(meta.UserID); err == nil && ok {
			meta.UserDisplayName = strings.TrimSpace(user.Username)
		}
	}
	if meta.Credits <= 0 && meta.BillingOrderID != "" {
		if order, err := repository.GetBillingOrder(meta.BillingOrderID); err == nil && order != nil {
			meta.Credits = model.MicroToCredits(order.ReservedAmountMicrocredits)
		}
	}
	return meta
}
