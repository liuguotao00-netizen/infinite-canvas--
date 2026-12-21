package repository

import (
	"errors"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

func (store *Store) ListUserCanvasProjects(userID string) ([]canvasmodel.CanvasProject, error) {
	db := store.DB()
	var err error

	var projects []canvasmodel.CanvasProject
	err = db.Where(
		"owner_key = ? AND deleted_at = ''",
		strings.TrimSpace(userID),
	).Order("updated_at DESC").Limit(1000).Find(&projects).Error
	return projects, err
}

func canvasTitleExpr(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "COALESCE(project_data::jsonb->>'title', '')"
	default:
		return "COALESCE(json_extract(project_data, '$.title'), '')"
	}
}

func canvasNodeCountExpr(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "COALESCE(jsonb_array_length(project_data::jsonb->'nodes'), 0)"
	default:
		return "COALESCE(json_array_length(project_data, '$.nodes'), 0)"
	}
}

func (store *Store) ListUserCanvasProjectsPage(userID string, page, pageSize int, search, sort string) ([]canvasmodel.CanvasProject, int64, error) {
	db := store.DB()
	var err error
	query := db.Model(&canvasmodel.CanvasProject{}).Where("owner_key = ? AND deleted_at = ''", strings.TrimSpace(userID))
	if search = strings.TrimSpace(search); search != "" {
		query = query.Where("LOWER("+canvasTitleExpr(db)+") LIKE ?", "%"+strings.ToLower(search)+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order := "updated_at desc, id asc"
	switch strings.TrimSpace(sort) {
	case "name":
		order = canvasTitleExpr(db) + " asc, id asc"
	case "nodes":
		order = canvasNodeCountExpr(db) + " desc, id asc"
	}
	var projects []canvasmodel.CanvasProject
	err = query.Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Find(&projects).Error
	return projects, total, err
}

func LockCanvasMutation(tx *gorm.DB, userID, canvasID string) error {
	return tx.Model(&canvasmodel.CanvasProject{}).
		Where("id = ? AND owner_key = ?", canvasID, userID).
		UpdateColumn("revision", gorm.Expr("revision")).Error
}

func (store *Store) SaveUserCanvasProject(
	project canvasmodel.CanvasProject,
) (canvasmodel.CanvasProject, error) {
	db := store.DB()
	return saveUserCanvasProjectTx(db, project, 0)
}

func SaveUserCanvasProjectTx(tx *gorm.DB, project canvasmodel.CanvasProject, expectedRevision int64) (canvasmodel.CanvasProject, error) {
	return saveUserCanvasProjectTx(tx, project, expectedRevision)
}

func saveUserCanvasProjectTx(db *gorm.DB, project canvasmodel.CanvasProject, expectedRevision int64) (canvasmodel.CanvasProject, error) {
	project.OwnerKey = strings.TrimSpace(project.OwnerKey)
	project.ID = strings.TrimSpace(project.ID)

	var current canvasmodel.CanvasProject
	err := db.First(
		&current,
		"owner_key = ? AND id = ?",
		project.OwnerKey,
		project.ID,
	).Error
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
		return project, nil
	}
	if err != nil {
		return project, err
	}
	if current.DeletedAt != "" {
		if project.Revision < 1 {
			project.Revision = 1
		}
		result := db.Model(&canvasmodel.CanvasProject{}).
			Where("owner_key = ? AND id = ?", project.OwnerKey, project.ID).
			Updates(map[string]any{
				"project_data": project.ProjectData,
				"created_at":   project.CreatedAt,
				"updated_at":   project.UpdatedAt,
				"deleted_at":   "",
				"revision":     project.Revision,
			})
		if result.Error != nil {
			return project, result.Error
		}
		if result.RowsAffected != 1 {
			return project, ErrCanvasRevisionConflict
		}
		return project, nil
	}

	nextRevision := project.Revision
	if nextRevision < 1 {
		nextRevision = current.Revision + 1
	}
	if nextRevision < 1 {
		nextRevision = 1
	}
	expected := expectedRevision
	if expected < 1 {
		expected = current.Revision
	}
	result := db.Model(&canvasmodel.CanvasProject{}).
		Where("owner_key = ? AND id = ? AND deleted_at = '' AND revision = ?", project.OwnerKey, project.ID, expected).
		Updates(map[string]any{
			"project_data": project.ProjectData,
			"updated_at":   project.UpdatedAt,
			"revision":     nextRevision,
		})
	if result.Error != nil {
		return project, result.Error
	}
	if result.RowsAffected != 1 {
		return project, ErrCanvasRevisionConflict
	}
	project.Revision = nextRevision
	return project, nil
}

func SoftDeleteUserCanvasProjectsTx(db *gorm.DB, userID string, ids []string, deletedAt string) error {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil
	}
	records := make([]canvasmodel.CanvasProject, 0, len(ids))
	for _, id := range ids {
		records = append(records, canvasmodel.CanvasProject{
			OwnerKey:  strings.TrimSpace(userID),
			ID:        id,
			CreatedAt: deletedAt,
			UpdatedAt: deletedAt,
			DeletedAt: deletedAt,
		})
	}

	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "owner_key"},
			{Name: "id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"project_data",
			"updated_at",
			"deleted_at",
		}),
	}).Create(&records).Error
}

func (store *Store) CleanupDeletedCanvasProjects(before string) error {
	db := store.DB()

	return db.Where(
		"deleted_at <> '' AND deleted_at < ?",
		before,
	).Delete(&canvasmodel.CanvasProject{}).Error
}

// isUniqueConstraintError 识别主键/唯一索引冲突，统一映射为可重放的 revision 冲突。
func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") ||
		strings.Contains(message, "unique failed") || strings.Contains(message, "constraint failed")
}

func uniqueTrimmedValues(values ...string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			result = append(result, value)
			seen[value] = true
		}
	}
	return result
}
