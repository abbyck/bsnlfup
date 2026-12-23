package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	testUser = "me@ftth.test"
	testPass = `p&s "ß+%`

	// net/http can't parse this cookie. The real portal sets one like it.
	rawToken = `"a\054{\"k\": \"v,1\"}"`

	loginForm = `<title>Portal</title><!--messages-->%s<!--messages-->
<form method="post" action="/"><input type="hidden" name="csrfmiddlewaretoken" value="tok">
<input type="text" name="login-username"><input type="password" name="login-password"></form>`

	menuPage = `<title>Portal</title><a href="/home/">Home</a> <a href="/usage/">Know Your Usage</a> <a href="/deal/">Deal</a>`

	usagePage = `<title>Portal</title><a href="/home/">Home</a><h3>Know your usage</h3>
<table><thead><tr><th></th><th>Service Name</th><th>Service Type</th><th>Total Quota</th><th>Total Usage</th></tr></thead>
<tbody><tr><td>1</td><td>Plan-200</td><td>Base</td><td>5000 GB</td><td>1307 GB</td></tr></tbody></table>`

	usageText = `Service Name:  Plan-200
Service Type:  Base
Total Quota:   5000 GB
Total Usage:   1307 GB
Remaining:     3693 GB
Used:          26.1%
`
)

// portal imitates the behaviour seen on the real site: Django's CSRF checks,
// a login answered with 200 and a menu, and a 500 from the data pages when
// the token cookie does not come back unchanged.
type portal struct {
	url string

	// Options, set before use.
	landing   string // redirect here after login instead of showing the menu
	needsHome bool   // data pages fail until /home/ has been opened
	usageBody string // replaces usagePage
	broken    bool   // data pages always fail
	loginMsg  string // message shown for a rejected login

	mu       sync.Mutex
	homeSeen bool
	requests []string
}

func newPortal(t *testing.T) *portal {
	t.Helper()
	p := &portal{usageBody: usagePage}
	s := httptest.NewServer(p)
	t.Cleanup(s.Close)
	p.url = s.URL
	return p
}

func (p *portal) seen() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.requests, ", ")
}

func (p *portal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, r.Method+" "+r.URL.Path)

	header := r.Header.Get("Cookie")
	loggedIn := strings.Contains(header, "sessionid=s")
	if r.URL.Path != "/" && !loggedIn {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	switch r.URL.Path {
	case "/":
		if r.Method == http.MethodPost {
			p.login(w, r, header)
			return
		}
		w.Header().Add("Set-Cookie", "csrftoken=c; Max-Age=31449600; Path=/; Secure")
		fmt.Fprintf(w, loginForm, "")
	case "/home/":
		p.homeSeen = true
		io.WriteString(w, menuPage)
	case "/usage/", "/fup_history/":
		if p.broken || !strings.Contains(header, "token="+rawToken) || (p.needsHome && !p.homeSeen) {
			http.Error(w, "Server Error (500)", http.StatusInternalServerError)
			return
		}
		io.WriteString(w, p.usageBody)
	default:
		http.NotFound(w, r)
	}
}

func (p *portal) login(w http.ResponseWriter, r *http.Request, header string) {
	if !strings.Contains(header, "csrftoken=c") || r.PostFormValue("csrfmiddlewaretoken") != "tok" || r.Referer() != p.url+"/" {
		http.Error(w, "CSRF verification failed", http.StatusForbidden)
		return
	}
	if r.PostFormValue("login-username") != testUser || r.PostFormValue("login-password") != testPass {
		fmt.Fprintf(w, loginForm, p.loginMsg)
		return
	}
	w.Header().Add("Set-Cookie", "sessionid=s; HttpOnly; Path=/")
	w.Header().Add("Set-Cookie", "token="+rawToken+"; Path=/")
	if p.landing != "" {
		http.Redirect(w, r, p.landing, http.StatusFound)
		return
	}
	io.WriteString(w, menuPage)
}
