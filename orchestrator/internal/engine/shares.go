package engine

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"melechetai/internal/secure"
	"melechetai/internal/store"
	"melechetai/internal/view"
)

// Sharing. An artifact is seen only by the people of its project. The
// project's owner, and nobody else, may share one: with a named person, who
// then finds it under "Shared with me", or through a link that anyone
// holding it can open without signing in.
//
// A share is fixed when it is made, and it is what the owner was looking at.
// Text (a document, or a text file) is kept as a copy of exactly what the
// artifact showed. A file that is not text (a PDF, an image) is shown to the
// owner from the repository, so it is served from the commit that was
// current. Either way, what agents do to the project later changes nothing.

// maxSharesPerProject bounds how many shares of a project give access at once.
const maxSharesPerProject = 200

// ShareInput says how to share an artifact.
type ShareInput struct {
	Mode          string // "user" or "link"
	GranteeUserID string // mode user
	ExpiresInDays int    // 0: until it is revoked
}

// ShareArtifact shares an artifact. For a link, token is the secret part of
// its address: it is returned once and only its hash is kept.
func (e *Engine) ShareArtifact(ctx context.Context, artifactID string, in ShareInput) (share store.Share, token string, err error) {
	q := e.st.Q()
	a, err := q.ArtifactRef(ctx, artifactID)
	if err != nil {
		return share, "", err
	}
	if err := e.ownerActs(ctx, a.ProjectID); err != nil {
		return share, "", err
	}
	if n, err := q.LiveShares(ctx, a.ProjectID); err != nil {
		return share, "", err
	} else if n >= maxSharesPerProject {
		return share, "", invalid("this project already shares %d things, the most a project may. Stop sharing something first", n)
	}
	n := store.NewShare{ProjectID: a.ProjectID, CreatedBy: actorOf(ctx), Kind: a.Kind, Name: a.Name, Mode: in.Mode, TicketID: a.TicketID}
	if err := ValidShareDays(in.ExpiresInDays); err != nil {
		return share, "", err
	}
	_ = q.PruneShares(ctx, a.ProjectID)
	if in.ExpiresInDays > 0 {
		at := time.Now().Add(time.Duration(in.ExpiresInDays) * 24 * time.Hour)
		n.ExpiresAt = &at
	}
	if a.Kind == "file" && !fileIsText(a) {
		// Not text: the owner sees it from the repository, as it is on main
		// now. From here on, that same version.
		sha, err := git(ctx, e.repoPath(a.ProjectID), "rev-parse", "--verify", "main^{commit}")
		if err != nil {
			return share, "", store.ErrNotFound
		}
		if _, err := e.FileAt(ctx, a.ProjectID, sha, a.Name); errors.Is(err, ErrTooLarge) {
			return share, "", invalid("this file is larger than %d MB, too large to share", view.MaxFileBytes>>20)
		} else if err != nil {
			return share, "", invalid("this file is no longer in the project, so it cannot be shared")
		}
		n.CommitSHA = sha
	} else {
		n.Content = &a.Content
	}
	switch in.Mode {
	case "user":
		if in.GranteeUserID == "" || in.GranteeUserID == n.CreatedBy {
			return share, "", invalid("name another person to share with")
		}
		n.GranteeUserID = &in.GranteeUserID
		// Sharing the same thing with the same person again changes nothing.
		if had, err := q.ShareWith(ctx, a, in.GranteeUserID); err == nil {
			return had, "", nil
		}
	case "link":
		token = secure.NewToken()
		n.TokenHash = secure.HashToken(token)
	default:
		return share, "", invalid("share with a person, or make a link")
	}
	// One notification a day from a project to a person is enough to tell
	// them; more would be a way to pester someone who did not ask.
	told := true
	if in.Mode == "user" {
		told, _ = q.SharedLately(ctx, a.ProjectID, in.GranteeUserID)
	}
	share, err = q.AddShare(ctx, n)
	if err != nil {
		return share, "", err
	}
	if in.Mode == "user" && !told {
		e.notify.NotifyUser(ctx, in.GranteeUserID, "/shared", "share", "Shared with you: "+a.Name,
			e.nameOf(ctx, n.CreatedBy)+" shared \""+a.Name+"\" from the project "+share.ProjectName+" with you.")
	}
	return share, token, nil
}

// ValidShareDays is ErrInvalid for a length of time a share cannot have.
func ValidShareDays(days int) error {
	if days < 0 || days > 3650 {
		return invalid("a share can last between 1 and 3650 days, or until you stop it")
	}
	return nil
}

// fileIsText reports whether a file artifact holds the file's own text. A
// PDF or a picture, and a file too large or not text, hold only a note in its place.
func fileIsText(a store.ArtifactRef) bool {
	note, _ := view.NotShown("file", a.Content)
	return view.MediaType("file", a.Name) == "" && note == ""
}

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// FileAt returns a file as it was at one commit of a project's repository.
func (e *Engine) FileAt(ctx context.Context, projectID, sha, path string) ([]byte, error) {
	if !commitSHA.MatchString(sha) {
		return nil, store.ErrNotFound
	}
	repo := e.repoPath(projectID)
	size, err := git(ctx, repo, "cat-file", "-s", sha+":"+path)
	if err != nil {
		return nil, store.ErrNotFound
	}
	if n, _ := strconv.Atoi(size); n > view.MaxFileBytes {
		return nil, ErrTooLarge
	}
	raw, err := exec.CommandContext(ctx, "git", "-C", repo, "show", sha+":"+path).Output()
	if err != nil {
		return nil, store.ErrNotFound
	}
	return raw, nil
}

// SharedContent returns what a share shows: the file at its commit, or the
// document's text. The caller has already decided the reader may see it.
func (e *Engine) SharedContent(ctx context.Context, s store.Share) ([]byte, error) {
	if !s.Live() {
		return nil, store.ErrNotFound
	}
	// Nothing a suspended account shared can be opened.
	if u, err := e.st.Q().User(ctx, s.CreatedBy); err != nil || u.Status != "active" {
		return nil, store.ErrNotFound
	}
	if s.CommitSHA != "" {
		return e.FileAt(ctx, s.ProjectID, s.CommitSHA, s.Name)
	}
	text, err := e.st.Q().ShareContent(ctx, s.ID)
	return []byte(text), err
}

// RevokeShare stops a share. Its maker, the project's owner and the
// platform's admin may; to anyone else it does not exist.
func (e *Engine) RevokeShare(ctx context.Context, shareID string) error {
	q := e.st.Q()
	s, err := q.Share(ctx, shareID)
	if err != nil {
		return err
	}
	actor := actorOf(ctx)
	if s.CreatedBy != actor && e.ownerActs(ctx, s.ProjectID) != nil {
		if u, err := q.User(ctx, actor); err != nil || !u.IsAdmin {
			return store.ErrNotFound
		}
	}
	if _, err := q.RevokeShare(ctx, shareID); err != nil {
		return err
	}
	e.hub.Activity(ctx, "share", s.ProjectID, "")
	return nil
}
