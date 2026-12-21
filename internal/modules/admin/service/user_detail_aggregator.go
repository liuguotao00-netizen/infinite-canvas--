package service

import (
	"errors"
	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"
	"time"

	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// 用户详情聚合的跨模块端口：均只暴露公开查询结果 DTO，不跨模块读 repository/model。
type UserDetailUsers interface {
	GetUser(userID string) (AdminUserRecord, bool, error)
	PublicUserGroup(userID string) (AdminUserGroup, error)
}

type UserDetailBilling interface {
	CreditAccountPublic(userID string) (AdminUserCreditAccount, error)
	CountLedgerByUser(userID string) (int64, error)
	ListUserLedger(userID string, query kernel.Query) ([]AdminLedgerEntry, int64, error)
}

type UserDetailStorage interface {
	AccountUsage(userID string, now time.Time) (*AdminUserStorageUsage, error)
	StorageMetrics(userID string, usage *AdminUserStorageUsage, now time.Time) (AdminUserStorageMetrics, error)
}

type UserDetailGeneration interface {
	CountUserTasks(userID string) (int64, error)
	ListUserTasksByTypes(userID string, types []string) ([]generationdto.Task, error)
}

type UserDetailLogs interface {
	CountAPICallLogsByUser(userID string) (int64, error)
}

type UserDetailPayment interface {
	CountPaymentOrdersByUser(userID string) (int64, error)
}

type UserDetailAudit interface {
	CountAdminAuditByTarget(targetType, targetID string) (int64, error)
	ListAdminAuditEventsByTarget(targetType, targetID string, query audit.ListQuery) (audit.AdminAuditEventList, error)
}

// UserDetailAggregatorDeps 是 UserDetailAggregator 的显式依赖集合。
type UserDetailAggregatorDeps struct {
	Users      UserDetailUsers
	Billing    UserDetailBilling
	Storage    UserDetailStorage
	Generation UserDetailGeneration
	Logs       UserDetailLogs
	Payment    UserDetailPayment
	Audit      UserDetailAudit
	Now        func() time.Time
}

// UserDetailAggregator 拼装管理端用户详情/流水/任务/审计；只调用各模块公开查询端口。
type UserDetailAggregator struct {
	deps UserDetailAggregatorDeps
}

func NewUserDetailAggregator(deps UserDetailAggregatorDeps) UserDetailAggregator {
	return UserDetailAggregator{deps: deps}
}

func (svc UserDetailAggregator) now() time.Time {
	if svc.deps.Now != nil {
		return svc.deps.Now()
	}
	return time.Now().UTC()
}

func requireAdminAggregator(actor usersdto.Actor) error {
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// AdminUserDetail 组合用户、算力账户、用户组、存储用量/指标与关联计数。
func (svc UserDetailAggregator) AdminUserDetail(actor usersdto.Actor, userID string) (AdminUserDetailView, error) {
	if err := requireAdminAggregator(actor); err != nil {
		return AdminUserDetailView{}, err
	}
	if svc.deps.Users == nil {
		return AdminUserDetailView{}, errors.New("用户查询端口未配置")
	}
	user, ok, err := svc.deps.Users.GetUser(strings.TrimSpace(userID))
	if err != nil {
		return AdminUserDetailView{}, err
	}
	if !ok {
		return AdminUserDetailView{}, errors.New("用户不存在")
	}
	user.Password = ""
	if svc.deps.Billing == nil {
		return AdminUserDetailView{}, errors.New("积分账户查询端口未配置")
	}
	account, err := svc.deps.Billing.CreditAccountPublic(user.ID)
	if err != nil {
		return AdminUserDetailView{}, err
	}
	group, err := svc.deps.Users.PublicUserGroup(user.ID)
	if err != nil {
		return AdminUserDetailView{}, err
	}
	now := svc.now()
	var usage *AdminUserStorageUsage
	var metrics AdminUserStorageMetrics
	var partitionErrors AdminUserDetailErrors
	if svc.deps.Storage == nil {
		partitionErrors.Storage = "存储用量查询端口未配置"
	} else {
		usage, err = svc.deps.Storage.AccountUsage(user.ID, now)
		if err != nil {
			partitionErrors.Storage = err.Error()
		} else {
			metrics, err = svc.deps.Storage.StorageMetrics(user.ID, usage, now)
			if err != nil {
				partitionErrors.Storage = err.Error()
			}
		}
	}
	var counts AdminUserDetailCounts
	if svc.deps.Billing != nil {
		counts.Ledger, err = svc.deps.Billing.CountLedgerByUser(user.ID)
		if err != nil {
			partitionErrors.Ledger = err.Error()
		}
	}
	if svc.deps.Generation != nil {
		counts.Tasks, err = svc.deps.Generation.CountUserTasks(user.ID)
		if err != nil {
			partitionErrors.Tasks = err.Error()
		}
	}
	if svc.deps.Logs != nil {
		counts.APICalls, err = svc.deps.Logs.CountAPICallLogsByUser(user.ID)
		if err != nil {
			partitionErrors.APICalls = err.Error()
		}
	}
	if svc.deps.Audit != nil {
		counts.Audit, err = svc.deps.Audit.CountAdminAuditByTarget("user", user.ID)
		if err != nil {
			partitionErrors.Audit = err.Error()
		}
	}
	if svc.deps.Payment != nil {
		counts.Recharge, err = svc.deps.Payment.CountPaymentOrdersByUser(user.ID)
		if err != nil {
			partitionErrors.Recharge = err.Error()
		}
	}
	return AdminUserDetailView{
		User: user, CreditAccount: account, UserGroup: group,
		Storage: usage, StorageMetrics: metrics, Counts: counts, Errors: partitionErrors,
	}, nil
}

// AdminUserLedger 查询指定用户的积分流水；自动补齐 user/account 过滤条件。
func (svc UserDetailAggregator) AdminUserLedger(actor usersdto.Actor, userID string, query kernel.Query) (AdminUserLedgerList, error) {
	if err := requireAdminAggregator(actor); err != nil {
		return AdminUserLedgerList{}, err
	}
	if svc.deps.Billing == nil {
		return AdminUserLedgerList{}, errors.New("流水查询端口未配置")
	}
	trimmed := strings.TrimSpace(userID)
	query.UserID = trimmed
	query.AccountID = "personal:" + trimmed
	items, total, err := svc.deps.Billing.ListUserLedger(trimmed, query)
	if err != nil {
		return AdminUserLedgerList{}, err
	}
	return AdminUserLedgerList{Items: items, Total: total}, nil
}

// AdminUserTasks 查询用户图片/视频任务概览。
func (svc UserDetailAggregator) AdminUserTasks(actor usersdto.Actor, userID string) (AdminUserTasksView, error) {
	if err := requireAdminAggregator(actor); err != nil {
		return AdminUserTasksView{}, err
	}
	if svc.deps.Generation == nil {
		return AdminUserTasksView{}, errors.New("任务查询端口未配置")
	}
	trimmed := strings.TrimSpace(userID)
	images, err := svc.deps.Generation.ListUserTasksByTypes(trimmed, []string{"canvas_image"})
	if err != nil {
		return AdminUserTasksView{}, err
	}
	videos, err := svc.deps.Generation.ListUserTasksByTypes(trimmed, []string{"video", "canvas_video"})
	if err != nil {
		return AdminUserTasksView{}, err
	}
	return AdminUserTasksView{ImageTasks: images, VideoTasks: videos}, nil
}

// AdminUserAuditEvents 查询指定用户的管理端审计事件。
func (svc UserDetailAggregator) AdminUserAuditEvents(actor usersdto.Actor, userID string, query kernel.Query) (audit.AdminAuditEventList, error) {
	if err := requireAdminAggregator(actor); err != nil {
		return audit.AdminAuditEventList{}, err
	}
	if svc.deps.Audit == nil {
		return audit.AdminAuditEventList{}, errors.New("审计查询端口未配置")
	}
	return svc.deps.Audit.ListAdminAuditEventsByTarget("user", strings.TrimSpace(userID), audit.ListQuery{
		Keyword: query.Keyword, Page: query.Page, PageSize: query.PageSize,
	})
}
