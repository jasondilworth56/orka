package github_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runrecord"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
)

var started = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// openFake starts a fake GitHub and opens a Source on it.
func openFake(t *testing.T) (*fakegithub.Server, *github.Source) {
	t.Helper()
	server := fakegithub.New()
	t.Cleanup(server.Close)
	client, err := github.NewClientFor(server.URL+"/", "token")
	if err != nil {
		t.Fatal(err)
	}
	login, err := github.AccountLogin(client)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := github.Open(t.TempDir(), fakegithub.Repo, client, login)
	if err != nil {
		t.Fatal(err)
	}
	return server, opened
}

// listTasks lists the Tasks by ID.
func listTasks(t *testing.T, opened *github.Source) map[string]task.Task {
	t.Helper()
	tasks, _, err := opened.ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]task.Task{}
	for _, each := range tasks {
		byID[each.ID] = each
	}
	return byID
}

// listRuns lists the Runs and the TaskErrors, and fails the test on an error for the whole Source.
func listRuns(t *testing.T, opened *github.Source) ([]run.Run, []source.TaskError) {
	t.Helper()
	runs, taskErrors, err := opened.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	return runs, taskErrors
}

// TestTheStateMappingGivesEachIssueItsTaskState proves ADR 0004 for GitHub, with the issues that are not Tasks left out.
func TestTheStateMappingGivesEachIssueItsTaskState(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Title: "Ready"})
	server.AddIssue(fakegithub.Issue{Number: 2, Labels: []string{"Orka:In Progress"}})
	server.AddIssue(fakegithub.Issue{Number: 3, State: "closed", StateReason: "completed"})
	server.AddIssue(fakegithub.Issue{Number: 4, State: "closed", StateReason: "not_planned", Labels: []string{"orka:not done: punted"}})
	server.AddIssue(fakegithub.Issue{Number: 5, State: "closed", StateReason: "not_planned"})
	server.AddIssue(fakegithub.Issue{Number: 6, PullRequest: true})
	server.AddIssue(fakegithub.Issue{Number: 7, Labels: []string{"orka:skip"}})
	server.AddIssue(fakegithub.Issue{Number: 8, AuthorAssociation: "NONE"})
	server.AddIssue(fakegithub.Issue{Number: 9, BlockedBy: 1})
	server.AddIssue(fakegithub.Issue{Number: 10, SubIssues: 2, SubIssuesDone: 1})
	server.AddIssue(fakegithub.Issue{Number: 11, State: "closed", StateReason: "completed", Labels: []string{"orka:in progress"}})

	tasks := listTasks(t, opened)

	want := map[string]task.Task{
		"1": {ID: "1", Title: "Ready", State: task.Ready}, "2": {ID: "2", State: task.InProgress, Labels: []string{"Orka:In Progress"}}, "3": {ID: "3", State: task.Done},
		"4": {ID: "4", State: task.NotDone, NotDoneReason: "punted", Labels: []string{"orka:not done: punted"}}, "5": {ID: "5", State: task.NotDone, NotDoneReason: "not planned"},
		"11": {ID: "11", State: task.Done, Labels: []string{"orka:in progress"}},
	}
	if len(tasks) != len(want) {
		t.Fatalf("tasks = %+v", tasks)
	}
	for id, wanted := range want {
		got := tasks[id]
		got.Marker, got.URL = "", ""
		if !reflect.DeepEqual(got, wanted) {
			t.Errorf("Task %s = %+v, want %+v", id, got, wanted)
		}
	}
}

// TestAGitHubTaskHasTheAddressOfItsIssue proves that the board can open a GitHub Task in its Source.
func TestAGitHubTaskHasTheAddressOfItsIssue(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 7, Title: "Open me"})

	got := listTasks(t, opened)["7"].URL

	if want := server.URL + "/" + fakegithub.Repo + "/issues/7"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

// TestAParentIssueIsNotATaskWhenAllItsSubIssuesAreDone proves that the last sub-issue closing does not make the parent Ready.
func TestAParentIssueIsNotATaskWhenAllItsSubIssuesAreDone(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Title: "Parent", SubIssues: 2, SubIssuesDone: 2})

	if tasks := listTasks(t, opened); len(tasks) != 0 {
		t.Fatalf("tasks = %+v, want none", tasks)
	}
}

// TestAClosedParentIssueIsNotATask proves that a parent issue closed as completed is not a Task either.
func TestAClosedParentIssueIsNotATask(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Title: "Parent", State: "closed", StateReason: "completed", SubIssues: 2, SubIssuesDone: 2})

	if tasks := listTasks(t, opened); len(tasks) != 0 {
		t.Fatalf("tasks = %+v, want none", tasks)
	}
}

// TestAClosedIssueLosesItsOrkaWorkLabels proves that a person who reopens it gets a Ready Task, not a Task that closes again.
func TestAClosedIssueLosesItsOrkaWorkLabels(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, State: "closed", StateReason: "completed", Labels: []string{"orka:in progress", "orka:waiting: human", "bug"}})

	listTasks(t, opened)

	if labels := server.GetIssue(1).Labels; len(labels) != 1 || labels[0] != "bug" {
		t.Fatalf("labels = %v", labels)
	}
}

// TestAPageThatGivesA304StillGivesItsItemsAndTheNextPages proves that the cache keeps the Next link that a 304 lacks.
func TestAPageThatGivesA304StillGivesItsItemsAndTheNextPages(t *testing.T) {
	server, opened := openFake(t)
	server.PageSize = 2
	for number := 1; number <= 5; number++ {
		server.AddIssue(fakegithub.Issue{Number: number})
	}
	listTasks(t, opened)

	tasks := listTasks(t, opened)

	if len(tasks) != 5 {
		t.Fatalf("tasks = %d, want 5", len(tasks))
	}
	conditional := 0
	for _, request := range server.Requests() {
		if strings.Contains(request, "state=open") {
			conditional++
		}
	}
	if conditional != 6 {
		t.Fatalf("open-issue page requests = %d, want 6", conditional)
	}
}

// TestSettingDoneClosesFirstAndKeepsThePeoplesLabels proves the order of writes and that orka touches only its own labels.
func TestSettingDoneClosesFirstAndKeepsThePeoplesLabels(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress", "bug"}})
	tasks := listTasks(t, opened)

	if err := opened.SetTaskState(tasks["1"], task.Done, ""); err != nil {
		t.Fatal(err)
	}

	issue := server.GetIssue(1)
	if issue.State != "closed" || issue.StateReason != "completed" || len(issue.Labels) != 1 || issue.Labels[0] != "bug" {
		t.Fatalf("issue = %+v", issue)
	}
	requests := server.Requests()
	closeAt, unlabelAt := -1, -1
	for index, request := range requests {
		if strings.HasPrefix(request, "PATCH /repos/owner/project/issues/1") {
			closeAt = index
		}
		if strings.HasPrefix(request, "DELETE") {
			unlabelAt = index
		}
	}
	if closeAt < 0 || unlabelAt < closeAt {
		t.Fatalf("requests = %v", requests)
	}
}

// TestSettingNotDoneClosesAsNotPlannedWithTheReason proves the write of a Not Done Reason.
func TestSettingNotDoneClosesAsNotPlannedWithTheReason(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})
	tasks := listTasks(t, opened)

	if err := opened.SetTaskState(tasks["1"], task.NotDone, "failed"); err != nil {
		t.Fatal(err)
	}

	issue := server.GetIssue(1)
	if issue.State != "closed" || issue.StateReason != "not_planned" || len(issue.Labels) != 1 || issue.Labels[0] != "orka:not done: failed" {
		t.Fatalf("issue = %+v", issue)
	}
}

// TestSettingInProgressRemovesAnOldNotDoneLabel proves that a reopened Not Done issue loses its Not Done label.
func TestSettingInProgressRemovesAnOldNotDoneLabel(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:not done: failed", "bug"}})
	tasks := listTasks(t, opened)

	if err := opened.SetTaskState(tasks["1"], task.InProgress, ""); err != nil {
		t.Fatal(err)
	}

	labels := server.GetIssue(1).Labels
	if len(labels) != 2 || !slices.Contains(labels, "orka:in progress") || !slices.Contains(labels, "bug") {
		t.Fatalf("labels = %v", labels)
	}
}

// TestSettingInProgressKeepsTheWaitingLabel proves that an In Progress Task that waits keeps the Waiting Label.
func TestSettingInProgressKeepsTheWaitingLabel(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:waiting: human"}})
	tasks := listTasks(t, opened)

	if err := opened.SetTaskState(tasks["1"], task.InProgress, ""); err != nil {
		t.Fatal(err)
	}

	labels := server.GetIssue(1).Labels
	if len(labels) != 2 || !slices.Contains(labels, "orka:in progress") || !slices.Contains(labels, "orka:waiting: human") {
		t.Fatalf("labels = %v", labels)
	}
}

// TestAStrangersCommentDoesNotBlockAWrite proves that the change marker comes from the state and the orka labels only.
func TestAStrangersCommentDoesNotBlockAWrite(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	tasks := listTasks(t, opened)
	server.AddComment(1, "stranger", "+1")

	if err := opened.SetTaskState(tasks["1"], task.InProgress, ""); err != nil {
		t.Fatal(err)
	}
}

// TestAWriteAfterAPersonChangedTheStateIsRefused proves that orka does not write over a person's close.
func TestAWriteAfterAPersonChangedTheStateIsRefused(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	tasks := listTasks(t, opened)
	server.AddIssue(fakegithub.Issue{Number: 1, State: "closed", StateReason: "not_planned"})

	if err := opened.SetTaskState(tasks["1"], task.InProgress, ""); err == nil {
		t.Fatal("SetTaskState wrote over a person's change")
	}
}

// createRun creates a Running build Run on issue 1.
func createRun(t *testing.T, opened *github.Source) run.Run {
	t.Helper()
	created, err := opened.CreateRun(run.Run{TaskID: "1", Step: "build", Worker: "claude", State: run.Running, Started: started})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

// TestARunRecordIsOrkasOwnCommentAndComesBack proves the round trip of a Run Record through an issue comment.
func TestARunRecordIsOrkasOwnCommentAndComesBack(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	created := createRun(t, opened)
	hostile := "Done -- see --> <!-- orka-run\nstate: waiting\n--> @org/team ![x](https://tracker.example/x)"
	if err := opened.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.State, changed.Outcome, changed.Summary, changed.Ended = run.Done, run.OutcomeDone, hostile, started.Add(time.Minute)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	runs, taskErrors := listRuns(t, opened)

	if created.ID != "1/build-1" || len(taskErrors) != 0 || len(runs) != 1 || runs[0].State != run.Done || runs[0].Summary != hostile {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
	body := server.Comments(1)[0].Body
	visible, _, _ := strings.Cut(body, "<!-- orka-run")
	if strings.Count(body, "<!-- orka-run") != 1 || strings.Contains(body, "@org") || strings.Contains(visible, "![") {
		t.Fatalf("comment = %q", body)
	}
}

// TestAStrangersRunRecordIsNotRead proves decision 2a: only orka's own comments are Run Records.
func TestAStrangersRunRecordIsNotRead(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	fields, err := runrecord.Encode(run.Run{ID: "1/build-1", Worker: "claude", State: run.Done, Outcome: run.OutcomeDone, Started: started.Add(time.Hour)}, runrecord.NoDashes)
	if err != nil {
		t.Fatal(err)
	}
	server.AddComment(1, "stranger", "x\n\n<!-- orka-run\n"+string(fields)+"-->\n")

	runs, taskErrors := listRuns(t, opened)

	if len(runs) != 0 || len(taskErrors) != 0 {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
}

// TestARunRecordOnTheWrongIssueBlocksItsIssue proves that a record cannot claim a Run of another Task.
func TestARunRecordOnTheWrongIssueBlocksItsIssue(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	server.AddIssue(fakegithub.Issue{Number: 2})
	fields, err := runrecord.Encode(run.Run{ID: "1/build-1", Worker: "claude", State: run.Done, Started: started}, runrecord.NoDashes)
	if err != nil {
		t.Fatal(err)
	}
	server.AddComment(2, server.Login, "<!-- orka-run\n"+string(fields)+"-->\n")

	runs, taskErrors := listRuns(t, opened)

	if len(runs) != 0 || len(taskErrors) != 1 || taskErrors[0].ID != "2" {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
}

// TestTwoCommentsForOneRunBlockTheTask proves that orka does not guess which of two records is true.
func TestTwoCommentsForOneRunBlockTheTask(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	createRun(t, opened)
	server.AddComment(1, server.Login, server.Comments(1)[0].Body)

	_, taskErrors := listRuns(t, opened)

	if len(taskErrors) != 1 || !strings.Contains(taskErrors[0].Error(), "two comments hold the Run 1/build-1") {
		t.Fatalf("taskErrors = %v", taskErrors)
	}
}

// TestADeletedRunRecordIsGoneForUpdates proves that orka stops trying to write a comment that a person deleted.
func TestADeletedRunRecordIsGoneForUpdates(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	created := createRun(t, opened)
	server.DeleteComment(server.Comments(1)[0].ID)

	err := opened.UpdateRun(created.ID, func(*run.Run) error { return nil })

	if !errors.Is(err, source.ErrRunGone) {
		t.Fatalf("UpdateRun = %v", err)
	}
}

// TestALostReplyToTheRunRecordPostFailsTheRunThatGitHubMade proves that no Run holds a place with no process.
func TestALostReplyToTheRunRecordPostFailsTheRunThatGitHubMade(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	server.LoseNextPost()

	if _, err := opened.CreateRun(run.Run{TaskID: "1", Step: "build", Worker: "claude", State: run.Running, Started: started}); err == nil {
		t.Fatal("CreateRun gave no error")
	}

	runs, _ := listRuns(t, opened)
	if len(runs) != 1 || runs[0].State != run.Failed || len(server.Comments(1)) != 1 {
		t.Fatalf("runs = %+v, comments = %d", runs, len(server.Comments(1)))
	}
}

// TestCreateTaskOpensAReadyIssue proves acceptance criterion 4.
func TestCreateTaskOpensAReadyIssue(t *testing.T) {
	server, opened := openFake(t)

	created, err := opened.CreateTask("Add a cache", "Use sqlite.", "")

	if err != nil || created.State != task.Ready || created.ID != "1" || server.GetIssue(1).Body != "Use sqlite." {
		t.Fatalf("created = %+v, %v", created, err)
	}
}

// TestCreateTaskWithAParentMakesTheIssueASubIssue proves that a split Task becomes the parent of the new Task.
func TestCreateTaskWithAParentMakesTheIssueASubIssue(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})

	created, err := opened.CreateTask("Add a cache", "Use sqlite.", "1")

	if err != nil || server.GetIssue(2).Parent != 1 || server.GetIssue(1).SubIssues != 1 {
		t.Fatalf("created = %+v, %v, parent = %d", created, err, server.GetIssue(2).Parent)
	}
}

// TestAParentIssueIsNotATaskAfterItSplits proves that the Task that an agent splits leaves the Tasks, and its child stays.
func TestAParentIssueIsNotATaskAfterItSplits(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})

	if _, err := opened.CreateTask("Add a cache", "", "1"); err != nil {
		t.Fatal(err)
	}

	tasks := listTasks(t, opened)
	if _, listed := tasks["1"]; listed || tasks["2"].State != task.Ready {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestAParentIssueThatOrkaStillReadsIsNotKeptForOnePass proves that a split Task does not come back as In Progress,
// which would let the loop start a build Run on a Task that holds no work.
func TestAParentIssueThatOrkaStillReadsIsNotKeptForOnePass(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})
	if _, listed := listTasks(t, opened)["1"]; !listed {
		t.Fatal("the issue is not a Task before the split")
	}

	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}, SubIssues: 1})

	if _, listed := listTasks(t, opened)["1"]; listed {
		t.Fatal("the parent issue is still a Task after the split")
	}
}

// TestCreateTaskNamesTheNewIssueWhenTheParentCallFails proves that the agent can tell which issue to link by hand.
func TestCreateTaskNamesTheNewIssueWhenTheParentCallFails(t *testing.T) {
	server, opened := openFake(t)

	_, err := opened.CreateTask("Add a cache", "", "99")

	want := "orka created Task 1, but cannot make it a child of Task 99"
	if err == nil || !strings.Contains(err.Error(), want) || server.GetIssue(1).State != "open" {
		t.Fatalf("error = %v", err)
	}
}

// TestSetWaitingAddsAndRemovesTheWaitingLabel proves the Waiting Label of ADR 0002.
func TestSetWaitingAddsAndRemovesTheWaitingLabel(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})

	if err := opened.SetWaiting("1", task.WaitHuman); err != nil {
		t.Fatal(err)
	}
	if labels := server.GetIssue(1).Labels; len(labels) != 2 || labels[1] != "orka:waiting: human" {
		t.Fatalf("labels = %v", labels)
	}
	if err := opened.SetWaiting("1", task.NoWait); err != nil {
		t.Fatal(err)
	}
	if labels := server.GetIssue(1).Labels; len(labels) != 1 {
		t.Fatalf("labels = %v", labels)
	}
}

// TestSetWaitingReplacesTheWaitingLabelOfAnotherReason proves that a Task shows one reason at a time.
func TestSetWaitingReplacesTheWaitingLabelOfAnotherReason(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress", "orka:waiting: human"}})

	if err := opened.SetWaiting("1", task.WaitCannotRebase); err != nil {
		t.Fatal(err)
	}

	labels := server.GetIssue(1).Labels
	if len(labels) != 2 || labels[1] != "orka:waiting: cannot rebase" {
		t.Fatalf("labels = %v", labels)
	}
}

// TestTheRemoteFormsGiveTheRepo proves how orka reads owner/name from git remote origin.
func TestTheRemoteFormsGiveTheRepo(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/jasondilworth56/orka.git": "jasondilworth56/orka", "https://github.com/a/b": "a/b",
		"git@github.com:a/b.git": "a/b", "ssh://git@github.com/a/b.git": "a/b",
	} {
		if got, err := github.ParseRemote(remote); err != nil || got != want {
			t.Errorf("ParseRemote(%q) = %q, %v", remote, got, err)
		}
	}
	for _, remote := range []string{"https://gitlab.com/a/b.git", "git@github.com:a/b/../c.git", "https://github.com/a/b?x=1"} {
		if _, err := github.ParseRemote(remote); err == nil {
			t.Errorf("ParseRemote(%q) passed", remote)
		}
	}
}

// TestALinkToAnotherHostIsRefused proves that the token cannot follow a Next link away from the API.
func TestALinkToAnotherHostIsRefused(t *testing.T) {
	server := fakegithub.New()
	t.Cleanup(server.Close)
	client, err := github.NewClientFor(server.URL+"/", "token")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.Do("GET", "https://evil.example/repos", nil, ""); err == nil || !strings.Contains(err.Error(), "another host") {
		t.Fatalf("Do = %v", err)
	}
	for _, request := range server.Requests() {
		t.Fatalf("a request reached a server: %s", request)
	}
}

// TestACollaboratorWithoutWriteAccessCannotMakeATask proves finding S4: only authors who can write to the repo make Tasks.
func TestACollaboratorWithoutWriteAccessCannotMakeATask(t *testing.T) {
	server, opened := openFake(t)
	server.Permissions["reader"], server.Permissions["writer"] = "read", "write"
	server.AddIssue(fakegithub.Issue{Number: 1, AuthorAssociation: "COLLABORATOR", Author: "reader"})
	server.AddIssue(fakegithub.Issue{Number: 2, AuthorAssociation: "MEMBER", Author: "writer"})
	server.AddIssue(fakegithub.Issue{Number: 3, AuthorAssociation: "MEMBER", Author: "outsider"})

	tasks := listTasks(t, opened)

	if _, isTask := tasks["2"]; len(tasks) != 1 || !isTask {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestAnIssueClosedAsADuplicateIsNotDone proves finding C6.
func TestAnIssueClosedAsADuplicateIsNotDone(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, State: "closed", StateReason: "duplicate"})

	if got := listTasks(t, opened)["1"]; got.State != task.NotDone || got.NotDoneReason != "duplicate" {
		t.Fatalf("Task = %+v", got)
	}
}

// TestANewItemAfterAFullLastPageShows proves finding C2: a 304 on the last page cannot hide a new page after it.
func TestANewItemAfterAFullLastPageShows(t *testing.T) {
	server, opened := openFake(t)
	server.PageSize = 2
	server.AddIssue(fakegithub.Issue{Number: 1})
	server.AddIssue(fakegithub.Issue{Number: 2})
	listTasks(t, opened)
	server.AddIssue(fakegithub.Issue{Number: 3})

	if tasks := listTasks(t, opened); len(tasks) != 3 {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestTheWaitingLabelDoesNotBlockTheNextWrite proves finding C3: orka's own Waiting Label change is not a person's change.
func TestTheWaitingLabelDoesNotBlockTheNextWrite(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress", "orka:waiting: human"}})
	tasks := listTasks(t, opened)

	if err := opened.SetWaiting("1", task.NoWait); err != nil {
		t.Fatal(err)
	}

	if err := opened.SetTaskState(tasks["1"], task.Done, ""); err != nil {
		t.Fatal(err)
	}
}

// TestAWaitingLabelWithAReasonDoesNotBlockTheNextWrite proves that the marker ignores every Waiting Label, not only the human one.
func TestAWaitingLabelWithAReasonDoesNotBlockTheNextWrite(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress", "orka:waiting: human"}})
	tasks := listTasks(t, opened)

	if err := opened.SetWaiting("1", task.WaitCannotRebase); err != nil {
		t.Fatal(err)
	}

	if err := opened.SetTaskState(tasks["1"], task.Done, ""); err != nil {
		t.Fatal(err)
	}
}

// TestBackToReadyIsNotUndoneByTheOpenRunThatOrkaKnew proves finding C1.
func TestBackToReadyIsNotUndoneByTheOpenRunThatOrkaKnew(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})
	created := createRun(t, opened)
	listRuns(t, opened)
	tasks := listTasks(t, opened)
	if err := opened.UpdateRun(created.ID, func(changed *run.Run) error {
		changed.State, changed.Failure, changed.Ended = run.Failed, "never started", started
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := opened.SetTaskState(tasks["1"], task.Ready, ""); err != nil {
		t.Fatal(err)
	}

	if got := listTasks(t, opened)["1"]; got.State != task.Ready {
		t.Fatalf("Task = %+v", got)
	}
}

// TestATaskAtWorkThatLeavesBothListsStaysForOnePass proves finding C7: a Task does not look deleted for one bad read.
func TestATaskAtWorkThatLeavesBothListsStaysForOnePass(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"orka:in progress"}})
	listTasks(t, opened)
	server.AddIssue(fakegithub.Issue{Number: 1, AuthorAssociation: "NONE"})

	if _, kept := listTasks(t, opened)["1"]; !kept {
		t.Fatal("the Task left at once")
	}
	if _, kept := listTasks(t, opened)["1"]; kept {
		t.Fatal("the Task stayed for more than one pass")
	}
}

// TestASecondaryRateLimitWithNoWaitTimePausesOrka proves finding S3: orka stops calling GitHub for a while.
func TestASecondaryRateLimitWithNoWaitTimePausesOrka(t *testing.T) {
	server, opened := openFake(t)
	server.SecondaryLimit = true
	if _, _, err := opened.ListTasks(); err == nil {
		t.Fatal("ListTasks gave no error")
	}
	before := len(server.Requests())
	server.SecondaryLimit = false

	_, _, err := opened.ListTasks()

	var limited *github.RateLimitError
	if !errors.As(err, &limited) || len(server.Requests()) != before {
		t.Fatalf("err = %v, requests after the limit = %d", err, len(server.Requests())-before)
	}
}

// TestAReplyLargerThanTheLimitIsAnError proves finding S1: a reply cut short is not read as a broken list.
func TestAReplyLargerThanTheLimitIsAnError(t *testing.T) {
	huge := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(bytes.Repeat([]byte("x"), 17<<20))
	}))
	t.Cleanup(huge.Close)
	client, err := github.NewClientFor(huge.URL+"/", "token")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.Do("GET", "repos/owner/project/issues", nil, ""); err == nil || !strings.Contains(err.Error(), "the reply is larger than") {
		t.Fatalf("Do = %v", err)
	}
}

// TestAnAPIBaseWithoutHTTPSIsRefused proves finding S5: the token never goes over plain HTTP to another machine.
func TestAnAPIBaseWithoutHTTPSIsRefused(t *testing.T) {
	t.Setenv("GITHUB_API_URL", "http://github.example.com/api/v3")
	t.Setenv("GITHUB_TOKEN", "token")

	if _, err := github.NewClient(); err == nil || !strings.Contains(err.Error(), "must use https") {
		t.Fatalf("NewClient = %v", err)
	}
}

// TestTheSourceKnowsTheReposDefaultBranch proves where a GitHub Source finds the default Base Branch.
func TestTheSourceKnowsTheReposDefaultBranch(t *testing.T) {
	_, opened := openFake(t)

	if opened.DefaultBranch() != "main" {
		t.Fatalf("DefaultBranch = %q", opened.DefaultBranch())
	}
}

// TestAPriorityLabelGivesItsPriorityInAnyLetterCase proves that GitHub compares a Priority label without case.
func TestAPriorityLabelGivesItsPriorityInAnyLetterCase(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"Priority: HIGH"}})
	server.AddIssue(fakegithub.Issue{Number: 2, Labels: []string{"priority: Low"}})

	tasks := listTasks(t, opened)

	if tasks["1"].Priority != task.High || tasks["2"].Priority != task.Low {
		t.Fatalf("priorities = %q and %q, want high and low", tasks["1"].Priority, tasks["2"].Priority)
	}
}

// TestAHITLOrAFKLabelGivesItsTaskModeInAnyLetterCase proves that GitHub compares a Task Mode label without case.
func TestAHITLOrAFKLabelGivesItsTaskModeInAnyLetterCase(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"HITL"}})
	server.AddIssue(fakegithub.Issue{Number: 2, Labels: []string{"afk"}})
	server.AddIssue(fakegithub.Issue{Number: 3})

	tasks := listTasks(t, opened)

	if tasks["1"].Mode != task.HITL || tasks["2"].Mode != task.AFK || tasks["3"].Mode != task.NoMode {
		t.Fatalf("modes = %q, %q and %q, want hitl, afk and none", tasks["1"].Mode, tasks["2"].Mode, tasks["3"].Mode)
	}
}

// TestAnIssueWithBothTheHITLAndTheAFKLabelIsATaskErrorThatNamesBoth proves that orka does not guess between two Task Modes.
func TestAnIssueWithBothTheHITLAndTheAFKLabelIsATaskErrorThatNamesBoth(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"HITL", "AFK"}})

	tasks, taskErrors, err := opened.ListTasks()

	if err != nil || len(tasks) != 0 || len(taskErrors) != 1 || taskErrors[0].ID != "1" {
		t.Fatalf("ListTasks = %v, %v, %v, want one TaskError for Task 1 and no Task", tasks, taskErrors, err)
	}
	if !strings.Contains(taskErrors[0].Error(), "issue 1: the issue has both the HITL and the AFK label") {
		t.Fatalf("TaskError = %v", taskErrors[0])
	}
}

// TestAnIssueGivesItsLabelsToTheTask proves that the Task has the labels of its issue, in the letter case that GitHub keeps.
func TestAnIssueGivesItsLabelsToTheTask(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"Orka:Triage", "bug"}})

	tasks := listTasks(t, opened)

	if want := []string{"Orka:Triage", "bug"}; !reflect.DeepEqual(tasks["1"].Labels, want) {
		t.Fatalf("labels = %q, want %q", tasks["1"].Labels, want)
	}
}

// TestTheHighestPriorityLabelOfAnIssueCounts proves that two Priority labels give the higher one.
func TestTheHighestPriorityLabelOfAnIssueCounts(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"priority: low", "priority: medium"}})

	tasks := listTasks(t, opened)

	if tasks["1"].Priority != task.Medium {
		t.Fatalf("priority = %q, want medium", tasks["1"].Priority)
	}
}

// TestAnUnknownPriorityLabelIsIgnored proves that a Priority label with an unknown name gives no Priority and no error.
func TestAnUnknownPriorityLabelIsIgnored(t *testing.T) {
	server, opened := openFake(t)
	server.AddIssue(fakegithub.Issue{Number: 1, Labels: []string{"priority: urgent"}})

	tasks := listTasks(t, opened)

	if len(tasks) != 1 || tasks["1"].Priority != task.NoPriority {
		t.Fatalf("tasks = %+v", tasks)
	}
}
