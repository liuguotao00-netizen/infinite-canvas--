package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

func TestReferencePricingCatalogModelsDevAndBuiltin(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"anthropic": {
				"name": "Anthropic",
				"models": {
					"claude-sonnet-4-20250514": {
						"id": "claude-sonnet-4-20250514",
						"cost": { "input": 3.0, "output": 15.0, "cache_read": 0.3, "cache_write": 3.75 }
					}
				}
			},
			"openai": {
				"name": "OpenAI",
				"models": {
					"gpt-4.1-mini": {
						"id": "gpt-4.1-mini",
						"cost": { "input": 0.4, "output": 1.6, "cache_read": 0.1 }
					}
				}
			}
		}`))
	}))
	defer server.Close()

	catalog, err := NewReferencePricingCatalog(nil)
	if err != nil {
		t.Fatalf("NewReferencePricingCatalog: %v", err)
	}
	catalog.endpoint = server.URL
	catalog.client = server.Client()

	// 1. 文本模型优先匹配 models.dev，且第二次查询命中内存缓存（hits 不再递增）。
	res1, err := catalog.Lookup(context.Background(), channelsdto.ReferencePricingQuery{
		Capability:       "text",
		ProviderModelKey: "openai/gpt-4.1-mini",
	})
	if err != nil || !res1.Matched || res1.Source != "models_dev" || len(res1.Tiers) != 1 {
		t.Fatalf("unexpected models.dev text match: %+v, err=%v", res1, err)
	}
	if res1.Tiers[0].InputTokenCost != 0.4 || res1.Tiers[0].OutputTokenCost != 1.6 || res1.Tiers[0].CachedTokenCost != 0.1 {
		t.Fatalf("unexpected token costs: %+v", res1.Tiers[0])
	}

	res2, err := catalog.Lookup(context.Background(), channelsdto.ReferencePricingQuery{
		Capability: "text",
		ModelKey:   "claude-sonnet-4",
	})
	if err != nil || !res2.Matched || res2.Tiers[0].CacheWriteTokenCost != 3.75 {
		t.Fatalf("unexpected claude match: %+v, err=%v", res2, err)
	}
	if hits != 1 {
		t.Fatalf("models.dev should be cached after first fetch, got hits=%d", hits)
	}

	// 2. 视频多模态模型直接匹配内置官方公开 SKU 目录（含分辨率 + 音频开关）。
	vid, err := catalog.Lookup(context.Background(), channelsdto.ReferencePricingQuery{
		Capability:       "video",
		ProviderModelKey: "doubao-seedance-2-5-260628",
	})
	if err != nil || !vid.Matched || vid.Source != "builtin_official" || vid.Currency != "CNY" || len(vid.Tiers) < 4 {
		t.Fatalf("unexpected seedance builtin match: %+v, err=%v", vid, err)
	}

	// 3. 图片多模态模型匹配内置官方 SKU 目录。
	img, err := catalog.Lookup(context.Background(), channelsdto.ReferencePricingQuery{
		Capability: "image",
		ModelKey:   "gemini-3-pro-image",
	})
	if err != nil || !img.Matched || img.Currency != "USD" || len(img.Tiers) != 3 {
		t.Fatalf("unexpected gemini image match: %+v, err=%v", img, err)
	}

	// 4. 未知模型返回 Matched=false 并附带同能力候选清单。
	unknown, err := catalog.Lookup(context.Background(), channelsdto.ReferencePricingQuery{
		Capability: "video",
		ModelKey:   "totally-unknown-video-999",
	})
	if err != nil || unknown.Matched || len(unknown.Candidates) == 0 {
		t.Fatalf("unexpected unknown result: %+v, err=%v", unknown, err)
	}
}
