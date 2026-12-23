package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestParseSetCookie(t *testing.T) {
	if _, err := http.ParseSetCookie("token=" + rawToken); err == nil {
		t.Fatal("net/http parses rawToken, so the tests using it prove nothing")
	}
	for line, want := range map[string]struct {
		c       rawCookie
		expired bool
	}{
		"a=1":                                   {rawCookie{"a", "1"}, false},
		"a=1=2; Path=/; HttpOnly; Secure":       {rawCookie{"a", "1=2"}, false},
		"token=" + rawToken + "; Path=/":        {rawCookie{"token", rawToken}, false},
		"a=1; Max-Age=60":                       {rawCookie{"a", "1"}, false},
		`a=""; Max-Age=0`:                       {rawCookie{"a", `""`}, true},
		"a=1; max-age=-1":                       {rawCookie{"a", "1"}, true},
		"a=1; Max-Age=junk":                     {rawCookie{"a", "1"}, false},
		"a=1; Expires=junk":                     {rawCookie{"a", "1"}, false},
		"; Path=/":                              {rawCookie{"", ""}, false},
		"a=1; Expires=" + past:                  {rawCookie{"a", "1"}, true},
		"a=1; Expires=" + past + "; Max-Age=60": {rawCookie{"a", "1"}, false},
		"a=1; Max-Age=60; Expires=" + past:      {rawCookie{"a", "1"}, false},
	} {
		if c, expired := parseSetCookie(line); c != want.c || expired != want.expired {
			t.Errorf("%s: got %q expired=%v, want %q expired=%v", line, c, expired, want.c, want.expired)
		}
	}
}

const past = "Thu, 01 Jan 1970 00:00:00 GMT"

func TestCookiesAreReturnedUnchanged(t *testing.T) {
	replies := [][]string{
		{"token=" + rawToken + "; HttpOnly; Path=/", "messages=x; Path=/"},
		{`messages=""; Expires=` + past + `; Max-Age=0; Path=/`, "=nameless"},
		{"token=new"},
		nil,
	}
	var got []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range replies[len(got)] {
			w.Header().Add("Set-Cookie", c)
		}
		got = append(got, r.Header.Get("Cookie"))
	}))
	defer s.Close()
	c := NewClient(s.URL, nil)
	for range replies {
		if _, _, err := c.do(http.MethodGet, "/", nil); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"", "token=" + rawToken + "; messages=x", "token=" + rawToken, "token=new"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("server received %q\nwant %q", got, want)
	}
}

func TestCookiesStayOnTheirHost(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("Cookie")
	}))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "sessionid=secret")
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer s.Close()
	if _, _, err := NewClient(s.URL, nil).do(http.MethodGet, "/", nil); err != nil {
		t.Fatal(err)
	}
	if leaked != "" {
		t.Fatalf("cookies followed a redirect to another host: %s", leaked)
	}
}

func FuzzParseSetCookie(f *testing.F) {
	f.Add("token=" + rawToken + "; Max-Age=0; Expires=" + past)
	f.Add("=;=;")
	f.Fuzz(func(t *testing.T, line string) {
		if c, _ := parseSetCookie(line); strings.Contains(c.name+c.value, ";") {
			t.Fatalf("attributes leaked into the cookie: %q", c)
		}
	})
}
