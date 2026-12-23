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
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// The server omits this certificate (GeoTrust TLS RSA CA G1) from its chain.
//
//go:embed intermediate.pem
var intermediatePEM []byte

const maxPage = 10 << 20

type Client struct {
	http *http.Client
	base string
}

func NewClient(base string) (*Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tlsConfig()
	return &Client{
		http: &http.Client{Jar: jar, Transport: tr, Timeout: 30 * time.Second},
		base: strings.TrimRight(base, "/"),
	}, nil
}

func tlsConfig() *tls.Config {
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
			})
			return err
		},
	}
}

// Usage logs in and returns the raw usage page.
func (c *Client) Usage(user, pass string) ([]byte, error) {
	login, err := c.do(http.MethodGet, "/", nil)
	if err != nil {
		return nil, fmt.Errorf("open login page: %w", err)
	}
	token := inputValue(login, "csrfmiddlewaretoken")
	if token == "" {
		return nil, errors.New("no CSRF token on the login page; the site may have changed")
	}
	reply, err := c.do(http.MethodPost, "/", url.Values{
		"csrfmiddlewaretoken": {token},
		"login-username":      {user},
		"login-password":      {pass},
	})
	if err != nil {
		return nil, fmt.Errorf("log in: %w", err)
	}
	page, err := c.do(http.MethodGet, "/usage/", nil)
	if err != nil {
		return nil, fmt.Errorf("open usage page: %w", err)
	}
	if isLoginPage(page) { // the portal redirects here when not signed in
		if msg := loginMessage(reply); msg != "" {
			return nil, fmt.Errorf("login failed: %s", msg)
		}
		return nil, errors.New("login failed: check the user name and password")
	}
	return page, nil
}

func (c *Client) do(method, path string, form url.Values) ([]byte, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", c.base+"/") // Django's CSRF check needs it over HTTPS
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server returned %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage+1))
	if err == nil && len(b) > maxPage {
		err = errors.New("page is too large")
	}
	return b, err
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
