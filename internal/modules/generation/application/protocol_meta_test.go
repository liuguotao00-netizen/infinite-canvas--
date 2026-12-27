package application

import (
	"context"
	"testing"

	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

type stubProtocolMetaAdapter struct {
	md protocol.Metadata
}

func (s stubProtocolMetaAdapter) Metadata() protocol.Metadata { return s.md }

func TestWithAdapterProtocolAnalyticsPreservesExistingMetaAndFillsProtocol(t *testing.T) {
	baseCtx := context.WithValue(context.Background(), logssvc.ProviderAnalyticsKey{}, logssvc.ProviderAnalyticsContext{
		UserID:     "u-1",
		ChannelID:  "ch-1",
		Model:      "deepseek-v4.1-flash",
		Capability: "text",
		Operation:  "agent_text",
	})
	ctx := withAdapterProtocolAnalytics(baseCtx, stubProtocolMetaAdapter{
		md: protocol.Metadata{
			PluginID: "openai-chat-completions",
			ID:       "openai-chat-completions",
			Name:     "OpenAI Chat Completions",
			Version:  "1.2.0",
		},
	})
	meta := logssvc.ProviderAnalyticsFromContext(ctx)
	if meta.UserID != "u-1" || meta.ChannelID != "ch-1" || meta.Model != "deepseek-v4.1-flash" {
		t.Fatalf("existing analytics meta lost: %+v", meta)
	}
	if meta.APICallProtocol.ProtocolPluginID != "openai-chat-completions" ||
		meta.APICallProtocol.ProtocolPluginName != "OpenAI Chat Completions" ||
		meta.APICallProtocol.ProtocolPluginVersion != "1.2.0" ||
		meta.APICallProtocol.ProtocolProviderID != "openai-chat-completions" {
		t.Fatalf("unexpected protocol meta: %+v", meta.APICallProtocol)
	}
}

func TestWithDirectTextAnalyticsIncludesPinnedProtocol(t *testing.T) {
	svc := Service{}
	sel := &directTextRouteSelection{
		logicalCode: "deepseek-v4.1-flash",
		routeCtx: resolvedRouteContext{
			row: ChannelModel{ModelKey: "deepseek-v4.1-flash", Protocol: "openai-chat-completions"},
			binding: generationsvc.TaskProtocolBinding{
				PluginID:   "openai-chat-completions",
				Version:    "1.2.0",
				ProviderID: "openai-chat-completions",
			},
		},
	}
	ctx := svc.withDirectTextAnalytics(context.Background(), "u-1", "trace-1", "req-1", "bo-1", "agent_text", 1, sel)
	meta := logssvc.ProviderAnalyticsFromContext(ctx)
	if meta.APICallProtocol.ProtocolPluginID != "openai-chat-completions" ||
		meta.APICallProtocol.ProtocolPluginVersion != "1.2.0" ||
		meta.APICallProtocol.ProtocolProviderID != "openai-chat-completions" {
		t.Fatalf("direct text analytics missing protocol binding: %+v", meta.APICallProtocol)
	}
}

func TestProtocolAnalyticsMetaResolvesByPluginIDAndCompletesVersion(t *testing.T) {
	center, err := pluginruntime.New(t.TempDir())
	if err != nil {
		t.Fatalf("new pluginruntime center: %v", err)
	}
	resolver := NewProtocolMetaResolver(center)

	// 仅传入内置工作流插件 ID 时，能按 pluginruntime.List() 补全插件名称与版本。
	meta := resolver.ProtocolAnalyticsMeta("runninghub-workflow-provider", "", "")
	if meta.PluginID != "runninghub-workflow-provider" || meta.PluginName != "RunningHub 工作流" || meta.PluginVersion != "1.0.0" {
		t.Fatalf("resolve by pluginID = %+v, want runninghub-workflow-provider / RunningHub 工作流 / 1.0.0", meta)
	}

	// 传入完整协议绑定快照时，保留原 providerId 并按插件注册表补全插件名与版本。
	metaWithBinding := resolver.ProtocolAnalyticsMeta("runninghub-workflow-provider", "", `{"pluginId":"runninghub-workflow-provider","version":"1.0.0","packageSHA256":"sha256-test","providerId":"runninghub-workflow-image","upstreamModel":"wf-1","channelId":"ch-1","channelModelId":"cm-1"}`)
	if metaWithBinding.PluginID != "runninghub-workflow-provider" ||
		metaWithBinding.PluginName != "RunningHub 工作流" ||
		metaWithBinding.PluginVersion != "1.0.0" ||
		metaWithBinding.ProviderID != "runninghub-workflow-image" {
		t.Fatalf("resolve with binding = %+v", metaWithBinding)
	}
}
