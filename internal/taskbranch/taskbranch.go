// Package taskbranch finds or makes the Task Branch of a Task, with a short name that a person can read.
package taskbranch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/worktree"
)

// Prefix holds each Task Branch.
const Prefix = "orka/"

const (
	maxSlug    = 40
	localRefs  = "refs/heads/"
	originRefs = "refs/remotes/origin/"
)

var pushLimit = time.Minute

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// ErrConflict is the error of a Rebase that stopped on a conflict. The Task Branch is as it was before the Rebase.
var ErrConflict = errors.New("the Task Branch conflicts with the Base Branch")

// Name gives the Task Branch name of a Task that has no branch yet. Only a Source whose IDs are numbers gives a slug.
func Name(source settings.Source, owner task.Task) string {
	if slug := slugOf(owner.Title); slug != "" && slugged(source) {
		return Prefix + owner.ID + "-" + slug
	}
	return Prefix + owner.ID
}

// Ensure finds the Task Branch of a Task, or makes it from the Base Branch, and gives its name.
func Ensure(projectFolder, base string, source settings.Source, owner task.Task) (string, error) {
	ref, err := find(projectFolder, source, owner.ID)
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

	name, err := checked(Name(source, owner))
	if err != nil {
		return "", err
	}
	_, err = gittrack.Run(projectFolder, "branch", "--no-track", name, BaseRef(projectFolder, base))
	return name, err
}

// BaseRef gives the full ref of the latest Base Branch: the one on origin if git knows it, or else the local one.
func BaseRef(projectFolder, base string) string {
	if _, err := gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", originRefs+base+"^{commit}"); err == nil {
		return originRefs + base
	}
	return localRefs + base
}

// Rebase rebases the local Task Branch of a Task on the latest Base Branch, and gives its name and whether it moved.
// A Task with no local Task Branch has nothing to rebase, so Rebase gives "". On a conflict, the Task Branch stays as it
// was and the error is ErrConflict.
func Rebase(projectFolder, base string, source settings.Source, owner task.Task) (string, bool, error) {
	ref, err := find(projectFolder, source, owner.ID)
	name, isLocal := strings.CutPrefix(ref, localRefs)
	if err != nil || !isLocal {
		return "", false, err
	}
	onto := BaseRef(projectFolder, base)
	if _, err := gittrack.Run(projectFolder, "merge-base", "--is-ancestor", onto, ref); err == nil {
		return name, false, nil
	}
	// Failing is normal for a Task Branch that origin does not have yet. The leased push protects origin from a stale ref.
	_ = Fetch(projectFolder, name)
	if err := checkRebasable(projectFolder, name, onto); err != nil {
		return name, false, err
	}
	before, err := gittrack.Run(projectFolder, "rev-parse", "--verify", ref)
	if err != nil {
		return name, false, err
	}
	after, err := rebaseApart(projectFolder, before, onto)
	if err != nil {
		return name, false, err
	}
	// git moves the branch only if it is still at before, so a commit that a person made during the rebase is not lost.
	_, err = gittrack.Run(projectFolder, "update-ref", ref, after, before)
	return name, err == nil, err
}

// checkRebasable refuses a rebase that would leave a checkout stale, or drop commits that are on origin only.
// A local Task Branch that is a rebase of origin passes, because its commits carry the same changes. checkRebasable then
// pushes it, with a lease on the origin commit that it checked.
func checkRebasable(projectFolder, name, onto string) error {
	checkedOut, err := worktree.CheckedOutIn(projectFolder, name)
	if err != nil {
		return err
	}
	if checkedOut != "" {
		return fmt.Errorf("%s has the Task Branch %s checked out: check out another branch there, so orka can rebase it", checkedOut, name)
	}
	if _, err := gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", originRefs+name); err != nil {
		return nil
	}
	if _, err := gittrack.Run(projectFolder, "merge-base", "--is-ancestor", originRefs+name, localRefs+name); err == nil {
		return nil
	}
	checked, err := gittrack.Run(projectFolder, "rev-parse", "--verify", originRefs+name)
	if err != nil {
		return err
	}
	rebased, err := isRebaseOf(projectFolder, name, checked, onto)
	if err != nil {
		return err
	}
	if !rebased {
		return fmt.Errorf("origin/%s has commits that the local Task Branch does not have: pull them, so orka can rebase it", name)
	}
	return pushLeased(projectFolder, name, checked)
}

// isRebaseOf reports whether each commit that only the origin commit has is one of two kinds. It is a commit whose change
// matches its own commit, by patch ID, in the local Task Branch or onto. Or it is a clean merge of commits that are
// local, onto, or accepted before it, such as the merge that the code host makes to update a pull request.
func isRebaseOf(projectFolder, name, origin, onto string) (bool, error) {
	// --reverse lists the parents of a merge before the merge, so each parent is known when orka gets to the merge.
	missing, err := gittrack.Run(projectFolder, "rev-list", "--topo-order", "--reverse", "--parents", origin, "^"+localRefs+name, "^"+onto)
	if err != nil {
		return false, err
	}
	if missing == "" {
		return true, nil
	}
	missingIDs, err := patchIDs(projectFolder, origin, "^"+localRefs+name, "^"+onto)
	if err != nil {
		return false, err
	}
	keptIDs, err := patchIDs(projectFolder, localRefs+name, onto, "^"+origin)
	if err != nil {
		return false, err
	}
	// A count, not a set: origin can revert a change and apply it again, and one local copy must not cover both.
	kept := make(map[string]int, len(keptIDs))
	for _, id := range keptIDs {
		kept[id]++
	}
	commits := map[string][]string{}
	var order []string
	for line := range strings.Lines(missing) {
		fields := strings.Fields(line)
		commits[fields[0]] = fields[1:]
		order = append(order, fields[0])
	}
	accepted := map[string]bool{}
	for _, commit := range order {
		parents := commits[commit]
		switch len(parents) {
		case 1:
			id, found := missingIDs[commit]
			if !found || kept[id] == 0 {
				return false, nil
			}
			kept[id]--
		case 2:
			if !parentsKnown(parents, commits, accepted) {
				return false, nil
			}
			clean, err := cleanMerge(projectFolder, commit)
			if err != nil || !clean {
				return false, err
			}
		default:
			return false, nil
		}
		accepted[commit] = true
	}
	return true, nil
}

// parentsKnown reports whether each parent is accepted, or is not one of the commits that only origin has. Such a parent
// is in the local Task Branch or onto.
func parentsKnown(parents []string, originOnly map[string][]string, accepted map[string]bool) bool {
	for _, parent := range parents {
		if _, isOriginOnly := originOnly[parent]; isOriginOnly && !accepted[parent] {
			return false
		}
	}
	return true
}

// cleanMerge reports whether a merge commit has no conflict fix and no other change of its own, so it holds no work.
func cleanMerge(projectFolder, commit string) (bool, error) {
	// --no-show-signature: the code host signs its merge commits, and with log.showSignature set git show prints the check of that signature even with --format=.
	diff, err := gittrack.Run(projectFolder, "show", "--remerge-diff", "--no-show-signature", "--format=", "--no-color", commit)
	return diff == "", err
}

// patchIDs gives the patch ID of each commit in the revisions, by commit ID. git gives no patch ID to a commit with no
// change, such as a merge, so that commit is missing from the result.
func patchIDs(projectFolder string, revisions ...string) (map[string]string, error) {
	// gittrack.Run trims the output, and --verbatim would then give the last commit a different patch ID.
	log, err := gittrack.Command(projectFolder, append([]string{"log", "--patch", "--no-color"}, revisions...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	// --verbatim counts whitespace, so an origin change that differs from local only in indentation is not dropped.
	command := gittrack.Command(projectFolder, "patch-id", "--verbatim")
	command.Stdin = bytes.NewReader(log)
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("git patch-id: %w", err)
	}
	ids := map[string]string{}
	for line := range strings.Lines(string(output)) {
		id, commit, _ := strings.Cut(strings.TrimSpace(line), " ")
		ids[commit] = id
	}
	return ids, nil
}

// rebaseApart rebases the commit onto the Base Branch in a temporary worktree, so no checkout of a person changes,
// and gives the new commit. If the rebase stops on a conflict, it gives ErrConflict.
func rebaseApart(projectFolder, commit, onto string) (string, error) {
	parent, err := os.MkdirTemp("", "orka-rebase-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(parent)
	folder := filepath.Join(parent, "worktree")
	if _, err := gittrack.Run(projectFolder, "worktree", "add", "--detach", "--", folder, commit); err != nil {
		return "", err
	}
	defer gittrack.Run(projectFolder, "worktree", "remove", "--force", "--", folder) //nolint:errcheck // The folder goes anyway, and the next worktree prune drops what is left.
	if _, err := gittrack.Run(folder, "rebase", "--no-autostash", onto); err != nil {
		if _, abortErr := gittrack.Run(folder, "rebase", "--abort"); abortErr != nil {
			return "", err
		}
		return "", fmt.Errorf("%w: %w", ErrConflict, err)
	}
	return gittrack.Run(folder, "rev-parse", "--verify", "HEAD")
}

// Find gives the name of the branch that already belongs to a Task, local or on origin, or "" if there is none.
func Find(projectFolder string, source settings.Source, id string) (string, error) {
	ref, err := find(projectFolder, source, id)
	if err != nil || ref == "" {
		return "", err
	}
	return checked(strings.TrimPrefix(strings.TrimPrefix(ref, localRefs), originRefs))
}

// find gives the full ref of the branch that already belongs to a Task, local before origin, or "" if there is none.
// A Task keeps its first name, so a new title does not give it a second branch.
func find(projectFolder string, source settings.Source, id string) (string, error) {
	output, err := gittrack.Run(projectFolder, "for-each-ref", "--format=%(refname)", localRefs+Prefix, originRefs+Prefix)
	if err != nil {
		return "", err
	}
	for ref := range strings.Lines(output) {
		ref = strings.TrimSpace(ref)
		name := strings.TrimPrefix(strings.TrimPrefix(ref, localRefs), originRefs)
		if belongsTo(name, id, slugged(source)) {
			return ref, nil
		}
	}
	return "", nil
}

// belongsTo reports whether a branch name is the Task Branch of the Task. A name with a slug counts only if the Source
// gives slugs, so the Markdown Task "7-fix-login" cannot take the branch of Task 7. The hyphen stops Task 3 from taking orka/30-x.
func belongsTo(name, id string, isSlugged bool) bool {
	return name == Prefix+id || isSlugged && strings.HasPrefix(name, Prefix+id+"-")
}

// slugged reports whether the Source gives Task Branches a slug. GitHub IDs are always numbers, so a slug cannot make two names clash.
func slugged(source settings.Source) bool {
	return source.Kind == "github"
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
	return push(projectFolder, name)
}

// PushRebased pushes a rebased Task Branch to origin, if the repo has origin. It replaces the Task Branch on origin only
// if origin still has the commit that git last saw there, so it cannot drop a commit that someone else pushed.
func PushRebased(projectFolder, name string) error {
	// An empty commit after the colon tells git that the branch must not be on origin yet.
	seen, _ := gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", originRefs+name)
	return pushLeased(projectFolder, name, seen)
}

// pushLeased replaces the Task Branch on origin only if origin still has the expected commit.
func pushLeased(projectFolder, name, expected string) error {
	return push(projectFolder, name, "--force-with-lease="+localRefs+name+":"+expected)
}

// Unpushed reports whether origin has the Task Branch at a commit that is not the local one or a later one.
// A rebase whose push failed is unpushed, but a Task Branch that origin has more commits of is not.
func Unpushed(projectFolder, name string) bool {
	if _, err := gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", originRefs+name); err != nil {
		return false
	}
	_, err := gittrack.Run(projectFolder, "merge-base", "--is-ancestor", localRefs+name, originRefs+name)
	return err != nil
}

// push pushes the Task Branch to origin with the extra arguments, if the repo has origin.
func push(projectFolder, name string, extra ...string) error {
	args := append([]string{"push", "--quiet"}, extra...)
	return withOrigin(projectFolder, append(args, "origin", localRefs+name+":"+localRefs+name)...)
}

// FetchBase gets the latest Base Branch from origin, if the repo has origin, so orka can see which Task Branches it holds.
// The loop waits for the fetch, so it has the same limits as a push.
func FetchBase(projectFolder, base string) error {
	return withOrigin(projectFolder, "fetch", "--quiet", "origin", "+"+localRefs+base+":"+originRefs+base)
}

// Fetch gets a branch from origin, if the repo has origin, such as a Task Branch that the code host changed.
func Fetch(projectFolder, name string) error {
	return withOrigin(projectFolder, "fetch", "--quiet", "origin", "+"+localRefs+name+":"+originRefs+name)
}

// withOrigin runs a git command that talks to origin, if the repo has origin. It never asks for a password and gives up
// after pushLimit.
func withOrigin(projectFolder string, args ...string) error {
	remotes, err := gittrack.Run(projectFolder, "remote")
	if err != nil || !slices.Contains(strings.Fields(remotes), "origin") {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushLimit)
	defer cancel()
	command := gittrack.CommandContext(ctx, projectFolder, args...)
	// GIT_TERMINAL_PROMPT stops only the HTTPS prompt. ssh asks on /dev/tty, which is orka's own terminal.
	command.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND="+batchSSH(projectFolder))
	// When git is killed, ssh can still hold the output pipe open.
	command.WaitDelay = time.Second
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(output)))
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

// Left gives the name of each local Task Branch, in order.
func Left(projectFolder string) ([]string, error) {
	output, err := gittrack.Run(projectFolder, "for-each-ref", "--format=%(refname)", localRefs+Prefix)
	if err != nil {
		return nil, err
	}
	var names []string
	for ref := range strings.Lines(output) {
		names = append(names, strings.TrimPrefix(strings.TrimSpace(ref), localRefs))
	}
	slices.Sort(names)
	return names, nil
}

// TaskOf gives the ID of the Task that a Task Branch belongs to. It tries the known Task IDs first. Otherwise, if the
// Source gives slugs, it takes the ID before the first hyphen.
func TaskOf(source settings.Source, name string, knownIDs []string) string {
	for _, id := range knownIDs {
		if belongsTo(name, id, slugged(source)) {
			return id
		}
	}
	rest := strings.TrimPrefix(name, Prefix)
	if slugged(source) {
		id, _, _ := strings.Cut(rest, "-")
		return id
	}
	return rest
}

// Merged reports whether the latest Base Branch holds each change of the local Task Branch, and of the Task Branch on
// origin if git knows it. A merge that rebased the commits still counts. A squash merge does not.
func Merged(projectFolder, base, name string) (bool, error) {
	onto := BaseRef(projectFolder, base)
	merged, err := gittrack.Holds(projectFolder, onto, localRefs+name)
	if err != nil || !merged {
		return false, err
	}
	if _, err := gittrack.Run(projectFolder, "rev-parse", "--verify", "--quiet", originRefs+name); err != nil {
		return true, nil
	}
	return gittrack.Holds(projectFolder, onto, originRefs+name)
}

// Delete deletes a merged local Task Branch. It refuses one that is not Merged, and git refuses one that a worktree has
// checked out. The Task Branch on origin stays, because the code host removes it when it merges.
func Delete(projectFolder, base, name string) error {
	merged, err := Merged(projectFolder, base, name)
	if err != nil {
		return err
	}
	if !merged {
		return fmt.Errorf("the Base Branch %s does not hold the commits of %s", base, name)
	}
	_, err = gittrack.Run(projectFolder, "branch", "--delete", "--force", name)
	return err
}
