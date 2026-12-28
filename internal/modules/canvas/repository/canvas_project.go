package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"

	"gorm.io/gorm"
)

// ErrCanvasRevisionConflict 表示行级 revision CAS 未命中，由服务层映射为 canvas_revision_conflict。
var ErrCanvasRevisionConflict = errors.New("canvas revision conflict")

func (store *Store) FindUserCanvasProject(userID, id string) (canvasmodel.CanvasProject, bool, error) {
	db := store.DB()
	var err error
	var project canvasmodel.CanvasProject
	err = db.Where("owner_key = ? AND id = ?", userID, id).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasProject{}, false, nil
	}
	return project, err == nil, err
}

// FindUserCanvasProjectMeta 只读取归属与版本元信息，不装载 project_data。
// 供 sync-status 轮询、实时房间心跳与准入校验等高频只读路径使用。
func (store *Store) FindUserCanvasProjectMeta(userID, id string) (canvasmodel.CanvasProject, bool, error) {
	db := store.DB()
	var project canvasmodel.CanvasProject
	err := db.Select("owner_key", "id", "revision", "created_at", "updated_at").
		Where("owner_key = ? AND id = ?", userID, id).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasProject{}, false, nil
	}
	return project, err == nil, err
}

// LiveCanvasProjectExistsTx 在事务内以轻量 Select("id") 校验画布存在，
// 避免每 5s 编辑租约心跳或启动锁校验空读数 MB 的 project_data TOAST 正文。
func LiveCanvasProjectExistsTx(tx *gorm.DB, ownerKey, canvasID string) (bool, error) {
	var row struct{ ID string }
	err := tx.Model(&canvasmodel.CanvasProject{}).
		Select("id").
		Where("owner_key = ? AND id = ?", ownerKey, canvasID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

// FindCanvasProjectTx 在事务内按 owner 读取画布；未找到返回 found=false。
func FindCanvasProjectTx(tx *gorm.DB, ownerKey, canvasID string) (canvasmodel.CanvasProject, bool, error) {
	var project canvasmodel.CanvasProject
	err := tx.Where("owner_key = ? AND id = ?", ownerKey, canvasID).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasProject{}, false, nil
	}
	return project, err == nil, err
}

func (store *Store) ListUserCanvasProjects(userID string) ([]canvasmodel.CanvasProject, error) {
	db := store.DB()
	var err error

	var projects []canvasmodel.CanvasProject
	err = db.Where(
		"owner_key = ?",
		strings.TrimSpace(userID),
	).Order("updated_at DESC").Limit(1000).Find(&projects).Error
	return projects, err
}

// ListUserCanvasProjectsPage 按标量列过滤与排序，显式 Omit("project_data") 避免动态解析 TOAST JSONB。
func (store *Store) ListUserCanvasProjectsPage(userID string, page, pageSize int, search, sort string) ([]canvasmodel.CanvasProject, int64, error) {
	db := store.DB()
	query := db.Model(&canvasmodel.CanvasProject{}).Where("owner_key = ?", strings.TrimSpace(userID))
	if search = strings.TrimSpace(search); search != "" {
		query = query.Where("LOWER(title) LIKE ?", "%"+strings.ToLower(search)+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order := "updated_at desc, id asc"
	switch strings.TrimSpace(sort) {
	case "name":
		order = "title asc, id asc"
	case "nodes":
		order = "node_count desc, id asc"
	}
	var projects []canvasmodel.CanvasProject
	err := query.Omit("project_data").Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Find(&projects).Error
	return projects, total, err
}

// syncCanvasProjectSummaryColumns 写入前保证标量列表列与 project_data 保持一致（统一复用 document 单源提取）。
func syncCanvasProjectSummaryColumns(project *canvasmodel.CanvasProject) {
	if project == nil || strings.TrimSpace(project.ProjectData) == "" {
		if project != nil && strings.TrimSpace(project.PreviewThumbnailsJSON) == "" {
			project.PreviewThumbnailsJSON = "[]"
		}
		return
	}
	summary := document.ExtractCanvasProjectSummary(project.ProjectData)
	project.Title = summary.Title
	project.NodeCount = summary.NodeCount
	project.ThumbnailURL = summary.ThumbnailURL
	project.PreviewThumbnailsJSON = summary.PreviewThumbnailsJSON
}

func LockCanvasMutation(tx *gorm.DB, userID, canvasID string) error {
	if tx == nil {
		return nil
	}
	return tx.Model(&canvasmodel.CanvasProject{}).
		Where("id = ? AND owner_key = ?", canvasID, userID).
		UpdateColumn("revision", gorm.Expr("revision")).Error
}

func (store *Store) SaveUserCanvasProject(
	project canvasmodel.CanvasProject,
) (canvasmodel.CanvasProject, error) {
	db := store.DB()
	var saved canvasmodel.CanvasProject
	err := db.Transaction(func(tx *gorm.DB) error {
		var saveErr error
		saved, saveErr = saveUserCanvasProjectTx(tx, project, 0, false, nil)
		return saveErr
	})
	return saved, err
}

func SaveUserCanvasProjectTx(tx *gorm.DB, project canvasmodel.CanvasProject, expectedRevision int64) (canvasmodel.CanvasProject, error) {
	return saveUserCanvasProjectTx(tx, project, expectedRevision, false, nil)
}

// SaveUserCanvasProjectWithMetaTx 在已预计算标量摘要列与资源引用 ID 集合的高频写路径直接落库：
// 当 expectedRevision > 0 时直接执行条件 CAS UPDATE，消除多余的 SELECT * TOAST 全行重读与二次 JSON 扫描。
func SaveUserCanvasProjectWithMetaTx(
	tx *gorm.DB,
	project canvasmodel.CanvasProject,
	expectedRevision int64,
	precomputedResourceIDs []string,
) (canvasmodel.CanvasProject, error) {
	return saveUserCanvasProjectTx(tx, project, expectedRevision, true, precomputedResourceIDs)
}

func syncCanvasProjectResourceReferencesTx(tx *gorm.DB, project canvasmodel.CanvasProject, precomputedResourceIDs []string) error {
	ownerID := sharedassets.CanvasProjectReferenceOwnerID(project.OwnerKey, project.ID)
	ids := precomputedResourceIDs
	if ids == nil {
		ids = sharedassets.ExtractResourceIDsFromTexts(project.ProjectData)
	}
	return database.SyncResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerCanvasProject, ownerID, project.OwnerKey, ids, time.Now().UTC())
}

func saveUserCanvasProjectTx(
	db *gorm.DB,
	project canvasmodel.CanvasProject,
	expectedRevision int64,
	summaryPrecomputed bool,
	precomputedResourceIDs []string,
) (canvasmodel.CanvasProject, error) {
	project.OwnerKey = strings.TrimSpace(project.OwnerKey)
	project.ID = strings.TrimSpace(project.ID)
	if !summaryPrecomputed {
		syncCanvasProjectSummaryColumns(&project)
	} else if strings.TrimSpace(project.PreviewThumbnailsJSON) == "" {
		project.PreviewThumbnailsJSON = "[]"
	}

	// 已知当前版本号（expectedRevision > 0）的更新快路径：直接执行行级 CAS UPDATE，
	// 省去额外 SELECT * 重读数 MB project_data TOAST 列。
	if expectedRevision > 0 {
		nextRevision := project.Revision
		if nextRevision < 1 {
			nextRevision = expectedRevision + 1
		}
		result := db.Model(&canvasmodel.CanvasProject{}).
			Where("owner_key = ? AND id = ? AND revision = ?", project.OwnerKey, project.ID, expectedRevision).
			Updates(map[string]any{
				"project_data":            project.ProjectData,
				"title":                   project.Title,
				"node_count":              project.NodeCount,
				"thumbnail_url":           project.ThumbnailURL,
				"preview_thumbnails_json": project.PreviewThumbnailsJSON,
				"updated_at":              project.UpdatedAt,
				"revision":                nextRevision,
			})
		if result.Error != nil {
			return project, result.Error
		}
		if result.RowsAffected != 1 {
			return project, ErrCanvasRevisionConflict
		}
		project.Revision = nextRevision
		if refErr := syncCanvasProjectResourceReferencesTx(db, project, precomputedResourceIDs); refErr != nil {
			return project, refErr
		}
		return project, nil
	}

	// 新建或未显式传入预期版本时：先以轻量 Select("revision") 探查是否存在，避免重读 project_data TOAST 列。
	var current struct {
		Revision int64
	}
	err := db.Model(&canvasmodel.CanvasProject{}).
		Select("revision").
		Where("owner_key = ? AND id = ?", project.OwnerKey, project.ID).
		Take(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if project.Revision < 1 {
			project.Revision = 1
		}
		result := db.Create(&project)
		if result.Error != nil {
			if isUniqueConstraintError(result.Error) {
				return project, ErrCanvasRevisionConflict
			}
			return project, result.Error
		}
		if result.RowsAffected != 1 {
			return project, ErrCanvasRevisionConflict
		}
		if refErr := syncCanvasProjectResourceReferencesTx(db, project, precomputedResourceIDs); refErr != nil {
			return project, refErr
		}
		return project, nil
	}
	if err != nil {
		return project, err
	}

	nextRevision := project.Revision
	if nextRevision < 1 {
		nextRevision = current.Revision + 1
	}
	if nextRevision < 1 {
		nextRevision = 1
	}
	result := db.Model(&canvasmodel.CanvasProject{}).
		Where("owner_key = ? AND id = ? AND revision = ?", project.OwnerKey, project.ID, current.Revision).
		Updates(map[string]any{
			"project_data":            project.ProjectData,
			"title":                   project.Title,
			"node_count":              project.NodeCount,
			"thumbnail_url":           project.ThumbnailURL,
			"preview_thumbnails_json": project.PreviewThumbnailsJSON,
			"updated_at":              project.UpdatedAt,
			"revision":                nextRevision,
		})
	if result.Error != nil {
		return project, result.Error
	}
	if result.RowsAffected != 1 {
		return project, ErrCanvasRevisionConflict
	}
	project.Revision = nextRevision
	if refErr := syncCanvasProjectResourceReferencesTx(db, project, precomputedResourceIDs); refErr != nil {
		return project, refErr
	}
	return project, nil
}

// DeleteCanvasProjectHardTx 在调用方事务内立即物理删除画布行并同步清理该画布在 resource_references 的文档引用；
// 调用方必须已持有配额锁与 owner → canvas 锁，且已同步清理租约、分享、回执、版本与计数器行。
func (store *Store) DeleteCanvasProjectHardTx(tx *gorm.DB, ownerKey, canvasID string) (bool, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	if err := database.DeleteResourceReferencesByOwnerTx(
		tx,
		storagedto.ResourceReferenceOwnerCanvasProject,
		sharedassets.CanvasProjectReferenceOwnerID(ownerKey, canvasID),
	); err != nil {
		return false, err
	}
	result := tx.Where("owner_key = ? AND id = ?", ownerKey, canvasID).
		Delete(&canvasmodel.CanvasProject{})
	return result.RowsAffected == 1, result.Error
}

// isUniqueConstraintError 识别 PostgreSQL 主键/唯一索引冲突（SQLSTATE 23505），统一映射为可重放的 revision 冲突。
func isUniqueConstraintError(err error) bool {
	return database.IsUniqueViolation(err)
}
