// Package service 实现站点级姿势参考图库的业务规则、导入解析、分批同步与用户资源复制。
package service

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/model"
	"mfncanvas/internal/modules/poselibrary/repository"
	"mfncanvas/internal/platform/outbound"
)

const (
	// MaxImportBytes 是单次姿势包导入 JSON 的字节上限（16 MiB）。
	MaxImportBytes int64 = 16 << 20
	// MaxImageBytes 是单张姿势原图字节上限（20 MiB，上传与同步共用）。
	MaxImageBytes int64 = 20 << 20
	// MaxCopyItems 是一次复制为个人资源的姿势数量上限。
	MaxCopyItems = 6

	maxThumbBytes       int64 = 4 << 20
	maxImportItems            = 20000
	maxImageEdge              = 8192
	maxImagePixels            = 40 << 20
	thumbEdge                 = 480
	defaultSyncSize           = 12
	maxSyncSize               = 24
	syncBudget                = 25 * time.Second
	syncDownloadTimeout       = 15 * time.Second
	defaultPageSize           = 24
	maxPageSize               = 60
	maxAdminPageSize          = 100
)

// ObjectStore 抽象姿势库自有图片（原图与缩略图）的对象存储读写删端口，确保零本地磁盘目录耦合。
type ObjectStore interface {
	PutSystemObject(ctx context.Context, objectKey, contentType string, data []byte) (string, error)
	ReadSystemObject(ctx context.Context, objectKey string, maxBytes int64) ([]byte, string, error)
	DeleteSystemObject(ctx context.Context, objectKey string) error
}

// UserResourceCreator 抽象用户个人资源写入端口（生产由 storage.Service.UploadUserResourceContext 承接，
// 内部包含 WithQuota 外层锁、配额校验与用户 resources 记录落库）。
type UserResourceCreator interface {
	CreateUserImageResource(ctx context.Context, userID, fileName, mimeType string, data []byte, width, height int) (dto.CopiedResourceView, error)
}

// Deps 汇总 poselibrary.Service 的显式外部依赖。
type Deps struct {
	Objects       ObjectStore
	UserResources UserResourceCreator
	HTTPClient    *http.Client
	ValidateURL   func(string) (*url.URL, error)
	Logger        *slog.Logger
}

// Service 承接姿势参考库的全部业务用例。
type Service struct {
	db          *gorm.DB
	repo        *repository.Store
	objects     ObjectStore
	resources   UserResourceCreator
	httpClient  *http.Client
	validateURL func(string) (*url.URL, error)
	logger      *slog.Logger
}

func New(db *gorm.DB, deps Deps) *Service {
	validateURL := deps.ValidateURL
	if validateURL == nil {
		validateURL = outbound.ValidateOutboundURL
	}
	return &Service{
		db:          db,
		repo:        repository.NewStore(db),
		objects:     deps.Objects,
		resources:   deps.UserResources,
		httpClient:  deps.HTTPClient,
		validateURL: validateURL,
		logger:      deps.Logger,
	}
}

func angleOrderRank(angle string) int {
	switch angle {
	case "正面":
		return 0
	case "斜侧":
		return 1
	case "侧面":
		return 2
	case "背面":
		return 3
	case "俯视":
		return 4
	case "仰视":
		return 5
	default:
		return 6
	}
}

func normalizeAngle(value string) string {
	value = clip(value, 40)
	if value == "" {
		return "正面"
	}
	switch strings.ToLower(value) {
	case "front", "正面":
		return "正面"
	case "diag", "diagonal", "three-quarter", "斜侧", "斜前":
		return "斜侧"
	case "side", "profile", "侧面":
		return "侧面"
	case "back", "rear", "背面":
		return "背面"
	case "high", "top", "俯视":
		return "俯视"
	case "low", "bottom", "仰视":
		return "仰视"
	default:
		return value
	}
}

func clip(value string, limit int) string {
	value = strings.TrimSpace(strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return -1
		}
		return char
	}, value))
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

func validItemID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsAny(id, `/\.:`)
}

func normalizePage(page, pageSize, maxSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	return page, min(pageSize, maxSize)
}

func itemVersion(item model.PoseLibraryItem) int64 {
	if item.SyncedAt != nil {
		return item.SyncedAt.Unix()
	}
	return item.UpdatedAt.Unix()
}

func toSourceView(src model.PoseLibrarySource) dto.SourceView {
	return dto.SourceView{
		Key:         src.SourceKey,
		Name:        src.Name,
		Attribution: src.Attribution,
		Homepage:    src.Homepage,
		BaseURL:     src.BaseURL,
	}
}

func toAdminItem(item model.PoseLibraryItem) dto.AdminItem {
	return dto.AdminItem{
		ID:           item.ID,
		SourceKey:    item.SourceKey,
		ItemKey:      item.ItemKey,
		GroupKey:     item.GroupKey,
		Code:         item.Code,
		System:       item.SystemName,
		Category:     item.Category,
		Name:         item.Name,
		Angle:        item.Angle,
		Keywords:     item.Keywords,
		SortOrder:    item.SortOrder,
		Enabled:      item.Enabled,
		Status:       item.Status,
		ErrorMessage: item.ErrorMessage,
		Width:        item.Width,
		Height:       item.Height,
		MimeType:     item.MimeType,
		SizeBytes:    item.SizeBytes,
		Version:      itemVersion(item),
		SyncedAt:     item.SyncedAt,
		CreatedAt:    item.CreatedAt,
		UpdatedAt:    item.UpdatedAt,
	}
}

// isAdultContent 拦截成人向/NSFW 体系与条目词汇，确保平台姿势库合规。
func isAdultContent(parts ...string) bool {
	joined := strings.ToLower(strings.Join(parts, " "))
	for _, token := range []string{
		"r18", "r-18", "18+", "nsfw", "hentai", "porn", "erotic", "nude", "naked", "sex",
		"成人", "色情", "情色", "裸体", "露点", "性爱", "限制级", "十八禁",
	} {
		if strings.Contains(joined, token) {
			return true
		}
	}
	return false
}

func normalizeKeywords(raw string, extras ...string) string {
	parts := make([]string, 0, len(extras)+1)
	if trimmed := clip(raw, 500); trimmed != "" {
		parts = append(parts, trimmed)
	}
	for _, item := range extras {
		if trimmed := clip(item, 120); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return clip(strings.Join(parts, " "), 1000)
}
