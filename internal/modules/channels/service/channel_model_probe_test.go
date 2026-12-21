package service

import "testing"

func TestChannelModelProbeInputUsesCapabilityDefaults(t *testing.T) {
	probe := ChannelModelProbe{
		Capability: "video", Protocol: "demo-video", ModelKey: "m1", ProviderModelKey: "p1",
		Profile: &ModelCapabilityConfig{Video: &VideoCapabilityConfig{
			DefaultRatio: "16:9", DefaultResolution: "720p",
			Duration: VideoDurationConfig{Default: 6},
		}},
	}
	probe.Channel.ID = "ch1"
	input := ChannelModelProbeInput(probe)
	if input.Config.VQuality != "720p" || input.Config.VideoSeconds != "6" || input.Config.Size != "16:9" {
		t.Fatalf("video probe defaults = %#v", input.Config)
	}
	if input.Config.ChannelModelKey != "m1" || input.Config.Model != "p1" {
		t.Fatalf("probe model keys = %#v", input.Config)
	}
}
