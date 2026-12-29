package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/markdown"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
)

// openSource opens the Source that the Project Settings name.
func openSource(projectFolder string, loaded settings.Settings) (source.Source, error) {
	if loaded.Source.Kind != "github" {
		return markdown.Open(projectFolder)
	}
	repo := loaded.Source.Repo
	if repo == "" {
		var err error
		if repo, err = github.RepoFromRemote(projectFolder); err != nil {
			return nil, err
		}
	}
	client, err := github.NewClient()
	if err != nil {
		return nil, err
	}
	login, err := github.AccountLogin(client)
	if err != nil {
		return nil, err
	}
	return github.Open(projectFolder, repo, client, login)
}

// baseBranch gives the Base Branch: base_branch from the settings, or else the repo's default branch from the Source,
// or for a Markdown Source the default branch of git remote origin.
func baseBranch(projectFolder string, loaded settings.Settings, opened source.Source) (string, error) {
	name := loaded.BaseBranch
	if fromGitHub, isGitHub := opened.(*github.Source); name == "" && isGitHub {
		name = fromGitHub.DefaultBranch()
	}
	if name == "" {
		// The full ref, because --short gives remotes/origin/x when a local branch is also named origin/x.
		output, err := gittrack.Command(projectFolder, "symbolic-ref", "refs/remotes/origin/HEAD").Output()
		name = strings.TrimPrefix(strings.TrimSpace(string(output)), "refs/remotes/origin/")
		if err != nil || name == "" {
			return "", errors.New("cannot find the Base Branch: set base_branch in .orka/settings.yaml, or run git remote set-head origin -a")
		}
	}
	// The name goes into the agent's prompt as a branch to fetch, so a name from GitHub or git gets the same check as the settings.
	if err := settings.CheckBranchName(name); err != nil {
		return "", fmt.Errorf("the Base Branch: %w", err)
	}
	return name, nil
}

// commandSource loads the settings of the project of a command, and opens its Source.
func commandSource() (string, settings.Settings, source.Source, error) {
	projectFolder, err := commandProject()
	if err != nil {
		return "", settings.Settings{}, nil, err
	}
	loaded, err := settings.Load(projectFolder)
	if err != nil {
		return "", settings.Settings{}, nil, err
	}
	opened, err := openSource(projectFolder, loaded)
	if err != nil {
		return "", settings.Settings{}, nil, err
	}
	return projectFolder, loaded, opened, nil
}
