package protocol

import (
	"context"
	"os"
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
