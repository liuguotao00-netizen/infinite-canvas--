package bootstrap

import (
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"

	gorm "gorm.io/gorm"

	context "context"

	usershandlerskills "mfncanvas/internal/modules/users/handler/skills"
)

func bindSkillsHTTP(store *gorm.DB) usershandlerskills.Endpoints {
	return usershandlerskills.Endpoints{
		AgentSkillUseCases: usershandlerskills.AgentSkillUseCases{
			ListEnabledSystemAgentSkills: func() ([]usershandlerskills.AgentSkill, error) {
				result0, result1 := userssvc.ListEnabledSystemAgentSkills(store)
				return projectSlice(result0, func(value usersdto.AgentSkill) usershandlerskills.AgentSkill { return toSkillsAgentSkill(value) }), result1
			},
			ReadEnabledSystemAgentSkillFile: func(id string, filePath string) (usershandlerskills.AgentSkillFile, error) {
				result0, result1 := userssvc.ReadEnabledSystemAgentSkillFile(store, id, filePath)
				return usershandlerskills.AgentSkillFile(result0), result1
			},
			ListCurrentUserAgentSkills: func(ctx context.Context) ([]usershandlerskills.AgentSkill, error) {
				result0, result1 := userssvc.ListCurrentUserAgentSkills(store, ctx)
				return projectSlice(result0, func(value usersdto.AgentSkill) usershandlerskills.AgentSkill { return toSkillsAgentSkill(value) }), result1
			},
			SaveCurrentUserAgentSkill: func(ctx context.Context, input usershandlerskills.AgentSkill) (usershandlerskills.AgentSkill, error) {
				result0, result1 := userssvc.SaveCurrentUserAgentSkill(store, ctx, fromSkillsAgentSkill(input))
				return toSkillsAgentSkill(result0), result1
			},
			DeleteCurrentUserAgentSkill: func(ctx context.Context, id string) error {
				return userssvc.DeleteCurrentUserAgentSkill(store, ctx, id)
			},
			ListSystemAgentSkills: func() ([]usershandlerskills.AgentSkill, error) {
				result0, result1 := userssvc.ListSystemAgentSkills(store)
				return projectSlice(result0, func(value usersdto.AgentSkill) usershandlerskills.AgentSkill { return toSkillsAgentSkill(value) }), result1
			},
			ListSystemAgentSkillFiles: func(id string) ([]usershandlerskills.AgentSkillFile, error) {
				result0, result1 := userssvc.ListSystemAgentSkillFiles(store, id)
				return projectSlice(result0, func(value usersdto.AgentSkillFile) usershandlerskills.AgentSkillFile {
					return usershandlerskills.AgentSkillFile(value)
				}), result1
			},
			SaveSystemAgentSkill: func(input usershandlerskills.AgentSkill) (usershandlerskills.AgentSkill, error) {
				result0, result1 := userssvc.SaveSystemAgentSkill(store, fromSkillsAgentSkill(input))
				return toSkillsAgentSkill(result0), result1
			},
			DeleteSystemAgentSkill: func(id string) error { return userssvc.DeleteSystemAgentSkill(store, id) },
		},
	}
}

func toSkillsAgentSkill(v usersdto.AgentSkill) usershandlerskills.AgentSkill {
	return usershandlerskills.AgentSkill{
		ID:              v.ID,
		OwnerUserID:     v.OwnerUserID,
		Source:          v.Source,
		Name:            v.Name,
		Description:     v.Description,
		CoverURL:        v.CoverURL,
		CoverStorageKey: v.CoverStorageKey,
		Content:         v.Content,
		Enabled:         v.Enabled,
		Sort:            v.Sort,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
		HasFiles:        v.HasFiles,
		Files: projectSlice(v.Files, func(value usersdto.AgentSkillFile) usershandlerskills.AgentSkillFile {
			return usershandlerskills.AgentSkillFile(value)
		}),
	}
}

func fromSkillsAgentSkill(v usershandlerskills.AgentSkill) usersdto.AgentSkill {
	return usersdto.AgentSkill{
		ID:              v.ID,
		OwnerUserID:     v.OwnerUserID,
		Source:          v.Source,
		Name:            v.Name,
		Description:     v.Description,
		CoverURL:        v.CoverURL,
		CoverStorageKey: v.CoverStorageKey,
		Content:         v.Content,
		Enabled:         v.Enabled,
		Sort:            v.Sort,
		CreatedAt:       v.CreatedAt,
		UpdatedAt:       v.UpdatedAt,
		HasFiles:        v.HasFiles,
		Files: projectSlice(v.Files, func(value usershandlerskills.AgentSkillFile) usersdto.AgentSkillFile {
			return usersdto.AgentSkillFile(value)
		}),
	}
}
