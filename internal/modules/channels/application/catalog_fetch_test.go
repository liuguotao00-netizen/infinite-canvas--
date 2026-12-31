package application

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
)

func TestFetchChannelModelCatalogLimitsResponseSize(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"data":[`))
		_, _ = writer.Write([]byte(strings.Repeat("x", catalogResponseMaxBytes+1024)))
		_, _ = writer.Write([]byte(`]}`))
	}))
	defer server.Close()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := mustNewTestService(t, nil, Deps{Pool: pool})
	if _, err := svc.FetchChannelModelCatalog(channelssvc.ChannelModelsRequest{BaseURL: server.URL, APIKey: "k", APIFormat: "openai"}); err == nil {
		t.Fatal("oversized model catalog must be rejected")
	} else if !strings.Contains(err.Error(), "大小限制") {
		t.Fatalf("unexpected catalog error: %v", err)
	}
}

func TestFetchChannelModelCatalogSuccess(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"gpt-4o-mini"}]}`))
	}))
	defer server.Close()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := mustNewTestService(t, nil, Deps{Pool: pool})
	items, err := svc.FetchChannelModelCatalog(channelssvc.ChannelModelsRequest{BaseURL: server.URL, APIKey: "k", APIFormat: "openai"})
	if err != nil || len(items) != 2 {
		t.Fatalf("catalog items = %#v err=%v", items, err)
	}
}
