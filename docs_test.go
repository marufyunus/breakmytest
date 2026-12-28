// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/marufyunus/breakmytest/internal/core"
	"github.com/marufyunus/breakmytest/internal/tools"
)

// TestReference keeps the reference the same as the program. UPDATE=1 writes it.
func TestReference(t *testing.T) {
	const file, open, end = "docs/writing-tests.md", "<!-- howto -->\n", "<!-- /howto -->"
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	before, rest, _ := strings.Cut(text, open)
	_, after, ok := strings.Cut(rest, end)
	if !ok {
		t.Fatal("the marks are gone")
	}
	want := before + open + "```text\n" + strings.TrimSpace(tools.HowTo()) + "\n```\n" + end + after
	if text == want {
		return
	}
	if os.Getenv("UPDATE") == "" {
		t.Fatal("run: UPDATE=1 go test -run TestReference .")
	}
	if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestExamplesInDocs reads all tests and configurations that the docs show.
func TestExamplesInDocs(t *testing.T) {
	files, _ := filepath.Glob("docs/*.md")
	n := 0
	for _, f := range append(files, "README.md") {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("(?s)```json\r?\n(.*?)```").FindAllStringSubmatch(string(raw), -1) {
			var v map[string]any
			if err := json.Unmarshal([]byte(m[1]), &v); err != nil {
				t.Errorf("%s: %v in %s", f, err, m[1])
			} else if v["test"] != nil {
				n++
				if _, err := core.Read([]byte(m[1])); err != nil {
					t.Errorf("%s: %v in %s", f, err, m[1])
				}
			} else if v["allow"] != nil {
				n++
				c := filepath.Join(t.TempDir(), "breakmytest.json")
				os.WriteFile(c, []byte(m[1]), 0o644)
				if _, err := core.Load(c); err != nil {
					t.Errorf("%s: %v", f, err)
				}
			}
		}
	}
	if n < 7 {
		t.Errorf("only %d examples were found", n)
	}
}
