package forgejo

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/provider"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// authed wraps h so every request must carry the Forgejo auth headers and,
// for list calls, limit=50.
func authed(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token fj_test" || r.Header.Get("Accept") != "application/json" {
			w.WriteHeader(500)
			return
		}
		if q := r.URL.Query(); q.Has("limit") && q.Get("limit") != "50" {
			t.Errorf("limit = %q, want 50", q.Get("limit"))
			w.WriteHeader(500)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newClient(base string) *Client {
	return New("p1", "Forge", provider.KindForgejo, base, config.NewSecret("fj_test"), http.DefaultClient,
		func() time.Time { return time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC) })
}

func TestKindAndBaseURL(t *testing.T) {
	c := New("g", "Gitea", provider.KindGitea, "https://host/sub", config.NewSecret("x"), http.DefaultClient, nil)
	if c.Kind() != provider.KindGitea || c.BaseURL() != "https://host/sub" || c.ID() != "g" || c.DisplayName() != "Gitea" {
		t.Fatalf("got %v %q", c.Kind(), c.BaseURL())
	}
	if strings.Contains(c.BaseURL(), "/api/v1") {
		t.Fatal("BaseURL must not include /api/v1")
	}
}

func TestGetRepository(t *testing.T) {
	var calls atomic.Int32
	srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/v1/repos/atlas/server":
			w.Write(fixture(t, "repo.json"))
		default:
			w.WriteHeader(404)
		}
	}))
	c := newClient(srv.URL)
	r, err := c.GetRepository(context.Background(), "atlas/server")
	if err != nil {
		t.Fatal(err)
	}
	if r.FullName() != "atlas/server" || r.Name() != "server" || r.Namespace() != "atlas" ||
		r.DefaultBranch() != "main" || r.WebURL() != "https://forge.example/atlas/server" ||
		r.CloneURL() != "https://forge.example/atlas/server.git" || r.ProviderID() != "p1" {
		t.Fatalf("mapping: %+v", r)
	}
	if _, err := c.GetRepository(context.Background(), "atlas/missing"); !errors.Is(err, provider.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	before := calls.Load()
	if _, err := c.GetRepository(context.Background(), "../etc"); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != before {
		t.Fatal("invalid name made a request")
	}
}

func TestSubPathBaseURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/forgejo/api/v1/repos/atlas/server", func(w http.ResponseWriter, r *http.Request) {
		w.Write(fixture(t, "repo.json"))
	})
	srv := authed(t, mux)
	if _, err := newClient(srv.URL+"/forgejo").GetRepository(context.Background(), "atlas/server"); err != nil {
		t.Fatal(err)
	}
}

func TestUpstreamHasNext(t *testing.T) {
	link := http.Header{"Link": {`<http://x?page=2>; rel="next"`}}
	if !upstreamHasNext(link, 1) {
		t.Fatal("Link next must win over short page")
	}
	onlyPrev := http.Header{"Link": {`<http://x?page=1>; rel="prev"`}}
	if upstreamHasNext(onlyPrev, upstreamLimit) {
		t.Fatal("Link present without next must be false even for a full page")
	}
	if !upstreamHasNext(http.Header{}, upstreamLimit) || upstreamHasNext(http.Header{}, upstreamLimit-1) {
		t.Fatal("fallback must be n == upstreamLimit")
	}
}
