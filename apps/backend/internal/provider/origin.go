package provider

import (
	"fmt"
	"net/url"
	"strings"
)

// CheckCloneOrigin reports whether cloneURL is served from the same origin as
// the provider's configured baseURL, so a git credential scoped to the clone
// URL can never be sent anywhere the operator did not configure. The clone URL
// is server-reported: a misconfigured instance (a ROOT_URL naming another
// host, or http://) or a hostile API response must not redirect the token.
//
// The scheme must match exactly, so an https base never authorizes an http
// clone. Hosts are compared case-insensitively and include any port. For
// GitHub the API host is not the clone host, so either the hosts are equal
// (GHES, base https://ghe.example/api/v3) or the base host is "api." followed
// by the clone host (api.github.com -> github.com). Nothing else is accepted.
//
// A mismatch wraps ErrUnavailable: the provider as configured cannot serve
// this repository, which the review layer reports as PROVIDER_UNAVAILABLE.
// The error names the clone host and the expected host and nothing else.
func CheckCloneOrigin(kind Kind, baseURL, cloneURL string) error {
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return fmt.Errorf("%w: configured base URL has no usable origin", ErrUnavailable)
	}
	clone, err := url.Parse(cloneURL)
	if err != nil || clone.Scheme == "" || clone.Host == "" {
		return fmt.Errorf("%w: clone URL has no usable origin (expected host %q)", ErrUnavailable, base.Host)
	}
	if !strings.EqualFold(clone.Scheme, base.Scheme) {
		return fmt.Errorf("%w: clone URL scheme %q on host %q does not match configured scheme %q on host %q",
			ErrUnavailable, clone.Scheme, clone.Host, base.Scheme, base.Host)
	}
	if !hostMatches(kind, base.Host, clone.Host) {
		return fmt.Errorf("%w: clone host %q does not match expected host %q", ErrUnavailable, clone.Host, base.Host)
	}
	return nil
}

func hostMatches(kind Kind, baseHost, cloneHost string) bool {
	if strings.EqualFold(cloneHost, baseHost) {
		return true
	}
	return kind == KindGitHub && strings.EqualFold("api."+cloneHost, baseHost)
}
