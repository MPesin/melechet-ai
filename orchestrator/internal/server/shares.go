package server

import (
	"bytes"
	"errors"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/secure"
	"melechetai/internal/store"
	"melechetai/internal/view"
)

// Sharing an artifact outside its project. Only the project's owner shares
// and sees who something is shared with; the person it is shared with sees
// it under "Shared with me"; a link is opened without signing in.

// shareView shapes a share for the caller. forOwner adds who it is shared
// with; the recipient is told who shared it instead.
func (s *Server) shareView(r *http.Request, sh store.Share, forOwner bool) api.Share {
	out := api.Share{Id: view.ID(sh.ID), Kind: sh.Kind, Name: sh.Name, ProjectName: sh.ProjectName, Mode: api.ShareMode(sh.Mode),
		CreatedAt: sh.CreatedAt, ExpiresAt: sh.ExpiresAt}
	if forOwner {
		out.TicketNumber = sh.TicketNumber
	}
	if m := view.MediaType(sh.Kind, sh.Name); m != "" {
		out.MediaType = &m
	}
	if forOwner && sh.GranteeUserID != nil {
		if p, err := s.pii.Profile(r.Context(), "api:shares", *sh.GranteeUserID); err == nil {
			out.SharedWith = &api.Person{Name: p.Name, Email: p.Email}
		}
	}
	if !forOwner {
		name := s.nameOf(r, sh.CreatedBy)
		out.SharedBy = &name
	}
	return out
}

func (s *Server) ListArtifactShares(w http.ResponseWriter, r *http.Request, id api.ArtifactId) {
	if !ownerOnly(w, r) {
		return
	}
	a, err := s.st.Q().ArtifactRef(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	rows, err := s.st.Q().ArtifactShares(r.Context(), a)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, func(sh store.Share) api.Share { return s.shareView(r, sh, true) }))
}

// ListProjectShares is everything the project shares now, for its owner:
// also a share whose artifact is no longer listed, which could otherwise not
// be found or stopped.
func (s *Server) ListProjectShares(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	if !ownerOnly(w, r) {
		return
	}
	rows, err := s.st.Q().ProjectShares(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, func(sh store.Share) api.Share { return s.shareView(r, sh, true) }))
}

func (s *Server) CreateArtifactShare(w http.ResponseWriter, r *http.Request, id api.ArtifactId) {
	if !ownerOnly(w, r) {
		return
	}
	in, ok := decode[api.ShareCreate](w, r)
	if !ok {
		return
	}
	input := engine.ShareInput{Mode: string(in.Mode)}
	if in.ExpiresInDays != nil {
		input.ExpiresInDays = *in.ExpiresInDays
	}
	// Everything about the request is checked before an address is looked
	// up, so a bad request cannot be used to ask whether an account exists.
	if err := engine.ValidShareDays(input.ExpiresInDays); err != nil {
		fail(w, err)
		return
	}
	if in.Mode == api.ShareModeUser {
		email := strings.TrimSpace(deref(in.Email))
		if !strings.Contains(email, "@") {
			writeError(w, http.StatusBadRequest, "write the email address the person signs in with")
			return
		}
		// Only with someone who is in one of the owner's projects: a person
		// they already work with. Every other address gets the same answer,
		// so sharing cannot be used to find out who has an account.
		userID, err := s.pii.UserByEmail(r.Context(), email)
		known := false
		if err == nil {
			known, _ = s.st.Q().WorksWith(r.Context(), userOf(r), userID)
		}
		if !known {
			writeError(w, http.StatusBadRequest, "you can share with a person who is in one of your projects. Invite them to a project first, or make a link")
			return
		}
		input.GranteeUserID = userID
	}
	sh, token, err := s.eng.ShareArtifact(r.Context(), id.String(), input)
	if err != nil {
		fail(w, err)
		return
	}
	out := s.shareView(r, sh, true)
	if token != "" {
		// The only time the link exists in full: only its hash is stored.
		u := s.publicURL.String() + "/s/" + token
		out.Url = &u
	}
	s.hub.Activity(r.Context(), "share", sh.ProjectID, "")
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) DeleteShare(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	if err := s.eng.RevokeShare(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ListSharedWithMe(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Q().SharedWith(r.Context(), userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, func(sh store.Share) api.Share { return s.shareView(r, sh, false) }))
}

// GetShareFile sends what was shared to the person it was shared with, or to
// whoever shared it. To anyone else the share does not exist.
func (s *Server) GetShareFile(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	sh, err := s.st.Q().Share(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	me := userOf(r)
	if sh.CreatedBy != me && (sh.GranteeUserID == nil || *sh.GranteeUserID != me) {
		fail(w, store.ErrNotFound)
		return
	}
	s.sendShare(w, r, sh, true)
}

func (s *Server) sendShare(w http.ResponseWriter, r *http.Request, sh store.Share, inApp bool) {
	raw, err := s.eng.SharedContent(r.Context(), sh)
	if errors.Is(err, engine.ErrTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "this file is too large to send")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	name := sh.Name
	if sh.Kind != "file" {
		name += ".md" // a working document is Markdown text
	}
	sendFile(w, name, raw, inApp)
}

// sendFile sends bytes an agent wrote. They are a download, so nothing an
// agent wrote runs as a page of this site. With inPlace, a PDF and a picture
// carry their type, so that this site's own pages can show them; what they
// are is read from the bytes, not from the name.
func sendFile(w http.ResponseWriter, name string, raw []byte, inPlace bool) {
	h := w.Header()
	disposition := "attachment"
	h.Set("Content-Type", "application/octet-stream")
	if inPlace {
		switch declared := view.MediaType("file", name); {
		case declared == "application/pdf" && bytes.HasPrefix(raw, []byte("%PDF-")):
			disposition = "inline"
			h.Set("Content-Type", "application/pdf")
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'")
		case strings.HasPrefix(declared, "image/") && pictureType(raw) != "":
			disposition = "inline"
			h.Set("Content-Type", pictureType(raw))
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		}
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": path.Base(name)}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Length", strconv.Itoa(len(raw)))
	w.Write(raw)
}

// pictureType is the type of a picture that cannot hold a script, from its
// first bytes, or "" for anything else.
func pictureType(raw []byte) string {
	if len(raw) >= 12 && string(raw[4:12]) == "ftypavif" {
		return "image/avif"
	}
	switch t := http.DetectContentType(raw); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon":
		return t
	}
	return ""
}

// --- the public link ---

// clientAddr is the address a request came from. Only Caddy reaches this
// process from outside, and it appends the address it saw to
// X-Forwarded-For, so the last entry is the one to trust.
func clientAddr(r *http.Request) string {
	addr := r.RemoteAddr
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		addr = strings.TrimSpace(parts[len(parts)-1])
	}
	// One IPv6 customer has a whole /64 to choose addresses from.
	if ip := net.ParseIP(addr); ip != nil && ip.To4() == nil {
		return ip.Mask(net.CIDRMask(64, 128)).String()
	}
	return addr
}

// PublicShare serves a shared link to anyone who holds it: a page that shows
// the file to a browser, the file itself to anything else, such as curl.
// Under /file it is always the file, for that page to show. No session is
// read: a link gives what it was made for and nothing else. Every failure
// reads the same, so a link that was revoked or never existed cannot be told
// from one another.
func (s *Server) PublicShare(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Vary", "Accept")
	gone := func() {
		if !s.links.allow(clientAddr(r)) {
			http.Error(w, "Too many requests. Try again in a minute.", http.StatusTooManyRequests)
			return
		}
		http.Error(w, "This link does not exist, or is no longer shared.", http.StatusNotFound)
	}
	token := r.PathValue("token")
	if len(token) < 20 || len(token) > 200 {
		gone()
		return
	}
	sh, err := s.st.Q().ShareByToken(r.Context(), secure.HashToken(token))
	if err != nil || sh.Mode != "link" || !sh.Live() {
		gone()
		return
	}
	raw, err := s.eng.SharedContent(r.Context(), sh)
	if err != nil {
		gone()
		return
	}
	forPage := strings.HasSuffix(r.URL.Path, "/file")
	if !forPage && strings.Contains(r.Header.Get("Accept"), "text/html") {
		s.webApp(w)
		return
	}
	name := sh.Name
	if sh.Kind != "file" {
		name += ".md"
	}
	sendFile(w, name, raw, forPage)
}

var _ = uuid.Nil
