//go:build !windows

// Package procgroup 提供跨平台零 CGO 子进程组隔离与整树终止原语，防止 ffprobe / 本地 MCP 子进程取消后遗留孤儿进程。
package procgroup

import (
	"context"
	"os/exec"
	"syscall"
)

// Configure 为子进程设置独立进程组（Setpgid=true），使终止时可通过负 PID 一次性回收整棵进程树。
func Configure(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// Kill 强制终止 cmd 所属的整个进程组，忽略已退出进程错误。
func Kill(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}

// RunContext 在独立进程组中执行 cmd；当 ctx 取消或超时时立即回收整个进程组。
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
