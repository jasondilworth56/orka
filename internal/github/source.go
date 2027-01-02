package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runrecord"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
)

const (
	labelPrefix    = "orka:"
	labelInWork    = "orka:in progress"
	waitingPrefix  = "orka:waiting: "
	labelSkip      = "orka:skip"
	notDonePrefix  = "orka:not done: "
	priorityPrefix = "priority: "
	maxReason      = 35
	maxComment     = 65536
	lockWait       = 10 * time.Second
	feedOverlap    = 5 * time.Minute
	fullReadPeriod = 5 * time.Minute
	// A closed issue counts as a Task if it closed after this long before orka started, so the end of recent work shows.
	closedLookBack = 24 * time.Hour
	// perPage keeps the largest page that GitHub can give, 20 items of 65,536 characters, well under maxReplySize.
	perPage = "20"
)

var (
	errChanged = errors.New("the issue changed after orka read it, so orka did not write it")
	// The fields are the last thing in orka's comment, so text above them cannot pass for them.
	recordBlock = regexp.MustCompile(`(?s)<!-- orka-run\n(.*?)\n-->\s*$`)
	issueNumber = regexp.MustCompile(`/issues/(\d+)$`)
	// Only people who can write to the repo can make an issue a Task, so a stranger cannot start an agent on it.
	writeAccess = []string{"admin", "maintain", "write"}
)

// issue is what orka reads of one GitHub issue.
type issue struct {
	// ID is the database id of the issue. GitHub keeps it apart from the number, and the sub-issues call takes it.
	ID                int64   `json:"id"`
	Number            int     `json:"number"`
	Title             string  `json:"title"`
	Body              string  `json:"body"`
	State             string  `json:"state"`
	StateReason       string  `json:"state_reason"`
	Labels            []label `json:"labels"`
	HTMLURL           string  `json:"html_url"`
	AuthorAssociation string  `json:"author_association"`
	User              struct {
		Login string `json:"login"`
	} `json:"user"`
	PullRequest  *struct{}  `json:"pull_request"`
	Dependencies dependency `json:"issue_dependencies_summary"`
	SubIssues    subIssues  `json:"sub_issues_summary"`
}

type label struct {
	Name string `json:"name"`
}

type dependency struct {
	BlockedBy int `json:"blocked_by"`
}

type subIssues struct {
	Total     int `json:"total"`
	Completed int `json:"completed"`
}

// comment is what orka reads of one issue comment.
type comment struct {
	ID       int64  `json:"id"`
	Body     string `json:"body"`
	IssueURL string `json:"issue_url"`
	User     struct {
		Login string `json:"login"`
	} `json:"user"`
}

// page is one page of a list, kept with its ETag, so a 304 can give it back with its Next link.
type page struct {
	etag  string
	next  string
	items []json.RawMessage
}

// Source is the GitHub Source of one repo.
type Source struct {
	client        Client
	repo          string
	projectFolder string
	login         string
	defaultBranch string
	started       time.Time

	pages        map[string]page
	issues       map[int]issue
	comments     map[int64]comment
	feedChecked  time.Time
	fullReads    map[int]time.Time
	lastOpenRuns map[string]bool
	lastTasks    map[string]task.Task
	missing      map[string]bool
	access       map[string]bool
}

// Open checks that orka can reach the repo. login is orka's own account, whose comments are the only Run Records.
func Open(projectFolder, repo string, client Client, login string) (*Source, error) {
	githubSource := &Source{
		client: client, repo: repo, projectFolder: projectFolder, login: login, started: time.Now(),
		pages: map[string]page{}, issues: map[int]issue{}, comments: map[int64]comment{}, fullReads: map[int]time.Time{}, lastOpenRuns: map[string]bool{},
		missing: map[string]bool{}, access: map[string]bool{},
	}
	repoReply, err := client.Do("GET", "repos/"+repo, nil, "")
	if err != nil {
		return nil, fmt.Errorf("cannot reach the GitHub repo %s: %w", repo, err)
	}
	var repoFields struct {
		DefaultBranch string `json:"default_branch"`
	}
	if json.Unmarshal(repoReply.Body, &repoFields) == nil {
		githubSource.defaultBranch = repoFields.DefaultBranch
	}
	return githubSource, nil
}

// AccountLogin gives the login of the person's account whose token the client holds.
func AccountLogin(client Client) (string, error) {
	reply, err := client.Do("GET", "user", nil, "")
	if err != nil {
		return "", fmt.Errorf("cannot read orka's GitHub account: %w", err)
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(reply.Body, &user); err != nil || user.Login == "" {
		return "", errors.New("cannot read orka's GitHub account")
	}
	return user.Login, nil
}

// DefaultBranch gives the repo's default branch, as GitHub gave it when orka opened the Source.
func (githubSource *Source) DefaultBranch() string {
	return githubSource.defaultBranch
}

// list reads every page of a list. With cache, a page that gives 304 comes from the cache with its Next link, because a
// 304 has no Link header. The last page is always read fresh: if it was full, a new item makes a new page after it,
// and the last page itself would still give 304.
func (githubSource *Source) list(path string, cache bool) ([]json.RawMessage, error) {
	var items []json.RawMessage
	for next := path; next != ""; {
		cached := githubSource.pages[next]
		etag := cached.etag
		if !cache || cached.next == "" {
			etag = ""
		}
		reply, err := githubSource.client.Do("GET", next, nil, etag)
		if err != nil && reply.Status != 304 {
			return nil, err
		}
		if reply.Status == 304 {
			items = append(items, cached.items...)
			next = cached.next
			continue
		}
		var pageItems []json.RawMessage
		if err := json.Unmarshal(reply.Body, &pageItems); err != nil {
			return nil, fmt.Errorf("GitHub gave a list that orka cannot read: %w", err)
		}
		if cache {
			githubSource.pages[next] = page{etag: reply.ETag, next: reply.Next, items: pageItems}
		}
		items = append(items, pageItems...)
		next = reply.Next
	}
	return items, nil
}

// ListTasks lists the open issues, and the issues that closed since a day before orka started.
func (githubSource *Source) ListTasks() ([]task.Task, []source.TaskError, error) {
	open, err := githubSource.list("repos/"+githubSource.repo+"/issues?state=open&sort=created&direction=asc&per_page="+perPage, true)
	if err != nil {
		return nil, nil, err
	}
	since := githubSource.started.Add(-closedLookBack).UTC().Format(time.RFC3339)
	closed, err := githubSource.list("repos/"+githubSource.repo+"/issues?state=closed&sort=created&direction=asc&per_page="+perPage+"&since="+since, true)
	if err != nil {
		return nil, nil, err
	}
	githubSource.issues = map[int]issue{}
	current := map[string]task.Task{}
	parents := map[string]bool{}
	var taskErrors []source.TaskError
	for _, raw := range append(open, closed...) {
		var read issue
		if err := json.Unmarshal(raw, &read); err != nil {
			continue
		}
		if read.SubIssues.Total > 0 {
			parents[strconv.Itoa(read.Number)] = true
		}
		mapped, isTask := githubSource.mapIssue(read)
		if !isTask {
			continue
		}
		githubSource.issues[read.Number] = read
		if mapped.Mode, err = modeOf(read); err != nil {
			taskErrors = append(taskErrors, source.TaskError{Ref: "issue " + mapped.ID, ID: mapped.ID, Err: err})
			continue
		}
		current[mapped.ID] = mapped
	}
	githubSource.keepMissingOnce(current, parents)
	githubSource.tidyClosedLabels()
	tasks := make([]task.Task, 0, len(current))
	for _, listed := range current {
		tasks = append(tasks, listed)
	}
	return tasks, taskErrors, nil
}

// keepMissingOnce keeps a Task at work that was there last pass but is in neither list now, for one pass.
// An issue can close between the two reads, or move between pages while orka reads them, and it must not look deleted.
// A parent issue is not missing: orka read it and chose to drop it, so it leaves at once. If it stayed one more pass,
// the loop could start a build Run on a Task that an agent just split.
func (githubSource *Source) keepMissingOnce(current map[string]task.Task, parents map[string]bool) {
	for id, previous := range githubSource.lastTasks {
		_, listed := current[id]
		switch {
		case listed:
			delete(githubSource.missing, id)
		case parents[id]:
			delete(githubSource.missing, id)
		case !githubSource.missing[id] && previous.State != task.Ready:
			// A Ready Task that left the lists may have been labelled orka:skip, so only a Task at work is kept.
			current[id] = previous
			githubSource.missing[id] = true
		default:
			delete(githubSource.missing, id)
		}
	}
	githubSource.lastTasks = current
}

// mapIssue is the State Mapping. It reports false for an issue that is not a Task now.
func (githubSource *Source) mapIssue(read issue) (task.Task, bool) {
	// A parent issue holds no work of its own: its sub-issues are the Tasks.
	if read.PullRequest != nil || read.SubIssues.Total > 0 || hasLabel(read, labelSkip) || !githubSource.trusted(read) {
		return task.Task{}, false
	}
	mapped := task.Task{ID: strconv.Itoa(read.Number), Title: read.Title, Marker: marker(read), Priority: priorityOf(read), Labels: labelNames(read), URL: read.HTMLURL}
	switch {
	case read.State == "closed" && read.StateReason == "not_planned":
		mapped.State, mapped.NotDoneReason = task.NotDone, notDoneReason(read)
	case read.State == "closed" && read.StateReason == "duplicate":
		mapped.State, mapped.NotDoneReason = task.NotDone, "duplicate"
	case read.State == "closed":
		mapped.State = task.Done
	case hasLabel(read, labelInWork) || githubSource.lastOpenRuns[mapped.ID]:
		// A label that a person removed or renamed must not make orka start the same work again.
		mapped.State = task.InProgress
	default:
		// An issue that waits for a blocker is not a Task yet: it shows when its blockers are closed.
		if read.Dependencies.BlockedBy > 0 {
			return task.Task{}, false
		}
		mapped.State = task.Ready
	}
	return mapped, true
}

// trusted reports whether the author of the issue can write to the repo. GitHub's MEMBER and COLLABORATOR also cover
// people with no write access, so orka asks for the permission of each author once, and keeps the answer.
func (githubSource *Source) trusted(read issue) bool {
	// An issue that orka itself opened, such as with orka task create, is a Task. A GitHub App is never a collaborator.
	if read.AuthorAssociation == "OWNER" || read.User.Login == githubSource.login {
		return true
	}
	login := read.User.Login
	if login == "" {
		return false
	}
	if known, asked := githubSource.access[login]; asked {
		return known
	}
	reply, err := githubSource.client.Do("GET", fmt.Sprintf("repos/%s/collaborators/%s/permission", githubSource.repo, url.PathEscape(login)), nil, "")
	var permission struct {
		Permission string `json:"permission"`
	}
	if err != nil {
		// A 404 says that the author is not a collaborator. Any other error is asked again on the next pass.
		if reply.Status == 404 {
			githubSource.access[login] = false
		}
		return false
	}
	writes := json.Unmarshal(reply.Body, &permission) == nil && slices.Contains(writeAccess, permission.Permission)
	githubSource.access[login] = writes
	return writes
}

// marker is made from what orka writes, the state and the orka labels, so a comment from anyone does not change it.
func marker(read issue) string {
	var orkaLabels []string
	for _, each := range read.Labels {
		// The Waiting Label is only for people to see, so orka's own change to it must not block orka's next write.
		if hasPrefixFold(each.Name, labelPrefix) && !hasPrefixFold(each.Name, waitingPrefix) {
			orkaLabels = append(orkaLabels, strings.ToLower(each.Name))
		}
	}
	slices.Sort(orkaLabels)
	return read.State + "|" + read.StateReason + "|" + strings.Join(orkaLabels, ",")
}

// hasPrefixFold reports whether name starts with prefix in any letter case, as GitHub compares labels.
func hasPrefixFold(name, prefix string) bool {
	return len(name) >= len(prefix) && strings.EqualFold(name[:len(prefix)], prefix)
}

// hasLabel reports whether the issue has the label, in any letter case, as GitHub compares labels.
func hasLabel(read issue, name string) bool {
	for _, each := range read.Labels {
		if strings.EqualFold(each.Name, name) {
			return true
		}
	}
	return false
}

// labelNames gives the names of the labels of the issue, or nil if it has none.
func labelNames(read issue) []string {
	var names []string
	for _, each := range read.Labels {
		names = append(names, each.Name)
	}
	return names
}

// priorityOf gives the highest Priority label of the issue, or NoPriority if it has none.
func priorityOf(read issue) task.Priority {
	for _, priority := range []task.Priority{task.High, task.Medium, task.Low} {
		if hasLabel(read, priorityPrefix+string(priority)) {
			return priority
		}
	}
	return task.NoPriority
}

// modeOf gives the Task Mode from the HITL or AFK label of the issue, or NoMode if it has neither.
func modeOf(read issue) (task.Mode, error) {
	hitl, afk := hasLabel(read, string(task.HITL)), hasLabel(read, string(task.AFK))
	switch {
	case hitl && afk:
		return task.NoMode, errors.New("the issue has both the HITL and the AFK label: remove one")
	case hitl:
		return task.HITL, nil
	case afk:
		return task.AFK, nil
	}
	return task.NoMode, nil
}

// notDoneReason gives the reason from an orka:not done: label, or "not planned".
func notDoneReason(read issue) string {
	for _, each := range read.Labels {
		if len(each.Name) > len(notDonePrefix) && hasPrefixFold(each.Name, notDonePrefix) {
			return each.Name[len(notDonePrefix):]
		}
	}
	return "not planned"
}

// tidyClosedLabels removes orka's In Progress and Waiting labels from a closed issue, so a person who reopens it gets a Ready Task.
// A failure leaves the label for the next pass.
func (githubSource *Source) tidyClosedLabels() {
	for _, read := range githubSource.issues {
		if read.State != "closed" {
			continue
		}
		if hasLabel(read, labelInWork) {
			_ = githubSource.removeLabel(read.Number, labelInWork)
		}
		for _, name := range waitingLabelsOf(read) {
			_ = githubSource.removeLabel(read.Number, name)
		}
	}
}

// waitingLabelsOf gives the names of the Waiting Labels of the issue, in any letter case.
func waitingLabelsOf(read issue) []string {
	var names []string
	for _, each := range read.Labels {
		if hasPrefixFold(each.Name, waitingPrefix) {
			names = append(names, each.Name)
		}
	}
	return names
}

// TaskBody gives the body of the issue.
func (githubSource *Source) TaskBody(id string) (string, error) {
	read, err := githubSource.readIssue(id)
	if err != nil {
		return "", err
	}
	return read.Body, nil
}

// readIssue reads one issue fresh from GitHub.
func (githubSource *Source) readIssue(id string) (issue, error) {
	number, err := strconv.Atoi(id)
	if err != nil || strconv.Itoa(number) != id {
		return issue{}, fmt.Errorf("%s: not an issue number", id)
	}
	reply, err := githubSource.client.Do("GET", fmt.Sprintf("repos/%s/issues/%d", githubSource.repo, number), nil, "")
	if err != nil {
		return issue{}, err
	}
	var read issue
	if err := json.Unmarshal(reply.Body, &read); err != nil {
		return issue{}, fmt.Errorf("GitHub gave an issue that orka cannot read: %w", err)
	}
	return read, nil
}

// SetTaskState changes the issue. It closes first and changes labels after, so a failure halfway leaves a closed issue,
// which maps by its state alone, and not an open issue that looks Ready.
func (githubSource *Source) SetTaskState(current task.Task, state task.State, reason string) error {
	read, err := githubSource.readIssue(current.ID)
	if err != nil {
		return err
	}
	if marker(read) != current.Marker {
		return fmt.Errorf("issue %s: %w", current.ID, errChanged)
	}
	path := fmt.Sprintf("repos/%s/issues/%d", githubSource.repo, read.Number)
	switch state {
	case task.InProgress:
		if read.State == "closed" {
			if _, err := githubSource.client.Do("PATCH", path, map[string]string{"state": "open"}, ""); err != nil {
				return err
			}
		}
		if err := githubSource.addLabel(read.Number, labelInWork); err != nil {
			return err
		}
		return githubSource.removeOrkaLabels(read, append(waitingLabelsOf(read), labelInWork)...)
	case task.Ready:
		// The Run that held this Task is over, so the next ListTasks must not count it as open.
		delete(githubSource.lastOpenRuns, current.ID)
		if read.State == "closed" {
			if _, err := githubSource.client.Do("PATCH", path, map[string]string{"state": "open"}, ""); err != nil {
				return err
			}
		}
		return githubSource.removeOrkaLabels(read, "")
	case task.Done:
		if _, err := githubSource.client.Do("PATCH", path, map[string]string{"state": "closed", "state_reason": "completed"}, ""); err != nil {
			return err
		}
		return githubSource.removeOrkaLabels(read, "")
	case task.NotDone:
		if len(reason) > maxReason || strings.ContainsAny(reason, ",") {
			return fmt.Errorf("the Not Done Reason %q is longer than %d characters or holds a comma", reason, maxReason)
		}
		if _, err := githubSource.client.Do("PATCH", path, map[string]string{"state": "closed", "state_reason": "not_planned"}, ""); err != nil {
			return err
		}
		if err := githubSource.addLabel(read.Number, notDonePrefix+reason); err != nil {
			return err
		}
		return githubSource.removeOrkaLabels(read, notDonePrefix+reason)
	}
	return fmt.Errorf("unknown Task State %q", state)
}

// SetWaiting gives the issue the Waiting Label of the reason, and removes any other Waiting Label it has.
// An empty reason removes them all.
func (githubSource *Source) SetWaiting(taskID string, reason task.Wait) error {
	read, err := githubSource.readIssue(taskID)
	if err != nil {
		return err
	}
	wanted := ""
	if reason != task.NoWait {
		wanted = waitingPrefix + string(reason)
	}
	for _, name := range waitingLabelsOf(read) {
		if !strings.EqualFold(name, wanted) {
			if err := githubSource.removeLabel(read.Number, name); err != nil {
				return err
			}
		}
	}
	if wanted == "" || hasLabel(read, wanted) {
		return nil
	}
	return githubSource.addLabel(read.Number, wanted)
}

// addLabel adds one label. GitHub makes the label if the repo does not have it.
func (githubSource *Source) addLabel(number int, name string) error {
	_, err := githubSource.client.Do("POST", fmt.Sprintf("repos/%s/issues/%d/labels", githubSource.repo, number), map[string][]string{"labels": {name}}, "")
	return err
}

// removeLabel removes one label. A label name can hold spaces and colons, so it is escaped in the path.
func (githubSource *Source) removeLabel(number int, name string) error {
	reply, err := githubSource.client.Do("DELETE", fmt.Sprintf("repos/%s/issues/%d/labels/%s", githubSource.repo, number, url.PathEscape(name)), nil, "")
	if reply.Status == 404 {
		return nil
	}
	return err
}

// removeOrkaLabels removes every orka label of the issue except the labels in keep. Labels that people set stay.
func (githubSource *Source) removeOrkaLabels(read issue, keep ...string) error {
	for _, each := range read.Labels {
		kept := slices.ContainsFunc(keep, func(name string) bool { return strings.EqualFold(each.Name, name) })
		if hasPrefixFold(each.Name, labelPrefix) && !kept {
			if err := githubSource.removeLabel(read.Number, each.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// CreateTask opens a new issue, which starts as a Ready Task. With a parentID, it then makes the issue a sub-issue of
// the parent. If that call fails, the issue stays open, and the error names it so that nobody opens it again.
func (githubSource *Source) CreateTask(title, body, parentID string) (task.Task, error) {
	reply, err := githubSource.client.Do("POST", "repos/"+githubSource.repo+"/issues", map[string]string{"title": title, "body": body}, "")
	if err != nil {
		return task.Task{}, err
	}
	var created issue
	if err := json.Unmarshal(reply.Body, &created); err != nil || created.Number == 0 {
		return task.Task{}, errors.New("GitHub gave no issue number")
	}
	createdTask := task.Task{ID: strconv.Itoa(created.Number), Title: created.Title, State: task.Ready, URL: created.HTMLURL}
	if parentID == "" {
		return createdTask, nil
	}
	if err := githubSource.addSubIssue(parentID, created.ID); err != nil {
		return task.Task{}, fmt.Errorf("orka created Task %s, but cannot make it a child of Task %s: %w", createdTask.ID, parentID, err)
	}
	return createdTask, nil
}

// addSubIssue makes the issue with the database id subIssueID a sub-issue of the issue with the number parentID.
func (githubSource *Source) addSubIssue(parentID string, subIssueID int64) error {
	parentNumber, err := strconv.Atoi(parentID)
	if err != nil || strconv.Itoa(parentNumber) != parentID {
		return fmt.Errorf("%s: not an issue number", parentID)
	}
	_, err = githubSource.client.Do("POST", fmt.Sprintf("repos/%s/issues/%d/sub_issues", githubSource.repo, parentNumber), map[string]int64{"sub_issue_id": subIssueID}, "")
	return err
}

// visibleText makes text from a Worker safe to show in a comment from orka's account:
// no HTML that could hide or fake the fields, no mention that notifies people, and no image that loads from a link.
func visibleText(text string) string {
	text = html.EscapeString(text)
	text = strings.ReplaceAll(text, "@", "@\u200b")
	return strings.ReplaceAll(text, "![", "!\u200b[")
}

// commentBody gives the whole comment of a Run: a line that a person reads, the summary or failure, then the hidden fields.
func commentBody(written run.Run) (string, error) {
	fields, err := runrecord.Encode(written, runrecord.NoDashes)
	if err != nil {
		return "", err
	}
	result := written.State.String()
	if written.Outcome != "" {
		result += ": " + string(written.Outcome)
	}
	visible := fmt.Sprintf("**orka Run %s** · %s by %s · %s", written.ID, visibleText(written.Step), visibleText(written.Worker), result)
	if detail := strings.TrimSpace(written.Failure + "\n" + written.Summary); detail != "" {
		visible += "\n\n" + visibleText(detail)
	}
	body := visible + "\n\n<!-- orka-run\n" + strings.TrimSuffix(string(fields), "\n") + "\n-->\n"
	if len([]rune(body)) > maxComment {
		return "", fmt.Errorf("the Run Record comment would have %d characters: the maximum is %d", len([]rune(body)), maxComment)
	}
	return body, nil
}
