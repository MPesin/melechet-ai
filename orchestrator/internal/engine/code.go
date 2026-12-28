package engine

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// A project's code comes in and goes out through git's own protocol over
// https: a person clones the project, or pushes a folder of theirs or a
// private repository to it, with the git on their own computer. Nothing here
// ever needs their password for another site, or fetches from it.
//
// The people's side of it, who may do what, is in server/code.go.

// The two services of the protocol.
const (
	GitFetch = "git-upload-pack"
	GitPush  = "git-receive-pack"
)

//go:embed pre-receive.sh
var preReceive []byte

// hooksDir writes the hook that checks pushes to a directory of its own.
func hooksDir() (string, error) {
	dir, err := os.MkdirTemp("", "git-hooks-")
	if err != nil {
		return "", err
	}
	return dir, os.WriteFile(filepath.Join(dir, "pre-receive"), preReceive, 0o700)
}

// Replaceable reports whether a push may put other history in place of what
// the repository has: only while that is nothing but the platform's own first
// commit and no work was asked for. That is how existing code is brought in.
func (e *Engine) Replaceable(ctx context.Context, projectID string) (bool, error) {
	if has, err := e.st.Q().HasTickets(ctx, projectID); err != nil || has {
		return false, err
	}
	commits, err := git(ctx, e.repoPath(projectID), "log", "--max-count=2", "--format=%ae", "main")
	return commits == platformEmail, err
}

// ServeGit runs one exchange of a git client with a project's repository.
// With in nil it is the first one, in which the repository says what it has.
func (e *Engine) ServeGit(ctx context.Context, projectID, service, protocol string, in io.Reader, out io.Writer) error {
	repo := e.repoPath(projectID)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{}
	env := append(os.Environ(), "GIT_PROTOCOL="+protocol)
	command := "upload-pack"
	if service == GitPush {
		command = "receive-pack"
		hooks, err := e.pushHooks()
		if err != nil {
			return err
		}
		args = append(args, "-c", "core.hooksPath="+hooks, "-c", "receive.fsckObjects=true", "-c", "receive.autogc=false")
		if limit := e.cfg.MaxRepoBytes; limit > 0 {
			args = append(args, "-c", "receive.maxInputSize="+strconv.FormatInt(max(limit-dirSize(repo), 1), 10))
		}
		if ok, err := e.Replaceable(ctx, projectID); err != nil {
			return err
		} else if ok {
			env = append(env, "MAY_REPLACE=1")
		}
	}
	args = append(args, command, "--stateless-rpc")
	if in == nil {
		args = append(args, "--http-backend-info-refs")
	}
	before := ""
	if service == GitPush && in != nil {
		before, _ = git(ctx, repo, "rev-parse", "main")
	}
	cmd := exec.CommandContext(ctx, "git", append(args, repo)...)
	cmd.Env, cmd.Stdin, cmd.Stdout = env, in, out
	var problems bytes.Buffer
	cmd.Stderr = &problems
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if before != "" {
		if now, _ := git(ctx, repo, "rev-parse", "main"); now != before {
			e.hub.Activity(context.WithoutCancel(ctx), "files", projectID, "")
		}
	}
	if err != nil {
		return fmt.Errorf("git %s: %w: %s", command, err, clip(problems.String(), 300))
	}
	return nil
}

// Archive writes the files of the project's main branch as a zip file, in a
// folder of the given name.
func (e *Engine) Archive(ctx context.Context, projectID, name string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, "git", "-C", e.repoPath(projectID), "archive", "--format=zip", "--prefix="+name+"/", "main")
	cmd.Stdout = out
	return cmd.Run()
}

// mainMoved reports whether the project's main has commits a clone lacks:
// someone pushed since it was made, and the merge has to be done again.
func (e *Engine) mainMoved(ctx context.Context, projectID, dir string) bool {
	if _, err := git(ctx, dir, "fetch", e.repoPath(projectID), "main"); err != nil {
		return false
	}
	_, err := git(ctx, dir, "merge-base", "--is-ancestor", "FETCH_HEAD", "HEAD")
	return err != nil
}
