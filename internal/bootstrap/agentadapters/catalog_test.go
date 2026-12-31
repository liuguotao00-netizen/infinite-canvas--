package agentadapters

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

func TestVideoDurationConstraintFromSelectedVideoModel(t *testing.T) {
	channelCandidate := &channelssvc.AgentMediaCandidate{
		Selection: channelssvc.AgentMediaModelSelection{Kind: "channel", ChannelID: "ch-1", ModelKey: "video-1"},
		ChannelConfig: &channelssvc.ModelCapabilityConfig{
			Version: 1,
			Video: &channelssvc.VideoCapabilityConfig{
				Duration: channelssvc.VideoDurationConfig{Selection: "enum", Values: []int{4, 6, 8}, Default: 6},
			},
		},
	}
	constraint := channelssvc.VideoDurationConstraintForCandidate(channelCandidate)
	if constraint == nil || constraint["supported"] != true || constraint["selection"] != "enum" || constraint["default"] != 6 {
		t.Fatalf("channel video duration constraint = %#v", constraint)
	}
	values, _ := constraint["values"].([]any)
	if len(values) != 3 {
		t.Fatalf("expected allowed durations, got %#v", constraint["values"])
	}

	minVal, maxVal, stepVal := float64(5), float64(10), float64(1)
	logicalCandidate := &channelssvc.AgentMediaCandidate{
		Selection: channelssvc.AgentMediaModelSelection{Kind: "logical", LogicalModelID: "lm-1"},
		LogicalSpec: &channelssvc.CapabilitySpec{
			Capability: "video",
			Options: map[string]channelssvc.OptionConstraint{
				"videoSeconds": {Min: &minVal, Max: &maxVal, Step: &stepVal},
			},
		},
	}
	rangeConstraint := channelssvc.VideoDurationConstraintForCandidate(logicalCandidate)
	if rangeConstraint == nil || rangeConstraint["supported"] != true || rangeConstraint["selection"] != "range" || rangeConstraint["min"] != 5 || rangeConstraint["max"] != 10 || rangeConstraint["step"] != 1 {
		t.Fatalf("logical video duration constraint = %#v", rangeConstraint)
	}
	if got := channelssvc.VideoDurationConstraintForCandidate(&channelssvc.AgentMediaCandidate{
		Selection: channelssvc.AgentMediaModelSelection{Kind: "logical"},
	}); got != nil {
		t.Fatalf("unexpected duration constraint without declaration: %#v", got)
	}
}

// TestCatalogAdapterPropagatesDatabaseErrors 回归 W4-04/W4-05：
// ListMediaModels 与 PreflightMedia 遭遇数据库异常时必须显式向上透传错误，绝不可静默返回空列表。
func TestCatalogAdapterPropagatesDatabaseErrors(t *testing.T) {
	db := testdb.OpenTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// 关闭底层连接池制造确定性数据库读取失败。
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	chSvc, err := channelsapp.New(db, channelsapp.Deps{})
	if err != nil {
		t.Fatalf("channelsapp.New: %v", err)
	}
	adapter := CatalogAdapter{
		Channels: chSvc,
	}
	if _, err := adapter.ListMediaModels(context.Background(), "u1", "image", "", "", nil); err == nil {
		t.Fatal("ListMediaModels must propagate database error instead of returning empty list")
	}
	if _, err := adapter.PreflightMedia(context.Background(), "u1", map[string]any{"mode": "image"}); err == nil {
		t.Fatal("PreflightMedia must propagate database error instead of swallowing it")
	} else if errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error type: %v", err)
	}
}
