package repository

import (
	"errors"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"

	"gorm.io/gorm"
)

func agentSkillToDTO(row usersmodel.AgentSkill) usersdto.AgentSkill {
	return usersdto.AgentSkill{
		ID:              row.ID,
		OwnerUserID:     row.OwnerUserID,
		Source:          row.Source,
		Name:            row.Name,
		Description:     row.Description,
		CoverURL:        row.CoverURL,
		CoverStorageKey: row.CoverStorageKey,
		Content:         row.Content,
		Enabled:         row.Enabled,
		Sort:            row.Sort,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func agentSkillToModel(item usersdto.AgentSkill) usersmodel.AgentSkill {
	return usersmodel.AgentSkill{
		ID:              item.ID,
		OwnerUserID:     item.OwnerUserID,
		Source:          item.Source,
		Name:            item.Name,
		Description:     item.Description,
		CoverURL:        item.CoverURL,
		CoverStorageKey: item.CoverStorageKey,
		Content:         item.Content,
		Enabled:         item.Enabled,
		Sort:            item.Sort,
		CreatedAt:       item.CreatedAt,
		UpdatedAt:       item.UpdatedAt,
	}
}

func (store *Store) ListEnabledSystemAgentSkills() ([]usersdto.AgentSkill, error) {
	items, err := store.listAgentSkills("source = ? AND enabled = ?", usersdto.AgentSkillSourceSystem, true)
	if err != nil {
		return nil, err
	}
	return store.markAgentSkillsWithFiles(items)
}

func (store *Store) ListSystemAgentSkills() ([]usersdto.AgentSkill, error) {
	items, err := store.listAgentSkills("source = ?", usersdto.AgentSkillSourceSystem)
	if err != nil {
		return nil, err
	}
	return store.markAgentSkillsWithFiles(items)
}

func (store *Store) ListUserAgentSkills(userID string) ([]usersdto.AgentSkill, error) {
	return store.listAgentSkills("source = ? AND owner_user_id = ?", usersdto.AgentSkillSourceUser, userID)
}

func (store *Store) GetAgentSkill(id string) (usersdto.AgentSkill, bool, error) {
	db := store.DB()
	var err error
	var row usersmodel.AgentSkill
	err = db.First(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.AgentSkill{}, false, nil
	}
	return agentSkillToDTO(row), err == nil, err
}

func (store *Store) SaveAgentSkill(item usersdto.AgentSkill) (usersdto.AgentSkill, error) {
	db := store.DB()
	row := agentSkillToModel(item)
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		ids := sharedassets.ExtractResourceIDsFromDirectValues(row.CoverStorageKey)
		return database.SyncResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerAgentSkill, row.ID, row.OwnerUserID, ids, time.Now().UTC())
	}); err != nil {
		return item, err
	}
	out := agentSkillToDTO(row)
	out.HasFiles = item.HasFiles
	out.Files = item.Files
	return out, nil
}

func (store *Store) ListAgentSkillFiles(skillID string) ([]usersdto.AgentSkillFile, error) {
	db := store.DB()
	var err error
	rows := make([]usersmodel.AgentSkillFile, 0)
	// 单个技能文件树规模有限，限制 2000 条防止异常数据无限返回。
	err = db.Where("skill_id = ?", skillID).Order("sort asc, path asc").Limit(2000).Find(&rows).Error
	items := make([]usersdto.AgentSkillFile, len(rows))
	for i := range rows {
		items[i] = usersdto.AgentSkillFile(rows[i])
	}
	return items, err
}

func (store *Store) GetAgentSkillFile(skillID string, filePath string) (usersdto.AgentSkillFile, bool, error) {
	db := store.DB()
	var err error
	var row usersmodel.AgentSkillFile
	err = db.First(&row, "skill_id = ? AND path = ? AND kind = ?", skillID, filePath, usersdto.AgentSkillFileKindFile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.AgentSkillFile{}, false, nil
	}
	return usersdto.AgentSkillFile(row), err == nil, err
}

// ListAgentSkillFilePathsBySkillIDs 批量读取指定 Skill 集合的附属文件路径（只取路径不读正文，避免建 Run 时拉取全量文件）。
func (store *Store) ListAgentSkillFilePathsBySkillIDs(skillIDs []string) (map[string][]string, error) {
	result := make(map[string][]string, len(skillIDs))
	if len(skillIDs) == 0 {
		return result, nil
	}
	type skillFilePathRow struct {
		SkillID string
		Path    string
	}
	rows := make([]skillFilePathRow, 0)
	if err := store.DB().
		Model(&usersmodel.AgentSkillFile{}).
		Select("skill_id, path").
		Where("skill_id IN ? AND kind = ?", skillIDs, usersdto.AgentSkillFileKindFile).
		Order("sort asc, path asc").
		Limit(20000).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.SkillID] = append(result[row.SkillID], row.Path)
	}
	return result, nil
}

func (store *Store) SaveAgentSkillPackage(item usersdto.AgentSkill, files []usersdto.AgentSkillFile) (usersdto.AgentSkill, error) {
	db := store.DB()
	var err error
	err = db.Transaction(func(tx *gorm.DB) error { return saveAgentSkillPackage(tx, &item, files) })
	for _, file := range files {
		if file.Kind == usersdto.AgentSkillFileKindFile {
			item.HasFiles = true
			break
		}
	}
	item.Files = files
	return item, err
}

// SaveAgentSkillPackages 在调用方事务内写入技能包；初始化标记由 settings 用例负责，仓储不跨域写 settings。
func (store *Store) SaveAgentSkillPackages(items []usersdto.AgentSkill, files [][]usersdto.AgentSkillFile) error {
	if len(items) != len(files) {
		return errors.New("Skill 与文件包数量不一致")
	}
	db := store.DB()
	for index := range items {
		if err := saveAgentSkillPackage(db, &items[index], files[index]); err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) DeleteUserAgentSkill(id string, userID string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		res := tx.Delete(&usersmodel.AgentSkill{}, "id = ? AND source = ? AND owner_user_id = ?", id, usersdto.AgentSkillSourceUser, userID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerAgentSkill, id)
		}
		return nil
	})
}

func (store *Store) DeleteSystemAgentSkill(id string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&usersmodel.AgentSkillFile{}, "skill_id = ?", id).Error; err != nil {
			return err
		}
		res := tx.Delete(&usersmodel.AgentSkill{}, "id = ? AND source = ?", id, usersdto.AgentSkillSourceSystem)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerAgentSkill, id)
		}
		return nil
	})
}

func saveAgentSkillPackage(db *gorm.DB, item *usersdto.AgentSkill, files []usersdto.AgentSkillFile) error {
	row := agentSkillToModel(*item)
	if err := db.Save(&row).Error; err != nil {
		return err
	}
	ids := sharedassets.ExtractResourceIDsFromDirectValues(row.CoverStorageKey)
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerAgentSkill, row.ID, row.OwnerUserID, ids, time.Now().UTC()); err != nil {
		return err
	}
	if err := db.Delete(&usersmodel.AgentSkillFile{}, "skill_id = ?", row.ID).Error; err != nil {
		return err
	}
	if len(files) > 0 {
		fileRows := make([]usersmodel.AgentSkillFile, len(files))
		for i := range files {
			fileRows[i] = usersmodel.AgentSkillFile(files[i])
		}
		return db.Create(&fileRows).Error
	}
	return nil
}

func (store *Store) listAgentSkills(query string, args ...any) ([]usersdto.AgentSkill, error) {
	db := store.DB()
	var err error
	var rows []usersmodel.AgentSkill
	// 管理端技能列表需分页/限量，先以 1000 条上限收敛。
	err = db.Where(query, args...).Order("sort asc, updated_at desc").Limit(1000).Find(&rows).Error
	items := make([]usersdto.AgentSkill, len(rows))
	for i := range rows {
		items[i] = agentSkillToDTO(rows[i])
	}
	return items, err
}

func (store *Store) markAgentSkillsWithFiles(items []usersdto.AgentSkill) ([]usersdto.AgentSkill, error) {
	if len(items) == 0 {
		return items, nil
	}
	db := store.DB()
	ids := make([]string, len(items))
	for index := range items {
		ids[index] = items[index].ID
	}
	var fileSkillIDs []string
	if err := db.Model(&usersmodel.AgentSkillFile{}).Distinct("skill_id").Where("skill_id IN ? AND kind = ?", ids, usersdto.AgentSkillFileKindFile).Pluck("skill_id", &fileSkillIDs).Error; err != nil {
		return nil, err
	}
	hasFiles := make(map[string]struct{}, len(fileSkillIDs))
	for _, id := range fileSkillIDs {
		hasFiles[id] = struct{}{}
	}
	for index := range items {
		_, items[index].HasFiles = hasFiles[items[index].ID]
	}
	return items, nil
}
