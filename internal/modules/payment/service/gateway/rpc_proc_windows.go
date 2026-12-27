//go:build windows

package payment

import (
	"os"
	"os/exec"
	"time"
)

func configurePaymentPluginCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.Cancel = func() error {
		return killPaymentPluginProcessGroup(cmd.Process)
	}
	cmd.WaitDelay = 3 * time.Second
}

func killPaymentPluginProcessGroup(proc *os.Process) error {
	if proc == nil {
		return nil
	}
	return proc.Kill()
}
