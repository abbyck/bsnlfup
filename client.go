package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// The server omits this certificate (GeoTrust TLS RSA CA G1) from its chain.
//
//go:embed intermediate.pem
var intermediatePEM []byte

const (
	maxPage   = 10 << 20
	usagePath = "/usage/"
	homePath  = "/home/"
)

// Pages are the read-only pages that may be fetched. The portal also sells
// top-ups (/deal/), so nothing else is ever opened.
var Pages = map[string]string{
	"usage":   usagePath,
	"home":    homePath,
	"history": "/fup_history/",
}

var errLogin = errors.New("login failed")

type Client struct {
	http *http.Client
	base string
	at   string // path of the last page opened, sent as the Referer

	// Landing is the page the portal returned after the login form was sent.
	Landing []byte
	// LoggedIn is set once the portal accepts the login.
	LoggedIn bool
}

// NewClient logs each request to trace (never form data or cookie values) unless it is nil.
func NewClient(base string, trace io.Writer) *Client {
	return newClient(base, trace, newPortalDialer(trace))
}

func newClient(base string, trace io.Writer, d *portalDialer) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = d.DialContext
	tr.TLSClientConfig = tlsConfig(nil)
	var rt http.RoundTripper = tr
	if trace != nil {
		rt = tracer{tr, trace}
	}
	rt = &rawCookies{next: rt, sites: map[string][]rawCookie{}}
	return &Client{
		http: &http.Client{Transport: rt, Timeout: 30 * time.Second},
		base: strings.TrimRight(base, "/"),
		at:   "/",
	}
}

// tlsConfig trusts the given root certificates, or the system's if nil.
func tlsConfig(roots *x509.CertPool) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// The portal only negotiates RSA key exchange, which Go disables by default.
		CipherSuites: []uint16{
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_RSA_WITH_AES_128_GCM_SHA256,
		},
		// Go's built-in check can't be given extra intermediates, so it is
		// replaced (not skipped) by the full check in VerifyConnection.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("server sent no certificate")
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(intermediatePEM) {
				return errors.New("bad embedded intermediate certificate")
			}
			for _, c := range cs.PeerCertificates[1:] {
				pool.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{
				DNSName:       cs.ServerName,
				Intermediates: pool,
				Roots:         roots,
			})
			return err
		},
	}
}

type tracer struct {
	next http.RoundTripper
	w    io.Writer
}

func (t tracer) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(t.w, "%s %s cookies=%v -> %d", req.Method, req.URL.Path, cookieNames(req.Header.Get("Cookie")), resp.StatusCode)
	if loc, err := resp.Location(); err == nil {
		fmt.Fprintf(t.w, " -> %s", loc.Path)
	}
	fmt.Fprintln(t.w)
	for _, line := range resp.Header.Values("Set-Cookie") {
		name, _, _ := strings.Cut(line, "=")
		fmt.Fprintf(t.w, "  sets cookie %s\n", name)
	}
	return resp, nil
}

// Fetch logs in and returns the raw page at target, one of the Pages paths.
func (c *Client) Fetch(user, pass, target string) ([]byte, error) {
	login, _, err := c.do(http.MethodGet, "/", nil)
	if err != nil {
		return nil, fmt.Errorf("open login page: %w", err)
	}
	token := inputValue(login, "csrfmiddlewaretoken")
	if token == "" {
		return nil, errors.New("no CSRF token on the login page; the site may have changed")
	}
	landing, path, err := c.do(http.MethodPost, "/", url.Values{
		"csrfmiddlewaretoken": {token},
		"login-username":      {user},
		"login-password":      {pass},
	})
	c.Landing = landing
	if err != nil {
		return nil, fmt.Errorf("log in: %w", err)
	}
	if isLoginPage(landing) {
		if msg := loginMessage(landing); msg != "" {
			return nil, fmt.Errorf("%w: %s", errLogin, msg)
		}
		return nil, fmt.Errorf("%w: check the user name and password", errLogin)
	}
	c.LoggedIn = true
	if path == target {
		return landing, nil
	}
	page, _, err := c.do(http.MethodGet, target, nil)
	if err != nil && target != homePath {
		// The page may depend on account data that the home page loads.
		if _, _, herr := c.do(http.MethodGet, homePath, nil); herr == nil {
			page, _, err = c.do(http.MethodGet, target, nil)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("logged in (landed on %s), but opening the page failed: %w\n%s", path, err, outline(landing))
	}
	if isLoginPage(page) {
		return nil, fmt.Errorf("logged in (landed on %s), but %s asked to log in again", path, target)
	}
	return page, nil
}

// do returns the page and the path it was served from after any redirects.
// On an HTTP error status the page is returned along with the error.
func (c *Client) do(method, path string, form url.Values) ([]byte, string, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, "", err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Referer", c.base+c.at) // Django's CSRF check needs it over HTTPS
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) bsnlfup/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-IN,en;q=0.9")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	final := resp.Request.URL.Path
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage+1))
	switch {
	case err != nil:
	case len(b) > maxPage:
		err = errors.New("page is too large")
	case resp.StatusCode != http.StatusOK:
		err = fmt.Errorf("%s returned %s", final, resp.Status)
	default:
		c.at = final
	}
	return b, final, err
}

func inputValue(page []byte, name string) string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return ""
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "input" && attr(n, "name") == name {
			return attr(n, "value")
		}
	}
	return ""
}
