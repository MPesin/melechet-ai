package engine

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"melechetai/internal/store"
)

// Suspending and deleting accounts. Both stop the person's work at once:
// nothing more runs on their key or in their projects.

// stopRunsOf stops every live run that an account pays for or that works in
// one of its projects. The account is already marked, so the scheduler
// starts nothing new for it; waiting for the scheduler's lock once makes
// sure a start that was under way is in the list too.
//
// A run is ended as failed for this reason, not as cancelled: the workflow
// then counts no attempt and pauses the ticket, and the work goes on by
// itself when the account is restored.
func (e *Engine) stopRunsOf(ctx context.Context, userID, why string) {
	ctx = context.WithoutCancel(ctx) // finish, also if whoever asked has gone
	e.mu.Lock()
	//lint:ignore SA2001 only waiting for a start that is under way
	e.mu.Unlock()
	q := e.st.Q()
	live, err := q.LiveRuns(ctx)
	if err != nil {
		slog.Error("stop an account's runs", "user", userID, "err", err)
		return
	}
	for _, r := range live {
		p, perr := q.Project(ctx, r.ProjectID)
		payer, _ := q.Payer(ctx, "run", r.ID)
		if payer == userID || (perr == nil && p.OwnerUserID == userID) {
			if r.ContainerID != nil {
				_ = e.docker.Remove(ctx, *r.ContainerID)
			}
			e.Finish(ctx, r.ID, store.RunResult{Status: "failed", Error: why})
		}
	}
}

// SuspendUser closes an account without deleting anything: its sessions end,
// its runs stop, work its key pays for pauses and its links stop working,
// until the admin restores it. The admin cannot be suspended.
func (e *Engine) SuspendUser(ctx context.Context, userID string, suspend bool) error {
	q := e.st.Q()
	u, err := q.User(ctx, userID)
	if err != nil {
		return err
	}
	if u.IsAdmin {
		return invalid("the platform's admin cannot be suspended")
	}
	status := "active"
	if suspend {
		status = "suspended"
	}
	if err := q.SetUserStatus(ctx, userID, status); err != nil {
		return err
	}
	slog.Info("account status changed", "user", userID, "status", status)
	if suspend {
		_ = q.DeletePushSubscriptions(ctx, userID)
		e.stopRunsOf(ctx, userID, "stopped: the account that pays for or owns this work was suspended")
	}
	e.forgetKeys(userID)
	e.Kick()
	return nil
}

// DeleteAccount removes an account with everything that belongs to it, in
// the database and on disk: its projects and their repositories, its API key
// and profile. It cannot be undone. The admin's account cannot be deleted.
func (e *Engine) DeleteAccount(ctx context.Context, userID string) error {
	q := e.st.Q()
	u, err := q.User(ctx, userID)
	if err != nil {
		return err
	}
	if u.IsAdmin {
		return invalid("the admin's account runs the platform and cannot be deleted")
	}
	ctx = context.WithoutCancel(ctx) // once begun, it is finished
	// Whose key takes over what this account was paying for elsewhere.
	inherits, _ := q.PayingFor(ctx, userID)
	name := e.nameOf(ctx, userID)
	// Nothing new starts while it goes, and what runs is stopped first.
	if err := q.SetUserStatus(ctx, userID, "suspended"); err != nil {
		return err
	}
	done := false
	defer func() {
		if !done { // it did not happen: the person keeps a working account
			_ = q.SetUserStatus(ctx, userID, "active")
		}
	}()
	e.stopRunsOf(ctx, userID, "stopped: the account that pays for or owns this work was deleted")

	projects, err := q.OwnedProjectIDs(ctx, userID)
	if err != nil {
		return err
	}
	var dirs []string
	for _, p := range projects {
		dirs = append(dirs, filepath.Join(e.cfg.DataDir, "projects", p))
		tickets, err := q.ProjectTicketIDs(ctx, p)
		if err != nil {
			return err
		}
		for _, t := range tickets {
			dirs = append(dirs, filepath.Join(e.cfg.DataDir, "work", t))
		}
	}
	e.mu.Lock()
	err = e.st.Tx(ctx, func(tx store.Q) error { return tx.DeleteUser(ctx, userID) })
	e.mu.Unlock()
	if err != nil {
		return err
	}
	done = true
	// The key and the profile live in the other database.
	for attempt := 1; ; attempt++ {
		err := e.pii.DeleteUser(ctx, userID)
		if err == nil {
			break
		}
		slog.Error("delete an account's key and profile", "user", userID, "attempt", attempt, "err", err)
		if attempt == 3 {
			break
		}
		time.Sleep(time.Second)
	}
	for _, h := range inherits {
		e.notify.NotifyUser(ctx, h.OwnerUserID, "/projects/"+h.ProjectID, "key", name+" deleted their account",
			"What "+name+" was paying for in your project "+h.ProjectName+" is paid with your API key from now on.")
	}
	e.forgetKeys(userID)
	e.names.Delete(userID)
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil {
			slog.Error("delete an account's files", "dir", d, "err", err)
		}
	}
	slog.Info("account deleted", "user", userID, "projects", len(projects))
	return nil
}
