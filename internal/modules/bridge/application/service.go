// Package application 实现 bridge 模块的用例编排、事务协调、多副本 Redis WSS Hub 与外部模块窄接口调用（零直接 GORM 查询）。
package application

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"

	goredis "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgerepo "mfncanvas/internal/modules/bridge/repository"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	channelsapp "mfncanvas/internal/modules/channels/application"
	generationapp "mfncanvas/internal/modules/generation/application"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	"mfncanvas/internal/platform/config"
)

// UserSummary 是 bridge 模块读取用户基础信息所需的最小只读投影。
type UserSummary struct {
	ID          string
	Username    string
	DisplayName string
	Role        string
}

// UserSummaryPort 由 bootstrap 注入，供 bridge 模块只读查询账号基础信息（零跨模块直查 DB）。
type UserSummaryPort interface {
	GetUserSummary(ctx context.Context, userID string) (UserSummary, bool, error)
}

// CreditBalancePort 由 bootstrap 注入，供 bridge 模块只读查询账号算力余额（零跨模块直查 DB）。
type CreditBalancePort interface {
	GetCreditBalance(ctx context.Context, userID string) (bridgedto.WalletBalance, error)
}

// AssetListPort 由 bootstrap 注入，供 bridge 模块只读查询账号素材库摘要（零跨模块直查 DB）。
type AssetListPort interface {
	ListUserAssets(ctx context.Context, userID string, limit int) ([]bridgedto.AssetItemView, error)
}

// Dependencies 汇总 bridge 应用服务所需的跨模块服务实例、配置项与只读窄端口（由 bootstrap 构造期一次性注入）。
type Dependencies struct {
	DB                    *gorm.DB
	RedisClient           *goredis.Client
	InstanceID            string
	BridgeVersion         string
	BridgeDownloadBaseURL string
	BridgeBinarySigned    bool
	SettingsApp           settingsapp.Service
	CanvasDocs            canvasapp.CanvasDocumentService
	StorageService        *storagesvc.Service
	StorageRuntime        *storageMod.Runtime
	UsersApp              usersapp.Service
	ChannelsApp           channelsapp.Service
	GenerationApp         generationapp.Service
	UserSummary           UserSummaryPort
	CreditBalance         CreditBalancePort
	AssetList             AssetListPort
	CheckWritable         func(context.Context) error
	ShutdownCh            <-chan struct{}
	Logger                *slog.Logger
}

type shutdownChHolder struct {
	ch <-chan struct{}
}

// Service 是 bridge 模块的核心应用编排入口（负责配对、设备管理、WSS 控制、任务派发与产物中转）。
type Service struct {
	repo       *bridgerepo.Store
	hub        *wssHub
	deps       Dependencies
	logger     *slog.Logger
	shutdownCh atomic.Pointer[shutdownChHolder]
}

// NewService 构造 bridge 应用服务并初始化多副本 WSS Hub。
func NewService(deps Dependencies) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	instID := strings.TrimSpace(deps.InstanceID)
	if instID == "" {
		instID = config.InstanceID()
	}
	deps.InstanceID = instID
	svc := &Service{
		repo:   bridgerepo.NewStore(deps.DB),
		hub:    newWSSHub(deps.RedisClient, instID, logger),
		deps:   deps,
		logger: logger,
	}
	if deps.ShutdownCh != nil {
		svc.shutdownCh.Store(&shutdownChHolder{ch: deps.ShutdownCh})
	}
	return svc
}

// SetShutdownChannel 绑定进程优雅关停信号通道，使长轮询 WaitJob 在关停阶段立即体面返回。
func (s *Service) SetShutdownChannel(ch <-chan struct{}) {
	if s == nil || ch == nil {
		return
	}
	s.shutdownCh.Store(&shutdownChHolder{ch: ch})
}

func (s *Service) getShutdownChannel() <-chan struct{} {
	if s == nil {
		return nil
	}
	if h := s.shutdownCh.Load(); h != nil {
		return h.ch
	}
	return nil
}

// checkWritable 在执行写或计费/上传操作前校验站点存储只读保护。
func (s *Service) checkWritable(ctx context.Context) error {
	if s == nil || s.deps.CheckWritable == nil {
		return nil
	}
	return s.deps.CheckWritable(ctx)
}

func (s *Service) lookupUserSummary(ctx context.Context, userID string) (UserSummary, bool) {
	if s == nil || s.deps.UserSummary == nil || strings.TrimSpace(userID) == "" {
		return UserSummary{}, false
	}
	u, ok, err := s.deps.UserSummary.GetUserSummary(ctx, strings.TrimSpace(userID))
	if err != nil || !ok {
		return UserSummary{}, false
	}
	return u, true
}

// requireLocalBridgeEnabled 统一校验站点 localBridgeEnabled 功能开关；未开启时固定返回 HTTP 403 / bridge_feature_disabled。
func (s *Service) requireLocalBridgeEnabled(ctx context.Context) error {
	if s == nil || s.repo == nil || s.repo.DB() == nil {
		return bridgesvc.FeatureDisabledError()
	}
	_ = ctx
	enabled, err := s.deps.SettingsApp.FeatureEnabled(settingssvc.FeatureLocalBridge)
	if err != nil {
		return err
	}
	if !enabled {
		return bridgesvc.FeatureDisabledError()
	}
	return nil
}

// HasActiveDevices 判断当前站点已开启本地连接且用户拥有至少 1 台活跃已绑定设备（供云端 Agent 建 Run 时冻结工具可见性）。
func (s *Service) HasActiveDevices(ctx context.Context, userID string) (bool, error) {
	if s == nil || s.repo == nil || s.repo.DB() == nil || strings.TrimSpace(userID) == "" {
		return false, nil
	}
	enabled, err := s.deps.SettingsApp.FeatureEnabled(settingssvc.FeatureLocalBridge)
	if err != nil || !enabled {
		return false, err
	}
	count, err := s.repo.WithContext(ctx).CountActiveDevicesForUser(strings.TrimSpace(userID))
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
