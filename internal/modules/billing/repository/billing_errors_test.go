package repository

import (
	"errors"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/kernel"
)

func TestInsufficientPoolCreditsErrorIsBusinessError(t *testing.T) {
	cases := []struct {
		pool billingdto.CreditPool
		want string
	}{
		{pool: billingdto.CreditPoolGeneral, want: "算力点不足"},
		{pool: billingdto.CreditPoolImage, want: "图片算力不足"},
		{pool: billingdto.CreditPoolVideo, want: "视频算力不足"},
		{pool: "", want: "算力点不足"},
	}
	for _, tc := range cases {
		err := insufficientPoolCreditsError(tc.pool)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("pool %q: expected *kernel.AppError, got %T %v", tc.pool, err, err)
		}
		if appErr.Status != 402 || appErr.Reason != kernel.ReasonInsufficientPoolCredits || appErr.Message != tc.want {
			t.Fatalf("pool %q: unexpected error %#v", tc.pool, appErr)
		}
		if !errors.Is(err, errInsufficientPoolCredits) {
			t.Fatalf("pool %q: expected cause errInsufficientPoolCredits", tc.pool)
		}
	}
}
