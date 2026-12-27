package bootstrap

import (
	"context"

	gorm "gorm.io/gorm"

	usersdto "mfncanvas/internal/modules/users/dto"
	usershandlerskills "mfncanvas/internal/modules/users/handler/skills"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindSkillsHTTP(store *gorm.DB) usershandlerskills.Endpoints {
	return usershandlerskills.Endpoints{
		AgentSkillUseCases: usershandlerskills.AgentSkillUseCases{
			ListEnabledSystemAgentSkills: func() ([]usersdto.AgentSkill, error) {
				return userssvc.ListEnabledSystemAgentSkills(store)
			},
			ReadEnabledSystemAgentSkillFile: func(id string, filePath string) (usersdto.AgentSkillFile, error) {
				return userssvc.ReadEnabledSystemAgentSkillFile(store, id, filePath)
			},
			ListCurrentUserAgentSkills: func(ctx context.Context) ([]usersdto.AgentSkill, error) {
				return userssvc.ListCurrentUserAgentSkills(store, ctx)
			},
			SaveCurrentUserAgentSkill: func(ctx context.Context, input usersdto.AgentSkill) (usersdto.AgentSkill, error) {
				return userssvc.SaveCurrentUserAgentSkill(store, ctx, input)
			},
			DeleteCurrentUserAgentSkill: func(ctx context.Context, id string) error {
				return userssvc.DeleteCurrentUserAgentSkill(store, ctx, id)
			},
			ListSystemAgentSkills: func() ([]usersdto.AgentSkill, error) {
				return userssvc.ListSystemAgentSkills(store)
			},
			ListSystemAgentSkillFiles: func(id string) ([]usersdto.AgentSkillFile, error) {
				return userssvc.ListSystemAgentSkillFiles(store, id)
			},
			SaveSystemAgentSkill: func(input usersdto.AgentSkill) (usersdto.AgentSkill, error) {
				return userssvc.SaveSystemAgentSkill(store, input)
			},
			DeleteSystemAgentSkill: func(id string) error { return userssvc.DeleteSystemAgentSkill(store, id) },
		},
	}
}
