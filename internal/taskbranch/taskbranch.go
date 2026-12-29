// Package taskbranch finds or makes the Task Branch of a Task, with a short name that a person can read.
package taskbranch

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
)

const (
	prefix     = "orka/"
	maxSlug    = 40
	localRefs  = "refs/heads/"
	originRefs = "refs/remotes/origin/"
)

var pushLimit = time.Minute

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Name gives the Task Branch name of a Task that has no branch yet.
func Name(owner task.Task) string {
	if !isNumber(owner.ID) {
		return prefix + owner.ID
	}
	if slug := slugOf(owner.Title); slug != "" {
		return prefix + owner.ID + "-" + slug
	}
	return prefix + owner.ID
}

// Ensure finds the Task Branch of a Task, or makes it from the Base Branch, and gives its name.
func Ensure(projectFolder, base string, owner task.Task) (string, error) {
	ref, err := find(projectFolder, owner.ID)
	if err != nil {
		return "", err
	}
	if name, isLocal := strings.CutPrefix(ref, localRefs); isLocal {
		return checked(name)
	}
	if name, isOrigin := strings.CutPrefix(ref, originRefs); isOrigin {
		if _, err := checked(name); err != nil {
			return "", err
		}
		_, err := gittrack.Run(projectFolder, "branch", "--track", name, ref)
		return name, err
	}

	name, err := checked(Name(owner))
	if err != nil {
		return "", err
	}
	start := originRefs + base
	if _, err := gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", start+"^{commit}"); err != nil {
		start = localRefs + base
	}
	_, err = gittrack.Run(projectFolder, "branch", "--no-track", name, start)
	return name, err
}

// find gives the full ref of the branch that already belongs to a Task, local before origin, or "" if there is none.
// A Task keeps its first name, so a new title does not give it a second branch.
func find(projectFolder, id string) (string, error) {
	output, err := gittrack.Run(projectFolder, "for-each-ref", "--format=%(refname)", localRefs+prefix, originRefs+prefix)
	if err != nil {
		return "", err
	}
	for ref := range strings.Lines(output) {
		ref = strings.TrimSpace(ref)
		name := strings.TrimPrefix(strings.TrimPrefix(ref, localRefs), originRefs)
		if belongsTo(name, id) {
			return ref, nil
		}
	}
	return "", nil
}

// belongsTo reports whether a branch name is the Task Branch of the Task. The hyphen stops Task 3 from taking orka/30-x.
func belongsTo(name, id string) bool {
	if name == prefix+id {
		return true
	}
	return isNumber(id) && strings.HasPrefix(name, prefix+id+"-")
}

// slugOf gives the title in lower case, with a hyphen for each run of other characters, cut at a hyphen near maxSlug.
func slugOf(title string) string {
	slug := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) <= maxSlug {
		return slug
	}
	if cut := strings.LastIndex(slug[:maxSlug+1], "-"); cut > 0 {
		return slug[:cut]
	}
	return slug[:maxSlug]
}

// isNumber reports whether a Task ID is a number, such as a GitHub issue number.
func isNumber(id string) bool {
	_, err := strconv.Atoi(id)
	return err == nil
}

// checked gives the name if orka can put it into a prompt, because a branch from origin can have any name.
func checked(name string) (string, error) {
	if err := settings.CheckBranchName(name); err != nil {
		return "", fmt.Errorf("the Task Branch: %w", err)
	}
	return name, nil
}

// Push pushes the Task Branch to origin, if the repo has origin. The push is a fast-forward, because a join only adds commits.
// The loop waits for the push, so the push never asks for a password and gives up after pushLimit.
func Push(projectFolder, name string) error {
	remotes, err := gittrack.Run(projectFolder, "remote")
	if err != nil || !slices.Contains(strings.Fields(remotes), "origin") {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushLimit)
	defer cancel()
	push := gittrack.CommandContext(ctx, projectFolder, "push", "--quiet", "origin", localRefs+name+":"+localRefs+name)
	// GIT_TERMINAL_PROMPT stops only the HTTPS prompt. ssh asks on /dev/tty, which is orka's own terminal.
	push.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND="+batchSSH(projectFolder))
	// When git is killed, ssh can still hold the output pipe open.
	push.WaitDelay = time.Second
	if output, err := push.CombinedOutput(); err != nil {
		return fmt.Errorf("git push: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// batchSSH gives the person's own ssh command, from the environment or the git config, with BatchMode on.
func batchSSH(projectFolder string) string {
	command := os.Getenv("GIT_SSH_COMMAND")
	if command == "" {
		command, _ = gittrack.Run(projectFolder, "config", "core.sshCommand")
	}
	if command == "" {
		command = "ssh"
	}
	return command + " -o BatchMode=yes"
}
