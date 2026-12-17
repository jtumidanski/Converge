package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jtumidanski/converge/internal/provider"
)

// reposServer serves the 120-repo fixture over 50-item pages with Link headers.
func reposServer(t *testing.T, link bool, calls *atomic.Int32, lastQuery *atomic.Value) http.Handler {
	files := []string{"repos_p1.json", "repos_p2.json", "repos_p3.json"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if lastQuery != nil {
			lastQuery.Store(r.URL.RawQuery)
		}
		if r.URL.Path != "/api/v1/user/repos" {
			w.WriteHeader(404)
			return
		}
		if r.URL.Query().Get("limit") != "50" {
			t.Errorf("limit = %q", r.URL.Query().Get("limit"))
		}
		p, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if p < 1 || p > 3 {
			w.Write([]byte("[]"))
			return
		}
		if link && p < 3 {
			w.Header().Set("Link", fmt.Sprintf(`<http://x/api/v1/user/repos?page=%d>; rel="next"`, p+1))
		}
		w.Write(fixture(t, files[p-1]))
	})
}

func names(items []provider.Repository) (first, last string) {
	return items[0].Name(), items[len(items)-1].Name()
}

func TestListRepositoriesWindowAcrossClampedPages(t *testing.T) {
	var calls atomic.Int32
	var q atomic.Value
	srv := authed(t, reposServer(t, true, &calls, &q))
	c := newClient(srv.URL)
	ctx := context.Background()

	cases := []struct {
		page        provider.Page
		n           int
		first, last string
		hasNext     bool
	}{
		{provider.Page{Number: 1, Size: 100}, 100, "repo001", "repo100", true},
		{provider.Page{Number: 2, Size: 100}, 20, "repo101", "repo120", false},
		{provider.Page{Number: 2, Size: 30}, 30, "repo031", "repo060", true},
	}
	for _, tc := range cases {
		got, err := c.ListRepositories(ctx, "", tc.page)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != tc.n || got.HasNext != tc.hasNext {
			t.Fatalf("%+v: len=%d hasNext=%v", tc.page, len(got.Items), got.HasNext)
		}
		if f, l := names(got.Items); f != tc.first || l != tc.last {
			t.Fatalf("%+v: %s..%s, want %s..%s", tc.page, f, l, tc.first, tc.last)
		}
	}
	if !strings.Contains(q.Load().(string), "order_by=name") {
		t.Fatalf("query %q lacks order_by=name", q.Load())
	}
}

func TestListRepositoriesHasNextSignals(t *testing.T) {
	t.Run("link followed", func(t *testing.T) {
		var calls atomic.Int32
		c := newClient(authed(t, reposServer(t, true, &calls, nil)).URL)
		got, err := c.ListRepositories(context.Background(), "", provider.Page{Number: 1, Size: 100})
		if err != nil || len(got.Items) != 100 || !got.HasNext {
			t.Fatalf("%v %d %v", err, len(got.Items), got.HasNext)
		}
		if calls.Load() != 3 { // pages 1,2 for 100 items, page 3 for the +1 probe
			t.Fatalf("calls = %d", calls.Load())
		}
	})
	t.Run("no link, full page then empty", func(t *testing.T) {
		var calls atomic.Int32
		srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Query().Get("page") == "1" {
				w.Write(fixture(t, "repos_p1.json"))
				return
			}
			w.Write([]byte("[]"))
		}))
		got, err := newClient(srv.URL).ListRepositories(context.Background(), "", provider.Page{Number: 1, Size: 100})
		if err != nil || len(got.Items) != 50 || got.HasNext {
			t.Fatalf("%v %d %v", err, len(got.Items), got.HasNext)
		}
		if calls.Load() != 2 {
			t.Fatalf("calls = %d, want 2", calls.Load())
		}
	})
	t.Run("no link, short page", func(t *testing.T) {
		var calls atomic.Int32
		srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Write(fixture(t, "repos_p3.json"))
		}))
		got, err := newClient(srv.URL).ListRepositories(context.Background(), "", provider.Page{Number: 1, Size: 100})
		if err != nil || len(got.Items) != 20 || got.HasNext || calls.Load() != 1 {
			t.Fatalf("%v %d %v calls=%d", err, len(got.Items), got.HasNext, calls.Load())
		}
	})
}

func TestListRepositoriesSearch(t *testing.T) {
	var calls atomic.Int32
	srv := authed(t, reposServer(t, true, &calls, nil))
	got, err := newClient(srv.URL).ListRepositories(context.Background(), "ATLAS/repo01", provider.Page{Number: 1, Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	// repo010..repo019 match "atlas/repo01".
	if len(got.Items) != 10 || got.HasNext {
		t.Fatalf("len=%d hasNext=%v", len(got.Items), got.HasNext)
	}
	for _, r := range got.Items {
		if !strings.HasPrefix(r.FullName(), "atlas/repo01") {
			t.Fatalf("unexpected %s", r.FullName())
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3 (full walk)", calls.Load())
	}
}

func TestListBranchesDefaultFlagAndSearch(t *testing.T) {
	bad := false
	srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/atlas/server/branches" {
			w.WriteHeader(404)
			return
		}
		if bad {
			w.Write([]byte(`[{"name":"main","commit":{"id":"not-a-sha"}}]`))
			return
		}
		w.Write(fixture(t, "branches.json"))
	}))
	c := newClient(srv.URL)
	ctx := context.Background()
	repo, err := provider.NewRepositoryBuilder().SetProviderID("p1").SetFullName("atlas/server").SetName("server").
		SetNamespace("atlas").SetDefaultBranch("main").SetWebURL("https://forge.example/atlas/server").
		SetCloneURL("https://forge.example/atlas/server.git").Build()
	if err != nil {
		t.Fatal(err)
	}
	all, err := c.ListBranches(ctx, repo, "", provider.Page{Number: 1, Size: 30})
	if err != nil || len(all.Items) != 4 || all.HasNext {
		t.Fatalf("%v %d", err, len(all.Items))
	}
	for _, b := range all.Items {
		if b.IsDefault() != (b.Name() == "main") {
			t.Fatalf("default flag wrong for %s", b.Name())
		}
	}
	feat, err := c.ListBranches(ctx, repo, "FEAT", provider.Page{Number: 1, Size: 30})
	if err != nil || len(feat.Items) != 2 {
		t.Fatalf("%v %d", err, len(feat.Items))
	}
	bad = true
	if _, err := c.ListBranches(ctx, repo, "", provider.Page{Number: 1, Size: 30}); err == nil {
		t.Fatal("want error for invalid commit id")
	}
}

// An upstream that keeps advertising rel="next" on an empty page must not
// make window loop forever.
func TestWindowStopsOnEmptyPageDespiteNext(t *testing.T) {
	var calls atomic.Int32
	srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 20 {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Link", `<http://x/api/v1/user/repos?page=9>; rel="next"`)
		w.Write([]byte("[]"))
	}))
	c := newClient(srv.URL)
	got, err := c.ListRepositories(context.Background(), "", provider.Page{Number: 1, Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 0 || got.HasNext {
		t.Fatalf("len=%d hasNext=%v, want empty and no next", len(got.Items), got.HasNext)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("upstream calls = %d, want 1", n)
	}
}
