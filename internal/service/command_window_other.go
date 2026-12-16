//go:build !windows

package service

import "os/exec"

func hideCommandWindow(cmd *exec.Cmd) *exec.Cmd { return cmd }
