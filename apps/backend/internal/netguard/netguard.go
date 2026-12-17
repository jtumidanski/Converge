// Package netguard keeps hosted-mode provider traffic away from internal
// network destinations.
//
// In hosted mode every user registers their own provider base URL, and the
// server then makes authenticated requests to it. Without a guard that turns
// the server into a proxy into the network it runs on (SSRF). This package
// owns the one predicate that decides which addresses are internal, the
// operator allowlist that exempts named hosts from it, a connect-time
// http.Transport that enforces it after DNS resolution, and a
// registration-time host check.
//
// It is a leaf: standard library only, importable by app, auth and config.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked reports that a destination is a loopback, private, link-local,
// unspecified or CGNAT address and its host is not on the operator
// allowlist. Its message never names the resolved address.
var ErrBlocked = errors.New("netguard: destination is a private or internal address")

// cgnat is the RFC 6598 shared address space, which netip does not classify.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// IsBlocked reports whether a is an internal destination: loopback, private
// (RFC 1918 and fc00::/7), link-local unicast or multicast, unspecified, or
// CGNAT 100.64.0.0/10. IPv4-mapped IPv6 forms are unmapped first so
// ::ffff:127.0.0.1 is judged as 127.0.0.1. An invalid address is blocked:
// the guard fails closed.
func IsBlocked(a netip.Addr) bool {
	if !a.IsValid() {
		return true
	}
	a = a.Unmap()
	return a.IsLoopback() ||
		a.IsPrivate() ||
		a.IsLinkLocalUnicast() ||
		a.IsLinkLocalMulticast() ||
		a.IsUnspecified() ||
		cgnat.Contains(a)
}

// Allowlist is the operator's set of exempt hosts. An entry is either a bare
// host, which exempts every port, or host:port, which exempts that port only.
// Matching is exact and case-insensitive; there are no wildcards. The zero
// value exempts nothing.
type Allowlist struct {
	entries map[string]struct{}
}

// NewAllowlist builds an allowlist from already-validated entries
// (config.Load validates CONVERGE_PROVIDER_ALLOWED_HOSTS).
func NewAllowlist(entries []string) Allowlist {
	set := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		set[strings.ToLower(e)] = struct{}{}
	}
	return Allowlist{entries: set}
}

// Allows reports whether host (an IP literal or name, without brackets) on
// port is exempt.
func (l Allowlist) Allows(host, port string) bool {
	host = strings.ToLower(host)
	if _, ok := l.entries[host]; ok {
		return true
	}
	_, ok := l.entries[net.JoinHostPort(host, port)]
	return ok
}

const (
	dialTimeout   = 30 * time.Second
	dialKeepAlive = 30 * time.Second
)

// NewTransport clones http.DefaultTransport (keeping ProxyFromEnvironment)
// and replaces its dialer. A target whose host:port the allowlist exempts is
// dialled normally; every other target is dialled through a net.Dialer whose
// Control hook rejects blocked addresses. Control runs on the resolved
// address of each connection attempt, after DNS, so a name that rebinds to
// an internal address between checks is still refused.
//
// The rejected address is logged at debug only; the returned error wraps
// ErrBlocked and never names it.
func NewTransport(allow Allowlist, log *slog.Logger) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = http.ProxyFromEnvironment
	open := &net.Dialer{Timeout: dialTimeout, KeepAlive: dialKeepAlive}
	guarded := &net.Dialer{Timeout: dialTimeout, KeepAlive: dialKeepAlive, Control: control(log)}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, err := net.SplitHostPort(addr); err == nil && allow.Allows(host, port) {
			return open.DialContext(ctx, network, addr)
		}
		return guarded.DialContext(ctx, network, addr)
	}
	return t
}

func control(log *slog.Logger) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			log.Debug("provider connection refused: unparseable address", slog.String("network", network), slog.String("address", address))
			return fmt.Errorf("dial: %w", ErrBlocked)
		}
		if IsBlocked(ap.Addr()) {
			log.Debug("provider connection refused: internal address", slog.String("network", network), slog.String("address", address))
			return fmt.Errorf("dial: %w", ErrBlocked)
		}
		return nil
	}
}

// Resolver is the subset of *net.Resolver HostGuard needs, injectable so
// tests need no DNS.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// ErrUnresolved reports that the registration-time check could not resolve
// a host name. It is distinct from ErrBlocked: the caller decides whether an
// unresolvable host is acceptable (the connect-time transport remains the
// real gate either way).
var ErrUnresolved = errors.New("netguard: host could not be resolved")

// HostGuard is the registration-time check for a provider base URL.
type HostGuard struct {
	allow    Allowlist
	resolver Resolver
}

// NewHostGuard builds a HostGuard. resolver is normally net.DefaultResolver.
func NewHostGuard(allow Allowlist, resolver Resolver) *HostGuard {
	return &HostGuard{allow: allow, resolver: resolver}
}

// CheckURL vets an absolute http(s) base URL. It returns an error wrapping
// ErrBlocked when the URL's host is not allowlisted and is either an IP
// literal in a blocked range or a name whose every resolved address is
// blocked. A name that resolves to at least one public address passes. A
// lookup failure returns an error wrapping ErrUnresolved. A URL that does
// not parse, or has no host, returns a plain error.
func (g *HostGuard) CheckURL(ctx context.Context, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return errors.New("netguard: base url has no host")
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "80"
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		}
	}
	if g.allow.Allows(host, port) {
		return nil
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if IsBlocked(a) {
			return fmt.Errorf("netguard: base url host is an internal address: %w", ErrBlocked)
		}
		return nil
	}
	addrs, err := g.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("netguard: lookup %s: %w: %w", host, ErrUnresolved, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("netguard: lookup %s returned no addresses: %w", host, ErrUnresolved)
	}
	for _, a := range addrs {
		if !IsBlocked(a) {
			return nil
		}
	}
	return fmt.Errorf("netguard: base url host resolves only to internal addresses: %w", ErrBlocked)
}
