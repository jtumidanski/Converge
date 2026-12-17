package auth_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/jtumidanski/converge/internal/auth"
	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/netguard"
)

// fakeDNS answers LookupNetIP from a fixed table, so the registration-time
// check runs with no real DNS. A name absent from the table fails lookup.
type fakeDNS map[string][]string

func (f fakeDNS) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	raw, ok := f[host]
	if !ok {
		return nil, errors.New("no such host")
	}
	out := make([]netip.Addr, 0, len(raw))
	for _, s := range raw {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

var testDNS = fakeDNS{
	"forge.internal":  {"10.20.30.40"},
	"forge.allowed":   {"192.168.5.5"},
	"forge.public":    {"93.184.216.34"},
	"forge.mixed":     {"10.20.30.40", "93.184.216.34"},
	"forge.metadata":  {"169.254.169.254"},
	"forge.cgnat":     {"100.100.1.1"},
	"forge.v6private": {"fd00::5"},
}

// newGuardedService is newService with a HostGuard wired as internal/app
// wires it in hosted mode, plus a counting verifier so a test can prove the
// check runs before any request leaves the server.
func newGuardedService(t *testing.T, allow ...string) (*serviceFixture, *controllableVerifier) {
	t.Helper()
	store := newStore(t)
	sealer, err := auth.NewSealer(config.NewSecret(key32))
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	cl := newClock()
	resolver := auth.NewProviderResolver(store, sealer, http.DefaultClient, cl.now)
	purger := &stubPurger{}
	rec := &logRecorder{}
	verifier := &controllableVerifier{}
	svc := auth.NewService(auth.ServiceDeps{
		Store:      store,
		Sealer:     sealer,
		Throttle:   auth.NewThrottle(store, cl.now),
		Resolver:   resolver,
		Verifier:   verifier,
		HostGuard:  netguard.NewHostGuard(netguard.NewAllowlist(allow), testDNS),
		Purger:     purger,
		Usage:      stubUsage{},
		Log:        slog.New(rec),
		Now:        cl.now,
		SessionTTL: serviceSessionTTL,
		IdleTTL:    serviceIdleTTL,
	})
	return &serviceFixture{svc: svc, store: store, clock: cl, sealer: sealer, resolver: resolver, purger: purger, log: rec}, verifier
}

func assertBlockedBaseURL(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, auth.ErrInvalidInput) {
		t.Fatalf("err = %v, want one wrapping auth.ErrInvalidInput", err)
	}
	if !strings.Contains(err.Error(), "private or internal address; ask the operator to allow this host") {
		t.Fatalf("err = %q, want the allowlist guidance message", err)
	}
	for _, ip := range []string{"10.20.30.40", "169.254", "100.100", "fd00"} {
		if strings.Contains(err.Error(), ip) {
			t.Fatalf("err = %q leaks a resolved address", err)
		}
	}
}

func TestCreateProviderRejectsAnInternalBaseURL(t *testing.T) {
	t.Parallel()
	for _, base := range []string{
		"https://forge.internal",
		"https://forge.metadata",
		"https://forge.cgnat",
		"https://forge.v6private",
		"http://127.0.0.1:3000",
		"http://[::ffff:10.0.0.1]",
		"https://169.254.169.254",
	} {
		t.Run(base, func(t *testing.T) {
			t.Parallel()
			f, verifier := newGuardedService(t)
			ctx := context.Background()
			user, _, err := f.svc.Register(ctx, auth.Credentials{Username: "nadia", Password: "correcthorse"}, "10.1.0.9")
			if err != nil {
				t.Fatalf("Register: %v", err)
			}
			_, err = f.svc.CreateProvider(ctx, user.ID(), auth.ProviderInput{
				Slug: "lan", Kind: config.KindForgejo, BaseURL: base, Token: "tok_secret1", Validate: true,
			})
			assertBlockedBaseURL(t, err)
			if verifier.callCount() != 0 {
				t.Fatal("the verifier ran: a request left the server before the host check")
			}
			rows, err := f.svc.ListProviders(ctx, user.ID())
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 0 {
				t.Fatalf("a blocked base url was stored: %d rows", len(rows))
			}
		})
	}
}

func TestCreateProviderAcceptsPublicMixedAllowlistedAndUnresolvedHosts(t *testing.T) {
	t.Parallel()
	f, _ := newGuardedService(t, "forge.allowed", "127.0.0.1:3000")
	ctx := context.Background()
	user, _, err := f.svc.Register(ctx, auth.Credentials{Username: "omar", Password: "correcthorse"}, "10.1.0.9")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	for i, base := range []string{
		"https://forge.public",
		"https://forge.mixed",
		"https://FORGE.allowed",
		"http://127.0.0.1:3000",
		"https://forge.unknown", // lookup fails: accepted, connect-time guard applies
	} {
		slug := []string{"a", "b", "c", "d", "e"}[i]
		if _, err := f.svc.CreateProvider(ctx, user.ID(), auth.ProviderInput{
			Slug: slug, Kind: config.KindForgejo, BaseURL: base, Token: "tok_secret1",
		}); err != nil {
			t.Fatalf("CreateProvider(%s) = %v, want success", base, err)
		}
	}
	if !f.log.hasLevel(slog.LevelWarn) {
		t.Fatal("an unresolvable base url host was accepted without a WARN")
	}
}

func TestUpdateProviderRejectsAnInternalBaseURL(t *testing.T) {
	t.Parallel()
	f, _ := newGuardedService(t)
	ctx := context.Background()
	user, _, err := f.svc.Register(ctx, auth.Credentials{Username: "pia", Password: "correcthorse"}, "10.1.0.9")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	p, err := f.svc.CreateProvider(ctx, user.ID(), auth.ProviderInput{
		Slug: "work", Kind: config.KindForgejo, BaseURL: "https://forge.public", Token: "tok_secret1",
	})
	if err != nil {
		t.Fatalf("CreateProvider: %v", err)
	}
	_, err = f.svc.UpdateProvider(ctx, user.ID(), p.ID(), auth.ProviderPatch{BaseURL: ptr("https://forge.internal")})
	assertBlockedBaseURL(t, err)
	stored, err := f.svc.Provider(ctx, user.ID(), p.ID())
	if err != nil {
		t.Fatal(err)
	}
	if stored.BaseURL() != "https://forge.public" {
		t.Fatalf("stored base url = %q, want it unchanged", stored.BaseURL())
	}
	// A patch that does not touch the base URL is not re-vetted.
	if _, err := f.svc.UpdateProvider(ctx, user.ID(), p.ID(), auth.ProviderPatch{DisplayName: ptr("Work")}); err != nil {
		t.Fatalf("UpdateProvider(display name) = %v", err)
	}
}
