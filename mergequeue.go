package main

import (
	"os/exec"
	"time"

	"github.com/jasondilworth56/orka/internal/github"
	"github.com/jasondilworth56/orka/internal/merge"
	"github.com/jasondilworth56/orka/internal/settings"
	"github.com/jasondilworth56/orka/internal/source"
	"github.com/jasondilworth56/orka/internal/worker"
)

const (
	mergePoll  = 20 * time.Second
	mergeLimit = 2 * time.Hour
	agentLimit = 30 * time.Minute
)

// mergeQueueSetup gives the merger that the Merge Queue copies for each Run, with the GitHub sign-in of the Source.
// A project with no Merge Queue gets an empty merger.
func mergeQueueSetup(loaded settings.Settings, opened source.Source) merge.Merger {
	githubSource, isGitHub := opened.(*github.Source)
	if !loaded.HasMergeQueue() || !isGitHub {
		return merge.Merger{}
	}
	// A missing claude matters only if a pull request has a conflict, so the merger finds out then.
	claude, _ := exec.LookPath("claude")
	return merge.Merger{
		Pulls: githubSource.Pulls(),
		Agent: worker.Headless{Claude: claude, AllowedTools: merge.AllowedTools, Limit: agentLimit},
		Poll:  mergePoll, Limit: mergeLimit,
	}
}
