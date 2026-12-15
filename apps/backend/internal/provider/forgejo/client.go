// Package forgejo implements provider.GitProvider against the Forgejo and
// Gitea REST API (/api/v1).
package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/jtumidanski/converge/internal/config"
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
}

// New builds a client; baseURL is the instance root with no trailing slash
// and no /api/v1.
func New(id, displayName string, kind provider.Kind, baseURL string, token config.Secret, client *http.Client, now func() time.Time) *Client {
	if now == nil {
		now = time.Now
	}
	return &Client{
		id:          id,
		displayName: displayName,
		kind:        kind,
		baseURL:     baseURL,
		apiRoot:     baseURL + "/api/v1",
		token:       token,
		http:        client,
		now:         now,
	}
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
