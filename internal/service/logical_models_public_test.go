package service

import "testing"

func TestValidateQuoteIntentRejectsCapability(t *testing.T) {
	if err := validateQuoteIntent(ModelRequestIntent{Capability: "other"}); err == nil {
		t.Fatal("expected invalid capability")
	}
}

func TestValidateQuoteIntentDurationCount(t *testing.T) {
	err := validateQuoteIntent(ModelRequestIntent{
		Capability:                "video",
		Inputs:                    map[string]int{"video": 1},
		ReferenceVideoDurationsMs: []int64{1000, 2000},
	})
	if err == nil {
		t.Fatal("expected duration count mismatch")
	}
}

func TestQuoteRequestFromIntentVideoSeconds(t *testing.T) {
	req := quoteRequestFromIntent("user-1", ModelRequestIntent{
		Capability:                "video",
		Options:                   map[string]any{"videoSeconds": "6", "resolution": "720p"},
		Inputs:                    map[string]int{"image": 2, "video": 1},
		ReferenceVideoDurationsMs: []int64{2500},
	})
	if req.UserID != "user-1" || req.Quantity != 6 {
		t.Fatalf("quantity: %+v", req)
	}
	if req.ReferenceVideoCount != 1 || req.ReferenceVideoSeconds != 3 {
		t.Fatalf("reference video: %+v", req)
	}
	if req.ImageInputs != 2 {
		t.Fatalf("image inputs: %+v", req)
	}
	if req.Resolution != "720p" {
		t.Fatalf("resolution: %+v", req)
	}
}

func TestQuoteRequestFromIntentReferenceSecondsOption(t *testing.T) {
	req := quoteRequestFromIntent("user-1", ModelRequestIntent{
		Capability: "video",
		Options:    map[string]any{"seconds": 8, "referenceVideoSeconds": 15},
		Inputs:     map[string]int{"video": 2},
	})
	if req.Quantity != 8 || req.ReferenceVideoSeconds != 15 || req.ReferenceVideoCount != 2 {
		t.Fatalf("unexpected quote request: %+v", req)
	}
}
