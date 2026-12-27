package workspace

import (
	"hash/fnv"
	"strings"
)

// CanvasOwnerAdvisoryLockKey 返回账号级画布/素材/资源写入共用的 PostgreSQL 事务级 advisory lock 键。
// 画布写入、素材登记、资源完成/回收必须在同一事务内先取该锁，保持统一锁顺序与跨实例串行。
func CanvasOwnerAdvisoryLockKey(ownerKey string) int64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte("canvas-owner:" + strings.TrimSpace(ownerKey)))
	return int64(hasher.Sum64())
}
