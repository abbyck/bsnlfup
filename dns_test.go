package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// fakeDNS answers A queries with ip, or SERVFAIL if ip is empty.
func fakeDNS(t *testing.T, ip string) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			q := m.Questions[0]
			m.Response, m.RecursionAvailable, m.Additionals = true, true, nil
			if ip == "" {
				m.RCode = dnsmessage.RCodeServerFailure
			} else if q.Type == dnsmessage.TypeA && q.Name.String() == portalHost+"." {
				m.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 30},
					Body:   &dnsmessage.AResource{A: [4]byte(net.ParseIP(ip).To4())},
				}}
			}
			if out, err := m.Pack(); err == nil {
				pc.WriteTo(out, from)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func TestPortalDialer(t *testing.T) {
	const a, b, sys, known = "192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4"
	noSystem := func(context.Context, string) ([]string, error) { return nil, errors.New("no system DNS") }
	system := func(context.Context, string) ([]string, error) { return []string{sys}, nil }
	for _, tc := range []struct {
		name    string
		host    string
		servers []string // address each server answers with
		system  func(context.Context, string) ([]string, error)
		down    []string // addresses that refuse connections
		want    []string // addresses dialled, in order
		fails   bool
	}{
		{"first BSNL server", portalHost, []string{a, b}, system, nil, []string{a}, false},
		{"second BSNL server", portalHost, []string{"", b}, system, nil, []string{b}, false},
		{"system DNS", portalHost, []string{"", ""}, system, nil, []string{sys}, false},
		{"all DNS fails", portalHost, []string{"", ""}, noSystem, nil, []string{known}, false},
		{"address is dead", portalHost, []string{a, a}, noSystem, []string{a}, []string{a, known}, false},
		{"nothing works", portalHost, []string{""}, noSystem, []string{known}, []string{known}, true},
		{"other host", "example.test", []string{a}, system, nil, []string{"example.test"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			d := &portalDialer{system: tc.system, known: known,
				dial: func(_ context.Context, _, addr string) (net.Conn, error) {
					host, port, _ := net.SplitHostPort(addr)
					if port != "443" {
						t.Errorf("dialled port %s", port)
					}
					got = append(got, host)
					if slices.Contains(tc.down, host) {
						return nil, errors.New("refused")
					}
					c, _ := net.Pipe()
					return c, nil
				}}
			for _, ip := range tc.servers {
				d.servers = append(d.servers, fakeDNS(t, ip))
			}
			_, err := d.DialContext(context.Background(), "tcp", net.JoinHostPort(tc.host, "443"))
			if (err != nil) != tc.fails || !slices.Equal(got, tc.want) {
				t.Fatalf("dialled %v, err %v; want %v", got, err, tc.want)
			}
		})
	}
}

// TestLivePortalWithoutDNS reaches the real site when every DNS lookup fails.
func TestLivePortalWithoutDNS(t *testing.T) {
	if os.Getenv("BSNL_LIVE") == "" {
		t.Skip("set BSNL_LIVE=1 to contact the real portal")
	}
	var trace bytes.Buffer
	d := newPortalDialer(&trace)
	d.servers = []string{fakeDNS(t, "")}
	d.system = func(context.Context, string) ([]string, error) { return nil, errors.New("no system DNS") }
	page, _, err := newClient(portalURL, nil, d).do(http.MethodGet, "/", nil)
	if err != nil || !isLoginPage(page) || !strings.Contains(trace.String(), "built-in address") {
		t.Fatalf("err=%v, trace:\n%s", err, &trace)
	}
}
