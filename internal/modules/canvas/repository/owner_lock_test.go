package repository

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
)

type repositorySQLCapture struct {
	mu         sync.Mutex
	statements []string
}

func (c *repositorySQLCapture) LogMode(logger.LogLevel) logger.Interface { return c }
func (c *repositorySQLCapture) Info(context.Context, string, ...any)     {}
func (c *repositorySQLCapture) Warn(context.Context, string, ...any)     {}
func (c *repositorySQLCapture) Error(context.Context, string, ...any)    {}
func (c *repositorySQLCapture) Trace(_ context.Context, _ time.Time, fc func() (string, int64), err error) {
	if err != nil {
		return
	}
	sql, _ := fc()
	c.mu.Lock()
	c.statements = append(c.statements, sql)
	c.mu.Unlock()
}

func (c *repositorySQLCapture) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.statements...)
}

func TestLockCanvasOwnerTxUsesAdvisoryLock(t *testing.T) {
	store := testdb.OpenTestDB(t)
	capture := &repositorySQLCapture{}
	scoped := store.Session(&gorm.Session{Logger: capture})
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-lock", ID: "canvas-1", Revision: 1, CreatedAt: now, UpdatedAt: now, ProjectData: `{"id":"canvas-1"}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := scoped.Transaction(func(tx *gorm.DB) error {
		return LockCanvasOwnerTx(tx, "owner-lock")
	}); err != nil {
		t.Fatal(err)
	}
	usedAdvisory := false
	for _, statement := range capture.all() {
		lower := strings.ToLower(strings.TrimSpace(statement))
		if strings.Contains(lower, "pg_advisory_xact_lock") {
			usedAdvisory = true
		}
		if strings.HasPrefix(lower, "update") && strings.Contains(lower, "canvas_projects") {
			t.Fatalf("owner lock must not issue empty canvas_projects UPDATE: %v", capture.all())
		}
	}
	if !usedAdvisory {
		t.Fatalf("expected pg_advisory_xact_lock in owner lock, got: %v", capture.all())
	}
}

// TestLockCanvasOwnerTxSerializesWriters 验证 PostgreSQL 事务级咨询锁保证同账号写串行。
func TestLockCanvasOwnerTxSerializesWriters(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-serialize", ID: "canvas-s", Revision: 1, CreatedAt: now, UpdatedAt: now, ProjectData: `{"id":"canvas-s"}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	locked := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- store.Transaction(func(tx *gorm.DB) error {
			if err := LockCanvasOwnerTx(tx, "owner-serialize"); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- store.Transaction(func(tx *gorm.DB) error {
			return LockCanvasOwnerTx(tx, "owner-serialize")
		})
	}()
	select {
	case err := <-secondDone:
		t.Fatalf("second owner lock transaction must wait for first transaction, returned early: %v", err)
	case <-time.After(120 * time.Millisecond):
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first transaction: %v", err)
	}
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second transaction: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second owner lock transaction did not resume after first commit")
	}
}
