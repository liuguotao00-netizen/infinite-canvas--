package repository

import (
	"errors"

	usersdto "mfncanvas/internal/modules/users/dto"

	"gorm.io/gorm"
)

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
	var item usersdto.AgentSkill
	err = db.First(&item, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.AgentSkill{}, false, nil
	}
	return item, err == nil, err
}

func (store *Store) SaveAgentSkill(item usersdto.AgentSkill) (usersdto.AgentSkill, error) {
	db := store.DB()
	return item, db.Save(&item).Error
}

func (store *Store) ListAgentSkillFiles(skillID string) ([]usersdto.AgentSkillFile, error) {
	db := store.DB()
	var err error
	items := make([]usersdto.AgentSkillFile, 0)
	// 单个技能文件树规模有限，限制 2000 条防止异常数据无限返回。
	err = db.Where("skill_id = ?", skillID).Order("sort asc, path asc").Limit(2000).Find(&items).Error
	return items, err
}

func (store *Store) GetAgentSkillFile(skillID string, filePath string) (usersdto.AgentSkillFile, bool, error) {
	db := store.DB()
	var err error
	var item usersdto.AgentSkillFile
	err = db.First(&item, "skill_id = ? AND path = ? AND kind = ?", skillID, filePath, usersdto.AgentSkillFileKindFile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.AgentSkillFile{}, false, nil
	}
	return item, err == nil, err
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
	return db.Delete(&usersdto.AgentSkill{}, "id = ? AND source = ? AND owner_user_id = ?", id, usersdto.AgentSkillSourceUser, userID).Error
}

func (store *Store) DeleteSystemAgentSkill(id string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&usersdto.AgentSkillFile{}, "skill_id = ?", id).Error; err != nil {
			return err
		}
		return tx.Delete(&usersdto.AgentSkill{}, "id = ? AND source = ?", id, usersdto.AgentSkillSourceSystem).Error
	})
}

func saveAgentSkillPackage(db *gorm.DB, item *usersdto.AgentSkill, files []usersdto.AgentSkillFile) error {
	if err := db.Save(item).Error; err != nil {
		return err
	}
	if err := db.Delete(&usersdto.AgentSkillFile{}, "skill_id = ?", item.ID).Error; err != nil {
		return err
	}
	if len(files) > 0 {
		return db.Create(&files).Error
	}
	return nil
}

func (store *Store) listAgentSkills(query string, args ...any) ([]usersdto.AgentSkill, error) {
	db := store.DB()
	var err error
	var items []usersdto.AgentSkill
	// 管理端技能列表需分页/限量，先以 1000 条上限收敛。
	err = db.Where(query, args...).Order("sort asc, updated_at desc").Limit(1000).Find(&items).Error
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
	if err := db.Model(&usersdto.AgentSkillFile{}).Distinct("skill_id").Where("skill_id IN ? AND kind = ?", ids, usersdto.AgentSkillFileKindFile).Pluck("skill_id", &fileSkillIDs).Error; err != nil {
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
