package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

// ErrCanvasRevisionConflict 表示行级 revision CAS 未命中，由服务层映射为 canvas_concurrent_write。
var ErrCanvasRevisionConflict = errors.New("canvas revision conflict")

func FindUserCanvasProject(userID, id string) (model.CanvasProject, bool, error) {
	db, err := DB()
	if err != nil {
		return model.CanvasProject{}, false, err
	}
	var project model.CanvasProject
	err = db.Where("user_id = ? AND id = ?", userID, id).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.CanvasProject{}, false, nil
	}
	return project, err == nil, err
}

func ListUserCanvasProjects(userID string) ([]model.CanvasProject, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}

	var projects []model.CanvasProject
	err = db.Where(
		"user_id = ? AND deleted_at = ''",
		strings.TrimSpace(userID),
	).Order("updated_at DESC").Find(&projects).Error
	return projects, err
}

func canvasTitleExpr(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "COALESCE(project_data::jsonb->>'title', '')"
	case "mysql":
		return "COALESCE(JSON_UNQUOTE(JSON_EXTRACT(project_data, '$.title')), '')"
	default:
		return "COALESCE(json_extract(project_data, '$.title'), '')"
	}
}

func canvasNodeCountExpr(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "COALESCE(jsonb_array_length(project_data::jsonb->'nodes'), 0)"
	case "mysql":
		return "COALESCE(JSON_LENGTH(project_data, '$.nodes'), 0)"
	default:
		return "COALESCE(json_array_length(project_data, '$.nodes'), 0)"
	}
}

func ListUserCanvasProjectsPage(userID string, page, pageSize int, search, sort string) ([]model.CanvasProject, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query := db.Model(&model.CanvasProject{}).Where("user_id = ? AND deleted_at = ''", strings.TrimSpace(userID))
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
	var projects []model.CanvasProject
	err = query.Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Find(&projects).Error
	return projects, total, err
}

func LockCanvasMutation(tx *gorm.DB, userID, canvasID string) error {
	return tx.Model(&model.CanvasProject{}).
		Where("id = ? AND user_id = ?", canvasID, userID).
		UpdateColumn("revision", gorm.Expr("revision")).Error
}

func SaveUserCanvasProject(
	project model.CanvasProject,
) (model.CanvasProject, error) {
	db, err := DB()
	if err != nil {
		return project, err
	}
	return saveUserCanvasProjectTx(db, project, 0)
}

func SaveUserCanvasProjectTx(tx *gorm.DB, project model.CanvasProject, expectedRevision int64) (model.CanvasProject, error) {
	return saveUserCanvasProjectTx(tx, project, expectedRevision)
}

func saveUserCanvasProjectTx(db *gorm.DB, project model.CanvasProject, expectedRevision int64) (model.CanvasProject, error) {
	project.UserID = strings.TrimSpace(project.UserID)
	project.ID = strings.TrimSpace(project.ID)

	var current model.CanvasProject
	err := db.First(
		&current,
		"user_id = ? AND id = ?",
		project.UserID,
		project.ID,
	).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if project.Revision < 1 {
			project.Revision = 1
		}
		result := db.Create(&project)
		if result.Error != nil {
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
		result := db.Model(&model.CanvasProject{}).
			Where("user_id = ? AND id = ?", project.UserID, project.ID).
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
	result := db.Model(&model.CanvasProject{}).
		Where("user_id = ? AND id = ? AND deleted_at = '' AND revision = ?", project.UserID, project.ID, expected).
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

func SoftDeleteUserCanvasProjects(
	userID string,
	ids []string,
	deletedAt string,
) error {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil
	}

	db, err := DB()
	if err != nil {
		return err
	}
	return SoftDeleteUserCanvasProjectsTx(db, userID, ids, deletedAt)
}

func SoftDeleteUserCanvasProjectsTx(db *gorm.DB, userID string, ids []string, deletedAt string) error {
	ids = uniqueTrimmedValues(ids...)
	if len(ids) == 0 {
		return nil
	}
	records := make([]model.CanvasProject, 0, len(ids))
	for _, id := range ids {
		records = append(records, model.CanvasProject{
			UserID:    strings.TrimSpace(userID),
			ID:        id,
			CreatedAt: deletedAt,
			UpdatedAt: deletedAt,
			DeletedAt: deletedAt,
		})
	}

	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "user_id"},
			{Name: "id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"project_data",
			"updated_at",
			"deleted_at",
		}),
	}).Create(&records).Error
}

func CleanupDeletedCanvasProjects(before string) error {
	db, err := DB()
	if err != nil {
		return err
	}

	return db.Where(
		"deleted_at <> '' AND deleted_at < ?",
		before,
	).Delete(&model.CanvasProject{}).Error
}
