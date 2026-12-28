// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

// Command breakmytest makes tests that can be trusted.
package main

import (
	_ "embed"
	"fmt"
	"os"
	"strings"

	"github.com/marufyunus/breakmytest/internal/cli"
	"github.com/marufyunus/breakmytest/internal/core"
)

//go:embed VERSION
var version string

func main() {
	if p := os.Getenv(core.AskPass); p != "" { // ssh asks for the password of a server
		fmt.Println(p)
		return
	}
	os.Exit(cli.Main(os.Args[1:], strings.TrimSpace(version), os.Stdin, os.Stdout, os.Stderr))
}
