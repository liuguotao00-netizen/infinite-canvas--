package service

import (
	"errors"

	"mfncanvas/internal/pluginruntime"
	"mfncanvas/internal/service/payment"
)

func InitPluginRuntime() error {
	center, err := pluginruntime.Default()
	if err != nil {
		return err
	}
	payment.SetRegistryLoader(func() (*payment.Registry, error) {
		registry := center.PaymentRegistry()
		if registry == nil {
			return nil, errors.New("支付插件运行时尚未初始化")
		}
		return registry, nil
	})
	return nil
}

func PluginRuntimeList() ([]pluginruntime.PluginView, error) {
	center, err := pluginruntime.Default()
	if err != nil {
		return nil, err
	}
	return center.List(), nil
}
