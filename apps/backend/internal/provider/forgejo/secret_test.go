package forgejo

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/gitx"
	"github.com/jtumidanski/converge/internal/provider"
)

const secretToken = "fj_secret_token_0123456789"

func TestTokenOnlyInHeaderAndGitConfig(t *testing.T) {
	for _, status := range []int{401, 403, 404, 429, 500} {
		srv := authedWith(t, secretToken, status)
		c := New("p1", "Forge", provider.KindForgejo, srv, config.NewSecret(secretToken), http.DefaultClient, nil)
		_, err := c.GetRepository(context.Background(), "atlas/server")
		if err == nil || strings.Contains(err.Error(), secretToken) {
			t.Fatalf("status %d: err = %v", status, err)
		}
	}

	c := New("p1", "Forge", provider.KindForgejo, "https://git.example.com", config.NewSecret(secretToken), http.DefaultClient, nil)
	repo, err := provider.NewRepositoryBuilder().SetProviderID("p1").SetFullName("atlas/server").
		SetCloneURL("https://git.example.com/atlas/server.git").Build()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.CloneURL(repo), secretToken) {
		t.Fatal("CloneURL leaks token")
	}
	var spec gitx.Spec
	if err := c.AuthorizeGit(repo, &spec); err != nil {
		t.Fatal(err)
	}
	for _, a := range spec.Args {
		if strings.Contains(a, secretToken) {
			t.Fatalf("arg leaks token: %q", a)
		}
	}
	keyFound := false
	redirectOff := false
	for _, kv := range spec.Env {
		if kv == "GIT_CONFIG_KEY_1=http.followRedirects" {
			redirectOff = true
		}
		if strings.Contains(kv, secretToken) {
			t.Fatalf("env leaks token verbatim: %q", kv)
		}
		if kv == "GIT_CONFIG_KEY_0=http.https://git.example.com/.extraheader" {
			keyFound = true
		}
	}
	if !keyFound {
		t.Fatalf("missing extraheader key in %v", spec.Env)
	}
	if !redirectOff {
		t.Fatalf("missing http.followRedirects key in %v", spec.Env)
	}
	blob := gitx.BasicAuthBlob("oauth2", secretToken)
	var tok, bl bool
	for _, s := range spec.Secrets {
		tok = tok || s == secretToken
		bl = bl || s == blob
	}
	if !tok || !bl {
		t.Fatalf("secrets = %v", spec.Secrets)
	}
}
