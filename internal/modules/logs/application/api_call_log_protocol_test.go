package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
)

// HIGH-21：验证 LogAPICall 同时支持按 ProtocolProviderID 与 ProtocolPluginID 双向查 pluginruntime
// 补全插件 ID、名称与版本。
func TestLogAPICallAutoCompletesProtocolByProviderIDAndPluginID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{
		ProtocolAnalyticsMeta: func(providerID, _, bindingJSON string) ProtocolMeta {
			var binding struct {
				PluginID   string `json:"pluginId"`
				ProviderID string `json:"providerId"`
			}
			_ = json.Unmarshal([]byte(bindingJSON), &binding)
			switch {
			case providerID == "openai-chat-completions":
				return ProtocolMeta{
					PluginID:      "openai-chat-completions",
					PluginName:    "OpenAI Chat Completions",
					PluginVersion: "1.2.0",
					ProviderID:    "openai-chat-completions",
				}
			case providerID == "runninghub-workflow-provider" || binding.PluginID == "runninghub-workflow-provider":
				return ProtocolMeta{
					PluginID:      "runninghub-workflow-provider",
					PluginName:    "RunningHub 工作流",
					PluginVersion: "1.0.0",
					ProviderID:    "runninghub-workflow-provider",
				}
			default:
				return ProtocolMeta{}
			}
		},
	})

	now := time.Now()
	cases := []struct {
		name        string
		id          string
		input       logsdto.APICallProtocol
		wantPlugin  string
		wantName    string
		wantVersion string
		wantProv    string
	}{
		{
			name:        "仅携带 ProtocolProviderID 自动补全插件信息",
			id:          "log-proto-provider-only",
			input:       logsdto.APICallProtocol{ProtocolProviderID: "openai-chat-completions"},
			wantPlugin:  "openai-chat-completions",
			wantName:    "OpenAI Chat Completions",
			wantVersion: "1.2.0",
			wantProv:    "openai-chat-completions",
		},
		{
			name:        "仅携带 ProtocolPluginID 自动双向查补插件名与版本",
			id:          "log-proto-plugin-only",
			input:       logsdto.APICallProtocol{ProtocolPluginID: "runninghub-workflow-provider"},
			wantPlugin:  "runninghub-workflow-provider",
			wantName:    "RunningHub 工作流",
			wantVersion: "1.0.0",
			wantProv:    "runninghub-workflow-provider",
		},
		{
			name: "携带工作流 ProtocolProviderID 与 ProtocolPluginID 时按 PluginID 补齐名称与版本并保留原 ProviderID",
			id:   "log-proto-both-workflow",
			input: logsdto.APICallProtocol{
				ProtocolProviderID: "runninghub-workflow-image",
				ProtocolPluginID:   "runninghub-workflow-provider",
			},
			wantPlugin:  "runninghub-workflow-provider",
			wantName:    "RunningHub 工作流",
			wantVersion: "1.0.0",
			wantProv:    "runninghub-workflow-image",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := svc.LogAPICall(store, context.Background(), logsdto.ApiCallLog{
				ID:              tc.id,
				UserID:          "u-proto",
				APICallProtocol: tc.input,
				Capability:      "text",
				Model:           "m1",
				Source:          "workflow",
				Path:            "/api/v1/tasks",
				Method:          "POST",
				StatusCode:      200,
				CreatedAt:       now,
				StartedAt:       now,
			}); err != nil {
				t.Fatalf("LogAPICall: %v", err)
			}
			var saved logsmodel.ApiCallLog
			if err := store.Where("id = ?", tc.id).First(&saved).Error; err != nil {
				t.Fatalf("query saved log: %v", err)
			}
			if saved.ProtocolPluginID != tc.wantPlugin ||
				saved.ProtocolPluginName != tc.wantName ||
				saved.ProtocolPluginVersion != tc.wantVersion ||
				saved.ProtocolProviderID != tc.wantProv {
				t.Fatalf("saved protocol = %+v, want plugin=%q name=%q ver=%q prov=%q",
					saved.APICallProtocol, tc.wantPlugin, tc.wantName, tc.wantVersion, tc.wantProv)
			}
		})
	}
}
