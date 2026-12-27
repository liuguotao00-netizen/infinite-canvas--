package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	canvasservice "mfncanvas/internal/modules/canvas/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
)

// CanvasDocumentService 封装不依赖 Agent 的画布文档读写、操作应用、改名、媒体版本、实时连接与分享能力。
// 可在 Agent 模块装配前一次性不可变构造并直接注入给 Agent CanvasAdapter，彻底断除 canvas ↔ agent 构造环。
type CanvasDocumentService struct {
	// OwnerKey 通过登录身份解析个人空间，所有画布读写沿用同一归属键。
	OwnerKey            func(context.Context) (string, error)
	RequireWritable     func(*gorm.DB, string) error
	ContainsInlineMedia func(json.RawMessage) bool
	// 在画布变更事务中读取素材、容量和策略，不另开连接。
	ActiveAssets func(*gorm.DB, string, []string) (map[string]string, error)
	AssetBytes   func(*gorm.DB, string) (int64, error)
	Limits       func(*gorm.DB) (int64, int64, error)
	WithQuota    func(string, func() error) error
	Store        *gorm.DB
	Realtime     *canvas.RealtimeHub
}

// CanvasProjects 组合画布文档能力与画布生命周期/Agent 协同管理能力（同步状态、删除防冲突、到期回收）。
// 在 Agent 装配完成后一次性不可变构造，杜绝先传半成品指针再事后回填字段。
type CanvasProjects struct {
	CanvasDocumentService
	// ReleaseStorageResources 由 storage 装配：在同一外层事务（已持配额锁+owner 锁）复核其他画布/素材/任务/历史引用，
	// 仅对无引用原件软删并登记现有删除 outbox；对象字节删除由 storage worker 在事务外完成。
	ReleaseStorageResources func(tx *gorm.DB, ownerKey string, resourceIDs []string) (storagesvc.ResourceReleaseResult, error)
	// AfterStorageResourcesReleased 在到期回收事务提交后调用（失效存储配额缓存/刷新删除队列积压）。
	AfterStorageResourcesReleased func(ownerKey string)
	// AgentActivity 是可选只读端口：无 Agent 模块时为 nil，sync-status 的 agent 明确为空；
	// 查询故障必须返回错误，不能伪装为空闲。
	AgentActivity func(ctx context.Context, ownerKey, canvasID string) (canvasservice.CanvasAgentActivityView, bool, error)
	// AgentBusy 在画布删除等高影响操作的事务内检查活跃 Agent 活动；命中返回活动摘要。
	AgentBusy func(tx *gorm.DB, ownerKey string, canvasIDs []string) (map[string]canvasservice.CanvasAgentActivityView, error)
	// AgentPurge 在画布删除事务内（AgentBusy 通过后）级联删除该画布全部 Agent 数据，失败整体回滚。
	AgentPurge func(ctx context.Context, tx *gorm.DB, ownerKey string, canvasIDs []string) error
}

func (docs CanvasDocumentService) changed(ownerKey, canvasID string) {
	if docs.Realtime != nil {
		docs.Realtime.Changed(ownerKey, canvasID)
	}
}

func (docs CanvasDocumentService) leaseRenewed(ownerKey, canvasID string) {
	if docs.Realtime != nil {
		docs.Realtime.LeaseRenewed(ownerKey, canvasID)
	}
}

func (docs CanvasDocumentService) OpenCanvasRealtime(ctx context.Context, ownerKey, canvasID string) (*canvas.RealtimeSession, []canvas.CanvasPresence, error) {
	_, found, err := canvasrepository.NewStore(docs.Store).FindUserCanvasProjectMeta(ownerKey, canvasID)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	if docs.Realtime == nil {
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时服务尚未就绪")
	}
	session, peers, err := docs.Realtime.Open(ctx, ownerKey, canvasID)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, nil, err
		}
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时连接暂不可用，请稍后重试")
	}
	return session, peers, nil
}
