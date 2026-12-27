package prompts

import (
	"context"
	admindto "mfncanvas/internal/modules/admin/dto"
	kernel "mfncanvas/internal/platform/kernel"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	PromptsUseCases PromptsUseCases
}

type PromptsUseCases struct {
	ListPrompts func(ctx context.Context, q kernel.Query) (admindto.PromptList, error)
}
