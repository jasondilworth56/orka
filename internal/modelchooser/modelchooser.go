// Package modelchooser is the Model Chooser. It asks a decision model at OpenRouter to pick the model for one agent Run.
package modelchooser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// DecisionModel is the OpenRouter model that picks the model of each Run. It is small, because it runs before every agent Run.
const DecisionModel = "anthropic/claude-haiku-4.5"

// Timeout is the longest that the Model Chooser waits for the decision model.
const Timeout = 30 * time.Second

const (
	// maxTaskBody keeps the cost of each choice small. The start of a Task tells the most about its size.
	maxTaskBody = 8000
	// maxSentBackSummary is smaller than the Task body, because the summary of one Run is short.
	maxSentBackSummary = 2000
	maxAnswerSize      = 64 << 10
	maxShownPick       = 60
)

// Chooser asks the decision model at BaseURL with the OpenRouter key Key.
type Chooser struct {
	BaseURL string
	Key     string
}

// Input is what the decision model reads: the Task, the Step, the models of the Harness and, when the Run comes after
// a "back to" rule, the Run that sent the Task back.
type Input struct {
	TaskTitle string
	TaskBody  string
	Step      string
	StepKind  string
	Models    []string
	// SentBackOutcome and SentBackSummary are the Outcome and the summary of the Run that sent the Task back.
	// Both are empty when the Run does not come after a "back to" rule.
	SentBackOutcome string
	SentBackSummary string
}

const instructions = "You pick the model for one run of an AI coding agent. " +
	"Pick the cheapest model that can do the work well. Small, clear changes need a small model. " +
	"Design, review, security and large or unclear changes need a strong model. " +
	"Answer with the name of one model from the list, and nothing else."

// Choose gives the model that the decision model picks from input.Models.
// Its errors never hold the HTTP answer body. A pick that is not on the list shows at most maxShownPick characters of it.
func (chooser Chooser) Choose(ctx context.Context, input Input) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	body, err := json.Marshal(map[string]any{
		"model":      DecisionModel,
		"max_tokens": 20,
		"messages": []map[string]string{
			{"role": "system", "content": instructions},
			{"role": "user", "content": question(input)},
		},
	})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, chooser.BaseURL+"/api/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+chooser.Key)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("cannot reach OpenRouter for the model: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OpenRouter refused to pick a model: HTTP %d", response.StatusCode)
	}
	var answer struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswerSize)).Decode(&answer); err != nil || len(answer.Choices) == 0 {
		return "", errors.New("OpenRouter gave an answer with no model")
	}
	return pick(answer.Choices[0].Message.Content, input.Models)
}

// question gives the user message for the decision model.
func question(input Input) string {
	asked := "Models: " + strings.Join(input.Models, ", ") + "\n" +
		"Step: " + input.Step + " (kind: " + input.StepKind + ")\n" +
		"Task title: " + input.TaskTitle + "\n" +
		"Task:\n" + cut(input.TaskBody, maxTaskBody, "\n[The rest of the Task is cut.]")
	if input.SentBackOutcome == "" && input.SentBackSummary == "" {
		return asked
	}
	return asked + "\n\n" + sentBackText + "\n" +
		"Outcome of that Run: " + input.SentBackOutcome + "\n" +
		"Summary of that Run:\n" + cut(input.SentBackSummary, maxSentBackSummary, "\n[The rest of the summary is cut.]")
}

// sentBackText tells the decision model why a Run after a "back to" rule needs more than a Run that starts the work.
const sentBackText = "This Run comes after a \"back to\" rule: an earlier Run sent the Task back to this Step. " +
	"This Run must act on the findings of that Run, so it needs a model that can read findings and change the work to fix them."

// cut gives text with at most limit bytes, and the notice if it cut anything.
func cut(text string, limit int, notice string) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + notice
}

// pick finds the model in the answer of the decision model, which can wrap the name in quotes, end it with a full stop,
// or give its reason after the name.
func pick(answer string, models []string) (string, error) {
	picked := strings.TrimSpace(answer)
	if words := strings.Fields(picked); len(words) > 0 {
		if first := strings.Trim(words[0], "`\"'.,:"); slices.Contains(models, first) {
			return first, nil
		}
	}
	if len(picked) > maxShownPick {
		picked = strings.ToValidUTF8(picked[:maxShownPick], "") + "..."
	}
	return "", fmt.Errorf("the decision model picked %q, which is not on the list of models of the Harness", picked)
}
