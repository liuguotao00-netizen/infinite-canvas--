package protocol

import (
	"os"
	"reflect"
	"testing"
)

func TestBindDeclaredVideoExtensionsAcrossOfficialPlugins(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }
	cases := []struct {
		pkgFile     string
		providerID  string
		wantKey     string
		wantFormat  bool
		wantCamera  bool
		wantLastFrm bool
	}{
		{"minimax-hailuo-video-v2.yingce-plugin", "minimax-video", "prompt_optimizer", false, false, false},
		{"dashscope-wan3-video.yingce-plugin", "dashscope-wan3-video", "prompt_extend", false, false, false},
		{"dashscope-happywan-video.yingce-plugin", "dashscope-happywan-video", "", true, false, true},
		{"volcengine-ark-seedance-25.yingce-plugin", "volcengine-ark-seedance-25", "", true, false, true},
		{"volcengine-ark-seedance.yingce-plugin", "volcengine-ark-video", "", false, true, true},
	}

	for _, tc := range cases {
		t.Run(tc.providerID, func(t *testing.T) {
			raw, err := os.ReadFile(officialPluginPackageFile(t, tc.pkgFile))
			if err != nil {
				t.Skipf("official package %s not present: %v", tc.pkgFile, err)
			}
			pkg, err := ParsePluginPackage(raw)
			if err != nil {
				t.Fatalf("ParsePluginPackage: %v", err)
			}
			adapters, err := LoadInstalledProviders(pkg.ManifestRaw)
			if err != nil {
				t.Fatalf("LoadInstalledProviders: %v", err)
			}
			var meta Metadata
			found := false
			for _, adapter := range adapters {
				if adapter.Metadata().ID == tc.providerID {
					meta = adapter.Metadata()
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("provider %s not found in %s", tc.providerID, tc.pkgFile)
			}
			req := GenerationRequest{Capability: CapabilityVideo, InterfaceType: tc.providerID}
			BindDeclaredVideoExtensions(&req, meta, VideoExtensionValues{
				PromptExtend:    boolPtr(true),
				OutputFormat:    "mov",
				CameraFixed:     boolPtr(true),
				ReturnLastFrame: boolPtr(true),
			})
			opts := req.ProviderOptions[tc.providerID]
			if tc.wantKey != "" {
				if got, ok := opts[tc.wantKey]; !ok || got != true {
					t.Fatalf("expected %s=true, got opts=%#v", tc.wantKey, opts)
				}
			} else {
				for _, k := range promptExtendCandidateKeys() {
					if _, exists := opts[k]; exists {
						t.Fatalf("unexpected prompt extend key %s in opts=%#v", k, opts)
					}
				}
			}
			if _, ok := opts["output_format"]; ok != tc.wantFormat {
				t.Fatalf("output_format present=%v want=%v (opts=%#v)", ok, tc.wantFormat, opts)
			}
			if _, ok := opts["camera_fixed"]; ok != tc.wantCamera {
				t.Fatalf("camera_fixed present=%v want=%v (opts=%#v)", ok, tc.wantCamera, opts)
			}
			if _, ok := opts["return_last_frame"]; ok != tc.wantLastFrm {
				t.Fatalf("return_last_frame present=%v want=%v (opts=%#v)", ok, tc.wantLastFrm, opts)
			}
		})
	}
}

func TestDisallowsAudioWithoutVisualDetectedFromManifest(t *testing.T) {
	for _, tc := range []struct {
		pkgFile    string
		providerID string
		want       bool
	}{
		{"volcengine-ark-seedance.yingce-plugin", "volcengine-ark-video", true},
		{"volcengine-ark-agent-plan-seedance.yingce-plugin", "volcengine-ark-agent-plan-video", true},
		{"dashscope-wan3-video.yingce-plugin", "dashscope-wan3-video", false},
	} {
		raw, err := os.ReadFile(officialPluginPackageFile(t, tc.pkgFile))
		if err != nil {
			t.Skipf("official package %s not present: %v", tc.pkgFile, err)
		}
		pkg, err := ParsePluginPackage(raw)
		if err != nil {
			t.Fatalf("ParsePluginPackage: %v", err)
		}
		adapters, err := LoadInstalledProviders(pkg.ManifestRaw)
		if err != nil {
			t.Fatalf("LoadInstalledProviders: %v", err)
		}
		for _, adapter := range adapters {
			if adapter.Metadata().ID == tc.providerID {
				if got := adapter.Metadata().DisallowsAudioWithoutVisual; got != tc.want {
					t.Fatalf("%s DisallowsAudioWithoutVisual = %v, want %v", tc.providerID, got, tc.want)
				}
			}
		}
	}
}

func TestBindDeclaredImageResponseFormat(t *testing.T) {
	meta := Metadata{
		ID:                         "grok-image",
		DeclaredProviderOptionKeys: []string{"response_format"},
	}
	req := GenerationRequest{Capability: CapabilityImage, InterfaceType: "grok-image"}
	BindDeclaredImageResponseFormat(&req, meta, "b64_json")
	if got := req.ProviderOptions["grok-image"]["response_format"]; got != "b64_json" {
		t.Fatalf("response_format = %#v, want b64_json", got)
	}
	BindDeclaredImageResponseFormat(&req, meta, "")
	if _, exists := req.ProviderOptions["grok-image"]; exists {
		t.Fatalf("empty response_format should clear empty namespace, got %#v", req.ProviderOptions)
	}

	otherMeta := Metadata{ID: "plain-image"}
	req2 := GenerationRequest{Capability: CapabilityImage, InterfaceType: "plain-image"}
	BindDeclaredImageResponseFormat(&req2, otherMeta, "url")
	if len(req2.ProviderOptions) != 0 {
		t.Fatalf("undeclared provider should not receive response_format, got %#v", req2.ProviderOptions)
	}
}

func TestPrefersPublicMediaURLsDetectedFromManifest(t *testing.T) {
	cases := []struct {
		pkgFile     string
		providerID  string
		wantRequire bool
		wantPrefer  bool
	}{
		{"volcengine-ark-seedance.yingce-plugin", "volcengine-ark-video", true, true},
		{"minimax-hailuo-video-v2.yingce-plugin", "minimax-video", true, true},
		{"xai-grok-images.yingce-plugin", "grok-image", false, true},
		{"volcengine-ark-seedream.yingce-plugin", "volcengine-ark-image", false, true},
		{"openai-chat-completions.yingce-plugin", "chat-completion", false, true},
		{"anthropic-messages.yingce-plugin", "claude-api", false, true},
		{"google-gemini-image.yingce-plugin", "gemini-image", false, false},
		{"openai-images.yingce-plugin", "openai-image", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.providerID, func(t *testing.T) {
			raw, err := os.ReadFile(officialPluginPackageFile(t, tc.pkgFile))
			if err != nil {
				t.Skipf("official package %s not present: %v", tc.pkgFile, err)
			}
			pkg, err := ParsePluginPackage(raw)
			if err != nil {
				t.Fatalf("ParsePluginPackage: %v", err)
			}
			adapters, err := LoadInstalledProviders(pkg.ManifestRaw)
			if err != nil {
				t.Fatalf("LoadInstalledProviders: %v", err)
			}
			for _, adapter := range adapters {
				if adapter.Metadata().ID == tc.providerID {
					meta := adapter.Metadata()
					if meta.RequiresPublicMediaURLs != tc.wantRequire || meta.PrefersPublicMediaURLs != tc.wantPrefer {
						t.Fatalf("%s require=%v prefer=%v, want require=%v prefer=%v",
							tc.providerID, meta.RequiresPublicMediaURLs, meta.PrefersPublicMediaURLs, tc.wantRequire, tc.wantPrefer)
					}
					return
				}
			}
			t.Fatalf("provider %s not found in %s", tc.providerID, tc.pkgFile)
		})
	}
}

func TestExtractDeclaredProviderOptionKeysIncludesPathContentTypeAndHyphen(t *testing.T) {
	provider := ManifestProvider{
		ID: "demo-video",
		Create: ManifestOperation{
			Path:                "/v1/{{providerOptions.demo-video.path-version}}/generate",
			ContentTypeTemplate: map[string]any{"$concat": []any{"application/", "{{providerOptions.demo-video.ct-variant}}"}},
			Headers:             map[string]any{"X-Mode": "{{providerOptions.demo-video.x-custom-mode}}"},
			Body:                map[string]any{"prompt_extend": "{{providerOptions.demo-video.prompt_extend}}"},
		},
		Validations: []ManifestValidation{
			{
				Assert:  "{{providerOptions.demo-video.forbidden-key}}",
				Message: "validations 中的键不得被误判为受支持选项",
			},
		},
	}

	got := extractDeclaredProviderOptionKeys(provider)
	want := []string{"ct-variant", "path-version", "prompt_extend", "x-custom-mode"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extractDeclaredProviderOptionKeys = %#v, want %#v", got, want)
	}
}
