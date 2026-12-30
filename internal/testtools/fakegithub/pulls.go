package fakegithub

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// PullRequest is one pull request on the server. Its head commit, how far it is behind and its conflicts come from the
// branches in the server's GitFolder.
type PullRequest struct {
	Number int
	Head   string
	Base   string
	State  string
	Merged bool
	// MergeMethod is the method of the merge that merged the pull request.
	MergeMethod string
	// ChecksPending is how many more reads of the checks show them in progress. An update of the branch sets it to 1,
	// because CI runs again on the new commit.
	ChecksPending int
	// FailedCheck is the name of a check that fails, or empty if every check passes.
	FailedCheck string
	// RefuseMerges is how many more merges the server refuses because the base branch moved.
	RefuseMerges int
	// LateChecks makes an update of the branch give no checks on the next read, as before CI starts on the new commit.
	LateChecks bool
	// ChecksMissing is how many more reads of the checks give no checks.
	ChecksMissing int
}

// AddPullRequest puts an open pull request on the server.
func (server *Server) AddPullRequest(pull PullRequest) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if pull.State == "" {
		pull.State = "open"
	}
	server.pulls[pull.Number] = &pull
}

// GetPullRequest gives a copy of a pull request.
func (server *Server) GetPullRequest(number int) PullRequest {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return *server.pulls[number]
}

// servePulls serves the pull request, compare and check calls. It reports false for a path that is not one of them.
func (server *Server) servePulls(writer http.ResponseWriter, request *http.Request, path string) bool {
	base := "/repos/" + Repo
	parts := strings.Split(strings.TrimPrefix(path, base+"/"), "/")
	switch {
	case request.Method == "GET" && path == base+"/pulls":
		server.listPulls(writer, request)
	case len(parts) == 2 && parts[0] == "pulls" && request.Method == "GET":
		server.withPull(writer, parts[1], func(pull *PullRequest) { server.writeJSON(writer, request, server.pullJSON(pull)) })
	case len(parts) == 3 && parts[0] == "pulls" && parts[2] == "update-branch" && request.Method == "PUT":
		server.withPull(writer, parts[1], func(pull *PullRequest) { server.updateBranch(writer, request, pull) })
	case len(parts) == 3 && parts[0] == "pulls" && parts[2] == "merge" && request.Method == "PUT":
		server.withPull(writer, parts[1], func(pull *PullRequest) { server.mergePull(writer, request, pull) })
	case len(parts) == 2 && parts[0] == "compare" && request.Method == "GET":
		server.compare(writer, request, parts[1])
	case len(parts) == 3 && parts[0] == "commits" && parts[2] == "check-runs" && request.Method == "GET":
		server.checkRuns(writer, request, parts[1])
	default:
		return false
	}
	return true
}

// withPull calls serve with the pull request whose number is in the path, or gives a 404.
func (server *Server) withPull(writer http.ResponseWriter, number string, serve func(*PullRequest)) {
	pull := server.pulls[atoi(number)]
	if pull == nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	serve(pull)
}

func (server *Server) listPulls(writer http.ResponseWriter, request *http.Request) {
	owner, _, _ := strings.Cut(Repo, "/")
	head := request.URL.Query().Get("head")
	items := []any{}
	for _, pull := range server.pulls {
		if head == "" || head == owner+":"+pull.Head {
			items = append(items, server.pullJSON(pull))
		}
	}
	server.writeJSON(writer, request, items)
}

func (server *Server) pullJSON(pull *PullRequest) map[string]any {
	encoded := map[string]any{
		"number": pull.Number, "state": pull.State, "draft": false, "merged_at": nil, "mergeable": !server.conflicts(pull),
		"html_url": fmt.Sprintf("%s/%s/pull/%d", server.URL, Repo, pull.Number),
		"head":     map[string]string{"ref": pull.Head, "sha": server.headSHA(pull)},
		"base":     map[string]string{"ref": pull.Base},
	}
	if pull.Merged {
		encoded["merged_at"] = time.Now().UTC().Format(time.RFC3339)
	}
	return encoded
}

func (server *Server) updateBranch(writer http.ResponseWriter, request *http.Request, pull *PullRequest) {
	var asked struct {
		ExpectedHeadSHA string `json:"expected_head_sha"`
	}
	_ = json.NewDecoder(request.Body).Decode(&asked)
	switch {
	case asked.ExpectedHeadSHA != "" && asked.ExpectedHeadSHA != server.headSHA(pull):
		http.Error(writer, `{"message":"expected head sha didn't match current head ref."}`, http.StatusUnprocessableEntity)
		return
	case server.conflicts(pull):
		http.Error(writer, `{"message":"merge conflict between base and head"}`, http.StatusUnprocessableEntity)
		return
	}
	if err := server.mergeBranch(pull.Base, pull.Head); err != nil {
		http.Error(writer, fmt.Sprintf(`{"message":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	pull.ChecksPending = 1
	if pull.LateChecks {
		pull.ChecksPending, pull.ChecksMissing = 0, 1
	}
	writer.WriteHeader(http.StatusAccepted)
	server.writeJSON(writer, request, map[string]string{"message": "Updating pull request branch."})
}

func (server *Server) mergePull(writer http.ResponseWriter, request *http.Request, pull *PullRequest) {
	var asked struct {
		SHA         string `json:"sha"`
		MergeMethod string `json:"merge_method"`
	}
	_ = json.NewDecoder(request.Body).Decode(&asked)
	switch {
	case pull.State != "open":
		http.Error(writer, `{"message":"Pull Request is not mergeable"}`, http.StatusMethodNotAllowed)
	case asked.SHA != "" && asked.SHA != server.headSHA(pull):
		http.Error(writer, `{"message":"Head branch was modified. Review and try the merge again."}`, http.StatusConflict)
	case pull.RefuseMerges > 0:
		pull.RefuseMerges--
		http.Error(writer, `{"message":"Base branch was modified. Review and try the merge again."}`, http.StatusMethodNotAllowed)
	case server.conflicts(pull) || pull.ChecksPending > 0 || pull.FailedCheck != "":
		http.Error(writer, `{"message":"Pull Request is not mergeable"}`, http.StatusMethodNotAllowed)
	default:
		if err := server.mergeBranch(pull.Head, pull.Base); err != nil {
			http.Error(writer, fmt.Sprintf(`{"message":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		pull.State, pull.Merged, pull.MergeMethod = "closed", true, asked.MergeMethod
		server.writeJSON(writer, request, map[string]any{"merged": true, "message": "Pull Request successfully merged"})
	}
}

// mergeBranch merges the branch from into the branch into, in GitFolder, with a merge commit.
func (server *Server) mergeBranch(from, into string) error {
	tree, err := server.git("merge-tree", "--write-tree", "refs/heads/"+into, "refs/heads/"+from)
	if err != nil {
		return err
	}
	commit, err := server.git("commit-tree", tree, "-p", "refs/heads/"+into, "-p", "refs/heads/"+from, "-m", "Merge branch '"+from+"' into "+into)
	if err != nil {
		return err
	}
	_, err = server.git("update-ref", "refs/heads/"+into, commit)
	return err
}

func (server *Server) compare(writer http.ResponseWriter, request *http.Request, escaped string) {
	refs, _ := url.PathUnescape(escaped)
	base, head, found := strings.Cut(refs, "...")
	if !found {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	count, err := server.git("rev-list", "--count", head+"..refs/heads/"+base)
	if err != nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	server.writeJSON(writer, request, map[string]int{"behind_by": atoi(count)})
}

// checkRuns gives the checks of the pull request whose head is at the commit.
func (server *Server) checkRuns(writer http.ResponseWriter, request *http.Request, sha string) {
	checks := []any{}
	for _, pull := range server.pulls {
		if server.headSHA(pull) != sha {
			continue
		}
		switch {
		case pull.ChecksMissing > 0:
			pull.ChecksMissing--
		case pull.ChecksPending > 0:
			pull.ChecksPending--
			checks = append(checks, map[string]any{"name": "test", "status": "in_progress", "conclusion": nil})
		case pull.FailedCheck != "":
			checks = append(checks, map[string]any{"name": pull.FailedCheck, "status": "completed", "conclusion": "failure"})
		default:
			checks = append(checks, map[string]any{"name": "test", "status": "completed", "conclusion": "success"})
		}
	}
	server.writeJSON(writer, request, map[string]any{"total_count": len(checks), "check_runs": checks})
}

// headSHA gives the commit of the head branch in GitFolder, or empty if the branch is not there.
func (server *Server) headSHA(pull *PullRequest) string {
	sha, _ := server.git("rev-parse", "--verify", "--quiet", "refs/heads/"+pull.Head)
	return sha
}

// conflicts reports whether a merge of the head branch into the base branch in GitFolder has a conflict.
func (server *Server) conflicts(pull *PullRequest) bool {
	_, err := server.git("merge-tree", "--write-tree", "--no-messages", "refs/heads/"+pull.Base, "refs/heads/"+pull.Head)
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 1
}

// git runs git in GitFolder, as a fixed person, and gives the first line of its output.
func (server *Server) git(args ...string) (string, error) {
	command := exec.Command("git", append([]string{"-C", server.GitFolder}, args...)...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_NAME=GitHub", "GIT_AUTHOR_EMAIL=noreply@github.com",
		"GIT_COMMITTER_NAME=GitHub", "GIT_COMMITTER_EMAIL=noreply@github.com")
	output, err := command.Output()
	first, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return first, err
}
