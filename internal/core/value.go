// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// Values are what JSON gives: nil, bool, json.Number, string, []any and
// map[string]any. An answer is a map of these.

func decode(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if d.More() {
		return nil, fmt.Errorf("there is something after the end")
	}
	return v, nil
}

// Pretty writes JSON with one key per line.
func Pretty(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	e.Encode(v)
	return b.String()
}

func brief(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return cut(strings.TrimSpace(b.String()), 160)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

func number(v any) (float64, bool) {
	switch v := v.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case int:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

func num(f float64) json.Number { return json.Number(strconv.FormatFloat(f, 'f', -1, 64)) }

func equal(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k := range x {
			if v, ok := y[k]; !ok || !equal(x[k], v) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equal(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	p, isNumber := number(a)
	if q, ok := number(b); ok && isNumber {
		s, t := fmt.Sprint(a), fmt.Sprint(b)
		if len(s) < 40 && len(t) < 40 && !strings.ContainsAny(s+t, "eE") { // large ids must not be rounded
			m, ok1 := new(big.Rat).SetString(s)
			n, ok2 := new(big.Rat).SetString(t)
			return ok1 && ok2 && m.Cmp(n) == 0
		}
		return p == q
	}
	return a == b
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "nothing (null)"
	case bool:
		return "true or false"
	case string:
		return "a text"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return "a number"
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// found is one place in an answer.
type found struct {
	path  []string
	value any
}

// find returns all places that a path such as json.items.*.name leads to. A
// key may hold dots itself. missing names the first part that is not there.
func find(v any, path string) (out []found, missing string) {
	var walk func(v any, rest []string, at []string)
	walk = func(v any, rest []string, at []string) {
		if len(rest) == 0 {
			out = append(out, found{append([]string{}, at...), v})
			return
		}
		switch x := v.(type) {
		case map[string]any:
			if rest[0] == "*" {
				for _, k := range keys(x) {
					walk(x[k], rest[1:], append(at, k))
				}
				return
			}
			for n := len(rest); n > 0; n-- {
				if k := strings.Join(rest[:n], "."); has(x, k) {
					walk(x[k], rest[n:], append(at, k))
					return
				}
			}
		case []any:
			if rest[0] == "*" {
				for i := range x {
					walk(x[i], rest[1:], append(at, strconv.Itoa(i)))
				}
				return
			}
			if i, err := strconv.Atoi(rest[0]); err == nil && i >= 0 && i < len(x) {
				walk(x[i], rest[1:], append(at, rest[0]))
				return
			}
		}
		if missing == "" {
			missing = strings.Join(append(append([]string{}, at...), rest[0]), ".")
		}
	}
	walk(v, strings.Split(path, "."), nil)
	return out, missing
}

func has(m map[string]any, k string) bool { _, ok := m[k]; return ok }

type gone struct{}

// with returns a copy of v in which one place is changed. gone{} removes it.
// Whatever is not on the way is shared with v.
func with(v any, path []string, value any) any {
	if len(path) == 0 {
		return value
	}
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = y
		}
		y := with(x[path[0]], path[1:], value)
		if _, remove := y.(gone); remove {
			delete(out, path[0])
		} else {
			out[path[0]] = y
		}
		return out
	case []any:
		i, _ := strconv.Atoi(path[0])
		out := append([]any{}, x...)
		y := with(x[i], path[1:], value)
		if _, remove := y.(gone); remove {
			return append(out[:i], out[i+1:]...)
		}
		out[i] = y
		return out
	}
	return v
}

// lines splits a text for comparing: how much blank space stands between
// words, and empty lines at the end, do not matter.
func lines(s string) []string {
	out := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := range out {
		out[i] = strings.Join(strings.Fields(out[i]), " ")
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
