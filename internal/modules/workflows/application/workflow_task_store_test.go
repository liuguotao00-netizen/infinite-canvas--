package application

import (
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
)

func TestComfyWorkflowPayloadMediaAndFieldValues(t *testing.T) {
	entry := WorkflowEntry{Capability: "image", Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "steps", Source: "count", FieldValue: 20}, {NodeID: "2", FieldName: "image", Source: "referenceImage"}, {NodeID: "3", FieldName: "mask", Source: "mask"}}}
	input := workflowssvc.WorkflowRunInput{FieldValues: map[string]any{"field:1:steps": 12}, ReferenceImages: []string{"https://example.com/ref.png"}, Mask: "data:image/png;base64,AQ=="}
	overrides, err := ResolveWorkflowFields(entry, input)
	if err != nil {
		t.Fatal(err)
	}
	payload := comfyWorkflowPayload(entry, input, overrides)
	fields := payload["workflowFields"].([]settingsdto.WorkflowFieldMapping)
	queuedOverrides := payload["workflowOverrides"].([]workflowssvc.WorkflowOverride)
	if fields[0].Source != "count" || fields[0].FieldValue != 20 || fields[1].Source != "referenceImage" || queuedOverrides[0].Value != 12 {
		t.Fatalf("Bridge 字段值或素材来源被错误改写：%#v", fields)
	}
	images := payload["referenceImages"].([]map[string]any)
	mask := payload["mask"].(map[string]any)
	if images[0]["url"] != "https://example.com/ref.png" || images[0]["dataUrl"] != nil || mask["id"] != "mask" || mask["dataUrl"] != "data:image/png;base64,AQ==" {
		t.Fatalf("Bridge 参考素材协议不匹配：images=%#v mask=%#v", images, mask)
	}
}

func TestWorkflowResultURLsReadsMediaOnly(t *testing.T) {
	urls, err := workflowResultURLs(`{"media":[{"mediaType":"image","dataUrl":"http://127.0.0.1:8189/outputs/0123456789abcdef"}]}`)
	if err != nil || len(urls) != 1 || urls[0] != "http://127.0.0.1:8189/outputs/0123456789abcdef" {
		t.Fatalf("Bridge 结果解析错误，urls=%#v err=%v", urls, err)
	}
	if urls, err := workflowResultURLs(`{"images":[{"url":"http://127.0.0.1:8189/outputs/legacy"}],"video":{"url":""}}`); err == nil || len(urls) != 0 {
		t.Fatalf("旧 Bridge images 结果不应再被接受，urls=%#v err=%v", urls, err)
	}
	if urls, err := workflowResultURLs(`{"url":"http://127.0.0.1:8189/outputs/root","urls":["http://127.0.0.1:8189/outputs/root"]}`); err == nil || len(urls) != 0 {
		t.Fatalf("根级 url/urls 不应再被接受，urls=%#v err=%v", urls, err)
	}
}
