package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"melechetai/internal/store"
)

// platformEmail marks the commits the platform makes itself.
const platformEmail = "platform@agents.local"

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Melechet AI", "GIT_AUTHOR_EMAIL="+platformEmail,
		"GIT_COMMITTER_NAME=Melechet AI", "GIT_COMMITTER_EMAIL="+platformEmail,
		"GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// importRepo clones a repository a person named. The address is theirs to
// choose, and this process sits on the networks of the database and the
// sign-in service, so the clone is held to what a worker's web traffic is:
// a public address on the web port, and no other. It is also bounded in
// time and size.
func (e *Engine) importRepo(ctx context.Context, gitURL, repo string) error {
	u, err := url.Parse(gitURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("git_url must be an https:// address without a user name or password")
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("git_url must use the standard https port")
	}
	host := u.Hostname()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("%s could not be found", host)
	}
	for _, ip := range ips {
		if !publicIP(ip.IP) {
			return fmt.Errorf("%s is not a public address", host)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	// git connects to the address that was just checked, and to no other:
	// the name is not looked up again, redirects are not followed, and only
	// https is spoken. A transfer that crawls is given up.
	cmd := exec.CommandContext(ctx, "git",
		"-c", "http.curloptResolve="+host+":443:"+ips[0].IP.String(),
		"-c", "http.followRedirects=false",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always",
		"-c", "credential.helper=",
		"-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=30",
		"clone", "--bare", "--no-recurse-submodules", "--", gitURL, repo)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// git downloads in child processes. They are stopped with it: the whole
	// process group is killed, and its output is not waited for beyond that.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out

	// The size is watched while the copy runs, not after: a server may send
	// without end, and the disk holds everyone's repositories.
	limit, tooBig := e.cfg.MaxRepoBytes, false
	watching := make(chan struct{})
	go func() {
		defer close(watching)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if limit > 0 && dirSize(repo) > limit {
					tooBig = true
					cancel()
					return
				}
			}
		}
	}()
	err = cmd.Run()
	timedOut := ctx.Err() == context.DeadlineExceeded
	cancel()
	<-watching
	switch {
	case tooBig || (err == nil && limit > 0 && dirSize(repo) > limit):
		return fmt.Errorf("the repository is larger than %d MB, the largest that can be imported", limit>>20)
	case timedOut:
		return fmt.Errorf("the repository took longer than five minutes to copy")
	case err != nil:
		// What git and curl say names paths and addresses on this host, and
		// would tell a prober what answered where. It goes to the log only.
		slog.Warn("repository import failed", "host", host, "err", err, "output", clip(out.String(), 500))
		return fmt.Errorf("the repository could not be copied from %s. Check that the address is a public git repository that needs no password", host)
	}
	return nil
}

func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func (e *Engine) repoPath(projectID string) string {
	return filepath.Join(e.cfg.DataDir, "projects", projectID, "repo.git")
}

func (e *Engine) workPath(ticketID, name string) string {
	return filepath.Join(e.cfg.DataDir, "work", ticketID, name)
}

// InitRepo creates the project's repository: imported from gitURL, or new
// with a first commit so every clone has a main branch.
func (e *Engine) InitRepo(ctx context.Context, projectID, name, gitURL string) error {
	repo := e.repoPath(projectID)
	if err := os.MkdirAll(filepath.Dir(repo), 0o755); err != nil {
		return err
	}
	if gitURL != "" {
		if err := e.importRepo(ctx, gitURL, repo); err != nil {
			_ = os.RemoveAll(repo)
			return err
		}
		// Whatever the source calls its default branch, the platform works on main.
		if head, err := git(ctx, repo, "symbolic-ref", "--short", "HEAD"); err == nil && head != "main" {
			if _, err := git(ctx, repo, "branch", "-m", head, "main"); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := git(ctx, "", "init", "--bare", "--initial-branch=main", repo); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(repo), "init-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if _, err := git(ctx, "", "clone", repo, tmp); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "README.md"), []byte("# "+name+"\n"), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"checkout", "-b", "main"}, {"add", "-A"}, {"commit", "-m", "Initial commit"}, {"push", "origin", "main"}} {
		if _, err := git(ctx, tmp, args...); err != nil {
			return err
		}
	}
	return nil
}

const maxDeliverableBytes = 1 << 20

// recordDeliverables stores, as "file" artifacts of the ticket, the files a
// merged task added or changed, so the customer can open what the agents made
// without a git client. Content is the file as it is on main now.
func (e *Engine) recordDeliverables(ctx context.Context, projectID, ticketID string, k store.Task) error {
	return e.mergedFiles(ctx, projectID, k.HeadSHA, func(path, content string) error {
		return e.st.Q().SetFileArtifact(ctx, ticketID, &k.ID, path, content)
	})
}

// mergedFiles calls save with each file that the merge of head into main
// added or changed, and its content on main now.
func (e *Engine) mergedFiles(ctx context.Context, projectID, head string, save func(path, content string) error) error {
	repo := e.repoPath(projectID)
	merges, err := git(ctx, repo, "log", "--merges", "--first-parent", "--format=%H %P", "main")
	if err != nil {
		return err
	}
	merge := ""
	for _, line := range strings.Split(merges, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[2] == head {
			merge = f[0]
			break
		}
	}
	if merge == "" {
		return fmt.Errorf("no merge commit on main for %s", head)
	}
	names, err := git(ctx, repo, "diff", "--no-renames", "--diff-filter=AM", "--name-only", "-z", merge+"^1", merge)
	if err != nil {
		return err
	}
	for _, path := range strings.Split(names, "\x00") {
		if path == "" {
			continue
		}
		size, err := git(ctx, repo, "cat-file", "-s", "main:"+path)
		if err != nil {
			continue // removed again by later work
		}
		content := ""
		if n, _ := strconv.Atoi(size); n > maxDeliverableBytes {
			content = fmt.Sprintf("(This file is %d KB, too large to show here. It is in the project repository.)", n/1024)
		} else {
			raw, err := exec.CommandContext(ctx, "git", "-C", repo, "show", "main:"+path).Output()
			if err != nil {
				continue
			}
			if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
				content = fmt.Sprintf("(Binary file, %d bytes. It is in the project repository.)", len(raw))
			} else {
				content = string(raw)
			}
		}
		if err := save(path, content); err != nil {
			return err
		}
	}
	return nil
}

// maxFileBytes bounds a file served to the customer straight from the repository.
const maxFileBytes = 50 << 20

// ErrTooLarge is returned for a file too large to serve.
var ErrTooLarge = errors.New("file too large")

// File returns a file as it is on the project's main branch now. It returns
// store.ErrNotFound if the file is no longer there.
func (e *Engine) File(ctx context.Context, projectID, path string) ([]byte, error) {
	repo := e.repoPath(projectID)
	size, err := git(ctx, repo, "cat-file", "-s", "main:"+path)
	if err != nil {
		return nil, store.ErrNotFound
	}
	if n, _ := strconv.Atoi(size); n > maxFileBytes {
		return nil, ErrTooLarge
	}
	raw, err := exec.CommandContext(ctx, "git", "-C", repo, "show", "main:"+path).Output()
	if err != nil {
		return nil, store.ErrNotFound
	}
	return raw, nil
}

// backfillDeliverables records files for work merged before the platform kept them.
func (e *Engine) backfillDeliverables(ctx context.Context) {
	tasks, err := e.st.Q().DoneTasksWithoutFiles(ctx)
	if err != nil {
		slog.Warn("backfill deliverables", "err", err)
		return
	}
	for _, k := range tasks {
		t, err := e.st.Q().Ticket(ctx, k.TicketID)
		if err != nil {
			continue
		}
		if err := e.recordDeliverables(ctx, t.ProjectID, t.ID, k); err != nil {
			slog.Warn("backfill deliverables", "task", k.Key, "err", err)
		}
	}
}

// freshClone replaces dir with a new clone of the project's main branch.
func (e *Engine) freshClone(ctx context.Context, projectID, dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	_, err := git(ctx, "", "clone", "--branch", "main", e.repoPath(projectID), dir)
	return err
}

// commitAll commits anything the agent left uncommitted, so no work is lost.
func commitAll(ctx context.Context, dir, message string) error {
	status, err := git(ctx, dir, "status", "--porcelain")
	if err != nil || status == "" {
		return err
	}
	if _, err := git(ctx, dir, "add", "-A"); err != nil {
		return err
	}
	_, err = git(ctx, dir, "commit", "-m", message)
	return err
}
