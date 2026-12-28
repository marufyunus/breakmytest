// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

// Package core records what software answers, turns it into tests, and proves
// that these tests notice wrong answers.
package core

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Test is one test file.
type Test struct {
	Name    string `json:"test"`
	Why     string `json:"why,omitempty"`
	Steps   []Step `json:"steps"`
	Cleanup []Step `json:"cleanup,omitempty"`
}

// Step does one thing and says what to expect of the answer.
type Step struct {
	Name    string            `json:"name,omitempty"`
	Run     []string          `json:"run,omitempty"`
	Folder  string            `json:"folder,omitempty"`
	Stdin   string            `json:"stdin,omitempty"`
	HTTP    string            `json:"http,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Send    any               `json:"send,omitempty"`
	Follow  bool              `json:"follow_redirects,omitempty"`
	SSH     string            `json:"ssh,omitempty"`
	Command string            `json:"command,omitempty"`
	Timeout int               `json:"timeout_seconds,omitempty"`
	Wait    int               `json:"wait_up_to_seconds,omitempty"`
	Expect  map[string]any    `json:"expect,omitempty"`
	Ignore  map[string]string `json:"ignore,omitempty"`
	Keep    map[string]string `json:"keep,omitempty"`
}

// Other names that people and models tend to use.
var also = map[string]string{
	"title": "test", "description": "why", "teardown": "cleanup",
	"cmd": "run", "cwd": "folder", "dir": "folder", "input": "stdin", "body": "send", "json": "send", "data": "send", "payload": "send",
	"timeout": "timeout_seconds", "wait": "wait_up_to_seconds", "retry_for": "wait_up_to_seconds",
	"expected": "expect", "expects": "expect", "assert": "expect", "save": "keep", "capture": "keep",
}

var (
	testFields = []string{"test", "why", "steps", "cleanup"}
	stepFields = []string{"name", "run", "folder", "stdin", "http", "headers", "send", "follow_redirects", "ssh", "command", "timeout_seconds", "wait_up_to_seconds", "expect", "ignore", "keep"}
	fileName   = regexp.MustCompile(`[^\pL\pN]+`)
	method     = regexp.MustCompile(`^[A-Z]+$`)
	variable   = regexp.MustCompile(`\{\{\s*([\w.-]+)\s*\}\}`)
)

func rename(m map[string]any, known []string, where string) (map[string]any, error) {
	out := map[string]any{}
	for k, v := range m {
		if !slices.Contains(known, k) {
			if a, ok := also[k]; ok && slices.Contains(known, a) && !has(m, a) {
				k = a
			} else {
				return nil, fmt.Errorf("%s has an unknown field %q. There are: %s", where, k, strings.Join(known, ", "))
			}
		}
		out[k] = v
	}
	return out, nil
}

// words splits a command as a shell does, but knows only quotes.
func words(s string) ([]string, error) {
	var out []string
	var b strings.Builder
	quote, open := rune(0), false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			b.WriteRune(r)
		case r == '"' || r == '\'':
			quote, open = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if open || b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
				open = false
			}
		case strings.ContainsRune("|<>;&`", r) || r == '$':
			return nil, fmt.Errorf("run starts a program without a shell, so %q does nothing there. Give a list of words, or start a shell yourself: [\"sh\", \"-c\", \"...\"]", r)
		default:
			b.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, errors.New("run has a quote that never ends")
	}
	if open || b.Len() > 0 {
		out = append(out, b.String())
	}
	return out, nil
}

func parseSteps(v any, where string) ([]any, error) {
	if s, ok := v.(string); ok { // some models send lists as text
		if d, err := decode([]byte(s)); err == nil {
			v = d
		}
	}
	if m, ok := v.(map[string]any); ok {
		v = []any{m}
	}
	l, ok := v.([]any)
	if !ok {
		return nil, errors.New(where + " has to be a list")
	}
	for i := range l {
		at := fmt.Sprintf("%s %d", strings.TrimSuffix(where, "s"), i+1)
		m, ok := l[i].(map[string]any)
		if !ok {
			return nil, errors.New(at + " has to be an object")
		}
		m, err := rename(m, stepFields, at)
		if err != nil {
			return nil, err
		}
		if s, ok := m["run"].(string); ok {
			w, err := words(s)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", at, err)
			}
			m["run"] = w
		}
		if m["expect"] != nil {
			e, ok := m["expect"].(map[string]any)
			if !ok {
				return nil, errors.New(at + `: expect has to be an object, such as {"status": 200}`)
			}
			for k, v := range e {
				if _, err := asCheck(v); err != nil {
					return nil, fmt.Errorf("%s, %s: %w", at, k, err)
				}
			}
		}
		l[i] = m
	}
	return l, nil
}

// Parse reads a test and forgives small mistakes.
func Parse(v any) (*Test, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("a test has to be an object")
	}
	m, err := rename(m, testFields, "the test")
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"steps", "cleanup"} {
		if m[k] != nil {
			if m[k], err = parseSteps(m[k], k); err != nil {
				return nil, err
			}
		}
	}
	raw, _ := json.Marshal(m)
	t := &Test{}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	if err := d.Decode(t); err != nil {
		var e *json.UnmarshalTypeError
		if errors.As(err, &e) {
			return nil, fmt.Errorf("%s has the wrong form: it cannot be a %s", e.Field, e.Value)
		}
		return nil, err
	}
	if len(t.Steps) == 0 {
		return nil, errors.New("the test has no steps")
	}
	names := map[string]bool{}
	known := map[string]bool{}
	for n, part := range [][]Step{t.Steps, t.Cleanup} {
		for i := range part {
			s := &part[i]
			at := fmt.Sprintf("step %d", i+1)
			if n == 1 {
				at = fmt.Sprintf("cleanup step %d", i+1)
			}
			if err := s.check(); err != nil {
				return nil, fmt.Errorf("%s: %w", at, err)
			}
			if s.Name == "" {
				s.Name = s.title()
			}
			for base, i := s.Name, 2; names[s.Name]; i++ {
				s.Name = fmt.Sprintf("%s (%d)", base, i)
			}
			names[s.Name] = true
			for k := range s.Keep {
				if k == "unique" || strings.HasPrefix(k, "secret.") || !variable.MatchString("{{"+k+"}}") {
					return nil, fmt.Errorf("%s: keep cannot use the name %q", at, k)
				}
				known[k] = true
			}
		}
	}
	return t, nil
}

func (s *Step) check() error {
	n := 0
	for _, x := range []bool{len(s.Run) > 0, s.HTTP != "", s.SSH != ""} {
		if x {
			n++
		}
	}
	if n != 1 {
		return errors.New(`needs exactly one of run (a program), http (such as "GET /users") or ssh (a server, with command)`)
	}
	if s.SSH != "" && s.Command == "" {
		return errors.New("ssh needs command, the words to run on the server")
	}
	if s.HTTP != "" {
		if _, _, err := s.request(); err != nil {
			return err
		}
	}
	if s.Timeout < 0 || s.Timeout > 3600 || s.Wait < 0 || s.Wait > 3600 {
		return errors.New("a time has to be from 0 to 3600 seconds")
	}
	for k, why := range s.Ignore {
		if strings.TrimSpace(why) == "" {
			return fmt.Errorf("ignore needs a reason for %q", k)
		}
	}
	return nil
}

func (s *Step) request() (verb, address string, err error) {
	w := strings.Fields(s.HTTP)
	switch {
	case len(w) == 1:
		return "GET", w[0], nil
	case len(w) == 2 && method.MatchString(strings.ToUpper(w[0])):
		return strings.ToUpper(w[0]), w[1], nil
	}
	return "", "", errors.New(`http has to look like "POST /users"`)
}

func (s *Step) title() string {
	switch {
	case s.HTTP != "":
		return s.HTTP
	case s.SSH != "":
		return s.SSH + ": " + cut(s.Command, 60)
	}
	return cut(strings.Join(s.Run, " "), 60)
}

// asks is all that goes to the software, without what is expected of it.
func (s *Step) asks() string {
	c := *s
	c.Name, c.Expect, c.Ignore, c.Keep, c.Timeout, c.Wait = "", nil, nil, nil, 0, 0
	raw, _ := json.Marshal(c)
	return string(raw)
}

func (s *Step) mark() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s.asks())))[:16] }

// fill replaces {{name}} by its value. A text that is nothing but one
// variable takes over its kind, such as a number.
func fill(v any, vars map[string]any) any {
	switch x := v.(type) {
	case string:
		if m := variable.FindStringSubmatch(x); m != nil && m[0] == strings.TrimSpace(x) {
			if y, ok := vars[m[1]]; ok {
				return y
			}
			return x
		}
		return variable.ReplaceAllStringFunc(x, func(s string) string {
			if y, ok := vars[variable.FindStringSubmatch(s)[1]]; ok {
				return plain(y)
			}
			return s
		})
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = fill(x[i], vars)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k := range x {
			out[k] = fill(x[k], vars)
		}
		return out
	}
	return v
}

func plain(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if n, ok := v.(json.Number); ok {
		return string(n)
	}
	return brief(v)
}

func unknown(s string, vars map[string]any) string {
	for _, m := range variable.FindAllStringSubmatch(s, -1) {
		if !has(vars, m[1]) {
			return m[1]
		}
	}
	return ""
}

// Secret is a value that never reaches a test file or an agent.
type Secret struct {
	Env  string `json:"env,omitempty"`
	File string `json:"file,omitempty"`
}

func (s Secret) read(dir string) (string, error) {
	v := os.Getenv(s.Env)
	if s.File != "" {
		f := s.File
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, f)
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		v = strings.TrimSpace(string(raw))
	}
	if v == "" {
		return "", fmt.Errorf("the variable %s is not set", s.Env)
	}
	if len(v) < 4 {
		return "", errors.New("it is too short to be kept out of the answers")
	}
	return v, nil
}

// Server is a machine that steps reach over SSH.
type Server struct {
	Host     string  `json:"host"`
	Port     int     `json:"port,omitempty"`
	User     string  `json:"user,omitempty"`
	Key      string  `json:"key,omitempty"`
	Password *Secret `json:"password,omitempty"`
}

// Config says what tests may touch. It belongs to a person, not to an agent.
type Config struct {
	Folder string `json:"folder"`
	URL    string `json:"url,omitempty"`
	Allow  struct {
		Commands []string `json:"commands"`
		URLs     []string `json:"urls"`
	} `json:"allow"`
	Servers map[string]Server `json:"servers,omitempty"`
	Vars    map[string]string `json:"vars,omitempty"`
	Secrets map[string]Secret `json:"secrets,omitempty"`

	Dir string `json:"-"` // where the configuration lies
}

// Load reads the configuration.
func Load(file string) (*Config, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(c); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if c.Folder == "" {
		c.Folder = "breakmytest"
	}
	if c.Dir, err = filepath.Abs(filepath.Dir(file)); err != nil {
		return nil, err
	}
	if !filepath.IsLocal(c.Folder) {
		return nil, fmt.Errorf("%s: folder has to lie beside the configuration", file)
	}
	for _, u := range append([]string{c.URL}, c.Allow.URLs...) {
		if p, err := url.Parse(u); u != "" && (err != nil || p.Host == "" || p.Scheme != "http" && p.Scheme != "https") {
			return nil, fmt.Errorf("%s: %q is not an address such as https://example.com", file, u)
		}
	}
	for n, s := range c.Servers {
		if s.Host == "" || strings.HasPrefix(s.Host, "-") || strings.HasPrefix(s.User, "-") || strings.ContainsAny(s.Host+s.User, " @") {
			return nil, fmt.Errorf("%s: server %q needs a plain host and user", file, n)
		}
	}
	return c, nil
}

func (c *Config) folder() string { return filepath.Join(c.Dir, c.Folder) }

// Slug turns the name of a test into the name of its file.
func Slug(name string) string {
	return cut(strings.Trim(strings.ToLower(fileName.ReplaceAllString(name, "-")), "-"), 80)
}

func (c *Config) path(slug string) string { return filepath.Join(c.folder(), slug+".json") }
func (c *Config) answer(slug string) string {
	return filepath.Join(c.folder(), "answers", slug+".json")
}

// Names lists the saved tests.
func (c *Config) Names() ([]string, error) {
	files, err := os.ReadDir(c.folder())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, f := range files {
		if n, ok := strings.CutSuffix(f.Name(), ".json"); ok && !f.IsDir() {
			out = append(out, n)
		}
	}
	return out, err
}

// Read parses the text of a test file.
func Read(raw []byte) (*Test, error) {
	v, err := decode(raw)
	if err != nil {
		return nil, fmt.Errorf("this is not valid JSON: %w", err)
	}
	return Parse(v)
}

// Open reads one saved test, by its name or the name of its file.
func (c *Config) Open(name string) (*Test, error) {
	raw, err := os.ReadFile(c.path(Slug(strings.TrimSuffix(filepath.Base(name), ".json"))))
	if errors.Is(err, os.ErrNotExist) {
		all, _ := c.Names()
		return nil, fmt.Errorf("there is no test %q. There are: %s", name, strings.Join(all, ", "))
	}
	if err != nil {
		return nil, err
	}
	t, err := Read(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return t, nil
}

// base gives the variables that a run starts with, and its secrets.
func (c *Config) base() (vars map[string]any, secrets map[string]string) {
	vars, secrets = map[string]any{}, map[string]string{}
	for k, v := range c.Vars {
		vars[k] = v
	}
	vars["unique"] = fmt.Sprintf("t%x", time.Now().UnixNano()&0xffffffffff)
	return vars, secrets
}
