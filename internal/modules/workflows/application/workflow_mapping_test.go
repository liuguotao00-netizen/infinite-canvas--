package application

import (
	workflowssvc "mfncanvas/internal/modules/workflows/service"

	settingsdto "mfncanvas/internal/modules/settings/dto"

	"strings"
	"testing"
)

func TestResolveWorkflowFieldsAllowsWorkflowsWithoutPrompt(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Provider: "comfyui", Capability: "image", Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "seed", FieldType: "NUMBER", FieldValue: 42, Enabled: &enabled}}, WorkflowJSON: map[string]any{"1": map[string]any{"inputs": map[string]any{"seed": float64(1)}}}}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{})
	if err != nil || len(values) != 1 || values[0].Value != float64(42) {
		t.Fatalf("无提示词工作流应使用配置的字段值，values=%#v err=%v", values, err)
	}
}

func TestResolveWorkflowFieldsRequiredPrompt(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "text", Source: "prompt", Required: true, Enabled: &enabled}}}
	_, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{})
	if err == nil || !strings.Contains(err.Error(), "必填") {
		t.Fatalf("必填提示词缺失时应报错，err=%v", err)
	}
}

func TestResolveWorkflowFieldsMediaCannotBeReplacedByFieldValue(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "image", Source: "referenceImage", Enabled: &enabled}}}
	input := workflowssvc.WorkflowRunInput{ReferenceImages: []string{"data:image/png;base64,AQ=="}, FieldValues: map[string]any{"field:1:image": "https://example.com/other.png"}}
	values, err := ResolveWorkflowFields(entry, input)
	if err != nil || len(values) != 1 {
		t.Fatalf("素材映射应使用引用槽位，values=%#v err=%v", values, err)
	}
	media, ok := values[0].Value.(map[string]any)
	if !ok || media["mediaId"] != "image:0" {
		t.Fatalf("素材引用被任意字段值覆盖：%#v", values[0].Value)
	}
}

func TestResolveWorkflowFieldsRejectsUnmappedMedia(t *testing.T) {
	entry := WorkflowEntry{Provider: "comfyui"}
	_, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{ReferenceImages: []string{"data:image/png;base64,AQ=="}})
	if err == nil || !strings.Contains(err.Error(), "没有对应") {
		t.Fatalf("未配置的素材槽位不能静默丢弃，err=%v", err)
	}
}

func TestResolveWorkflowFieldsSkipsConnectedInput(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "2", FieldName: "image", FieldValue: "replacement", Enabled: &enabled}}, WorkflowJSON: map[string]any{"2": map[string]any{"inputs": map[string]any{"image": []any{"1", float64(0)}}}}}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{})
	if err != nil || len(values) != 0 {
		t.Fatalf("已连接的节点输入应保留原拓扑，values=%#v err=%v", values, err)
	}
}

func TestRunningHubManagementFieldsKeepFourImageSlots(t *testing.T) {
	workflow := map[string]any{
		"11": map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": "a.png"}},
		"12": map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": "b.png"}},
		"13": map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": "c.png"}},
		"15": map[string]any{"class_type": "LoadImage", "inputs": map[string]any{"image": "d.png"}},
		"14": map[string]any{"class_type": "RH_Image", "inputs": map[string]any{"aspectRatio": "9:16", "prompt": "", "resolution": "1k", "seed": float64(1), "skip_error": false}},
		"16": map[string]any{"class_type": "SaveImage", "inputs": map[string]any{"filename_prefix": "ComfyUI", "images": []any{"14", float64(0)}}},
	}
	fields := workflowssvc.DiscoverWorkflowFields(workflow, "image")
	enabled, imageOrder := 0, 0
	for _, field := range fields {
		if field.Enabled != nil && *field.Enabled {
			enabled++
		}
		if field.Source == "referenceImage" {
			imageOrder++
			if field.ImageOrder != imageOrder || field.SourceIndex != imageOrder-1 {
				t.Fatalf("图片素材槽位错误：%#v", field)
			}
		}
	}
	if len(fields) != 10 || enabled != 8 || imageOrder != 4 {
		t.Fatalf("字段/启用/素材数量不匹配：%d/%d/%d", len(fields), enabled, imageOrder)
	}
	entry := WorkflowEntry{Provider: "runninghub", Capability: "image", Fields: fields, WorkflowJSON: workflow}
	refs := []string{"data:image/png;base64,AQ==", "data:image/png;base64,AQ==", "data:image/png;base64,AQ==", "data:image/png;base64,AQ=="}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{Prompt: "测试", ReferenceImages: refs})
	if err != nil {
		t.Fatalf("四张图片必须全部映射：%v", err)
	}
	media := 0
	for _, value := range values {
		if _, ok := value.Value.(map[string]any); ok {
			media++
		}
	}
	if media != 4 {
		t.Fatalf("四张图片映射数量错误：%d", media)
	}
}

func TestResolveWorkflowFieldsSkipsRunningHubInternalInput(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Provider: "runninghub", Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "width", Source: "width", Enabled: &enabled}}, WorkflowJSON: map[string]any{"1": map[string]any{"class_type": "ImageResize+", "inputs": map[string]any{"width": float64(512)}}}}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{Size: "1024x1024"})
	if err != nil || len(values) != 0 {
		t.Fatalf("RunningHub 内部尺寸节点应保留原拓扑，values=%#v err=%v", values, err)
	}
}

func TestResolveWorkflowFieldsUsesFullAspectRatioOption(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "aspect_ratio", Source: "aspectRatio", Options: []any{"16:9 (Widescreen)", "9:16 (Portrait)"}, Enabled: &enabled}}}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{Size: "16:9-1k"})
	if err != nil || len(values) != 1 || values[0].Value != "16:9 (Widescreen)" {
		t.Fatalf("比例必须转成工作流枚举的完整值，values=%#v err=%v", values, err)
	}
}

func TestRunningHubProtocolFieldTranslations(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Provider: "runninghub", Capability: "image", Fields: []settingsdto.WorkflowFieldMapping{
		{NodeID: "1", ClassType: "ResolutionSelector", FieldName: "aspectRatio", Source: "aspectRatio", Enabled: &enabled},
		{NodeID: "2", FieldName: "width", Source: "width", Enabled: &enabled},
	}}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{Size: "9:16-1k"})
	if err != nil || len(values) != 2 || values[0].Value != "9:16 (Portrait Widescreen)" || values[1].Value != "1024" {
		t.Fatalf("RunningHub 比例和宽度未按原协议转换：values=%#v err=%v", values, err)
	}
	entry.Capability = "video"
	entry.Fields = []settingsdto.WorkflowFieldMapping{
		{NodeID: "1", FieldName: "resolution", Source: "vquality", Options: []any{"720p", "1080p"}, Enabled: &enabled},
		{NodeID: "2", FieldName: "duration", Source: "videoSeconds", Options: []any{"5s", "10s"}, Enabled: &enabled},
	}
	values, err = ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{VideoQuality: "720", VideoSeconds: "5"})
	if err != nil || len(values) != 2 || values[0].Value != "720p" || values[1].Value != "5s" {
		t.Fatalf("RunningHub 视频清晰度和时长未按工作流选项转换：values=%#v err=%v", values, err)
	}
}

func TestRunningHubRandomSeedIgnoresTestDefault(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Provider: "runninghub", Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "seed", FieldType: "NUMBER", FieldValue: 1, Min: 7, Max: 7, RandomEnabled: true, Enabled: &enabled}}}
	values, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{FieldValues: map[string]any{"field:1:seed": 999}})
	if err != nil || len(values) != 1 || values[0].Value != float64(7) {
		t.Fatalf("随机种子不应被测试画布默认值覆盖：values=%#v err=%v", values, err)
	}
}

func TestResolveWorkflowFieldsValidatesRangeOption(t *testing.T) {
	enabled := true
	entry := WorkflowEntry{Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "steps", FieldType: "NUMBER", FieldValue: 9, Options: []any{map[string]any{"range": map[string]any{"min": 2, "max": 8, "step": 2}}}, Enabled: &enabled}}}
	_, err := ResolveWorkflowFields(entry, workflowssvc.WorkflowRunInput{})
	if err == nil || !strings.Contains(err.Error(), "超出") {
		t.Fatalf("必须执行字段选项中的数值范围校验，err=%v", err)
	}
}
