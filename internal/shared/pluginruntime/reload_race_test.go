package pluginruntime

import (
	"errors"
	"sync"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

// 并发读取快照的同时反复重载，-race 下不得出现数据竞争，且读到的快照始终完整。
func TestSnapshotConcurrentReadAndReload(t *testing.T) {
	center, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = center.List()
				_ = center.Snapshot()
				_ = center.PaymentRegistry()
				if center.ProtocolRegistry() == nil {
					t.Error("协议注册表快照为 nil")
					return
				}
			}
		}()
	}
	for i := 0; i < 20; i++ {
		if err := center.reload(); err != nil {
			t.Error(err)
			break
		}
	}
	close(stop)
	wg.Wait()
}

func TestUnknownPluginErrorsUseNotFoundContract(t *testing.T) {
	center, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"uninstall": func() error { _, _, err := center.StageUninstall("missing"); return err },
		"enable":    func() error { _, _, err := center.StageSetEnabled("missing", true); return err },
		"package":   func() error { _, _, err := center.PackageBytes("missing"); return err },
	} {
		var appErr *kernel.AppError
		if err := call(); !errors.As(err, &appErr) || appErr.Status != kernel.CodeNotFound {
			t.Fatalf("%s 应返回 NotFound AppError: %v", name, err)
		}
	}
}
