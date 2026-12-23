package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testApp runs the whole program with everything outside it replaced.
type testApp struct {
	app
	store    *memStore
	env      map[string]string
	out, err strings.Builder
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { null.Close() })
	a := &testApp{store: &memStore{m: map[string]string{}}, env: map[string]string{}}
	a.app = app{
		stdin: null, stdout: &a.out, stderr: &a.err,
		getenv: func(k string) (string, bool) { v, ok := a.env[k]; return v, ok },
		logins: loginStore{a.store, time.Minute},
	}
	return a
}

// expect runs the program and checks the exit code, the exact standard
// output, and that standard error contains each of errParts.
func (a *testApp) expect(t *testing.T, args []string, code int, out string, errParts ...string) {
	t.Helper()
	a.out.Reset()
	a.err.Reset()
	if got := a.main(args); got != code || a.out.String() != out {
		t.Fatalf("%q: exit %d, want %d\nstdout: %q\nwant:   %q\nstderr: %s", args, got, code, a.out.String(), out, &a.err)
	}
	if len(errParts) == 0 && a.err.Len() > 0 {
		t.Errorf("%q: unexpected stderr: %s", args, &a.err)
	}
	for _, p := range errParts {
		if !strings.Contains(a.err.String(), p) {
			t.Errorf("%q: missing %q in stderr: %s", args, p, &a.err)
		}
	}
	if strings.Contains(a.out.String()+a.err.String(), testPass) {
		t.Errorf("%q: the password was printed", args)
	}
}

func (a *testApp) useTerminal(t *testing.T, user, pass string) *terminal {
	x := newTerminal(t)
	a.stdin = x.tty
	a.stderr = teeWriter{&a.err, x.tty}
	x.answer(t, "User name: ", user+"\n", "Password: ", pass+"\n")
	return x
}

type teeWriter struct {
	a *strings.Builder
	b *os.File
}

func (w teeWriter) Write(p []byte) (int, error) { w.a.Write(p); return w.b.Write(p) }

func TestLoginIsSavedReusedAndForgotten(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	url := []string{"-url", p.url}

	x := a.useTerminal(t, " "+testUser+" ", testPass)
	a.expect(t, url, 0, usageText, "Login saved in your keyring")
	if s := x.text(); !strings.Contains(s, testUser) || strings.Contains(s, testPass) {
		t.Errorf("the screen should show the user name but not the password: %q", s)
	}

	b := newTestApp(t) // a later run, without a terminal
	b.store = a.store
	b.logins.secrets = a.store
	b.expect(t, []string{"-url", p.url + "/"}, 0, usageText)
	b.expect(t, append(url, "logout"), 0, "Logged out. The saved login was removed.\n")
	b.expect(t, append(url, "logout"), 0, "There was no saved login.\n")
	b.expect(t, url, 1, "", "no login available")
}

func TestRejectedLoginIsNotSaved(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.useTerminal(t, testUser, "wrong")
	a.expect(t, []string{"-url", p.url}, 1, "", "login failed")
	if len(a.store.m) != 0 {
		t.Fatalf("saved %v", a.store.m)
	}
	if strings.Contains(a.err.String(), "saved login") {
		t.Errorf("a typed login was called saved: %s", &a.err)
	}
}

func TestLoginIsSavedEvenIfThePageFails(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	p.broken = true
	a.useTerminal(t, testUser, testPass)
	a.expect(t, []string{"-url", p.url}, 1, "", "Login saved", "returned 500")
	if len(a.store.m) != 1 {
		t.Fatalf("saved %v", a.store.m)
	}
}

func TestEmptyUserName(t *testing.T) {
	a := newTestApp(t)
	a.useTerminal(t, "", "")
	a.expect(t, nil, 1, "", "user name is required")
}

func TestSavedLoginRejected(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.logins.save(p.url, Login{User: testUser, Pass: "old"})
	a.expect(t, []string{"-url", p.url}, 1, "", "This was your saved login", "bsnlfup logout")
	if len(a.store.m) != 1 {
		t.Error("the saved login was removed without asking")
	}
}

func TestSavedLoginIsNotSentToAnotherSite(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.logins.save(portalURL, Login{User: testUser, Pass: testPass})
	a.expect(t, []string{"-url", p.url}, 1, "", "no login available")
	if p.seen() != "" {
		t.Errorf("contacted the other site: %s", p.seen())
	}
}

func TestEnvironmentLogin(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.logins.save(p.url, Login{User: testUser, Pass: "old"})
	a.env["BSNL_USER"] = testUser
	a.expect(t, []string{"-url", p.url}, 1, "", "saved login") // needs both
	a.env["BSNL_PASS"] = testPass
	a.expect(t, []string{"-url", p.url}, 0, usageText)
	if l, _ := a.logins.load(p.url); l.Pass != "old" {
		t.Error("the environment login replaced the saved one")
	}
}

func TestWithoutWorkingKeyring(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.store.fail = errors.New("no session bus")
	a.expect(t, []string{"-url", p.url}, 1, "", "can't read the saved login: no session bus", "no login available")
	a.expect(t, []string{"-url", p.url, "logout"}, 1, "", "can't remove the saved login: no session bus")
	a.useTerminal(t, testUser, testPass)
	a.expect(t, []string{"-url", p.url}, 0, usageText, "login not saved, no working keyring: no session bus")
}

func TestLockedKeyringFallsBackToAsking(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.store.hang = make(chan struct{})
	defer close(a.store.hang)
	a.logins.timeout = 20 * time.Millisecond
	a.useTerminal(t, testUser, testPass)
	a.expect(t, []string{"-url", p.url}, 0, usageText, "it may be locked", "login not saved")
}

func TestOutputFormats(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.env["BSNL_USER"], a.env["BSNL_PASS"] = testUser, testPass
	p.usageBody = strings.ReplaceAll(usagePage, "Plan-200", "A&amp;B &lt;200&gt;")

	if code := a.main([]string{"-url", p.url, "-json"}); code != 0 {
		t.Fatal(&a.err)
	}
	var got []map[string]string
	if err := json.Unmarshal([]byte(a.out.String()), &got); err != nil || len(got) != 1 || got[0]["service_name"] != "A&B <200>" || got[0]["used"] != "26.1%" {
		t.Fatalf("got %v, %v", got, err)
	}
	if !strings.Contains(a.out.String(), "A&B <200>") {
		t.Error("JSON text is HTML-escaped")
	}

	p.usageBody = "<p>No data today</p>"
	a.expect(t, []string{"-url", p.url}, 1, "", "no table found on the page; use -all")
	a.expect(t, []string{"-url", p.url, "-all"}, 0, "No data today\n")
	a.expect(t, []string{"-url", p.url, "-all", "-page", "home"}, 0, "Home Know Your Usage Deal\n")
	a.expect(t, []string{"-url", p.url, "-all", "-v"}, 0, "No data today\n", "GET /usage/ cookies=[")
}

func TestSaveAndReadFile(t *testing.T) {
	p, a := newPortal(t), newTestApp(t)
	a.env["BSNL_USER"], a.env["BSNL_PASS"] = testUser, testPass
	file := filepath.Join(t.TempDir(), "page.html")

	check := func(want string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil || string(b) != want {
			t.Fatalf("saved %q, %v", b, err)
		}
		if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
			t.Errorf("others can read the saved page: %v", st.Mode())
		}
	}
	a.expect(t, []string{"-url", p.url, "-save", file}, 0, usageText)
	check(usagePage)

	a.env = map[string]string{} // -file needs no login and no network
	before := p.seen()
	a.expect(t, []string{"-url", p.url, "-file", file}, 0, usageText)
	if p.seen() != before {
		t.Error("-file contacted the portal")
	}

	a.env["BSNL_USER"], a.env["BSNL_PASS"] = testUser, testPass
	p.broken = true
	a.expect(t, []string{"-url", p.url, "-save", file}, 1, "", "saved the page shown after login", "returned 500")
	check(menuPage)

	bad := filepath.Join(t.TempDir(), "missing", "page.html")
	a.expect(t, []string{"-url", p.url, "-save", bad}, 1, "", "returned 500", "no such file")
	a.expect(t, []string{"-file", bad}, 1, "", "no such file")
	p.broken = false
	a.expect(t, []string{"-url", p.url, "-save", bad}, 1, "", "no such file")
}

func TestArguments(t *testing.T) {
	a := newTestApp(t)
	a.expect(t, []string{"-h"}, 0, "", "bsnlfup [flags] logout", "-json")
	a.expect(t, []string{"-nope"}, 2, "", "not defined: -nope")
	a.expect(t, []string{"login"}, 1, "", `unknown arguments ["login"]`)
	a.expect(t, []string{"logout", "-v"}, 1, "", "flags go before it")
	a.expect(t, []string{"-page", "deal"}, 1, "", `unknown page "deal"`)
}
