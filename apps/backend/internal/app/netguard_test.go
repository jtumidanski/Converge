package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jtumidanski/converge/internal/auth"
	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/netguard"
)

func loopbackServer(t *testing.T) (*httptest.Server, *atomic.Int32, string) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return srv, &hits, u.Host
}

// TestProviderHTTPClientGuardsOnlyHostedMode proves the shared provider
// client refuses a loopback destination in hosted mode, serves it once the
// host is allowlisted, and is untouched in standalone mode.
func TestProviderHTTPClientGuardsOnlyHostedMode(t *testing.T) {
	srv, hits, hostport := loopbackServer(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		name    string
		cfg     config.Config
		blocked bool
	}{
		{"hosted, no allowlist", config.Config{Mode: config.ModeHosted, ProviderTimeout: 5 * time.Second}, true},
		{"hosted, allowlisted host:port", config.Config{Mode: config.ModeHosted, ProviderTimeout: 5 * time.Second, ProviderAllowedHosts: []string{hostport}}, false},
		{"standalone", config.Config{Mode: config.ModeStandalone, ProviderTimeout: 5 * time.Second}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := hits.Load()
			client := providerHTTPClient(tc.cfg, log)
			resp, err := client.Get(srv.URL)
			if err == nil {
				_ = resp.Body.Close()
			}
			if tc.blocked {
				if !errors.Is(err, netguard.ErrBlocked) {
					t.Fatalf("Get = %v, want ErrBlocked", err)
				}
				if hits.Load() != before {
					t.Fatal("the blocked request reached the server")
				}
				return
			}
			if err != nil {
				t.Fatalf("Get = %v, want a response", err)
			}
			if hits.Load() != before+1 {
				t.Fatal("the allowed request did not reach the server")
			}
		})
	}
}

func hostedEnv(t *testing.T, extra ...string) []string {
	root := t.TempDir()
	return append([]string{
		"WORKSPACE_ROOT=" + filepath.Join(root, "ws"),
		"REPOSITORY_CACHE_ROOT=" + filepath.Join(root, "cache"),
		"LOG_LEVEL=error",
		"CONVERGE_MODE=hosted",
		"CONVERGE_SECRET_KEY=" + secretKey(t),
		"CONVERGE_DATABASE_PATH=" + filepath.Join(root, "hosted.db"),
	}, extra...)
}

// TestHostedWiresTheProviderHostGuard drives the real hosted App: registering
// a loopback base URL is refused with no allowlist entry and no request is
// made; with the host allowlisted the credential verifier's request reaches
// the server through the guarded client (which answers 401).
func TestHostedWiresTheProviderHostGuard(t *testing.T) {
	srv, hits, hostport := loopbackServer(t)
	ctx := context.Background()

	create := func(t *testing.T, env []string) error {
		t.Helper()
		a, err := New(ctx, env)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = a.Close() }()
		user, _, err := a.Auth.Register(ctx, auth.Credentials{Username: "lena", Password: "correcthorse"}, "10.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Auth.CreateProvider(ctx, user.ID(), auth.ProviderInput{
			Slug: "lan", Kind: config.KindForgejo, BaseURL: srv.URL, Token: "tok_secret1", Validate: true,
		})
		return err
	}

	t.Run("not allowlisted", func(t *testing.T) {
		before := hits.Load()
		err := create(t, hostedEnv(t))
		if !errors.Is(err, auth.ErrInvalidInput) {
			t.Fatalf("CreateProvider = %v, want auth.ErrInvalidInput", err)
		}
		if hits.Load() != before {
			t.Fatal("a request reached the loopback server")
		}
	})
	t.Run("allowlisted", func(t *testing.T) {
		before := hits.Load()
		err := create(t, hostedEnv(t, "CONVERGE_PROVIDER_ALLOWED_HOSTS="+hostport))
		var authErr *auth.Error
		if !errors.As(err, &authErr) || authErr.Code != auth.CodeProviderUnauthorized {
			t.Fatalf("CreateProvider = %v, want PROVIDER_UNAUTHORIZED from the server's 401", err)
		}
		if hits.Load() == before {
			t.Fatal("the allowlisted request never reached the server")
		}
	})
}
