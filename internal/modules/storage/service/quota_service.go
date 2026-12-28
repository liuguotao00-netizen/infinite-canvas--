package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

const (
	// UploadReservationTempTTL 是整包上传/生成结果短时配额预留的有效期；进程异常退出后自动过期释放。
	UploadReservationTempTTL = 30 * time.Minute
	// UploadReservationGenerated 生成结果配额预留类型。
	UploadReservationGenerated = "generated"
)

// reserveFileUpload 在账号配额锁 + 用户存储状态行锁 + 单事务内校验配额并写入预留记录：
// 同时检查 used + active_reserved + 本次预留 <= 总配额，并从源头阻止并发请求超卖。
func (svc Service) reserveFileUpload(userID string, incomingBytes int64, generated bool, kind, reservationID string, ttl time.Duration, maxActive int) (*storagemodel.UploadReservation, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("存储预留缺少归属用户")
	}
	if incomingBytes <= 0 {
		return nil, StorageCapacityError(kernel.ReasonUploadFileTooLarge, "上传大小无效")
	}
	if reservationID == "" {
		reservationID = kernel.PrefixedID("upr")
	}
	if ttl <= 0 {
		ttl = UploadReservationTempTTL
	}
	var created *storagemodel.UploadReservation
	err := svc.runtime().WithQuota(userID, func() error {
		if err := svc.requireStorageWritable(userID); err != nil {
			return err
		}
		runtimePolicy, err := svc.runtimePolicy()
		if err != nil {
			return err
		}
		policy := runtimePolicy.Resource
		maxFile := storageMegabytes(policy.ResourceUploadMB)
		if generated {
			maxFile = storageMegabytes(policy.GeneratedFileMB)
		}
		if maxFile > 0 {
			if generated {
				if incomingBytes > maxFile {
					return StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个生成文件必须不超过 %dMB", policy.GeneratedFileMB))
				}
			} else if incomingBytes >= maxFile {
				return StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个上传文件必须小于 %dMB", policy.ResourceUploadMB))
			}
		}
		now := time.Now().UTC()
		nowText := now.Format(time.RFC3339)
		err = svc.store.Transaction(func(tx *gorm.DB) error {
			storeTx := storagerepository.NewStore(tx)
			if lockErr := storeTx.LockUserStorageStateTx(tx, userID, nowText); lockErr != nil {
				return lockErr
			}
			if maxActive > 0 {
				active, countErr := storeTx.CountActiveUploadReservationsTx(tx, userID, now)
				if countErr != nil {
					return countErr
				}
				if active >= int64(maxActive) {
					return StorageCapacityError(kernel.ReasonUploadSessionLimit, "分片上传会话过多，请稍后再试")
				}
			}
			total, _, _, _, quotaErr := EffectiveFileQuotaBytes(tx, userID, policyFileQuotaBytes(policy), now)
			if quotaErr != nil {
				return quotaErr
			}
			used, sumErr := storeTx.SumStorageBytesByUser(userID)
			if sumErr != nil {
				return sumErr
			}
			reserved, reservedErr := storeTx.SumActiveReservedBytesTx(tx, userID, now)
			if reservedErr != nil {
				return reservedErr
			}
			if total > 0 && used+reserved+incomingBytes > total {
				return storagerepository.ErrStorageQuotaExceeded
			}
			day := now.Format("2006-01-02")
			dailyLimit := storageMegabytes(policy.DailyUploadMB)
			if generated {
				dailyLimit = 0
			}
			if dailyLimit > 0 {
				if dailyErr := storagerepository.ReserveDailyUploadBytesTx(tx, userID, day, incomingBytes, dailyLimit); dailyErr != nil {
					return dailyErr
				}
			}
			item := &storagemodel.UploadReservation{
				ID: reservationID, UserID: userID, Size: incomingBytes, ReservedBytes: incomingBytes,
				Day: day, Kind: kind, Status: storagedto.UploadReservationStatusActive,
				ExpiresAt: now.Add(ttl).Format(time.RFC3339), CreatedAt: nowText,
			}
			if createErr := storeTx.CreateUploadReservation(item); createErr != nil {
				return createErr
			}
			created = item
			return nil
		})
		if err != nil {
			return err
		}
		svc.runtime().Invalidate(userID)
		return nil
	})
	if err != nil {
		if errors.Is(err, storagerepository.ErrDailyUploadLimitExceeded) {
			return nil, StorageCapacityError(kernel.ReasonDailyUploadExceeded, err.Error())
		}
		if errors.Is(err, storagerepository.ErrStorageQuotaExceeded) {
			return nil, StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "已达到平台存储配额，无法继续上传")
		}
		return nil, err
	}
	return created, nil
}

// UserStorageUsage 当前登录用户的分层存储占用（字段/JSON 与旧契约一致）。
type UserStorageUsage struct {
	File                    UserStorageUsageFile           `json:"file"`
	Daily                   UserStorageUsageDaily          `json:"daily"`
	Structured              UserStorageUsageStructured     `json:"structured"`
	Task                    UserStorageUsageTask           `json:"task"`
	Membership              UserStorageUsageMembership     `json:"membership"`
	Credits                 storagedto.CreditAccountPublic `json:"credits"`
	RecycleBinRetentionDays int                            `json:"recycleBinRetentionDays"`
}

const maxUserStoredFileBytes = int64(1) << 50

func policyFileQuotaBytes(policy storagedto.RuntimeResourcePolicy) int64 {
	value := storageGigabytes(policy.StoredFileGB)
	if value < 0 || value > maxUserStoredFileBytes {
		return maxUserStoredFileBytes
	}
	return value
}

// ComputeAccountFileStorageUsage 计算账号文件配额/宽限期/只读状态；observe 会登记或清理超额观察点。
func (svc Service) ComputeAccountFileStorageUsage(userID string, now time.Time, observe bool) (*storageMod.AccountFileStorageUsage, error) {
	runtimePolicy, err := svc.runtimePolicy()
	if err != nil {
		return nil, err
	}
	policy := runtimePolicy.Resource
	used, err := storagerepository.NewStore(svc.store).SumStorageBytesByUser(userID)
	if err != nil {
		return nil, err
	}
	baseBytes := policyFileQuotaBytes(policy)
	total, granted, nextExpiry, unlimited, err := EffectiveFileQuotaBytes(svc.store, userID, baseBytes, now)
	if err != nil {
		return nil, err
	}
	usage := &storageMod.AccountFileStorageUsage{
		UsedBytes:     used,
		BaseBytes:     baseBytes,
		GrantedBytes:  granted,
		TotalBytes:    total,
		Unlimited:     unlimited,
		NextExpiresAt: nextExpiry,
	}
	if unlimited {
		return usage, nil
	}
	usage.OverLimit = used > total
	state, err := storagerepository.NewStore(svc.store).GetUserStorageState(userID)
	if err != nil {
		return nil, err
	}
	if !usage.OverLimit {
		if observe && state != nil && state.OverLimitSince != "" {
			if err := storagerepository.NewStore(svc.store).ClearUserStorageOverLimit(userID, now); err != nil {
				return nil, err
			}
		}
		return usage, nil
	}
	var since time.Time
	if state == nil || state.OverLimitSince == "" {
		if observe {
			if err := storagerepository.NewStore(svc.store).MarkUserStorageOverLimit(userID, now); err != nil {
				return nil, err
			}
			since = now
		}
	} else {
		since, _ = time.Parse(time.RFC3339, state.OverLimitSince)
		if since.IsZero() {
			since = now
		}
	}
	if !since.IsZero() {
		readOnlyAt := since.Add(StorageOverLimitGracePeriod)
		usage.OverLimitSince = &since
		usage.ReadOnlyAt = &readOnlyAt
		usage.ReadOnly = !now.Before(readOnlyAt)
	}
	return usage, nil
}

// CachedAccountFileStorageUsage 复用 Runtime 实例缓存，失效 epoch 保护避免写回过期只读状态。
func (svc Service) CachedAccountFileStorageUsage(userID string) (storageMod.AccountFileStorageUsage, error) {
	runtime := svc.runtime()
	cached, epoch, hit := runtime.Lookup(userID)
	if hit {
		return cached, nil
	}
	usage, err := svc.ComputeAccountFileStorageUsage(userID, time.Now(), true)
	if err != nil {
		return storageMod.AccountFileStorageUsage{}, err
	}
	runtime.Store(userID, *usage, epoch)
	return *usage, nil
}

// AdmitFileUpload 在同一账号互斥锁内执行配额/日限额预留。
func (svc Service) AdmitFileUpload(ctx context.Context, incomingBytes int64, generated bool) error {
	if skipped, _ := ctx.Value(AdmitSkipKey{}).(bool); skipped {
		return nil
	}
	userID := ""
	if svc.deps.Users != nil {
		if actor, ok := svc.deps.Users.UserFromContext(ctx); ok {
			userID = actor.ID
		}
	}
	return svc.runtime().WithQuota(userID, func() error {
		return svc.admitFileUploadLocked(ctx, incomingBytes, generated)
	})
}

// admitFileUploadLocked 保留原调用语义：从 ctx 解析用户后执行按用户配额准入。
func (svc Service) admitFileUploadLocked(ctx context.Context, incomingBytes int64, generated bool) error {
	if svc.deps.Users == nil {
		return nil
	}
	actor, ok := svc.deps.Users.UserFromContext(ctx)
	if !ok || actor.ID == "" {
		return nil
	}
	return svc.admitFileUploadForUser(actor.ID, incomingBytes, generated)
}

func (svc Service) admitFileUploadForUser(userID string, incomingBytes int64, generated bool) error {
	if err := svc.requireStorageWritable(userID); err != nil {
		return err
	}
	runtimePolicy, err := svc.runtimePolicy()
	if err != nil {
		return err
	}
	policy := runtimePolicy.Resource
	maxFile := storageMegabytes(policy.ResourceUploadMB)
	if generated {
		maxFile = storageMegabytes(policy.GeneratedFileMB)
	}
	if maxFile > 0 {
		if generated {
			if incomingBytes > maxFile {
				return StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个生成文件必须不超过 %dMB", policy.GeneratedFileMB))
			}
		} else if incomingBytes >= maxFile {
			return StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个上传文件必须小于 %dMB", policy.ResourceUploadMB))
		}
	}
	now := time.Now().UTC()
	total, _, _, _, err := EffectiveFileQuotaBytes(svc.store, userID, policyFileQuotaBytes(policy), now)
	if err != nil {
		return err
	}
	dailyLimit := storageMegabytes(policy.DailyUploadMB)
	if generated {
		dailyLimit = 0
	}
	day := now.Format("2006-01-02")
	if err := storagerepository.NewStore(svc.store).ReserveDailyUploadWithinQuota(userID, day, incomingBytes, dailyLimit, total); err != nil {
		if errors.Is(err, storagerepository.ErrDailyUploadLimitExceeded) {
			return StorageCapacityError(kernel.ReasonDailyUploadExceeded, err.Error())
		}
		if errors.Is(err, storagerepository.ErrStorageQuotaExceeded) {
			return StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "已达到平台存储配额，无法继续上传")
		}
		return err
	}
	svc.runtime().Invalidate(userID)
	return nil
}

// WithAccountQuota 在账号级进程内配额互斥锁内执行回调（供跨模块写入复用统一最外层锁序）。
func (svc Service) WithAccountQuota(userID string, fn func() error) error {
	return svc.runtime().WithQuota(strings.TrimSpace(userID), fn)
}

// PrecheckCloneQuota 在克隆源媒体文件下载前，按明确 targetUserID 执行一次性只读配额预检：
//   - 严禁空 userID 隐式放行；
//   - 校验目标账号存储可写；
//   - 按与 StoreGeneratedResourceFromFileContext 落盘一致的 GeneratedFileMB 口径逐项校验单文件体积；
//   - 按总拷贝体积一次性只读校验总存储配额（StoredFileGB + 有效扩容）与每日上传限额（DailyUploadMB），
//     绝不提前扣减 user_daily_upload_usages，避免下载或落库中途失败永久白扣日配额。
func (svc Service) PrecheckCloneQuota(userID string, fileSizes []int64) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return kernel.BadRequest("存储配额校验缺少目标用户")
	}
	return svc.runtime().WithQuota(userID, func() error {
		if err := svc.requireStorageWritable(userID); err != nil {
			return err
		}
		runtimePolicy, err := svc.runtimePolicy()
		if err != nil {
			return err
		}
		policy := runtimePolicy.Resource
		maxFile := storageMegabytes(policy.GeneratedFileMB)
		var totalBytes int64
		for _, size := range fileSizes {
			if size < 0 {
				return StorageCapacityError(kernel.ReasonUploadFileTooLarge, "分享画布中的媒体文件大小无效")
			}
			if maxFile > 0 && size > maxFile {
				return StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个媒体文件必须不超过 %dMB", policy.GeneratedFileMB))
			}
			if size > maxUserStoredFileBytes-totalBytes {
				return StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "分享画布总媒体体积超出平台存储配额")
			}
			totalBytes += size
		}
		if totalBytes <= 0 {
			return nil
		}
		now := time.Now().UTC()
		storeRepo := storagerepository.NewStore(svc.store)
		totalQuota, _, _, unlimited, err := EffectiveFileQuotaBytes(svc.store, userID, policyFileQuotaBytes(policy), now)
		if err != nil {
			return err
		}
		if !unlimited && totalQuota > 0 {
			used, err := storeRepo.SumStorageBytesByUser(userID)
			if err != nil {
				return err
			}
			reserved, err := storeRepo.SumActiveReservedBytesTx(svc.store, userID, now)
			if err != nil {
				return err
			}
			if used+reserved+totalBytes > totalQuota {
				return StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "已达到平台存储配额，无法继续克隆")
			}
		}
		dailyLimit := storageMegabytes(policy.DailyUploadMB)
		if dailyLimit > 0 {
			day := now.Format("2006-01-02")
			dailyUsed, err := storeRepo.GetDailyUploadBytes(userID, day)
			if err != nil {
				return err
			}
			if dailyUsed+totalBytes > dailyLimit {
				return StorageCapacityError(kernel.ReasonDailyUploadExceeded, "今日上传额度不足，无法克隆该分享画布")
			}
		}
		return nil
	})
}

// ChargeDailyUploadBytesTx 在调用方已持外层账号配额锁的写事务 tx 内原子校验并记账目标用户今日上传字节：
// 事务回滚即自动撤销记账，绝不残留白扣日额度；严禁丢弃 tx 改用外层连接池。
func (svc Service) ChargeDailyUploadBytesTx(tx *gorm.DB, userID string, incomingBytes int64) error {
	if tx == nil {
		return errors.New("日上传配额扣减缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return kernel.BadRequest("日上传配额扣减缺少目标用户")
	}
	if incomingBytes <= 0 {
		return nil
	}
	runtimePolicy, err := svc.runtimePolicyInTx(tx)
	if err != nil {
		return err
	}
	dailyLimit := storageMegabytes(runtimePolicy.Resource.DailyUploadMB)
	if dailyLimit <= 0 {
		return nil
	}
	day := time.Now().UTC().Format("2006-01-02")
	if err := storagerepository.ReserveDailyUploadBytesTx(tx, userID, day, incomingBytes, dailyLimit); err != nil {
		if errors.Is(err, storagerepository.ErrDailyUploadLimitExceeded) {
			return StorageCapacityError(kernel.ReasonDailyUploadExceeded, err.Error())
		}
		return err
	}
	return nil
}

// CurrentUserStorageUsage 返回当前登录用户分层存储占用。
func (svc Service) CurrentUserStorageUsage(ctx context.Context) (UserStorageUsage, error) {
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return UserStorageUsage{}, err
	}
	now := time.Now()
	runtime := svc.runtime()
	_, epoch, _ := runtime.Lookup(actor.ID)
	fileUsage, err := svc.ComputeAccountFileStorageUsage(actor.ID, now, true)
	if err != nil {
		return UserStorageUsage{}, err
	}
	runtime.Store(actor.ID, *fileUsage, epoch)
	runtimePolicy, err := svc.runtimePolicy()
	if err != nil {
		return UserStorageUsage{}, err
	}
	policy := runtimePolicy.Resource
	day := now.UTC().Format("2006-01-02")
	dailyUsed, err := storagerepository.NewStore(svc.store).GetDailyUploadBytes(actor.ID, day)
	if err != nil {
		return UserStorageUsage{}, err
	}
	file := UserStorageUsageFile{
		Used: fileUsage.UsedBytes, Base: fileUsage.BaseBytes, Granted: fileUsage.GrantedBytes,
		Total: fileUsage.TotalBytes, Unlimited: fileUsage.Unlimited, OverLimit: fileUsage.OverLimit,
		ReadOnly: fileUsage.ReadOnly,
	}
	if fileUsage.OverLimitSince != nil {
		file.OverLimitSince = fileUsage.OverLimitSince.UTC().Format(time.RFC3339)
	}
	if fileUsage.ReadOnlyAt != nil {
		file.ReadOnlyAt = fileUsage.ReadOnlyAt.UTC().Format(time.RFC3339)
	}
	usageStats := StructuredUsage{}
	if svc.deps.UsageQuery != nil {
		loaded, usageErr := svc.deps.UsageQuery(svc.store, actor.ID)
		if usageErr != nil {
			return UserStorageUsage{}, usageErr
		}
		usageStats = loaded
	}
	canvasBytes, canvasCount := usageStats.CanvasBytes, usageStats.CanvasCount
	assetBytes, assetCount := usageStats.AssetBytes, usageStats.AssetCount
	taskBytes, taskCount := usageStats.TaskBytes, usageStats.TaskCount
	membership := UserStorageUsageMembership{BaseGroup: kernel.FirstNonBlankRaw(actor.UserGroup, "default")}
	if svc.deps.Profile != nil {
		loaded, profileErr := svc.deps.Profile.Membership(actor.ID)
		if profileErr != nil {
			return UserStorageUsage{}, profileErr
		}
		membership = loaded
	}
	credits := storagedto.CreditAccountPublic{}
	if svc.deps.Profile != nil {
		loaded, creditsErr := svc.deps.Profile.CreditAccountPublic(actor.ID)
		if creditsErr != nil {
			return UserStorageUsage{}, creditsErr
		}
		credits = loaded
	}
	return UserStorageUsage{
		File:  file,
		Daily: UserStorageUsageDaily{Used: dailyUsed, Limit: storageMegabytes(policy.DailyUploadMB)},
		Structured: UserStorageUsageStructured{
			Used: canvasBytes + assetBytes, Limit: storageMegabytes(policy.StructuredDataMB),
			CanvasCount: canvasCount, CanvasLimit: policy.CanvasCount,
			AssetCount: assetCount, AssetLimit: policy.AssetCount,
		},
		Task: UserStorageUsageTask{
			Bytes: taskBytes, BytesLimit: storageGigabytes(policy.TaskDataGB),
			Count: taskCount, CountLimit: policy.TaskCount,
		},
		Membership:              membership,
		Credits:                 credits,
		RecycleBinRetentionDays: policy.RecycleBinRetentionDays,
	}, nil
}

// BuildUserStorageMetrics 构建管理端/详情抽屉使用的分层存储指标。
func (svc Service) BuildUserStorageMetrics(userID string, fileUsage *storageMod.AccountFileStorageUsage, now time.Time) (UserStorageMetrics, error) {
	if fileUsage == nil {
		var err error
		fileUsage, err = svc.ComputeAccountFileStorageUsage(userID, now, false)
		if err != nil {
			return UserStorageMetrics{}, err
		}
	}
	runtimePolicy, err := svc.runtimePolicy()
	if err != nil {
		return UserStorageMetrics{}, err
	}
	policy := runtimePolicy.Resource
	day := now.UTC().Format("2006-01-02")
	dailyUsed, err := storagerepository.NewStore(svc.store).GetDailyUploadBytes(userID, day)
	if err != nil {
		return UserStorageMetrics{}, err
	}
	usageStats := StructuredUsage{}
	if svc.deps.UsageQuery != nil {
		loaded, usageErr := svc.deps.UsageQuery(svc.store, userID)
		if usageErr != nil {
			return UserStorageMetrics{}, usageErr
		}
		usageStats = loaded
	}
	canvasBytes, canvasCount := usageStats.CanvasBytes, usageStats.CanvasCount
	assetBytes, assetCount := usageStats.AssetBytes, usageStats.AssetCount
	taskBytes, taskCount := usageStats.TaskBytes, usageStats.TaskCount
	fileLabel := "资源与附件"
	if fileUsage.ReadOnly {
		fileLabel = "资源与附件（只读）"
	} else if fileUsage.OverLimit {
		fileLabel = "资源与附件（超额宽限期）"
	}
	return UserStorageMetrics{
		File: UserStorageMetricsFile{
			Label: fileLabel, Used: fileUsage.UsedBytes, Limit: fileUsage.TotalBytes,
			Unlimited: fileUsage.Unlimited, Base: fileUsage.BaseBytes, Granted: fileUsage.GrantedBytes,
			OverLimit: fileUsage.OverLimit, ReadOnly: fileUsage.ReadOnly,
			OverLimitSince: FormatOptionalTime(fileUsage.OverLimitSince),
			ReadOnlyAt:     FormatOptionalTime(fileUsage.ReadOnlyAt),
			NextExpiresAt:  FormatOptionalTime(fileUsage.NextExpiresAt),
		},
		Daily: UserStorageMetricsDaily{
			Label: "今日上传（UTC）", Used: dailyUsed, Limit: storageMegabytes(policy.DailyUploadMB),
		},
		Structured: UserStorageMetricsStructured{
			Label: "画布与素材数据", Used: canvasBytes + assetBytes, Limit: storageMegabytes(policy.StructuredDataMB),
			CanvasCount: canvasCount, CanvasLimit: policy.CanvasCount,
			AssetCount: assetCount, AssetLimit: policy.AssetCount,
		},
		Task: UserStorageMetricsTask{
			Label: "任务数据", Bytes: taskBytes, BytesLimit: storageGigabytes(policy.TaskDataGB),
			Count: taskCount, CountLimit: policy.TaskCount,
		},
	}, nil
}
