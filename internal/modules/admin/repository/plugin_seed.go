package repository

import (
	"encoding/json"
	admindto "mfncanvas/internal/modules/admin/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/shared/protocol"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type seedPluginManifest struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// SeedBundledPluginPlatformStates 为官方 bundled 插件写入平台可用种子（与影策 bootstrap 一致）。
func SeedBundledPluginPlatformStates(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	roots, err := pluginPackageRootsForSeed()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	seen := map[string]struct{}{}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			lower := strings.ToLower(name)
			var pluginID string
			var enabled bool
			if entry.IsDir() {
				raw, err := os.ReadFile(filepath.Join(root, name, "manifest.json"))
				if err != nil {
					continue
				}
				var manifest seedPluginManifest
				if err := json.Unmarshal(raw, &manifest); err != nil {
					continue
				}
				pluginID = strings.TrimSpace(manifest.ID)
				enabled = manifest.Enabled
			} else if strings.HasSuffix(lower, ".yingce-plugin") {
				raw, err := os.ReadFile(filepath.Join(root, name))
				if err != nil {
					continue
				}
				pkg, err := protocol.InspectPluginPackage(raw)
				if err != nil {
					continue
				}
				pluginID = strings.TrimSpace(pkg.Manifest.Metadata.ID)
				enabled = pkg.Manifest.Metadata.Enabled
			} else {
				continue
			}
			if pluginID == "" || !enabled {
				continue
			}
			if _, dup := seen[pluginID]; dup {
				continue
			}
			seen[pluginID] = struct{}{}
			state := &admindto.PluginPlatformState{
				PluginID:  pluginID,
				Available: true,
				UpdatedBy: "system",
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := db.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "plugin_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"available", "updated_by", "updated_at"}),
			}).Create(state).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func pluginPackageRootsForSeed() ([]string, error) {
	candidates := []string{}
	if env := strings.TrimSpace(config.Cfg.CanvasOfficialPluginDir); env != "" {
		candidates = append(candidates, env)
	}
	if env := strings.TrimSpace(config.Cfg.PaymentPluginPackagesDir); env != "" {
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
