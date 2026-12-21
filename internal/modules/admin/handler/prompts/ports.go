package prompts

import (
	kernel "mfncanvas/internal/platform/kernel"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	PromptsUseCases PromptsUseCases
}

type PromptsUseCases struct {
	ListPrompts func(q kernel.Query) (PromptList, error)
}
