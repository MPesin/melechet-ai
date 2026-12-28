package server

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"melechetai/api"
	"melechetai/internal/store"
)

// Every request that names a project, or something inside one, is checked
// here before its handler runs: the caller must be a member of that project.
// Handlers therefore never see an ID the caller may not use.

// pathKinds maps each path parameter of the API to the kind of thing it
// names. The thing's project is looked up and the caller's membership
// checked.
var pathKinds = map[string]string{
	"projectId":     "project",
	"ticketId":      "ticket",
	"briefId":       "brief",
	"proposalId":    "proposal",
	"scheduleId":    "schedule",
	"scheduleRunId": "schedule_run",
	"artifactId":    "artifact",
	"runId":         "run",
}

// uncheckedParams are path parameters that need no project lookup, each for
// the reason given. A parameter in neither list fails the API test, so a new
// route cannot ship without deciding how it is protected.
var uncheckedParams = map[string]string{
	"memoryId":       "always under projectId, and the query names the project too",
	"userId":         "under projectId the handler acts on that project's members only; under /admin the handler is for the admin only",
	"inviteId":       "under projectId the handler deletes only that project's invitation; under /invitations the handler serves only an invitation for the caller's own address",
	"notificationId": "the handler matches it against the caller's own notifications",
	"shareId":        "a share is for one person outside the project; the handlers serve it only to that person or its maker, and let only its maker, the project's owner or the admin stop it",
	"provider":       "names a model provider; the handlers act on the caller's own key for it",
	"slug":           "an agent belongs to a person, not a project; the handlers show only agents the caller may see (store.AgentFor) and let only its owner change one",
}

type accessKey struct{}

// access is what the check learned about the request.
type access struct{ projectID, role string }

// accessOf returns the project the request is about and the caller's role in
// it. Both are empty for a request that names no project.
func accessOf(r *http.Request) access {
	a, _ := r.Context().Value(accessKey{}).(access)
	return a
}

// authorize is run for every API operation, after the route has matched.
func (s *Server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, q := r.Context(), s.st.Q()
		var found access
		for param, kind := range pathKinds {
			id := r.PathValue(param)
			if id == "" {
				continue
			}
			if _, err := uuid.Parse(id); err != nil {
				writeError(w, http.StatusNotFound, "not found")
				return
			}
			projectID, err := q.ProjectOf(ctx, kind, id)
			if err != nil {
				fail(w, err)
				return
			}
			role, err := q.ProjectRole(ctx, userOf(r), projectID)
			if err != nil {
				fail(w, err) // not a member reads the same as not there
				return
			}
			found = access{projectID, role}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, accessKey{}, found)))
	})
}

// ownerOnly refuses a request from anyone but the project's owner.
func ownerOnly(w http.ResponseWriter, r *http.Request) bool {
	if accessOf(r).role == "owner" {
		return true
	}
	writeError(w, http.StatusForbidden, "only the project's owner can do that")
	return false
}

// adminOnly refuses a request from anyone but the platform's admin.
func (s *Server) adminOnly(w http.ResponseWriter, r *http.Request) bool {
	if u, err := s.st.Q().User(r.Context(), userOf(r)); err == nil && u.IsAdmin {
		return true
	}
	writeError(w, http.StatusForbidden, "only the platform's admin can do that")
	return false
}

// --- members ---

func (s *Server) memberViews(r *http.Request, projectID string) ([]api.Member, error) {
	rows, err := s.st.Q().Members(r.Context(), projectID)
	if err != nil {
		return nil, err
	}
	out := make([]api.Member, 0, len(rows))
	for _, m := range rows {
		v := api.Member{UserId: uuid.MustParse(m.UserID), Role: api.ProjectRole(m.Role), AddedAt: m.CreatedAt}
		if p, err := s.pii.Profile(r.Context(), "api:members", m.UserID); err == nil {
			v.Name, v.Email = p.Name, p.Email
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) ListMembers(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	out, err := s.memberViews(r, id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) RemoveMember(w http.ResponseWriter, r *http.Request, id api.ProjectId, userID openapi_types.UUID) {
	if userID.String() != userOf(r) && !ownerOnly(w, r) {
		return
	}
	// Leaving, and handing what they paid for here to the owner, happen
	// together: a person never keeps paying for a project they cannot see.
	var removed bool
	err := s.st.Tx(r.Context(), func(q store.Q) (err error) {
		if removed, err = q.RemoveMember(r.Context(), id.String(), userID.String()); err != nil || !removed {
			return err
		}
		return q.ClearPayer(r.Context(), id.String(), userID.String())
	})
	if err != nil {
		fail(w, err)
		return
	}
	if removed {
		s.eng.Kick()
	}
	if !removed {
		if role, err := s.st.Q().ProjectRole(r.Context(), userID.String(), id.String()); err == nil && role == "owner" {
			writeError(w, http.StatusForbidden, "the owner cannot leave their own project")
			return
		}
		fail(w, store.ErrNotFound)
		return
	}
	s.hub.Activity(r.Context(), "project", id.String(), "")
	w.WriteHeader(http.StatusNoContent)
}
