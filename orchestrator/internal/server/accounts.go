package server

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/store"
	"melechetai/internal/view"
)

// --- invitations: a person joins a project by accepting one ---

func (s *Server) inviteViews(r *http.Request, projectID string) ([]api.Invite, error) {
	rows, err := s.st.Q().Invites(r.Context(), projectID)
	if err != nil {
		return nil, err
	}
	return list(rows, func(i store.Invite) api.Invite {
		return api.Invite{Id: view.ID(i.ID), Email: i.Email, CreatedAt: i.CreatedAt}
	}), nil
}

func (s *Server) ListInvites(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	if !ownerOnly(w, r) {
		return
	}
	out, err := s.inviteViews(r, id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateInvite invites an email address. The answer is the same whether or
// not anyone has an account with that address: inviting must not be a way to
// find out who uses the platform.
func (s *Server) CreateInvite(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	if !ownerOnly(w, r) {
		return
	}
	in, ok := decode[api.InviteCreate](w, r)
	if !ok {
		return
	}
	ctx, q := r.Context(), s.st.Q()
	email := normEmail(in.Email)
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "write the email address the person signs in with")
		return
	}
	members, err := q.MemberCount(ctx, id.String())
	if err != nil {
		fail(w, err)
		return
	}
	pending, err := q.Invites(ctx, id.String())
	if err != nil {
		fail(w, err)
		return
	}
	if members+len(pending) >= engine.MaxMembersPerProject {
		writeError(w, http.StatusBadRequest, "this project already has as many people and invitations as a project may have")
		return
	}
	// A briefing that covers all the owner's projects is posted in this
	// project's chat, where a new person would read it.
	if n, err := q.AllProjectsSchedules(ctx, id.String()); err != nil {
		fail(w, err)
		return
	} else if n > 0 {
		writeError(w, http.StatusConflict, "a briefing in this project covers all your projects; set it to cover only this project first. Briefings already in this project's chat stay there, where the new person can read them")
		return
	}
	fresh, err := q.AddInvite(ctx, id.String(), email, userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	// If someone has that address, they are told: once, for a new
	// invitation, and after this request has been answered, so that neither
	// repeating it nor timing it says whether anyone has.
	if fresh {
		inviter, projectID, bg := s.nameOf(r, userOf(r)), id.String(), context.WithoutCancel(ctx)
		go func() {
			userID, err := s.pii.UserByEmail(bg, email)
			if err != nil {
				return
			}
			if _, err := s.st.Q().ProjectRole(bg, userID, projectID); err == nil {
				return // already in the project
			}
			p, _ := s.st.Q().Project(bg, projectID)
			s.eng.NotifyUser(bg, userID, "/", "invite", "You are invited to a project",
				inviter+" invited you to the project "+p.Name+". Accept or decline on the Projects page.")
		}()
	}
	s.hub.Activity(ctx, "project", id.String(), "")
	out, err := s.inviteViews(r, id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) DeleteInvite(w http.ResponseWriter, r *http.Request, id api.ProjectId, inviteID openapi_types.UUID) {
	if !ownerOnly(w, r) {
		return
	}
	found, err := s.st.Q().DeleteInvite(r.Context(), inviteID.String(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	if !found {
		fail(w, store.ErrNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// myInvite returns an invitation only if it is for the caller's own address.
func (s *Server) myInvite(r *http.Request, inviteID string) (store.Invite, error) {
	mine, err := s.pii.EmailHashOf(r.Context(), userOf(r))
	if err != nil || len(mine) == 0 {
		return store.Invite{}, store.ErrNotFound
	}
	// Only what the person is shown can be answered: not one they declined,
	// and not one from an owner whose account is closed.
	rows, err := s.st.Q().InvitesFor(r.Context(), mine)
	if err != nil {
		return store.Invite{}, err
	}
	for _, inv := range rows {
		if inv.ID == inviteID && bytes.Equal(mine, inv.EmailHash) {
			return inv, nil
		}
	}
	return store.Invite{}, store.ErrNotFound
}

func (s *Server) ListMyInvitations(w http.ResponseWriter, r *http.Request) {
	out := []api.Invitation{}
	if mine, err := s.pii.EmailHashOf(r.Context(), userOf(r)); err == nil {
		rows, err := s.st.Q().InvitesFor(r.Context(), mine)
		if err != nil {
			fail(w, err)
			return
		}
		for _, i := range rows {
			out = append(out, api.Invitation{Id: view.ID(i.ID), ProjectName: i.ProjectName, InvitedBy: s.nameOf(r, i.InvitedBy), CreatedAt: i.CreatedAt})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) AcceptInvitation(w http.ResponseWriter, r *http.Request, inviteID openapi_types.UUID) {
	inv, err := s.myInvite(r, inviteID.String())
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	err = s.st.Tx(ctx, func(q store.Q) error {
		if n, err := q.MemberCount(ctx, inv.ProjectID); err != nil {
			return err
		} else if n >= engine.MaxMembersPerProject {
			return engine.Invalid("this project already has as many people as a project may have")
		}
		// The rule that held when the invitation was made must still hold.
		if n, err := q.AllProjectsSchedules(ctx, inv.ProjectID); err != nil {
			return err
		} else if n > 0 {
			return engine.Invalid("this invitation cannot be accepted right now. Ask the person who invited you")
		}
		// Taking the invitation is what lets the person in: if the owner
		// withdrew it a moment ago, there is nothing to take.
		if taken, err := q.DeleteInvite(ctx, inv.ID, ""); err != nil {
			return err
		} else if !taken {
			return store.ErrNotFound
		}
		return q.AddMember(ctx, inv.ProjectID, userOf(r), inv.InvitedBy)
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.hub.Activity(ctx, "project", inv.ProjectID, "")
	p, err := s.st.Q().ProjectFor(ctx, userOf(r), inv.ProjectID)
	if err != nil {
		fail(w, err)
		return
	}
	s.writeProject(w, r, http.StatusOK, p)
}

func (s *Server) DeclineInvitation(w http.ResponseWriter, r *http.Request, inviteID openapi_types.UUID) {
	inv, err := s.myInvite(r, inviteID.String())
	if err != nil {
		fail(w, err)
		return
	}
	// Nothing the owner can see changes.
	if err := s.st.Q().DeclineInvite(r.Context(), inv.ID); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- deleting one's own account ---

func (s *Server) DeleteMe(w http.ResponseWriter, r *http.Request) {
	in, ok := decode[api.AccountDelete](w, r)
	if !ok {
		return
	}
	p, err := s.pii.Profile(r.Context(), "api:me", userOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	// Typing one's own address is the confirmation: this cannot be undone.
	if p.Email == "" {
		writeError(w, http.StatusBadRequest, "your account has no email address to confirm with; ask the platform's admin to remove it")
		return
	}
	if !strings.EqualFold(strings.TrimSpace(in.Email), p.Email) {
		writeError(w, http.StatusBadRequest, "type your own email address to confirm")
		return
	}
	if err := s.eng.DeleteAccount(r.Context(), userOf(r)); err != nil {
		fail(w, err)
		return
	}
	setCookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// --- the admin: who is here, what is shared, whether sign-up is open ---

func (s *Server) ListAccounts(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	rows, err := s.st.Q().Accounts(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, func(a store.Account) api.Account {
		out := api.Account{Id: view.ID(a.ID), Status: api.AccountStatus(a.Status), IsAdmin: a.IsAdmin, CreatedAt: a.CreatedAt,
			Projects: a.Projects, LiveRuns: a.LiveRuns, PaidMonthUsd: a.PaidMonth, WorkerHoursMonth: a.DiskRuns, LiveShares: a.LiveShares}
		if p, err := s.pii.Profile(r.Context(), "api:admin", a.ID); err == nil {
			out.Name, out.Email = p.Name, p.Email
		}
		return out
	}))
}

func (s *Server) setSuspended(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, suspend bool) {
	if !s.adminOnly(w, r) {
		return
	}
	if err := s.eng.SuspendUser(r.Context(), id.String(), suspend); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) SuspendAccount(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	s.setSuspended(w, r, id, true)
}

func (s *Server) RestoreAccount(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	s.setSuspended(w, r, id, false)
}

func (s *Server) ListAllShares(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	rows, err := s.st.Q().AllShares(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	// The admin sees what is shared and by whom, to act on a complaint; not
	// who it is shared with, and not its content.
	writeJSON(w, http.StatusOK, list(rows, func(sh store.Share) api.Share {
		out := s.shareView(r, sh, false)
		return out
	}))
}

func (s *Server) platformSettings(r *http.Request) api.PlatformSettings {
	email, google := s.auth.emailReady(), s.auth.googleReady()
	return api.PlatformSettings{SignupOpen: s.auth.signupOpen(r.Context()), EmailReady: &email, GoogleReady: &google}
}

func (s *Server) GetPlatformSettings(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.platformSettings(r))
}

func (s *Server) UpdatePlatformSettings(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	in, ok := decode[api.PlatformSettings](w, r)
	if !ok {
		return
	}
	value := "closed"
	if in.SignupOpen {
		value = "open"
	}
	if err := s.st.Q().SetSetting(r.Context(), "signup", value); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.platformSettings(r))
}

var _ = uuid.Nil
