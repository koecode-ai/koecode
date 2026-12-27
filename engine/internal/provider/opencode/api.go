// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

// The wire types of OpenCode 2's server API (/api/…, measured with 2.5.1)
// the provider reads and sends: the events of /api/event and the bodies of
// the routes it calls (client.go). Only the fields the provider uses.

import (
	"encoding/json"
	"strings"
)

// Event types of /api/event the provider reads.
const (
	evSessionCreated       = "session.created"
	evExecutionStarted     = "session.execution.started"
	evExecutionSucceeded   = "session.execution.succeeded"
	evExecutionFailed      = "session.execution.failed"
	evExecutionInterrupted = "session.execution.interrupted"
	evInboxEnqueued        = "session.inbox.enqueued"
	evInboxDelivered       = "session.inbox.delivered"
	evModelSelected        = "session.model.selected"
	evStepStarted          = "session.step.started"
	evStepEnded            = "session.step.ended"
	evStepFailed           = "session.step.failed"
	evTextStarted          = "session.text.started"
	evTextDelta            = "session.text.delta"
	evTextEnded            = "session.text.ended"
	evToolInputStarted     = "session.tool.input.started"
	evToolCalled           = "session.tool.called"
	evToolProgress         = "session.tool.progress"
	evToolSuccess          = "session.tool.success"
	evToolFailed           = "session.tool.failed"
	evRetryScheduled       = "session.retry.scheduled"
	evCompactionStarted    = "session.compaction.started"
	evCompactionEnded      = "session.compaction.ended"
	evCompactionFailed     = "session.compaction.failed"
	evPermissionAsked      = "permission.asked"
	evPermissionReplied    = "permission.replied"
	evFormCreated          = "form.created"
	evFormReplied          = "form.replied"
	evFormCancelled        = "form.cancelled"
	// evJobUpdated: a job of OpenCode's work in the background (a shell,
	// a subagent, a Code Mode script, an image, a video) started or ended
	// (experimental in OpenCode 2).
	evJobUpdated = "experimental.job.updated"
)

// jobInfo is the info of experimental.job.updated: its id, kind, owner
// session and status (running, then completed, error or cancelled). A
// subagent's job id is its child session's id.
type jobInfo struct {
	Description string `json:"description"`
	Agent       string `json:"agent"`
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	SessionID   string `json:"sessionID"`
	Status      string `json:"status"`
}

// envelope is one event of /api/event: its type and data.
type envelope struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// eventData are the fields of an event's data the provider reads; which
// are set depends on the type.
type eventData struct {
	SessionID string `json:"sessionID"`
	// ParentID is a created session's parent (a subagent's).
	ParentID string    `json:"parentID"`
	Agent    string    `json:"agent"`
	Model    *modelRef `json:"model"`

	// session.inbox.enqueued and delivered: the message, and what was
	// queued.
	InboxID string     `json:"inboxID"`
	Item    *inboxItem `json:"item"`

	// session.text.*, session.tool.*, session.step.*
	AssistantMessageID string          `json:"assistantMessageID"`
	Ordinal            int             `json:"ordinal"`
	Delta              string          `json:"delta"`
	Text               string          `json:"text"`
	ID                 string          `json:"id"`
	Name               string          `json:"name"`
	Input              json.RawMessage `json:"input"`
	Content            []toolContent   `json:"content"`
	Metadata           json.RawMessage `json:"metadata"`
	Tokens             *tokenUsage     `json:"tokens"`
	Files              []string        `json:"files"`

	// session.execution.failed, session.step.failed, session.tool.failed,
	// session.retry.scheduled, session.compaction.failed
	Error *structuredError `json:"error"`
	// session.retry.scheduled: when it tries again (unix ms).
	At int64 `json:"at"`
	// session.execution.interrupted: why.
	Reason string `json:"reason"`

	// permission.asked
	Action    string         `json:"action"`
	Resources []string       `json:"resources"`
	Save      []string       `json:"save"`
	Source    *requestSource `json:"source"`

	// permission.replied
	RequestID string `json:"requestID"`
	Reply     string `json:"reply"`

	// form.created
	Form *formInfo `json:"form"`
}

// inboxItem is a message queued for the session: a user's prompt (type
// user, its text), a synthetic message, a compaction…
type inboxItem struct {
	Type    string `json:"type"`
	Payload struct {
		Text string `json:"text"`
	} `json:"payload"`
}

// modelRef names a model: its provider and id, and a variant.
type modelRef struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Variant    string `json:"variant,omitempty"`
}

// String is the model's "provider/model".
func (m *modelRef) String() string {
	if m == nil || m.ID == "" {
		return ""
	}
	if m.ProviderID == "" {
		return m.ID
	}
	return m.ProviderID + "/" + m.ID
}

// parseModel is the modelRef of "provider/model" (a variant after "#"),
// nil for "".
func parseModel(s string) *modelRef {
	if s == "" {
		return nil
	}
	s, variant, _ := strings.Cut(s, "#")
	providerID, id, ok := strings.Cut(s, "/")
	if !ok {
		return &modelRef{ID: s, Variant: variant}
	}
	return &modelRef{ID: id, ProviderID: providerID, Variant: variant}
}

// requestSource is the tool call a permission or a question is about.
type requestSource struct {
	Type      string `json:"type"`
	MessageID string `json:"messageID"`
	ID        string `json:"id"`
}

// structuredError is OpenCode's error: its type (provider.rate-limit,
// provider.auth, aborted, tool.execution…), its message and, for a
// provider's, the HTTP status and when to try again.
type structuredError struct {
	Type         string `json:"type"`
	Message      string `json:"message"`
	Status       int    `json:"status"`
	RetryAfterMs int64  `json:"retryAfterMs"`
}

// abortedError is the type of an interrupted step or tool.
const abortedError = "aborted"

// tokenUsage is the tokens of a step, of a compaction or of the session
// (session.usage.updated, its running total).
type tokenUsage struct {
	Input     int `json:"input"`
	Output    int `json:"output"`
	Reasoning int `json:"reasoning"`
	Cache     struct {
		Read  int `json:"read"`
		Write int `json:"write"`
	} `json:"cache"`
}

func (t *tokenUsage) zero() bool {
	return t == nil || t.Input+t.Output+t.Reasoning+t.Cache.Read+t.Cache.Write == 0
}

// toolContent is one piece of a tool's result.
type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// contentText is the text of a tool's result.
func contentText(c []toolContent) string {
	var b strings.Builder
	for _, x := range c {
		if x.Type == "text" {
			b.WriteString(x.Text)
		}
	}
	return b.String()
}

// formInfo is a form: OpenCode asks the user with one (its question tool's
// questions are its fields).
type formInfo struct {
	ID        string      `json:"id"`
	SessionID string      `json:"sessionID"`
	Title     string      `json:"title"`
	Metadata  formMeta    `json:"metadata"`
	Fields    []formField `json:"fields"`
}

// formMeta says what a form is for: kind "question" for the question
// tool's, with its call.
type formMeta struct {
	Kind string `json:"kind"`
	Tool *struct {
		MessageID string `json:"messageID"`
		ID        string `json:"id"`
	} `json:"tool"`
}

// formField is one field of a form: a question, its header as title, its
// text as description; a string field takes one option, a multiselect
// several.
type formField struct {
	Key         string       `json:"key"`
	Type        string       `json:"type"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Options     []formOption `json:"options"`
}

type formOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Form field types the provider answers.
const (
	fieldString      = "string"
	fieldMultiselect = "multiselect"
	formQuestion     = "question"
)

// sessionInfo is an OpenCode session: the answer of POST /api/session and
// GET /api/session/:id (in its data).
type sessionInfo struct {
	ID       string `json:"id"`
	ParentID string `json:"parentID,omitempty"`
	Agent    string `json:"agent,omitempty"`
}

// apiMessage is one message of GET /api/session/:id/message: a user's
// prompt, an assistant's step (its content: texts, reasonings and tools),
// or a message the chat does not show (synthetic, compaction, idle…).
type apiMessage struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Time struct {
		Created int64 `json:"created"`
	} `json:"time"`
	// user
	Text string `json:"text"`
	// assistant
	Model   *modelRef        `json:"model"`
	Content []messageContent `json:"content"`
}

// messageContent is one piece of an assistant message.
type messageContent struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	State struct {
		Status  string           `json:"status"`
		Input   json.RawMessage  `json:"input"`
		Content []toolContent    `json:"content"`
		Error   *structuredError `json:"error"`
	} `json:"state"`
}

// Message and content types.
const (
	messageUser      = "user"
	messageAssistant = "assistant"
	contentKindText  = "text"
	contentTool      = "tool"

	toolCompleted = "completed"
	toolError     = "error"

	// subagentTool starts a subagent.
	subagentTool = "subagent"
	// codeModeTool runs a Code Mode script, which calls other tools.
	codeModeTool = "execute"
)

// fileDiff is one file of GET /api/session/:id/diff.
type fileDiff struct {
	File      string `json:"file"`
	Additions int64  `json:"additions"`
	Deletions int64  `json:"deletions"`
	Status    string `json:"status,omitempty"`
}

type fileAttachment struct {
	URI string `json:"uri"`
}

// promptBody is the body of POST /api/session/:id/prompt and of
// /synthetic: the text, the id the message takes (NewMessageID, so its
// events are known as this prompt's), and whether it waits for the turn in
// progress (queue) or steers it (steer, OpenCode's default).
type promptBody struct {
	Files       []fileAttachment `json:"files,omitempty"`
	ID          string           `json:"id,omitempty"`
	Text        string           `json:"text"`
	Description string           `json:"description,omitempty"`
	Delivery    string           `json:"delivery,omitempty"`
	Resume      *bool            `json:"resume,omitempty"`
}

// Deliveries of a prompt.
const (
	deliverySteer = "steer"
	deliveryQueue = "queue"
)

// commandBody is the body of POST /api/session/:id/command: one of the
// server's commands (GET /api/command) with its arguments.
type commandBody struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Permission decisions (POST …/permission/:requestID/reply).
const (
	replyOnce   = "once"
	replyAlways = "always"
	replyReject = "reject"
)
