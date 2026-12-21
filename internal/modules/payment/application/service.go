package application

import (
	"errors"

	"gorm.io/gorm"

	"mfncanvas/internal/shared/pluginruntime"
)

// Service 承载支付域用例；数据库连接与插件运行时由 bootstrap 显式注入。
type Service struct {
	store   *gorm.DB
	plugins *pluginruntime.Center
}

func New(store *gorm.DB, plugins *pluginruntime.Center) Service {
	return Service{store: store, plugins: plugins}
}

// paymentRegistry 每次读取当前插件快照，热重载后新订单和回查都能看到新注册表。
func (svc Service) paymentRegistry() (pluginruntime.PaymentRegistry, error) {
	if svc.plugins == nil {
		return nil, errors.New("支付插件运行时尚未初始化")
	}
	registry := svc.plugins.PaymentRegistry()
	if registry == nil {
		return nil, errors.New("支付插件运行时尚未初始化")
	}
	return registry, nil
}
