//go:build windows

package cloudapi

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

type refreshFileLock struct {
	file *os.File
}

// acquireRefreshFileLock 获取 Windows 跨进程阻塞排他文件锁（~/.mfn-bridge/refresh.lock）。
func acquireRefreshFileLock(dir string) (*refreshFileLock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(dir, "refresh.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	var ov windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &ov); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &refreshFileLock{file: f}, nil
}

func (l *refreshFileLock) release() {
	if l == nil || l.file == nil {
		return
	}
	var ov windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &ov)
	_ = l.file.Close()
}
