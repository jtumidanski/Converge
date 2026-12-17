package forgejo

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/gitx"
	"github.com/jtumidanski/converge/internal/provider"
)

const originToken = "origin_check_token_0123456789"

// TestAuthorizeGitRefusesForeignCloneOrigin pins that a server-reported clone
// URL whose origin differs from the configured base URL never receives the
// credential: AuthorizeGit fails, adds no GIT_CONFIG_* env and declares no
// secrets.
func TestAuthorizeGitRefusesForeignCloneOrigin(t *testing.T) {
	c := New("fj", "Forge", provider.KindForgejo, "https://git.example.com", config.NewSecret(originToken), nil, nil)
	for _, clone := range []string{
		"https://evil.example/atlas/server.git",
		"http://git.example.com/atlas/server.git",
	} {
		repo, err := provider.NewRepositoryBuilder().
			SetProviderID(c.ID()).SetFullName("atlas/server").
			SetCloneURL(clone).Build()
		if err != nil {
			t.Fatalf("build repository: %v", err)
		}
		spec := gitx.Spec{Env: []string{"PRESET=1"}, Secrets: []string{"preset-secret"}}
		err = c.AuthorizeGit(repo, &spec)
		if err == nil {
			t.Fatalf("%s: AuthorizeGit accepted a foreign clone origin", clone)
		}
		if !errors.Is(err, provider.ErrUnavailable) {
			t.Errorf("%s: error %v does not wrap provider.ErrUnavailable", clone, err)
		}
		if !strings.Contains(err.Error(), "git.example.com") {
			t.Errorf("%s: error %q does not name the expected host", clone, err)
		}
		if strings.Contains(err.Error(), originToken) {
			t.Errorf("%s: error leaks the token", clone)
		}
		if !slices.Equal(spec.Env, []string{"PRESET=1"}) {
			t.Errorf("%s: spec.Env changed: %v", clone, spec.Env)
		}
		if !slices.Equal(spec.Secrets, []string{"preset-secret"}) {
			t.Errorf("%s: spec.Secrets changed: %v", clone, spec.Secrets)
		}
	}
}
