// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var program string

func TestMain(m *testing.M) {
	// Beside being the tests, this binary is a small program to test.
	if len(os.Args) > 1 && os.Args[1] == "as-program" {
		sample(os.Args[2:])
		return
	}
	dir, err := os.MkdirTemp("", "breakmytest")
	if err != nil {
		panic(err)
	}
	program = filepath.Join(dir, "breakmytest")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func sample(args []string) {
	switch args[0] {
	case "backup":
		n := "150"
		if raw, err := os.ReadFile("bug"); err == nil {
			n = string(raw)
		}
		fmt.Printf("Backup of /data\nStarted %s\nFiles copied: %s\nState: ok\n", time.Now().Format(time.RFC3339Nano), n)
	case "sleep":
		time.Sleep(time.Minute)
	case "colors":
		fmt.Print("\x1b[32mgreen\x1b[0m\r\nline\r\n")
	case "fail":
		fmt.Fprintln(os.Stderr, "it broke")
		os.Exit(3)
	case "env":
		fmt.Println("the value is", args[1])
	}
}

type shop struct {
	sync.Mutex
	n     int
	users map[string]map[string]any
	bug   string
}

func (s *shop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	give := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "session=very-secret-cookie")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	id := strings.TrimPrefix(r.URL.Path, "/users/")
	switch {
	case r.URL.Path == "/login":
		give(200, map[string]any{"token": "live-token-value", "note": "use live-token-value from now on", "got": r.Header.Get("Authorization")})
	case r.URL.Path == "/away":
		http.Redirect(w, r, "http://192.0.2.1/", http.StatusFound)
	case r.Method == "POST":
		var u map[string]any
		json.NewDecoder(r.Body).Decode(&u)
		for _, x := range s.users {
			if x["name"] == u["name"] {
				give(409, map[string]any{"error": "the name is taken"})
				return
			}
		}
		s.n++
		id = fmt.Sprint(9007199254740993 + s.n) // too large for a float
		u["id"], u["created"] = json.Number(id), time.Now().Format(time.RFC3339Nano)
		u["tags"] = []any{map[string]any{"name": "new", "state": "active"}, map[string]any{"name": "staff", "state": "active"}}
		if s.bug == "role" {
			u["role"] = "guest"
		}
		s.users[id] = u
		give(201, u)
	case s.users[id] == nil:
		give(404, map[string]any{"error": "no such user"})
	case r.Method == "DELETE":
		delete(s.users, id)
		give(200, map[string]any{"gone": true})
	default:
		give(200, s.users[id])
	}
}

type desk struct {
	t    *testing.T
	dir  string
	shop *shop
	url  string
	me   string
}

func (s *shop) breaks(how string) { s.Lock(); s.bug = how; s.Unlock() }

func (s *shop) left() int { s.Lock(); defer s.Unlock(); return len(s.users) }

func newDesk(t *testing.T, more map[string]any) *desk {
	s := &shop{users: map[string]map[string]any{}, n: 100}
	web := httptest.NewServer(s)
	t.Cleanup(web.Close)
	me, _ := os.Executable()
	d := &desk{t, t.TempDir(), s, web.URL, me}
	c := map[string]any{"url": web.URL, "allow": map[string]any{"commands": []string{fmt.Sprintf("%q as-program", me)}, "urls": []string{}}}
	for k, v := range more {
		c[k] = v
	}
	d.put("breakmytest.json", c)
	return d
}

func (d *desk) put(name string, v any) {
	d.t.Helper()
	raw, ok := v.(string)
	if !ok {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			d.t.Fatal(err)
		}
		raw = string(b)
	}
	if err := os.WriteFile(filepath.Join(d.dir, name), []byte(raw), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

func (d *desk) read(name string) string {
	raw, err := os.ReadFile(filepath.Join(d.dir, name))
	if err != nil {
		d.t.Fatal(err)
	}
	return string(raw)
}

// do runs the program and compares its exit code and words of its answer.
func (d *desk) do(exit int, wants string, args ...string) string {
	d.t.Helper()
	c := exec.Command(program, args...)
	c.Dir = d.dir
	out, _ := c.CombinedOutput()
	if c.ProcessState.ExitCode() != exit {
		d.t.Errorf("%v ended with %d, not %d: %s", args, c.ProcessState.ExitCode(), exit, out)
	}
	for _, w := range strings.Split(wants, "|") {
		if !strings.Contains(string(out), w) {
			d.t.Errorf("%v: %q is missing from: %s", args, w, out)
		}
	}
	return string(out)
}

func (d *desk) save(exit int, wants string, test map[string]any, args ...string) string {
	d.t.Helper()
	d.put("x.json", test)
	return d.do(exit, wants, append([]string{"save", "x.json"}, args...)...)
}

type m = map[string]any

func user(expect m) m {
	step := m{"http": "POST /users", "send": m{"name": "{{unique}}", "role": "admin"}, "keep": m{"id": "json.id"}}
	if expect != nil {
		step["expect"] = expect
	}
	return m{"test": "create a user", "steps": []m{step}, "cleanup": []m{{"http": "DELETE /users/{{id}}"}}}
}

func TestLifeOfATest(t *testing.T) {
	d := newDesk(t, nil)
	d.save(1, "REJECTED|json.role is never checked|json.name is never checked|json.tags.*.state is never checked|This would notice them|\"json.role\": \"admin\"", user(m{"status": 201}))
	d.save(1, "FAILED|json.role is \"admin\", not \"boss\"", user(m{"status": 201, "json.role": "boss"}))
	d.save(0, "ACCEPTED|breakmytest/create-a-user.json|\"json.name\": \"{{unique}}\"|\"any\": \"number\"", user(nil))
	d.save(1, "is there already", user(nil))
	d.do(0, "OK        create a user|All good: 1 test", "run")
	d.do(0, "PROVED", "prove", "create a user")
	d.do(0, "create a user|POST /users", "list")
	if d.shop.left() != 0 {
		t.Error("the cleanup left something")
	}
	d.shop.breaks("role")
	d.do(1, "FAILED|json.role is \"guest\", not \"admin\"|1 of 1 test failed", "run", "create-a-user", "--junit", "report.xml")
	if s := d.read("report.xml"); !strings.Contains(s, `failures="1"`) || !strings.Contains(s, "guest") {
		t.Error(s)
	}
	if d.shop.left() != 0 {
		t.Error("nothing was cleaned up after a failure")
	}
	d.do(1, "there is no test \"other\". There are: create-a-user", "run", "other")
}

func TestLaterStepsAndIgnoring(t *testing.T) {
	d := newDesk(t, nil)
	look := m{"name": "look", "http": "GET /users/{{id}}"}
	x := user(nil)
	x["steps"] = append(x["steps"].([]m), look)
	d.save(0, `"json.id": "{{id}}"`, x)
	d.do(0, "OK", "run")
	x["test"] = "only the role"
	look["expect"] = m{"json.role": "admin"}
	d.save(1, "REJECTED|look", x)
	look["ignore"] = m{"*": "another test looks at the rest"}
	d.save(0, "ignored", x)
	delete(look, "expect")
	look["ignore"] = m{"json.tags": "they come from elsewhere"}
	x["test"] = "without tags"
	if out := d.save(0, "ACCEPTED", x); strings.Count(out, "json.tags.0.name") != 1 {
		t.Error("a draft expects what is ignored: " + out)
	}
	look["ignore"] = m{"*": "another test looks at the rest"}
	look["expect"] = m{"json.role": m{"any": "text"}} // looked at, but not well
	x["test"] = "any role"
	d.save(1, `json.role could be different, and was "admin"`, x)
	look["expect"] = m{}
	d.save(1, "expects nothing of what came back", x)
	look["expect"], look["ignore"] = m{"json.role": "admin"}, m{"json": " "}
	d.save(2, "ignore needs a reason", x)
	look["ignore"] = m{"json.typo": "why", "*": "why"}
	d.save(1, `"json.typo", which is not in the answer`, x)
	look["expect"], look["ignore"] = m{"json.tags.*.state": "active", "json.tags": m{"count": 2}}, m{"*": "only the states"}
	d.save(0, "ACCEPTED", x)
}

func TestNotRepeatable(t *testing.T) {
	d := newDesk(t, nil)
	x := user(nil)
	delete(x, "cleanup")
	x["steps"].([]m)[0]["send"].(m)["name"] = "Ann"
	d.save(1, "NOT SAVED|the second time, status was 409 instead of 201|{{unique}}", x)
}

func TestPrograms(t *testing.T) {
	d := newDesk(t, nil)
	run := func(expect any, words ...string) m {
		s := m{"run": append([]string{d.me, "as-program"}, words...)}
		if expect != nil {
			s["expect"] = expect
		}
		return m{"test": "nightly backup", "steps": []m{s}}
	}
	d.save(0, `ACCEPTED|"Started <any>"|"Files copied: 150"`, run(nil, "backup"))
	d.do(0, "OK", "run")
	d.put("bug", "1")
	d.do(1, `line 3 is "Files copied: 1", not "Files copied: 150"`, "run")
	os.Remove(filepath.Join(d.dir, "bug"))
	d.save(1, `line "State: ok" is never checked|"151" instead of "150"`, run(m{"stdout": m{"contains": []string{"Backup", "Files copied"}}}, "backup"), "--replace")
	d.do(1, "exit is 3, not 0 (stderr: \"it broke\")", "try", d.file(run(m{}, "fail")))
	d.do(0, `"stdout": "green\nline"`, "try", d.file(run(nil, "colors")))
	slow := run(nil, "sleep")
	slow["steps"].([]m)[0]["timeout_seconds"] = 1
	start := time.Now()
	d.do(1, "nothing within 1 seconds", "try", d.file(slow))
	if time.Since(start) > 8*time.Second {
		t.Error("the program was not stopped")
	}
}

func (d *desk) file(test m) string { d.put("try.json", test); return "try.json" }

func TestLimitsAndSecrets(t *testing.T) {
	t.Setenv("SHOP_KEY", "key-from-the-vault")
	d := newDesk(t, m{"secrets": m{"key": m{"env": "SHOP_KEY"}, "none": m{"env": "NOT_SET_HERE"}}})
	try := func(exit int, wants string, step m) string {
		d.t.Helper()
		return d.do(exit, wants, "try", d.file(m{"test": "x", "steps": []m{step}}))
	}
	try(1, "does not allow the command", m{"run": "git status"})
	try(1, "does not allow the command", m{"run": []string{d.me, "other"}})
	try(1, "does not allow http://192.0.2.1", m{"http": "GET http://192.0.2.1/"})
	try(1, "does not allow", m{"http": "GET http://user@" + strings.TrimPrefix(d.url, "http://") + "/"})
	try(1, "302|http://192.0.2.1/", m{"http": "GET /away", "follow_redirects": true, "expect": m{"status": 200}})
	try(1, "no server \"sw1\"", m{"ssh": "sw1", "command": "show version"})
	try(1, "folder has to lie inside", m{"run": []string{d.me, "as-program", "backup"}, "folder": "../.."})
	try(1, "{{nothing}} is not known", m{"http": "GET /{{nothing}}"})
	try(1, "NOT_SET_HERE is not set", m{"http": "GET /{{secret.none}}"})
	try(1, "no secret \"other\"", m{"http": "GET /{{secret.other}}"})
	d.do(2, "without a shell", "try", d.file(m{"test": "x", "steps": []m{{"run": "ls | wc"}}}))

	login := m{"http": "GET /login", "headers": m{"Authorization": "Bearer {{secret.key}}"}, "keep": m{"token": "json.token"}}
	use := m{"name": "use it", "run": []string{d.me, "as-program", "env", "{{token}}"}, "expect": m{"stdout": m{"contains": "{{token}}"}}, "ignore": m{"*": "only the value matters"}}
	out := d.save(0, `"json.got": "Bearer {{secret.key}}"`, m{"test": "log in", "steps": []m{login, use}})
	all := out + d.read("breakmytest/log-in.json") + d.read("breakmytest/answers/log-in.json")
	for _, s := range []string{"key-from-the-vault", "very-secret-cookie", "live-token-value"} {
		if strings.Contains(all, s) {
			t.Errorf("%s got out: %s", s, all)
		}
	}
	if s := d.read("breakmytest/answers/log-in.json"); strings.Contains(s, "live-token-value") {
		t.Errorf("the token was stored: %s", s)
	}
	d.do(0, "OK", "run")
	d.do(0, "PROVED", "prove")
}

func TestWaiting(t *testing.T) {
	d := newDesk(t, nil)
	go func() {
		time.Sleep(1500 * time.Millisecond)
		d.shop.Lock()
		d.shop.users["7"] = map[string]any{"name": "late"}
		d.shop.Unlock()
	}()
	d.do(0, "late", "try", d.file(m{"test": "x", "steps": []m{{"http": "GET /users/7", "wait_up_to_seconds": 10, "expect": m{"json.name": "late"}}}}))
	d.do(1, "status is 404", "try", d.file(m{"test": "x", "steps": []m{{"http": "GET /users/8", "expect": m{}}}}))
}

func TestCompare(t *testing.T) {
	d := newDesk(t, nil)
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", d.dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	git("init", "-q", "-b", "main")
	d.save(0, "ACCEPTED", user(nil))
	backup := func(expect any) m {
		s := m{"run": []string{d.me, "as-program", "backup"}, "expect": expect}
		return m{"test": "nightly backup", "steps": []m{s}}
	}
	d.save(0, "ACCEPTED", backup(m{"stdout": m{"lines": []string{"Backup of /data", "Started <any>", "Files copied: 150", "State: ok"}}}))
	git("add", ".")
	git("commit", "-qm", "tests")
	d.do(0, "All tests notice as much as before", "compare")

	weak := user(m{"status": 201, "json.name": "{{unique}}"})
	weak["steps"].([]m)[0]["ignore"] = m{"*": "it is only a name"}
	d.save(1, "WEAKER|no longer notices when json.role is|the saved one stays", weak, "--replace")
	d.do(0, "All tests notice as much as before", "compare")
	d.save(0, "ACCEPTED|WEAKER", weak, "--replace", "--weaker")
	d.do(1, "WEAKER    create a user|json.tags.*.state|now ignores * (it is only a name)|A person has to decide", "compare", "main")
	git("checkout", "-q", "--", "breakmytest")

	d.shop.breaks("role") // the software breaks, and the test is bent to fit
	d.save(0, "ACCEPTED|CHANGED|json.role expected \"admin\", and now \"guest\"", user(nil), "--replace")
	d.do(0, "CHANGED|json.role expected \"admin\", and now \"guest\"|A person should look", "compare")
	d.do(1, "CHANGED", "compare", "--strict")
	d.shop.breaks("")
	git("checkout", "-q", "--", "breakmytest")

	d.put("breakmytest/nightly-backup.json", strings.Replace(d.read("breakmytest/nightly-backup.json"), "Files copied: 150", "Files copied: <any>", 1))
	d.do(1, "WEAK      nightly backup|\"151\" instead of \"150\"", "prove")
	d.do(1, "WEAKER    nightly backup|no longer notices when stdout, line \"Files copied: 150\"", "compare")
	os.Remove(filepath.Join(d.dir, "breakmytest/nightly-backup.json"))
	d.do(1, "WEAKER    nightly backup|the test is gone", "compare")
	d.do(1, "NOT COMPARED|git", "compare", "no-such-branch")
}

func TestSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for ssh is a shell script")
	}
	t.Setenv("SW_PASSWORD", "switch-password")
	d := newDesk(t, m{"servers": m{"sw1": m{"host": "192.0.2.7", "user": "ops", "port": 2222, "password": m{"env": "SW_PASSWORD"}}, "new": m{"host": "192.0.2.8"}}})
	bin := filepath.Join(d.dir, "bin")
	os.Mkdir(bin, 0o755)
	script := `#!/bin/sh
echo "$@" >> "` + d.dir + `/calls"
case "$*" in *192.0.2.8*) echo "Host key verification failed." >&2; exit 255;; esac
[ "$("$SSH_ASKPASS" "ops@192.0.2.7's password:")" = switch-password ] || { echo "Permission denied" >&2; exit 255; }
printf 'Aggregated interface: ae0\nxe-0/0/1  Current  Fast periodic  Collecting distributing\nxe-0/0/2  Current  Fast periodic  Collecting distributing\n'
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	step := m{"ssh": "sw1", "command": "show lacp interfaces ae0", "expect": m{"stdout": m{"contains": "ae0"}}}
	d.save(1, "REJECTED|Collecting distributing\" is never checked", m{"test": "uplink", "steps": []m{step}})
	step["expect"] = m{"stdout": m{"times": m{"Current Fast periodic Collecting distributing": 2}, "contains": "ae0"}}
	step["ignore"] = m{"stdout: xe-*": "which ports they are does not matter"}
	d.save(0, "ACCEPTED", m{"test": "uplink", "steps": []m{step}})
	step["ignore"] = m{"*": "only the state of the members matters"}
	d.save(0, "ACCEPTED", m{"test": "state", "steps": []m{step}})
	if s := d.read("calls"); !strings.Contains(s, "StrictHostKeyChecking=yes") || !strings.Contains(s, "-p 2222") || !strings.Contains(s, "-- ops@192.0.2.7 show lacp") || strings.Contains(s, "switch-password") {
		t.Error(s)
	}
	d.do(1, "Connect once by hand with: ssh 192.0.2.8", "try", d.file(m{"test": "x", "steps": []m{{"ssh": "new", "command": "show version"}}}))
}

func TestCommandLine(t *testing.T) {
	d := &desk{t: t, dir: t.TempDir()}
	d.do(1, "breakmytest init", "run")
	d.do(0, "Wrote breakmytest.json", "init")
	d.do(2, "exists", "init")
	d.do(1, "there are no tests yet", "run")
	d.do(2, "no command \"walk\"", "walk")
	d.do(2, "makes tests that can be trusted")
	d.do(0, "breakmytest "+strings.TrimSpace(version), "version")
	d.do(0, "has_lines|{{unique}}", "howto")
	for wants, test := range map[string]string{
		"unknown field \"stepz\"":               `{"test":"x","stepz":[]}`,
		"no steps":                              `{"test":"x"}`,
		"not valid JSON":                        `{"test":`,
		"needs exactly one of run":              `{"test":"x","steps":[{"run":"a","http":"GET /"}]}`,
		"\"minimum\" is not a check":            `{"test":"x","steps":[{"http":"GET /","expect":{"json.a":{"minimum":1}}}]}`,
		"checks nothing":                        `{"test":"x","steps":[{"http":"GET /","expect":{"json.a":{}}}]}`,
		"matches needs a regular expression":    `{"test":"x","steps":[{"http":"GET /","expect":{"json.a":{"matches":"("}}}]}`,
		"keep cannot use the name \"unique\"":   `{"test":"x","steps":[{"http":"GET /","keep":{"unique":"json.a"}}]}`,
		"timeout_seconds has the wrong form":    `{"test":"x","steps":[{"http":"GET /","timeout_seconds":"soon"}]}`,
		"http has to look like \"POST /users\"": `{"test":"x","steps":[{"http":"GET / now"}]}`,
	} {
		d.put("bad.json", test)
		d.do(2, wants, "try", "bad.json")
	}
	d.put("breakmytest.json", `{"typo": 1}`)
	d.do(1, "typo", "run")
}

func TestOfficialClient(t *testing.T) {
	python := "python3"
	if runtime.GOOS == "windows" {
		python = "python"
	}
	if exec.Command(python, "-c", "import mcp, httpx2").Run() != nil {
		t.Skip("needs version 2 of the Python package mcp")
	}
	d := newDesk(t, nil)
	out, err := exec.Command(python, "tests/client.py", program, filepath.Join(d.dir, "breakmytest.json")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "fine") {
		t.Errorf("%v: %s", err, out)
	}
}
