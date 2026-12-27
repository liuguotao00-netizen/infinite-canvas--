package logs

import (
	context "context"
	json "encoding/json"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	GenerationLogUseCases GenerationLogUseCases
}

type GenerationLogUseCases struct {
	CurrentUserVideoGenerationLogs       func(ctx context.Context) ([]json.RawMessage, error)
	SaveCurrentUserVideoGenerationLogs   func(ctx context.Context, raws []json.RawMessage) ([]json.RawMessage, error)
	DeleteCurrentUserVideoGenerationLogs func(ctx context.Context, ids []string) error
	CurrentUserImageGenerationLogs       func(ctx context.Context) ([]json.RawMessage, error)
	SaveCurrentUserImageGenerationLogs   func(ctx context.Context, raws []json.RawMessage) ([]json.RawMessage, error)
	DeleteCurrentUserImageGenerationLogs func(ctx context.Context, ids []string) error
}
