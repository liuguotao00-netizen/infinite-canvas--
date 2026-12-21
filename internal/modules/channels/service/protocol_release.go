package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/shared/protocol"
)

type ProtocolChannelConfig struct {
	APIKey    string
	SecretKey string
}

func modelProtocolReleases(registry *protocol.Registry, id string) []protocol.ProviderRelease {
	if adapter, installed := registry.Resolve(id); installed {
		id = adapter.Metadata().ID
	}
	return registry.Releases(id)
}

func SelectEditedModelRelease(registry *protocol.Registry, current *channelsdto.ChannelModel, id, digest string) (protocol.ProviderRelease, error) {
	if digest == "" && current != nil && string(current.Protocol) == id {
		digest = current.ProtocolRelease
	}
	return SelectModelRelease(registry, id, digest)
}

func SelectModelRelease(registry *protocol.Registry, id, digest string) (protocol.ProviderRelease, error) {
	if registry == nil {
		return protocol.ProviderRelease{}, settingssvc.BadRequest("协议运行时不可用")
	}
	releases := modelProtocolReleases(registry, id)
	if len(releases) == 0 && digest == "" {
		return protocol.ProviderRelease{Registry: registry}, nil
	}
	for _, release := range releases {
		if !release.Selectable {
			continue
		}
		if digest == "" && release.Current || digest != "" && release.SHA256 == digest {
			return release, nil
		}
	}
	return protocol.ProviderRelease{}, settingssvc.BadRequest("请为协议 " + id + " 选择可用的插件发行版本")
}
