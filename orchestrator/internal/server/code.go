package server

import (
	"compress/gzip"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/secure"
	"melechetai/internal/store"
)

// A project's code, in and out: a git address that works with any git client,
// and the files as a zip. Everyone in the project may read it, as they may
// read its files in the app. Only the owner may push, because a push is not
// reviewed as an agent's work is.
//
// A git client has no session. It signs in with a token made for one person
// and one project, which gives nothing but this.

func (s *Server) GetProjectCode(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	p, err := s.st.Q().ProjectFor(r.Context(), userOf(r), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	u := *s.publicURL
	u.Path = "/git/" + p.ID + "/" + p.Slug + ".git"
	bare := u.String()
	u.User = userInfo // so that git asks for the token only
	out := api.ProjectCode{Url: bare, CloneCommand: "git clone " + u.String(), CanPush: accessOf(r).role == "owner",
		LocalCertificate: u.Hostname() == "localhost"}
	if out.CanPush {
		force := ""
		if ok, err := s.eng.Replaceable(r.Context(), p.ID); err != nil {
			slog.Warn("could not read a repository", "project", p.ID, "err", err)
		} else if ok {
			out.Untouched, force = true, "--force "
		}
		out.PushCommands = &[]string{"git remote add melechet " + u.String(), "git push " + force + "melechet HEAD:main"}
	}
	if t, err := s.st.Q().CodeToken(r.Context(), p.ID, userOf(r)); err == nil {
		out.TokenCreatedAt, out.TokenUsedAt = &t.CreatedAt, t.LastUsedAt
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateCodeToken(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	token := secure.NewToken()
	if err := s.st.Q().SetCodeToken(r.Context(), id.String(), userOf(r), secure.HashToken(token)); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, api.CodeToken{Token: token})
}

func (s *Server) DeleteCodeToken(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	if err := s.st.Q().DeleteCodeToken(r.Context(), id.String(), userOf(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) DownloadProjectCode(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	p, err := s.st.Q().ProjectFor(r.Context(), userOf(r), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": p.Slug + ".zip"}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	out := &counting{w: w}
	if err := s.eng.Archive(r.Context(), p.ID, p.Slug, out); err != nil {
		if out.n == 0 {
			h.Del("Content-Disposition")
			fail(w, err)
			return
		}
		slog.Warn("a download was cut short", "project", p.ID, "err", err)
		panic(http.ErrAbortHandler) // so that it does not look complete
	}
}

// counting knows whether anything was sent yet.
type counting struct {
	w io.Writer
	n int64
}

func (c *counting) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// gitClient answers whose client a request comes from. It has answered the
// request itself when ok is false: a wrong token, another project's and a
// project that does not exist read the same.
func (s *Server) gitClient(w http.ResponseWriter, r *http.Request, service string) (t store.CodeToken, ok bool) {
	_, token, sent := r.BasicAuth()
	if sent && token != "" {
		t, err := s.st.Q().UseCodeToken(r.Context(), secure.HashToken(token))
		if err == nil && t.Active && t.ProjectID == r.PathValue("projectId") {
			if !s.calls.allow(t.UserID) {
				http.Error(w, "Too many requests. Try again in a minute.", http.StatusTooManyRequests)
				return t, false
			}
			if service == engine.GitPush && t.Role != "owner" {
				http.Error(w, "Only the project's owner can push to it. Ask for the change in a ticket.", http.StatusForbidden)
				return t, false
			}
			return t, true
		}
		if !s.links.allow(clientAddr(r)) {
			http.Error(w, "Too many requests. Try again in a minute.", http.StatusTooManyRequests)
			return t, false
		}
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="Melechet AI project", charset="UTF-8"`)
	http.Error(w, "Sign in with the access token from the Code section of the project's page.", http.StatusUnauthorized)
	return t, false
}

// gitRefs is the first request of every clone, pull and push.
func (s *Server) gitRefs(w http.ResponseWriter, r *http.Request) {
	service := r.URL.Query().Get("service")
	if service != engine.GitFetch && service != engine.GitPush {
		http.Error(w, "This address is for git. Open the project in the app instead.", http.StatusForbidden)
		return
	}
	t, ok := s.gitClient(w, r, service)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/x-"+service+"-advertisement")
	w.Header().Set("Cache-Control", "no-store")
	// The service's name comes first, as a line of git's protocol.
	line := "# service=" + service + "\n"
	const hex = "0123456789abcdef"
	n := len(line) + 4
	io.WriteString(w, "00"+string(hex[n>>4])+string(hex[n&15])+line+"0000")
	s.serveGit(w, r, t, service, nil)
}

// gitExchange is the rest of it: what the client asks for, or its commits.
func (s *Server) gitExchange(w http.ResponseWriter, r *http.Request) {
	service := r.PathValue("service")
	if service != engine.GitFetch && service != engine.GitPush {
		http.NotFound(w, r)
		return
	}
	t, ok := s.gitClient(w, r, service)
	if !ok {
		return
	}
	if r.Header.Get("Content-Type") != "application/x-"+service+"-request" {
		http.Error(w, "not a git request", http.StatusUnsupportedMediaType)
		return
	}
	var body io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, "the request is not valid gzip", http.StatusBadRequest)
			return
		}
		body = z
	}
	if service == engine.GitFetch {
		body = io.LimitReader(body, 32<<20) // a list of commits; for a push git holds the size to its own limit
	}
	w.Header().Set("Content-Type", "application/x-"+service+"-result")
	w.Header().Set("Cache-Control", "no-store")
	s.serveGit(w, r, t, service, body)
}

func (s *Server) serveGit(w http.ResponseWriter, r *http.Request, t store.CodeToken, service string, in io.Reader) {
	protocol := r.Header.Get("Git-Protocol")
	if strings.Trim(protocol, "abcdefghijklmnopqrstuvwxyz0123456789=:") != "" {
		protocol = ""
	}
	if err := s.eng.ServeGit(r.Context(), t.ProjectID, service, protocol, in, flushing{w}); err != nil {
		slog.Warn("a git client was not served", "project", t.ProjectID, "err", err)
	}
}

// flushing sends each write at once: git shows progress as it comes.
type flushing struct{ http.ResponseWriter }

func (f flushing) Write(p []byte) (int, error) {
	n, err := f.ResponseWriter.Write(p)
	_ = http.NewResponseController(f.ResponseWriter).Flush()
	return n, err
}
