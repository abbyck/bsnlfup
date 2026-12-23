package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

const loginHTML = `<title>Portal</title><!--messages-->%MSG%<!--messages-->
<form method="post" action="/"><input type="hidden" name="csrfmiddlewaretoken" value="tok">
<input type="text" name="login-username"><input type="password" name="login-password"></form>`

const usageHTML = `<title>Usage</title><style>x{}</style><h3>Plan: <b>Fibre 200</b></h3>
<input type="hidden" value="secret"><p>Used <span>12.5</span> GB</p>
<table><thead><tr><th>Date</th><th>GB</th></tr></thead><tbody>
<tr><td>22-12-2026</td><td> 40.1 </td></tr></tbody></table><script>var a=1</script>`

// portal mimics the real login: CSRF cookie + token + Referer, then a session cookie.
func portal(t *testing.T, landing string) *httptest.Server {
	login := func(w http.ResponseWriter, msg string) {
		http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "c", Path: "/"})
		w.Write([]byte(strings.Replace(loginHTML, "%MSG%", msg, 1)))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			login(w, "")
			return
		}
		if c, err := r.Cookie("csrftoken"); err != nil || c.Value != "c" ||
			r.FormValue("csrfmiddlewaretoken") != "tok" || r.Referer() == "" {
			http.Error(w, "csrf", http.StatusForbidden)
			return
		}
		if r.FormValue("login-username") != "me" || r.FormValue("login-password") != "p&ss" {
			login(w, `<div class="alert">Invalid login</div>`)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "s", Path: "/"})
		http.Redirect(w, r, landing, http.StatusFound)
	})
	mux.HandleFunc("/home/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<p>Welcome</p>")) })
	mux.HandleFunc("/broken/", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "oops", 500) })
	mux.HandleFunc("/usage/", func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("sessionid"); err != nil {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		w.Write([]byte(usageHTML))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestLoginAndParse(t *testing.T) {
	c := NewClient(portal(t, "/usage/").URL, nil)
	page, err := c.Fetch("me", "p&ss", usagePath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseUsage(page)
	if err != nil {
		t.Fatal(err)
	}
	want := &Usage{
		Title:  "Usage",
		Text:   []string{"Plan: Fibre 200", "Used 12.5 GB"},
		Tables: []Table{{Headers: []string{"Date", "GB"}, Rows: [][]string{{"22-12-2026", "40.1"}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestWrongPassword(t *testing.T) {
	c := NewClient(portal(t, "/usage/").URL, nil)
	_, err := c.Fetch("me", "no", usagePath)
	if err == nil || !strings.Contains(err.Error(), "Invalid login") {
		t.Fatalf("got %v", err)
	}
}

func TestRejectsUntrustedCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	c := NewClient(s.URL, nil)
	if _, _, err := c.do(http.MethodGet, "/", nil); err == nil || !strings.Contains(err.Error(), "x509") {
		t.Fatalf("got %v", err)
	}
}

// TestLivePortal checks TLS and the login form on the real site, without logging in.
func TestLivePortal(t *testing.T) {
	if os.Getenv("BSNL_LIVE") == "" {
		t.Skip("set BSNL_LIVE=1 to contact the real portal")
	}
	c := NewClient("https://fuptopup.bsnl.co.in", nil)
	page, _, err := c.do(http.MethodGet, "/usage/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !isLoginPage(page) || inputValue(page, "csrfmiddlewaretoken") == "" {
		t.Fatal("login form not recognised")
	}
}

func TestLandingPages(t *testing.T) {
	var trace strings.Builder
	c := NewClient(portal(t, "/home/").URL, &trace)
	page, err := c.Fetch("me", "p&ss", usagePath)
	if err != nil || string(page) != usageHTML {
		t.Fatalf("got %q, %v", page, err)
	}
	if !strings.Contains(trace.String(), "POST / cookies=[csrftoken] -> 302 -> /home/") || strings.Contains(trace.String(), "p&ss") || strings.Contains(trace.String(), "p%26ss") {
		t.Fatalf("trace: %s", trace.String())
	}
	c = NewClient(portal(t, "/broken/").URL, nil)
	if _, err := c.Fetch("me", "p&ss", usagePath); err == nil || !strings.Contains(err.Error(), "/broken/ returned 500") {
		t.Fatalf("got %v", err)
	}
}

func TestOutlineHidesValues(t *testing.T) {
	got := outline([]byte(`<title>Home</title><p>Asha 98450</p><a href="/usage/?id=98450">Asha</a>
<form method="post" action="/usage/"><input type="hidden" name="uid" value="98450"></form>`))
	for _, want := range []string{"link /usage/...", "form POST /usage/", "name=uid"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "98450") || strings.Contains(got, "Asha") {
		t.Errorf("leaks personal data: %s", got)
	}
}

func TestOpensHomeWhenUsageFails(t *testing.T) {
	home := false
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(loginHTML)) })
	mux.HandleFunc("POST /{$}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<p>Menu</p>")) })
	mux.HandleFunc("GET /home/", func(w http.ResponseWriter, r *http.Request) { home = true })
	mux.HandleFunc("GET /usage/", func(w http.ResponseWriter, r *http.Request) {
		if !home || !strings.HasSuffix(r.Referer(), "/home/") {
			http.Error(w, "oops", 500)
			return
		}
		w.Write([]byte(usageHTML))
	})
	s := httptest.NewServer(mux)
	defer s.Close()
	c := NewClient(s.URL, nil)
	if page, err := c.Fetch("me", "p&ss", usagePath); err != nil || string(page) != usageHTML {
		t.Fatalf("got %q, %v", page, err)
	}
}

// The real portal sets a cookie net/http can't parse and fails without it.
func TestSendsUnparsableCookiesBack(t *testing.T) {
	const raw = `token="a\054{\"k\": \"v,1\"}"`
	if _, err := http.ParseSetCookie(raw); err == nil {
		t.Fatal("net/http parses this cookie, so the test proves nothing")
	}
	var got []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Cookie"))
		switch len(got) {
		case 1:
			w.Header().Add("Set-Cookie", raw+"; HttpOnly; Path=/")
			w.Header().Add("Set-Cookie", "messages=x; Path=/")
		case 2:
			w.Header().Add("Set-Cookie", `messages=""; expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; Path=/`)
		}
	}))
	defer s.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("Cookie"); h != "" {
			t.Errorf("cookies leaked to another host: %s", h)
		}
	}))
	defer other.Close()

	var trace strings.Builder
	c := NewClient(s.URL, &trace)
	for range 3 {
		if _, _, err := c.do(http.MethodGet, "/", nil); err != nil {
			t.Fatal(err)
		}
	}
	c.base = other.URL
	if _, _, err := c.do(http.MethodGet, "/", nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"", raw + "; messages=x", raw}; !reflect.DeepEqual(got, want) {
		t.Fatalf("server received %q, want %q", got, want)
	}
	if strings.Contains(trace.String(), "054") {
		t.Fatalf("trace shows a cookie value: %s", trace.String())
	}
}

func TestRecords(t *testing.T) {
	const row = `<tr><td>1</td><td>Plan-200</td><td>Base</td><td>5000 GB</td><td>1307 GB</td></tr>`
	const wantText = `Service Name:  Plan-200
Service Type:  Base
Total Quota:   5000 GB
Total Usage:   1307 GB
Remaining:     3693 GB
Used:          26.1%
`
	const wantJSON = `[{"service_name":"Plan-200","service_type":"Base","total_quota":"5000 GB","total_usage":"1307 GB","remaining":"3693 GB","used":"26.1%"}]`
	for _, cell := range []string{"th", "td"} { // the header row may use either
		head := "<tr><td></td><td>Service Name</td><td>Service Type</td><td>Total Quota</td><td>Total Usage</td></tr>"
		head = strings.ReplaceAll(head, "td>", cell+">")
		u, err := ParseUsage([]byte("<a>Home</a><table>" + head + row + "</table>"))
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := PrintRecords(&b, u.Records()); err != nil || b.String() != wantText {
			t.Errorf("%s: got\n%s%v", cell, b.String(), err)
		}
		if j, err := json.Marshal(u.Records()); err != nil || string(j) != wantJSON {
			t.Errorf("%s: got %s, %v", cell, j, err)
		}
	}
}

func TestRemainingEdgeCases(t *testing.T) {
	for _, tc := range []struct{ quota, usage, left, used string }{
		{"Unlimited", "10 GB", "", ""},
		{"1 TB", "512 MB", "1023.5 GB", "0.0%"},
		{"100 GB", "120 GB", "0 GB", "120.0%"},
	} {
		r := addRemaining(Record{{"Total Quota", tc.quota}, {"Total Usage", tc.usage}})
		if r.get("Remaining") != tc.left || r.get("Used") != tc.used {
			t.Errorf("%+v: got %v", tc, r)
		}
	}
}
