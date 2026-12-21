package service

import (
	channelsservice "mfncanvas/internal/modules/channels/service"

	"context"

	"mfncanvas/internal/shared/protocol"
	"strings"
	"testing"
)

func TestResolveReferenceMediaTransport(t *testing.T) {
	channel := &channelsservice.ReferenceMediaTransport{Image: "url", Audio: "inherit", Video: "base64"}
	override := &channelsservice.ReferenceMediaTransport{Image: "inherit", Audio: "base64", Video: "protocol"}
	got := ResolveReferenceMediaTransport(channel, override)
	if got.Image != "url" || got.Audio != "base64" || got.Video != "" {
		t.Fatalf("resolved = %#v", got)
	}
	if _, err := NormalizeReferenceMediaTransport(&channelsservice.ReferenceMediaTransport{Image: "ftp"}); err == nil {
		t.Fatal("expected invalid transport")
	}
}

func TestValidateMediaTransportRequestRejectsFiles(t *testing.T) {
	input := channelsservice.Input{
		Mode:            "image",
		Config:          channelsservice.Config{ResolvedMediaTransport: channelsservice.ReferenceMediaTransport{Image: "url"}},
		ReferenceImages: []channelsservice.Media{{URL: "https://cdn.example.com/a.png"}},
	}
	if err := ValidateMediaTransportRequest(protocol.RequestSpec{ContentType: "application/json"}, input); err != nil {
		t.Fatal(err)
	}
	if err := ValidateMediaTransportRequest(protocol.RequestSpec{ContentType: "multipart/form-data", Files: []protocol.RequestFilePart{{Name: "image"}}}, input); err == nil {
		t.Fatal("expected multipart rejection")
	}
	if err := ValidateReferenceTransportProtocol(context.Background(), input); err == nil {
		t.Fatal("expected missing protocol adapter")
	}
}

func TestCompileCanvasPromptSkipsVideo(t *testing.T) {
	video := channelsservice.Input{
		Mode: "video", Prompt: "shot {{name}}",
		Metadata: map[string]interface{}{
			"promptTemplateOperation": promptOperationStoryboardFirstFrame,
			"promptTemplateVariables": map[string]interface{}{"name": "rain", "continuityFromPreviousShot": "door"},
		},
	}
	if err := CompileCanvasPrompt(&video); err != nil {
		t.Fatal(err)
	}
	if video.Prompt != "shot {{name}}" {
		t.Fatalf("video prompt = %q", video.Prompt)
	}
	image := channelsservice.Input{
		Mode: "image", Prompt: "frame {{name}}",
		Metadata: video.Metadata,
	}
	if err := CompileCanvasPrompt(&image); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(image.Prompt, "frame rain") || !strings.Contains(image.Prompt, "承接上镜：door") {
		t.Fatalf("image prompt = %q", image.Prompt)
	}
}
