package provider

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jtumidanski/converge/internal/gitx"
)

const (
	// MaxScanPages bounds how many upstream pages a scan will fetch while
	// building the merged-change cache for one (repo, target) pair.
	MaxScanPages = 10
	// ScanCacheTTL is how long a scanned page set is reused before refetching.
	ScanCacheTTL = 60 * time.Second
	// MaxScanCacheEntries bounds how many (repo, target) page sets are kept.
	// The cache key includes the caller-supplied ?target= branch, so without a
	// cap a client could grow it without limit by varying that parameter.
	MaxScanCacheEntries = 64
)

// MergedFetch returns the already-filtered merged changes (merged and
// TargetBranch()==target) from one upstream page, and whether another
// upstream page exists. It must return hasNext=false when the upstream
// page itself was empty.
type MergedFetch func(ctx context.Context, repo Repository, target string, upstreamPage int) ([]ChangeRequest, bool, error)

// ChangeGetter loads one change by number.
type ChangeGetter func(ctx context.Context, repo Repository, number int) (ChangeRequest, error)

// MergedScanner lists merged changes for a target branch by scanning upstream
// pages into a bounded, TTL-limited cache.
type MergedScanner struct {
	fetch MergedFetch
	get   ChangeGetter
	now   func() time.Time

	maxPages   int
	ttl        time.Duration
	maxEntries int

	mu    sync.Mutex
	scans map[string]*scanEntry
}

// NewMergedScanner builds a scanner. A nil now defaults to time.Now.
func NewMergedScanner(fetch MergedFetch, get ChangeGetter, now func() time.Time) *MergedScanner {
	if now == nil {
		now = time.Now
	}
	return &MergedScanner{
		fetch:      fetch,
		get:        get,
		now:        now,
		maxPages:   MaxScanPages,
		ttl:        ScanCacheTTL,
		maxEntries: MaxScanCacheEntries,
		scans:      map[string]*scanEntry{},
	}
}

// scanEntry caches merged changes collected from the upstream listing.
type scanEntry struct {
	items     []ChangeRequest
	nextPage  int // 0 when the provider has no more pages
	capped    bool
	fetchedAt time.Time
}

func scanKey(repo Repository, target string) string {
	return repo.FullName() + "\x00" + target
}

// scanSnapshot is a point-in-time copy of a scanEntry's fields, safe to read
// without holding s.mu. ensureScanned must never return the live *scanEntry:
// the cache is keyed by (repo, target) and a concurrent call for the same key
// can keep mutating entry.items/nextPage/capped after the lock is released.
type scanSnapshot struct {
	items    []ChangeRequest
	nextPage int
	capped   bool
}

// makeScanRoomLocked bounds s.scans to maxEntries before a new entry for key
// is stored. The cache key embeds the caller-supplied target branch, so an
// unbounded map is remotely growable. Expired entries go first; if that is
// not enough, the oldest live entry is evicted. Ties on fetchedAt are broken
// by key so eviction never depends on Go's map iteration order.
// s.mu must be held.
func (s *MergedScanner) makeScanRoomLocked(key string) {
	if _, exists := s.scans[key]; exists {
		return // replacing an expired entry in place; the map does not grow
	}
	now := s.now()
	for k, e := range s.scans {
		if now.Sub(e.fetchedAt) > s.ttl {
			delete(s.scans, k)
		}
	}
	for len(s.scans) >= s.maxEntries {
		oldestKey := ""
		var oldestAt time.Time
		for k, e := range s.scans {
			if oldestKey == "" || e.fetchedAt.Before(oldestAt) || (e.fetchedAt.Equal(oldestAt) && k < oldestKey) {
				oldestKey, oldestAt = k, e.fetchedAt
			}
		}
		delete(s.scans, oldestKey)
	}
}

// ensureScanned returns a snapshot of merged changes for (repo, target),
// fetching upstream pages until at least `need` items are collected, the
// provider runs out, or maxPages is hit. need < 0 means "scan until exhausted
// or capped".
func (s *MergedScanner) ensureScanned(ctx context.Context, repo Repository, target string, need int) (scanSnapshot, error) {
	key := scanKey(repo, target)
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.scans[key]
	if entry == nil || s.now().Sub(entry.fetchedAt) > s.ttl {
		s.makeScanRoomLocked(key)
		entry = &scanEntry{nextPage: 1, fetchedAt: s.now()}
		s.scans[key] = entry
	}
	for entry.nextPage != 0 && (need < 0 || len(entry.items) < need) {
		if entry.nextPage > s.maxPages {
			entry.capped = true
			break
		}
		got, hasNext, err := s.fetch(ctx, repo, target, entry.nextPage)
		if err != nil {
			return scanSnapshot{}, err
		}
		entry.items = append(entry.items, got...)
		if hasNext {
			entry.nextPage++
		} else {
			entry.nextPage = 0
		}
	}
	items := make([]ChangeRequest, len(entry.items))
	copy(items, entry.items)
	return scanSnapshot{items: items, nextPage: entry.nextPage, capped: entry.capped}, nil
}

// List lists merged changes targeting target, optionally filtered by a
// title/author substring or a "#123"/"123" number search.
func (s *MergedScanner) List(ctx context.Context, repo Repository, target, search string, page Page) (Slice[ChangeRequest], error) {
	page = page.Normalize()
	if err := gitx.ValidateBranchSyntax(target); err != nil {
		return Slice[ChangeRequest]{}, err
	}
	empty := Slice[ChangeRequest]{Items: []ChangeRequest{}}
	if n, ok := ParseSearchNumber(search); ok {
		cr, err := s.get(ctx, repo, n)
		if errors.Is(err, ErrNotFound) {
			return empty, nil
		}
		if err != nil {
			return empty, err
		}
		if cr.State() != StateMerged || cr.TargetBranch() != target {
			return empty, nil
		}
		return Slice[ChangeRequest]{Items: []ChangeRequest{cr}}, nil
	}
	need := page.Number*page.Size + 1
	if search != "" {
		need = -1 // filtering shrinks the set; scan to the cap
	}
	entry, err := s.ensureScanned(ctx, repo, target, need)
	if err != nil {
		return empty, err
	}
	filtered := filterChanges(entry.items, search)
	sort.SliceStable(filtered, func(i, j int) bool {
		if !filtered[i].MergedAt().Equal(filtered[j].MergedAt()) {
			return filtered[i].MergedAt().After(filtered[j].MergedAt())
		}
		return filtered[i].Number() > filtered[j].Number()
	})
	start := (page.Number - 1) * page.Size
	if start >= len(filtered) {
		return Slice[ChangeRequest]{Items: []ChangeRequest{}, HasNext: false}, nil
	}
	end := start + page.Size
	if end > len(filtered) {
		end = len(filtered)
	}
	hasNext := end < len(filtered) || (entry.nextPage != 0 && !entry.capped)
	return Slice[ChangeRequest]{Items: filtered[start:end], HasNext: hasNext}, nil
}

func filterChanges(items []ChangeRequest, search string) []ChangeRequest {
	out := make([]ChangeRequest, 0, len(items))
	q := strings.ToLower(strings.TrimSpace(search))
	for _, cr := range items {
		if q == "" || strings.Contains(strings.ToLower(cr.Title()), q) || strings.Contains(strings.ToLower(cr.Author()), q) {
			out = append(out, cr)
		}
	}
	return out
}
