// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

type hook struct {
	ConversationID, RootConversationID      string
	HookEventName, Cwd                      string
	TranscriptPath, ArtifactDirectoryPath   string
	LastUserInput, Error, TerminationReason string
	InitialNumSteps, InvocationNum, StepIdx int
	FullyIdle, ContinuationActive           bool
	ToolCall                                struct {
		ID, Name string
		Args     json.RawMessage
	}
	Result json.RawMessage
}

func decode(body []byte) (tuihooks.HookEvent, error) {
	var h hook
	var ev tuihooks.HookEvent
	if err := json.Unmarshal(body, &h); err != nil {
		return ev, err
	}
	if !ids.IsUUID(h.ConversationID) || !ids.IsUUID(h.RootConversationID) {
		return ev, errors.New("agy: invalid conversation")
	}
	ev = tuihooks.HookEvent{SessionID: h.RootConversationID, Cwd: h.Cwd, HookEventName: h.HookEventName, Raw: body, TranscriptPath: h.TranscriptPath}
	if h.ConversationID != h.RootConversationID {
		ev.AgentID = h.ConversationID
	}
	switch h.HookEventName {
	case "PreInvocation":
		if h.InvocationNum == 0 && h.InitialNumSteps > 0 && ev.AgentID == "" {
			ev.HookEventName = "UserPromptSubmit"
			ev.Prompt = h.LastUserInput
			ev.PromptID = h.ConversationID + "/" + strconv.Itoa(h.InitialNumSteps-1)
		}
	case "SessionStart":
		if ev.AgentID != "" {
			ev.HookEventName = "SubagentStart"
		}
	case "Stop":
		ev.Reason = h.TerminationReason
		if ev.AgentID != "" {
			ev.HookEventName = "SubagentStop"
		}
	case "PreToolUse", "PostToolUse":
		ev.ToolName, ev.ToolCallID, ev.ToolUseID, ev.ToolInput, ev.ToolResponse = h.ToolCall.Name, h.ToolCall.ID, h.ToolCall.ID, h.ToolCall.Args, h.Result
		if name, ok := strings.CutPrefix(ev.ToolName, "mcp_koecode_"); ok {
			ev.ToolName = provider.KoeCodeToolPrefix + name
		}
	default:
		return ev, errors.New("agy: unknown hook")
	}
	return ev, nil
}
func encode(ev tuihooks.HookEvent, context, decision, reason string) ([]byte, error) {
	out := map[string]string{}
	if decision == "deny" {
		out["decision"] = "deny"
		out["reason"] = reason
	}
	if context != "" {
		out["systemMessage"] = context
	}
	return json.Marshal(out)
}

type brain struct{ path, resolved string }

func newBrain(path string) brain { return brain{path, folderkey.Resolved(path)} }

// Only the hook names the CLI brain directory. statusLine names a different product.
func (root brain) transcript(h hook) (string, error) {
	dir := filepath.Join(root.path, h.ConversationID)
	canonical := filepath.Join(root.resolved, h.ConversationID)
	if h.ArtifactDirectoryPath == canonical {
		dir = canonical
	}
	logs := filepath.Join(dir, ".system_generated", "logs")
	if !ids.IsUUID(h.ConversationID) || h.ArtifactDirectoryPath != dir || h.TranscriptPath != filepath.Join(logs, "transcript_full.jsonl") {
		return "", errors.New("agy: unexpected transcript")
	}
	path := filepath.Join(logs, "transcript.jsonl")
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil || real != filepath.Join(canonical, ".system_generated", "logs", "transcript.jsonl") || !info.Mode().IsRegular() {
		return "", errors.New("agy: unsafe transcript")
	}
	return real, nil
}

type step struct {
	Index                        int `json:"step_index"`
	Type, Status, Model, Content string
	Calls                        []struct{ Name string } `json:"tool_calls"`
	Input                        int                     `json:"input_tokens"`
	Output                       int                     `json:"output_tokens"`
	Cached                       int                     `json:"cache_read_tokens"`
}

func parse(line []byte, _ time.Time) []step {
	r := step{Index: -1}
	if json.Unmarshal(line, &r) != nil || r.Index < 0 {
		return nil
	}
	return []step{r}
}
