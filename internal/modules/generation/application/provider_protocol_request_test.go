package application

import (
	generationsvc "mfncanvas/internal/modules/generation/service"

	channelsservice "mfncanvas/internal/modules/channels/service"
	"strings"
	"testing"
)

func TestProtocolRequestFromInputDropsEnvelopeFields(t *testing.T) {
	raw := `{
		"mode": "image",
		"prompt": "a cat",
		"references": [],
		"priceRevision": 7,
		"capabilityOptions": {"size": "1024*1024", "transparentBackground": "true"},
		"config": {
			"model": "qwen-image-3.0-pro",
			"interfaceType": "dashscope-qwen-image",
			"size": "1024*1024",
			"count": "1",
			"transparentBackground": "true",
			"imageParameters": {"size": "1024*1024", "count": 1}
		}
	}`
	input, err := generationsvc.GenerationInputFromTaskJSON(raw, "image")
	if err != nil {
		t.Fatal(err)
	}
	input.ImageCapability = &channelsservice.ImageCapabilityConfig{Parameters: dashscopeLikeImageParameters()}
	if err := ApplyImageParameterValues(&input); err != nil {
		t.Fatalf("dashscope-like apply: %v", err)
	}
	request := protocolRequestFromInput(input)
	for _, key := range []string{"references", "priceRevision", "capabilityOptions", "transparentBackground"} {
		if _, ok := request.ImageParameters[key]; ok {
			t.Fatalf("ImageParameters contains %s: %#v", key, request.ImageParameters)
		}
	}
	if request.ImageParameters["count"] == nil {
		t.Fatalf("count missing: %#v", request.ImageParameters)
	}
	if _, ok := request.ImageParameters["size"]; ok {
		t.Fatalf("size must stay on aspect ratio, got %#v", request.ImageParameters)
	}

	input.ImageParameters["transparentBackground"] = "true"
	err = ApplyImageParameterValues(&input)
	if err == nil {
		t.Fatal("undeclared transparentBackground should fail")
	}
	message := err.Error()
	if !strings.Contains(message, "transparentBackground") || !strings.Contains(message, "未启用参数") {
		t.Fatalf("error = %q, want a clean undeclared-parameter error", message)
	}
	if strings.Contains(message, "references") || strings.Contains(message, "capabilityOptions") || strings.Contains(message, "priceRevision") {
		t.Fatalf("error leaked admission envelope: %s", message)
	}
}

func dashscopeLikeImageParameters() []channelsservice.ImageProtocolParameter {
	return []channelsservice.ImageProtocolParameter{
		{Name: "size", Label: "尺寸", Type: "string", Binding: "aspectRatio", Encoding: "pixels", Values: []any{"1024*1024", "960*1280"}},
		{Name: "count", Label: "数量", Type: "integer", Binding: "imageCount"},
	}
}
