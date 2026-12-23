package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFetch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		setup    func(*portal)
		page     string
		requests string
	}{
		{"menu after login", func(*portal) {}, usagePath, "GET /, POST /, GET /usage/"},
		{"redirect straight to usage", func(p *portal) { p.landing = "/usage/" }, usagePath, "GET /, POST /, GET /usage/"},
		{"redirect to home", func(p *portal) { p.landing = "/home/" }, usagePath, "GET /, POST /, GET /home/, GET /usage/"},
		{"home must be opened first", func(p *portal) { p.needsHome = true }, usagePath, "GET /, POST /, GET /usage/, GET /home/, GET /usage/"},
		{"history page", func(*portal) {}, "/fup_history/", "GET /, POST /, GET /fup_history/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPortal(t)
			tc.setup(p)
			c := NewClient(p.url+"/", nil)
			page, err := c.Fetch(testUser, testPass, tc.page)
			if err != nil || string(page) != usagePage {
				t.Fatalf("got %q, %v", page, err)
			}
			if !c.LoggedIn {
				t.Error("LoggedIn is false")
			}
			if p.seen() != tc.requests {
				t.Errorf("requests: %s\nwant:     %s", p.seen(), tc.requests)
			}
		})
	}
}

func TestFetchRejectedLogin(t *testing.T) {
	for msg, want := range map[string]string{
		"": "login failed: check the user name and password",
		`<div class="alert">Invalid <b>login</b></div>`: "login failed: Invalid login",
	} {
		p := newPortal(t)
		p.loginMsg = msg
		c := NewClient(p.url, nil)
		_, err := c.Fetch(testUser, "wrong", usagePath)
		if !errors.Is(err, errLogin) || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
		if c.LoggedIn {
			t.Error("LoggedIn is true after a rejected login")
		}
		if p.seen() != "GET /, POST /" {
			t.Errorf("kept going after a rejected login: %s", p.seen())
		}
	}
}

func TestFetchBrokenPageStaysLoggedIn(t *testing.T) {
	p := newPortal(t)
	p.broken = true
	c := NewClient(p.url, nil)
	_, err := c.Fetch(testUser, testPass, usagePath)
	if err == nil || errors.Is(err, errLogin) || !c.LoggedIn {
		t.Fatalf("err=%v LoggedIn=%v", err, c.LoggedIn)
	}
	for _, want := range []string{"/usage/ returned 500", "link /deal/"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
	if strings.Contains(p.seen(), "/deal/") {
		t.Errorf("opened the shop page: %s", p.seen())
	}
}

func TestFetchBadServers(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		handler    http.HandlerFunc
	}{
		{"no CSRF token", "no CSRF token", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("maintenance")) }},
		{"server error", "returned 503", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }},
		{"huge page", "too large", func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, maxPage+1)) }},
		{"cut-off reply", "unexpected EOF", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("short"))
		}},
		{"redirect loop", "redirects", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", 302) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(tc.handler)
			defer s.Close()
			_, err := NewClient(s.URL, nil).Fetch(testUser, testPass, usagePath)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTraceHasNoSecrets(t *testing.T) {
	p := newPortal(t)
	var trace strings.Builder
	if _, err := NewClient(p.url, &trace).Fetch(testUser, testPass, usagePath); err != nil {
		t.Fatal(err)
	}
	want := `GET / cookies=[] -> 200
  sets cookie csrftoken
POST / cookies=[csrftoken] -> 200
  sets cookie sessionid
  sets cookie token
GET /usage/ cookies=[csrftoken sessionid token] -> 200
`
	if trace.String() != want { // an exact match also rules out leaked values
		t.Fatalf("got:\n%s\nwant:\n%s", &trace, want)
	}
}

// issue signs a certificate with parent, or self-signs it if parent is nil.
func issue(t *testing.T, name string, ca bool, parent *tls.Certificate) *tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		BasicConstraintsValid: true, IsCA: ca,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	if ca {
		tmpl.KeyUsage = x509.KeyUsageCertSign
	} else {
		tmpl.DNSNames = []string{name}
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
	signer, signerKey := tmpl, any(key)
	if parent != nil {
		signer, signerKey = parent.Leaf, parent.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

func TestTLS(t *testing.T) {
	root := issue(t, "root", true, nil)
	mid := issue(t, "intermediate", true, root)
	good := issue(t, "portal.test", false, mid)
	chain := &tls.Certificate{Certificate: [][]byte{good.Certificate[0], mid.Certificate[0]}, PrivateKey: good.PrivateKey}
	roots := x509.NewCertPool()
	roots.AddCert(root.Leaf)

	// As on the real portal: TLS 1.2 with RSA key exchange only.
	old := &tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_RSA_WITH_AES_256_GCM_SHA384}}

	for _, tc := range []struct {
		name, host string
		cert       *tls.Certificate
		embedded   *tls.Certificate // stands in for intermediate.pem
		want       string
	}{
		{"complete chain", "portal.test", chain, nil, ""},
		{"server omits the intermediate we carry", "portal.test", good, mid, ""},
		{"server omits an unknown intermediate", "portal.test", good, nil, "unknown authority"},
		{"wrong host", "evil.test", chain, nil, "not evil.test"},
		{"self-signed", "portal.test", issue(t, "portal.test", false, nil), nil, "unknown authority"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.embedded != nil {
				saved := intermediatePEM
				defer func() { intermediatePEM = saved }()
				intermediatePEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tc.embedded.Certificate[0]})
			}
			conf := old.Clone()
			conf.Certificates = []tls.Certificate{*tc.cert}
			ln, err := tls.Listen("tcp", "127.0.0.1:0", conf)
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			go func() {
				if c, err := ln.Accept(); err == nil {
					c.(*tls.Conn).Handshake()
					c.Close()
				}
			}()
			client := tlsConfig(roots)
			client.ServerName = tc.host
			c, err := tls.Dial("tcp", ln.Addr().String(), client)
			if err == nil {
				c.Close()
			}
			if (tc.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// The checks above use tlsConfig directly; this proves the client uses it.
func TestClientRejectsUntrustedServer(t *testing.T) {
	hit := false
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	s.Config.ErrorLog = quietLog
	s.StartTLS()
	defer s.Close()
	_, err := NewClient(s.URL, nil).Fetch(testUser, testPass, usagePath)
	if err == nil || !strings.Contains(err.Error(), "x509") || hit {
		t.Fatalf("err=%v, request sent=%v", err, hit)
	}
}

// TestLivePortal checks TLS and the login form on the real site, without logging in.
func TestLivePortal(t *testing.T) {
	if os.Getenv("BSNL_LIVE") == "" {
		t.Skip("set BSNL_LIVE=1 to contact the real portal")
	}
	page, path, err := NewClient(portalURL, nil).do(http.MethodGet, usagePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/" || !isLoginPage(page) || inputValue(page, "csrfmiddlewaretoken") == "" {
		t.Fatalf("login form not recognised at %s", path)
	}
}
