package service

import "mfncanvas/internal/repository"

func activePaymentOrderCountForPlugin(pluginID, pluginVersion string) (int64, error) {
	return repository.ActivePaymentOrderCountForPlugin(pluginID, pluginVersion)
}
