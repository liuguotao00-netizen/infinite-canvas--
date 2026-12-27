//go:build !windows

package payment

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// configurePaymentPluginCmd 为支付插件子进程启用独立进程组（Setpgid），
// 并在 context 取消/超时时通过 SIGKILL 回收整个进程组，防止孙进程残留占用并发槽位与管道。
func configurePaymentPluginCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return killPaymentPluginProcessGroup(cmd.Process)
	}
	cmd.WaitDelay = 3 * time.Second
}

func killPaymentPluginProcessGroup(proc *os.Process) error {
	if proc == nil || proc.Pid <= 0 {
		return nil
	}
	err := syscall.Kill(-proc.Pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	_ = proc.Kill()
	return err
}
