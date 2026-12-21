package archtest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const baselineFileName = "baseline.txt"

func baselinePath() string {
	return filepath.Join("internal", "archtest", baselineFileName)
}

func baselineKey(kind, from, to string) string {
	return kind + ": " + from + " -> " + to
}

type baselineEntry struct {
	kind string
	key  string
	line string
}

func loadBaseline() (map[string]bool, error) {
	path, err := findRepoRoot()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(path, baselinePath()))
	if errorsIsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	entries := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key := line
		if idx := strings.Index(key, " #"); idx >= 0 {
			key = strings.TrimSpace(key[:idx])
		}
		entries[key] = true
	}
	return entries, nil
}

// writeBaselineKind 仅允许缩减基线：任何新 key 都会被拒绝，必须通过修复违规而非写入基线解决。
func writeBaselineKind(kind string, newEntries []baselineEntry) error {
	if isCIEnvironment() {
		return errors.New("CI 环境禁止写入架构基线")
	}
	existing, err := loadBaseline()
	if err != nil {
		return err
	}
	for _, entry := range newEntries {
		if !existing[entry.key] {
			return fmt.Errorf("拒绝新增架构违规基线 %q：请消除该违规，不得写入 baseline.txt", entry.key)
		}
	}
	root, err := findRepoRoot()
	if err != nil {
		return err
	}
	path := filepath.Join(root, baselinePath())
	raw, err := os.ReadFile(path)
	if err != nil && !errorsIsNotExist(err) {
		return err
	}
	lines := make([]string, 0)
	prefix := kind + ": "
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, prefix) {
			continue
		}
		lines = append(lines, trimmed)
	}
	for _, entry := range newEntries {
		lines = append(lines, entry.line)
	}
	sort.Strings(lines)
	content := "# 迁移期已知违规基线：只减不增；新增违规必须修复，不得写入此文件。\n" + strings.Join(lines, "\n") + "\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

func errorsIsNotExist(err error) bool {
	return os.IsNotExist(err)
}

// isCIEnvironment 判断当前是否运行在 CI（GitHub Actions 等）环境，CI 禁止自动更新基线/路由快照。
func isCIEnvironment() bool {
	return strings.TrimSpace(os.Getenv("CI")) != "" || strings.TrimSpace(os.Getenv("GITHUB_ACTIONS")) != ""
}
