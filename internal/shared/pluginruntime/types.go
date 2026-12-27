package pluginruntime

import (
	"encoding/json"

	"mfncanvas/internal/shared/protocol"
)

// PackageVersion archives a prior request-protocol plugin release.
type PackageVersion struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// RecordSnapshot 封装插件在持久化注册表中的不可变原始记录快照，
// 供两阶段变更在外部事务失败后无损回滚（完整保留 Revision/History/Withdrawn/Enabled/InstalledAt 等元数据）。
type RecordSnapshot struct {
	existed bool
	record  registryRecord
}

// Existed 返回捕获快照时该插件是否已存在于注册表中。
func (s RecordSnapshot) Existed() bool {
	return s.existed
}

type mutationKind string

const (
	mutationKindUpsert   mutationKind = "upsert"
	mutationKindDelete   mutationKind = "delete"
	mutationKindWithdraw mutationKind = "withdraw"
	mutationKindNoop     mutationKind = "noop"
)

// StagedMutation 封装已在事务外完成只读解析、业务校验与内容寻址落盘的待提交变更计划。
// 在调用 CommitPlan 前绝不会修改 plugin_registry.json 与运行时内存快照 c.snap。
type StagedMutation struct {
	id              string
	kind            mutationKind
	target          registryRecord
	previous        RecordSnapshot
	manifest        protocol.Manifest
	noopView        PluginView
	stagedPackage   string
	stagedBlob      []byte
	createdPackage  bool
	removeOnCommit  string
	conflictMessage string
}

// PluginID 返回本次待提交变更的目标插件 ID。
func (m StagedMutation) PluginID() string {
	return m.id
}

// Changed 返回该变更计划是否会对注册表产生实质修改（幂等重复安装/同态切换为 false）。
func (m StagedMutation) Changed() bool {
	return m.kind != "" && m.kind != mutationKindNoop
}

// NoopView 返回幂等无变更时的当前插件视图。
func (m StagedMutation) NoopView() PluginView {
	return m.noopView
}

func cloneRegistryRecord(rec registryRecord) registryRecord {
	cloned := rec
	if rec.Raw != nil {
		cloned.Raw = append(json.RawMessage(nil), rec.Raw...)
	}
	if rec.History != nil {
		cloned.History = append([]PackageVersion(nil), rec.History...)
	}
	return cloned
}

func snapshotFromRegistryRecord(rec registryRecord, existed bool) RecordSnapshot {
	if !existed {
		return RecordSnapshot{}
	}
	return RecordSnapshot{existed: true, record: cloneRegistryRecord(rec)}
}

func sameRecordSnapshot(left, right RecordSnapshot) bool {
	if left.existed != right.existed {
		return false
	}
	if !left.existed {
		return true
	}
	a, b := left.record, right.record
	if a.ID != b.ID ||
		a.Source != b.Source ||
		a.FileName != b.FileName ||
		a.PackagePath != b.PackagePath ||
		a.PackageSHA256 != b.PackageSHA256 ||
		a.Revision != b.Revision ||
		a.Withdrawn != b.Withdrawn ||
		!a.InstalledAt.Equal(b.InstalledAt) ||
		!a.UpdatedAt.Equal(b.UpdatedAt) ||
		string(a.Raw) != string(b.Raw) ||
		len(a.History) != len(b.History) {
		return false
	}
	for i := range a.History {
		if a.History[i] != b.History[i] {
			return false
		}
	}
	return true
}

const (
	OriginOfficial = "official"
	OriginSystem   = "system"
	OriginUploaded = "uploaded"
)
