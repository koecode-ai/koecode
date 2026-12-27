// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's operations as `koecode client` uses them, over KoeWire.

// Info is engine.info.
func (c *Conn) Info(ctx context.Context) (*koewire.EngineInfoResult, error) {
	return Call(ctx, c, koewire.RPCEngineInfo, &koewire.EngineInfoParams{})
}

// InfoDebug is engine.info with the engine's process figures (goroutines,
// resident memory, descriptors, child processes) in Debug.
func (c *Conn) InfoDebug(ctx context.Context) (*koewire.EngineInfoResult, error) {
	yes := true
	return Call(ctx, c, koewire.RPCEngineInfo, &koewire.EngineInfoParams{Debug: &yes})
}

// Sessions is session.list.
func (c *Conn) Sessions(ctx context.Context) ([]koewire.Session, error) {
	res, err := Call(ctx, c, koewire.RPCSessionList, nil)
	if err != nil {
		return nil, err
	}
	if res.Sessions == nil {
		return []koewire.Session{}, nil
	}
	return res.Sessions, nil
}

// Session is the session with that id in session.list.
func (c *Conn) Session(ctx context.Context, id string) (koewire.Session, error) {
	list, err := c.Sessions(ctx)
	if err != nil {
		return koewire.Session{}, err
	}
	for _, s := range list {
		if strings.EqualFold(s.ID, id) {
			return s, nil
		}
	}
	return koewire.Session{}, fmt.Errorf("no session %s", id)
}

// Projects is project.list.
func (c *Conn) Projects(ctx context.Context) ([]koewire.Project, error) {
	res, err := Call(ctx, c, koewire.RPCProjectList, nil)
	if err != nil {
		return nil, err
	}
	if res.Projects == nil {
		return []koewire.Project{}, nil
	}
	return res.Projects, nil
}

// CreateProject is project.create.
func (c *Conn) CreateProject(ctx context.Context, name, path string) (koewire.Project, error) {
	res, err := Call(ctx, c, koewire.RPCProjectCreate, &koewire.ProjectCreateParams{Name: name, RootDirectory: path})
	if err != nil {
		return koewire.Project{}, err
	}
	return res.Project, nil
}

// ResolveProject finds a project by its id, a unique prefix of it, or its
// name.
func (c *Conn) ResolveProject(ctx context.Context, ref string) (koewire.Project, error) {
	list, err := c.Projects(ctx)
	if err != nil {
		return koewire.Project{}, err
	}
	i, err := resolve(len(list), ref, "project", func(i int) (string, string) { return list[i].ID, list[i].Name })
	if err != nil {
		return koewire.Project{}, err
	}
	return list[i], nil
}

// ResolveSession finds a session by its id, a unique prefix of it, or its
// name.
func (c *Conn) ResolveSession(ctx context.Context, ref string) (koewire.Session, error) {
	list, err := c.Sessions(ctx)
	if err != nil {
		return koewire.Session{}, err
	}
	i, err := resolve(len(list), ref, "session", func(i int) (string, string) { return list[i].ID, list[i].Name })
	if err != nil {
		return koewire.Session{}, err
	}
	return list[i], nil
}

// resolve picks the item whose id is ref, else the one whose id starts
// with ref, else the one named ref; ambiguous and missing refs are errors.
func resolve(n int, ref, what string, item func(int) (id, name string)) (int, error) {
	i, m := match(n, ref, item)
	switch m {
	case matchNoRef:
		return -1, fmt.Errorf("no %s given", what)
	case matchSeveralIDs:
		return -1, fmt.Errorf("%q matches several %ss: give more of the id", ref, what)
	case matchSeveralNames:
		return -1, fmt.Errorf("several %ss are named %q: use the id", what, ref)
	case matchNone:
		return -1, fmt.Errorf("no %s matches %q", what, ref)
	}
	return i, nil
}

// How a reference matched the items.
type matchKind int

const (
	matchOne matchKind = iota
	matchNoRef
	matchNone
	matchSeveralIDs
	matchSeveralNames
)

// match is resolve without the words.
func match(n int, ref string, item func(int) (id, name string)) (int, matchKind) {
	if ref == "" {
		return -1, matchNoRef
	}
	var prefix, named []int
	for i := range n {
		id, name := item(i)
		switch {
		case strings.EqualFold(id, ref):
			return i, matchOne
		case strings.HasPrefix(strings.ToLower(id), strings.ToLower(ref)):
			prefix = append(prefix, i)
		}
		if name == ref {
			named = append(named, i)
		}
	}
	switch {
	case len(prefix) == 1:
		return prefix[0], matchOne
	case len(prefix) > 1:
		return -1, matchSeveralIDs
	case len(named) == 1:
		return named[0], matchOne
	case len(named) > 1:
		return -1, matchSeveralNames
	}
	return -1, matchNone
}

// ResolveDevice is the device ref names in list: its id, the only id that
// starts with ref, or the only device named ref. Its errors are what
// `koecode devices` shows.
func ResolveDevice(list []koewire.PairedDevice, ref string) (koewire.PairedDevice, error) {
	i, m := match(len(list), ref, func(i int) (string, string) { return list[i].DeviceID, list[i].Name })
	switch m {
	case matchOne:
		return list[i], nil
	case matchSeveralIDs, matchSeveralNames:
		return koewire.PairedDevice{}, fmt.Errorf("«%s» matches several devices; use the whole id", ref)
	default:
		return koewire.PairedDevice{}, fmt.Errorf("device %s does not exist", ref)
	}
}

// ApplySessionEvent applies a session.upsert or session.patch of s's
// session to s (the snapshot of one session) and tells whether it changed
// s. It keeps the highest revision, as the protocol asks: an older one is a
// state already superseded (session.create's result may already show the
// session started while its first upsert, stopped, is still queued). It is
// the one rule of every client of this package.
func ApplySessionEvent(s *koewire.Session, f koewire.Frame) bool {
	switch m := f.Msg.(type) {
	case *koewire.SessionUpsert:
		if strings.EqualFold(m.Session.ID, s.ID) && m.Session.Rev >= s.Rev {
			*s = m.Session
			return true
		}
	case *koewire.SessionPatch:
		if strings.EqualFold(m.SessionID, s.ID) && m.Rev > s.Rev {
			*s = *koewire.Patched(s, m)
			return true
		}
	}
	return false
}

// waitSession reads events until ok accepts the session's snapshot (start
// is the snapshot before them). A session.removed of it is an error.
func (c *Conn) waitSession(ctx context.Context, start koewire.Session, ok func(*koewire.Session) bool) (koewire.Session, error) {
	s := start
	if ok(&s) {
		return s, nil
	}
	for {
		f, err := c.Next(ctx)
		if err != nil {
			return s, err
		}
		if r, is := f.Msg.(*koewire.SessionRemoved); is && strings.EqualFold(r.SessionID, s.ID) {
			return s, fmt.Errorf("session %s was deleted", s.ID)
		}
		if ApplySessionEvent(&s, f) && ok(&s) {
			return s, nil
		}
	}
}

// Ready says whether a session's agent is running and may take a prompt:
// the engine's classifier (session.Idle: idle, or blocked for a reason
// that does not close its input), which reads an older engine's session by
// its activity.
func Ready(s *koewire.Session) bool {
	return s.Status == koewire.SessionStatusRunning && session.Idle(*s)
}

// WaitsForDialog says whether a session's agent waits for the person to
// answer a dialog in its terminal (the folder's trust, or another one of
// the CLI): the engine's classifier (session.InDialog), which reads an
// older engine's session by its activity.
func WaitsForDialog(s *koewire.Session) bool {
	return session.InDialog(*s)
}

// working says whether a session's agent is on a turn: by the engine's
// state (working or compacting); an older engine's session by its
// activity.
func working(s *koewire.Session) bool {
	if s.State != nil {
		return *s.State == koewire.SessionStateWorking || *s.State == koewire.SessionStateCompacting
	}
	return s.Activity == koewire.SessionActivityWorking
}

// CreateSession is session.create. With waitReady it returns once the
// session's agent is ready for a prompt.
func (c *Conn) CreateSession(ctx context.Context, p koewire.SessionCreateParams, waitReady bool) (koewire.Session, error) {
	res, err := Call(ctx, c, koewire.RPCSessionCreate, &p)
	if err != nil {
		return koewire.Session{}, err
	}
	if !waitReady {
		return res.Session, nil
	}
	// Waiting stops too when the agent shows a dialog (its folder's
	// trust, or another): only a person answers that, in the agent's
	// terminal.
	s, err := c.waitSession(ctx, res.Session, func(s *koewire.Session) bool {
		return Ready(s) || WaitsForDialog(s)
	})
	if err != nil {
		return s, fmt.Errorf("session %s created, but not ready: %w", s.ID, err)
	}
	if WaitsForDialog(&s) {
		return s, &FolderTrustError{SessionID: s.ID}
	}
	return s, nil
}

// FolderTrustError: the session was created, and its agent waits for the
// person to answer a dialog in its terminal (the folder's trust, mostly).
type FolderTrustError struct{ SessionID string }

func (e *FolderTrustError) Error() string {
	return fmt.Sprintf("session %s created; its agent shows a dialog (such as trusting the folder): answer in its terminal (koecode client attach %s --terminal)", e.SessionID, e.SessionID)
}

// ToolEvent is a tool the agent used during a turn.
type ToolEvent struct {
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id,omitempty"`
	// State is running, succeeded, failed or denied.
	State koewire.ChatToolState `json:"state"`
}

// Turn is what `send --wait` saw of one turn.
type Turn struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	// ItemID is the chat item of the prompt.
	ItemID string `json:"item_id"`
	// Response is the agent's replies of the turn, joined by blank lines.
	Response    string                      `json:"response"`
	Responses   []string                    `json:"responses"`
	Tools       []ToolEvent                 `json:"tools"`
	Permissions []koewire.PendingPermission `json:"permissions"`
	// Outcome is how the turn ended: "finished", "denied" (a permission was
	// refused, which aborts the turn) or "interrupted" (cancelled). Empty
	// without --wait.
	Outcome string `json:"outcome,omitempty"`

	replies []string // assistant item ids, in order
	texts   map[string]string
}

// Turn outcomes, as the turn's session.turn_ended tells them (an engine
// may tell others: Outcome keeps them).
const (
	OutcomeFinished    = string(koewire.TurnOutcomeFinished)
	OutcomeDenied      = string(koewire.TurnOutcomeDenied)
	OutcomeInterrupted = string(koewire.TurnOutcomeInterrupted)
)

// SendPrompt is session.send. With wait, it then follows the session until
// the turn that carried this prompt ends, by the session.turn_ended that
// names its message id, calling onEvent (if not nil) with each event of
// the session.
func (c *Conn) SendPrompt(ctx context.Context, s koewire.Session, text string, wait bool, onEvent func(koewire.Frame)) (*Turn, error) {
	t := &Turn{SessionID: s.ID, MessageID: NewMessageID()}
	t.reset()
	if wait {
		if _, err := Call(ctx, c, koewire.RPCChatWatch, &koewire.ChatWatchParams{SessionIDs: []string{s.ID}}); err != nil {
			return t, err
		}
	}
	res, err := Call(ctx, c, koewire.RPCSessionSend,
		&koewire.SessionSendParams{SessionID: s.ID, MessageID: t.MessageID, Text: text})
	if err != nil {
		return t, err
	}
	t.ItemID = res.ItemID
	if !wait {
		return t, nil
	}
	var pending *koewire.PendingPermission
	for {
		f, err := c.Next(ctx)
		if err != nil {
			return t, fmt.Errorf("waiting for the turn to finish: %w", err)
		}
		switch m := f.Msg.(type) {
		case *koewire.SessionRemoved:
			if strings.EqualFold(m.SessionID, s.ID) {
				return t, errors.New("the session was deleted during the turn")
			}
			continue
		case *koewire.ChatUpsert:
			if strings.EqualFold(m.Item.SessionID, s.ID) {
				if onEvent != nil {
					onEvent(f)
				}
				t.item(m.Item)
			}
			continue
		case *koewire.SessionTurnEnded:
			if !strings.EqualFold(m.SessionID, s.ID) {
				continue
			}
			if onEvent != nil {
				onEvent(f)
			}
			if slices.Contains(m.MessageIDs, t.MessageID) {
				return t.finish(string(m.Outcome)), nil
			}
			// An earlier turn ended: what came until now was its own.
			t.reset()
			continue
		}
		if !ApplySessionEvent(&s, f) {
			continue
		}
		if onEvent != nil {
			onEvent(f)
		}
		if pp := s.PendingPermission; pp != nil && (pending == nil || pending.RequestID != pp.RequestID) {
			t.Permissions = append(t.Permissions, *pp)
		}
		pending = s.PendingPermission
		if s.Status == koewire.SessionStatusStopped {
			return t, errors.New("the session ended during the turn")
		}
	}
}

// reset forgets what the turn saw: it belonged to an earlier turn.
func (t *Turn) reset() {
	t.Responses, t.Tools, t.Permissions = []string{}, []ToolEvent{}, []koewire.PendingPermission{}
	t.replies, t.texts = nil, map[string]string{}
}

// item takes a chat item of the session into the turn.
func (t *Turn) item(it koewire.ChatItem) {
	switch {
	case it.Assistant != nil:
		if _, seen := t.texts[it.ID]; !seen {
			t.replies = append(t.replies, it.ID)
		}
		t.texts[it.ID] = it.Assistant.Text
	case it.Tool != nil:
		t.tool(it.Tool)
	}
}

// finish is the turn as it ended with outcome.
func (t *Turn) finish(outcome string) *Turn {
	t.Outcome = outcome
	for _, id := range t.replies {
		t.Responses = append(t.Responses, t.texts[id])
	}
	t.Response = strings.Join(t.Responses, "\n\n")
	return t
}

func (t *Turn) tool(m *koewire.ChatTool) {
	for i := range t.Tools {
		if t.Tools[i].ToolUseID == m.ToolUseID {
			t.Tools[i].State = m.State
			return
		}
	}
	t.Tools = append(t.Tools, ToolEvent{Name: m.Name, ToolUseID: m.ToolUseID, State: m.State})
}

// AnswerPermission is permission.answer of the session's open permission
// prompt.
func (c *Conn) AnswerPermission(ctx context.Context, sessionID string, decision koewire.PermissionAnswerParamsDecision) error {
	s, err := c.Session(ctx, sessionID)
	if err != nil {
		return err
	}
	if s.PendingPermission == nil {
		return fmt.Errorf("session %s has no open permission", sessionID)
	}
	_, err = Call(ctx, c, koewire.RPCPermissionAnswer,
		&koewire.PermissionAnswerParams{SessionID: s.ID, RequestID: s.PendingPermission.RequestID, Decision: decision})
	return err
}

// Answer is question.answer: it picks an option (0-based) of the current
// question of the session's open prompt.
func (c *Conn) Answer(ctx context.Context, sessionID string, option int) error {
	s, err := c.Session(ctx, sessionID)
	if err != nil {
		return err
	}
	pp := s.PendingPermission
	if pp == nil || pp.Question == nil {
		return fmt.Errorf("session %s has no open question", sessionID)
	}
	_, err = Call(ctx, c, koewire.RPCQuestionAnswer,
		&koewire.QuestionAnswerParams{SessionID: s.ID, RequestID: pp.RequestID, QuestionIndex: pp.Question.CurrentIndex, OptionIndex: int64(option)})
	return err
}

// Cancel is session.cancel; it returns once the session is no longer
// working.
func (c *Conn) Cancel(ctx context.Context, sessionID string) error {
	if _, err := Call(ctx, c, koewire.RPCSessionCancel, &koewire.SessionCancelParams{SessionID: sessionID}); err != nil {
		return err
	}
	return c.waitFromNow(ctx, sessionID, func(s *koewire.Session) bool { return !working(s) })
}

// CloseSession is session.close: it stops the session's agent (it stays
// saved) and returns once the list shows it stopped.
func (c *Conn) CloseSession(ctx context.Context, sessionID string) error {
	if _, err := Call(ctx, c, koewire.RPCSessionClose, &koewire.SessionCloseParams{SessionID: sessionID}); err != nil {
		return err
	}
	return c.waitFromNow(ctx, sessionID, func(s *koewire.Session) bool { return s.Status == koewire.SessionStatusStopped })
}

// RestartSession stops the session's agent if it runs (session.close) and
// starts it again (session.start), continuing its conversation (Claude
// Code's --resume). It returns once the agent is ready again.
//
// Another client, or the engine reopening its sessions at start, may stop
// or start the session between the list this reads and the calls. A close
// answered conflict found it already stopped; a start answered conflict
// found it running again, with an agent started after this saw it stopped
// (or stopped it): the new agent the restart asks for.
func (c *Conn) RestartSession(ctx context.Context, sessionID string) error {
	s, err := c.Session(ctx, sessionID)
	if err != nil {
		return err
	}
	if s.Status != koewire.SessionStatusStopped {
		if err := c.CloseSession(ctx, s.ID); err != nil && !isConflict(err) {
			return err
		}
	}
	if _, err := Call(ctx, c, koewire.RPCSessionStart, &koewire.SessionStartParams{SessionID: s.ID}); err != nil && !isConflict(err) {
		return err
	}
	// It was stopped: a ready state now is the new agent's.
	return c.waitFromNow(ctx, s.ID, Ready)
}

// isConflict says whether the engine answered err with conflict: on
// session.close the session was not running, on session.start it was.
func isConflict(err error) bool {
	var re *koewire.RPCError
	return errors.As(err, &re) && re.Code == koewire.RPCErrorCodeConflict
}

// ClearSession is session.clear: the session's agent clears its context
// (/clear) and goes on in the same process with a new conversation; the
// chat shows a context_cleared status item.
func (c *Conn) ClearSession(ctx context.Context, sessionID string) error {
	_, err := Call(ctx, c, koewire.RPCSessionClear, &koewire.SessionClearParams{SessionID: sessionID})
	return err
}

// waitFromNow returns once ok accepts the session: its snapshot now, then
// as this connection's session events change it (waitSession).
func (c *Conn) waitFromNow(ctx context.Context, sessionID string, ok func(*koewire.Session) bool) error {
	s, err := c.Session(ctx, sessionID)
	if err != nil {
		return err
	}
	_, err = c.waitSession(ctx, s, ok)
	return err
}

// History is chat.history: the page of the session's chat before (or
// after) a cursor, the most recent one without either.
func (c *Conn) History(ctx context.Context, p koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
	res, err := Call(ctx, c, koewire.RPCChatHistory, &p)
	if err != nil {
		return nil, err
	}
	if res.Items == nil {
		res.Items = []koewire.ChatItem{}
	}
	return res, nil
}

// Devices is device.list.
func (c *Conn) Devices(ctx context.Context) ([]koewire.PairedDevice, error) {
	res, err := Call(ctx, c, koewire.RPCDeviceList, nil)
	if err != nil {
		return nil, err
	}
	if res.Devices == nil {
		return []koewire.PairedDevice{}, nil
	}
	return res.Devices, nil
}

// Revoke is device.revoke of the device ref names (ResolveDevice).
func (c *Conn) Revoke(ctx context.Context, ref string) (koewire.PairedDevice, error) {
	list, err := c.Devices(ctx)
	if err != nil {
		return koewire.PairedDevice{}, err
	}
	d, err := ResolveDevice(list, ref)
	if err != nil {
		return koewire.PairedDevice{}, err
	}
	return d, c.RevokeDevice(ctx, d.DeviceID)
}

// RevokeDevice is device.revoke of the device with that exact id.
func (c *Conn) RevokeDevice(ctx context.Context, deviceID string) error {
	_, err := Call(ctx, c, koewire.RPCDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: deviceID})
	return err
}

// NewMessageID is a random UUID (version 4), upper case as the apps send.
func NewMessageID() string { return ids.UpperUUID() }

// Deref is the string s points to ("" for nil).
func Deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// RemoteStatus is remote.status.
func (c *Conn) RemoteStatus(ctx context.Context) (koewire.RemoteStatus, error) {
	res, err := Call(ctx, c, koewire.RPCRemoteStatus, &koewire.RemoteStatusParams{})
	if err != nil {
		return koewire.RemoteStatus{}, err
	}
	return res.Status, nil
}

// RemoteSet is remote.set: remote access on or off.
func (c *Conn) RemoteSet(ctx context.Context, enabled bool) (koewire.RemoteStatus, error) {
	return c.remoteSet(ctx, &koewire.RemoteSetParams{Enabled: new(enabled)})
}

// RemoteSetRelay changes only the relay, preserving the default wait for a device.
func (c *Conn) RemoteSetRelay(ctx context.Context, relay koewire.Relay) (koewire.RemoteStatus, error) {
	return c.remoteSet(ctx, &koewire.RemoteSetParams{Relay: &relay})
}

func (c *Conn) remoteSet(ctx context.Context, params *koewire.RemoteSetParams) (koewire.RemoteStatus, error) {
	res, err := Call(ctx, c, koewire.RPCRemoteSet, params)
	if err != nil {
		return koewire.RemoteStatus{}, err
	}
	return res.Status, nil
}

// LocalNetworkStatus is local_network.status: the user's setting of
// connections from the local network and the engine's TCP port.
func (c *Conn) LocalNetworkStatus(ctx context.Context) (koewire.LocalNetworkStatus, error) {
	res, err := Call(ctx, c, koewire.RPCLocalNetworkStatus, &koewire.LocalNetworkStatusParams{})
	if err != nil {
		return koewire.LocalNetworkStatus{}, err
	}
	return res.Status, nil
}

// LocalNetworkSet is local_network.set: connections from the local network
// on or off.
func (c *Conn) LocalNetworkSet(ctx context.Context, enabled bool) (koewire.LocalNetworkStatus, error) {
	return c.localNetworkSet(ctx, &koewire.LocalNetworkSetParams{Enabled: new(enabled)})
}

// LocalNetworkSetAddress sets the additional address, or clears it with an empty string.
func (c *Conn) LocalNetworkSetAddress(ctx context.Context, address string) (koewire.LocalNetworkStatus, error) {
	return c.localNetworkSet(ctx, &koewire.LocalNetworkSetParams{AdditionalAddress: &address})
}

func (c *Conn) localNetworkSet(ctx context.Context, params *koewire.LocalNetworkSetParams) (koewire.LocalNetworkStatus, error) {
	res, err := Call(ctx, c, koewire.RPCLocalNetworkSet, params)
	if err != nil {
		return koewire.LocalNetworkStatus{}, err
	}
	return res.Status, nil
}

// RemoteRotate is remote.rotate: a new remote address.
func (c *Conn) RemoteRotate(ctx context.Context) (koewire.RemoteStatus, error) {
	res, err := Call(ctx, c, koewire.RPCRemoteRotate, &koewire.RemoteRotateParams{})
	if err != nil {
		return koewire.RemoteStatus{}, err
	}
	return res.Status, nil
}
