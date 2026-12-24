package a2a

import (
	"strings"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/docker/docker-agent/pkg/tools"
)

// answer collects the text of an agent's events. Artifacts are the result of a
// task; messages only accompany it.
type answer struct {
	artifacts map[a2a.ArtifactID]*strings.Builder
	order     []a2a.ArtifactID
	partial   strings.Builder // pieces that no whole text replaced yet
	messages  strings.Builder
	messageID string // the last one added
	state     a2a.TaskState
	reason    string // why the task failed
}

func (a *answer) add(event a2a.Event) {
	switch e := event.(type) {
	case *a2a.Message:
		a.addMessage(e)
	case *a2a.TaskStatusUpdateEvent:
		a.setStatus(e.Status)
	case *a2a.TaskArtifactUpdateEvent:
		a.addArtifact(e.Artifact, e.Append)
	case *a2a.Task:
		for _, artifact := range e.Artifacts {
			a.addArtifact(artifact, false)
		}
		a.setStatus(e.Status)
	}
}

func (a *answer) setStatus(status a2a.TaskStatus) {
	a.state = status.State
	if status.Message == nil {
		return
	}
	if a.failed() {
		a.reason = extractText(status.Message.Parts)
	} else {
		a.addMessage(status.Message)
	}
}

func (a *answer) addMessage(message *a2a.Message) {
	// Each update of a task repeats its current message.
	if message.ID == "" || message.ID != a.messageID {
		a.messages.WriteString(extractText(message.Parts))
	}
	a.messageID = message.ID
}

func (a *answer) addArtifact(artifact *a2a.Artifact, appendText bool) {
	if artifact == nil {
		return
	}
	// ADK servers stream pieces in a temporary artifact, then send the whole text.
	text := extractText(artifact.Parts)
	if partial, _ := artifact.Metadata["adk_partial"].(bool); partial {
		a.partial.WriteString(text)
		return
	}

	known := a.artifacts[artifact.ID]
	if known == nil {
		known = &strings.Builder{}
		a.artifacts[artifact.ID] = known
		a.order = append(a.order, artifact.ID)
	}
	if !appendText {
		known.Reset()
	}
	known.WriteString(text)
	if text != "" {
		a.partial.Reset()
	}
}

func (a *answer) failed() bool {
	return a.state.Terminal() && a.state != a2a.TaskStateCompleted
}

func (a *answer) result() *tools.ToolCallResult {
	var artifacts strings.Builder
	for _, id := range a.order {
		artifacts.WriteString(a.artifacts[id].String())
	}
	text := artifacts.String() + a.partial.String()
	if text == "" || a.state == a2a.TaskStateInputRequired || a.state == a2a.TaskStateAuthRequired {
		text += a.messages.String()
	}

	if a.failed() {
		message := "A2A task " + strings.ToLower(strings.TrimPrefix(string(a.state), "TASK_STATE_"))
		if a.reason != "" {
			message += ": " + a.reason
		}
		if text != "" {
			message += "\n\nPartial answer:\n" + text
		}
		return tools.ResultError(message)
	}
	if text == "" {
		return tools.ResultError("No response from agent")
	}
	return tools.ResultSuccess(text)
}
