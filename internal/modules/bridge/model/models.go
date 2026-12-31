package model

// Models 返回 bridge 模块全部持久化表模型（共 8 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&BridgeDevice{},
		&BridgePairingSession{},
		&BridgeCapabilitySnapshot{},
		&BridgeJob{},
		&BridgeJobAttempt{},
		&BridgeControlOutbox{},
		&BridgeJobEvent{},
		&BridgeArtifact{},
	}
}
