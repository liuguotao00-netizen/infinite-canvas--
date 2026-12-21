package application

import (
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

func TestWorkflowDraftModelSelectsEnabledTextModel(t *testing.T) {
	capability := ""
	svc := New(nil, Deps{
		ListEnabledModels: func(_ *gorm.DB, gotCapability string) ([]string, error) {
			capability = gotCapability
			return []string{"m-text"}, nil
		},
	})
	model, err := svc.workflowDraftModel(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if model != "m-text" || capability != "text" {
		t.Fatalf("model=%q capability=%q", model, capability)
	}
	if explicit, err := svc.workflowDraftModel(nil, "requested-model"); err != nil || explicit != "requested-model" {
		t.Fatalf("explicit model=%q err=%v", explicit, err)
	}
}

func TestWorkflowDraftModelRequiresEnabledTextModel(t *testing.T) {
	svc := New(nil, Deps{
		ListEnabledModels: func(*gorm.DB, string) ([]string, error) { return nil, nil },
		LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
			t.Fatal("未配置文本模型时不得回退到未按能力过滤的渠道模型")
			return nil, nil
		},
	})
	if _, err := svc.workflowDraftModel(nil, ""); err == nil {
		t.Fatal("expected missing text model error")
	}
}
