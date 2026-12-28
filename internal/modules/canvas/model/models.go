package model

// Models 返回 canvas 模块全部持久化表模型（共 7 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&CanvasProject{},
		&CanvasEditLease{},
		&CanvasShare{},
		&CanvasMutationReceipt{},
		&CanvasMediaVersion{},
		&CanvasMediaVersionCounter{},
		&CanvasSnapshot{},
	}
}
