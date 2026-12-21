package service

import (
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	"mfncanvas/internal/platform/database"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

func TestBuildModelChannelURL(t *testing.T) {
	tests := []struct {
		baseURL string
		path    string
		want    string
	}{
		{"https://ark.cn-beijing.volces.com/api/plan/v3/contents/generations/tasks?debug=1", "/models", "https://ark.cn-beijing.volces.com/api/plan/v3/models"},
		{"https://open.bigmodel.cn/api/paas/v4", "/chat/completions", "https://open.bigmodel.cn/api/paas/v4/chat/completions"},
		{"https://open.bigmodel.cn/api/paas/v4/", "/models", "https://open.bigmodel.cn/api/paas/v4/models"},
		{"https://open.bigmodel.cn/api/paas/v4", "/images/generations", "https://open.bigmodel.cn/api/paas/v4/images/generations"},
		{"https://ark.cn-beijing.volces.com/api/plan/v3", "/chat/completions", "https://ark.cn-beijing.volces.com/api/plan/v3/chat/completions"},
		{"https://api.openai.com", "/chat/completions", "https://api.openai.com/v1/chat/completions"},
	}
	channel := channelsdto.ModelChannel{APIFormat: ChannelAPIFormatOpenAI}
	for _, tt := range tests {
		channel.BaseURL = tt.baseURL
		if got := BuildModelChannelURL(channel, tt.path); got != tt.want {
			t.Fatalf("BuildModelChannelURL(%q, %q) = %q, want %q", tt.baseURL, tt.path, got, tt.want)
		}
	}
	gemini := channelsdto.ModelChannel{APIFormat: ChannelAPIFormatGemini, BaseURL: "https://generativelanguage.googleapis.com/v1beta/"}
	if got := BuildModelChannelURL(gemini, "/v1beta/models"); got != "https://generativelanguage.googleapis.com/v1beta/models" {
		t.Fatalf("gemini url = %q", got)
	}
}

func TestNormalizeModelChannelDefaults(t *testing.T) {
	got := NormalizeModelChannel(channelsdto.ModelChannel{
		Name: "渠道", BaseURL: "https://api.example", APIFormat: " GEMINI ",
		RetiredModels: []string{" old-model "},
	})
	if got.APIFormat != ChannelAPIFormatGemini || got.ID == "" || got.Timeout != 600 || got.Models == nil {
		t.Fatalf("normalized = %#v", got)
	}
	if got.RetiredModelsJSON == "" || len(got.RetiredModels) != 1 {
		t.Fatalf("retired models not encoded: %#v", got)
	}
	if got.MediaTransport == nil {
		t.Fatal("media transport should default non-nil")
	}
	// 已有 RetiredModelsJSON 时以 JSON 为准。
	parsed := NormalizeModelChannel(channelsdto.ModelChannel{RetiredModelsJSON: `["a","b"]`})
	if len(parsed.RetiredModels) != 2 {
		t.Fatalf("retired models = %#v", parsed.RetiredModels)
	}
	// 空 APIFormat 默认 openai。
	if NormalizeModelChannel(channelsdto.ModelChannel{BaseURL: "https://api.example"}).APIFormat != ChannelAPIFormatOpenAI {
		t.Fatal("default apiFormat must be openai")
	}
}

func TestChannelMediaTransportRoundTrip(t *testing.T) {
	db := database.OpenTestDB(t)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	value := &mediaconfig.ReferenceMediaTransport{Image: " URL ", Audio: "inherit", Video: "base64"}
	if err := SaveChannelMediaTransportSetting(db, "c1", value); err != nil {
		t.Fatal(err)
	}
	got, err := ChannelMediaTransport(db, "c1")
	if err != nil || got == nil || got.Image != "url" || got.Audio != "inherit" || got.Video != "base64" {
		t.Fatalf("media transport = %#v err=%v", got, err)
	}
	if err := SaveChannelMediaTransportSetting(db, "c1", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := ChannelMediaTransport(db, "c1"); err != nil || got != nil {
		t.Fatalf("deleted media transport = %#v err=%v", got, err)
	}
	if err := SaveChannelMediaTransportSetting(db, "c1", &mediaconfig.ReferenceMediaTransport{Image: "invalid"}); err == nil {
		t.Fatal("invalid media transport must fail")
	}
	if _, err := ChannelMediaTransport(db, "custom"); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannelMediaTransportSetting(db, "missing", value); err == nil {
		t.Fatal("saving media transport for missing channel must fail")
	}
	var settingRows int64
	if err := db.Table("settings").Where("key LIKE ?", "channel_media_transport:%").Count(&settingRows).Error; err != nil {
		t.Fatal(err)
	}
	if settingRows != 0 {
		t.Fatalf("media transport must not be persisted in settings table, rows=%d", settingRows)
	}
}

func TestLoadSystemChannelsAndSelectModelChannel(t *testing.T) {
	db := database.OpenTestDB(t)
	store := channelsrepository.NewStore(db)
	if err := store.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true, Models: []string{"m1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannelMediaTransportSetting(db, "c1", &mediaconfig.ReferenceMediaTransport{Image: "base64"}); err != nil {
		t.Fatal(err)
	}
	channels, err := LoadSystemChannels(db)
	if err != nil || len(channels) != 1 || channels[0].MediaTransport == nil || channels[0].MediaTransport.Image != "base64" {
		t.Fatalf("load channels = %#v err=%v", channels, err)
	}
	// 没有 channel_models 行时模型选择失败；补齐后成功。
	if _, err := SelectModelChannel(db, "m1"); err == nil {
		t.Fatal("expected no route before channel model exists")
	}
	if err := SyncChannelModelsForChannel(db, channels[0]); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListChannelModelsByChannelID("c1")
	if err != nil || len(rows) != 1 {
		t.Fatalf("synced rows = %#v err=%v", rows, err)
	}
	if _, ok, err := store.SetChannelModelEnabled(rows[0].ID, true); err != nil || !ok {
		t.Fatalf("enable synced row: ok=%v err=%v", ok, err)
	}
	selected, err := SelectModelChannelForModel(db, "m1", "")
	if err != nil || selected.ID != "c1" {
		t.Fatalf("selected = %#v err=%v", selected, err)
	}
	if _, err := SelectModelChannelForModel(db, "m1", "missing"); err == nil {
		t.Fatal("missing channel must fail")
	}
	if _, err := SelectModelChannelForModel(db, "", ""); err == nil {
		t.Fatal("missing model must fail")
	}
	if err := BootstrapModelChannels(db); err != nil {
		t.Fatal(err)
	}
}
