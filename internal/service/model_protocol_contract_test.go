package service

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"mfncanvas/internal/model"
)

func TestChannelCatalogAuthUsesAPIFormat(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "https://upstream.invalid/v1/models", nil)
	SetModelChannelAuthHeader(request, model.ModelChannel{APIFormat: ChannelAPIFormatOpenAI, APIKey: "test-key"})
	if got := request.Header.Get("Authorization"); got != "Bearer test-key" {
		t.Fatalf("openai auth = %q", got)
	}

	request = httptest.NewRequest(http.MethodGet, "https://upstream.invalid/v1beta/models", nil)
	SetModelChannelAuthHeader(request, model.ModelChannel{APIFormat: ChannelAPIFormatGemini, APIKey: "test-key"})
	if got := request.Header.Get("x-goog-api-key"); got != "test-key" {
		t.Fatalf("gemini auth = %q", got)
	}
}

func TestNormalizeModelChannelUsesAPIFormatOnly(t *testing.T) {
	got := normalizeModelChannel(model.ModelChannel{APIFormat: ChannelAPIFormatOpenAI, BaseURL: "https://api.example/v1"})
	if got.APIFormat != ChannelAPIFormatOpenAI {
		t.Fatalf("model channel = %#v", got)
	}
	got = normalizeModelChannel(model.ModelChannel{APIFormat: ChannelAPIFormatGemini, BaseURL: "https://generativelanguage.googleapis.com"})
	if got.APIFormat != ChannelAPIFormatGemini {
		t.Fatalf("gemini apiFormat kept = %#v", got)
	}
	got = normalizeModelChannel(model.ModelChannel{BaseURL: "https://www.runninghub.cn"})
	if got.APIFormat != ChannelAPIFormatOpenAI {
		t.Fatalf("default apiFormat = %#v", got)
	}
}

func TestNormalizePrivateSettingChannelsUseAPIFormat(t *testing.T) {
	got := normalizePrivateSetting(model.PrivateSetting{
		Channels: []model.ModelChannel{
			{Name: "openai-catalog", APIFormat: ChannelAPIFormatOpenAI, BaseURL: "https://api.example/v1", Models: []string{"m1"}},
			{Name: "gemini-catalog", APIFormat: ChannelAPIFormatGemini, BaseURL: "https://generativelanguage.googleapis.com", Models: []string{"g1"}},
			{Name: "rh", BaseURL: "https://www.runninghub.cn"},
		},
	})
	if got.Channels[0].APIFormat != ChannelAPIFormatOpenAI {
		t.Fatalf("openai channel = %#v", got.Channels[0])
	}
	if got.Channels[1].APIFormat != ChannelAPIFormatGemini {
		t.Fatalf("gemini channel = %#v", got.Channels[1])
	}
	if got.Channels[2].APIFormat != ChannelAPIFormatOpenAI {
		t.Fatalf("workflow channel default apiFormat = %#v", got.Channels[2])
	}
}

func TestFetchAdminChannelModelsOpenAICompatible(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("auth = %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"z","model_type":"text"},{"id":"a","display_name":"Alpha","model_type":"image"}]}`))
	}))
	defer server.Close()

	got, err := fetchAdminChannelModelCatalog(model.ModelChannel{
		APIFormat: ChannelAPIFormatOpenAI,
		BaseURL:   server.URL + "/v1",
		APIKey:    "test-key",
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	want := []ChannelModelCatalogItem{
		{ID: "a", DisplayName: "Alpha", ModelType: "image", SupportedEndpointTypes: []string{}},
		{ID: "z", ModelType: "text", SupportedEndpointTypes: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestFetchAdminChannelModelsDoesNotUseLocalModelsCache(t *testing.T) {
	_, err := fetchAdminChannelModelCatalog(model.ModelChannel{
		APIFormat: ChannelAPIFormatOpenAI,
		Models:    []string{"z-model", "a-model"},
	})
	if err == nil {
		t.Fatal("expected upstream fetch without local Models short-circuit")
	}
}

func TestModelProtocolConfigTestMentionsBinding(t *testing.T) {
	got, err := AdminTestChannelModel(nil, model.ModelChannel{
		APIFormat: ChannelAPIFormatOpenAI,
		BaseURL:   "https://api.example/v1",
		APIKey:    "test-key",
	}, "gpt-image-1")
	if err != nil {
		t.Fatalf("AdminTestChannelModel: %v", err)
	}
	if !strings.Contains(got, "尚未绑定请求协议") {
		t.Fatalf("got %q", got)
	}
}