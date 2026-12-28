// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// change is one way in which an answer could be wrong.
type change struct {
	step   int
	path   string // such as json.items.0.name
	line   string // for texts, the line that it is about
	what   string // such as "empty"
	answer map[string]any
}

// Miss is something that could go wrong without the test noticing.
type Miss struct {
	Step  string   `json:"step"`
	Place string   `json:"place"`
	Line  string   `json:"line,omitempty"`
	Was   string   `json:"was"`
	Could []string `json:"could"`
	Never bool     `json:"never_checked"`
}

func (m Miss) String() string {
	place := m.Place
	if m.Line != "" {
		place = fmt.Sprintf("%s, line %q", place, cut(m.Line, 90))
	}
	if m.Never {
		return place + " is never checked"
	}
	could := m.Could
	if len(could) > 4 {
		could = append(slices.Clone(could[:4]), fmt.Sprintf("%d more", len(could)-4))
	}
	s := fmt.Sprintf("%s could be %s", place, strings.Join(could, " or "))
	if m.Line == "" && m.Was != "" {
		s += ", and was " + m.Was
	}
	return s
}

// Proof is how well a test notices wrong answers.
type Proof struct {
	Caught  int    `json:"caught"`
	Total   int    `json:"total"`
	Ignored int    `json:"ignored"`
	Missed  []Miss `json:"missed,omitempty"`
	// Add holds checks that would notice what was missed, by step.
	Add   map[string]map[string]any `json:"add,omitempty"`
	Notes []string                  `json:"notes,omitempty"`
}

// Good tells whether the test can be trusted.
func (p *Proof) Good() bool { return p.Total > 0 && p.Caught == p.Total && len(p.Notes) == 0 }

var opposites = map[string]string{
	"up": "down", "enabled": "disabled", "active": "inactive", "running": "stopped", "online": "offline", "ok": "failed",
	"success": "failure", "succeeded": "failed", "passed": "failed", "healthy": "unhealthy", "true": "false",
	"established": "idle", "connected": "disconnected", "ready": "notready", "open": "closed", "valid": "invalid", "full": "init",
	"complete": "incomplete", "allowed": "denied", "accepted": "rejected", "available": "unavailable", "synced": "unsynced",
}

func init() {
	for a, b := range maps.Clone(opposites) {
		if _, taken := opposites[b]; !taken {
			opposites[b] = a
		}
	}
}

func opposite(w string) (string, bool) {
	o, ok := opposites[strings.ToLower(w)]
	switch {
	case !ok:
	case w == strings.ToUpper(w):
		o = strings.ToUpper(o)
	case w[:1] == strings.ToUpper(w[:1]):
		o = strings.ToUpper(o[:1]) + o[1:]
	}
	return o, ok
}

// alter gives versions of a line that mean something else: one for each number
// and each word such as up or enabled. fixed tells which pieces stay the same
// from run to run.
func alter(l string, fixed func(piece int) bool) (out [][2]string) {
	p := piece.FindAllString(l, -1)
	for i, w := range p {
		if !fixed(i) || len(out) == 20 {
			continue
		}
		other, ok := opposite(w)
		if n, err := strconv.ParseFloat(w, 64); err == nil && w[0] <= '9' {
			other, ok = strconv.FormatFloat(n+1, 'f', -1, 64), true
		}
		if ok {
			out = append(out, [2]string{fmt.Sprintf("%q instead of %q", other, w), strings.Join(slices.Concat(p[:i], []string{other}, p[i+1:]), "")})
		}
	}
	if len(out) == 0 && fixed(0) {
		out = append(out, [2]string{"different", "something else"})
	}
	return out
}

// changes lists the ways in which an answer could be wrong. ranged tells what
// limits a place has, as a value inside of them is not wrong. With deep, there
// are more of them, to compare two versions of a test.
func (r Recorded) changes(step int, expect map[string]any, vars map[string]any, deep bool) []change {
	var out []change
	add := func(path []string, what string, v any) {
		out = append(out, change{step: step, path: strings.Join(path, "."), what: what, answer: with(r.Answer, path, v).(map[string]any)})
	}
	limits := func(path string) (low, high bool) {
		for k, spec := range expect {
			check, err := asCheck(fill(spec, vars))
			if err != nil || !has(check, "min") && !has(check, "max") {
				continue
			}
			places, _ := find(r.Answer, k)
			if slices.ContainsFunc(places, func(f found) bool { return strings.Join(f.path, ".") == path }) {
				low, high = low || has(check, "min"), high || has(check, "max")
			}
		}
		return low, high
	}
	if v, ok := r.Answer["exit"]; ok {
		if equal(v, num(0)) {
			add([]string{"exit"}, "1", num(1))
		} else {
			add([]string{"exit"}, "0", num(0))
		}
	}
	if n, ok := number(r.Answer["status"]); ok {
		if n < 400 {
			add([]string{"status"}, "500", num(500))
		} else {
			add([]string{"status"}, "200", num(200))
		}
	}
	for k := range expect {
		if h, ok := strings.CutPrefix(k, "headers."); ok {
			if m, _ := r.Answer["headers"].(map[string]any); has(m, h) {
				add([]string{"headers", h}, "missing", gone{})
				add([]string{"headers", h}, "different", "something else")
			}
		}
	}
	var walk func(path []string, v any)
	walk = func(path []string, v any) {
		at := strings.Join(path, ".")
		varies := slices.Contains(r.Changes, at)
		inside := len(path) > 1
		if _, err := strconv.Atoi(path[len(path)-1]); err == nil {
			inside = false // entries of a list are removed below
		}
		if inside {
			add(path, "missing", gone{})
		}
		switch x := v.(type) {
		case map[string]any:
			if !varies {
				for _, k := range keys(x) {
					walk(append(slices.Clone(path), k), x[k])
				}
			}
			return
		case []any:
			if len(x) == 0 {
				if !varies {
					add(path, "a list with entries", []any{"unexpected"})
				}
				return
			}
			add(path, "empty", []any{})
			if varies {
				return
			}
			if len(x) > 1 {
				add(path, "one entry short", x[:len(x)-1])
			}
			add(path, "one entry longer", append(slices.Clone(x), x[len(x)-1]))
			for i := range x {
				walk(append(slices.Clone(path), strconv.Itoa(i)), x[i])
			}
			return
		case bool:
			if varies {
				add(path, "empty", nil)
			} else {
				add(path, fmt.Sprint(!x), !x)
			}
			return
		case string:
			if x == "" {
				add(path, "different", "unexpected")
				return
			}
			add(path, "empty", "")
			if o, ok := opposite(x); !varies {
				if !ok {
					o = "something else"
				}
				add(path, "different", o)
			}
			if deep {
				half := []rune(x)
				add(path, "cut off", string(half[:len(half)/2]))
				add(path, "without its beginning", string(half[len(half)/2:]))
			}
			return
		case nil:
			if !varies {
				add(path, "different", "unexpected")
			}
			return
		}
		n, _ := number(v)
		if deep {
			for _, f := range []float64{0.01, 0.1, 0.5, 2, 10, 100} {
				if n != 0 {
					add(path, fmt.Sprintf("%v times as much", f), num(n*f))
				}
			}
		}
		low, high := limits(at)
		if low || high {
			if low {
				small := 0.0
				if n >= 10 {
					small = float64(int64(n / 10))
				}
				if n > 0 {
					add(path, "as low as "+plain(num(small)), num(small))
				}
			}
			if high && n != 0 {
				add(path, "as high as "+plain(num(n*10)), num(n*10))
			}
			return
		}
		if varies {
			add(path, "empty", nil)
			return
		}
		add(path, "different", num(n+1))
		if n != 0 {
			add(path, "0", num(0))
		}
	}
	if v, ok := r.Answer["json"]; ok {
		walk([]string{"json"}, v)
	}
	for _, k := range texts {
		s, ok := r.Answer[k].(string)
		if !ok {
			continue
		}
		if strings.TrimSpace(s) == "" {
			add([]string{k}, "a message", "something unexpected")
			continue
		}
		add([]string{k}, "empty", "")
		all := strings.Split(s, "\n")
		for i, l := range all {
			if strings.TrimSpace(l) == "" {
				continue
			}
			line := strings.Join(strings.Fields(l), " ")
			put := func(what string, l ...string) {
				text := strings.Join(slices.Concat(all[:i], l, all[i+1:]), "\n")
				out = append(out, change{step, k, line, what, with(r.Answer, []string{k}, text).(map[string]any)})
			}
			put("missing")
			if at := fmt.Sprintf("%s#%d", k, i); !slices.Contains(r.Changes, at) {
				for _, a := range alter(line, func(p int) bool { return !slices.Contains(r.Changes, fmt.Sprintf("%s.%d", at, p)) }) {
					put(a[0], a[1])
				}
			}
		}
	}
	return out
}

// notices tells whether a test fails with a wrong answer. Later steps can be
// the ones that notice.
func (t *Test) notices(rec *Recording, c change) bool {
	step := t.Steps[c.step]
	vars := maps.Clone(rec.Steps[c.step].Vars)
	if vars == nil {
		vars = map[string]any{}
	}
	if len(judge(c.answer, step.Expect, vars)) > 0 {
		return true
	}
	before, after := map[string]any{}, map[string]any{}
	keep(rec.Steps[c.step].Answer, step.Keep, before)
	if len(keep(c.answer, step.Keep, after)) > 0 {
		return true
	}
	wrong := map[string]any{}
	for k := range after {
		if !equal(before[k], after[k]) {
			wrong[k] = after[k]
		}
	}
	if len(wrong) == 0 {
		return false
	}
	for i := c.step + 1; i < len(t.Steps); i++ {
		for k := range wrong { // the software would be asked for something else
			if refers(t.Steps[i].asks(), k) {
				return true
			}
		}
		vars := maps.Clone(rec.Steps[i].Vars)
		if vars == nil {
			vars = map[string]any{}
		}
		maps.Copy(vars, wrong)
		if len(judge(rec.Steps[i].Answer, t.Steps[i].Expect, vars)) > 0 {
			return true
		}
	}
	return false
}

func refers(s, name string) bool {
	return slices.ContainsFunc(variable.FindAllStringSubmatch(s, -1), func(m []string) bool { return m[1] == name })
}

// covers tells whether the place at path lies at or below what pattern names.
func covers(answer map[string]any, pattern, path string) bool {
	places, _ := find(answer, pattern)
	return slices.ContainsFunc(places, func(f found) bool {
		p := strings.Join(f.path, ".")
		return path == p || strings.HasPrefix(path, p+".")
	})
}

func glob(pattern, s string) bool {
	parts := strings.Split(strings.Join(strings.Fields(pattern), " "), "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$").MatchString(s)
}

// ignored tells which entry of ignore a change falls under.
func (t *Test) ignored(rec *Recording, c change) string {
	step, answer := t.Steps[c.step], rec.Steps[c.step].Answer
	for k := range step.Ignore {
		if k == "*" {
			continue
		}
		if where, pattern, ok := strings.Cut(k, ":"); ok && slices.Contains(texts, where) {
			if c.path == where && c.line != "" && glob(strings.TrimSpace(pattern), c.line) {
				return k
			}
		} else if covers(answer, k, c.path) {
			return k
		}
	}
	if !has2(step.Ignore, "*") {
		return ""
	}
	// What the test does look at still has to be looked at properly.
	if c.line != "" { // of a text, that is whatever its checks find
		if t.notices(rec, c) {
			return ""
		}
		return "*"
	}
	if c.path == "exit" || c.path == "status" {
		return ""
	}
	for k, spec := range step.Expect {
		m, _ := spec.(map[string]any)
		if len(m) == 1 && (has(m, "count") || has(m, "any")) { // says nothing of what is inside
			if places, _ := find(answer, k); !slices.ContainsFunc(places, func(f found) bool { return strings.Join(f.path, ".") == c.path }) {
				continue
			}
		}
		if covers(answer, k, c.path) {
			return ""
		}
	}
	return "*"
}

func has2(m map[string]string, k string) bool { _, ok := m[k]; return ok }

// fresh says why a recording does not belong to a test.
func (t *Test) fresh(rec *Recording) error {
	if len(rec.Steps) != len(t.Steps) {
		return errors.New("its steps changed since its answers were recorded")
	}
	for i := range t.Steps {
		if rec.Steps[i].Asks != t.Steps[i].mark() {
			return fmt.Errorf("the step %q changed since its answer was recorded", t.Steps[i].Name)
		}
		if p := judge(rec.Steps[i].Answer, t.Steps[i].Expect, rec.Steps[i].Vars); len(p) > 0 {
			return fmt.Errorf("the recorded answer of %q does not fit what the test expects: %s", t.Steps[i].Name, strings.Join(p, "; "))
		}
	}
	return nil
}

// Prove changes the recorded answers, one place at a time, and looks whether
// the test notices. It never touches the software.
func (t *Test) Prove(rec *Recording) (*Proof, error) {
	if err := t.fresh(rec); err != nil {
		return nil, err
	}
	p := &Proof{}
	type place struct {
		step       int
		path, line string
	}
	var order []place
	missed, tried := map[place]*Miss{}, map[place]int{}
	hits := map[place]int{}
	usedIgnore := map[string]bool{}
	for i, r := range rec.Steps {
		step := t.Steps[i]
		for _, c := range r.changes(i, step.Expect, r.Vars, false) {
			if k := t.ignored(rec, c); k != "" {
				usedIgnore[fmt.Sprint(i, k)] = true
				p.Ignored++
				continue
			}
			p.Total++
			at := place{i, group(c.path), c.line}
			tried[at]++
			if t.notices(rec, c) {
				p.Caught++
				hits[at]++
				continue
			}
			m := missed[at]
			if m == nil {
				places, _ := find(r.Answer, c.path)
				m = &Miss{Step: step.Name, Place: at.path, Line: c.line}
				if len(places) == 1 && at.path == c.path {
					m.Was = cut(brief(places[0].value), 60)
				}
				missed[at] = m
				order = append(order, at)
			}
			if !slices.Contains(m.Could, c.what) {
				m.Could = append(m.Could, c.what)
			}
		}
		for k := range step.Ignore {
			if k != "*" && !usedIgnore[fmt.Sprint(i, k)] {
				p.Notes = append(p.Notes, fmt.Sprintf("%s: ignore names %q, which is not in the answer", step.Name, k))
			}
		}
		if has2(step.Ignore, "*") && !slices.ContainsFunc(keys(step.Expect), func(k string) bool { return k != "exit" && k != "status" }) && len(step.Keep) == 0 {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: it ignores everything and expects nothing of what came back", step.Name))
		}
	}
	for _, at := range order {
		m := missed[at]
		m.Never = hits[at] == 0 && tried[at] > 1
		p.Missed = append(p.Missed, *m)
		if at.step < len(rec.drafts) {
			for k, v := range rec.drafts[at.step] {
				if g := group(k); g == at.path || k == "json" && strings.HasPrefix(at.path, "json") {
					if p.Add == nil {
						p.Add = map[string]map[string]any{}
					}
					if p.Add[m.Step] == nil {
						p.Add[m.Step] = map[string]any{}
					}
					p.Add[m.Step][k] = v
				}
			}
		}
	}
	return p, nil
}

func group(path string) string {
	w := strings.Split(path, ".")
	for i := range w {
		if i > 0 && strings.Trim(w[i], "0123456789") == "" {
			w[i] = "*"
		}
	}
	return strings.Join(w, ".")
}
