// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/marufyunus/breakmytest/internal/core"
)

func checkList() [][2]string { return core.Checks() }

func indent(s, by string) string {
	return by + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n"+by)
}

func short(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "") + fmt.Sprintf("\n... (%d more characters)", len(s)-n)
	}
	return s
}

// answers shows what came back, for an agent that wants to write a test.
func answers(list []core.Outcome) string {
	var b strings.Builder
	for _, o := range list {
		state := "OK"
		if len(o.Problems) > 0 {
			state = "PROBLEM"
		}
		fmt.Fprintf(&b, "%s: %s\n", state, o.Step.Name)
		for _, p := range o.Problems {
			fmt.Fprintf(&b, "  %s\n", p)
		}
		fmt.Fprintf(&b, "%s\n", indent(short(core.Pretty(o.Answer), 12000), "  "))
	}
	return b.String()
}

func failure(name string, o core.Outcome) string {
	s := fmt.Sprintf("FAILED    %s\n", name)
	s += fmt.Sprintf("  step    %s\n", o.Step.Name)
	for n, p := range o.Problems {
		if n == 12 {
			s += fmt.Sprintf("  wrong   ... and %d more\n", len(o.Problems)-n)
			break
		}
		s += fmt.Sprintf("  wrong   %s\n", p)
	}
	return s
}

func many(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

func counts(p *core.Proof) string {
	s := fmt.Sprintf("noticed %d of %s", p.Caught, many(p.Total, "wrong answer", "wrong answers"))
	if p.Ignored > 0 {
		s += fmt.Sprintf(", %d ignored", p.Ignored)
	}
	return s
}

// proof shows what a test does not notice.
func proof(p *core.Proof, steps int) string {
	var b strings.Builder
	last := ""
	for n, m := range p.Missed {
		if n == 25 {
			fmt.Fprintf(&b, "  MISSED  ... and %d more places\n", len(p.Missed)-n)
			break
		}
		if m.Step != last && steps > 1 {
			fmt.Fprintf(&b, "  step    %s\n", m.Step)
		}
		last = m.Step
		fmt.Fprintf(&b, "  MISSED  %s\n", m)
	}
	for _, n := range p.Notes {
		fmt.Fprintf(&b, "  NOTE    %s\n", n)
	}
	return b.String()
}

func diff(d *core.Diff) string {
	var b strings.Builder
	state := "CHANGED"
	if len(d.Weaker) > 0 {
		state = "WEAKER"
	}
	fmt.Fprintf(&b, "%-9s %s\n", state, d.Test)
	for _, s := range d.Weaker {
		fmt.Fprintf(&b, "  weaker  %s\n", s)
	}
	for _, s := range d.Changed {
		fmt.Fprintf(&b, "  now     %s\n", s)
	}
	return b.String()
}

// saved tells how saving went. good is false if nothing was written.
func saved(s *core.Saved, err error) (text string, good bool) {
	var f core.Failure
	if errors.As(err, &f) {
		text = failure(s.Test.Name, f.Outcomes[len(f.Outcomes)-1])
		if f.Second {
			return text + "It worked the first time, but not the second. Undo what the test does in cleanup, use {{unique}} in names, or wait_up_to_seconds if it takes time. It was not saved.\n", false
		}
		return text + "The software does not do what the test expects, so it was not saved. Find out which of the two is wrong.\n", false
	}
	if err != nil {
		return "NOT SAVED " + err.Error() + "\n", false
	}
	name := s.Test.Name
	if !s.Proof.Good() {
		text = fmt.Sprintf("REJECTED  %s: %s\n", name, counts(s.Proof)) + proof(s.Proof, len(s.Test.Steps)) +
			"It was not saved. Add checks to expect, or name places in ignore with the reason why they do not matter.\n"
		if len(s.Proof.Add) > 0 {
			text += "This would notice them, if these answers are right:\n"
			for _, step := range s.Test.Steps {
				if add := s.Proof.Add[step.Name]; add != nil {
					text += "  " + step.Name + "\n" + indent(short(core.Pretty(map[string]any{"expect": add}), 4000), "    ") + "\n"
				}
			}
		}
		return text, false
	}
	if !s.Written {
		return diff(s.Diff) + "It would notice less than the saved test, so the saved one stays. Fix the software, or let a person decide:\nbreakmytest save FILE --replace --weaker\n", false
	}
	text = fmt.Sprintf("ACCEPTED  %s: %s\n  file    %s\n", name, counts(s.Proof), s.File)
	if len(s.Drafted) > 0 {
		text += "I took this from the software as it is now. Check that it is right, and that nothing here will be different tomorrow, such as days left:\n"
		for _, step := range s.Test.Steps {
			if !slices.Contains(s.Drafted, step.Name) {
				continue
			}
			text += "  " + step.Name + "\n" + indent(short(core.Pretty(step.Expect), 6000), "    ") + "\n"
		}
	}
	if s.Diff != nil && len(s.Diff.Weaker)+len(s.Diff.Changed) > 0 {
		text += "Compared with the version before:\n" + diff(s.Diff)
	}
	return text, true
}

func took(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}
