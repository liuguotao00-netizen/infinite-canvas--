package analytics

import (
	"errors"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
	"testing"
)

func TestRequireAdminAuthReturnsForbidden(t *testing.T) {
	err := requireAdminAuth(usersdto.Actor{ID: "u1", Role: "user"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 403 {
		t.Fatalf("expected forbidden AppError, got %v", err)
	}
	if err := requireAdminAuth(usersdto.Actor{ID: "a1", Role: "admin"}); err != nil {
		t.Fatalf("admin should pass: %v", err)
	}
}
