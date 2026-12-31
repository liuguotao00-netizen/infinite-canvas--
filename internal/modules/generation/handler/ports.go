package generation

import (
	context "context"
	generation "mfncanvas/internal/modules/generation"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext           func(ctx context.Context) (AuthUser, bool)
	RequireWritable           func(userID string) error
	ShutdownCh                <-chan struct{}
	TaskTextEventsUseCases    TaskTextEventsUseCases
	TasksUseCases             TasksUseCases
	VoiceStudioUseCases       VoiceStudioUseCases
	ProductCardVisionUseCases ProductCardVisionUseCases
	GenerationPolicyUseCases  GenerationPolicyUseCases
}

type TaskTextEventsUseCases struct {
	GetUserTask          func(userID string, id string) (*generationdto.Task, bool, error)
	Runtime              *generation.Runtime
	ListTaskTextDeltas   func(userID string, taskID string, after int64) ([]generationdto.TaskTextDelta, error)
	TaskSummaryForOutput func(task *generationdto.Task) generationsvc.TaskSummary
}

type TasksUseCases struct {
	CreateTask           func(ctx context.Context, actor userprincipal.Actor, req generationsvc.CreateTaskRequest) (*generationsvc.CreateTaskResult, error)
	ListTasksPublic      func(query generationdto.TaskListQuery) ([]generationsvc.TaskSummary, error)
	BatchTasksPublic     func(userID string, ids []string) ([]generationsvc.TaskSummary, error)
	GetTask              func(ctx context.Context, actor userprincipal.Actor, id string) (*generationsvc.CreateTaskResult, error)
	DeleteTaskPublic     func(userID string, id string) error
	RecoverTaskMedia     func(userID string, id string) (*generationdto.Task, error)
	TaskSummaryForOutput func(task *generationdto.Task) generationsvc.TaskSummary
	CancelTask           func(actor userprincipal.Actor, id string) error
}

type VoiceStudioUseCases struct {
	ExecuteDirectVoiceDesign func(ctx context.Context, actor userprincipal.Actor, req generationdto.DirectVoiceDesignRequest) (*generationdto.DirectVoiceStudioResult, error)
	ExecuteDirectVoiceClone  func(ctx context.Context, actor userprincipal.Actor, req generationdto.DirectVoiceCloneRequest) (*generationdto.DirectVoiceStudioResult, error)
}

type ProductCardVisionUseCases struct {
	AnalyzeProductCard func(ctx context.Context, actor userprincipal.Actor, req generationdto.AnalyzeProductCardRequest) (generationdto.AnalyzeProductCardResponse, error)
}

type GenerationPolicyUseCases struct {
	AdminGetGenerationPolicy  func(ctx context.Context, actor userprincipal.Actor) (generationdto.GenerationPolicySetting, error)
	AdminSaveGenerationPolicy func(ctx context.Context, actor userprincipal.Actor, input generationdto.GenerationPolicySetting) (generationdto.GenerationPolicySetting, error)
}
