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

// AgentSkillSelection 描述调用方选中的技能定位。
type AgentSkillSelection struct {
	Source string
	ID     string
}

// ResolveSelectedAgentSkills 批量加载并按请求顺序解析选中的可用系统/用户 Skill（复用批量 HasFiles 标记，无 N+1 查文件）。
func ResolveSelectedAgentSkills(store *gorm.DB, userID string, selected []AgentSkillSelection) ([]usersdto.AgentSkill, error) {
	if len(selected) == 0 {
		return nil, nil
	}
	repo := usersrepository.NewStore(store)
	systemSkills, err := repo.ListEnabledSystemAgentSkills()
	if err != nil {
		return nil, err
	}
	systemByID := make(map[string]usersdto.AgentSkill, len(systemSkills))
	for _, item := range systemSkills {
		systemByID[item.ID] = item
	}
	userByID := map[string]usersdto.AgentSkill{}
	if trimmedUserID := strings.TrimSpace(userID); trimmedUserID != "" {
		userSkills, userErr := repo.ListUserAgentSkills(trimmedUserID)
		if userErr != nil {
			return nil, userErr
		}
		userByID = make(map[string]usersdto.AgentSkill, len(userSkills))
		for _, item := range userSkills {
			if item.Enabled {
				userByID[item.ID] = item
			}
		}
	}
	result := make([]usersdto.AgentSkill, 0, len(selected))
	for _, sel := range selected {
		source, id := strings.TrimSpace(sel.Source), strings.TrimSpace(sel.ID)
		if (source == usersdto.AgentSkillSourceSystem || source == "") && id != "" {
			if item, ok := systemByID[id]; ok {
				result = append(result, item)
				continue
			}
		}
		if (source == usersdto.AgentSkillSourceUser || source == "") && id != "" {
			if item, ok := userByID[id]; ok {
				result = append(result, item)
			}
		}
	}
	if len(result) == 0 {
		return nil, errors.New("所选 Skill 不可用")
	}
	return result, nil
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
