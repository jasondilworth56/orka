package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ErrRefused is the error of a merge or a branch update that GitHub refused, such as after the base branch or the head moved.
var ErrRefused = errors.New("GitHub refused")

// Pulls reads and merges the pull requests of one repo.
type Pulls struct {
	Client Client
	Repo   string
}

// PullRequest is what orka reads of one pull request.
type PullRequest struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	// MergedAt is set on a merged pull request. The list of pull requests gives no merged field.
	MergedAt *string `json:"merged_at"`
	// Mergeable is nil while GitHub still works out whether the pull request has conflicts.
	Mergeable *bool  `json:"mergeable"`
	HTMLURL   string `json:"html_url"`
	Head      struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// Merged reports whether the pull request is merged.
func (pull PullRequest) Merged() bool {
	return pull.MergedAt != nil && *pull.MergedAt != ""
}

// HasConflicts reports whether GitHub found conflicts between the pull request and its base branch.
func (pull PullRequest) HasConflicts() bool {
	return pull.Mergeable != nil && !*pull.Mergeable
}

// CheckRun is one check on a commit, such as a CI job.
type CheckRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// Passed reports whether a completed check gives no reason to stop a merge.
func (check CheckRun) Passed() bool {
	return check.Conclusion == "success" || check.Conclusion == "neutral" || check.Conclusion == "skipped"
}

// Find gives the pull request whose head is the branch: the open one, or else the merged one. It reports false if there is none.
func (pulls Pulls) Find(branch string) (PullRequest, bool, error) {
	owner, _, _ := strings.Cut(pulls.Repo, "/")
	reply, err := pulls.Client.Do("GET", "repos/"+pulls.Repo+"/pulls?state=all&per_page=100&head="+url.QueryEscape(owner+":"+branch), nil, "")
	if err != nil {
		return PullRequest{}, false, err
	}
	var listed []PullRequest
	if err := json.Unmarshal(reply.Body, &listed); err != nil {
		return PullRequest{}, false, fmt.Errorf("GitHub gave a list of pull requests that orka cannot read: %w", err)
	}
	var merged *PullRequest
	for index, pull := range listed {
		if pull.State == "open" {
			full, err := pulls.Get(pull.Number)
			return full, err == nil, err
		}
		if pull.Merged() && merged == nil {
			merged = &listed[index]
		}
	}
	if merged != nil {
		return *merged, true, nil
	}
	return PullRequest{}, false, nil
}

// Get reads one pull request, with the mergeable field that only this call gives.
func (pulls Pulls) Get(number int) (PullRequest, error) {
	var pull PullRequest
	err := getJSON(pulls.Client, fmt.Sprintf("repos/%s/pulls/%d", pulls.Repo, number), &pull)
	return pull, err
}

// BehindBy gives the number of commits of the base branch that the head commit does not have.
func (pulls Pulls) BehindBy(base, headSHA string) (int, error) {
	var compared struct {
		BehindBy int `json:"behind_by"`
	}
	path := "repos/" + pulls.Repo + "/compare/" + url.PathEscape(base) + "..." + url.PathEscape(headSHA)
	if err := getJSON(pulls.Client, path, &compared); err != nil {
		return 0, err
	}
	return compared.BehindBy, nil
}

// UpdateBranch merges the base branch into the head branch on GitHub, if the head is still at headSHA. An update that
// GitHub refuses gives ErrRefused with GitHub's reason.
func (pulls Pulls) UpdateBranch(number int, headSHA string) error {
	reply, err := pulls.Client.Do("PUT", fmt.Sprintf("repos/%s/pulls/%d/update-branch", pulls.Repo, number), map[string]string{"expected_head_sha": headSHA}, "")
	if reply.Status == http.StatusUnprocessableEntity {
		return fmt.Errorf("%w the update of the branch: %s", ErrRefused, gitHubMessage(reply.Body))
	}
	return err
}

// CheckRuns gives the checks on a commit.
func (pulls Pulls) CheckRuns(sha string) ([]CheckRun, error) {
	var checks struct {
		CheckRuns []CheckRun `json:"check_runs"`
	}
	if err := getJSON(pulls.Client, "repos/"+pulls.Repo+"/commits/"+url.PathEscape(sha)+"/check-runs?per_page=100", &checks); err != nil {
		return nil, err
	}
	return checks.CheckRuns, nil
}

// MergeMethod gives the merge method of the repo: a merge commit if the repo allows it, or else the method that it allows.
func (pulls Pulls) MergeMethod() (string, error) {
	var allowed struct {
		MergeCommit bool `json:"allow_merge_commit"`
		Squash      bool `json:"allow_squash_merge"`
		Rebase      bool `json:"allow_rebase_merge"`
	}
	if err := getJSON(pulls.Client, "repos/"+pulls.Repo, &allowed); err != nil {
		return "", err
	}
	switch {
	case allowed.Squash && !allowed.MergeCommit:
		return "squash", nil
	case allowed.Rebase && !allowed.MergeCommit:
		return "rebase", nil
	}
	// GitHub leaves these fields out for some tokens, so a reply with none of them gets the default method.
	return "merge", nil
}

// Merge merges the pull request with the method, if its head is still at headSHA. A merge that GitHub refuses gives
// ErrRefused with GitHub's reason.
func (pulls Pulls) Merge(number int, headSHA, method string) error {
	reply, err := pulls.Client.Do("PUT", fmt.Sprintf("repos/%s/pulls/%d/merge", pulls.Repo, number), map[string]string{"sha": headSHA, "merge_method": method}, "")
	if reply.Status == http.StatusMethodNotAllowed || reply.Status == http.StatusConflict {
		return fmt.Errorf("%w the merge: %s", ErrRefused, gitHubMessage(reply.Body))
	}
	return err
}

// Pulls gives the pull requests of the repo of the Source, with the same sign-in.
func (githubSource *Source) Pulls() Pulls {
	return Pulls{Client: githubSource.client, Repo: githubSource.repo}
}
