// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Diff says what became of a test.
type Diff struct {
	Test    string   `json:"test"`
	Weaker  []string `json:"weaker,omitempty"`  // it notices less than before
	Changed []string `json:"changed,omitempty"` // it expects something else
}

func partner(old *Test, i int, now *Test) int {
	for j := range now.Steps {
		if now.Steps[j].Name == old.Steps[i].Name {
			return j
		}
	}
	for j := range now.Steps {
		if now.Steps[j].asks() == old.Steps[i].asks() {
			return j
		}
	}
	return -1
}

// Compare looks for wrong answers that the old test noticed and the new one
// does not.
func Compare(old *Test, was *Recording, now *Test, is *Recording) (*Diff, error) {
	d := &Diff{Test: now.Name}
	if err := old.fresh(was); err != nil {
		return nil, fmt.Errorf("the old version cannot be compared: %w", err)
	}
	if err := now.fresh(is); err != nil {
		return nil, err
	}
	for i, r := range was.Steps {
		before := old.Steps[i]
		j := partner(old, i, now)
		if j < 0 {
			d.Weaker = append(d.Weaker, fmt.Sprintf("the step %q is gone", before.Name))
			continue
		}
		after := now.Steps[j]
		if before.asks() != after.asks() {
			d.Changed = append(d.Changed, fmt.Sprintf("%s asks for something else", after.Name))
		}
		type key struct{ path, line, what string }
		places, options := map[key]bool{}, map[key]change{}
		for _, c := range is.Steps[j].changes(j, after.Expect, is.Steps[j].Vars, true) {
			places[key{c.path, c.line, ""}] = true
			options[key{c.path, c.line, c.what}] = c
		}
		lost, gone := map[string][]string{}, []string{}
		var order []string
		for _, c := range r.changes(i, before.Expect, r.Vars, true) {
			if !old.notices(was, c) {
				continue
			}
			place := c.path
			if c.line != "" {
				place = fmt.Sprintf("%s, line %q", c.path, cut(c.line, 90))
			}
			if !places[key{c.path, c.line, ""}] {
				if !slices.Contains(gone, place) {
					gone = append(gone, place)
				}
				continue
			}
			if x, ok := options[key{c.path, c.line, c.what}]; ok && !now.notices(is, x) {
				if place = group(place); c.line != "" {
					place = fmt.Sprintf("%s, line %q", c.path, cut(c.line, 90))
				}
				if lost[place] == nil {
					order = append(order, place)
				}
				if !slices.Contains(lost[place], c.what) {
					lost[place] = append(lost[place], c.what)
				}
			}
		}
		for _, place := range order {
			d.Weaker = append(d.Weaker, fmt.Sprintf("%s: it no longer notices when %s is %s", after.Name, place, strings.Join(lost[place], " or ")))
		}
		for n, place := range gone {
			if n == 10 {
				d.Changed = append(d.Changed, fmt.Sprintf("%s: %d more places are not in the answer any more", after.Name, len(gone)-n))
				break
			}
			d.Changed = append(d.Changed, fmt.Sprintf("%s: %s is not in the answer any more", after.Name, place))
		}
		for _, k := range keys(before.Expect) {
			if v, ok := after.Expect[k]; ok && !equal(v, before.Expect[k]) {
				d.Changed = append(d.Changed, fmt.Sprintf("%s: %s expected %s, and now %s", after.Name, k, brief(before.Expect[k]), brief(v)))
			}
		}
		for k, why := range after.Ignore {
			if !has2(before.Ignore, k) {
				d.Changed = append(d.Changed, fmt.Sprintf("%s: it now ignores %s (%s)", after.Name, k, why))
			}
		}
	}
	return d, nil
}

// Answers reads the recorded answers of a saved test.
func (c *Config) Answers(name string) (*Recording, error) {
	raw, err := os.ReadFile(c.answer(Slug(strings.TrimSuffix(filepath.Base(name), ".json"))))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("it has no recorded answers")
	}
	if err != nil {
		return nil, err
	}
	return readRecording(raw)
}

func readRecording(raw []byte) (*Recording, error) {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	r := &Recording{}
	if err := d.Decode(r); err != nil {
		return nil, fmt.Errorf("its recorded answers cannot be read: %w", err)
	}
	return r, nil
}

func (c *Config) git(ctx context.Context, args ...string) (string, error) {
	g := exec.CommandContext(ctx, "git", append([]string{"-C", c.Dir}, args...)...)
	var problems strings.Builder
	g.Stderr = &problems
	out, err := g.Output()
	if err != nil {
		return "", fmt.Errorf("git: %s", cut(strings.TrimSpace(problems.String()+" "+err.Error()), 200))
	}
	return string(out), nil
}

// CompareWith compares all saved tests with an earlier state in Git, such as
// main. It starts where the two went apart.
func (c *Config) CompareWith(ctx context.Context, ref string) ([]Diff, error) {
	if ref == "" {
		ref = "HEAD"
	}
	if strings.HasPrefix(ref, "-") {
		return nil, errors.New("that is not a name in Git")
	}
	base, err := c.git(ctx, "merge-base", ref, "HEAD")
	if err != nil {
		return nil, err
	}
	base = strings.TrimSpace(base)
	show := func(file string) ([]byte, error) {
		out, err := c.git(ctx, "show", base+":./"+file)
		return []byte(out), err
	}
	folder := filepath.ToSlash(c.Folder)
	listing, err := c.git(ctx, "ls-tree", "--name-only", base, "./"+folder+"/")
	if err != nil {
		return nil, err
	}
	var out []Diff
	for _, f := range strings.Split(strings.TrimSpace(listing), "\n") {
		name, ok := strings.CutSuffix(path.Base(f), ".json")
		if !ok {
			continue
		}
		raw, err := show(folder + "/" + name + ".json")
		if err != nil {
			return nil, err
		}
		old, err := Read(raw)
		if err != nil {
			return nil, fmt.Errorf("%s, as it was: %w", name, err)
		}
		if _, err := os.Stat(c.path(name)); errors.Is(err, os.ErrNotExist) {
			out = append(out, Diff{Test: old.Name, Weaker: []string{"the test is gone"}})
			continue
		}
		now, err := c.Open(name)
		if err != nil {
			return nil, err
		}
		if raw, err = show(folder + "/answers/" + name + ".json"); err != nil {
			return nil, fmt.Errorf("%s had no recorded answers then", name)
		}
		was, err := readRecording(raw)
		if err != nil {
			return nil, err
		}
		is, err := c.Answers(name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		d, err := Compare(old, was, now, is)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if len(d.Weaker)+len(d.Changed) > 0 {
			out = append(out, *d)
		}
	}
	return out, nil
}
