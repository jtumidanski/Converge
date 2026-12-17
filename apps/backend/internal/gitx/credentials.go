package gitx

import (
	"encoding/base64"
	"fmt"
	"net/url"
)

// BasicAuthBlob returns the base64-encoded "user:token" blob that
// CredentialEnv embeds in the Authorization header value. Callers that need
// to declare that blob as a secret (e.g. for stderr redaction) should use
// this instead of re-deriving the encoding themselves, so the declared value
// is guaranteed to match what CredentialEnv actually produced.
func BasicAuthBlob(user, token string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + token))
}

// CredentialEnv builds the GIT_CONFIG_* environment that scopes a Basic
// Authorization header to the clone URL's origin. The token never enters argv.
func CredentialEnv(cloneURL, user, token string) ([]string, error) {
	u, err := url.Parse(cloneURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: clone URL must be http(s)", ErrInvalid)
	}
	if user == "" || token == "" {
		return nil, fmt.Errorf("%w: credential user and token are required", ErrInvalid)
	}
	return []string{
		"GIT_CONFIG_COUNT=2",
		fmt.Sprintf("GIT_CONFIG_KEY_0=http.%s://%s/.extraheader", u.Scheme, u.Host),
		"GIT_CONFIG_VALUE_0=Authorization: Basic " + BasicAuthBlob(user, token),
		// Never follow redirects: a vetted host must not be able to bounce
		// git to an internal address (SSRF guard bypass).
		"GIT_CONFIG_KEY_1=http.followRedirects",
		"GIT_CONFIG_VALUE_1=false",
	}, nil
}
