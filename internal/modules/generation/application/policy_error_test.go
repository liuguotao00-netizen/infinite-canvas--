package application

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestMediaByteLimitPropagatesPolicyError(t *testing.T) {
	svc := New(nil, Deps{
		Media: MediaDeps{
			MediaByteLimit: func(*gorm.DB) (int64, error) {
				return 0, errors.New("policy unavailable")
			},
		},
	})
	if _, err := svc.defaultGenerationMediaByteLimit(nil); err == nil || !strings.Contains(err.Error(), "policy unavailable") {
		t.Fatalf("err=%v", err)
	}
}
