package factory_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/provider"
	"github.com/jtumidanski/converge/internal/provider/factory"
)

func TestNew(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind     config.Kind
		baseURL  string
		wantKind provider.Kind
	}{
		{config.KindGitHub, "https://api.github.com", provider.KindGitHub},
		{config.KindGitLab, "https://gitlab.example.com", provider.KindGitLab},
		{config.KindForgejo, "https://git.example.com", provider.KindForgejo},
		{config.KindGitea, "https://gitea.example.com", provider.KindGitea},
	}
	for _, tc := range tests {
		t.Run(string(tc.kind), func(t *testing.T) {
			t.Parallel()
			p, err := factory.New("id", "Name", tc.kind, tc.baseURL, config.NewSecret("tok"), http.DefaultClient, time.Now)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if p.Kind() != tc.wantKind {
				t.Errorf("Kind() = %q, want %q", p.Kind(), tc.wantKind)
			}
			if p.BaseURL() != tc.baseURL {
				t.Errorf("BaseURL() = %q, want %q", p.BaseURL(), tc.baseURL)
			}
		})
	}
}

func TestNewRejectsAnUnknownKind(t *testing.T) {
	t.Parallel()
	p, err := factory.New("id", "Name", config.Kind("bitbucket"), "https://x", config.NewSecret("tok"), http.DefaultClient, time.Now)
	if err == nil || p != nil {
		t.Fatalf("New = %v, %v; want nil provider and an error", p, err)
	}
}
