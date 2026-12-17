package netguard

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestIsBlocked(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		// loopback
		{"127.0.0.1", true},
		{"127.255.255.254", true},
		{"::1", true},
		{"::ffff:127.0.0.1", true},
		// RFC 1918 and edges
		{"10.0.0.1", true},
		{"10.255.255.255", true},
		{"11.0.0.0", false},
		{"172.16.0.1", true},
		{"172.31.255.255", true},
		{"172.15.255.255", false},
		{"172.32.0.0", false},
		{"192.168.1.1", true},
		{"192.169.0.0", false},
		{"::ffff:10.1.2.3", true},
		{"::ffff:192.168.0.1", true},
		// fc00::/7
		{"fc00::1", true},
		{"fd12:3456::1", true},
		{"fe00::1", false},
		// link-local unicast and multicast
		{"169.254.169.254", true},
		{"::ffff:169.254.169.254", true},
		{"fe80::1", true},
		{"fe80::1%eth0", true},
		{"224.0.0.1", true},
		{"ff02::1", true},
		// unspecified
		{"0.0.0.0", true},
		{"::", true},
		{"::ffff:0.0.0.0", true},
		// CGNAT 100.64.0.0/10 and edges
		{"100.64.0.0", true},
		{"100.127.255.255", true},
		{"100.63.255.255", false},
		{"100.128.0.0", false},
		{"::ffff:100.64.0.1", true},
		{"::ffff:100.128.0.1", false},
		// public
		{"8.8.8.8", false},
		{"2001:4860:4860::8888", false},
		{"::ffff:8.8.8.8", false},
	}
	for _, tc := range cases {
		t.Run(tc.addr, func(t *testing.T) {
			if got := IsBlocked(netip.MustParseAddr(tc.addr)); got != tc.want {
				t.Fatalf("IsBlocked(%s) = %v, want %v", tc.addr, got, tc.want)
			}
		})
	}
	if !IsBlocked(netip.Addr{}) {
		t.Fatal("IsBlocked(invalid) = false, want true (fail closed)")
	}
}

func TestAllowlistAllows(t *testing.T) {
	l := NewAllowlist([]string{"Forgejo.LAN", "git.internal:3000", "::1", "[fd00::1]:8443"})
	cases := []struct {
		host, port string
		want       bool
	}{
		{"forgejo.lan", "443", true},
		{"FORGEJO.lan", "80", true},
		{"git.internal", "3000", true},
		{"git.internal", "3001", false},
		{"::1", "9999", true},
		{"fd00::1", "8443", true},
		{"fd00::1", "443", false},
		{"other.lan", "443", false},
		{"lan", "443", false},
	}
	for _, tc := range cases {
		if got := l.Allows(tc.host, tc.port); got != tc.want {
			t.Errorf("Allows(%q, %q) = %v, want %v", tc.host, tc.port, got, tc.want)
		}
	}
	if (Allowlist{}).Allows("forgejo.lan", "443") {
		t.Error("zero Allowlist allowed a host")
	}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestTransportBlocksLoopbackUnlessAllowlisted dials a real httptest server
// on 127.0.0.1: refused with no allowlist entry, served when either the bare
// IP or the exact IP:port is allowlisted.
func TestTransportBlocksLoopbackUnlessAllowlisted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}

	get := func(allow []string) error {
		t.Helper()
		tr := NewTransport(NewAllowlist(allow), discard())
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
		resp, err := client.Get(srv.URL)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		if string(body) != "ok" {
			t.Fatalf("body = %q, want ok", body)
		}
		return nil
	}

	t.Run("blocked without an entry", func(t *testing.T) {
		err := get(nil)
		if !errors.Is(err, ErrBlocked) {
			t.Fatalf("Get = %v, want an error wrapping ErrBlocked", err)
		}
	})
	t.Run("blocked when another port is allowlisted", func(t *testing.T) {
		err := get([]string{net.JoinHostPort(host, "1")})
		if !errors.Is(err, ErrBlocked) {
			t.Fatalf("Get = %v, want an error wrapping ErrBlocked", err)
		}
	})
	t.Run("allowed by bare IP", func(t *testing.T) {
		if err := get([]string{host}); err != nil {
			t.Fatalf("Get = %v, want success", err)
		}
	})
	t.Run("allowed by IP:port", func(t *testing.T) {
		if err := get([]string{net.JoinHostPort(host, port)}); err != nil {
			t.Fatalf("Get = %v, want success", err)
		}
	})
}

// TestTransportErrorOmitsTheAddressFromTheSentinel checks the rejection's
// own message names no address; only the debug log does.
func TestTransportErrorOmitsTheAddressFromTheSentinel(t *testing.T) {
	if strings.Contains(ErrBlocked.Error(), "127.") {
		t.Fatal("sentinel message names an address")
	}
	var buf strings.Builder
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	err := control(log)("tcp4", "10.1.2.3:443", nil)
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("control = %v, want ErrBlocked", err)
	}
	if strings.Contains(err.Error(), "10.1.2.3") {
		t.Fatalf("control error %q names the resolved address", err)
	}
	if !strings.Contains(buf.String(), "10.1.2.3") {
		t.Fatalf("debug log %q does not record the refused address", buf.String())
	}
	if err := control(log)("tcp4", "93.184.216.34:443", nil); err != nil {
		t.Fatalf("control(public) = %v, want nil", err)
	}
	if err := control(log)("tcp", "not-an-address", nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("control(unparseable) = %v, want ErrBlocked (fail closed)", err)
	}
}

func TestTransportKeepsProxyFromEnvironment(t *testing.T) {
	tr := NewTransport(Allowlist{}, discard())
	if tr.Proxy == nil {
		t.Fatal("Proxy is nil; want http.ProxyFromEnvironment")
	}
	if tr.DialContext == nil {
		t.Fatal("DialContext is nil")
	}
}

type fakeResolver struct {
	addrs map[string][]string
	err   error
	calls int
}

func (f *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	var out []netip.Addr
	for _, s := range f.addrs[host] {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

func TestHostGuardCheckURL(t *testing.T) {
	res := &fakeResolver{addrs: map[string][]string{
		"internal.lan":   {"10.0.0.7"},
		"mixed.example":  {"10.0.0.7", "93.184.216.34"},
		"public.example": {"93.184.216.34"},
		"mapped.example": {"::ffff:127.0.0.1"},
		"cgnat.example":  {"100.64.1.1"},
		"empty.example":  {},
		"forgejo.lan":    {"192.168.1.10"},
		"forgejo2.lan":   {"192.168.1.11"},
	}}
	g := NewHostGuard(NewAllowlist([]string{"forgejo.lan", "forgejo2.lan:3000", "10.9.9.9"}), res)
	cases := []struct {
		url  string
		want error
	}{
		{"https://public.example", nil},
		{"https://mixed.example", nil},
		{"https://internal.lan", ErrBlocked},
		{"https://mapped.example", ErrBlocked},
		{"https://cgnat.example", ErrBlocked},
		{"https://empty.example", ErrUnresolved},
		{"http://127.0.0.1:8080", ErrBlocked},
		{"http://[::1]:8080", ErrBlocked},
		{"http://[::ffff:192.168.0.1]", ErrBlocked},
		{"https://169.254.169.254", ErrBlocked},
		{"https://8.8.8.8", nil},
		{"https://10.9.9.9", nil},
		{"https://forgejo.lan", nil},
		{"http://FORGEJO.lan:3000", nil},
		{"http://forgejo2.lan:3000", nil},
		{"https://forgejo2.lan", ErrBlocked},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			err := g.CheckURL(context.Background(), tc.url)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("CheckURL = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("CheckURL = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestHostGuardAllowlistedHostIsNotResolved(t *testing.T) {
	res := &fakeResolver{err: errors.New("must not be called")}
	g := NewHostGuard(NewAllowlist([]string{"forgejo.lan"}), res)
	if err := g.CheckURL(context.Background(), "https://forgejo.lan"); err != nil {
		t.Fatalf("CheckURL = %v, want nil", err)
	}
	if res.calls != 0 {
		t.Fatalf("resolver called %d times for an allowlisted host", res.calls)
	}
}

func TestHostGuardLookupFailureIsUnresolved(t *testing.T) {
	dnsErr := errors.New("no such host")
	g := NewHostGuard(Allowlist{}, &fakeResolver{err: dnsErr})
	err := g.CheckURL(context.Background(), "https://nowhere.example")
	if !errors.Is(err, ErrUnresolved) || !errors.Is(err, dnsErr) {
		t.Fatalf("CheckURL = %v, want ErrUnresolved wrapping the lookup error", err)
	}
	if errors.Is(err, ErrBlocked) {
		t.Fatal("a lookup failure must not be reported as blocked")
	}
}

func TestHostGuardRejectsAURLWithoutAHost(t *testing.T) {
	g := NewHostGuard(Allowlist{}, &fakeResolver{})
	err := g.CheckURL(context.Background(), "https://")
	if err == nil || errors.Is(err, ErrBlocked) || errors.Is(err, ErrUnresolved) {
		t.Fatalf("CheckURL = %v, want a plain error", err)
	}
}
