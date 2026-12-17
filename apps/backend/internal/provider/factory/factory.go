// Package factory is the only place a provider client is constructed from a
// configured kind, so standalone startup and hosted-mode resolution cannot
// drift apart.
package factory

import (
	"fmt"
	"net/http"
	"time"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/provider"
	"github.com/jtumidanski/converge/internal/provider/forgejo"
	"github.com/jtumidanski/converge/internal/provider/github"
	"github.com/jtumidanski/converge/internal/provider/gitlab"
)

// New builds the client for kind. An unknown kind is an error, never a nil
// provider with a nil error.
func New(id, displayName string, kind config.Kind, baseURL string, token config.Secret, client *http.Client, now func() time.Time) (provider.GitProvider, error) {
	switch kind {
	case config.KindGitHub:
		return github.New(id, displayName, baseURL, token, client, now), nil
	case config.KindGitLab:
		return gitlab.New(id, displayName, baseURL, token, client), nil
	case config.KindForgejo, config.KindGitea:
		return forgejo.New(id, displayName, provider.Kind(kind), baseURL, token, client, now), nil
	default:
		return nil, fmt.Errorf("provider: unknown kind %q", kind)
	}
}
