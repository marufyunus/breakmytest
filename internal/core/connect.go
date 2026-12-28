// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const most = 1 << 20 // longest answer

var colors = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

// AskPass hands a password to ssh, which starts this program to ask for it.
const AskPass = "BREAKMYTEST_ASKPASS"

// Refused is a step that the configuration does not allow.
type Refused struct{ why string }

func (r Refused) Error() string { return r.why }

type session struct {
	*Config
	vars    map[string]any
	secrets map[string]string
}

func (c *Config) session() *session {
	v, s := c.base()
	return &session{c, v, s}
}

// text fills in variables and secrets.
func (s *session) text(in string) (string, error) {
	var bad error
	out := variable.ReplaceAllStringFunc(in, func(m string) string {
		name := variable.FindStringSubmatch(m)[1]
		if n, ok := strings.CutPrefix(name, "secret."); ok {
			v, ok := s.secrets[n]
			if !ok {
				secret, known := s.Secrets[n]
				if !known {
					bad = fmt.Errorf("the configuration has no secret %q", n)
					return m
				}
				var err error
				if v, err = secret.read(s.Dir); err != nil {
					bad = fmt.Errorf("the secret %q cannot be used: %w", n, err)
					return m
				}
				s.secrets[n] = v
			}
			return v
		}
		v, ok := s.vars[name]
		if !ok {
			bad = fmt.Errorf("{{%s}} is not known. Set it with keep in an earlier step, or in vars of the configuration. {{unique}} always works", name)
			return m
		}
		return plain(v)
	})
	return out, bad
}

// body fills in a value that is sent, and keeps the kind of variables.
func (s *session) body(v any) (any, error) {
	switch x := v.(type) {
	case string:
		if m := variable.FindStringSubmatch(x); m != nil && m[0] == x && has(s.vars, m[1]) {
			return s.vars[m[1]], nil
		}
		return s.text(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			var err error
			if out[i], err = s.body(x[i]); err != nil {
				return nil, err
			}
		}
		return out, nil
	case map[string]any:
		out := map[string]any{}
		for k := range x {
			var err error
			if out[k], err = s.body(x[k]); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return v, nil
}

// hide takes secrets out of all that comes back.
func (s *session) hide(v any) any {
	switch x := v.(type) {
	case string:
		for n, secret := range s.secrets {
			x = strings.ReplaceAll(x, secret, "{{secret."+n+"}}")
		}
		return x
	case []any:
		for i := range x {
			x[i] = s.hide(x[i])
		}
	case map[string]any:
		for k := range x {
			y := s.hide(x[k])
			if h := s.hide(k).(string); h != k {
				delete(x, k)
				k = h
			}
			x[k] = y
		}
	}
	return v
}

// readable puts an answer in the shape that checks work on.
func readable(raw []byte, name string, out map[string]any) {
	s := strings.ToValidUTF8(string(raw), "\uFFFD")
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		if v, err := decode([]byte(t)); err == nil {
			out["json"] = v
			return
		}
	}
	out[name] = strings.TrimRight(strings.ReplaceAll(colors.ReplaceAllString(s, ""), "\r\n", "\n"), "\n")
}

type limited struct {
	bytes.Buffer
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.Len()+len(p) > most {
		l.over = true
		return len(p), nil
	}
	return l.Buffer.Write(p)
}

// do carries out one step. An error means that it could not be tried at all.
func (s *session) do(ctx context.Context, step Step) (map[string]any, error) {
	limit := step.Timeout
	if limit == 0 {
		limit = 30
	}
	ctx, stop := context.WithTimeout(ctx, time.Duration(limit)*time.Second)
	defer stop()
	start := time.Now()
	var out map[string]any
	var err error
	switch {
	case step.HTTP != "":
		out, err = s.http(ctx, step)
	case step.SSH != "":
		out, err = s.ssh(ctx, step)
	default:
		out, err = s.run(ctx, step)
	}
	if err != nil {
		return nil, err
	}
	if ctx.Err() == context.DeadlineExceeded { // on Windows, a stopped program still has an exit code
		out = map[string]any{"no_answer": fmt.Sprintf("nothing within %d seconds", limit)}
	}
	s.hide(out)
	out["ms"] = num(float64(time.Since(start).Milliseconds()))
	return out, nil
}

func (s *session) run(ctx context.Context, step Step) (map[string]any, error) {
	args := make([]string, len(step.Run))
	for i := range args {
		var err error
		if args[i], err = s.text(step.Run[i]); err != nil {
			return nil, err
		}
	}
	allowed := slices.ContainsFunc(s.Allow.Commands, func(a string) bool {
		w, err := words(a)
		return err == nil && len(w) > 0 && len(w) <= len(args) && slices.Equal(w, args[:len(w)])
	})
	if !allowed {
		return nil, Refused{fmt.Sprintf("the configuration does not allow the command %q. A person can add its first words to allow.commands in breakmytest.json", cut(strings.Join(args, " "), 80))}
	}
	folder, err := s.text(step.Folder)
	if err != nil {
		return nil, err
	}
	if folder != "" && !filepath.IsLocal(folder) {
		return nil, Refused{"folder has to lie inside of the project"}
	}
	if args[0] == filepath.ToSlash(args[0]) && strings.Contains(args[0], "/") && !filepath.IsAbs(args[0]) {
		args[0] = filepath.Join(s.Dir, args[0]) // the same program from every folder
	}
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	c.Dir = filepath.Join(s.Dir, folder)
	in, err := s.text(step.Stdin)
	if err != nil {
		return nil, err
	}
	c.Stdin = strings.NewReader(in)
	return start(c)
}

func start(c *exec.Cmd) (map[string]any, error) {
	var stdout, stderr limited
	c.Stdout, c.Stderr = &stdout, &stderr
	together(c)
	c.WaitDelay = time.Second
	err := c.Run()
	var exit *exec.ExitError
	switch {
	case stdout.over || stderr.over:
		return map[string]any{"no_answer": "more than 1 MB of output"}, nil
	case err != nil && !errors.As(err, &exit):
		return map[string]any{"no_answer": err.Error()}, nil
	case c.ProcessState.ExitCode() < 0:
		return map[string]any{"no_answer": "the program was stopped: " + c.ProcessState.String()}, nil
	}
	out := map[string]any{"exit": num(float64(c.ProcessState.ExitCode()))}
	readable(stdout.Bytes(), "stdout", out)
	if e := strings.TrimSpace(colors.ReplaceAllString(strings.ToValidUTF8(stderr.String(), "\uFFFD"), "")); e != "" {
		out["stderr"] = e
	}
	return out, nil
}

func (s *session) ssh(ctx context.Context, step Step) (map[string]any, error) {
	server, ok := s.Servers[step.SSH]
	if !ok {
		var known []string
		for n := range s.Servers {
			known = append(known, n)
		}
		slices.Sort(known)
		return nil, Refused{fmt.Sprintf("the configuration has no server %q. It has: %s", step.SSH, strings.Join(known, ", "))}
	}
	command, err := s.text(step.Command)
	if err != nil {
		return nil, err
	}
	args := []string{"-T", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10"}
	if server.Port != 0 {
		args = append(args, "-p", strconv.Itoa(server.Port))
	}
	if server.Key != "" {
		args = append(args, "-i", server.Key, "-o", "IdentitiesOnly=yes")
	}
	env := os.Environ()
	if server.Password != nil {
		pass, err := server.Password.read(s.Dir)
		if err != nil {
			return nil, fmt.Errorf("the password of server %q cannot be used: %w", step.SSH, err)
		}
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		s.secrets["password of "+step.SSH] = pass
		args = append(args, "-o", "NumberOfPasswordPrompts=1", "-o", "PreferredAuthentications=password,keyboard-interactive")
		env = append(env, AskPass+"="+pass, "SSH_ASKPASS="+self, "SSH_ASKPASS_REQUIRE=force", "DISPLAY=:0")
	} else {
		args = append(args, "-o", "BatchMode=yes")
	}
	host := server.Host
	if server.User != "" {
		host = server.User + "@" + host
	}
	c := exec.CommandContext(ctx, "ssh", append(args, "--", host, command)...)
	c.Env, c.Dir = env, s.Dir
	out, err := start(c)
	if err == nil && equal(out["exit"], num(255)) { // ssh itself failed
		why := fmt.Sprint(out["stderr"])
		if strings.Contains(why, "ost key verification failed") {
			why = "this machine does not know the server yet. Connect once by hand with: ssh " + host
		}
		return map[string]any{"no_answer": cut(why, 300)}, nil
	}
	return out, err
}

func (s *session) allowed(u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
		return false
	}
	for _, a := range append([]string{s.URL}, s.Allow.URLs...) {
		p, err := url.Parse(a)
		if a == "" || err != nil || p.Scheme != u.Scheme || !strings.EqualFold(p.Host, u.Host) {
			continue
		}
		base := strings.TrimSuffix(p.Path, "/")
		if clean := path.Clean("/" + u.Path); base == "" || clean == base || strings.HasPrefix(clean, base+"/") {
			return true
		}
	}
	return false
}

func (s *session) http(ctx context.Context, step Step) (map[string]any, error) {
	verb, address, err := step.request()
	if err != nil {
		return nil, err
	}
	if address, err = s.text(address); err != nil {
		return nil, err
	}
	if strings.HasPrefix(address, "/") {
		if s.URL == "" {
			return nil, errors.New("the configuration has no url, so http needs a whole address")
		}
		address = strings.TrimSuffix(s.URL, "/") + address
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if !s.allowed(u) {
		return nil, Refused{fmt.Sprintf("the configuration does not allow %s://%s. A person can add it to allow.urls in breakmytest.json", u.Scheme, u.Host)}
	}
	var send io.Reader
	isJSON := false
	if step.Send != nil {
		v, err := s.body(step.Send)
		if err != nil {
			return nil, err
		}
		if t, ok := v.(string); ok {
			send = strings.NewReader(t)
		} else {
			raw, _ := json.Marshal(v)
			send, isJSON = bytes.NewReader(raw), true
		}
	}
	req, err := http.NewRequestWithContext(ctx, verb, address, send)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "breakmytest")
	if isJSON {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range step.Headers {
		if v, err = s.text(v); err != nil {
			return nil, err
		}
		req.Header.Set(k, v)
	}
	client := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if !step.Follow || len(via) > 9 || !s.allowed(r.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		var e *url.Error
		if errors.As(err, &e) {
			err = e.Err
		}
		return map[string]any{"no_answer": err.Error()}, nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return map[string]any{"no_answer": "the answer broke off: " + err.Error()}, nil
	}
	if len(raw) > most {
		return map[string]any{"no_answer": "more than 1 MB"}, nil
	}
	headers := map[string]any{}
	for k, v := range resp.Header {
		headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	out := map[string]any{"status": num(float64(resp.StatusCode)), "headers": headers}
	readable(raw, "body", out)
	return out, nil
}
