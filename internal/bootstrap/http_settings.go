package bootstrap

import (
	"context"

	settingsapp "mfncanvas/internal/modules/settings/application"
	settingshandlerfeatures "mfncanvas/internal/modules/settings/handler/features"
	settingssvc "mfncanvas/internal/modules/settings/service"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindSettingsHTTP(settingsApp settingsapp.Service) settingshandlerfeatures.Endpoints {
	return settingshandlerfeatures.Endpoints{
		UserFromContext: func(ctx context.Context) (settingshandlerfeatures.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		FeatureAvailabilityUseCases: settingshandlerfeatures.FeatureAvailabilityUseCases{
			AdminFeatureAvailability: func(actor settingshandlerfeatures.AuthUser) (settingssvc.FeatureAvailability, error) {
				return settingsApp.AdminFeatureAvailability(settingsActor(actor.ID, string(actor.Role)))
			},
			UpdateFeatureAvailability: func(actor settingshandlerfeatures.AuthUser, value settingssvc.FeatureAvailability) (settingssvc.FeatureAvailability, error) {
				return settingsApp.UpdateFeatureAvailability(settingsActor(actor.ID, string(actor.Role)), value)
			},
		},
	}
}

func settingsActor(id, role string) settingsapp.Actor {
	return settingsapp.Actor{ID: id, Role: role}
}
