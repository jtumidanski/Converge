package forgejo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jtumidanski/converge/internal/provider"
)

func testRepo(t *testing.T) provider.Repository {
	t.Helper()
	r, err := provider.NewRepositoryBuilder().
		SetProviderID("p1").SetFullName("atlas/server").SetName("server").SetNamespace("atlas").
		SetDefaultBranch("main").SetWebURL("https://forge.example/atlas/server").
		SetCloneURL("https://forge.example/atlas/server.git").Build()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const head7 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa7"

type pullsFake struct {
	url         string
	listQuery   url.Values
	commitQuery url.Values
}

func pullsServer(t *testing.T) *pullsFake {
	t.Helper()
	f := &pullsFake{}
	srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/atlas/server")
		switch p {
		case "/pulls":
			f.listQuery = r.URL.Query()
			// Older Gitea behaviour: base is ignored.
			if r.URL.Query().Get("page") == "2" {
				w.Write(fixture(t, "pulls_closed_p2.json"))
				return
			}
			w.Header().Set("Link", `<http://x/?page=2>; rel="next"`)
			w.Write(fixture(t, "pulls_closed_p1.json"))
		case "/pulls/7", "/pulls/8", "/pulls/9", "/pulls/10":
			w.Write(fixture(t, "pull_"+strings.TrimPrefix(p, "/pulls/")+".json"))
		case "/pulls/7/commits":
			f.commitQuery = r.URL.Query()
			if r.URL.Query().Get("page") == "2" {
				w.Write(fixture(t, "pull_7_commits_p2.json"))
				return
			}
			w.Header().Set("Link", `<http://x/?page=2>; rel="next"`)
			w.Write(fixture(t, "pull_7_commits_p1.json"))
		case "/pulls/12/commits":
			pg, _ := strconv.Atoi(r.URL.Query().Get("page"))
			n := 50
			if pg == 6 {
				n = 1
			}
			out := make([]map[string]any, 0, n)
			for i := 0; i < n; i++ {
				out = append(out, map[string]any{"sha": fmt.Sprintf("%040x", pg*100+i+1),
					"commit": map[string]any{"message": "m", "author": map[string]any{"date": "2026-08-02T09:00:00Z"}}})
			}
			if pg < 6 {
				w.Header().Set("Link", `<http://x/?page=next>; rel="next"`)
			}
			json.NewEncoder(w).Encode(out)
		case "/pulls/13/commits":
			w.Write([]byte(`[{"sha":"zzz","commit":{"message":"m","author":{"date":"2026-08-02T09:00:00Z"}}}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	f.url = srv.URL
	return f
}

func numbers(s provider.Slice[provider.ChangeRequest]) []int {
	out := []int{}
	for _, c := range s.Items {
		out = append(out, c.Number())
	}
	return out
}

func TestListMergedChangesFiltersAndSorts(t *testing.T) {
	f := pullsServer(t)
	c := newClient(f.url)
	got, err := c.ListMergedChanges(context.Background(), testRepo(t), "main", "", provider.Page{Number: 1, Size: 20})
	if err != nil {
		t.Fatal(err)
	}
	if n := numbers(got); !reflect.DeepEqual(n, []int{7, 8}) {
		t.Fatalf("numbers = %v, want [7 8]", n)
	}
	q := f.listQuery
	if q.Get("state") != "closed" || q.Get("base") != "main" || q.Get("sort") != "recentupdate" || q.Get("limit") != "50" {
		t.Fatalf("query = %v", q)
	}
}

func TestListMergedChangesNumberSearch(t *testing.T) {
	f := pullsServer(t)
	c := newClient(f.url)
	ctx := context.Background()
	for _, tc := range []struct {
		search string
		want   []int
	}{{"#7", []int{7}}, {"#9", []int{}}, {"#404", []int{}}} {
		got, err := c.ListMergedChanges(ctx, testRepo(t), "main", tc.search, provider.Page{Number: 1, Size: 20})
		if err != nil {
			t.Fatalf("%s: %v", tc.search, err)
		}
		if n := numbers(got); !reflect.DeepEqual(n, tc.want) {
			t.Fatalf("%s: numbers = %v, want %v", tc.search, n, tc.want)
		}
	}
}

func TestGetChangeMapping(t *testing.T) {
	c := newClient(pullsServer(t).url)
	ctx := context.Background()
	cr, err := c.GetChange(ctx, testRepo(t), 7)
	if err != nil {
		t.Fatal(err)
	}
	if cr.State() != provider.StateMerged || cr.MergeCommitSHA() != "2222222222222222222222222222222222222222" ||
		cr.HeadSHA() != head7 || cr.Author() != "alice" || cr.SourceBranch() != "feature-7" ||
		cr.TargetBranch() != "main" || cr.WebURL() != "https://forge.example/atlas/server/pulls/7" ||
		cr.Squashed() || cr.SquashCommitSHA() != "" || cr.Title() != "PR 7" {
		t.Fatalf("mapping: %+v", cr)
	}
	if !cr.MergedAt().Equal(time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)) ||
		!cr.CreatedAt().Equal(time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("times: %v %v", cr.MergedAt(), cr.CreatedAt())
	}
	for n, want := range map[int]provider.ChangeState{9: provider.StateClosed, 10: provider.StateOpen} {
		cr, err := c.GetChange(ctx, testRepo(t), n)
		if err != nil || cr.State() != want {
			t.Fatalf("#%d: %v %v", n, cr.State(), err)
		}
	}
	if _, err := c.GetChange(ctx, testRepo(t), 0); err == nil {
		t.Fatal("want error for invalid number")
	}
}

func TestGetChangeMergedWithoutMergeSHA(t *testing.T) {
	c := newClient(pullsServer(t).url)
	cr, err := c.GetChange(context.Background(), testRepo(t), 8)
	if err != nil {
		t.Fatal(err)
	}
	if cr.MergeCommitSHA() != "" {
		t.Fatalf("merge sha = %q", cr.MergeCommitSHA())
	}
	want := []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa8"}
	if got := cr.LandingCandidates(); !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

func TestGetChangeCommits(t *testing.T) {
	f := pullsServer(t)
	c := newClient(f.url)
	ctx := context.Background()
	got, err := c.GetChangeCommits(ctx, testRepo(t), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Message() != "first" || got[2].Message() != "third" {
		t.Fatalf("commits: %+v", got)
	}
	if f.commitQuery.Get("verification") != "false" || f.commitQuery.Get("files") != "false" {
		t.Fatalf("query = %v", f.commitQuery)
	}
	if _, err := c.GetChangeCommits(ctx, testRepo(t), 12); !errors.Is(err, provider.ErrTooManyCommits) {
		t.Fatalf("err = %v, want ErrTooManyCommits", err)
	}
	if _, err := c.GetChangeCommits(ctx, testRepo(t), 13); err == nil {
		t.Fatal("want error for bad sha")
	}
}

func errorStatusServer(t *testing.T, status int, retryAfter string) *Client {
	srv := authed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(status)
	}))
	return newClient(srv.URL)
}

func TestErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		status int
		retry  string
		want   error
		msg    string
	}{
		{401, "", provider.ErrAuth, ""},
		{403, "", provider.ErrAuth, ""},
		{404, "", provider.ErrNotFound, ""},
		{429, "30", provider.ErrUnavailable, "retry after 30"},
		{500, "", provider.ErrUnavailable, ""},
	} {
		_, err := errorStatusServer(t, tc.status, tc.retry).GetRepository(context.Background(), "atlas/server")
		if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.msg) {
			t.Fatalf("%d: err = %v, want %v containing %q", tc.status, err, tc.want, tc.msg)
		}
	}
}

// authedWith serves every request with status; the body echoes the token to
// prove error strings never include response bodies or credentials.
func authedWith(t *testing.T, token string, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(status)
		w.Write([]byte(token))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
