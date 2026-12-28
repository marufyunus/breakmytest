// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

// Package cli is the command line of breakmytest.
package cli

import (
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/marufyunus/breakmytest/internal/core"
	"github.com/marufyunus/breakmytest/internal/mcp"
	"github.com/marufyunus/breakmytest/internal/tools"
)

const usage = `breakmytest makes tests that can be trusted. It breaks the answers of your
software on purpose, and saves a test only if the test notices.

  breakmytest init                 write a first configuration
  breakmytest mcp                  serve an AI agent (over stdio)

  breakmytest try FILE             do the steps once and show the answers
  breakmytest save FILE            prove a test and save it
      --replace                    replace the saved test of the same name
      --weaker                     even if the new one notices less
  breakmytest run [NAME...]        run saved tests on the real software
      --junit report.xml           also write a report for CI
  breakmytest prove [NAME...]      check that saved tests still notice wrong
                                   answers, without touching the software
  breakmytest compare [main]       find tests that were made weaker in Git
      --strict                     also fail if a test expects something else
  breakmytest list                 list the saved tests
  breakmytest howto                explain how to write a test

FILE can be - for standard input. All commands take --config file. Without it,
breakmytest looks for breakmytest.json here and in the folders above.
The exit code is 0 if all is good, 1 if not, and 2 if the command was wrong.
`

const first = `{
  "folder": "breakmytest",
  "url": "http://127.0.0.1:8080",
  "allow": {
    "commands": [],
    "urls": []
  },
  "servers": {},
  "vars": {},
  "secrets": {}
}
`

func findConfig(given string) string {
	if given != "" {
		return given
	}
	const name = "breakmytest.json"
	dir, err := os.Getwd()
	for err == nil {
		f := filepath.Join(dir, name)
		if _, e := os.Stat(f); e == nil {
			return f
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return name
}

func load(name string, in io.Reader) (*core.Test, error) {
	var raw []byte
	var err error
	if name == "-" {
		raw, err = io.ReadAll(in)
	} else {
		raw, err = os.ReadFile(name)
	}
	if err != nil {
		return nil, err
	}
	return core.Read(raw)
}

type junitCase struct {
	Name    string `xml:"name,attr"`
	Class   string `xml:"classname,attr"`
	Time    string `xml:"time,attr"`
	Failure *struct {
		Message string `xml:"message,attr"`
		Text    string `xml:",chardata"`
	} `xml:"failure,omitempty"`
}

func junit(file string, results []tools.Result) error {
	suite := struct {
		XMLName  xml.Name    `xml:"testsuite"`
		Name     string      `xml:"name,attr"`
		Tests    int         `xml:"tests,attr"`
		Failures int         `xml:"failures,attr"`
		Cases    []junitCase `xml:"testcase"`
	}{Name: "breakmytest", Tests: len(results)}
	for _, r := range results {
		c := junitCase{Name: r.Name, Class: "breakmytest", Time: fmt.Sprintf("%.3f", r.Took.Seconds())}
		if r.Problem != "" {
			suite.Failures++
			c.Failure = &struct {
				Message string `xml:"message,attr"`
				Text    string `xml:",chardata"`
			}{"the test failed", r.Problem}
		}
		suite.Cases = append(suite.Cases, c)
	}
	raw, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append([]byte(xml.Header), raw...), 0o644)
}

// Main runs the program and returns its exit code.
func Main(args []string, version string, in io.Reader, out, problems io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(problems, "breakmytest:", err)
		return 2
	}
	f := flag.NewFlagSet("breakmytest", flag.ContinueOnError)
	f.SetOutput(problems)
	f.Usage = func() { fmt.Fprint(problems, usage) }
	config, report := f.String("config", "", ""), f.String("junit", "", "")
	replace, weaker, strict := f.Bool("replace", false, ""), f.Bool("weaker", false, ""), f.Bool("strict", false, "")
	var words []string
	for rest := args; len(rest) > 0; {
		if err := f.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if rest = f.Args(); len(rest) > 0 {
			words, rest = append(words, rest[0]), rest[1:]
		}
	}
	if len(words) == 0 {
		fmt.Fprint(problems, usage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	kit := &tools.Kit{File: findConfig(*config)}
	command, rest := words[0], words[1:]
	show := func(text string, good bool) int {
		fmt.Fprint(out, text)
		if good {
			return 0
		}
		return 1
	}
	switch command {
	case "help":
		return show(usage, true)
	case "version":
		return show("breakmytest "+version+"\n", true)
	case "howto":
		return show(tools.HowTo(), true)
	case "init":
		file := *config
		if file == "" {
			file = "breakmytest.json"
		}
		w, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return fail(err)
		}
		defer w.Close()
		if _, err := io.WriteString(w, first); err != nil {
			return fail(err)
		}
		return show(fmt.Sprintf("Wrote %s. Set url to the address of your software, or add programs that tests may run to allow.commands.\n", file), true)
	case "mcp":
		s := &mcp.Server{Kit: kit, Version: version}
		if err := s.Stdio(ctx, in, out); err != nil {
			return fail(err)
		}
		return 0
	case "try", "save":
		if len(rest) != 1 {
			return fail(fmt.Errorf("%s needs one file, or - for standard input", command))
		}
		t, err := load(rest[0], in)
		if err != nil {
			return fail(fmt.Errorf("%s: %w", rest[0], err))
		}
		if command == "try" {
			return show(kit.Try(ctx, t))
		}
		if t.Name == "" {
			t.Name = strings.TrimSuffix(filepath.Base(rest[0]), ".json")
		}
		return show(kit.Save(ctx, t, core.SaveOptions{Replace: *replace, Weaker: *weaker}))
	case "run":
		text, good, results := kit.Run(ctx, rest)
		if *report != "" {
			if err := junit(*report, results); err != nil {
				return fail(err)
			}
		}
		return show(text, good)
	case "prove":
		return show(kit.Prove(rest))
	case "compare":
		if len(rest) > 1 {
			return fail(errors.New("compare takes one branch or commit"))
		}
		return show(kit.Compare(ctx, strings.Join(rest, ""), *strict))
	case "list":
		return show(kit.List())
	}
	return fail(fmt.Errorf("there is no command %q. Run: breakmytest help", command))
}
