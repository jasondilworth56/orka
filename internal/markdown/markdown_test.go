package markdown_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/task"
	"github.com/jasondilworth56/orka/internal/testproject"
)

// listTasks opens the Markdown Source of the project and lists its Tasks.
func listTasks(t *testing.T, project string) ([]task.Task, []source.TaskError) {
	t.Helper()
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	tasks, taskErrors, err := markdownSource.ListTasks()
	if err != nil {
		t.Fatal(err)
	}
	return tasks, taskErrors
}

// onlyTaskError lists the Tasks of a project with one bad file and returns its TaskError text.
func onlyTaskError(t *testing.T, files map[string]string) string {
	t.Helper()
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, files))
	if len(tasks) != 0 || len(taskErrors) != 1 {
		t.Fatalf("tasks = %+v, taskErrors = %v, want one TaskError", tasks, taskErrors)
	}
	return taskErrors[0].Error()
}

// TestATaskFileGivesATaskWithItsFields proves how a Task file maps to a Task.
func TestATaskFileGivesATaskWithItsFields(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{
		"add-the-lock-file.md": "---\ntitle: Add the lock file\nstate: in progress\n---\nThe body.\n",
	})

	tasks, taskErrors := listTasks(t, project)

	want := task.Task{ID: "add-the-lock-file", Title: "Add the lock file", State: task.InProgress, URL: filepath.Join(project, ".tasks", "add-the-lock-file.md")}
	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].Marker == "" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
	if tasks[0].Marker = ""; !reflect.DeepEqual(tasks[0], want) {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestAMarkdownTaskHasTheAbsolutePathOfItsFileAsItsAddress proves that the board can open a Markdown Task in its Source.
func TestAMarkdownTaskHasTheAbsolutePathOfItsFileAsItsAddress(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"})
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	created, err := markdownSource.CreateTask("New one", "", "")
	if err != nil {
		t.Fatal(err)
	}

	listed, _ := listTasks(t, project)

	for _, got := range []task.Task{listed[0], created} {
		if want := filepath.Join(project, ".tasks", got.ID+".md"); got.URL != want || !filepath.IsAbs(got.URL) {
			t.Errorf("Task %s URL = %q, want %q", got.ID, got.URL, want)
		}
	}
}

// TestTasksComeBackInOrderOfTheirID proves that each pass sees the Tasks in the same order.
func TestTasksComeBackInOrderOfTheirID(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{
		"b.md": "---\ntitle: B\n---\n",
		"a.md": "---\ntitle: A\n---\n",
	})

	tasks, _ := listTasks(t, project)

	if len(tasks) != 2 || tasks[0].ID != "a" || tasks[1].ID != "b" {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestATaskWithNoStateIsReady proves that a new Task starts in Ready.
func TestATaskWithNoStateIsReady(t *testing.T) {
	tasks, _ := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\n"}))

	if len(tasks) != 1 || tasks[0].State != task.Ready {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestEmptyFrontmatterIsATaskWithNoFields proves that two --- lines alone make a Ready Task.
func TestEmptyFrontmatterIsATaskWithNoFields(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\n---\nBody\n"}))

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].State != task.Ready {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestANotDoneTaskKeepsItsReason proves that the reason field gives the Not Done Reason.
func TestANotDoneTaskKeepsItsReason(t *testing.T) {
	tasks, _ := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\nstate: not done\nreason: punted\n---\n"}))

	if len(tasks) != 1 || tasks[0].State != task.NotDone || tasks[0].NotDoneReason != "punted" {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// TestCRLFLineEndsAndAByteOrderMarkAreRead proves that a file saved on Windows is still a Task.
func TestCRLFLineEndsAndAByteOrderMarkAreRead(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "\ufeff---\r\ntitle: A\r\n---\r\nBody\r\n"}))

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].Title != "A" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestLoneCRLineEndsAreRead proves that a file saved with old Mac line ends is still a Task.
func TestLoneCRLineEndsAreRead(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\rtitle: A\r---\r"}))

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].Title != "A" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestADashLineInTheBodyIsNotFrontmatter proves that the split happens at the first closing line only.
func TestADashLineInTheBodyIsNotFrontmatter(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\ntitle: A\n---\none\n---\nstate: done\n"}))

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].State != task.Ready {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestASecondYAMLDocumentInFrontmatterIsATaskError proves that keys after a ... line are not dropped.
func TestASecondYAMLDocumentInFrontmatterIsATaskError(t *testing.T) {
	message := onlyTaskError(t, map[string]string{"a.md": "---\ntitle: A\n...\nstate: done\n---\n"})

	testproject.AssertContains(t, message, "second YAML document")
}

// TestABadFileDoesNotHideTheOtherTasks proves that one TaskError leaves the good Tasks in the list.
func TestABadFileDoesNotHideTheOtherTasks(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{
		"good.md": "---\ntitle: Good\n---\n",
		"bad.md":  "no frontmatter\n",
	}))

	if len(tasks) != 1 || tasks[0].ID != "good" || len(taskErrors) != 1 || taskErrors[0].Ref != ".tasks/bad.md" || taskErrors[0].ID != "bad" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestAnEmptyFileIsATaskError proves that a file that an editor is writing does not look like a Ready Task.
func TestAnEmptyFileIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": ""}), ".tasks/a.md", "no frontmatter")
}

// TestAFileWithNoFrontmatterIsATaskError proves that a plain Markdown file is not read as a Task.
func TestAFileWithNoFrontmatterIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "# A\n"}), "no frontmatter", "---")
}

// TestUnclosedFrontmatterIsATaskError proves that a file with one --- line is not a Task.
func TestUnclosedFrontmatterIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\ntitle: A\n"}), "no closing ---")
}

// TestAnUnknownKeyIsATaskErrorWithItsLineInTheFile proves that a typo such as stat is named at its real line.
func TestAnUnknownKeyIsATaskErrorWithItsLineInTheFile(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\ntitle: A\nstat: done\n---\n"}), `line 3: unknown key "stat"`)
}

// TestAnUnknownStateIsATaskError proves that a state outside the four Task States is not read.
func TestAnUnknownStateIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\nstate: doing\n---\n"}), `unknown state "doing"`)
}

// TestAPriorityFieldGivesTheTaskItsPriority proves that the priority field gives the Task its Priority.
func TestAPriorityFieldGivesTheTaskItsPriority(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\npriority: high\n---\n"}))

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].Priority != task.High {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestALabelsFieldGivesTheTaskItsLabels proves that the labels field gives the Task its Task Labels.
func TestALabelsFieldGivesTheTaskItsLabels(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\nlabels: [orka:triage, bug]\n---\n"}))

	if want := []string{"orka:triage", "bug"}; len(taskErrors) != 0 || len(tasks) != 1 || !reflect.DeepEqual(tasks[0].Labels, want) {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestALabelsFieldThatIsNotAListIsATaskError proves that a text where a list belongs is not read.
func TestALabelsFieldThatIsNotAListIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\nlabels: orka:triage\n---\n"}), "line 2: cannot unmarshal")
}

// TestAnUnknownPriorityIsATaskError proves that a Priority outside high, medium and low is not read.
func TestAnUnknownPriorityIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\npriority: urgent\n---\n"}), `unknown priority "urgent": use high, medium or low`)
}

// TestAModeFieldGivesTheTaskItsTaskMode proves that the mode field gives the Task its Task Mode.
func TestAModeFieldGivesTheTaskItsTaskMode(t *testing.T) {
	tasks, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"a.md": "---\nmode: afk\n---\n"}))

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].Mode != task.AFK {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestAnUnknownModeIsATaskError proves that a Task Mode outside hitl and afk is not read.
func TestAnUnknownModeIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\nmode: alone\n---\n"}), `unknown mode "alone": use hitl or afk`)
}

// TestNotDoneWithNoReasonIsATaskError proves that a Not Done Task must say why.
func TestNotDoneWithNoReasonIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\nstate: not done\n---\n"}), "reason")
}

// TestAReasonOnATaskThatIsNotNotDoneIsATaskError proves that a reason belongs only to a Not Done Task.
func TestAReasonOnATaskThatIsNotNotDoneIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\nstate: done\nreason: punted\n---\n"}), "reason", "not done")
}

// TestAFileNameOutsideTheIDRuleIsATaskError proves that upper case, spaces and a leading hyphen are refused.
func TestAFileNameOutsideTheIDRuleIsATaskError(t *testing.T) {
	for _, name := range []string{"Fix.MD", "fix.MD", "Fix.md", "has space.md", "-x.md", "notes.txt", "a.md.md"} {
		message := onlyTaskError(t, map[string]string{name: "---\n---\n"})

		testproject.AssertContains(t, message, ".tasks/"+name, "lower-case letters, digits and hyphens")
	}
}

// TestABadFileNameGivesATaskErrorWithNoID proves that the loop cannot match a bad name to a Task.
func TestABadFileNameGivesATaskErrorWithNoID(t *testing.T) {
	_, taskErrors := listTasks(t, testproject.WithTasks(t, map[string]string{"Fix.md": "---\n---\n"}))

	if len(taskErrors) != 1 || taskErrors[0].ID != "" {
		t.Fatalf("taskErrors = %+v", taskErrors)
	}
}

// TestAnIDOfSixtyFiveCharactersIsATaskError proves the length limit on a Task ID.
func TestAnIDOfSixtyFiveCharactersIsATaskError(t *testing.T) {
	onlyTaskError(t, map[string]string{strings.Repeat("a", 65) + ".md": "---\n---\n"})
}

// TestDotFilesAreSkipped proves that editor files such as .#a.md and .DS_Store give no TaskError.
func TestDotFilesAreSkipped(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{".DS_Store": "x"})
	if err := os.Symlink("nowhere", filepath.Join(project, ".tasks", ".#a.md")); err != nil {
		t.Fatal(err)
	}

	tasks, taskErrors := listTasks(t, project)

	if len(tasks) != 0 || len(taskErrors) != 0 {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestASubfolderIsATaskError proves that a folder in .tasks is named, not skipped.
func TestASubfolderIsATaskError(t *testing.T) {
	project := testproject.WithTasks(t, nil)
	if err := os.Mkdir(filepath.Join(project, ".tasks", "old"), 0o750); err != nil {
		t.Fatal(err)
	}

	_, taskErrors := listTasks(t, project)

	if len(taskErrors) != 1 || taskErrors[0].Ref != ".tasks/old" {
		t.Fatalf("taskErrors = %v", taskErrors)
	}
}

// TestASymlinkedTaskFileIsATaskError proves that a Task file cannot point at a secret outside the project.
func TestASymlinkedTaskFileIsATaskError(t *testing.T) {
	project := testproject.WithTasks(t, nil)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("---\ntitle: key\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(project, ".tasks", "a.md")); err != nil {
		t.Fatal(err)
	}

	tasks, taskErrors := listTasks(t, project)

	if len(tasks) != 0 || len(taskErrors) != 1 || !strings.Contains(taskErrors[0].Error(), "symlink") {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestATaskFileOverOneMebibyteIsATaskError proves that orka does not read a huge file.
func TestATaskFileOverOneMebibyteIsATaskError(t *testing.T) {
	huge := "---\n---\n" + strings.Repeat("a", 1<<20)

	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": huge}), "larger than")
}

// TestOpenRefusesAMissingTasksFolder proves the start-up check for a project with no Tasks folder.
func TestOpenRefusesAMissingTasksFolder(t *testing.T) {
	_, err := markdown.Open(t.TempDir())

	if err == nil || err.Error() != ".tasks: not found" {
		t.Fatalf("Open error = %v", err)
	}
}

// TestOpenRefusesATasksFolderThatIsASymlink proves that the Tasks folder cannot point at another project.
func TestOpenRefusesATasksFolderThatIsASymlink(t *testing.T) {
	project := t.TempDir()
	if err := os.Symlink(testproject.WithTasks(t, nil), filepath.Join(project, ".tasks")); err != nil {
		t.Fatal(err)
	}

	_, err := markdown.Open(project)

	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Open error = %v", err)
	}
}

// TestListTasksFailsWhenTheTasksFolderIsDeleted proves that a lost folder is an error, not an empty list.
func TestListTasksFailsWhenTheTasksFolderIsDeleted(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{"a.md": "---\n---\n"})
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(project, ".tasks")); err != nil {
		t.Fatal(err)
	}

	_, _, err = markdownSource.ListTasks()

	if err == nil || strings.Contains(err.Error(), project) {
		t.Fatalf("ListTasks error = %v, want an error with no absolute path", err)
	}
}

// TestATaskThatAnotherFileNamesAsParentIsNotATask proves that a split Task leaves the Tasks and its children stay.
func TestATaskThatAnotherFileNamesAsParentIsNotATask(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{
		"big.md":   "---\ntitle: Big\nstate: in progress\n---\n",
		"small.md": "---\ntitle: Small\nparent: big\n---\n",
	})

	tasks, taskErrors := listTasks(t, project)

	if len(taskErrors) != 0 || len(tasks) != 1 || tasks[0].ID != "small" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestAParentStaysHiddenWhenItsChildFileHasAnotherProblem proves that one bad edit does not start work on a split Task.
func TestAParentStaysHiddenWhenItsChildFileHasAnotherProblem(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{
		"big.md":   "---\ntitle: Big\nstate: in progress\n---\n",
		"small.md": "---\ntitle: Small\nparent: big\nstat: done\n---\n",
	})

	tasks, taskErrors := listTasks(t, project)

	if len(tasks) != 0 || len(taskErrors) != 1 || taskErrors[0].ID != "small" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestAParentStaysHiddenWhenItsChildFileHasAYAMLSyntaxError proves that a child the YAML reader cannot read still names its parent.
func TestAParentStaysHiddenWhenItsChildFileHasAYAMLSyntaxError(t *testing.T) {
	assertOnlyChildErrorIsListed(t, "---\ntitle: \"Small\nparent: big\n---\n")
}

// TestAParentStaysHiddenWhenItsChildFileHasNoClosingLine proves that a child with no closing --- line still names its parent.
func TestAParentStaysHiddenWhenItsChildFileHasNoClosingLine(t *testing.T) {
	assertOnlyChildErrorIsListed(t, "---\ntitle: Small\nparent: big\n")
}

// TestAParentStaysHiddenWhenItsChildFileIndentsWithATab proves that a tab, which YAML refuses, does not hide the parent field.
func TestAParentStaysHiddenWhenItsChildFileIndentsWithATab(t *testing.T) {
	assertOnlyChildErrorIsListed(t, "---\ntitle: Small\n\tparent: big\n---\n")
}

// TestAParentStaysHiddenWhenItsChildFileHasADuplicateKey proves that a key written two times does not hide the parent field.
func TestAParentStaysHiddenWhenItsChildFileHasADuplicateKey(t *testing.T) {
	assertOnlyChildErrorIsListed(t, "---\ntitle: Small\ntitle: Smaller\nparent: big\n---\n")
}

// assertOnlyChildErrorIsListed checks that an In Progress parent stays hidden when small.md has this bad content.
func assertOnlyChildErrorIsListed(t *testing.T, childContent string) {
	t.Helper()
	project := testproject.WithTasks(t, map[string]string{
		"big.md":   "---\ntitle: Big\nstate: in progress\n---\n",
		"small.md": childContent,
	})

	tasks, taskErrors := listTasks(t, project)

	if len(tasks) != 0 || len(taskErrors) != 1 || taskErrors[0].ID != "small" {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestAParentThatIsNotATaskIDIsATaskError proves that a typo in the parent field is named.
func TestAParentThatIsNotATaskIDIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\ntitle: A\nparent: ../b\n---\n"}), `parent "../b" is not the ID of another Task`)
}

// TestATaskThatNamesItselfAsParentIsATaskError proves that a Task cannot hide itself.
func TestATaskThatNamesItselfAsParentIsATaskError(t *testing.T) {
	testproject.AssertContains(t, onlyTaskError(t, map[string]string{"a.md": "---\ntitle: A\nparent: a\n---\n"}), `parent "a" is not the ID of another Task`)
}

// TestTwoTasksThatNameEachOtherAsParentAreBothATaskError proves that a loop of parent fields is named and not hidden.
func TestTwoTasksThatNameEachOtherAsParentAreBothATaskError(t *testing.T) {
	project := testproject.WithTasks(t, map[string]string{
		"first.md":  "---\ntitle: First\nparent: second\n---\n",
		"second.md": "---\ntitle: Second\nparent: first\n---\n",
	})

	tasks, taskErrors := listTasks(t, project)

	if len(tasks) != 0 || len(taskErrors) != 2 || !strings.Contains(taskErrors[0].Err.Error(), "names this Task as its own parent") {
		t.Fatalf("tasks = %+v, taskErrors = %v", tasks, taskErrors)
	}
}

// TestCreateTaskWithAParentWritesTheParentField proves that the link lives in the file of the child.
func TestCreateTaskWithAParentWritesTheParentField(t *testing.T) {
	project := testproject.WithTasks(t, nil)
	markdownSource, err := markdown.Open(project)
	if err != nil {
		t.Fatal(err)
	}

	created, err := markdownSource.CreateTask("Add a cache", "Use sqlite.", "big")

	content, readErr := os.ReadFile(filepath.Join(project, ".tasks", created.ID+".md"))
	if err != nil || readErr != nil || string(content) != "---\ntitle: Add a cache\nparent: big\n---\nUse sqlite.\n" {
		t.Fatalf("created = %+v, %v, file = %q, %v", created, err, content, readErr)
	}
}

// TestCreateTaskRefusesAParentThatIsNotATaskID proves that the parent field cannot hold other YAML.
func TestCreateTaskRefusesAParentThatIsNotATaskID(t *testing.T) {
	markdownSource, err := markdown.Open(testproject.WithTasks(t, nil))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := markdownSource.CreateTask("Add a cache", "", "a\nstate: done"); err == nil {
		t.Fatal("CreateTask gave no error")
	}
}
