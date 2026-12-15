package github

import (
	"context"
	"net/url"
	"strconv"

	"github.com/jtumidanski/converge/internal/provider"
)

// fetchMergedPage fetches one page of the closed-PR listing for target and
// returns only the merged PRs whose base is target.
func (c *Client) fetchMergedPage(ctx context.Context, repo provider.Repository, target string, upstreamPage int) ([]provider.ChangeRequest, bool, error) {
	q := url.Values{
		"state":     {"closed"},
		"base":      {target},
		"sort":      {"updated"},
		"direction": {"desc"},
		"per_page":  {strconv.Itoa(providerPage)},
		"page":      {strconv.Itoa(upstreamPage)},
	}
	var raw []pullJSON
	hasNext, err := c.get(ctx, "/repos/"+repo.FullName()+"/pulls", q, &raw)
	if err != nil {
		return nil, false, err
	}
	var out []provider.ChangeRequest
	for _, p := range raw {
		if p.MergedAt == nil || p.Base.Ref != target {
			continue
		}
		cr, err := p.toModel(c.id, repo)
		if err != nil {
			return nil, false, err
		}
		out = append(out, cr)
	}
	return out, hasNext && len(raw) > 0, nil
}

// ListMergedChanges lists merged pull requests targeting target, optionally
// filtered by a title/author substring or a "#123"/"123" number search.
func (c *Client) ListMergedChanges(ctx context.Context, repo provider.Repository, target, search string, page provider.Page) (provider.Slice[provider.ChangeRequest], error) {
	return c.scanner.List(ctx, repo, target, search, page)
}
