package generation

import "testing"

func TestResolveModelCapabilityConfigUsesStored(t *testing.T) {
	raw := []byte(`{"version":1,"image":{"maxOutputs":2,"size":{"default":"16:9"}}}`)
	profile, err := ResolveModelCapabilityConfig("image", raw)
	if err != nil {
		t.Fatal(err)
	}
	if profile == nil || profile.Image == nil || profile.Image.MaxOutputs != 2 {
		t.Fatalf("expected stored maxOutputs=2, got %#v", profile)
	}
	if profile.Image.Size.Default != "16:9" {
		t.Fatalf("expected size default 16:9, got %q", profile.Image.Size.Default)
	}
}

func TestResolveWorkflowProviderRequiresWorkflowContract(t *testing.T) {
	profile, err := ResolveModelCapabilityConfigForProtocol("runninghub-workflow-image", "image", []byte(`{"version":1,"workflow":{"kind":"workflow"}}`), "wf-1")
	if err != nil || profile == nil || profile.Workflow == nil || profile.Image != nil {
		t.Fatalf("workflow image contract = %#v err=%v", profile, err)
	}
	if _, err := ResolveModelCapabilityConfigForProtocol("runninghub-workflow-image", "image", []byte(`{"version":1}`), "wf-1"); err == nil {
		t.Fatal("missing workflow contract must fail")
	}
	if _, err := ResolveModelCapabilityConfigForProtocol("runninghub-workflow-image", "video", []byte(`{"version":1,"workflow":{"kind":"workflow"}}`), "wf-1"); err == nil {
		t.Fatal("capability mismatch must fail")
	}
	audio, err := ResolveModelCapabilityConfigForProtocol("comfyui-workflow-audio", "audio", []byte(`{"workflow":{"kind":"app"}}`), "app-1")
	if err != nil || audio == nil || audio.Workflow == nil || audio.Workflow.Kind != "app" {
		t.Fatalf("audio workflow = %#v err=%v", audio, err)
	}
	if _, err := ResolveModelCapabilityConfigForProtocol("runninghub-workflow-image", "image", []byte(`{"workflow":{"kind":"workflow"}}`), " "); err == nil {
		t.Fatal("missing workflow identity must fail")
	}
}

func TestResolveModelCapabilityConfigRejectsEmpty(t *testing.T) {
	_, err := ResolveModelCapabilityConfig("video", nil)
	if err == nil {
		t.Fatal("empty capability config must fail")
	}
}

func TestResolveModelCapabilityConfigRejectsVersionOnlyContract(t *testing.T) {
	empty := []byte(`{"version":1}`)
	for _, capability := range []string{"text", "image", "video"} {
		if _, err := ResolveModelCapabilityConfigForProtocol("openai-generic", capability, empty, "model"); err == nil {
			t.Fatalf("%s with version-only JSON must fail", capability)
		}
	}
}

func TestAttachCapabilityToInputFillsDefaults(t *testing.T) {
	input := &Input{Mode: "video", Config: Config{}}
	AttachCapabilityToInput(input, DefaultModelCapabilityConfig("video"))
	if input.Config.VideoSeconds != "5" {
		t.Fatalf("video seconds = %q", input.Config.VideoSeconds)
	}
	if input.Config.VQuality != "720p" {
		t.Fatalf("vquality = %q", input.Config.VQuality)
	}
	if input.VideoCapability == nil {
		t.Fatal("expected VideoCapability attached")
	}
}

func TestDefaultModelCapabilityConfigForProtocol(t *testing.T) {
	profile := DefaultModelCapabilityConfigForProtocol("volcengine-ark-video", "video", "doubao-seedance-2-0-260128")
	if profile == nil || profile.Video == nil || profile.Video.Duration.Selection != "range" || profile.Video.Duration.Min != 4 || profile.Video.Duration.Max != 15 || profile.Video.Duration.Default != 5 {
		t.Fatalf("expected volcengine-ark-video official preset, got %#v", profile)
	}
	generic := DefaultModelCapabilityConfigForProtocol("gemini-veo", "video", "veo-3")
	if generic == nil || generic.Video == nil || generic.Video.Duration.Selection != "enum" || generic.Video.Duration.Default != 6 {
		t.Fatalf("expected gemini-veo duration contract, got %#v", generic)
	}
	_, err := ResolveModelCapabilityConfigForProtocol("openai-image", "image", nil, "gpt-image")
	if err == nil {
		t.Fatal("empty capability config must fail at resolve")
	}
	defaults := DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image")
	if defaults == nil || defaults.Image == nil || defaults.Image.MaxOutputs != 15 || len(defaults.Image.Size.Presets) == 0 {
		t.Fatalf("expected openai-image admin default, got %#v", defaults)
	}
	gemini := DefaultImageCapabilityConfig("gemini-image", "gemini")
	if gemini.MaxOutputs != 4 || gemini.Size.Parameter != "aspect_ratio" || !gemini.ResolutionUsesQuality {
		t.Fatalf("expected gemini-image contract, got %#v", gemini)
	}
}
