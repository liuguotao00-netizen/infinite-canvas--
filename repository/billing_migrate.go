package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/model"
)

// MigrateModelCostsToLogicalModels 硬切：把 public.modelCosts 迁入 logical_models 后清空 modelCosts。
// 必须接收已初始化的 db，禁止再调 DB()（AutoMigrate 在 sync.Once 内执行）。
func MigrateModelCostsToLogicalModels(db *gorm.DB) error {
	var count int64
	if err := db.Model(&model.LogicalModel{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return clearPublicModelCostsWithDB(db)
	}
	public, err := loadPublicSetting(db)
	if err != nil {
		return err
	}
	costs := public.ModelChannel.ModelCosts
	if len(costs) == 0 {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	byKey := map[string]*model.LogicalModel{}
	for _, cost := range costs {
		key := strings.TrimSpace(cost.Model)
		if key == "" || cost.Credits <= 0 {
			continue
		}
		lm := byKey[key]
		if lm == nil {
			lm = &model.LogicalModel{
				ID:            "lm-" + uuid.NewString(),
				ModelKey:      key,
				DisplayName:   key,
				Capability:    guessCapability(key),
				PriceCurrency: model.PriceCurrencyCredits,
				BillingMode:   model.BillingModeFixedRequest,
				Enabled:       true,
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			byKey[key] = lm
		}
		selector := ""
		name := "默认"
		if res := strings.TrimSpace(cost.Resolution); res != "" {
			name = res
			raw, _ := json.Marshal(map[string]string{"resolution": res})
			selector = string(raw)
		}
		lm.PriceTiers = append(lm.PriceTiers, model.ModelPriceTier{
			ID:                    "tier-" + uuid.NewString(),
			ModelID:               lm.ID,
			Name:                  name,
			SelectorJSON:          selector,
			BillingMode:           model.BillingModeFixedRequest,
			UnitPriceMicrocredits: model.CreditsToMicro(cost.Credits),
			PriceConfigured:       true,
			Enabled:               true,
			CreatedAt:             now,
			UpdatedAt:             now,
		})
	}
	for _, lm := range byKey {
		if err := db.Session(&gorm.Session{FullSaveAssociations: true}).Save(lm).Error; err != nil {
			return err
		}
	}
	return clearPublicModelCostsWithDB(db)
}

func loadPublicSetting(db *gorm.DB) (model.PublicSetting, error) {
	var row model.Setting
	err := db.Where("`key` = ?", model.SettingKeyPublic).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PublicSetting{}, nil
	}
	if err != nil {
		return model.PublicSetting{}, err
	}
	var public model.PublicSetting
	_ = json.Unmarshal(row.Value, &public)
	return public, nil
}

func clearPublicModelCostsWithDB(db *gorm.DB) error {
	public, err := loadPublicSetting(db)
	if err != nil {
		return err
	}
	if len(public.ModelChannel.ModelCosts) == 0 {
		return nil
	}
	public.ModelChannel.ModelCosts = nil
	raw, err := json.Marshal(public)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&model.Setting{Key: model.SettingKeyPublic, Value: raw, CreatedAt: now, UpdatedAt: now}).Error
}

func guessCapability(modelKey string) string {
	lower := strings.ToLower(modelKey)
	switch {
	case strings.HasPrefix(lower, "workflow:"):
		return "workflow"
	case strings.Contains(lower, "video"):
		return "video"
	case strings.Contains(lower, "audio") || strings.Contains(lower, "tts"):
		return "audio"
	case strings.Contains(lower, "image") || strings.Contains(lower, "dall") || strings.Contains(lower, "seedream") || strings.Contains(lower, "flux"):
		return "image"
	default:
		return "text"
	}
}
