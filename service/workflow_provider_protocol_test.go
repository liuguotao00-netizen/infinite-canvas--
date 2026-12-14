package service

import "testing"

func TestIsWorkflowProviderProtocol(t *testing.T) {
	for _, protocol := range []string{
		"runninghub-workflow-image",
		"runninghub-workflow-video",
		"runninghub-workflow-audio",
		"comfyui-workflow-image",
		"comfyui-workflow-video",
		"comfyui-workflow-audio",
	} {
		if !IsWorkflowProviderProtocol(protocol) {
			t.Fatalf("%s should be a workflow provider protocol", protocol)
		}
	}
	for _, protocol := range []string{"", "runninghub", "comfyui", "openai-image", "gemini-image"} {
		if IsWorkflowProviderProtocol(protocol) {
			t.Fatalf("%s should not be a workflow provider protocol", protocol)
		}
	}
	if got := WorkflowProviderProtocolForCapability("runninghub", "image"); got != "runninghub-workflow-image" {
		t.Fatalf("runninghub image = %q", got)
	}
	if got := WorkflowProviderProtocolForCapability("comfyui", "audio"); got != "comfyui-workflow-audio" {
		t.Fatalf("comfyui audio = %q", got)
	}
	if got := WorkflowProviderProtocolForCapability("openai", "image"); got != "" {
		t.Fatalf("unknown provider = %q", got)
	}
	if got := WorkflowProviderProtocolForCapability("runninghub", "text"); got != "" {
		t.Fatalf("text capability = %q", got)
	}
}

func TestCanonicalizeAcceptsRunningHubWorkflowImage(t *testing.T) {
	got, err := CanonicalizeChannelModelProtocolForSave(" runninghub-workflow-image ", "image")
	if err != nil {
		t.Fatal(err)
	}
	if got != "runninghub-workflow-image" {
		t.Fatalf("canonical = %q", got)
	}
	got, err = CanonicalizeChannelModelProtocolForSave("comfyui-workflow-video", "video")
	if err != nil || got != "comfyui-workflow-video" {
		t.Fatalf("comfy video = %q err=%v", got, err)
	}
	if _, err := CanonicalizeChannelModelProtocolForSave("runninghub-workflow-image", "video"); err == nil {
		t.Fatal("capability mismatch must fail")
	}
	if _, err := CanonicalizeChannelModelProtocolForSave("runninghub-workflow-image", "audio"); err == nil {
		t.Fatal("audio mismatch must fail")
	}
}
