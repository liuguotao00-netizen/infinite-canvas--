package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInsufficientPoolCreditsNeverRawSentinel 防回归：
// 仓储层必须在 billing_errors.go 中通过 insufficientPoolCreditsError 统一构造业务错误，
// 禁止其他生产代码直接返回或判断裸 errInsufficientPoolCredits，避免再次从 HTTP 500 泄漏。
func TestInsufficientPoolCreditsNeverRawSentinel(t *testing.T) {
	root := repoRootForTest(t)
	allowed := "internal/modules/billing/repository/billing_errors.go"
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if filepath.ToSlash(rel) == allowed {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(raw), "errInsufficientPoolCredits") {
			t.Errorf("%s 直接引用了 errInsufficientPoolCredits；余额不足必须返回仓储层统一的业务错误", filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
