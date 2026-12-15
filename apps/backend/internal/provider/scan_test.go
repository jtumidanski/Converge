package provider

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func scanTestRepo(t *testing.T) Repository {
	t.Helper()
	repo, err := NewRepositoryBuilder().
		SetProviderID("p").
		SetFullName("atlas/race").
		SetCloneURL("https://example.com/atlas/race.git").
		Build()
	if err != nil {
		t.Fatalf("repo setup: %v", err)
	}
	return repo
}

func scanTestChange(t *testing.T, repo Repository, number int, mergedAt time.Time) ChangeRequest {
	t.Helper()
	cr, err := NewChangeRequestBuilder().
		SetProviderID("p").
		SetRepository(repo).
		SetNumber(number).
		SetTitle(fmt.Sprintf("pr %d", number)).
		SetTargetBranch("main").
		SetState(StateMerged).
		SetMergedAt(mergedAt).
		Build()
	if err != nil {
		t.Fatalf("change setup: %v", err)
	}
	return cr
}

func emptyFetch(context.Context, Repository, string, int) ([]ChangeRequest, bool, error) {
	return nil, false, nil
}

func noGet(context.Context, Repository, int) (ChangeRequest, error) {
	return ChangeRequest{}, ErrNotFound
}

// The scan cache is keyed on the caller-supplied ?target= branch, so a client
// that varies it must not be able to grow the map without limit.
func TestScanCacheEvictsOldestWhenFull(t *testing.T) {
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	s := NewMergedScanner(emptyFetch, noGet, func() time.Time { return now })
	repo := scanTestRepo(t)

	for i := 0; i < MaxScanCacheEntries*3; i++ {
		if _, err := s.List(context.Background(), repo, fmt.Sprintf("feature/b%d", i), "", Page{Number: 1, Size: 30}); err != nil {
			t.Fatalf("target %d: %v", i, err)
		}
	}
	s.mu.Lock()
	n := len(s.scans)
	s.mu.Unlock()
	if n != MaxScanCacheEntries {
		t.Errorf("scan cache holds %d entries, want it bounded at %d", n, MaxScanCacheEntries)
	}
}

// Entries past their TTL are dropped rather than counted against the cap.
func TestScanCacheDropsExpiredEntries(t *testing.T) {
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	s := NewMergedScanner(emptyFetch, noGet, func() time.Time { return now })
	repo := scanTestRepo(t)

	for i := 0; i < 10; i++ {
		if _, err := s.List(context.Background(), repo, fmt.Sprintf("feature/b%d", i), "", Page{Number: 1, Size: 30}); err != nil {
			t.Fatalf("target %d: %v", i, err)
		}
		now = now.Add(2 * ScanCacheTTL)
	}
	s.mu.Lock()
	n := len(s.scans)
	s.mu.Unlock()
	if n != 1 {
		t.Errorf("scan cache holds %d expired entries, want only the newest", n)
	}
}

func TestMergedScannerSortsAndPaginates(t *testing.T) {
	repo := scanTestRepo(t)
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	pages := map[int][]ChangeRequest{
		1: {scanTestChange(t, repo, 1, base.Add(1*time.Hour)), scanTestChange(t, repo, 2, base.Add(3*time.Hour))},
		2: {scanTestChange(t, repo, 3, base.Add(2*time.Hour))},
	}
	calls := 0
	fetch := func(_ context.Context, _ Repository, _ string, up int) ([]ChangeRequest, bool, error) {
		calls++
		return pages[up], up < 2, nil
	}
	s := NewMergedScanner(fetch, noGet, func() time.Time { return base })

	first, err := s.List(context.Background(), repo, "main", "", Page{Number: 1, Size: 2})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(first.Items) != 2 || first.Items[0].Number() != 2 || first.Items[1].Number() != 3 || !first.HasNext {
		t.Errorf("page 1 = %v HasNext=%v, want #2,#3 HasNext=true", numbers(first.Items), first.HasNext)
	}
	second, err := s.List(context.Background(), repo, "main", "", Page{Number: 2, Size: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].Number() != 1 || second.HasNext {
		t.Errorf("page 2 = %v HasNext=%v, want #1 HasNext=false", numbers(second.Items), second.HasNext)
	}
	if calls != 2 {
		t.Errorf("fetch called %d times, want 2 (second page served from cache)", calls)
	}
}

func TestMergedScannerStopsAtMaxPages(t *testing.T) {
	repo := scanTestRepo(t)
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	fetch := func(_ context.Context, _ Repository, _ string, up int) ([]ChangeRequest, bool, error) {
		calls++
		return []ChangeRequest{scanTestChange(t, repo, up, now)}, true, nil
	}
	s := NewMergedScanner(fetch, noGet, func() time.Time { return now })

	got, err := s.List(context.Background(), repo, "main", "pr", Page{Number: 1, Size: 30})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if calls != MaxScanPages {
		t.Errorf("fetch called %d times, want %d", calls, MaxScanPages)
	}
	if got.HasNext {
		t.Errorf("HasNext = true, want false once the scan cap is hit")
	}
}

func numbers(items []ChangeRequest) []int {
	out := make([]int, len(items))
	for i, c := range items {
		out[i] = c.Number()
	}
	return out
}
