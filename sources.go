package main

import (
	"github.com/jasondilworth56/orka/internal/github"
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
	return github.Open(projectFolder, repo, client)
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
