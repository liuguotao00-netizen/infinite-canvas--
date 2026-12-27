package bootstrap

import (
	"context"

	gorm "gorm.io/gorm"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminhandlerprompts "mfncanvas/internal/modules/admin/handler/prompts"
	adminsvc "mfncanvas/internal/modules/admin/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func bindPromptsHTTP(store *gorm.DB) adminhandlerprompts.Endpoints {
	return adminhandlerprompts.Endpoints{
		PromptsUseCases: adminhandlerprompts.PromptsUseCases{
			ListPrompts: func(ctx context.Context, q kernel.Query) (admindto.PromptList, error) {
				return adminsvc.ListPrompts(ctx, store, q)
			},
		},
	}
}
