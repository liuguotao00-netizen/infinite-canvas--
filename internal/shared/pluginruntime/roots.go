package pluginruntime

import (
	"os"
	"path/filepath"
	"strings"

	"mfncanvas/internal/platform/config"
)

func packageRoots() ([]string, error) {
	candidates := []string{}
	if env := strings.TrimSpace(config.Cfg.PaymentPluginPackagesDir); env != "" {
		candidates = append(candidates, env)
	}
	if env := strings.TrimSpace(config.Cfg.CanvasOfficialPluginDir); env != "" {
		candidates = append(candidates, env)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "plugin-packages"))
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "plugin-packages"))
	}
	roots := make([]string, 0, len(candidates))
	seen := map[string]struct{}{}
	for _, candidate := range candidates {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			continue
		}
		seen[abs] = struct{}{}
		roots = append(roots, abs)
	}
	return roots, nil
}
