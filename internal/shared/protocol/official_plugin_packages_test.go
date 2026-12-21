package protocol

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// officialPluginPackagesDir is repo_root/plugin-packages.
// go test runs with cwd set to this package, where that directory is ../plugin-packages.
// The search also walks up from this source file so the path stays absolute when cwd differs.
func officialPluginPackagesDir(t *testing.T) string {
	t.Helper()
	dir, err := findOfficialPluginPackagesDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func officialPluginPackageFile(t *testing.T, parts ...string) string {
	t.Helper()
	elems := make([]string, 0, 1+len(parts))
	elems = append(elems, officialPluginPackagesDir(t))
	elems = append(elems, parts...)
	return filepath.Join(elems...)
}

func findOfficialPluginPackagesDir() (string, error) {
	var starts []string
	if _, file, _, ok := runtime.Caller(0); ok {
		starts = append(starts, filepath.Dir(file))
	}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	seen := map[string]struct{}{}
	for _, start := range starts {
		current := start
		for range 8 {
			candidate := filepath.Join(current, "plugin-packages")
			if _, ok := seen[candidate]; !ok {
				seen[candidate] = struct{}{}
				info, statErr := os.Stat(candidate)
				if statErr == nil && info.IsDir() {
					abs, absErr := filepath.Abs(candidate)
					if absErr != nil {
						return candidate, nil
					}
					return abs, nil
				}
			}
			parent := filepath.Dir(current)
			if parent == current {
				break
			}
			current = parent
		}
	}
	return "", fmt.Errorf("plugin-packages directory not found (from protocol, expected ../plugin-packages)")
}
