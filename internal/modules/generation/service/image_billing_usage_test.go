package service

import (
	"testing"

	generationdto "mfncanvas/internal/modules/generation/dto"
)

func TestBuildImageBillingUsagePreservesRealDimensionsOverAspectRatioSize(t *testing.T) {
	// 输入 size 为比例字符串 "16:9"，不得将产物中真实的 1920x1080 / 1024x1024 抹零成 0x0。
	task := &generationdto.Task{
		ID:        "task-img-ratio",
		Type:      "canvas_image",
		InputJSON: `{"config":{"size":"16:9","count":2}}`,
		ResultJSON: `{
			"mode":"image",
			"response":{"data":[{"url":"https://example.test/a.png","size":"1920x1080"},{"url":"https://example.test/b.png","width":1024,"height":1024}]},
			"media":[
				{"mediaType":"image","url":"https://example.test/a.png","width":1920,"height":1080},
				{"mediaType":"image","url":"https://example.test/b.png","width":1024,"height":1024}
			]
		}`,
	}
	usage := BuildImageBillingUsageFromTask(task, 2)
	if usage == nil || len(usage.Outputs) != 2 {
		t.Fatalf("usage = %#v", usage)
	}
	if usage.Outputs[0].Width != 1920 || usage.Outputs[0].Height != 1080 {
		t.Fatalf("output[0] dims = %dx%d, want 1920x1080", usage.Outputs[0].Width, usage.Outputs[0].Height)
	}
	if usage.Outputs[1].Width != 1024 || usage.Outputs[1].Height != 1024 {
		t.Fatalf("output[1] dims = %dx%d, want 1024x1024", usage.Outputs[1].Width, usage.Outputs[1].Height)
	}

	// 混合场景：第 0 张已有真实宽高 2048x1024，第 1 张宽高缺失（0）→ 仅第 1 张按合法 WxH 的 size 回退 512x512。
	mixed := &generationdto.Task{
		ID:        "task-img-mixed",
		Type:      "canvas_image",
		InputJSON: `{"config":{"size":"512x512","count":2}}`,
		ResultJSON: `{
			"mode":"image",
			"media":[
				{"mediaType":"image","url":"https://example.test/a.png","width":2048,"height":1024},
				{"mediaType":"image","url":"https://example.test/b.png"}
			]
		}`,
	}
	mixedUsage := BuildImageBillingUsageFromTask(mixed, 2)
	if mixedUsage == nil || len(mixedUsage.Outputs) != 2 {
		t.Fatalf("mixedUsage = %#v", mixedUsage)
	}
	if mixedUsage.Outputs[0].Width != 2048 || mixedUsage.Outputs[0].Height != 1024 {
		t.Fatalf("mixed output[0] = %dx%d, want 2048x1024", mixedUsage.Outputs[0].Width, mixedUsage.Outputs[0].Height)
	}
	if mixedUsage.Outputs[1].Width != 512 || mixedUsage.Outputs[1].Height != 512 {
		t.Fatalf("mixed output[1] = %dx%d, want 512x512", mixedUsage.Outputs[1].Width, mixedUsage.Outputs[1].Height)
	}

	// 上游 response.data[i].size 带有真实像素但 media 未带宽高、且输入 size="16:9" 时，仍应保留上游真实像素。
	fromResp := &generationdto.Task{
		ID:        "task-img-resp-size",
		Type:      "canvas_image",
		InputJSON: `{"config":{"size":"16:9","count":1}}`,
		ResultJSON: `{
			"mode":"image",
			"response":{"data":[{"url":"https://example.test/seedream.png","size":"1536x1536"}]},
			"media":[{"mediaType":"image","url":"https://example.test/seedream.png"}]
		}`,
	}
	respUsage := BuildImageBillingUsageFromTask(fromResp, 1)
	if respUsage == nil || len(respUsage.Outputs) != 1 || respUsage.Outputs[0].Width != 1536 || respUsage.Outputs[0].Height != 1536 {
		t.Fatalf("respUsage = %#v, want 1536x1536", respUsage)
	}
}
