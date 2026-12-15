// Package github implements provider.GitProvider against the GitHub REST API.
package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/gitx"
	"github.com/jtumidanski/converge/internal/provider"
)

const (
	// APIVersion is sent on every request via the X-GitHub-Api-Version header.
	APIVersion = "2022-11-28"
	// MaxScanPages bounds how many provider pages ensureScanned will fetch
	// while building the merged-PR cache for one (repo, target) pair.
	MaxScanPages = 10
	// ScanCacheTTL is how long a scanned page set is reused before refetching.
	ScanCacheTTL = 60 * time.Second
	// MaxScanCacheEntries bounds how many (repo, target) page sets are kept.
	// The cache key includes the caller-supplied ?target= branch, so without a
	// cap a client could grow it without limit by varying that parameter.
	MaxScanCacheEntries = 64
	// MaxPRCommits bounds how many commits GetChangeCommits will collect.
	MaxPRCommits = 250
	// maxSearchPages bounds the /user/repos walk used to answer a repository
	// search. GitHub's search API is rate limited to 30 requests/minute across
	// all search endpoints, which a debounced type-ahead can exhaust, and its
	// visibility rules differ from /user/repos. Walking the same listing the
	// unsearched browse view uses keeps the two consistent.
	maxSearchPages = 10

	providerPage = 100
)

var linkNextRe = regexp.MustCompile(`<[^>]+>;\s*rel="next"`)

// Client talks to one GitHub instance.
type Client struct {
	id          string
	displayName string
	baseURL     string
	token       config.Secret
	http        *http.Client
	now         func() time.Time

	mu    sync.Mutex
	scans map[string]*scanEntry
}

// New builds a client; baseURL has no trailing slash.
func New(id, displayName, baseURL string, token config.Secret, client *http.Client, now func() time.Time) *Client {
	if now == nil {
		now = time.Now
	}
	return &Client{
		id:          id,
		displayName: displayName,
		baseURL:     baseURL,
		token:       token,
		http:        client,
		now:         now,
		scans:       map[string]*scanEntry{},
	}
}

func (c *Client) ID() string          { return c.id }
func (c *Client) Kind() provider.Kind { return provider.KindGitHub }
func (c *Client) DisplayName() string { return c.displayName }
func (c *Client) BaseURL() string     { return c.baseURL }

func (c *Client) newRequest(ctx context.Context, path string, query url.Values) (*http.Request, error) {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("github: build request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.token.Reveal())
	req.Header.Set("X-GitHub-Api-Version", APIVersion)
	return req, nil
}

// get performs a GET and reports whether a rel="next" link exists.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) (bool, error) {
	req, err := c.newRequest(ctx, path, query)
	if err != nil {
		return false, err
	}
	h, err := provider.DoJSON(ctx, c.http, req, out)
	if err != nil {
		return false, err
	}
	return linkNextRe.MatchString(h.Get("Link")), nil
}

// repoListQuery builds the /user/repos query for one upstream page.
func repoListQuery(perPage, page int) url.Values {
	return url.Values{
		"affiliation": {"owner,collaborator,organization_member"},
		"sort":        {"full_name"},
		"per_page":    {strconv.Itoa(perPage)},
		"page":        {strconv.Itoa(page)},
	}
}

// ListRepositories returns the caller's accessible repositories, optionally
// filtered by a case-insensitive substring of the full name.
func (c *Client) ListRepositories(ctx context.Context, search string, page provider.Page) (provider.Slice[provider.Repository], error) {
	page = page.Normalize()
	if search == "" {
		var raw []repoJSON
		hasNext, err := c.get(ctx, "/user/repos", repoListQuery(page.Size, page.Number), &raw)
		if err != nil {
			return provider.Slice[provider.Repository]{}, err
		}
		items, err := toRepositories(raw, c.id)
		if err != nil {
			return provider.Slice[provider.Repository]{}, err
		}
		return provider.Slice[provider.Repository]{Items: items, HasNext: hasNext}, nil
	}
	needle := strings.ToLower(search)
	return provider.FilterWalk(ctx, page, maxSearchPages,
		func(ctx context.Context, upstream int) ([]provider.Repository, bool, error) {
			var raw []repoJSON
			hasNext, err := c.get(ctx, "/user/repos", repoListQuery(providerPage, upstream), &raw)
			if err != nil {
				return nil, false, err
			}
			items, err := toRepositories(raw, c.id)
			if err != nil {
				return nil, false, err
			}
			return items, hasNext, nil
		},
		func(r provider.Repository) bool {
			return strings.Contains(strings.ToLower(r.FullName()), needle)
		})
}

func toRepositories(raw []repoJSON, providerID string) ([]provider.Repository, error) {
	items := make([]provider.Repository, 0, len(raw))
	for _, r := range raw {
		repo, err := r.toModel(providerID)
		if err != nil {
			return nil, err
		}
		items = append(items, repo)
	}
	return items, nil
}

// ListBranches lists repo's branches. The GitHub branches endpoint has no
// name filter, so a search walks pages and filters client-side.
func (c *Client) ListBranches(ctx context.Context, repo provider.Repository, search string, page provider.Page) (provider.Slice[provider.Branch], error) {
	if err := gitx.ValidateRepoFullName(repo.FullName()); err != nil {
		return provider.Slice[provider.Branch]{}, err
	}
	page = page.Normalize()
	path := "/repos/" + repo.FullName() + "/branches"
	if search == "" {
		var raw []branchJSON
		hasNext, err := c.get(ctx, path, url.Values{"per_page": {strconv.Itoa(page.Size)}, "page": {strconv.Itoa(page.Number)}}, &raw)
		if err != nil {
			return provider.Slice[provider.Branch]{}, err
		}
		items, err := toBranches(raw, repo.DefaultBranch())
		if err != nil {
			return provider.Slice[provider.Branch]{}, err
		}
		return provider.Slice[provider.Branch]{Items: items, HasNext: hasNext}, nil
	}
	needle := strings.ToLower(search)
	return provider.FilterWalk(ctx, page, maxSearchPages,
		func(ctx context.Context, upstream int) ([]provider.Branch, bool, error) {
			var raw []branchJSON
			hasNext, err := c.get(ctx, path, url.Values{"per_page": {strconv.Itoa(providerPage)}, "page": {strconv.Itoa(upstream)}}, &raw)
			if err != nil {
				return nil, false, err
			}
			items, err := toBranches(raw, repo.DefaultBranch())
			if err != nil {
				return nil, false, err
			}
			return items, hasNext, nil
		},
		func(b provider.Branch) bool { return strings.Contains(strings.ToLower(b.Name()), needle) })
}

func toBranches(raw []branchJSON, defaultBranch string) ([]provider.Branch, error) {
	items := make([]provider.Branch, 0, len(raw))
	for _, b := range raw {
		br, err := b.toModel(defaultBranch)
		if err != nil {
			return nil, err
		}
		items = append(items, br)
	}
	return items, nil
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

// GetChange fetches a single pull request.
func (c *Client) GetChange(ctx context.Context, repo provider.Repository, number int) (provider.ChangeRequest, error) {
	if err := gitx.ValidateChangeNumber(number); err != nil {
		return provider.ChangeRequest{}, err
	}
	var raw pullJSON
	if _, err := c.get(ctx, fmt.Sprintf("/repos/%s/pulls/%d", repo.FullName(), number), nil, &raw); err != nil {
		return provider.ChangeRequest{}, err
	}
	return raw.toModel(c.id, repo)
}

// GetChangeCommits fetches every commit on a pull request, bounded by MaxPRCommits.
func (c *Client) GetChangeCommits(ctx context.Context, repo provider.Repository, number int) ([]provider.Commit, error) {
	if err := gitx.ValidateChangeNumber(number); err != nil {
		return nil, err
	}
	var out []provider.Commit
	for page := 1; ; page++ {
		var raw []commitJSON
		q := url.Values{"per_page": {strconv.Itoa(providerPage)}, "page": {strconv.Itoa(page)}}
		hasNext, err := c.get(ctx, fmt.Sprintf("/repos/%s/pulls/%d/commits", repo.FullName(), number), q, &raw)
		if err != nil {
			return nil, err
		}
		for _, r := range raw {
			cm, err := r.toModel()
			if err != nil {
				return nil, err
			}
			out = append(out, cm)
		}
		if len(out) > MaxPRCommits {
			return nil, fmt.Errorf("pull %d: %w", number, provider.ErrTooManyCommits)
		}
		if !hasNext || len(raw) == 0 {
			return out, nil
		}
	}
}

// CloneURL returns the repository's HTTPS clone URL.
func (c *Client) CloneURL(repo provider.Repository) string { return repo.CloneURL() }

// AuthorizeGit injects the token through GIT_CONFIG_* env, scoped to the clone host.
func (c *Client) AuthorizeGit(repo provider.Repository, spec *gitx.Spec) error {
	env, err := gitx.CredentialEnv(repo.CloneURL(), provider.GitUser(provider.KindGitHub), c.token.Reveal())
	if err != nil {
		return err
	}
	spec.Env = append(spec.Env, env...)
	// Declare both the raw token and its base64 Basic-auth blob for this
	// invocation's stderr redaction. In hosted mode the token is per user and
	// decrypted per request, so it is not in the shared runner's
	// Options.Secrets and nothing else would scrub either form. Redact's
	// Authorization-header rule only fires when the "authorization:" prefix
	// is present alongside the blob in stderr text, so the bare blob needs
	// its own declaration.
	spec.Secrets = append(spec.Secrets, c.token.Reveal(), gitx.BasicAuthBlob(provider.GitUser(provider.KindGitHub), c.token.Reveal()))
	return nil
}

var _ provider.GitProvider = (*Client)(nil)
