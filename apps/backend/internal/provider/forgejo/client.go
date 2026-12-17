// Package forgejo implements provider.GitProvider against the Forgejo and
// Gitea REST API (/api/v1).
package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/gitx"
	"github.com/jtumidanski/converge/internal/provider"
)

const (
	// upstreamLimit is the page size requested from the server. Forgejo's
	// default MAX_RESPONSE_ITEMS is 50 and it silently clamps larger values,
	// so every list call asks for exactly 50 and Converge pages are windowed
	// over it.
	upstreamLimit = 50
	// maxSearchPages bounds the walk used to answer a client-side search.
	maxSearchPages = 10
	// MaxPRCommits bounds how many commits GetChangeCommits will collect.
	MaxPRCommits = 250
)

// Client talks to one Forgejo or Gitea instance.
type Client struct {
	id          string
	displayName string
	kind        provider.Kind
	baseURL     string
	apiRoot     string
	token       config.Secret
	http        *http.Client
	now         func() time.Time

	scanner *provider.MergedScanner
}

// New builds a client; baseURL is the instance root with no trailing slash
// and no /api/v1.
func New(id, displayName string, kind provider.Kind, baseURL string, token config.Secret, client *http.Client, now func() time.Time) *Client {
	if now == nil {
		now = time.Now
	}
	c := &Client{
		id:          id,
		displayName: displayName,
		kind:        kind,
		baseURL:     baseURL,
		apiRoot:     baseURL + "/api/v1",
		token:       token,
		http:        client,
		now:         now,
	}
	c.scanner = provider.NewMergedScanner(c.fetchMergedPage, c.GetChange, now)
	return c
}

func (c *Client) ID() string          { return c.id }
func (c *Client) Kind() provider.Kind { return c.kind }
func (c *Client) DisplayName() string { return c.displayName }
func (c *Client) BaseURL() string     { return c.baseURL }

func (c *Client) newRequest(ctx context.Context, path string, query url.Values) (*http.Request, error) {
	u := c.apiRoot + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("forgejo: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "token "+c.token.Reveal())
	return req, nil
}

// get performs a GET against the API root and returns the response headers.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (http.Header, error) {
	req, err := c.newRequest(ctx, path, q)
	if err != nil {
		return nil, err
	}
	return provider.DoJSON(ctx, c.http, req, out)
}

// upstreamHasNext reports whether another upstream page exists. A Link header
// is authoritative; without one, a full page of n == upstreamLimit items is
// taken to mean more may follow.
func upstreamHasNext(h http.Header, n int) bool {
	if _, ok := h["Link"]; ok {
		return provider.HasNextLink(h)
	}
	return n == upstreamLimit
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
		q := url.Values{
			"limit":        {strconv.Itoa(upstreamLimit)},
			"verification": {"false"},
			"files":        {"false"},
			"page":         {strconv.Itoa(page)},
		}
		h, err := c.get(ctx, fmt.Sprintf("/repos/%s/pulls/%d/commits", repo.FullName(), number), q, &raw)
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
		if !upstreamHasNext(h, len(raw)) || len(raw) == 0 {
			return out, nil
		}
	}
}

// CloneURL returns the repository's HTTPS clone URL.
func (c *Client) CloneURL(repo provider.Repository) string { return repo.CloneURL() }

// AuthorizeGit injects the token through GIT_CONFIG_* env, scoped to the clone
// host, after checking that host against the configured base URL.
func (c *Client) AuthorizeGit(repo provider.Repository, spec *gitx.Spec) error {
	if err := provider.CheckCloneOrigin(c.kind, c.baseURL, repo.CloneURL()); err != nil {
		return err
	}
	user := provider.GitUser(c.kind)
	env, err := gitx.CredentialEnv(repo.CloneURL(), user, c.token.Reveal())
	if err != nil {
		return err
	}
	spec.Env = append(spec.Env, env...)
	// Declare the raw token and its Basic-auth blob for per-invocation stderr
	// redaction; a hosted per-user token is unknown to the shared runner.
	spec.Secrets = append(spec.Secrets, c.token.Reveal(), gitx.BasicAuthBlob(user, c.token.Reveal()))
	return nil
}

var _ provider.GitProvider = (*Client)(nil)
