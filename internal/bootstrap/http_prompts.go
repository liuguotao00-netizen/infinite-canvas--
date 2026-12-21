package bootstrap

import (
	admindto "mfncanvas/internal/modules/admin/dto"
	adminsvc "mfncanvas/internal/modules/admin/service"

	gorm "gorm.io/gorm"

	adminhandlerprompts "mfncanvas/internal/modules/admin/handler/prompts"

	kernel "mfncanvas/internal/platform/kernel"
)

func bindPromptsHTTP(store *gorm.DB) adminhandlerprompts.Endpoints {
	return adminhandlerprompts.Endpoints{
		PromptsUseCases: adminhandlerprompts.PromptsUseCases{
			ListPrompts: func(q kernel.Query) (adminhandlerprompts.PromptList, error) {
				result0, result1 := adminsvc.ListPrompts(store, q)
				return toPromptsPromptList(result0), result1
			},
		},
	}
}

func toPromptsPromptList(v admindto.PromptList) adminhandlerprompts.PromptList {
	return adminhandlerprompts.PromptList{
		Items: projectSlice(v.Items, func(value admindto.Prompt) adminhandlerprompts.Prompt { return adminhandlerprompts.Prompt(value) }),
		Tags:  v.Tags,
		Categories: projectSlice(v.Categories, func(value admindto.PromptCategory) adminhandlerprompts.PromptCategory {
			return adminhandlerprompts.PromptCategory(value)
		}),
		Total: v.Total,
	}
}
