package github_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/run"
	"github.com/jasondilworth56/orka/internal/runrecord"
	"github.com/jasondilworth56/orka/internal/testtools/fakegithub"
)

// openAsApp starts a fake GitHub with the app installed on its repo, and opens a Source that signs in as the app.
func openAsApp(t *testing.T) (*fakegithub.Server, *github.Source) {
	t.Helper()
	server := fakegithub.New()
	t.Cleanup(server.Close)
	return server, openAsAppOn(t, server)
}

// openAsAppOn installs the app on server, and opens a Source that signs in as the app.
func openAsAppOn(t *testing.T, server *fakegithub.Server) *github.Source {
	t.Helper()
	key := server.InstallApp()
	client, login, err := github.NewAppClientFor(server.URL+"/", github.App{ID: fakegithub.AppID, PrivateKey: key}, fakegithub.Repo)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := github.Open(t.TempDir(), fakegithub.Repo, client, login)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// recordComment gives a comment body that holds a Run Record of a Done Run.
func recordComment(t *testing.T, id string) string {
	t.Helper()
	fields, err := runrecord.Encode(run.Run{ID: id, Worker: "claude", State: run.Done, Outcome: run.OutcomeDone, Started: started}, runrecord.NoDashes)
	if err != nil {
		t.Fatal(err)
	}
	return "x\n\n<!-- orka-run\n" + string(fields) + "-->\n"
}

// TestTheAppWritesTheRunRecordAsItsOwnLogin proves that a Run Record comment comes from the app, not the person.
func TestTheAppWritesTheRunRecordAsItsOwnLogin(t *testing.T) {
	server, opened := openAsApp(t)
	server.AddIssue(fakegithub.Issue{Number: 1})

	created := createRun(t, opened)

	runs, taskErrors := listRuns(t, opened)
	comments := server.Comments(1)
	if len(comments) != 1 || comments[0].Login != fakegithub.AppLogin || len(runs) != 1 || runs[0].ID != created.ID || len(taskErrors) != 0 {
		t.Fatalf("comments = %+v, runs = %+v, taskErrors = %v", comments, runs, taskErrors)
	}
}

// TestWithTheAppARunRecordByThePersonsAccountIsNotRead proves that the trust rule uses the app's login.
func TestWithTheAppARunRecordByThePersonsAccountIsNotRead(t *testing.T) {
	server, opened := openAsApp(t)
	server.AddIssue(fakegithub.Issue{Number: 1})
	server.AddComment(1, server.Login, recordComment(t, "1/build-1"))

	runs, taskErrors := listRuns(t, opened)

	if len(runs) != 0 || len(taskErrors) != 0 {
		t.Fatalf("runs = %+v, taskErrors = %v", runs, taskErrors)
	}
}

// TestAnIssueThatTheAppOpenedIsATask proves that orka task create gives a Task when orka signs in as the app.
func TestAnIssueThatTheAppOpenedIsATask(t *testing.T) {
	server, opened := openAsApp(t)

	created, err := opened.CreateTask("Add a cache", "Use sqlite.", "")
	if err != nil {
		t.Fatal(err)
	}

	if author := server.GetIssue(1).Author; author != fakegithub.AppLogin {
		t.Fatalf("author = %q", author)
	}
	if _, listed := listTasks(t, opened)[created.ID]; !listed {
		t.Fatal("the issue that the app opened is not a Task")
	}
}

// TestTheAppGetsANewTokenBeforeTheOldOneExpires proves that a long run of orka keeps working after the first hour.
func TestTheAppGetsANewTokenBeforeTheOldOneExpires(t *testing.T) {
	server := fakegithub.New()
	t.Cleanup(server.Close)
	server.TokenLife = 2 * time.Minute
	opened := openAsAppOn(t, server)
	server.AddIssue(fakegithub.Issue{Number: 1})
	listTasks(t, opened)
	before := server.TokensMade()

	listTasks(t, opened)

	if server.TokensMade() <= before {
		t.Fatalf("tokens made = %d before and %d after", before, server.TokensMade())
	}
}

// TestAWrongPrivateKeyIsRefusedWhenOrkaSignsIn proves that orka says what to check when GitHub refuses the app.
func TestAWrongPrivateKeyIsRefusedWhenOrkaSignsIn(t *testing.T) {
	server := fakegithub.New()
	t.Cleanup(server.Close)
	server.InstallApp()
	other := fakegithub.New()
	t.Cleanup(other.Close)
	otherKey := other.InstallApp()

	_, _, err := github.NewAppClientFor(server.URL+"/", github.App{ID: fakegithub.AppID, PrivateKey: otherKey}, fakegithub.Repo)

	if err == nil || !strings.Contains(err.Error(), "check its ID and private key") {
		t.Fatalf("err = %v", err)
	}
}

// TestAnAppThatIsNotInstalledOnTheRepoIsRefusedWithAClearMessage proves that orka tells the person to install the app.
func TestAnAppThatIsNotInstalledOnTheRepoIsRefusedWithAClearMessage(t *testing.T) {
	server := fakegithub.New()
	t.Cleanup(server.Close)
	key := server.InstallApp()

	_, _, err := github.NewAppClientFor(server.URL+"/", github.App{ID: fakegithub.AppID, PrivateKey: key}, "someone/other-repo")

	if err == nil || !strings.Contains(err.Error(), "is not installed on someone/other-repo: install it there") {
		t.Fatalf("err = %v", err)
	}
}

// TestAPrivateKeyThatIsNotPEMIsRefused proves that orka refuses a file that is not the key that GitHub gave.
func TestAPrivateKeyThatIsNotPEMIsRefused(t *testing.T) {
	if _, err := github.ParsePrivateKey([]byte("not a key")); err == nil || !strings.Contains(err.Error(), "RSA PRIVATE KEY") {
		t.Fatalf("err = %v", err)
	}
}
