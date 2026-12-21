package service

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/shared/protocol"
)

type TaskProtocolBinding struct {
	PluginID          string `json:"pluginId"`
	Version           string `json:"version"`
	Digest            string `json:"packageSHA256"`
	ProviderID        string `json:"providerId"`
	ChannelID         string `json:"channelId"`
	ChannelModelID    string `json:"channelModelId"`
	UpstreamModel     string `json:"upstreamModel"`
	ProfileModel      string `json:"profileModel"`
	Capability        string `json:"capability"`
	CapabilityVersion int64  `json:"capabilityVersion"`
	PriceVersion      int64  `json:"priceVersion"`
	CapabilityConfig  string `json:"capabilityConfig"`
	ConnectionRef     string `json:"connectionRef"`
}

type ResolvedProviderConfig struct {
	Registry         *protocol.Registry
	VideoPoll        protocol.Adapter
	Pinned           bool
	ReleaseWithdrawn bool
}

type PinnedVideoPollKey struct{}

func DecodeTaskProtocolBinding(raw string) (TaskProtocolBinding, error) {
	var binding TaskProtocolBinding
	if err := json.Unmarshal([]byte(raw), &binding); err != nil {
		return binding, err
	}
	if binding.Digest == "" || binding.ProviderID == "" || binding.UpstreamModel == "" || binding.ChannelID == "" || binding.ChannelModelID == "" {
		return binding, errors.New("任务原始渠道模型绑定无效")
	}
	return binding, nil
}

func ConfigRevision(config map[string]any, key string) (int64, bool) {
	if config == nil {
		return 0, false
	}
	value, ok := config[key]
	if !ok || value == nil {
		return 0, false
	}
	switch n := value.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case float64:
		if n != float64(int64(n)) {
			return 0, false
		}
		return int64(n), true
	case json.Number:
		parsed, err := n.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func PinnedVideoPollAdapter(ctx context.Context) protocol.Adapter {
	if ctx == nil {
		return nil
	}
	adapter, _ := ctx.Value(PinnedVideoPollKey{}).(protocol.Adapter)
	return adapter
}
