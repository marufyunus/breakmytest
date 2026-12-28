// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package core

import (
	"os/exec"
	"syscall"
)

// together makes sure that children of a program end with it.
func together(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
}
