package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"
)

const (
	canvasDuplicateTitleMaxRunes = 200
	canvasDuplicateTitleSuffix   = "（副本）"
	canvasDefaultUntitledTitle   = "未命名画布"
)

// CanvasProjectCloneSummary 是同账号复制或公开分享克隆后返回的新画布轻量摘要 DTO。
type CanvasProjectCloneSummary struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Revision     int64  `json:"revision"`
	NodeCount    int    `json:"nodeCount"`
	ThumbnailURL string `json:"thumbnailUrl,omitempty"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// CanvasDuplicateDeps 封装画布复制与克隆共用的配额锁、唯一配额准入、内嵌媒体守卫与活跃素材重绑依赖。
// 配额准入统一通过 AdmitSaveTx 复用 application/quota.go 权威实现，避免在 service 层重复复制配额与只读校验。
type CanvasDuplicateDeps struct {
	// WithQuota 在开启数据库事务前获取账号级存储配额锁（跨模块统一锁序最外层）。
	WithQuota func(userID string, fn func() error) error
	// RequireWritable 仅在未注入 AdmitSaveTx 时作为只读兜底校验；AdmitSaveTx 内部已包含只读校验。
	RequireWritable func(tx *gorm.DB, userID string) error
	// AdmitSaveTx 唯一权威画布保存准入（含只读校验、画布数量上限与结构化字节上限）。
	AdmitSaveTx func(tx *gorm.DB, userID string, projectID string, nextDataBytes int64, isNew bool) error
	// ContainsInlineMedia 拦截未落库资源存储的内嵌 data URL 媒体。
	ContainsInlineMedia func(json.RawMessage) bool
	// ActiveAssets 加载当前用户活跃素材，用于同账号复制时自动重绑或清除已失效 assetId。
	ActiveAssets ActiveAssetsLoader
	// OnChanged 在事务提交成功后触发的实时列表变更通知（可选）。
	OnChanged func(ownerKey string, canvasID string)
}

// DuplicateCanvasProject 在同账号内深拷贝一张画布项目，生成全新画布 ID 与默认副本标题。
// 严格遵循统一锁序：WithQuota(actorUserID) → 单事务内 LockCanvasOwnerTx(ownerKey)
// → 清洗源文档运行态、剥离无 DB 对应记录的内联断链 mediaVersions 与已失效历史断链（含 assetId 重绑/清理）
// → 校验无内嵌媒体并统一走 AdmitSaveTx 配额准入 → 写入新 canvas_projects 行与 resource_references（零对象拷贝）。
func DuplicateCanvasProject(
	ctx context.Context,
	store *gorm.DB,
	deps CanvasDuplicateDeps,
	ownerKey string,
	actorUserID string,
	sourceID string,
	customTitle string,
) (CanvasProjectCloneSummary, error) {
	ctx = kernel.EnsureContext(ctx)
	ownerKey = strings.TrimSpace(ownerKey)
	actorUserID = strings.TrimSpace(actorUserID)
	if actorUserID == "" {
		actorUserID = ownerKey
	}
	sourceID = strings.TrimSpace(sourceID)
	if store == nil {
		return CanvasProjectCloneSummary{}, kernel.NewAppError(http.StatusInternalServerError, "画布存储未初始化")
	}
	if ownerKey == "" || sourceID == "" || len(sourceID) > 80 {
		return CanvasProjectCloneSummary{}, kernel.BadRequest("画布项目参数无效")
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	var saved canvasmodel.CanvasProject
	err := withCanvasDuplicateQuota(deps.WithQuota, actorUserID, func() error {
		return store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			source, found, err := canvasrepo.FindCanvasProjectTx(tx, ownerKey, sourceID)
			if err != nil {
				return err
			}
			if !found {
				return kernel.NotFound("画布不存在")
			}
			sourcePayload, err := CanvasProjectPayload(source)
			if err != nil {
				return err
			}
			newCanvasID := uuid.NewString()
			resolvedTitle := resolveDuplicateCanvasTitle(source.Title, sourcePayload, customTitle)
			candidatePayload, err := buildDuplicatedCanvasPayload(sourcePayload, newCanvasID, resolvedTitle, now)
			if err != nil {
				return err
			}
			// 温和剥离源画布中已被强删的历史断链，并传入 ActiveAssets 自动重绑或清除已失效的陈旧 assetId。
			repairedPayload, err := RepairPurgedCanvasMediaOnSave(tx, ownerKey, sourcePayload, candidatePayload, deps.ActiveAssets)
			if err != nil {
				return err
			}
			if deps.ContainsInlineMedia != nil && deps.ContainsInlineMedia(repairedPayload) {
				return kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
			}
			duplicated, err := CanvasProjectFromRaw(ownerKey, repairedPayload)
			if err != nil {
				return kernel.BadRequest("画布数据格式无效")
			}
			duplicated.ID = newCanvasID
			duplicated.Revision = 1
			duplicated.CreatedAt = now
			duplicated.UpdatedAt = now

			if err := admitCanvasDuplicateSaveTx(tx, deps, actorUserID, newCanvasID, int64(len(duplicated.ProjectData))); err != nil {
				return err
			}
			var saveErr error
			saved, saveErr = canvasrepo.SaveUserCanvasProjectTx(tx, duplicated, 0)
			return saveErr
		})
	})
	if err != nil {
		return CanvasProjectCloneSummary{}, err
	}
	if deps.OnChanged != nil {
		deps.OnChanged(ownerKey, saved.ID)
	}
	return buildCanvasProjectCloneSummary(saved), nil
}

// withCanvasDuplicateQuota 在开启数据库事务前获取账号级存储配额锁。
func withCanvasDuplicateQuota(withQuota func(userID string, fn func() error) error, userID string, fn func() error) error {
	if withQuota == nil {
		return fn()
	}
	return withQuota(userID, fn)
}

// admitCanvasDuplicateSaveTx 统一委托唯一配额准入（application/quota.go 的 admitSaveTx），
// 避免在事务内重复执行 RequireWritable 或维护两套配额计算逻辑。
func admitCanvasDuplicateSaveTx(tx *gorm.DB, deps CanvasDuplicateDeps, actorUserID, projectID string, nextDataBytes int64) error {
	if deps.AdmitSaveTx != nil {
		return deps.AdmitSaveTx(tx, actorUserID, projectID, nextDataBytes, true)
	}
	if deps.RequireWritable != nil {
		return deps.RequireWritable(tx, actorUserID)
	}
	return nil
}

func resolveDuplicateCanvasTitle(sourceTitle string, sourcePayload json.RawMessage, customTitle string) string {
	if trimmed := strings.TrimSpace(customTitle); trimmed != "" {
		return truncateCanvasRunes(trimmed, canvasDuplicateTitleMaxRunes)
	}
	base := strings.TrimSpace(sourceTitle)
	if base == "" {
		extracted, _, _ := ExtractCanvasProjectSummaryFields(string(sourcePayload))
		base = strings.TrimSpace(extracted)
	}
	if base == "" {
		base = canvasDefaultUntitledTitle
	}
	maxBaseRunes := canvasDuplicateTitleMaxRunes - utf8.RuneCountInString(canvasDuplicateTitleSuffix)
	return truncateCanvasRunes(base, maxBaseRunes) + canvasDuplicateTitleSuffix
}

func buildDuplicatedCanvasPayload(sourcePayload json.RawMessage, newCanvasID, title, now string) (json.RawMessage, error) {
	var doc map[string]any
	if err := json.Unmarshal(sourcePayload, &doc); err != nil || doc == nil {
		return nil, kernel.BadRequest("画布数据格式无效")
	}
	doc["id"] = newCanvasID
	doc["title"] = title
	doc["createdAt"] = now
	doc["updatedAt"] = now
	doc["revision"] = int64(1)
	stripCanvasTopLevelTransientFields(doc)

	if nodes, ok := doc["nodes"].([]any); ok {
		for _, rawNode := range nodes {
			node, _ := rawNode.(map[string]any)
			if node == nil {
				continue
			}
			meta, _ := node["metadata"].(map[string]any)
			if meta == nil {
				continue
			}
			document.ResetClonedNodeRuntimeState(meta)
			// 同账号复制仅生成全新画布行而不复制 canvas_media_versions 表，
			// 必须剥离无 DB 对应记录的内联断链版本投影与当前版本指针，避免打开副本后版本操作断链。
			delete(meta, "mediaVersions")
			delete(meta, "mediaVersionArchive")
			delete(meta, "currentMediaVersionId")
		}
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
}

// stripCanvasTopLevelTransientFields 清理画布顶层不应被复制到副本的同步、分享、未完成智能体请求与对话会话状态。
func stripCanvasTopLevelTransientFields(doc map[string]any) {
	for _, key := range []string{
		"remoteContentHash",
		"share",
		"shareToken",
		"shareStatus",
		"shareExpiresAt",
		"shareEnabled",
		"activeChatId",
		"pendingAgentRequest",
		"autoTitlePending",
	} {
		delete(doc, key)
	}
	doc["chatSessions"] = []any{}
}

func buildCanvasProjectCloneSummary(project canvasmodel.CanvasProject) CanvasProjectCloneSummary {
	revision := project.Revision
	if revision < 1 {
		revision = 1
	}
	return CanvasProjectCloneSummary{
		ID:           project.ID,
		Title:        project.Title,
		Revision:     revision,
		NodeCount:    project.NodeCount,
		ThumbnailURL: strings.TrimSpace(project.ThumbnailURL),
		CreatedAt:    project.CreatedAt,
		UpdatedAt:    project.UpdatedAt,
	}
}
