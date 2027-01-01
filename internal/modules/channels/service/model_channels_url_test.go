package service

import (
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

func TestBuildOpenAIModelChannelURLDashScopeCompatibleMode(t *testing.T) {
	cases := []struct {
		baseURL string
		path    string
		want    string
	}{
		{
			baseURL: "https://dashscope.aliyuncs.com",
			path:    "/models",
			want:    "https://dashscope.aliyuncs.com/compatible-mode/v1/models",
		},
		{
			baseURL: "https://dashscope-intl.aliyuncs.com/",
			path:    "/models",
			want:    "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/models",
		},
		{
			baseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
			path:    "/models",
			want:    "https://dashscope.aliyuncs.com/compatible-mode/v1/models",
		},
		{
			baseURL: "https://api.openai.com",
			path:    "/models",
			want:    "https://api.openai.com/v1/models",
		},
	}
	for _, tc := range cases {
		got := BuildOpenAIModelChannelURL(channelsdto.ModelChannel{BaseURL: tc.baseURL}, tc.path)
		if got != tc.want {
			t.Errorf("BuildOpenAIModelChannelURL(%q, %q) = %q, want %q", tc.baseURL, tc.path, got, tc.want)
		}
	}
}
