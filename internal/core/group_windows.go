// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"os/exec"
	"strconv"
)

// together makes sure that children of a program end with it.
func together(c *exec.Cmd) {
	c.Cancel = func() error {
		if exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid)).Run() != nil {
			return c.Process.Kill()
		}
		return nil
	}
}
