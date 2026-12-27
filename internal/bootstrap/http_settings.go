package bootstrap

import (
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingshandlerfeatures "mfncanvas/internal/modules/settings/handler/features"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindSettingsHTTP(settingsApp settingsapp.Service) settingshandlerfeatures.Endpoints {
	return settingshandlerfeatures.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		FeatureAvailabilityUseCases: settingshandlerfeatures.FeatureAvailabilityUseCases{
			AdminFeatureAvailability:  settingsApp.AdminFeatureAvailability,
			UpdateFeatureAvailability: settingsApp.UpdateFeatureAvailability,
		},
	}
}
