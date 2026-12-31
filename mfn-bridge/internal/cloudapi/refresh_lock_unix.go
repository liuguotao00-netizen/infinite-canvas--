//go:build !windows

package cloudapi

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type refreshFileLock struct {
	file *os.File
}

// acquireRefreshFileLock 获取跨进程阻塞排他文件锁（~/.mfn-bridge/refresh.lock），
// 确保守护进程与多个短命 CLI / localmcp 进程绝不并发使用同一把 RefreshToken 触发服务端吊销。
func acquireRefreshFileLock(dir string) (*refreshFileLock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(dir, "refresh.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(lockPath, 0o600)
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &refreshFileLock{file: f}, nil
}

func (l *refreshFileLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
	_ = l.file.Close()
}
