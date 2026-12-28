// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

// Package tools does what people ask for on the command line, and agents over
// MCP. Both get the same words.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/marufyunus/breakmytest/internal/core"
)

// Kit works on one configuration. It is read anew each time, so that changes
// count at once.
type Kit struct {
	File string
	mu   sync.Mutex // tests share the software that they test
}

func (k *Kit) open() (*core.Config, error) {
	c, err := core.Load(k.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("there is no %s yet. A person has to run: breakmytest init", k.File)
	}
	return c, err
}

func (k *Kit) named(names []string) (*core.Config, []string, error) {
	c, err := k.open()
	if err != nil {
		return nil, nil, err
	}
	if len(names) == 0 {
		if names, err = c.Names(); err == nil && len(names) == 0 {
			err = errors.New("there are no tests yet")
		}
	}
	return c, names, err
}

// Try carries out steps once and shows the answers.
func (k *Kit) Try(ctx context.Context, t *core.Test) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	c, err := k.open()
	if err != nil {
		return "NOT TRIED " + err.Error() + "\n", false
	}
	out, err := c.Try(ctx, t)
	if err != nil {
		if len(out) > 0 {
			out = out[:len(out)-1]
		}
		return answers(out) + "NOT TRIED " + err.Error() + "\n", false
	}
	return answers(out), len(out[len(out)-1].Problems) == 0
}

// Save proves a test and saves it.
func (k *Kit) Save(ctx context.Context, t *core.Test, o core.SaveOptions) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	c, err := k.open()
	if err != nil {
		return "NOT SAVED " + err.Error() + "\n", false
	}
	return saved(c.Save(ctx, t, o))
}

// Result is how one saved test went.
type Result struct {
	Name, Problem string
	Took          time.Duration
}

// Run runs saved tests.
func (k *Kit) Run(ctx context.Context, names []string) (string, bool, []Result) {
	k.mu.Lock()
	defer k.mu.Unlock()
	c, names, err := k.named(names)
	if err != nil {
		return "NOT RUN   " + err.Error() + "\n", false, nil
	}
	var b strings.Builder
	var results []Result
	bad := 0
	for _, n := range names {
		r, text := Result{Name: n}, ""
		start := time.Now()
		t, err := c.Open(n)
		if err == nil {
			r.Name = t.Name
			var out []core.Outcome
			out, err = c.Run(ctx, t)
			if err == nil && len(out[len(out)-1].Problems) > 0 {
				text = failure(t.Name, out[len(out)-1])
			}
		}
		if err != nil {
			text = fmt.Sprintf("FAILED    %s\n  wrong   %s\n", r.Name, err)
		}
		r.Took, r.Problem = time.Since(start), text
		if text != "" {
			bad++
		} else {
			text = fmt.Sprintf("OK        %s (%s)\n", r.Name, took(r.Took))
		}
		b.WriteString(text)
		results = append(results, r)
	}
	if bad > 0 {
		fmt.Fprintf(&b, "%d of %s failed. Find out whether the software is wrong before you change a test.\n", bad, many(len(names), "test", "tests"))
	} else {
		fmt.Fprintf(&b, "All good: %s.\n", many(len(names), "test", "tests"))
	}
	return b.String(), bad == 0, results
}

// Prove checks again that saved tests notice wrong answers. The software is
// not touched.
func (k *Kit) Prove(names []string) (string, bool) {
	c, names, err := k.named(names)
	if err != nil {
		return "NOT RUN   " + err.Error() + "\n", false
	}
	var b strings.Builder
	good := true
	for _, n := range names {
		t, err := c.Open(n)
		var p *core.Proof
		if err == nil {
			n = t.Name
			var r *core.Recording
			if r, err = c.Answers(core.Slug(n)); err == nil {
				p, err = t.Prove(r)
			}
		}
		switch {
		case err != nil:
			good = false
			fmt.Fprintf(&b, "UNPROVED  %s: %s\n", n, err)
		case p.Good():
			fmt.Fprintf(&b, "PROVED    %s: %s\n", n, counts(p))
		default:
			good = false
			fmt.Fprintf(&b, "WEAK      %s: %s\n%s", n, counts(p), proof(p, len(t.Steps)))
		}
	}
	if !good {
		b.WriteString("Save a test again to record and prove it: breakmytest save FILE --replace\n")
	}
	return b.String(), good
}

// Compare looks for tests that notice less than in an earlier state in Git.
func (k *Kit) Compare(ctx context.Context, ref string, strict bool) (string, bool) {
	c, err := k.open()
	if err != nil {
		return "NOT COMPARED " + err.Error() + "\n", false
	}
	list, err := c.CompareWith(ctx, ref)
	if err != nil {
		return "NOT COMPARED " + err.Error() + "\n", false
	}
	if len(list) == 0 {
		return "All tests notice as much as before.\n", true
	}
	var b strings.Builder
	good := true
	for i := range list {
		b.WriteString(diff(&list[i]))
		good = good && len(list[i].Weaker) == 0 && !strict
	}
	if good {
		b.WriteString("No test is weaker. A person should look at what the tests expect now.\n")
	} else {
		b.WriteString("A person has to decide whether this is right.\n")
	}
	return b.String(), good
}

// List shows the saved tests.
func (k *Kit) List() (string, bool) {
	c, names, err := k.named(nil)
	if err != nil {
		return err.Error() + "\n", false
	}
	var b strings.Builder
	for _, n := range names {
		t, err := c.Open(n)
		if err != nil {
			fmt.Fprintf(&b, "%s: %s\n", n, err)
			continue
		}
		fmt.Fprintf(&b, "%s", t.Name)
		if t.Why != "" {
			fmt.Fprintf(&b, ": %s", t.Why)
		}
		b.WriteByte('\n')
		for _, s := range t.Steps {
			fmt.Fprintf(&b, "  %s\n", s.Name)
		}
	}
	return b.String(), true
}

// Tool is what an agent can call.
type Tool struct {
	Name, Title, About string
	Schema             map[string]any
	ReadOnly           bool
	call               func(ctx context.Context, args map[string]any) (string, bool)
}

// Instructions tell an agent how to work.
func Instructions() string { return instructions }

type object = map[string]any

func schema(required []string, properties object) object {
	return object{"type": "object", "properties": properties, "required": append([]string{}, required...)}
}

func stepSchema() object {
	text := object{"type": "string"}
	texts := object{"type": "object", "additionalProperties": text}
	return object{
		"type": "object",
		"properties": object{
			"name":               object{"type": "string", "description": "What it does, in a few words"},
			"run":                object{"type": "array", "items": text, "description": `A program and its arguments, without a shell: ["git", "status"]`},
			"stdin":              text,
			"folder":             object{"type": "string", "description": "Where to run it, inside of the project"},
			"http":               object{"type": "string", "description": `Method and address: "POST /users"`},
			"send":               object{"description": "What to send: an object for JSON, or a text"},
			"headers":            texts,
			"ssh":                object{"type": "string", "description": "Name of a server in the configuration"},
			"command":            object{"type": "string", "description": "What to run on that server"},
			"expect":             object{"type": "object", "description": `What has to come back, as {"status": 201, "json.role": "admin", "json.id": {"any": "number"}}. Leave it out to have it written from the real answer`},
			"ignore":             object{"type": "object", "additionalProperties": text, "description": `Places that do not matter, each with a reason: {"json.created": "set by the clock"}`},
			"keep":               object{"type": "object", "additionalProperties": text, "description": `Values for later steps: {"id": "json.id"} makes {{id}}`},
			"wait_up_to_seconds": object{"type": "integer", "description": "Try again until it fits"},
			"timeout_seconds":    object{"type": "integer"},
			"follow_redirects":   object{"type": "boolean"},
		},
	}
}

func strs(v any) (out []string) {
	switch x := v.(type) {
	case string:
		if x != "" {
			out = []string{x}
		}
	case []any:
		for _, y := range x {
			out = append(out, fmt.Sprint(y))
		}
	}
	return out
}

func yes(v any) bool { return v == true || v == "true" }

// parse keeps large numbers as they are.
func parse(args object, name string) (*core.Test, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	var m object
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	delete(m, "replace")
	if name != "" {
		m["test"] = name
	}
	return core.Parse(m)
}

// Tools lists what an agent can do.
func (k *Kit) Tools() []Tool {
	steps := object{"type": "array", "items": stepSchema(), "description": "What to do, in order"}
	names := object{"type": "array", "items": object{"type": "string"}, "description": "Names of tests. Without it, all of them"}
	return []Tool{
		{Name: "how_to", Title: "How to write a test", ReadOnly: true,
			About:  "Explains steps, checks and how to refer to parts of an answer, with an example. Read it before writing the first test.",
			Schema: schema(nil, object{}),
			call:   func(context.Context, map[string]any) (string, bool) { return HowTo(), true }},
		{Name: "try_steps", Title: "Try steps on the software",
			About:  "Carries out steps once and shows the real answers, without saving anything. Use it to look at the software before writing a test. The steps really happen, so add cleanup if they create something.",
			Schema: schema([]string{"steps"}, object{"steps": steps, "cleanup": steps}),
			call: func(ctx context.Context, a map[string]any) (string, bool) {
				t, err := parse(a, "try")
				if err != nil {
					return "NOT TRIED " + err.Error() + "\n", false
				}
				return k.Try(ctx, t)
			}},
		{Name: "save_test", Title: "Prove and save a test",
			About:  "Runs the steps twice, writes expect for steps that have none, alters the answers in every way it can, and saves the test only if it notices all of them. Otherwise it says what the test misses. Leave out expect at first, then check that what was taken from the software is right.",
			Schema: schema([]string{"test", "steps"}, object{"test": object{"type": "string", "description": "Name, such as: create a user"}, "why": object{"type": "string", "description": "What this protects against"}, "steps": steps, "cleanup": steps, "replace": object{"type": "boolean", "description": "Replace the saved test of this name. It must not become weaker"}}),
			call: func(ctx context.Context, a map[string]any) (string, bool) {
				t, err := parse(a, "")
				if err != nil {
					return "NOT SAVED " + err.Error() + "\n", false
				}
				return k.Save(ctx, t, core.SaveOptions{Replace: yes(a["replace"])})
			}},
		{Name: "run_tests", Title: "Run saved tests",
			About:  "Runs saved tests on the real software and says what is wrong. Use it after every change.",
			Schema: schema(nil, object{"names": names}),
			call: func(ctx context.Context, a map[string]any) (string, bool) {
				text, good, _ := k.Run(ctx, strs(a["names"]))
				return text, good
			}},
		{Name: "prove_tests", Title: "Prove saved tests again", ReadOnly: true,
			About:  "Checks that saved tests, also those edited by hand, still notice wrong answers. It works on recorded answers and does not touch the software.",
			Schema: schema(nil, object{"names": names}),
			call: func(_ context.Context, a map[string]any) (string, bool) {
				return k.Prove(strs(a["names"]))
			}},
		{Name: "compare_tests", Title: "Find weakened tests", ReadOnly: true,
			About:  "Compares the tests with an earlier state in Git, and lists those that notice less or expect something else.",
			Schema: schema(nil, object{"with": object{"type": "string", "description": "A branch or commit, such as main. Without it, the last commit"}}),
			call: func(ctx context.Context, a map[string]any) (string, bool) {
				s, _ := a["with"].(string)
				return k.Compare(ctx, s, false)
			}},
		{Name: "list_tests", Title: "List saved tests", ReadOnly: true,
			About:  "Lists the saved tests and their steps.",
			Schema: schema(nil, object{}),
			call:   func(context.Context, map[string]any) (string, bool) { return k.List() }},
	}
}

// Call runs a tool for an agent.
func (k *Kit) Call(ctx context.Context, name string, args map[string]any) (text string, known bool) {
	for _, t := range k.Tools() {
		if t.Name == name {
			text, _ = t.call(ctx, args)
			return text, true
		}
	}
	return "", false
}
