package application

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func requireAdminChannelActor(actor Actor) error {
	if !actor.IsAdmin() {
		return kernel.Forbidden("需要管理员权限")
	}
	return nil
}

func requireAdminAuth(actor Actor) error {
	if !actor.IsAdmin() {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

func (svc Service) protocolRegistry() (*protocol.Registry, error) {
	if svc.deps.ProtocolRegistry == nil {
		return nil, errors.New("协议注册表尚未初始化")
	}
	return svc.deps.ProtocolRegistry()
}

func validateGenerationInterface(registry *protocol.Registry, capability, protocolID string) error {
	protocolID = strings.TrimSpace(protocolID)
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		return fmt.Errorf("接口类型 %s 未安装", protocolID)
	}
	metadata := adapter.Metadata()
	if !metadata.Enabled || strings.TrimSpace(metadata.UnavailableReason) != "" {
		reason := strings.TrimSpace(metadata.UnavailableReason)
		if reason == "" {
			reason = "插件已禁用"
		}
		return fmt.Errorf("接口类型 %s 当前不可用：%s", protocolID, reason)
	}
	capability = strings.TrimSpace(strings.ToLower(capability))
	if capability == "" {
		return nil
	}
	want := protocol.Capability(capability)
	for _, item := range metadata.Categories {
		if item == want {
			return nil
		}
	}
	return fmt.Errorf("接口类型 %s 不支持%s生成", protocolID, capabilityModeLabel(want))
}

func capabilityModeLabel(capability protocol.Capability) string {
	switch capability {
	case protocol.CapabilityVideo:
		return "视频"
	case protocol.CapabilityImage:
		return "图片"
	case protocol.CapabilityAudio:
		return "音频"
	case protocol.CapabilityText:
		return "文本"
	default:
		return string(capability)
	}
}

// loadAdminSystemChannel 读取并归一化系统渠道，用于管理渠道模型操作。
func (svc Service) loadAdminSystemChannel(channelID string) (channelsdto.ModelChannel, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return channelsdto.ModelChannel{}, kernel.BadRequest("渠道不存在")
	}
	channel, found, err := channelsrepository.NewStore(svc.store).GetModelChannel(channelID)
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	if !found {
		return channelsdto.ModelChannel{}, kernel.BadRequest("渠道不存在")
	}
	return channelssvc.NormalizeModelChannel(channel), nil
}

// resolveStoredChannelModelCapability 按渠道模型钉扎的 ProtocolRelease 校验发行包后，再解析存库能力合同。
func (svc Service) resolveStoredChannelModelCapability(row channelsdto.ChannelModel) (*channelssvc.ModelCapabilityConfig, error) {
	protocolID := strings.TrimSpace(row.Protocol)
	if protocolID != "" && !channelsdto.IsWorkflowProviderProtocol(protocolID) {
		registry, err := svc.protocolRegistry()
		if err != nil {
			return nil, err
		}
		if _, err := channelssvc.SelectModelRelease(registry, protocolID, row.ProtocolRelease); err != nil {
			return nil, err
		}
	}
	identity := strings.TrimSpace(row.ProviderModelKey)
	if identity == "" {
		identity = strings.TrimSpace(row.ModelKey)
	}
	return channelssvc.ResolveModelCapabilityConfigForProtocol(protocolID, row.Capability, []byte(row.CapabilityConfigJSON), identity)
}

// normalizedChannelModelCapability 归一化存库能力合同（供逻辑模型同步复用）。
func (svc Service) normalizedChannelModelCapability(channelModel *channelsdto.ChannelModel) (*channelssvc.ModelCapabilityConfig, error) {
	if channelModel == nil {
		return nil, errors.New("渠道模型为空")
	}
	return svc.resolveStoredChannelModelCapability(*channelModel)
}

// mutateCatalog 是渠道域写操作的唯一入口：同一事务内执行变更并写管理审计，提交成功后统一失效路由缓存。
// fn 必须只通过传入的 tx 访问数据库；任一步失败整体回滚且不失效缓存。
func (svc Service) mutateCatalog(actor Actor, action, targetType, targetID, summary string, metadata map[string]any, fn func(tx *gorm.DB) error) error {
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		if err := fn(tx); err != nil {
			return err
		}
		if svc.deps.AppendAudit == nil {
			return nil
		}
		return svc.deps.AppendAudit(tx, actor.ID, action, targetType, targetID, summary, metadata)
	})
	if err != nil {
		return err
	}
	if !svc.suppressCatalogInvalidate {
		svc.InvalidateCatalog()
	}
	return nil
}

func (svc Service) appendAudit(metadata map[string]any, actorID, action, targetType, targetID, summary string) error {
	if svc.deps.AppendAudit == nil {
		return nil
	}
	return svc.deps.AppendAudit(svc.store, actorID, action, targetType, targetID, summary, metadata)
}

func defaultNormalizeResolution(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func defaultNormalizePriceCurrency(currency string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(currency)) {
	case "", "credits", "积分", "算力":
		return "credits", nil
	case "usd":
		return "USD", nil
	case "cny":
		return "CNY", nil
	default:
		return "", errors.New("不支持的计价货币")
	}
}
