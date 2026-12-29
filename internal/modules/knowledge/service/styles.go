package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/knowledge/dto"
	"mfncanvas/internal/modules/knowledge/repository"
)

// ListActiveStylePresets 从数据库中当前有效且审核通过的视觉风格条目单源投影出前台色板目录，
// 确保管理员在后台编辑或停用风格条目时，画布企划色板实时同步、零双轨硬编码。
func ListActiveStylePresets(ctx context.Context, db *gorm.DB) ([]dto.StylePresetItem, error) {
	rows, err := repository.NewStore(db).ListActiveStyleEntries(ctx, time.Now().UTC())
	if err != nil {
		return nil, err
	}

	groupOrder := map[string]int{
		"静谧治愈": 1,
		"电音燃动": 2,
		"潮流先锋": 3,
		"都市质感": 4,
		"活力趣味": 5,
	}

	out := make([]dto.StylePresetItem, 0, len(rows))
	for _, row := range rows {
		var meta struct {
			StyleKey string   `json:"styleKey"`
			Group    string   `json:"group"`
			Palette  []string `json:"palette"`
			Guidance string   `json:"guidance"`
		}
		if err := json.Unmarshal([]byte(row.ContentJSON), &meta); err != nil {
			continue
		}
		key := strings.TrimSpace(meta.StyleKey)
		if key == "" || len(meta.Palette) == 0 {
			continue
		}
		label := strings.TrimPrefix(strings.TrimSpace(row.Title), "视觉风格体系 · ")
		if idx := strings.Index(label, "（"); idx > 0 {
			label = strings.TrimSpace(label[:idx])
		}
		if label == "" {
			label = key
		}
		summary := strings.TrimSpace(row.Summary)
		if summary == "" {
			summary = truncateRunes(meta.Guidance, 120)
		}
		out = append(out, dto.StylePresetItem{
			Key:     key,
			Group:   firstNonEmpty(meta.Group, "其他风格"),
			Label:   label,
			Palette: normalizeStringSlice(meta.Palette),
			Summary: summary,
			EntryID: row.ID,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		gi, gj := groupOrder[out[i].Group], groupOrder[out[j].Group]
		if gi == 0 {
			gi = 99
		}
		if gj == 0 {
			gj = 99
		}
		if gi != gj {
			return gi < gj
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}
