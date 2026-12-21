package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"

	"errors"

	storageMod "mfncanvas/internal/modules/storage"
	"time"
)

type AdminStorageGrantRequest struct {
	Bytes        int64  `json:"bytes"`
	DurationDays int    `json:"durationDays"`
	Note         string `json:"note"`
}

type RevokeStorageGrantRequest struct {
	Reason string `json:"reason"`
}

func ValidStorageGrantSize(bytes int64, days int) error {
	const maxGrant = int64(100_000) << 30
	if bytes <= 0 || bytes > maxGrant || bytes%(int64(1)<<30) != 0 {
		return errors.New("扩容容量必须是 1-100000 GB 的整数")
	}
	if days < 0 || days > 3650 {
		return errors.New("扩容有效期必须是 0-3650 天（0 表示永久）")
	}
	return nil
}

// UserStorageMetricsFile 文件存储指标块。
type UserStorageMetricsFile struct {
	Label          string `json:"label"`
	Used           int64  `json:"used"`
	Limit          int64  `json:"limit"`
	Unlimited      bool   `json:"unlimited"`
	Base           int64  `json:"base"`
	Granted        int64  `json:"granted"`
	OverLimit      bool   `json:"overLimit"`
	ReadOnly       bool   `json:"readOnly"`
	OverLimitSince string `json:"overLimitSince"`
	ReadOnlyAt     string `json:"readOnlyAt"`
	NextExpiresAt  string `json:"nextExpiresAt"`
}

// UserStorageMetricsDaily 当日上传指标块。
type UserStorageMetricsDaily struct {
	Label string `json:"label"`
	Used  int64  `json:"used"`
	Limit int64  `json:"limit"`
}

// UserStorageMetricsStructured 结构化数据指标块。
type UserStorageMetricsStructured struct {
	Label       string `json:"label"`
	Used        int64  `json:"used"`
	Limit       int64  `json:"limit"`
	CanvasCount int64  `json:"canvasCount"`
	CanvasLimit int64  `json:"canvasLimit"`
	AssetCount  int64  `json:"assetCount"`
	AssetLimit  int64  `json:"assetLimit"`
}

// UserStorageMetricsTask 任务数据指标块。
type UserStorageMetricsTask struct {
	Label      string `json:"label"`
	Bytes      int64  `json:"bytes"`
	BytesLimit int64  `json:"bytesLimit"`
	Count      int64  `json:"count"`
	CountLimit int64  `json:"countLimit"`
}

// UserStorageMetrics 分层存储指标。
type UserStorageMetrics struct {
	File       UserStorageMetricsFile       `json:"file"`
	Daily      UserStorageMetricsDaily      `json:"daily"`
	Structured UserStorageMetricsStructured `json:"structured"`
	Task       UserStorageMetricsTask       `json:"task"`
}

// AdminUserStorageView 管理端用户存储详情。
type AdminUserStorageView struct {
	Usage   storageMod.AccountFileStorageUsage `json:"usage"`
	Metrics UserStorageMetrics                 `json:"metrics"`
	Grants  []storagedto.UserStorageGrant      `json:"grants"`
}

func FormatOptionalTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func TruncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
