package forgejo

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/jtumidanski/converge/internal/gitx"
	"github.com/jtumidanski/converge/internal/provider"
)

// window serves a Converge page of any size (up to provider.MaxPageSize) from
// an upstream that clamps every response to upstreamLimit items. fetch
// returns one upstream page (1-based) and whether more pages exist. It fetches
// one item beyond the requested page to learn HasNext.
func window[T any](
	ctx context.Context,
	page provider.Page,
	fetch func(ctx context.Context, upstreamPage int) ([]T, bool, error),
) (provider.Slice[T], error) {
	page = page.Normalize()
	offset := (page.Number - 1) * page.Size
	skip := offset % upstreamLimit
	collected := make([]T, 0, page.Size+1)
	for up := offset/upstreamLimit + 1; len(collected) < page.Size+1; up++ {
		items, hasNext, err := fetch(ctx, up)
		if err != nil {
			return provider.Slice[T]{}, err
		}
		empty := len(items) == 0
		if skip > 0 {
			if skip > len(items) {
				skip = len(items)
			}
			items = items[skip:]
			skip = 0
		}
		collected = append(collected, items...)
		// An empty page ends the walk even if the upstream still advertises
		// a next page; otherwise a misbehaving upstream loops forever.
		if !hasNext || empty {
			break
		}
	}
	more := len(collected) > page.Size
	if more {
		collected = collected[:page.Size]
	}
	return provider.Slice[T]{Items: collected, HasNext: more}, nil
}

func pageQuery(upstream int, extra url.Values) url.Values {
	q := url.Values{"limit": {strconv.Itoa(upstreamLimit)}, "page": {strconv.Itoa(upstream)}}
	for k, v := range extra {
		q[k] = v
	}
	return q
}

// ListRepositories lists the caller's repositories, optionally filtered by a
// case-insensitive substring of the full name.
func (c *Client) ListRepositories(ctx context.Context, search string, page provider.Page) (provider.Slice[provider.Repository], error) {
	fetch := func(ctx context.Context, upstream int) ([]provider.Repository, bool, error) {
		var raw []repoJSON
		h, err := c.get(ctx, "/user/repos", pageQuery(upstream, url.Values{"order_by": {"name"}}), &raw)
		if err != nil {
			return nil, false, err
		}
		items := make([]provider.Repository, 0, len(raw))
		for _, r := range raw {
			repo, err := r.toModel(c.id)
			if err != nil {
				return nil, false, err
			}
			items = append(items, repo)
		}
		return items, upstreamHasNext(h, len(raw)), nil
	}
	if search == "" {
		return window(ctx, page, fetch)
	}
	needle := strings.ToLower(search)
	return provider.FilterWalk(ctx, page, maxSearchPages, fetch,
		func(r provider.Repository) bool { return strings.Contains(strings.ToLower(r.FullName()), needle) })
}

// ListBranches lists repo's branches, filtering client-side when searching.
func (c *Client) ListBranches(ctx context.Context, repo provider.Repository, search string, page provider.Page) (provider.Slice[provider.Branch], error) {
	if err := gitx.ValidateRepoFullName(repo.FullName()); err != nil {
		return provider.Slice[provider.Branch]{}, err
	}
	path := "/repos/" + repo.FullName() + "/branches"
	fetch := func(ctx context.Context, upstream int) ([]provider.Branch, bool, error) {
		var raw []branchJSON
		h, err := c.get(ctx, path, pageQuery(upstream, nil), &raw)
		if err != nil {
			return nil, false, err
		}
		items := make([]provider.Branch, 0, len(raw))
		for _, b := range raw {
			br, err := b.toModel(repo.DefaultBranch())
			if err != nil {
				return nil, false, err
			}
			items = append(items, br)
		}
		return items, upstreamHasNext(h, len(raw)), nil
	}
	if search == "" {
		return window(ctx, page, fetch)
	}
	needle := strings.ToLower(search)
	return provider.FilterWalk(ctx, page, maxSearchPages, fetch,
		func(b provider.Branch) bool { return strings.Contains(strings.ToLower(b.Name()), needle) })
}

// GetRepository fetches a single repository by "owner/name".
func (c *Client) GetRepository(ctx context.Context, fullName string) (provider.Repository, error) {
	if err := gitx.ValidateRepoFullName(fullName); err != nil {
		return provider.Repository{}, err
	}
	var raw repoJSON
	if _, err := c.get(ctx, "/repos/"+fullName, nil, &raw); err != nil {
		return provider.Repository{}, err
	}
	return raw.toModel(c.id)
}

// fetchMergedPage fetches one page of the closed-PR listing and keeps only
// merged PRs whose base is target. The base filter is re-applied client-side
// because older Gitea versions ignore the base query parameter.
func (c *Client) fetchMergedPage(ctx context.Context, repo provider.Repository, target string, upstreamPage int) ([]provider.ChangeRequest, bool, error) {
	q := pageQuery(upstreamPage, url.Values{
		"state": {"closed"},
		"base":  {target},
		"sort":  {"recentupdate"},
	})
	var raw []pullJSON
	h, err := c.get(ctx, "/repos/"+repo.FullName()+"/pulls", q, &raw)
	if err != nil {
		return nil, false, err
	}
	var out []provider.ChangeRequest
	for _, p := range raw {
		if !p.Merged || p.Base.Ref != target {
			continue
		}
		cr, err := p.toModel(c.id, repo)
		if err != nil {
			return nil, false, err
		}
		out = append(out, cr)
	}
	return out, upstreamHasNext(h, len(raw)) && len(raw) > 0, nil
}

// ListMergedChanges lists merged pull requests targeting target, optionally
// filtered by a title/author substring or a "#123"/"123" number search.
func (c *Client) ListMergedChanges(ctx context.Context, repo provider.Repository, target, search string, page provider.Page) (provider.Slice[provider.ChangeRequest], error) {
	return c.scanner.List(ctx, repo, target, search, page)
}
