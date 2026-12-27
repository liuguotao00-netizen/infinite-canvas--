package application

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
)

func postgresTestDSN(dsn, schemaName string) (string, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		query := parsed.Query()
		query.Set("search_path", schemaName)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}
	return fmt.Sprintf("%s search_path=%s", dsn, schemaName), nil
}

// TestConcurrentBusinessAndUsageEventsPostgres 在 TEST_DATABASE_DSN 指向的隔离 schema 上验证
// PostgreSQL 行锁取号：独立连接并发写业务与统计事件无重复/丢失序号，统计不推进业务版本。
func TestConcurrentBusinessAndUsageEventsPostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if baseDSN == "" {
		if os.Getenv("CI") == "true" {
			t.Fatalf("CI 环境下 TEST_DATABASE_DSN 未设置，禁止跳过 PostgreSQL 事件顺序并发验证")
		}
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 事件顺序并发验证")
	}
	previousDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	previousKey := config.Cfg.DataEncryptKey
	if previousKey == "" {
		config.Cfg.DataEncryptKey = "mfncanvas-open-test-db-key"
	}
	t.Cleanup(func() {
		config.Cfg.DataDir = previousDataDir
		config.Cfg.DataEncryptKey = previousKey
	})
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	adminConn, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	schemaName := "agent_events_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminConn.Exec(ctx, `CREATE SCHEMA "`+schemaName+`"`); err != nil {
		_ = adminConn.Close(ctx)
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = adminConn.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS "`+schemaName+`" CASCADE`)
		_ = adminConn.Close(cleanupCtx)
	})
	dsn, err := postgresTestDSN(baseDSN, schemaName)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	ports, _, _, _, _, _ := newTestPorts()
	svc := NewService(db, ports, Config{
		InstanceID: "pg-instance-1", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, nil, nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	second := NewService(db, Ports{}, Config{
		InstanceID: "pg-instance-2", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, svc.logger, svc.metrics)
	t.Cleanup(func() { second.Close(time.Second) })
	insertActiveRun(t, svc, nil)
	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found {
		t.Fatal(err)
	}
	initialRevision := run.Revision
	initialState := run.StateJSON

	var wg sync.WaitGroup
	errs := make(chan error, 48)
	for i := 0; i < 12; i++ {
		target := svc
		if i%2 == 1 {
			target = second
		}
		wg.Add(1)
		go func(index int, target *Service) {
			defer wg.Done()
			payload := agentservice.NewSessionAvailable(int64(5000+index), 128000)
			if _, err := target.appendPureUsageEvent(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, payload); err != nil {
				errs <- fmt.Errorf("usage %d: %w", index, err)
			}
		}(i, target)
	}
	for i := 0; i < 6; i++ {
		target := svc
		if i%2 == 1 {
			target = second
		}
		wg.Add(1)
		go func(index int, target *Service) {
			defer wg.Done()
			_, err := target.withFencedRunTx(ctx, testRunID, run.LeaseOwner, run.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
				return nil, emit(agentdto.EventMessageDelta, agentdto.MessageDeltaPayload{MessageID: "m1", Delta: fmt.Sprintf("pg%d", index)})
			})
			if err != nil {
				errs <- fmt.Errorf("business %d: %w", index, err)
			}
		}(i, target)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发写入失败: %v", err)
	}
	events, err := svc.store.ListEventsAfter(ctx, testRunID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	usageCount, businessCount := 0, 0
	for index, event := range events {
		if event.Sequence != int64(index+1) {
			t.Fatalf("PostgreSQL 事件序号不连续: index=%d seq=%d", index, event.Sequence)
		}
		switch event.Kind {
		case agentdto.EventContextUsage:
			var payload agentdto.ContextUsagePayload
			if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
				t.Fatal(err)
			}
			usageCount++
		case agentdto.EventMessageDelta:
			businessCount++
		}
	}
	if usageCount != 12 || businessCount != 6 {
		t.Fatalf("PostgreSQL 并发事件丢失: usage=%d business=%d", usageCount, businessCount)
	}
	reloaded, _, err := svc.store.GetRun(ctx, testRunID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Revision != initialRevision+6 {
		t.Fatalf("PostgreSQL 业务版本错误: got=%d want=%d", reloaded.Revision, initialRevision+6)
	}
	if reloaded.StateJSON != initialState {
		t.Fatalf("业务事件不应改写状态字段: got=%s want=%s", reloaded.StateJSON, initialState)
	}
}
