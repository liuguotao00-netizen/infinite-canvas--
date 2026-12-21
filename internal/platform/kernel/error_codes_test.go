package kernel

import "testing"

func TestStatusForReasonPreservesLegacyHTTPStatuses(t *testing.T) {
	cases := map[ErrorReason]int{
		ReasonDailyUploadExceeded:        429,
		ReasonUploadSessionLimit:         429,
		ReasonUploadFileTooLarge:         400,
		ReasonUploadReservationExpired:   400,
		ReasonUploadFileTypeNotAllowed:   403,
		ReasonRedeemInvalid:              400,
		ReasonRedeemUsed:                 400,
		ReasonRedeemExpired:              400,
		ReasonRedeemBatchOnce:            400,
		ReasonUserGroupInUse:             400,
		ReasonMembershipGroupMissing:     400,
		ReasonAssetCountExceeded:         400,
		ReasonCanvasCountExceeded:        400,
		ReasonStructuredCapacityExceeded: 400,
		ReasonStructuredDataExceeded:     400,
		ReasonTaskDataExceeded:           400,
		ReasonTaskCountExceeded:          400,
		ReasonInsufficientPoolCredits:    402,
		ReasonChannelNotAllowed:          403,
		ReasonStorageCapacityExceeded:    403,
		ReasonStorageReadOnly:            403,
		ReasonStorageOffloadBudget:       503,
		ReasonCanvasResourcesMissing:     409,
		ReasonCanvasMediaAssetsPending:   400,
	}
	for reason, want := range cases {
		if got := StatusForReason(reason); got != want {
			t.Errorf("StatusForReason(%s)=%d want %d", reason, got, want)
		}
	}
}
