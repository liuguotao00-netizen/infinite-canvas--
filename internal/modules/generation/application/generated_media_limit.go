package application

import (
	"gorm.io/gorm"
)

const defaultGeneratedFileByteLimit int64 = 64 << 20

// generatedFileByteLimit 复用运行时策略中的单生成文件上限，协议响应大小上限不适用于已下载媒体。
func (svc Service) generatedFileByteLimit(store *gorm.DB) (int64, error) {
	limit := defaultGeneratedFileByteLimit
	if svc.deps.Storage.GeneratedFileByteLimit != nil {
		configured, err := svc.deps.Storage.GeneratedFileByteLimit(store)
		if err != nil {
			return 0, err
		}
		if configured > 0 {
			limit = configured
		}
	}
	return limit, nil
}
