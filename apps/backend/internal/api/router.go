package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jtumidanski/converge/internal/auth"
	"github.com/jtumidanski/converge/internal/config"
	"github.com/jtumidanski/converge/internal/jsonapi"
	"github.com/jtumidanski/converge/internal/provider"
	"github.com/jtumidanski/converge/internal/review"
	"github.com/jtumidanski/converge/internal/session"
)

// Deps are the router's collaborators.
type Deps struct {
	Service   *review.Service
	Providers provider.Resolver
	Log       *slog.Logger
	UI        fs.FS
	UIPresent bool
	// BuildContext bounds asynchronous builds started by POST /api/reviews
	// and defaults to context.Background() when nil. Task 20 passes the
	// server's lifetime context here so builds (and, see Store/CleanupInterval
	// below, the session sweeper) are cancelled together on shutdown.
	BuildContext context.Context

	// Store, if set, is swept every CleanupInterval for the lifetime of
	// BuildContext. A long-running HTTP server must run the sweeper itself:
	// unlike the one-shot CLI, nothing else in the process ever calls
	// Store.RunSweeper. Tests that build a Deps without a Store (or without a
	// positive CleanupInterval) get no background goroutine at all, so unit
	// tests never leak one.
	Store           *session.Store
	CleanupInterval time.Duration

	// Background, when set, tracks the sweeper goroutine so a shutdown can
	// wait for it to return before the shared git directories it depends on
	// are removed. NewRouter substitutes a private WaitGroup when it is nil.
	Background *sync.WaitGroup

	// Mode decides whether the auth and settings routes are registered at all
	// and whether the auth middlewares are constructed. In standalone mode
	// the absence of a route *is* the 404 behaviour FR-4.3 requires, so no
	// handler contains a "return 404 in standalone" branch.
	Mode config.Mode
	// Auth is non-nil only in hosted mode.
	Auth *auth.Service
	// SecureCookies and TrustedProxy come straight from configuration.
	SecureCookies bool
	TrustedProxy  bool
	// LoginSessionTTL sets the session cookie's Max-Age.
	LoginSessionTTL time.Duration
	// AuthSweep, when set, is run every CleanupInterval alongside the
	// review-session sweeper.
	AuthSweep func(context.Context) error
	// DBPing, when set, makes /healthz report database reachability.
	DBPing func(context.Context) error
}

type server struct {
	deps     Deps
	buildCtx context.Context
}

// NewRouter builds the fully wrapped HTTP handler. If Deps.Store and a
// positive Deps.CleanupInterval are supplied, NewRouter also starts the
// session sweeper as a goroutine tied to Deps.BuildContext (the server's
// lifetime context); the goroutine exits when that context is cancelled, so
// callers that cancel BuildContext on shutdown do not leak it.
func NewRouter(d Deps) http.Handler {
	buildCtx := d.BuildContext
	if buildCtx == nil {
		buildCtx = context.Background()
	}
	if d.Background == nil {
		d.Background = &sync.WaitGroup{}
	}
	if d.Store != nil && d.CleanupInterval > 0 {
		d.Background.Add(1)
		go func() {
			defer d.Background.Done()
			d.Store.RunSweeper(buildCtx, d.CleanupInterval)
		}()
	}
	if d.AuthSweep != nil && d.CleanupInterval > 0 {
		d.Background.Add(1)
		go func() {
			defer d.Background.Done()
			ticker := time.NewTicker(d.CleanupInterval)
			defer ticker.Stop()
			for {
				select {
				case <-buildCtx.Done():
					return
				case <-ticker.C:
					if err := d.AuthSweep(buildCtx); err != nil {
						d.Log.Warn("auth sweep failed", slog.String("error", err.Error()))
					}
				}
			}
		}()
	}
	s := &server{deps: d, buildCtx: buildCtx}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	// Registered in both modes and always unauthenticated: this is the SPA's
	// first call.
	mux.HandleFunc("GET /api/auth/mode", s.authMode)
	mux.HandleFunc("GET /api/providers", s.listProviders)
	mux.HandleFunc("GET /api/providers/{provider}/repositories", s.listRepositories)
	// {repo} (a single wildcard segment, not {repo...}) is correct here: Go's
	// ServeMux matches wildcard segments against the request's escaped path
	// segments, so a %2F-encoded "owner/name" in the URL still resolves to one
	// segment and r.PathValue("repo") returns it fully decoded. Verified by
	// TestRepositoriesAndChanges, which posts url.PathEscape("atlas/server").
	mux.HandleFunc("GET /api/providers/{provider}/repositories/{repo}", s.getRepository)
	mux.HandleFunc("GET /api/providers/{provider}/repositories/{repo}/changes", s.listChanges)
	mux.HandleFunc("GET /api/providers/{provider}/repositories/{repo}/branches", s.listBranches)
	mux.HandleFunc("POST /api/reviews", s.createReview)
	mux.HandleFunc("GET /api/reviews", s.listReviews)
	mux.HandleFunc("GET /api/reviews/{id}", s.getReview)
	mux.HandleFunc("DELETE /api/reviews/{id}", s.deleteReview)
	mux.HandleFunc("GET /api/reviews/{id}/files", s.listReviewFiles)
	mux.HandleFunc("GET /api/reviews/{id}/files/{path...}", s.getReviewFile)
	mux.HandleFunc("GET /api/reviews/{id}/diff", s.getReviewDiff)
	if d.Mode == config.ModeHosted {
		// Registered only in hosted mode. In standalone the existing "/api/"
		// catch-all below produces the 404s FR-4.3 requires, so no handler
		// contains a "return 404 in standalone" branch — the absence of a
		// route *is* the behaviour.
		mux.HandleFunc("POST /api/auth/register", s.register)
		mux.HandleFunc("POST /api/auth/login", s.login)
		mux.HandleFunc("POST /api/auth/logout", s.logout)
		mux.HandleFunc("GET /api/auth/me", s.currentUser)
		mux.HandleFunc("DELETE /api/auth/me", s.deleteAccount)
		mux.HandleFunc("POST /api/auth/password", s.changePassword)
		mux.HandleFunc("GET /api/settings/providers", s.listUserProviders)
		mux.HandleFunc("POST /api/settings/providers", s.createUserProvider)
		mux.HandleFunc("PATCH /api/settings/providers/{id}", s.updateUserProvider)
		mux.HandleFunc("DELETE /api/settings/providers/{id}", s.deleteUserProvider)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		_ = jsonapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", jsonapi.StatusTitle(http.StatusNotFound), "No such endpoint.")
	})
	if d.UI != nil {
		// Registered without a method restriction ("/", not "GET /"): Go's
		// ServeMux treats "/api/" and "GET /" as ambiguous for a GET request
		// under /api/ (one pattern is more method-specific, the other more
		// path-specific, so neither dominates) and panics at registration
		// time. "/" carries no method restriction, so the only axis left is
		// path specificity, where "/api/" -- being the longer literal
		// prefix -- unambiguously wins for anything under /api/, leaving
		// "/" to handle everything else. This was never exercised before
		// Task 20's server binary, which is the first caller to pass a
		// non-nil Deps.UI alongside the existing "/api/" catch-all.
		mux.Handle("/", uiHandler(d.UI, d.UIPresent))
	}
	var handler http.Handler = mux
	if d.Mode == config.ModeHosted {
		// Innermost first: authenticate wraps the mux, originGuard wraps
		// authenticate, so the guard runs first. Constructed only in hosted
		// mode, so standalone's request path gains exactly zero comparisons
		// (design §7).
		handler = s.authenticate(handler)
		handler = s.originGuard(handler)
	}
	return withMiddleware(handler, d.Log)
}
