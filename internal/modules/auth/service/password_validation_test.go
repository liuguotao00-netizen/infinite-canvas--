package service

import (
	"errors"
	"testing"

	kernel "mfncanvas/internal/platform/kernel"
)

func TestValidatePasswordReturnsInvalidPasswordReason(t *testing.T) {
	cases := []struct {
		name     string
		password string
		wantErr  bool
	}{
		{name: "少于8位", password: "abc123", wantErr: true},
		{name: "仅字母", password: "abcdefgh", wantErr: true},
		{name: "仅数字", password: "12345678", wantErr: true},
		{name: "前后空格裁剪后不足8位", password: "  a1b2c  ", wantErr: true},
		{name: "合规密码", password: "Password123", wantErr: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePassword(tc.password)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("ValidatePassword(%q) unexpected err=%v", tc.password, err)
				}
				return
			}
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("ValidatePassword(%q) err=%T (%v), want *kernel.AppError", tc.password, err, err)
			}
			if appErr.Status != kernel.CodeInvalidArgument || appErr.Reason != kernel.ReasonInvalidPassword {
				t.Fatalf("ValidatePassword(%q) status=%d reason=%q, want 400/%q", tc.password, appErr.Status, appErr.Reason, kernel.ReasonInvalidPassword)
			}
		})
	}
}
