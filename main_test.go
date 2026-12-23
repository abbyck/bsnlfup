package main

import (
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
func portal(t *testing.T) *httptest.Server {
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
		http.Redirect(w, r, "/usage/", http.StatusFound)
	})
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
	c, err := NewClient(portal(t).URL)
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Usage("me", "p&ss")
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
	c, _ := NewClient(portal(t).URL)
	_, err := c.Usage("me", "no")
	if err == nil || !strings.Contains(err.Error(), "Invalid login") {
		t.Fatalf("got %v", err)
	}
}

func TestRejectsUntrustedCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	c, _ := NewClient(s.URL)
	if _, err := c.do(http.MethodGet, "/", nil); err == nil || !strings.Contains(err.Error(), "x509") {
		t.Fatalf("got %v", err)
	}
}

// TestLivePortal checks TLS and the login form on the real site, without logging in.
func TestLivePortal(t *testing.T) {
	if os.Getenv("BSNL_LIVE") == "" {
		t.Skip("set BSNL_LIVE=1 to contact the real portal")
	}
	c, _ := NewClient("https://fuptopup.bsnl.co.in")
	page, err := c.do(http.MethodGet, "/usage/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !isLoginPage(page) || inputValue(page, "csrfmiddlewaretoken") == "" {
		t.Fatal("login form not recognised")
	}
}
