package protocol

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 验证全仓协议精读审计后修复的官方协议契约（鉴权头、端点路径、轮询参数、官方字段与响应解析），
// 防止未来打包或同步时回退到旧骨架实现。
func TestOfficialProtocolFixesContracts(t *testing.T) {
	ctx := context.Background()

	t.Run("zhipu-glm-chat 使用官方 v4 路径", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "zhipu-glm-chat.yingce-plugin", "zhipu-glm-chat")
		spec, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Model:  "glm-4-plus",
			Prompt: "hello",
		}})
		if err != nil {
			t.Fatal(err)
		}
		if spec.Path != "/v4/chat/completions" {
			t.Fatalf("path = %q, want /v4/chat/completions", spec.Path)
		}
	})

	t.Run("bfl-flux 使用 x-key 鉴权、带 id 轮询并解析 Ready/sample", func(t *testing.T) {
		data, err := os.ReadFile(officialPluginPackageFile(t, "bfl-flux.yingce-plugin"))
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := ParsePluginPackage(data)
		if err != nil {
			t.Fatal(err)
		}
		auth := pkg.Manifest.Contributes.Providers[0].Auth
		if auth.Type != "header" || auth.Header != "x-key" {
			t.Fatalf("auth = %#v, want header x-key", auth)
		}

		adapter := officialPackageAdapter(t, "bfl-flux.yingce-plugin", "bfl-flux")
		create, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Model:       "flux-pro-1.1",
			Prompt:      "a cat",
			AspectRatio: "16:9",
			ProviderOptions: map[string]map[string]any{
				"bfl-flux": {"output_format": "png", "prompt_upsampling": true},
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
		body := manifestTestBody(t, create)
		if body["output_format"] != "png" || body["prompt_upsampling"] != true {
			t.Fatalf("body = %#v", body)
		}

		poll, err := adapter.BuildPoll(ctx, PollContext{TaskID: "bfl-123"})
		if err != nil {
			t.Fatal(err)
		}
		if poll.Path != "/v1/get_result" || len(poll.Query["id"]) != 1 || poll.Query["id"][0] != "bfl-123" {
			t.Fatalf("poll = %#v, want /v1/get_result?id=bfl-123", poll)
		}

		res, err := adapter.ParsePoll(ctx, PollContext{TaskID: "bfl-123"}, []byte(`{"id":"bfl-123","status":"Ready","result":{"sample":"https://bfl.example/out.png"}}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != StatusSucceeded || res.Result == nil || len(res.Result.Images) != 1 || res.Result.Images[0].URL != "https://bfl.example/out.png" {
			t.Fatalf("parse poll = %#v", res)
		}
	})

	t.Run("vidu-video 使用 Token 鉴权、按图数路由 ent/v2 并解析 creations", func(t *testing.T) {
		data, err := os.ReadFile(officialPluginPackageFile(t, "vidu-video.yingce-plugin"))
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := ParsePluginPackage(data)
		if err != nil {
			t.Fatal(err)
		}
		auth := pkg.Manifest.Contributes.Providers[0].Auth
		if auth.Type != "header" || auth.Header != "Authorization" || auth.Prefix != "Token " {
			t.Fatalf("auth = %#v, want Authorization: Token ", auth)
		}

		adapter := officialPackageAdapter(t, "vidu-video.yingce-plugin", "vidu-video")
		t2v, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{Model: "viduq2", Prompt: "wave"}})
		if err != nil || t2v.Path != "/ent/v2/text2video" {
			t.Fatalf("t2v = %#v, err=%v", t2v, err)
		}
		i2v, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Model: "viduq2", Prompt: "wave",
			Images: []MediaReference{{URL: "https://cdn.example/1.png", Order: 1}},
		}})
		if err != nil || i2v.Path != "/ent/v2/img2video" {
			t.Fatalf("i2v = %#v, err=%v", i2v, err)
		}
		r2v, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Model: "viduq2", Prompt: "wave",
			Images: []MediaReference{
				{URL: "https://cdn.example/1.png", Order: 1},
				{URL: "https://cdn.example/2.png", Order: 2},
			},
		}})
		if err != nil || r2v.Path != "/ent/v2/reference2video" {
			t.Fatalf("r2v = %#v, err=%v", r2v, err)
		}

		poll, err := adapter.BuildPoll(ctx, PollContext{TaskID: "vidu-9"})
		if err != nil || poll.Path != "/ent/v2/tasks/vidu-9/creations" {
			t.Fatalf("poll = %#v, err=%v", poll, err)
		}
		done, err := adapter.ParsePoll(ctx, PollContext{TaskID: "vidu-9"}, []byte(`{"task_id":"vidu-9","state":"success","creations":[{"url":"https://vidu.example/a.mp4"}]}`))
		if err != nil || done.Status != StatusSucceeded || done.Result == nil || len(done.Result.Videos) != 1 {
			t.Fatalf("done = %#v, err=%v", done, err)
		}
	})

	t.Run("runway-video 携带 X-Runway-Version 并按图数路由与映射 promptText", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "runway-video.yingce-plugin", "runway-video")
		spec, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Model: "gen3a_turbo", Prompt: "fly", AspectRatio: "16:9",
		}})
		if err != nil {
			t.Fatal(err)
		}
		if spec.Path != "/v1/text_to_video" || spec.Headers["X-Runway-Version"] != "2024-11-06" {
			t.Fatalf("spec = %#v", spec)
		}
		body := manifestTestBody(t, spec)
		if body["promptText"] != "fly" || body["ratio"] != "1280:720" {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("fal-queue 与 pixverse 鉴权头及轮询路径正确", func(t *testing.T) {
		for _, item := range []struct {
			pkg, provider, header, prefix string
		}{
			{"fal-queue-image.yingce-plugin", "fal-queue-image", "Authorization", "Key "},
			{"fal-queue-video.yingce-plugin", "fal-queue-video", "Authorization", "Key "},
			{"pika-via-fal.yingce-plugin", "pika-via-fal", "Authorization", "Key "},
			{"pixverse-video.yingce-plugin", "pixverse-video", "API-KEY", ""},
		} {
			data, err := os.ReadFile(officialPluginPackageFile(t, item.pkg))
			if err != nil {
				t.Fatal(err)
			}
			pkg, err := ParsePluginPackage(data)
			if err != nil {
				t.Fatal(err)
			}
			auth := pkg.Manifest.Contributes.Providers[0].Auth
			if auth.Type != "header" || auth.Header != item.header || auth.Prefix != item.prefix {
				t.Fatalf("%s auth = %#v, want header=%s prefix=%q", item.pkg, auth, item.header, item.prefix)
			}
		}

		falAdapter := officialPackageAdapter(t, "fal-queue-image.yingce-plugin", "fal-queue-image")
		poll, err := falAdapter.BuildPoll(ctx, PollContext{
			TaskID: "req-1",
			Model:  "fal-ai/flux/dev",
		})
		if err != nil || poll.Path != "/fal-ai/flux/dev/requests/req-1" {
			t.Fatalf("fal poll = %#v, err=%v", poll, err)
		}
	})

	t.Run("tencent-hunyuan 使用默认 Action 与 POST 轮询并解析 Response", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "tencent-hunyuan-image.yingce-plugin", "tencent-hunyuan-image")
		create, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{Prompt: "山海"}})
		if err != nil {
			t.Fatal(err)
		}
		if create.Headers["X-TC-Action"] != "SubmitHunyuanImageJob" || create.Headers["X-TC-Version"] != "2023-09-01" {
			t.Fatalf("create headers = %#v", create.Headers)
		}
		poll, err := adapter.BuildPoll(ctx, PollContext{TaskID: "job-99"})
		if err != nil {
			t.Fatal(err)
		}
		if poll.Method != "POST" || poll.Headers["X-TC-Action"] != "QueryHunyuanImageJob" {
			t.Fatalf("poll = %#v", poll)
		}
		pollBody := manifestTestBody(t, poll)
		if pollBody["JobId"] != "job-99" {
			t.Fatalf("poll body = %#v", pollBody)
		}
		done, err := adapter.ParsePoll(ctx, PollContext{TaskID: "job-99"}, []byte(`{"Response":{"JobId":"job-99","JobStatusCode":"5","ResultImage":["https://tc.example/1.png"]}}`))
		if err != nil || done.Status != StatusSucceeded || done.Result == nil || len(done.Result.Images) != 1 {
			t.Fatalf("done = %#v, err=%v", done, err)
		}
	})

	t.Run("dashscope-qwen-image 支持显式关闭 prompt_extend 与 2K/4K 像素映射", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "dashscope-qwen-image.yingce-plugin", "dashscope-qwen-image")
		create, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Model:       "qwen-image-3.0-pro",
			Prompt:      "circle",
			AspectRatio: "2048x2048",
			ProviderOptions: map[string]map[string]any{
				"dashscope-qwen-image": {"prompt_extend": false},
			},
		}})
		if err != nil {
			t.Fatal(err)
		}
		params, _ := manifestTestBody(t, create)["parameters"].(map[string]any)
		if params["prompt_extend"] != false {
			t.Fatalf("prompt_extend = %#v, want false", params["prompt_extend"])
		}
		if params["size"] != "2048*2048" {
			t.Fatalf("size = %#v, want 2048*2048", params["size"])
		}
	})

	t.Run("antigravity-proxy 与 muse2api-video 不再硬编码公网裸 IP", func(t *testing.T) {
		for _, pkgName := range []string{"antigravity-proxy.yingce-plugin", "muse2api-video.yingce-plugin"} {
			data, err := os.ReadFile(officialPluginPackageFile(t, pkgName))
			if err != nil {
				t.Fatal(err)
			}
			pkg, err := ParsePluginPackage(data)
			if err != nil {
				t.Fatal(err)
			}
			if pkg.Manifest.Contributes.Providers[0].BaseURL != "" {
				t.Fatalf("%s baseUrl = %q, want empty", pkgName, pkg.Manifest.Contributes.Providers[0].BaseURL)
			}
		}
	})
}

// TestAllOfficialImagePluginsDeclareConsumedHostControls 永久门禁：
// 凡声明了非空 imageParameters 的图片协议插件，只要其 create / requestBindings 模板消费了
// request.aspectRatio / request.resolution / request.imageCount，必须在 imageParameters 中声明对应宿主控制参数，
// 且通用宿主尺寸参数不得被 models 白名单锁死在单一型号上导致同协议其余型号丢失规格设置。
func TestAllOfficialImagePluginsDeclareConsumedHostControls(t *testing.T) {
	dir := filepath.Dir(officialPluginPackageFile(t, "dashscope-qwen-image.yingce-plugin"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read plugin-packages: %v", err)
	}
	checked := 0
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "._") || !strings.HasSuffix(entry.Name(), ".yingce-plugin") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		pkg, err := ParsePluginPackage(data)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, provider := range pkg.Manifest.Contributes.Providers {
			if !slices.Contains(provider.Capabilities, CapabilityImage) || len(provider.ImageParameters) == 0 {
				continue
			}
			checked++
			createRaw, _ := json.Marshal(provider.Create)
			bindingsRaw, _ := json.Marshal(provider.RequestBindings)
			wire := string(createRaw) + string(bindingsRaw)

			byName := make(map[string]ImageParameter, len(provider.ImageParameters))
			hasUnrestrictedParam := false
			for _, p := range provider.ImageParameters {
				byName[p.Name] = p
				if len(p.Models) == 0 {
					hasUnrestrictedParam = true
				}
			}

			checks := []struct {
				ref  string
				name string
			}{
				{"request.aspectRatio", "size"},
				{"request.resolution", "imageResolution"},
				{"request.imageCount", "count"},
			}
			for _, check := range checks {
				if !strings.Contains(wire, check.ref) {
					continue
				}
				param, ok := byName[check.name]
				if !ok {
					t.Errorf("%s (%s) 模板引用了 %s，但 imageParameters 漏声明宿主参数 %q", entry.Name(), provider.ID, check.ref, check.name)
					continue
				}
				if hasUnrestrictedParam && len(param.Models) > 0 {
					t.Errorf("%s (%s) 宿主参数 %q 被 models=%v 锁死，会导致同协议其他型号丢失该规格配置", entry.Name(), provider.ID, check.name, param.Models)
				}
			}
		}
	}
	if checked < 18 {
		t.Fatalf("expected at least 18 parameterized image providers, got %d", checked)
	}
}

func TestUpgradedImagePluginsEndToEndContracts(t *testing.T) {
	ctx := context.Background()

	t.Run("dashscope-qwen-image 对 qwen-image-3.0 暴露 size/imageResolution/count 并精确映射像素", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "dashscope-qwen-image.yingce-plugin", "dashscope-qwen-image")
		resolved, err := ResolveImageParameters(adapter.Metadata().ImageParameters, nil, "qwen-image-3.0")
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(resolved))
		for _, p := range resolved {
			names = append(names, p.Name)
		}
		for _, want := range []string{"size", "imageResolution", "count", "promptExtend", "negativePrompt", "seed"} {
			if !slices.Contains(names, want) {
				t.Fatalf("resolved parameters %v missing %q", names, want)
			}
		}
		create, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Capability:      CapabilityImage,
			Model:           "qwen-image-3.0",
			Prompt:          "水墨山水",
			AspectRatio:     "1536x864",
			Resolution:      "1k",
			ImageCount:      2,
			ImageParameters: map[string]any{"size": "1536x864", "imageResolution": "1k", "count": 2, "promptExtend": true},
		}})
		if err != nil {
			t.Fatal(err)
		}
		params, _ := manifestTestBody(t, create)["parameters"].(map[string]any)
		if params["size"] != "1536*864" || params["n"] != float64(2) {
			t.Fatalf("parameters = %#v", params)
		}
	})

	t.Run("dashscope-wanx-image 自动将 WxH 像素尺寸转换为百炼星号格式 W*H", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "dashscope-wanx-image.yingce-plugin", "dashscope-wanx-image")
		create, err := adapter.BuildCreate(ctx, RequestContext{Request: GenerationRequest{
			Capability:      CapabilityImage,
			Model:           "wan2.6-image",
			Prompt:          "霓虹雨夜",
			AspectRatio:     "1360x1024",
			Resolution:      "1k",
			ImageCount:      2,
			ImageParameters: map[string]any{"size": "1360x1024", "imageResolution": "1k", "count": 2},
		}})
		if err != nil {
			t.Fatal(err)
		}
		params, _ := manifestTestBody(t, create)["parameters"].(map[string]any)
		if params["size"] != "1360*1024" || params["n"] != float64(2) {
			t.Fatalf("wanx parameters = %#v", params)
		}
	})

	t.Run("volcengine-ark-image 非 5.5 型号同样完整保留 size 与 imageResolution 矩阵能力", func(t *testing.T) {
		adapter := officialPackageAdapter(t, "volcengine-ark-seedream.yingce-plugin", "volcengine-ark-image")
		resolved, err := ResolveImageParameters(adapter.Metadata().ImageParameters, nil, "doubao-seedream-4.5")
		if err != nil {
			t.Fatal(err)
		}
		hasSize, hasRes, hasLayer := false, false, false
		for _, p := range resolved {
			switch p.Name {
			case "size":
				hasSize = true
			case "imageResolution":
				hasRes = true
			case "layerDecomposition":
				hasLayer = true
			}
		}
		if !hasSize || !hasRes {
			t.Fatalf("doubao-seedream-4.5 lost host size/imageResolution: %#v", resolved)
		}
		if hasLayer {
			t.Fatalf("doubao-seedream-4.5 should not receive 5.5-only layerDecomposition")
		}
	})
}
