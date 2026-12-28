// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Recording holds the answers that a test was proved with.
type Recording struct {
	Steps  []Recorded       `json:"steps"`
	drafts []map[string]any // what could be expected, for each step
}

// Recorded is the answer to one step.
type Recorded struct {
	Step    string         `json:"step"`
	Asks    string         `json:"asks"` // a mark of the request, to notice changes
	Answer  map[string]any `json:"answer"`
	Vars    map[string]any `json:"vars,omitempty"`
	Changes []string       `json:"changes,omitempty"` // places that differ from run to run
}

// Outcome is how one step went.
type Outcome struct {
	Step     Step
	Answer   map[string]any
	Vars     map[string]any // before the step kept anything
	Problems []string
	Took     time.Duration
}

// play runs steps until one fails. With loose, steps without expectations are
// not judged, as they are about to be recorded.
func (s *session) play(ctx context.Context, steps []Step, loose bool) ([]Outcome, error) {
	var out []Outcome
	for _, step := range steps {
		start := time.Now()
		o := Outcome{Step: step}
		var err error
		for {
			o.Vars = maps.Clone(s.vars)
			if o.Answer, err = s.do(ctx, step); err != nil {
				return append(out, o), fmt.Errorf("%s: %w", step.Name, err)
			}
			o.Problems = nil
			if !loose || step.Expect != nil || has(o.Answer, "no_answer") {
				o.Problems = judge(o.Answer, step.Expect, s.vars)
			}
			// Whatever is wrong with the answer, cleanup needs what it can keep.
			if lost := keep(o.Answer, step.Keep, s.vars); len(o.Problems) == 0 {
				o.Problems = lost
			}
			if len(o.Problems) == 0 || ctx.Err() != nil || time.Since(start) >= time.Duration(step.Wait)*time.Second {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		o.Took = time.Since(start)
		out = append(out, o)
		if len(o.Problems) > 0 {
			break
		}
	}
	return out, nil
}

func keep(answer map[string]any, what map[string]string, vars map[string]any) (problems []string) {
	for name, path := range what {
		places, _ := find(answer, path)
		if len(places) != 1 {
			problems = append(problems, fmt.Sprintf("keep %s: %s leads to %d places in the answer", name, path, len(places)))
			continue
		}
		vars[name] = places[0].value
	}
	slices.Sort(problems)
	return problems
}

func failed(o []Outcome) *Outcome {
	if n := len(o); n > 0 && len(o[n-1].Problems) > 0 {
		return &o[n-1]
	}
	return nil
}

// Run carries out a test, and always cleans up.
func (c *Config) Run(ctx context.Context, t *Test) ([]Outcome, error) { return c.run(ctx, t, false) }

func (c *Config) run(ctx context.Context, t *Test, loose bool) ([]Outcome, error) {
	s := c.session()
	out, err := s.play(ctx, t.Steps, loose)
	good := err == nil && failed(out) == nil
	for _, step := range t.Cleanup { // each one, whatever became of the others
		o, e := s.play(context.WithoutCancel(ctx), []Step{step}, false)
		if !good {
			continue
		}
		if e != nil {
			return out, fmt.Errorf("the steps worked, but not the cleanup: %w", e)
		}
		if f := failed(o); f != nil {
			f.Step.Name = "cleanup, " + f.Step.Name
			return append(out, *f), nil
		}
	}
	return out, err
}

// Try carries out steps once, so that somebody can look at the answers.
func (c *Config) Try(ctx context.Context, t *Test) ([]Outcome, error) { return c.run(ctx, t, true) }

// Failure is a test that did not pass while it was being recorded.
type Failure struct {
	Outcomes []Outcome
	Second   bool
}

func (f Failure) Error() string { return "the software does not do what the test expects" }

// Record runs a test twice, fills in what it does not expect yet, and returns
// it with its answers. drafted names the steps that were filled in.
func (c *Config) Record(ctx context.Context, t *Test) (full *Test, rec *Recording, drafted []string, err error) {
	var runs [2][]Outcome
	for i := range runs {
		begin := time.Now()
		if runs[i], err = c.run(ctx, t, true); err != nil {
			return nil, nil, nil, err
		}
		for j, o := range runs[i] {
			for _, k := range []string{"status", "exit"} {
				if i == 1 && j < len(runs[0]) && !equal(o.Answer[k], runs[0][j].Answer[k]) && !has(o.Answer, "no_answer") {
					return nil, nil, nil, fmt.Errorf("%s: the second time, %s was %v instead of %v. A test has to work again and again: undo what it does in cleanup, or use {{unique}} in names", o.Step.Name, k, o.Answer[k], runs[0][j].Answer[k])
				}
			}
		}
		if failed(runs[i]) != nil {
			return nil, nil, nil, Failure{runs[i], i == 1}
		}
		if i == 0 { // so that times differ
			time.Sleep(time.Until(begin.Add(1100 * time.Millisecond)))
		}
	}
	secrets := map[string]bool{}
	for _, o := range slices.Concat(runs[0], runs[1]) {
		collect(o.Answer, secrets)
	}
	copied := *t
	copied.Steps = slices.Clone(t.Steps)
	rec = &Recording{}
	for i, a := range runs[0] {
		b, step := runs[1][i], &copied.Steps[i]
		x, y := reveal(a, step), reveal(b, step)
		x, y = scrub(x, secrets).(map[string]any), scrub(y, secrets).(map[string]any) // a password can come back in other places too
		d := &differ{}
		tx, ty := d.name(x, a.Vars), d.name(y, b.Vars)
		d.walk("", tx, ty)
		draft, err := draft(tx.(map[string]any), append(step.unread(x), d.changes...))
		for k := range draft {
			for i := range step.Ignore {
				if i != "*" && covers(x, i, k) {
					delete(draft, k)
				}
			}
		}
		rec.drafts = append(rec.drafts, draft)
		if step.Expect == nil {
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %w", step.Name, err)
			}
			step.Expect = draft
			drafted = append(drafted, step.Name)
		}
		slices.Sort(d.changes)
		rec.Steps = append(rec.Steps, Recorded{step.Name, step.mark(), x, used(a.Vars, copied.Steps[i:]), d.changes})
	}
	for i := range rec.Steps {
		r := &rec.Steps[i]
		r.Vars, _ = scrub(r.Vars, secrets).(map[string]any)
	}
	return &copied, rec, drafted, nil
}

// unread lists the lines that a step ignores.
func (s *Step) unread(answer map[string]any) (out []string) {
	for i := range s.Ignore {
		where, pattern, ok := strings.Cut(i, ":")
		text, isText := answer[where].(string)
		if !ok || !isText {
			continue
		}
		for n, l := range lines(text) {
			if glob(strings.TrimSpace(pattern), l) {
				out = append(out, fmt.Sprintf("%s#%d", where, n))
			}
		}
	}
	return out
}

// used leaves out variables that nothing refers to.
func used(vars map[string]any, steps []Step) map[string]any {
	out := map[string]any{}
	for _, s := range steps {
		all := s.asks() + brief(s.Name) + Pretty(s.Expect)
		for k, v := range vars {
			if strings.Contains(all, k) {
				out[k] = v
			}
		}
	}
	return out
}

var private = regexp.MustCompile(`(?i)(token|secret|password|passwd|passphrase|api_?key|cookie|credentials?|private_?key|session(_?id)?|authorization)$`)

const hidden = "(hidden)"

// reveal returns the part of an answer that is worth keeping. Cookies and
// other headers stay out, unless the test looks at them.
func reveal(o Outcome, step *Step) map[string]any {
	out := maps.Clone(o.Answer)
	delete(out, "ms")
	if h, ok := out["headers"].(map[string]any); ok {
		few := map[string]any{}
		for k, v := range h {
			if k == "content-type" || k == "location" || has(step.Expect, "headers."+k) || slices.Contains(slices.Collect(maps.Values(step.Keep)), "headers."+k) {
				few[k] = v
			}
		}
		out["headers"] = few
	}
	out, _ = scrub(out, nil).(map[string]any) // a copy
	mask(out)
	return out
}

func mask(v any) {
	switch x := v.(type) {
	case []any:
		for i := range x {
			mask(x[i])
		}
	case map[string]any:
		for k, y := range x {
			if s, ok := y.(string); ok && private.MatchString(k) && s != "" {
				x[k] = hidden
			} else {
				mask(y)
			}
		}
	}
}

// collect finds passwords, tokens and the like by the names of their fields.
func collect(v any, into map[string]bool) {
	switch x := v.(type) {
	case []any:
		for i := range x {
			collect(x[i], into)
		}
	case map[string]any:
		for k, y := range x {
			if s, ok := y.(string); ok && private.MatchString(k) && len(s) >= 6 && s != hidden {
				into[s] = true
			} else {
				collect(y, into)
			}
		}
	}
}

func scrub(v any, secrets map[string]bool) any {
	switch x := v.(type) {
	case string:
		for s := range secrets {
			x = strings.ReplaceAll(x, s, hidden)
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = scrub(x[i], secrets)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k := range x {
			out[k] = scrub(x[k], secrets)
		}
		return out
	}
	return v
}

type differ struct{ changes []string }

var texts = []string{"stdout", "stderr", "body"}

// name puts {{variables}} back where their values appear.
func (d *differ) name(v any, vars map[string]any) any {
	type pair struct{ value, name string }
	var pairs []pair
	numbers := map[string]string{}
	for k, x := range vars {
		if s, ok := x.(string); ok && len(s) >= 4 {
			pairs = append(pairs, pair{s, "{{" + k + "}}"})
		} else if _, ok := number(x); ok {
			numbers[plain(x)] = "{{" + k + "}}"
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if n := len(b.value) - len(a.value); n != 0 {
			return n
		}
		return strings.Compare(a.name, b.name)
	})
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case string:
			for _, p := range pairs {
				x = strings.ReplaceAll(x, p.value, p.name)
			}
			return x
		case []any:
			out := make([]any, len(x))
			for i := range x {
				out[i] = walk(x[i])
			}
			return out
		case map[string]any:
			out := map[string]any{}
			for k := range x {
				out[k] = walk(x[k])
			}
			return out
		}
		if n, ok := number(v); ok && n > 9 { // small numbers are the same by chance
			if name, ok := numbers[plain(v)]; ok {
				return name
			}
		}
		return v
	}
	out := walk(v)
	if m, ok := out.(map[string]any); ok { // these are never a variable
		for _, k := range []string{"exit", "status"} {
			if has(m, k) {
				m[k] = v.(map[string]any)[k]
			}
		}
	}
	return out
}

var (
	day   = regexp.MustCompile(`\d{4}-\d\d-\d\d`)
	clock = regexp.MustCompile(`^(\d{10}|\d{13})(\.\d+)?$`)
	hours = regexp.MustCompile(`^(\d{1,2}):(\d\d)(:\d\d)?`)
	piece = regexp.MustCompile(`\{\{[\w.-]+\}\}|\d{4}-\d\d-\d\d([T ]\d\d:\d\d(:\d\d)?([.,]\d+)?(Z|[+-]\d\d:?\d\d)?)?|\d{1,2}:\d\d(:\d\d)?([.,]\d+)?|[\pL\pN_]+([.][\pL\pN_]+)*|[^\pL\pN_{]+|.`)
)

// now tells whether a value has a time close to the present in it.
func now(s string) bool {
	for _, p := range piece.FindAllString(s, -1) {
		if d := day.FindString(p); d != "" {
			if t, err := time.Parse("2006-01-02", d); err == nil && time.Since(t).Abs() < 48*time.Hour {
				return true
			}
		}
		if clock.MatchString(p) {
			n, _ := strconv.ParseInt(p[:10], 10, 64)
			if time.Since(time.Unix(n, 0)).Abs() < 24*time.Hour {
				return true
			}
		}
		if m := hours.FindStringSubmatch(p); m != nil {
			h, _ := strconv.Atoi(m[1])
			min, _ := strconv.Atoi(m[2])
			for _, t := range []time.Time{time.Now(), time.Now().UTC()} {
				if gap := (h*60 + min) - (t.Hour()*60 + t.Minute()); gap > -5 && gap < 5 {
					return true
				}
			}
		}
	}
	return false
}

func (d *differ) walk(path string, a, b any) {
	at := func(k string) string {
		if path == "" {
			return k
		}
		return path + "." + k
	}
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			break
		}
		for _, k := range keys(x) {
			if s, isText := x[k].(string); isText && path == "" && slices.Contains(texts, k) {
				t, _ := y[k].(string)
				d.text(k, s, t)
			} else if !has(y, k) {
				d.changes = append(d.changes, at(k))
			} else {
				d.walk(at(k), x[k], y[k])
			}
		}
		return
	case []any:
		if y, ok := b.([]any); ok && len(x) == len(y) {
			for i := range x {
				d.walk(at(strconv.Itoa(i)), x[i], y[i])
			}
			return
		}
	}
	if !equal(a, b) || strings.Contains(plain(a), hidden) || now(plain(a)) {
		d.changes = append(d.changes, path)
	}
}

// text notes lines that change as stdout#3, and single words of a line that
// changes otherwise little as stdout#3.5.
func (d *differ) text(k, a, b string) {
	x, y := lines(a), lines(b)
	for i, l := range x {
		at := fmt.Sprintf("%s#%d", k, i)
		if len(x) != len(y) {
			if !slices.Contains(y, l) || now(l) || strings.Contains(l, hidden) {
				d.changes = append(d.changes, at)
			}
			continue
		}
		p, q := piece.FindAllString(l, -1), piece.FindAllString(y[i], -1)
		if len(p) != len(q) || strings.Contains(l, hidden) {
			d.changes = append(d.changes, at)
			continue
		}
		for j := range p {
			if p[j] != q[j] || now(p[j]) {
				d.changes = append(d.changes, fmt.Sprintf("%s.%d", at, j))
			}
		}
	}
	if len(x) != len(y) {
		d.changes = append(d.changes, k+"#*")
	}
}

const tooMany = 60

// draft writes expectations for an answer: exact where it stayed the same,
// and the kind of value where it did not.
func draft(a map[string]any, changes []string) (map[string]any, error) {
	out := map[string]any{}
	for _, k := range []string{"status", "exit"} {
		if has(a, k) {
			out[k] = a[k]
		}
	}
	for _, k := range texts {
		if s, ok := a[k].(string); ok {
			l, err := draftLines(k, lines(s), changes)
			if err != nil {
				return nil, err
			}
			out[k] = l
		}
	}
	if v, ok := a["json"]; ok {
		e := map[string]any{}
		draftJSON("json", v, changes, e)
		if len(e) > tooMany {
			for _, c := range changes {
				if strings.HasPrefix(c, "json") {
					return nil, fmt.Errorf("the answer has %d values, and some change each time. Write expect yourself for those that matter, and ignore the rest with a reason, as in {\"*\": \"why\"}", len(e))
				}
			}
			e = map[string]any{"json": map[string]any{"equals": v}}
		}
		maps.Copy(out, e)
	}
	return out, nil
}

func draftJSON(path string, v any, changes []string, out map[string]any) {
	changed := slices.Contains(changes, path)
	switch x := v.(type) {
	case map[string]any:
		if changed {
			out[path] = map[string]any{"any": "object"}
			return
		}
		if len(x) == 0 {
			out[path] = map[string]any{"equals": x}
		}
		for k := range x {
			draftJSON(path+"."+k, x[k], changes, out)
		}
		return
	case []any:
		if changed {
			out[path] = map[string]any{"count": map[string]any{"min": num(float64(min(len(x), 1)))}}
			return
		}
		out[path] = map[string]any{"count": num(float64(len(x)))}
		for i := range x {
			draftJSON(path+"."+strconv.Itoa(i), x[i], changes, out)
		}
		return
	}
	if !changed {
		out[path] = v
		return
	}
	kind := "value"
	switch s := v.(type) {
	case string:
		if kind = "text"; strings.TrimSpace(s) == "" {
			kind = "value"
		}
	case bool:
		kind = "bool"
	default:
		if _, ok := number(v); ok {
			kind = "number"
		}
	}
	out[path] = map[string]any{"any": kind}
}

func draftLines(k string, a []string, changes []string) (any, error) {
	if len(a) == 0 {
		return "", nil
	}
	if len(a) > 3*tooMany {
		return nil, fmt.Errorf("%s has %d lines. Write expect yourself for those that matter, and ignore the rest with a reason, as in {\"*\": \"why\"}", k, len(a))
	}
	loose := slices.Contains(changes, k+"#*")
	var out []any
	for i, l := range a {
		at := fmt.Sprintf("%s#%d", k, i)
		switch {
		case slices.Contains(changes, at):
			if !loose {
				out = append(out, "<any>")
			}
		case !loose || l != "":
			p := piece.FindAllString(l, -1)
			for j := range p {
				if slices.Contains(changes, fmt.Sprintf("%s.%d", at, j)) {
					p[j] = "<any>"
				}
			}
			out = append(out, strings.Join(p, ""))
		}
	}
	if !loose {
		return map[string]any{"lines": out}, nil
	}
	if len(out) == 0 {
		return nil, errors.New(k + " is different each time. Write expect yourself")
	}
	return map[string]any{"has_lines": out}, nil
}
