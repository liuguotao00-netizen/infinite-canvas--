//go:build !windows

package application

import "os/exec"

func hideCommandWindow(cmd *exec.Cmd) *exec.Cmd { return cmd }
