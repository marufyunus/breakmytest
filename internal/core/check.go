// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The checks that an expectation can use beside a plain value.
var checks = map[string]string{
	"equals":    "is exactly this, also for lists and objects",
	"not":       "is anything but this",
	"any":       "is a value of this kind: text (not empty), number, bool, list, object or value",
	"min":       "is a number, at least this",
	"max":       "is a number, at most this",
	"contains":  "is a text with this in it, or a list with this entry. A list means all of them",
	"lacks":     "is a text or list without this",
	"matches":   "is a text that fits this regular expression",
	"one_of":    "is one of these values",
	"count":     "is a list with this many entries. Takes a number, or min and max",
	"lines":     "is a text with exactly these lines. <any> stands for anything",
	"has_lines": "is a text that has each of these lines. <any> stands for anything",
	"times":     "is a text in which each of these appears this often",
}

var kinds = []string{"text", "number", "bool", "list", "object", "value"}

// asCheck tells a check such as {"min": 1} from a plain value.
func asCheck(spec any) (map[string]any, error) {
	m, ok := spec.(map[string]any)
	if !ok {
		return map[string]any{"equals": spec}, nil
	}
	if len(m) == 0 {
		return nil, errors.New(`{} checks nothing. For an empty object, use {"equals": {}}`)
	}
	for k, v := range m {
		_, isList := v.([]any)
		_, isMap := v.(map[string]any)
		_, isNumber := number(v)
		s, isText := v.(string)
		bad := ""
		switch k {
		case "equals", "not", "contains", "lacks":
			if l, ok := v.([]any); ok && len(l) == 0 && k != "equals" && k != "not" || s == "" && isText && (k == "contains" || k == "lacks") {
				bad = "something to look for"
			}
		case "any":
			if !slices.Contains(kinds, s) {
				bad = "one of " + strings.Join(kinds, ", ")
			}
		case "min", "max":
			if !isNumber {
				bad = "a number"
			}
		case "matches":
			if _, err := regexp.Compile(s); err != nil || !isText {
				bad = "a regular expression"
			}
		case "one_of", "lines", "has_lines":
			if !isList || k == "has_lines" && len(v.([]any)) == 0 {
				bad = "a list"
			}
		case "count":
			if c, ok := v.(map[string]any); ok {
				for x, y := range c {
					if _, ok := number(y); !ok || x != "min" && x != "max" {
						bad = `a number, or {"min": 1, "max": 9}`
					}
				}
			} else if !isNumber {
				bad = "a number"
			}
		case "times":
			if !isMap || len(v.(map[string]any)) == 0 {
				bad = `texts with a number, such as {"up": 2}`
			}
		default:
			return nil, fmt.Errorf("%q is not a check. There are: %s. To compare with a whole object, use equals", k, strings.Join(sorted(checks), ", "))
		}
		if bad != "" {
			return nil, fmt.Errorf("%s needs %s", k, bad)
		}
	}
	return m, nil
}

func sorted(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func list(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return []any{v}
}

func fits(pattern, line string) bool {
	pattern = strings.Join(strings.Fields(pattern), " ")
	if !strings.Contains(pattern, "<any>") {
		return pattern == line
	}
	parts := strings.Split(pattern, "<any>")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$").MatchString(line)
}

// wrong compares one value with one check, and says what is wrong.
func wrong(v any, check map[string]any) string {
	text, isText := v.(string)
	if strings.Contains(text, hidden) && !strings.Contains(text, "\n") { // only in recordings, where it stands for a password or token
		return ""
	}
	items, isList := v.([]any)
	n, isNumber := number(v)
	is := brief(v)
	for _, k := range keys(check) {
		want := check[k]
		switch k {
		case "equals":
			if !equal(v, want) {
				return fmt.Sprintf("is %s, not %s", is, brief(want))
			}
		case "not":
			if equal(v, want) {
				return "is " + is
			}
		case "any":
			ok := false
			switch want {
			case "text":
				ok = isText && strings.TrimSpace(text) != ""
			case "number":
				ok = isNumber
			case "bool":
				_, ok = v.(bool)
			case "list":
				ok = isList
			case "object":
				_, ok = v.(map[string]any)
			case "value":
				ok = v != nil
			}
			if !ok {
				return fmt.Sprintf("is %s, not any %s", is, want)
			}
		case "min", "max":
			limit, _ := number(want)
			if !isNumber {
				return "is " + is + ", not a number"
			}
			if k == "min" && n < limit {
				return fmt.Sprintf("is %s, less than %v", is, want)
			}
			if k == "max" && n > limit {
				return fmt.Sprintf("is %s, more than %v", is, want)
			}
		case "contains", "lacks":
			for _, x := range list(want) {
				in := false
				if s, ok := x.(string); ok && isText {
					in = strings.Contains(text, s)
				} else if isList {
					in = slices.ContainsFunc(items, func(i any) bool { return equal(i, x) })
				} else if !isText {
					return "is " + is + ", neither a text nor a list"
				}
				if in != (k == "contains") {
					if in {
						return fmt.Sprintf("has %s in it", brief(x))
					}
					return fmt.Sprintf("does not have %s in it: %s", brief(x), is)
				}
			}
		case "matches":
			if ok, _ := regexp.MatchString(want.(string), text); !isText || !ok {
				return fmt.Sprintf("does not fit %s: %s", want, is)
			}
		case "one_of":
			if !slices.ContainsFunc(want.([]any), func(x any) bool { return equal(v, x) }) {
				return fmt.Sprintf("is %s, not one of %s", is, brief(want))
			}
		case "count":
			if !isList {
				return "is " + is + ", not a list"
			}
			low, high := want, want
			if c, ok := want.(map[string]any); ok {
				low, high = c["min"], c["max"]
			}
			if x, ok := number(low); ok && float64(len(items)) < x {
				return fmt.Sprintf("has %d entries, not %s", len(items), brief(want))
			}
			if x, ok := number(high); ok && float64(len(items)) > x {
				return fmt.Sprintf("has %d entries, not %s", len(items), brief(want))
			}
		case "lines", "has_lines", "times":
			if !isText {
				return "is " + is + ", not a text"
			}
			if s := wrongLines(k, lines(text), want); s != "" {
				return s
			}
		}
	}
	return ""
}

func wrongLines(k string, have []string, want any) string {
	switch k {
	case "lines":
		w := want.([]any)
		for i := 0; i < len(w) || i < len(have); i++ {
			switch {
			case i >= len(have):
				return fmt.Sprintf("ends before line %d, %s", i+1, brief(w[i]))
			case i >= len(w):
				return fmt.Sprintf("has one more line: %s", brief(have[i]))
			case !fits(fmt.Sprint(w[i]), have[i]):
				return fmt.Sprintf("line %d is %s, not %s", i+1, brief(have[i]), brief(w[i]))
			}
		}
	case "has_lines":
		for _, p := range want.([]any) {
			if !slices.ContainsFunc(have, func(l string) bool { return fits(fmt.Sprint(p), l) }) {
				return "has no line " + brief(p)
			}
		}
	case "times":
		all := strings.Join(have, "\n")
		m := want.(map[string]any)
		for _, s := range keys(m) {
			n := strings.Count(all, strings.Join(strings.Fields(s), " "))
			if x, ok := number(m[s]); !ok || float64(n) != x {
				return fmt.Sprintf("has %q %d times, not %v", s, n, m[s])
			}
		}
	}
	return ""
}

// judge compares an answer with what a step expects. Vars fill in {{name}}.
func judge(answer map[string]any, expect map[string]any, vars map[string]any) []string {
	var out []string
	if why, ok := answer["no_answer"]; ok && !has(expect, "no_answer") {
		return []string{fmt.Sprintf("no answer: %v", why)}
	}
	if v, ok := answer["exit"]; ok && !has(expect, "exit") && !equal(v, num(0)) {
		out = append(out, fmt.Sprintf("exit is %v, not 0%s", v, hint(answer)))
	}
	if v, ok := number(answer["status"]); ok && !has(expect, "status") && (v < 200 || v > 299) {
		out = append(out, fmt.Sprintf("status is %v, not a success%s", v, hint(answer)))
	}
	for _, path := range keys(expect) {
		check, err := asCheck(fill(expect[path], vars))
		if err != nil {
			out = append(out, path+": "+err.Error())
			continue
		}
		places, missing := find(answer, path)
		if missing != "" {
			out = append(out, missing+" is not in the answer"+other(answer, path))
		} else if len(places) == 0 {
			out = append(out, path+" leads to nothing, as the list is empty")
		}
		for _, f := range places {
			if s := wrong(f.value, check); s != "" {
				out = append(out, strings.Join(f.path, ".")+" "+s)
			}
		}
	}
	return out
}

// hint shows the beginning of an answer that failed as a whole.
func hint(answer map[string]any) string {
	for _, k := range []string{"stderr", "stdout", "body", "json"} {
		if v, ok := answer[k]; ok && v != "" {
			return fmt.Sprintf(" (%s: %s)", k, brief(v))
		}
	}
	return ""
}

func other(answer map[string]any, path string) string {
	top, _, _ := strings.Cut(path, ".")
	if has(answer, top) {
		return ""
	}
	return ". It has: " + strings.Join(keys(answer), ", ")
}

var samples = map[string]string{
	"equals": `{"a": 1}`, "not": `"error"`, "any": `"number"`, "min": "100", "max": "200", "contains": `"done"`, "lacks": `"warning"`,
	"matches": `"^v[0-9]+$"`, "one_of": `["a", "b"]`, "count": "3", "lines": `["Files: <any>", "Done"]`, "has_lines": `["Done"]`, "times": `{"Collecting": 2}`,
}

// Checks explains every check, with an example.
func Checks() (out [][2]string) {
	for _, k := range sorted(checks) {
		out = append(out, [2]string{fmt.Sprintf(`{"%s": %s}`, k, samples[k]), checks[k]})
	}
	return out
}
