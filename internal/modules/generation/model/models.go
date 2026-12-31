package model

// Models 返回 generation 模块全部持久化表模型（共 6 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&Task{},
		&RouteAttempt{},
		&TaskTextDelta{},
		&VideoGenerationLog{},
		&ImageGenerationLog{},
		&GenerationPolicy{},
	}
}
