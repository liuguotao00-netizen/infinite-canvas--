package application

import (
	"strings"
	"time"

	channelsmod "mfncanvas/internal/modules/channels"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// GetAdminChannelModelHealth 读取渠道模型健康度缓存报告，可按渠道过滤。
func (svc Service) GetAdminChannelModelHealth(actor Actor, channelID string) (*channelsmod.AdminChannelModelHealthReport, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	report, err := svc.deps.Health.Report(time.Now().UTC(), func(from, now time.Time) ([]channelsmod.Sample, bool, error) {
		system, err := channelssvc.LoadSystemChannels(store)
		if err != nil {
			return nil, false, err
		}
		channelIDs := make([]string, 0, len(system))
		for _, channel := range system {
			channelIDs = append(channelIDs, channel.ID)
		}
		if svc.deps.ModelHealthSamples == nil {
			return []channelsmod.Sample{}, false, nil
		}
		return svc.deps.ModelHealthSamples(from, now, channelIDs)
	})
	if err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return report, nil
	}
	filtered := &channelsmod.AdminChannelModelHealthReport{ComputedAt: report.ComputedAt, Truncated: report.Truncated, Items: make([]channelsmod.AdminChannelModelHealth, 0)}
	for _, item := range report.Items {
		if item.ChannelID == channelID {
			filtered.Items = append(filtered.Items, item)
		}
	}
	return filtered, nil
}
