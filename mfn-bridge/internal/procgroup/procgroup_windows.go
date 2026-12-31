//go:build windows

// Package procgroup 提供跨平台零 CGO 子进程组隔离与整树终止原语，防止 ffprobe / 本地 MCP 子进程取消后遗留孤儿进程。
package procgroup

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
)

// Configure 为 Windows 子进程设置独立进程组标志。
func Configure(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// Kill 强制终止 Windows 子进程及其全部衍生子进程树。
func Kill(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		killCmd.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: 0x08000000, // CREATE_NO_WINDOW，避免无窗口桌面模式闪现控制台黑框
		}
		_ = killCmd.Run()
	}
	_ = cmd.Process.Kill()
}

// RunContext 在独立进程组中执行 cmd；当 ctx 取消或超时时立即终止整棵进程树。
func RunContext(ctx context.Context, cmd *exec.Cmd) error {
	Configure(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			Kill(cmd)
		case <-done:
		}
	}()
	err := cmd.Wait()
	close(done)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
