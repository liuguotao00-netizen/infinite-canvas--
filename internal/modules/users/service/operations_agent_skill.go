package service

import (
	"context"
	"errors"
	kernel "mfncanvas/internal/platform/kernel"

	usersrepository "mfncanvas/internal/modules/users/repository"

	gorm "gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	"strings"
	"unicode/utf8"
)

// ListAvailableAgentSkillCatalog 批量加载当前用户可用的全部系统与个人已启用 Skill 及其附属文件路径索引（不拉取附属文件正文）。
func ListAvailableAgentSkillCatalog(store *gorm.DB, userID string) ([]usersdto.AgentSkill, map[string][]string, error) {
	repo := usersrepository.NewStore(store)
	systemSkills, err := repo.ListEnabledSystemAgentSkills()
	if err != nil {
		return nil, nil, err
	}
	combined := make([]usersdto.AgentSkill, 0, len(systemSkills))
	combined = append(combined, systemSkills...)
	if trimmedUserID := strings.TrimSpace(userID); trimmedUserID != "" {
		userSkills, userErr := repo.ListUserAgentSkills(trimmedUserID)
		if userErr != nil {
			return nil, nil, userErr
		}
		for _, item := range userSkills {
			if item.Enabled {
				combined = append(combined, item)
			}
		}
	}
	skillIDs := make([]string, 0, len(combined))
	for _, item := range combined {
		if item.HasFiles {
			skillIDs = append(skillIDs, item.ID)
		}
	}
	filePaths, err := repo.ListAgentSkillFilePathsBySkillIDs(skillIDs)
	if err != nil {
		return nil, nil, err
	}
	return combined, filePaths, nil
}

// ReadAvailableAgentSkillFile 读取对当前用户可见的已启用系统/个人 Skill 的 SKILL.md 主正文或附属文件。
func ReadAvailableAgentSkillFile(store *gorm.DB, userID, id, filePath string) (usersdto.AgentSkillFile, error) {
	repo := usersrepository.NewStore(store)
	item, found, err := repo.GetAgentSkill(strings.TrimSpace(id))
	if err != nil {
		return usersdto.AgentSkillFile{}, err
	}
	if !found || !item.Enabled {
		return usersdto.AgentSkillFile{}, errors.New("Skill 不存在或未启用")
	}
	trimmedUserID := strings.TrimSpace(userID)
	switch item.Source {
	case usersdto.AgentSkillSourceSystem:
		// 已启用的系统 Skill 对所有登录用户可见。
	case usersdto.AgentSkillSourceUser:
		if trimmedUserID == "" || item.OwnerUserID != trimmedUserID {
			return usersdto.AgentSkillFile{}, errors.New("Skill 不存在或无权访问")
		}
	default:
		return usersdto.AgentSkillFile{}, errors.New("Skill 来源无效")
	}
	trimmedPath := strings.TrimSpace(filePath)
	if trimmedPath == "" || strings.EqualFold(trimmedPath, "SKILL.md") {
		return usersdto.AgentSkillFile{
			SkillID: item.ID,
			Path:    "SKILL.md",
			Kind:    usersdto.AgentSkillFileKindFile,
			Content: item.Content,
		}, nil
	}
	cleanPath, err := NormalizeAgentSkillPath(trimmedPath)
	if err != nil {
		return usersdto.AgentSkillFile{}, err
	}
	if strings.EqualFold(cleanPath, "SKILL.md") {
		return usersdto.AgentSkillFile{
			SkillID: item.ID,
			Path:    "SKILL.md",
			Kind:    usersdto.AgentSkillFileKindFile,
			Content: item.Content,
		}, nil
	}
	file, found, err := repo.GetAgentSkillFile(item.ID, cleanPath)
	if err != nil {
		return usersdto.AgentSkillFile{}, err
	}
	if !found {
		return usersdto.AgentSkillFile{}, errors.New("Skill 文件不存在")
	}
	return file, nil
}

func ListEnabledSystemAgentSkills(store *gorm.DB) ([]usersdto.AgentSkill, error) {
	return usersrepository.NewStore(store).ListEnabledSystemAgentSkills()
}

func ListSystemAgentSkills(store *gorm.DB) ([]usersdto.AgentSkill, error) {
	return usersrepository.NewStore(store).ListSystemAgentSkills()
}

func ListSystemAgentSkillFiles(store *gorm.DB, id string) ([]usersdto.AgentSkillFile, error) {
	item, found, err := usersrepository.NewStore(store).GetAgentSkill(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if !found || item.Source != usersdto.AgentSkillSourceSystem {
		return nil, errors.New("Skill 不存在")
	}
	return usersrepository.NewStore(store).ListAgentSkillFiles(item.ID)
}

func ReadEnabledSystemAgentSkillFile(store *gorm.DB, id string, filePath string) (usersdto.AgentSkillFile, error) {
	item, found, err := usersrepository.NewStore(store).GetAgentSkill(strings.TrimSpace(id))
	if err != nil {
		return usersdto.AgentSkillFile{}, err
	}
	if !found || item.Source != usersdto.AgentSkillSourceSystem || !item.Enabled {
		return usersdto.AgentSkillFile{}, errors.New("Skill 不存在或未启用")
	}
	cleanPath, err := NormalizeAgentSkillPath(filePath)
	if err != nil {
		return usersdto.AgentSkillFile{}, err
	}
	if strings.EqualFold(cleanPath, "SKILL.md") {
		return usersdto.AgentSkillFile{SkillID: item.ID, Path: "SKILL.md", Kind: usersdto.AgentSkillFileKindFile, Content: item.Content}, nil
	}
	file, found, err := usersrepository.NewStore(store).GetAgentSkillFile(item.ID, cleanPath)
	if err != nil {
		return usersdto.AgentSkillFile{}, err
	}
	if !found {
		return usersdto.AgentSkillFile{}, errors.New("Skill 文件不存在")
	}
	return file, nil
}

func ListCurrentUserAgentSkills(store *gorm.DB, ctx context.Context) ([]usersdto.AgentSkill, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	return usersrepository.NewStore(store).ListUserAgentSkills(user.ID)
}

func SaveCurrentUserAgentSkill(store *gorm.DB, ctx context.Context, input usersdto.AgentSkill) (usersdto.AgentSkill, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return usersdto.AgentSkill{}, errors.New(kernel.MsgLoginRequired)
	}
	return saveAgentSkill(store, input, usersdto.AgentSkillSourceUser, user.ID)
}

func SaveSystemAgentSkill(store *gorm.DB, input usersdto.AgentSkill) (usersdto.AgentSkill, error) {
	return saveAgentSkill(store, input, usersdto.AgentSkillSourceSystem, "")
}

func DeleteCurrentUserAgentSkill(store *gorm.DB, ctx context.Context, id string) error {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return errors.New(kernel.MsgLoginRequired)
	}
	return usersrepository.NewStore(store).DeleteUserAgentSkill(strings.TrimSpace(id), user.ID)
}

func DeleteSystemAgentSkill(store *gorm.DB, id string) error {
	return usersrepository.NewStore(store).DeleteSystemAgentSkill(strings.TrimSpace(id))
}

func saveAgentSkill(store *gorm.DB, input usersdto.AgentSkill, source string, ownerUserID string) (usersdto.AgentSkill, error) {
	name := strings.TrimSpace(input.Name)
	content := strings.TrimSpace(input.Content)
	if name == "" {
		return usersdto.AgentSkill{}, errors.New("请输入 Skill 名称")
	}
	if content == "" {
		return usersdto.AgentSkill{}, errors.New("请输入 Skill 内容")
	}
	if utf8.RuneCountInString(content) > MaxAgentSkillContentLength {
		return usersdto.AgentSkill{}, errors.New("Skill 内容不能超过 20000 字")
	}

	current := kernel.Now()
	id := strings.TrimSpace(input.ID)
	createdAt := ""
	if id != "" {
		existing, found, err := usersrepository.NewStore(store).GetAgentSkill(id)
		if err != nil {
			return usersdto.AgentSkill{}, err
		}
		if !found || existing.Source != source || existing.OwnerUserID != ownerUserID {
			return usersdto.AgentSkill{}, errors.New("Skill 不存在或无权修改")
		}
		createdAt = existing.CreatedAt
	} else {
		id = kernel.PrefixedID("agent-skill")
		createdAt = current
	}

	item := usersdto.AgentSkill{
		ID:              id,
		OwnerUserID:     ownerUserID,
		Source:          source,
		Name:            name,
		Description:     strings.TrimSpace(input.Description),
		CoverURL:        strings.TrimSpace(input.CoverURL),
		CoverStorageKey: strings.TrimSpace(input.CoverStorageKey),
		Content:         content,
		Enabled:         source == usersdto.AgentSkillSourceUser || input.Enabled,
		Sort:            input.Sort,
		CreatedAt:       createdAt,
		UpdatedAt:       current,
	}
	if source == usersdto.AgentSkillSourceSystem {
		files, err := NormalizeAgentSkillFiles(id, input.Files, current)
		if err != nil {
			return usersdto.AgentSkill{}, err
		}
		return usersrepository.NewStore(store).SaveAgentSkillPackage(item, files)
	}
	return usersrepository.NewStore(store).SaveAgentSkill(item)
}
