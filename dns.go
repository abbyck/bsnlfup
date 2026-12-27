package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const portalHost = "fuptopup.bsnl.co.in"

// portalDialer finds the portal without depending on the system's DNS: public
// resolvers fail on bsnl.co.in, and some routers redirect all DNS to one.
// A wrong address is harmless, as the certificate is still checked by name.
type portalDialer struct {
	servers []string // BSNL's DNS servers
	system  func(ctx context.Context, host string) ([]string, error)
	known   string // the portal's address on 2026-12-27, the last resort
	dial    func(ctx context.Context, network, addr string) (net.Conn, error)
	trace   io.Writer // may be nil
}

func newPortalDialer(trace io.Writer) *portalDialer {
	return &portalDialer{
		servers: []string{"61.1.1.1:53", "61.0.1.1:53"},
		system:  net.DefaultResolver.LookupHost,
		known:   "218.248.97.20",
		dial:    (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		trace:   trace,
	}
}

// DialContext connects to addr, trying each source of the portal's address in
// turn. Other hosts are dialled normally.
func (d *portalDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != portalHost {
		return d.dial(ctx, network, addr)
	}
	type source struct {
		name   string
		lookup func(context.Context, string) ([]string, error)
	}
	var sources []source
	for _, s := range d.servers {
		sources = append(sources, source{"DNS " + s, lookupAt(s)})
	}
	sources = append(sources,
		source{"system DNS", d.system},
		source{"built-in address", func(context.Context, string) ([]string, error) { return []string{d.known}, nil }})

	var errs []error
	tried := map[string]bool{}
	for _, s := range sources {
		lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, err := s.lookup(lctx, host)
		cancel()
		if err != nil {
			d.logf("%s: %v\n", s.name, err)
			errs = append(errs, fmt.Errorf("%s: %w", s.name, err))
		}
		for _, ip := range ips {
			if tried[ip] {
				continue
			}
			tried[ip] = true
			conn, err := d.dial(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				d.logf("connected to %s (%s)\n", ip, s.name)
				return conn, nil
			}
			d.logf("%s: %v\n", s.name, err)
			errs = append(errs, err)
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.Join(errs...)
}

func (d *portalDialer) logf(format string, args ...any) {
	if d.trace != nil {
		fmt.Fprintf(d.trace, format, args...)
	}
}

// lookupAt returns a lookup that asks only the given DNS server.
func lookupAt(server string) func(context.Context, string) ([]string, error) {
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, server)
		},
	}
	return func(ctx context.Context, host string) ([]string, error) {
		return r.LookupHost(ctx, host+".") // the dot skips search domains
	}
}
