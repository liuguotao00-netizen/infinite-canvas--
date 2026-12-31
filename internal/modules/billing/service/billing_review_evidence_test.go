package service

import (
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/taskreview"
)

func TestHasDirectSettlementEvidenceMatchesManualSettlementAmount(t *testing.T) {
	cases := []struct {
		name      string
		order     billingdto.BillingOrder
		task      *taskreview.Snapshot
		wantEvid  bool
		wantNoArg bool
	}{
		{
			name: "fixed_request with positive reserved has evidence",
			order: billingdto.BillingOrder{
				ID:                         "o-fixed",
				Status:                     billingdto.BillingStatusUncertain,
				BillingMode:                billingdto.BillingModeFixedRequest,
				ReservedAmountMicrocredits: 1_000_000,
			},
			wantEvid:  true,
			wantNoArg: true,
		},
		{
			name: "token order with task evidence json but no usage must require manual input",
			order: billingdto.BillingOrder{
				ID:                         "o-token-empty",
				Status:                     billingdto.BillingStatusUncertain,
				BillingMode:                billingdto.BillingModeToken,
				Capability:                 "text",
				Quantity:                   1,
				ReservedAmountMicrocredits: 2_000_000,
				UsageAvailable:             false,
			},
			task:      &taskreview.Snapshot{ID: "t-1", Status: "failed", SettlementEvidenceJSON: `{"summary":"timeout"}`},
			wantEvid:  false,
			wantNoArg: false,
		},
		{
			name: "per_second order with quantity but UsageAvailable=false must require durationMs",
			order: billingdto.BillingOrder{
				ID:                         "o-sec-empty",
				Status:                     billingdto.BillingStatusUncertain,
				BillingMode:                billingdto.BillingModePerSecond,
				Capability:                 "video",
				Quantity:                   5,
				ReservedAmountMicrocredits: 5_000_000,
				UsageAvailable:             false,
			},
			task:      &taskreview.Snapshot{ID: "t-2", Status: "failed", SettlementEvidenceJSON: `{"providerSubmitted":true}`},
			wantEvid:  false,
			wantNoArg: false,
		},
		{
			name: "token order with UsageAvailable and positive ActualAmountMicrocredits allows no-arg settle",
			order: billingdto.BillingOrder{
				ID:                         "o-token-actual",
				Status:                     billingdto.BillingStatusUncertain,
				BillingMode:                billingdto.BillingModeToken,
				Capability:                 "text",
				ReservedAmountMicrocredits: 2_000_000,
				ActualAmountMicrocredits:   1_500_000,
				UsageAvailable:             true,
			},
			wantEvid:  true,
			wantNoArg: true,
		},
		{
			name: "image_usage with ImageUsageJSON allows no-arg settle",
			order: billingdto.BillingOrder{
				ID:                         "o-img-usage",
				Status:                     billingdto.BillingStatusUncertain,
				BillingMode:                billingdto.BillingModeImageUsage,
				Capability:                 "image",
				ReservedAmountMicrocredits: 3_000_000,
				ActualAmountMicrocredits:   2_500_000,
				ImageUsageJSON:             `{"outputs":1}`,
			},
			wantEvid:  true,
			wantNoArg: true,
		},
		{
			name: "image_usage without ImageUsageJSON requires manual input",
			order: billingdto.BillingOrder{
				ID:                         "o-img-missing",
				Status:                     billingdto.BillingStatusUncertain,
				BillingMode:                billingdto.BillingModeImageUsage,
				Capability:                 "image",
				ReservedAmountMicrocredits: 3_000_000,
				UsageAvailable:             true,
				ActualAmountMicrocredits:   2_500_000,
			},
			wantEvid:  false,
			wantNoArg: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := HasDirectSettlementEvidence(&tc.order)
			if got != tc.wantEvid {
				t.Fatalf("HasDirectSettlementEvidence = %v, want %v", got, tc.wantEvid)
			}
			decision := decideBillingReview(&tc.order, tc.task)
			if decision.EvidenceAvailable != tc.wantEvid {
				t.Fatalf("decideBillingReview.EvidenceAvailable = %v, want %v", decision.EvidenceAvailable, tc.wantEvid)
			}
			orderCopy := tc.order
			_, err := manualSettlementAmount(&orderCopy, AdminSettlementEvidenceRequest{Note: "review"})
			if tc.wantNoArg && err != nil {
				t.Fatalf("expected no-arg manualSettlementAmount to succeed, got %v", err)
			}
			if !tc.wantNoArg && err == nil {
				t.Fatalf("expected no-arg manualSettlementAmount to return 400 when EvidenceAvailable=false")
			}
		})
	}
}

func TestStaleDirectOrderUncertainReasonCoversAllDirectScenes(t *testing.T) {
	if got := staleDirectOrderUncertainReason(billingdto.SceneAgentDirectText); got != DirectTextStepStaleUncertainReason {
		t.Fatalf("agent_direct_text reason = %q", got)
	}
	if got := staleDirectOrderUncertainReason("voice_design"); got == "" || got == DirectTextStepStaleUncertainReason {
		t.Fatalf("voice_design reason = %q", got)
	}
	if got := staleDirectOrderUncertainReason("voice_clone"); got == "" || got == DirectTextStepStaleUncertainReason {
		t.Fatalf("voice_clone reason = %q", got)
	}
	if got := staleDirectOrderUncertainReason("custom_direct"); got == "" {
		t.Fatal("default direct scene reason must not be empty")
	}
}
