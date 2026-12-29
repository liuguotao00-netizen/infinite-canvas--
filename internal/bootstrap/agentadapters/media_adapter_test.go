package agentadapters

import (
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestBuildGeneratedMediaAssetPayloadSatisfiesFrontendContract(t *testing.T) {
	t.Run("image includes required tags, coverUrl, positive dimensions, bytes and mimeType", func(t *testing.T) {
		payload, err := buildGeneratedMediaAssetPayload(agentdto.MediaAssetRequest{
			UserID:     "u1",
			Kind:       "image",
			Title:      "主图03",
			StorageKey: "resource:res-img-1",
			TaskID:     "task-1",
		})
		if err != nil || payload == nil {
			t.Fatalf("unexpected err=%v payload=%+v", err, payload)
		}
		if payload["coverUrl"] != "/api/resources/res-img-1/file" {
			t.Fatalf("coverUrl = %#v", payload["coverUrl"])
		}
		tags, ok := payload["tags"].([]string)
		if !ok || len(tags) == 0 {
			t.Fatalf("tags must be non-empty string slice, got %#v", payload["tags"])
		}
		data, _ := payload["data"].(map[string]any)
		if data["dataUrl"] != "/api/resources/res-img-1/file" || data["width"] != 1024 || data["height"] != 1024 || data["bytes"] != int64(0) || data["mimeType"] != "image/png" {
			t.Fatalf("unexpected image data: %+v", data)
		}
	})

	t.Run("video includes string coverUrl, tags and non-negative dimensions even when upstream omits them", func(t *testing.T) {
		payload, err := buildGeneratedMediaAssetPayload(agentdto.MediaAssetRequest{
			UserID:     "u1",
			Kind:       "video",
			Title:      "口播视频",
			StorageKey: "resource:res-vid-1",
			Bytes:      11801920,
			MimeType:   "video/mp4",
			TaskID:     "task-2",
		})
		if err != nil || payload == nil {
			t.Fatalf("unexpected err=%v payload=%+v", err, payload)
		}
		if cover, ok := payload["coverUrl"].(string); !ok || cover != "" {
			t.Fatalf("video coverUrl must be string, got %#v", payload["coverUrl"])
		}
		if tags, ok := payload["tags"].([]string); !ok || len(tags) == 0 {
			t.Fatalf("video tags invalid: %#v", payload["tags"])
		}
		data, _ := payload["data"].(map[string]any)
		if data["url"] != "/api/resources/res-vid-1/file" || data["width"] != 0 || data["height"] != 0 || data["bytes"] != int64(11801920) || data["mimeType"] != "video/mp4" {
			t.Fatalf("unexpected video data: %+v", data)
		}
	})

	t.Run("audio includes string coverUrl, tags, bytes and audio mimeType fallback", func(t *testing.T) {
		payload, err := buildGeneratedMediaAssetPayload(agentdto.MediaAssetRequest{
			UserID:     "u1",
			Kind:       "audio",
			StorageKey: "resource:res-aud-1",
			MimeType:   "image/png", // 错误的 MIME 应自动修正为 audio/mpeg
		})
		if err != nil || payload == nil {
			t.Fatalf("unexpected err=%v payload=%+v", err, payload)
		}
		if _, ok := payload["coverUrl"].(string); !ok {
			t.Fatalf("audio coverUrl must be string, got %#v", payload["coverUrl"])
		}
		data, _ := payload["data"].(map[string]any)
		if data["url"] != "/api/resources/res-aud-1/file" || data["bytes"] != int64(0) || data["mimeType"] != "audio/mpeg" {
			t.Fatalf("unexpected audio data: %+v", data)
		}
	})
}
