package config

import (
	"errors"
	"slices"
	"testing"
)

func hostedEnv(extra ...string) []string {
	return append([]string{"CONVERGE_MODE=hosted", "CONVERGE_SECRET_KEY=" + testKey}, extra...)
}

func TestProviderAllowedHostsValid(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{"unset", "", nil},
		{"one host", "forgejo.lan", []string{"forgejo.lan"}},
		{"lower-cased", "Forgejo.LAN", []string{"forgejo.lan"}},
		{"host and port", "git.internal:3000", []string{"git.internal:3000"}},
		{"several with spaces around commas", "a.lan, 10.0.0.5:443 ,b.lan", []string{"a.lan", "10.0.0.5:443", "b.lan"}},
		{"empty items skipped", "a.lan,,b.lan,", []string{"a.lan", "b.lan"}},
		{"bare ipv6", "::1", []string{"::1"}},
		{"bracketed ipv6 no port", "[fd00::1]", []string{"fd00::1"}},
		{"bracketed ipv6 with port", "[FD00::1]:8443", []string{"[fd00::1]:8443"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(hostedEnv("CONVERGE_PROVIDER_ALLOWED_HOSTS=" + tc.raw))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !slices.Equal(cfg.ProviderAllowedHosts, tc.want) {
				t.Fatalf("ProviderAllowedHosts = %q, want %q", cfg.ProviderAllowedHosts, tc.want)
			}
		})
	}
}

func TestProviderAllowedHostsInvalid(t *testing.T) {
	for _, raw := range []string{
		"https://forgejo.lan",
		"forgejo.lan/api",
		"forgejo.lan:3000/x",
		"forge jo.lan",
		"a.lan,b\tc.lan",
		"*.lan",
		"forgejo.lan:",
		"forgejo.lan:0",
		"forgejo.lan:70000",
		"forgejo.lan:http",
		"a:b:c",
		"user@forgejo.lan",
	} {
		t.Run(raw, func(t *testing.T) {
			_, err := Load(hostedEnv("CONVERGE_PROVIDER_ALLOWED_HOSTS=" + raw))
			var cfgErr *Error
			if !errors.As(err, &cfgErr) {
				t.Fatalf("Load(%q) = %v, want *config.Error", raw, err)
			}
			if cfgErr.Variable != "CONVERGE_PROVIDER_ALLOWED_HOSTS" {
				t.Fatalf("error names %q, want CONVERGE_PROVIDER_ALLOWED_HOSTS", cfgErr.Variable)
			}
		})
	}
}

// TestProviderAllowedHostsIgnoredInStandalone proves standalone mode neither
// parses nor validates the variable, like every other hosted-only variable.
func TestProviderAllowedHostsIgnoredInStandalone(t *testing.T) {
	env := append(baseEnv(), "CONVERGE_PROVIDER_ALLOWED_HOSTS=https://not valid/")
	cfg, err := Load(env)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ProviderAllowedHosts != nil {
		t.Fatalf("ProviderAllowedHosts = %q in standalone, want nil", cfg.ProviderAllowedHosts)
	}
}
