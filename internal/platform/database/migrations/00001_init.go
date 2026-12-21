package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"mfncanvas/internal/platform/database/migrations/initschema"

	"github.com/libtnb/sqlite"
	"github.com/pressly/goose/v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// newInitMigration 生成 00001_init：初始完整 schema 基线。
// 迁移体内部按方言用 GORM Migrator 建表；Go migration 在 goose 事务内执行，保证 up/down 原子性。
func newInitMigration(dialect string) *goose.Migration {
	migration := goose.NewGoMigration(
		1,
		&goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
			return runInitSchema(ctx, tx, dialect, true)
		}},
		&goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
			return runInitSchema(ctx, tx, dialect, false)
		}},
	)
	migration.Source = "00001_init.go"
	return migration
}

func runInitSchema(ctx context.Context, tx *sql.Tx, dialect string, up bool) error {
	db, err := openGormOnTx(tx, dialect)
	if err != nil {
		return err
	}
	models := initModels()
	if up {
		// AutoMigrate 只允许出现在迁移体/测试临时库；启动路径禁止调用。
		if err := db.WithContext(ctx).AutoMigrate(models...); err != nil {
			return fmt.Errorf("init schema up: %w", err)
		}
		return nil
	}
	// 显式逆序 DROP TABLE，避免 SQLite migrator 在 goose 事务内执行 PRAGMA 触发锁库。
	for _, item := range reverseModels(models) {
		stmt := &gorm.Statement{DB: db.WithContext(ctx)}
		if err := stmt.Parse(item); err != nil {
			return fmt.Errorf("parse table for down: %w", err)
		}
		if err := db.WithContext(ctx).Exec("DROP TABLE IF EXISTS ?", clause.Table{Name: stmt.Schema.Table}).Error; err != nil {
			return fmt.Errorf("drop table %s: %w", stmt.Schema.Table, err)
		}
	}
	return nil
}

// openGormOnTx 把 goose 的 *sql.Tx 包装成 GORM 连接，复用当前事务而不另开连接。
func openGormOnTx(tx *sql.Tx, dialect string) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "postgres":
		dialector = postgres.New(postgres.Config{Conn: tx})
	default:
		dialector = sqlite.New(sqlite.Config{Conn: tx})
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		DisableAutomaticPing:                     true,
		SkipDefaultTransaction:                   true,
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("wrap migration tx: %w", err)
	}
	return db, nil
}

// initModels 与旧 repository/db.go AutoMigrate 表集合保持一致，是 00001 schema 唯一来源。
// 团队扩展骨架表（Team/TeamMembership/CreditTransfer）保留建表，但不挂路由/前端/bootstrap。
func initModels() []any {
	return []any{
		&initschema.User{},
		&initschema.UserSession{},
		&initschema.SmsSendRecord{},
		&initschema.RiskEvent{},
		&initschema.LoginLog{},
		&initschema.CreditLedgerEntry{},
		&initschema.CreditAccount{},
		&initschema.ModelChannel{},
		&initschema.ChannelCatalogSnapshot{},
		&initschema.ChannelModel{},
		&initschema.ChannelModelPriceTier{},
		&initschema.ModelCapabilityTemplate{},
		&initschema.ChannelProtocolSelection{},
		&initschema.Task{},
		&initschema.RouteAttempt{},
		&initschema.LogicalModel{},
		&initschema.LogicalModelRevision{},
		&initschema.LogicalModelRoute{},
		&initschema.LogicalModelPriceSKU{},
		&initschema.TaskLog{},
		&initschema.BillingOrder{},
		&initschema.PaymentNotification{},
		&initschema.PaymentAnomaly{},
		&initschema.PaymentProviderConfig{},
		&initschema.PaymentReconciliationRun{},
		&initschema.PaymentReconciliationItem{},
		&initschema.Team{},
		&initschema.TeamMembership{},
		&initschema.CreditTransfer{},
		&initschema.TopupProduct{},
		&initschema.PaymentOrder{},
		&initschema.PromptCategory{},
		&initschema.Prompt{},
		&initschema.AgentSkill{},
		&initschema.AgentSkillFile{},
		&initschema.OfficialAsset{},
		&initschema.Asset{},
		&initschema.AssetFolder{},
		&initschema.Setting{},
		&initschema.BannerAnnouncement{},
		&initschema.CreativeWorkflow{},
		&initschema.UserConfig{},
		&initschema.ApiCallLog{},
		&initschema.Resource{},
		&initschema.StorageSetting{},
		&initschema.StorageLocation{},
		&initschema.UserStorageGrant{},
		&initschema.UserStorageState{},
		&initschema.UserDailyUploadUsage{},
		&initschema.UploadReservation{},
		&initschema.ResourceOffloadJob{},
		&initschema.ResourceDeletionJob{},
		&initschema.UserGroup{},
		&initschema.UserGroupChannel{},
		&initschema.MembershipPeriod{},
		&initschema.RedeemBatch{},
		&initschema.RedeemCode{},
		&initschema.AdminAuditEvent{},
		&initschema.VideoGenerationLog{},
		&initschema.ImageGenerationLog{},
		&initschema.TaskTextDelta{},
		&initschema.CanvasProject{},
		&initschema.CanvasEditLease{},
		&initschema.CanvasMutationReceipt{},
		&initschema.CanvasShare{},
		&initschema.ComfyBridge{},
		&initschema.ComfyBridgeRequest{},
		&initschema.PluginPlatformState{},
		&initschema.UserPluginState{},
		&initschema.Tool{},
		&initschema.ToolFavorite{},
	}
}

func reverseModels(models []any) []any {
	result := make([]any, len(models))
	for i, item := range models {
		result[len(models)-1-i] = item
	}
	return result
}
