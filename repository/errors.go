package repository

import "errors"

var (
	ErrDailyUploadLimitExceeded = errors.New("今日上传额度已用完，请明天再试")
	ErrStorageCapacityExceeded  = errors.New("账号文件容量不足，请清理素材或购买存储空间")
	ErrUploadFileTooLarge       = errors.New("单个上传文件超过上限")
	ErrStorageGrantNotFound     = errors.New("扩容记录不存在")
	ErrRedeemInvalid            = errors.New("兑换码无效")
	ErrRedeemUsed               = errors.New("兑换码已被使用")
	ErrRedeemExpired            = errors.New("兑换码已过期")
	ErrRedeemBatchOnce          = errors.New("该批次每位用户仅可兑换一次")
	ErrInsufficientPoolCredits  = errors.New("对应算力池余额不足")
	ErrOffloadJobNotFound       = errors.New("补传任务不存在")
	ErrOffloadJobNotPending     = errors.New("只能取消等待中的补传任务")
)
