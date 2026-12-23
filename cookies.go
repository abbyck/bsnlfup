package main

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// rawCookies stores cookies and sends them back byte for byte, as browsers do.
// The portal's "token" cookie contains characters that net/http refuses to
// parse, so the standard cookie jar silently drops it and /usage/ then fails.
//
// Cookies only go back to the exact scheme and host that set them. Path is
// ignored: everything here is one small site.
type rawCookies struct {
	next  http.RoundTripper
	sites map[string][]rawCookie
}

type rawCookie struct{ name, value string }

func (rc *rawCookies) RoundTrip(req *http.Request) (*http.Response, error) {
	site := req.URL.Scheme + "://" + req.URL.Host
	if cookies := rc.sites[site]; len(cookies) > 0 {
		pairs := make([]string, len(cookies))
		for i, c := range cookies {
			pairs[i] = c.name + "=" + c.value
		}
		req = req.Clone(req.Context())
		req.Header.Set("Cookie", strings.Join(pairs, "; "))
	}
	resp, err := rc.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	for _, line := range resp.Header.Values("Set-Cookie") {
		c, expired := parseSetCookie(line)
		if c.name == "" {
			continue
		}
		kept := slices.DeleteFunc(rc.sites[site], func(o rawCookie) bool { return o.name == c.name })
		if !expired {
			kept = append(kept, c)
		}
		rc.sites[site] = kept
	}
	return resp, nil
}

func parseSetCookie(line string) (c rawCookie, expired bool) {
	parts := strings.Split(line, ";")
	name, value, _ := strings.Cut(parts[0], "=")
	c = rawCookie{strings.TrimSpace(name), strings.TrimSpace(value)}
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch strings.ToLower(k) {
		case "max-age": // takes precedence over Expires
			if n, err := strconv.Atoi(v); err == nil {
				return c, n <= 0
			}
		case "expires":
			if t, err := http.ParseTime(v); err == nil {
				expired = t.Before(time.Now())
			}
		}
	}
	return c, expired
}

// cookieNames lists the names in a Cookie header, for tracing.
func cookieNames(header string) []string {
	names := []string{}
	for p := range strings.SplitSeq(header, ";") {
		if name, _, ok := strings.Cut(strings.TrimSpace(p), "="); ok {
			names = append(names, name)
		}
	}
	return names
}
