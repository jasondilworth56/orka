package github

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jasondilworth56/orka/internal/lock"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runrecord"
	"github.com/jasondilworth56/orka/internal/source"
)

// readRecord is one Run Record that orka found in a comment, or the reason it cannot use it.
type readRecord struct {
	commentID int64
	issue     int
	read      run.Run
	err       error
}

// ListRuns reads the Run Records in orka's own comments. It reads the comments that changed since the last pass,
// and from time to time all comments of an issue with an open Run, because the feed does not show a deleted comment.
func (githubSource *Source) ListRuns() ([]run.Run, []source.TaskError, error) {
	if err := githubSource.readFeed(); err != nil {
		return nil, nil, err
	}
	for id, open := range githubSource.lastOpenRuns {
		number, _ := strconv.Atoi(id)
		if open && time.Since(githubSource.fullReads[number]) > fullReadPeriod {
			if err := githubSource.readIssueComments(number); err != nil {
				return nil, nil, err
			}
		}
	}

	records := githubSource.records()
	byID := map[string][]readRecord{}
	var runs []run.Run
	var taskErrors []source.TaskError
	openRuns := map[string]bool{}
	for _, record := range records {
		ref := fmt.Sprintf("issue %d comment %d", record.issue, record.commentID)
		taskID := strconv.Itoa(record.issue)
		if record.err != nil {
			taskErrors = append(taskErrors, source.TaskError{Ref: ref, ID: taskID, Err: record.err})
			continue
		}
		byID[record.read.ID] = append(byID[record.read.ID], record)
	}
	for id, same := range byID {
		if len(same) > 1 {
			// Two comments for one Run: orka cannot tell which is true, so it blocks the Task.
			taskErrors = append(taskErrors, source.TaskError{Ref: "issue " + same[0].read.TaskID, ID: same[0].read.TaskID, Err: fmt.Errorf("two comments hold the Run %s", id)})
			continue
		}
		runs = append(runs, same[0].read)
		if !same[0].read.State.Ended() {
			openRuns[same[0].read.TaskID] = true
		}
	}
	githubSource.lastOpenRuns = openRuns
	return runs, taskErrors, nil
}

// readFeed reads every comment of the repo that changed since the last read, from a few minutes before it,
// because GitHub can show a new comment a little late.
func (githubSource *Source) readFeed() error {
	path := "repos/" + githubSource.repo + "/issues/comments?sort=updated&direction=asc&per_page=" + perPage
	if !githubSource.feedChecked.IsZero() {
		path += "&since=" + githubSource.feedChecked.Add(-feedOverlap).UTC().Format(time.RFC3339)
	}
	checked := time.Now()
	// Each read has a new since value, so a cached page could never be used again, and the cache would only grow.
	items, err := githubSource.list(path, false)
	if err != nil {
		return err
	}
	githubSource.keepOwnComments(items)
	githubSource.feedChecked = checked
	return nil
}

// keepOwnComments keeps the comments by orka's own account, the only ones that can be Run Records, so a stranger's
// comments cannot fill orka's memory.
func (githubSource *Source) keepOwnComments(items []json.RawMessage) {
	for _, raw := range items {
		var read comment
		if json.Unmarshal(raw, &read) == nil && read.User.Login == githubSource.login {
			githubSource.comments[read.ID] = read
		}
	}
}

// readIssueComments reads every comment of one issue again, and forgets the comments of that issue that are gone.
func (githubSource *Source) readIssueComments(number int) error {
	// No cache: this read replaces every known comment of the issue, so a 304 that hides a new page would lose a Run Record.
	items, err := githubSource.list(fmt.Sprintf("repos/%s/issues/%d/comments?per_page=%s", githubSource.repo, number, perPage), false)
	if err != nil {
		return err
	}
	for id, known := range githubSource.comments {
		if commentIssue(known) == number {
			delete(githubSource.comments, id)
		}
	}
	githubSource.keepOwnComments(items)
	githubSource.fullReads[number] = time.Now()
	return nil
}

// records reads the Run Record of each comment by orka's own account. A comment by anyone else never counts.
func (githubSource *Source) records() []readRecord {
	var records []readRecord
	for _, known := range githubSource.comments {
		if record, isRecord := githubSource.recordOf(known); isRecord {
			records = append(records, record)
		}
	}
	return records
}

// recordOf reads the fields at the end of one comment. It reports false for a comment that holds none or is not orka's.
func (githubSource *Source) recordOf(known comment) (readRecord, bool) {
	if known.User.Login != githubSource.login {
		return readRecord{}, false
	}
	match := recordBlock.FindStringSubmatch(known.Body)
	if match == nil {
		return readRecord{}, false
	}
	record := readRecord{commentID: known.ID, issue: commentIssue(known)}
	header := []byte(match[1])
	id := runrecord.PeekID(header)
	taskID, _, _, err := run.ParseID(id)
	switch {
	case err != nil:
		record.err = fmt.Errorf("the Run Record has no Run ID that orka can use: %w", err)
	case taskID != strconv.Itoa(record.issue):
		record.err = fmt.Errorf("the Run Record says Run %s, but it is on issue %d", id, record.issue)
	default:
		record.read, record.err = runrecord.Decode(header, "", id)
	}
	return record, true
}

// commentIssue gives the issue number of a comment, from its issue URL, or 0.
func commentIssue(known comment) int {
	if match := issueNumber.FindStringSubmatch(known.IssueURL); match != nil {
		number, _ := strconv.Atoi(match[1])
		return number
	}
	return 0
}

// CreateRun numbers the Run after orka's highest Run Record comment of its Step on the issue, and posts its comment.
// orka never sends a POST again: if the reply is lost, it reads the comments again and fails the Run that it finds.
func (githubSource *Source) CreateRun(newRun run.Run) (run.Run, error) {
	number, err := strconv.Atoi(newRun.TaskID)
	if err != nil {
		return run.Run{}, fmt.Errorf("%s: not an issue number", newRun.TaskID)
	}
	release, err := lock.Wait(githubSource.projectFolder, ".orka/locks/"+newRun.TaskID, lockWait)
	if err != nil {
		return run.Run{}, err
	}
	defer release()
	if err := githubSource.readIssueComments(number); err != nil {
		return run.Run{}, err
	}
	next, err := githubSource.nextNumber(number, newRun.Step)
	if err != nil {
		return run.Run{}, err
	}
	newRun.ID = run.ID(newRun.TaskID, newRun.Step, next)
	body, err := commentBody(newRun)
	if err != nil {
		return run.Run{}, err
	}
	if _, err := githubSource.client.Do("POST", fmt.Sprintf("repos/%s/issues/%d/comments", githubSource.repo, number), map[string]string{"body": body}, ""); err != nil {
		githubSource.failLostRun(number, newRun.ID)
		return run.Run{}, err
	}
	return newRun, nil
}

// nextNumber gives one more than the highest number of a Run Record of step on the issue, counting records that orka cannot use.
func (githubSource *Source) nextNumber(number int, step string) (int, error) {
	highest := 0
	for _, known := range githubSource.comments {
		if commentIssue(known) != number || known.User.Login != githubSource.login {
			continue
		}
		match := recordBlock.FindStringSubmatch(known.Body)
		if match == nil {
			continue
		}
		if _, recordStep, recordNumber, err := run.ParseID(runrecord.PeekID([]byte(match[1]))); err == nil && recordStep == step && recordNumber > highest {
			highest = recordNumber
		}
	}
	if highest >= run.MaxNumber {
		return 0, fmt.Errorf("issue %d: no free Run number for Step %s", number, step)
	}
	return highest + 1, nil
}

// failLostRun marks Failed a Run whose comment GitHub made although orka got no reply, so no Run holds a place with no process.
func (githubSource *Source) failLostRun(number int, id string) {
	if githubSource.readIssueComments(number) != nil {
		return
	}
	_ = githubSource.updateRunUnlocked(number, id, func(changed *run.Run) error {
		changed.State, changed.Failure, changed.Ended = run.Failed, "orka got no reply when it made this Run Record", time.Now()
		return nil
	})
}

// UpdateRun holds a local lock while it reads, changes and writes the Run Record comment. The lock covers writers on this
// machine only: a writer on another machine can still write in between (ADR 0043).
func (githubSource *Source) UpdateRun(id string, change func(*run.Run) error) error {
	taskID, _, _, err := run.ParseID(id)
	if err != nil {
		return err
	}
	number, _ := strconv.Atoi(taskID)
	release, err := lock.Wait(githubSource.projectFolder, ".orka/locks/"+taskID, lockWait)
	if err != nil {
		return err
	}
	defer release()
	if err := githubSource.readIssueComments(number); err != nil {
		return err
	}
	return githubSource.updateRunUnlocked(number, id, change)
}

// updateRunUnlocked finds the one comment of the Run in the comments that orka read last, changes it and writes it.
func (githubSource *Source) updateRunUnlocked(number int, id string, change func(*run.Run) error) error {
	var found []readRecord
	for _, known := range githubSource.comments {
		if commentIssue(known) != number {
			continue
		}
		if record, isRecord := githubSource.recordOf(known); isRecord && (record.read.ID == id || runrecord.PeekID([]byte(recordBlock.FindStringSubmatch(known.Body)[1])) == id) {
			found = append(found, record)
		}
	}
	switch {
	case len(found) == 0:
		return fmt.Errorf("the Run %s: %w", id, source.ErrRunGone)
	case len(found) > 1:
		return fmt.Errorf("two comments hold the Run %s", id)
	case found[0].err != nil:
		return fmt.Errorf("the Run %s: %w", id, found[0].err)
	}
	changed, err := run.Apply(found[0].read, change)
	if err != nil {
		return err
	}
	body, err := commentBody(changed)
	if err != nil {
		return err
	}
	reply, err := githubSource.client.Do("PATCH", fmt.Sprintf("repos/%s/issues/comments/%d", githubSource.repo, found[0].commentID), map[string]string{"body": body}, "")
	if reply.Status == 404 {
		delete(githubSource.comments, found[0].commentID)
		return fmt.Errorf("the Run %s: %w", id, source.ErrRunGone)
	}
	return err
}
