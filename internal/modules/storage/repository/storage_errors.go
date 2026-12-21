package repository

import "errors"

var (
	ErrDailyUploadLimitExceeded = errors.New("今日上传额度已用完，请明天再试")
	ErrStorageQuotaExceeded     = errors.New("平台存储配额已用完")
	ErrStorageCapacityExceeded  = errors.New("账号文件容量不足，请清理素材或购买存储空间")
	ErrUploadFileTooLarge       = errors.New("单个上传文件超过上限")
	ErrStorageGrantNotFound     = errors.New("扩容记录不存在")
	ErrOffloadJobNotFound       = errors.New("补传任务不存在")
	ErrOffloadJobNotPending     = errors.New("只能取消等待中的补传任务")
)
