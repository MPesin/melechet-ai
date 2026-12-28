// Package server is the public HTTP API. Every client goes through the
// endpoints in the OpenAPI contract; the web app has no private shortcuts.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/hub"
	"melechetai/internal/notify"
	"melechetai/internal/store"
	"melechetai/web"
)

type Server struct {
	st        *store.Store
	pii       *store.PII
	eng       *engine.Engine
	hub       *hub.Hub
	push      *notify.WebPush
	auth      *Auth
	publicURL *url.URL
	// links bounds how often one address may ask for share links that do
	// not exist. Only wrong links count: a person with a good link is never
	// refused, so nobody can be locked out of a link by requests made in
	// their name, nor by sharing an address with many others.
	links limiter
	// calls bounds each person's API calls, so one account, or a script
	// holding its session, cannot load the server for all.
	calls limiter
}

func New(st *store.Store, pii *store.PII, eng *engine.Engine, h *hub.Hub, push *notify.WebPush, auth *Auth, publicURL string) (*Server, error) {
	u, err := url.Parse(publicURL)
	if err != nil {
		return nil, err
	}
	return &Server{st: st, pii: pii, eng: eng, hub: h, push: push, auth: auth, publicURL: u,
		links: limiter{max: linksPerMinute, per: time.Minute}, calls: limiter{max: callsPerMinute, per: time.Minute}}, nil
}

var userInfo = url.User("git")

type userKey struct{}

func userOf(r *http.Request) string { return r.Context().Value(userKey{}).(string) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, api.Error{Error: msg})
}

// fail maps an error to a response. Internal details stay in the log.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, engine.ErrWrongState), errors.Is(err, engine.ErrScheduleBusy), errors.Is(err, engine.ErrBriefState),
		errors.Is(err, engine.ErrRunEnded):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &engine.ErrInvalid{}):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, engine.ErrNotOwner):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.As(err, &engine.ErrKey{}):
		writeError(w, http.StatusConflict, err.Error())
	default:
		slog.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func decode[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	return decodeLimit[T](w, r, 1<<20)
}

// decodeLimit is decode for a body that may be larger, such as uploaded files.
func decodeLimit[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "the request is too large")
			return v, false
		}
		writeError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return v, false
	}
	return v, true
}

// guard authenticates every API request and blocks cross-site requests that
// ride on the session cookie.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, active, viaCookie, err := s.auth.authenticate(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		if !active {
			writeError(w, http.StatusForbidden, "this account is suspended")
			return
		}
		if !s.calls.allow(userID) {
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "too many requests; try again in a minute")
			return
		}
		if viaCookie && r.Method != http.MethodGet && r.Method != http.MethodHead && !s.auth.sameOrigin(w, r) {
			return
		}
		// What this person starts is paid with their key when they have one.
		ctx := engine.WithActor(context.WithValue(r.Context(), userKey{}, userID), userID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// webApp sends the web app's page, which shows what its address names.
func (s *Server) webApp(w http.ResponseWriter) {
	index, err := fs.ReadFile(web.Dist, "dist/index.html")
	if err != nil {
		http.Error(w, "the web app is not built into this binary", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(index)
}

// Handler returns the public handler: sign-in, the versioned API, and the web app.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	badRequest := func(w http.ResponseWriter, r *http.Request, err error) {
		writeError(w, http.StatusBadRequest, err.Error())
	}
	// Signing in runs before there is a session: the contract's operations
	// with no security, under /api/v1/auth/, served without the guard
	// (docs/sign-in.md). Only those match under that prefix.
	authMux := http.NewServeMux()
	api.HandlerWithOptions(s, api.StdHTTPServerOptions{BaseURL: "/api/v1", BaseRouter: authMux, ErrorHandlerFunc: badRequest})
	mux.Handle("/api/v1/auth/", authMux)
	// A shared link: the one thing besides signing in served without a session.
	mux.HandleFunc("GET /s/{token}", s.PublicShare)
	mux.HandleFunc("GET /s/{token}/file", s.PublicShare)

	// A project's code, for git clients, which sign in with a token of their own.
	mux.HandleFunc("GET /git/{projectId}/{name}/info/refs", s.gitRefs)
	mux.HandleFunc("POST /git/{projectId}/{name}/{service}", s.gitExchange)

	apiMux := http.NewServeMux()
	apiHandler := api.HandlerWithOptions(s, api.StdHTTPServerOptions{BaseURL: "/api/v1", BaseRouter: apiMux,
		Middlewares: []api.MiddlewareFunc{s.authorize}, ErrorHandlerFunc: badRequest})
	mux.Handle("/api/", s.guard(apiHandler))

	dist, _ := fs.Sub(web.Dist, "dist")
	files := http.FileServerFS(dist)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if f, err := dist.Open(path); path != "" && err == nil {
			f.Close()
			if strings.HasPrefix(path, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
			return
		}
		// Any other path is a client-side route: serve the app shell.
		s.webApp(w)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		mux.ServeHTTP(w, r)
	})
}
