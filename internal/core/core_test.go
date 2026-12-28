// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"net/url"
	"strings"
	"testing"
)

func val(t *testing.T, s string) any {
	t.Helper()
	v, err := decode([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return v
}

func TestChecks(t *testing.T) {
	for _, x := range []struct{ value, good, bad string }{
		{`9007199254740993`, `9007199254740993`, `9007199254740992`},
		{`1.0`, `1`, `1.1`},
		{`{"a":[1,null]}`, `{"equals":{"a":[1,null]}}`, `{"equals":{"a":[1]}}`},
		{`"x"`, `{"not":"y"}`, `{"not":"x"}`},
		{`"x"`, `{"any":"text"}`, `{"any":"number"}`},
		{`5`, `{"min":5,"max":5}`, `{"min":6}`},
		{`5`, `{"any":"value"}`, `{"max":4}`},
		{`"all done"`, `{"contains":"done"}`, `{"contains":["done","not"]}`},
		{`["a",2]`, `{"contains":2}`, `{"contains":3}`},
		{`"fine"`, `{"lacks":"error"}`, `{"lacks":["error","fin"]}`},
		{`"v12"`, `{"matches":"^v\\d+$"}`, `{"matches":"^\\d+$"}`},
		{`"b"`, `{"one_of":["a","b"]}`, `{"one_of":["a"]}`},
		{`[1,2]`, `{"count":2}`, `{"count":{"min":3}}`},
		{`[1,2]`, `{"count":{"min":1,"max":2}}`, `{"count":{"max":1}}`},
		{`"a   b\nc 7\n\n"`, `{"lines":["a b","c <any>"]}`, `{"lines":["a b"]}`},
		{`"a b\nc 7"`, `{"has_lines":["c <any>"]}`, `{"has_lines":["c"]}`},
		{`"up  x\nup x"`, `{"times":{"up x":2}}`, `{"times":{"up x":1}}`},
		{`""`, `""`, `{"any":"text"}`},
		{`null`, `null`, `{"any":"value"}`},
		{`"7"`, `"7"`, `7`},
	} {
		for want, spec := range map[bool]string{true: x.good, false: x.bad} {
			c, err := asCheck(val(t, spec))
			if err != nil {
				t.Fatal(err)
			}
			if got := wrong(val(t, x.value), c); (got == "") != want {
				t.Errorf("%s with %s: %q", x.value, spec, got)
			}
		}
	}
	for _, s := range []string{`{"any":"thing"}`, `{"min":"5"}`, `{"contains":""}`, `{"contains":[]}`, `{"has_lines":[]}`, `{"count":{"least":1}}`, `{"times":{}}`} {
		if _, err := asCheck(val(t, s)); err == nil {
			t.Errorf("%s was accepted", s)
		}
	}
}

func TestPaths(t *testing.T) {
	v := val(t, `{"a.b":{"c":[{"n":1},{"n":2}]},"a":{"x":3}}`)
	for path, n := range map[string]int{"a.b.c.*.n": 2, "a.b.c.1.n": 1, "a.x": 1, "a.b.c.5": 0, "z": 0, "*": 2} {
		if f, _ := find(v, path); len(f) != n {
			t.Errorf("%s leads to %d places, not %d", path, len(f), n)
		}
	}
	changed := with(v, []string{"a.b", "c", "0"}, gone{})
	if brief(changed) != `{"a":{"x":3},"a.b":{"c":[{"n":2}]}}` || brief(v) != `{"a":{"x":3},"a.b":{"c":[{"n":1},{"n":2}]}}` {
		t.Error(brief(changed), brief(v))
	}
}

func TestWords(t *testing.T) {
	w, err := words(`go test "./a b" 'x"y' ""`)
	if err != nil || strings.Join(w, "|") != `go|test|./a b|x"y|` {
		t.Error(w, err)
	}
	for _, s := range []string{"a | b", "a > b", `a "b`, "a $HOME"} {
		if _, err := words(s); err == nil {
			t.Errorf("%s was accepted", s)
		}
	}
}

func TestAllowedAddresses(t *testing.T) {
	s := &session{Config: &Config{URL: "http://a.test:80/api"}}
	s.Allow.URLs = []string{"https://b.test"}
	for address, want := range map[string]bool{
		"http://a.test:80/api": true, "http://a.test:80/api/x": true, "http://a.test:80/apix": false, "http://a.test:80/api/../x": false,
		"http://a.test:80/api/%2e%2e/x": false, "https://b.test/anything": true, "http://b.test/": false, "https://b.test.evil.example/": false, "https://b.test:444/": false,
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if s.allowed(u) != want {
			t.Errorf("%s: %v", address, !want)
		}
	}
}

func TestAlter(t *testing.T) {
	all := func(int) bool { return true }
	for line, want := range map[string]string{
		"xe-0/0/1 Up 10": "Down", "State: Established": "Idle", "rate 1.5": "2.5", "nothing special": "something else", "HEALTHY": "UNHEALTHY",
	} {
		found := false
		for _, a := range alter(line, all) {
			found = found || strings.Contains(a[1], want)
			if a[1] == line {
				t.Errorf("%s was not altered", line)
			}
		}
		if !found {
			t.Errorf("%s: no %s in %v", line, want, alter(line, all))
		}
	}
}

// A test made from an answer notices everything that can be altered in it.
func TestDraftsAreStrong(t *testing.T) {
	for _, s := range []string{
		`{"status":200,"json":{"a":1,"b":[],"c":{},"d":null,"e":"","f":[1,[2,"x"]],"g":true,"h":0,"i":-3.5,"k.l":{"m":"up"}}}`,
		`{"status":404,"json":[]}`, `{"exit":2,"stdout":"","stderr":"a\nb 1"}`, `{"exit":0,"stdout":"one\n\n  two  enabled\n"}`, `{"status":200,"json":[{"id":7},{"id":7}]}`,
	} {
		answer := val(t, s).(map[string]any)
		e, err := draft(answer, nil)
		if err != nil {
			t.Fatal(err)
		}
		test := &Test{Name: "x", Steps: []Step{{HTTP: "GET /", Expect: e}}}
		p, err := test.Prove(&Recording{Steps: []Recorded{{Asks: test.Steps[0].mark(), Answer: answer}}})
		if err != nil {
			t.Errorf("%s: %v", s, err)
		} else if !p.Good() {
			t.Errorf("%s: %+v", s, p)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`{"test":"x","steps":[{"run":"a b","expect":{"json.a.*":{"min":1}},"keep":{"i":"json.a"}}]}`, `{"a":[1,"x",null]}`)
	f.Fuzz(func(t *testing.T, test, answer string) {
		v, err := decode([]byte(answer))
		if err != nil {
			return
		}
		x, err := Read([]byte(test))
		if err != nil {
			return
		}
		rec := &Recording{}
		for i := range x.Steps {
			rec.Steps = append(rec.Steps, Recorded{Asks: x.Steps[i].mark(), Answer: map[string]any{"exit": num(0), "json": v, "stdout": answer}})
		}
		x.Prove(rec)
	})
}
