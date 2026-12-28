// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"testing"
)

// TestRealSSH signs in to a real server, whose key and password CI sets up.
func TestRealSSH(t *testing.T) {
	user, key := os.Getenv("REAL_SSH_USER"), os.Getenv("REAL_SSH_KEY")
	if user == "" {
		t.Skip("needs REAL_SSH_USER, REAL_SSH_KEY and REAL_SSH_PASSWORD")
	}
	t.Setenv("WRONG_PASSWORD", "not-the-password")
	at := func(more m) m {
		s := m{"host": "127.0.0.1", "user": user}
		for k, v := range more {
			s[k] = v
		}
		return s
	}
	d := newDesk(t, m{"servers": m{
		"key": at(m{"key": key}), "password": at(m{"password": m{"env": "REAL_SSH_PASSWORD"}}), "wrong": at(m{"password": m{"env": "WRONG_PASSWORD"}}),
	}})
	for _, server := range []string{"key", "password"} {
		d.save(0, "ACCEPTED|two words", m{"test": "over " + server, "steps": []m{{"ssh": server, "command": "echo 'two   words'; echo done >&2"}}})
		d.do(1, "exit is 3, not 0", "try", d.file(m{"test": "x", "steps": []m{{"ssh": server, "command": "exit 3", "expect": m{}}}}))
	}
	d.do(0, "All good: 2 tests", "run")
	d.do(1, "no answer|Permission denied", "try", d.file(m{"test": "x", "steps": []m{{"ssh": "wrong", "command": "true"}}}))
}
