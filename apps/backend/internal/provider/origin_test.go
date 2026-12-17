package provider

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckCloneOrigin(t *testing.T) {
	cases := []struct {
		name  string
		kind  Kind
		base  string
		clone string
		ok    bool
	}{
		// GitLab, Forgejo, Gitea: the clone host must equal the base host.
		{"gitlab match", KindGitLab, "https://gitlab.company.com", "https://gitlab.company.com/atlas/server.git", true},
		{"gitlab match case-insensitive", KindGitLab, "https://GitLab.Company.com", "https://gitlab.company.com/atlas/server.git", true},
		{"gitlab host mismatch", KindGitLab, "https://gitlab.company.com", "https://evil.example/atlas/server.git", false},
		{"gitlab scheme downgrade", KindGitLab, "https://gitlab.company.com", "http://gitlab.company.com/atlas/server.git", false},
		{"gitlab port mismatch", KindGitLab, "https://gitlab.company.com:8443", "https://gitlab.company.com/atlas/server.git", false},
		{"gitlab port match", KindGitLab, "https://gitlab.company.com:8443", "https://gitlab.company.com:8443/atlas/server.git", true},
		{"gitlab no api. rule", KindGitLab, "https://api.gitlab.company.com", "https://gitlab.company.com/atlas/server.git", false},
		{"forgejo match", KindForgejo, "https://git.example.com", "https://git.example.com/atlas/server.git", true},
		{"forgejo host mismatch", KindForgejo, "https://git.example.com", "https://other.example.com/atlas/server.git", false},
		{"forgejo scheme downgrade", KindForgejo, "https://git.example.com", "http://git.example.com/atlas/server.git", false},
		{"forgejo port mismatch", KindForgejo, "http://127.0.0.1:3000", "http://127.0.0.1:3001/atlas/server.git", false},
		{"forgejo http instance match", KindForgejo, "http://127.0.0.1:3000", "http://127.0.0.1:3000/atlas/server.git", true},
		{"forgejo no api. rule", KindForgejo, "https://api.git.example.com", "https://git.example.com/atlas/server.git", false},
		{"gitea match", KindGitea, "https://gitea.example.com", "https://gitea.example.com/atlas/server.git", true},
		{"gitea host mismatch", KindGitea, "https://gitea.example.com", "https://gitea.example.org/atlas/server.git", false},
		{"gitea scheme downgrade", KindGitea, "https://gitea.example.com", "http://gitea.example.com/atlas/server.git", false},
		{"gitea port mismatch", KindGitea, "https://gitea.example.com", "https://gitea.example.com:444/atlas/server.git", false},
		// GitHub (ruling): equal hosts (GHES) or "api." + clone host == base host.
		{"github dotcom api rule", KindGitHub, "https://api.github.com", "https://github.com/atlas/server.git", true},
		{"github ghe.com api rule", KindGitHub, "https://api.SUB.ghe.com", "https://sub.ghe.com/atlas/server.git", true},
		{"github ghes same host", KindGitHub, "https://ghe.example/api/v3", "https://ghe.example/atlas/server.git", true},
		{"github host mismatch", KindGitHub, "https://api.github.com", "https://gitlab.com/atlas/server.git", false},
		{"github scheme downgrade", KindGitHub, "https://api.github.com", "http://github.com/atlas/server.git", false},
		{"github port mismatch", KindGitHub, "https://ghe.example:8443/api/v3", "https://ghe.example/atlas/server.git", false},
		{"github no prefix trick", KindGitHub, "https://evilapi.github.com", "https://github.com/atlas/server.git", false},
		{"github prefix trick reversed", KindGitHub, "https://api.github.com", "https://evilapi.github.com/atlas/server.git", false},
		{"github clone is api host", KindGitHub, "https://api.github.com", "https://api.api.github.com/atlas/server.git", false},
		{"github subdomain of clone host", KindGitHub, "https://api.github.com", "https://evil.github.com/atlas/server.git", false},
		// Unusable inputs never authorize.
		{"empty clone URL", KindGitLab, "https://gitlab.company.com", "", false},
		{"clone URL without host", KindGitLab, "https://gitlab.company.com", "/atlas/server.git", false},
		{"empty base URL", KindGitLab, "", "https://gitlab.company.com/atlas/server.git", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckCloneOrigin(tc.kind, tc.base, tc.clone)
			if tc.ok {
				if err != nil {
					t.Fatalf("CheckCloneOrigin(%s, %q, %q) = %v, want nil", tc.kind, tc.base, tc.clone, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("CheckCloneOrigin(%s, %q, %q) = nil, want a mismatch error", tc.kind, tc.base, tc.clone)
			}
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("error %v does not wrap ErrUnavailable", err)
			}
		})
	}
}

func TestCheckCloneOriginErrorNamesBothHosts(t *testing.T) {
	err := CheckCloneOrigin(KindForgejo, "https://git.example.com", "https://evil.example:8443/atlas/server.git")
	if err == nil {
		t.Fatal("want mismatch error")
	}
	for _, want := range []string{"evil.example:8443", "git.example.com"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err.Error(), want)
		}
	}
}
