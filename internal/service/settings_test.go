package service

import (
	"strings"
	"testing"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
)

func init() {
	setProtocolRegistryForTest(generation.LoadBundledOfficialRegistryForTest())
}

func TestFetchAdminChannelModelsIgnoresLegacyWorkflowProtocol(t *testing.T) {
	_, err := fetchAdminChannelModelCatalog(model.ModelChannel{
		APIFormat: ChannelAPIFormatOpenAI,
		BaseURL:   "https://api.example",
		APIKey:    "test-key",
		Models:    []string{"ignored"},
	}, nil)
	if err == nil {
		t.Fatal("expected upstream catalog fetch to run")
	}
	if strings.Contains(err.Error(), "工作流渠道") {
		t.Fatalf("channel protocol must not gate catalog fetch: %v", err)
	}
}

func TestBuildModelChannelURLNormalizesArkPlanTaskPath(t *testing.T) {
	got := BuildModelChannelURL(model.ModelChannel{
		APIFormat: ChannelAPIFormatOpenAI,
		BaseURL:   "https://ark.cn-beijing.volces.com/api/plan/v3/contents/generations/tasks?debug=1",
	}, "/models")
	want := "https://ark.cn-beijing.volces.com/api/plan/v3/models"
	if got != want {
		t.Fatalf("BuildModelChannelURL = %q, want %q", got, want)
	}
}

func TestBuildModelChannelURLZhipuV4(t *testing.T) {
	tests := []struct {
		baseURL string
		path    string
		want    string
	}{
		{"https://open.bigmodel.cn/api/paas/v4", "/chat/completions", "https://open.bigmodel.cn/api/paas/v4/chat/completions"},
		{"https://open.bigmodel.cn/api/paas/v4/", "/models", "https://open.bigmodel.cn/api/paas/v4/models"},
		{"https://open.bigmodel.cn/api/paas/v4", "/images/generations", "https://open.bigmodel.cn/api/paas/v4/images/generations"},
		{"https://ark.cn-beijing.volces.com/api/plan/v3", "/chat/completions", "https://ark.cn-beijing.volces.com/api/plan/v3/chat/completions"},
		{"https://api.openai.com", "/chat/completions", "https://api.openai.com/v1/chat/completions"},
	}
	channel := model.ModelChannel{APIFormat: ChannelAPIFormatOpenAI}
	for _, tt := range tests {
		channel.BaseURL = tt.baseURL
		got := BuildModelChannelURL(channel, tt.path)
		if got != tt.want {
			t.Fatalf("BuildModelChannelURL(%q, %q) = %q, want %q", tt.baseURL, tt.path, got, tt.want)
		}
	}
}
