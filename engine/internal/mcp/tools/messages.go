// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The message tools: send_message, list_recipients and withdraw_message,
// the way a session of any agent writes to the other sessions of its
// engine (internal/domain/messages). Claude Code's sessions also have their own
// SendMessage, between Claude Code sessions.

// Messages sends the sessions' messages and holds the sessions' delivery
// queues (*messages.Service): send_message, and the first prompts of
// create_session and open_session.
type Messages interface {
	Send(ctx context.Context, from, to, text string) messages.Result
	SendWith(ctx context.Context, from, to, text string, o messages.SendOptions) messages.Result
	Resolve(to string) messages.Resolution
	// Post queues an entry; Await hears what becomes of it; Withdraw takes
	// it back out when it is not in flight.
	Post(e messages.Entry) messages.Result
	Await(id string) (<-chan messages.Report, func())
	Withdraw(id string, match func(messages.Entry) bool) ([]messages.Entry, error)
	// View is a session's queue, in delivery order (list_recipients shows
	// the caller's own entries); WithdrawSent takes one of the caller's
	// messages back while it waits (withdraw_message).
	View(id string) []koewire.QueueEntry
	WithdrawSent(from, messageID string) (messages.Entry, error)
}

// KoeSends is Koe's step before what it sends to the sessions of its
// engine (autonomy.KoeSendService): send_message's checks and log,
// answer_question and pass_question.
type KoeSends interface {
	BeginKoeSend(req autonomy.KoeSendRequest) *autonomy.KoeSend
	AnswerQuestion(ctx context.Context, req autonomy.AnswerRequest) autonomy.AnswerOutcome
	PassQuestion(ctx context.Context, req autonomy.PassRequest) autonomy.PassOutcome
	KoePaused() bool
	// Koe's footprint (autonomy/koefootprint.go): the rule before opening
	// a session, putting it and taking it off.
	CheckFootprint(req autonomy.FootprintRequest) autonomy.FootprintOutcome
	PutFootprint(req autonomy.FootprintRequest) autonomy.FootprintOutcome
	ReleaseFootprint(sessionID, unresolved string) autonomy.ReleaseOutcome
	// KoeActed tells the delivery to Koe that Koe acted on a session in its
	// turn (stop_session): the end of the turn settles its event.
	KoeActed(sessionID, how string)
	// KoeWithdrew logs a message of Koe's that Koe took back from a
	// session's queue (withdraw_message).
	KoeWithdrew(targetID, targetName, text string)
}

func (t *Tools) addMessageTools() {
	ready := unless("messages between sessions are not available", func() bool {
		return t.deps.Sessions != nil && t.deps.Messages != nil
	})
	t.funcs["send_message"] = tool("send_message", toolSpec{required: []string{"to"}, unavailable: ready,
		failed: heading("Failed to send message: ")}, t.sendMessage)
	koeQuestions := func(what string) func() string {
		return unless(what+" is not available", func() bool { return t.deps.KoeSends != nil && t.deps.Messages != nil })
	}
	t.funcs["answer_question"] = jsonTool("answer_question", nil, koeQuestions("answering question dialogs"), t.answerQuestion)
	t.funcs["pass_question"] = jsonTool("pass_question", nil, koeQuestions("handing questions to the user"), t.passQuestion)
	t.funcs["list_recipients"] = tool("list_recipients", toolSpec{unavailable: unless("sessions are not available", t.sessionsReady),
		failed: heading("Failed to list recipients: ")}, t.listRecipients)
	t.funcs["withdraw_message"] = tool("withdraw_message", toolSpec{required: []string{"message_id"}, unavailable: ready,
		failed: heading("Failed to withdraw message: ")}, t.withdrawMessage)
}

// MARK: - send_message

func (t *Tools) sendMessage(c Call, args Args) (*koewire.McpCallResult, error) {
	if c.Session == "" {
		return nil, toolFailure("only a session can send messages to other sessions")
	}
	to := args.str("to")
	if c.Role == catalog.RoleOrchestrator && t.deps.KoeSends != nil {
		return t.koeSendMessage(c, to, args)
	}
	res := t.deps.Messages.SendWith(c.Ctx, c.Session, to, args.str("message"), messages.SendOptions{Check: t.koeTakesMessages})
	switch res.Outcome {
	case messages.Delivered:
		return Text(fmt.Sprintf("Message delivered to session '%s' (it was %s). It reads it as a message from your session, not as the user's word.", res.To.Name, stateWords(res.To))), nil
	case messages.DeliveredInTurn:
		return Text(fmt.Sprintf("Message delivered to session '%s' inside the turn it is working on (it was %s). It reads it as a message from your session, not as the user's word.", res.To.Name, stateWords(res.To))), nil
	case messages.Queued:
		return Text(t.queuedReply(res)), nil
	}
	return nil, toolFailure(rejection(res, to))
}

// KoePausedForSessions is why a session's message to a paused Koe is
// refused.
const KoePausedForSessions = "Koe is paused: it gets no messages from sessions until the user resumes it"

// koeTakesMessages is the check of a session's message on its target:
// Koe takes none while paused.
func (t *Tools) koeTakesMessages(target koewire.Session) string {
	if session.IsKoe(target) && t.deps.KoeSends != nil && t.deps.KoeSends.KoePaused() {
		return KoePausedForSessions
	}
	return ""
}

// koeSendMessage is send_message when Koe calls it: Koe's step
// (autonomy.KoeSend) checks the target and the reason and logs the send;
// the message reaches the target as a normal prompt, the user's word, with
// Koe's provenance. A send Koe's step accepts puts Koe's footprint.
func (t *Tools) koeSendMessage(c Call, to string, args Args) (*koewire.McpCallResult, error) {
	text := args.str("message")
	byUser, local := t.koeTurn(c.Session)
	userTurn := t.koeFootprintTurn(c.Session)
	k := t.deps.KoeSends.BeginKoeSend(autonomy.KoeSendRequest{Text: strings.TrimSpace(text), Reason: args.str("reason"),
		ByUser: byUser, FootprintTurn: userTurn, LocalTurn: local})
	res := t.deps.Messages.SendWith(c.Ctx, c.Session, to, text, messages.SendOptions{Check: k.Check, Origin: k.Origin(), UserTurn: userTurn})
	switch res.Outcome {
	case messages.Delivered, messages.DeliveredInTurn:
		k.Done(res.To, autonomy.OutcomeSent, "")
	case messages.Queued:
		k.Done(res.To, autonomy.OutcomeQueued, "")
	default:
		why := rejection(res, to)
		k.Done(res.To, autonomy.OutcomeRefused, why)
		return nil, toolFailure(why + ". The attempt is recorded in the user's log.")
	}
	switch res.Outcome {
	case messages.Delivered:
		return Text(fmt.Sprintf("Message delivered to session '%s' as the user's word (it was %s). %s", res.To.Name, stateWords(res.To), replyNote)), nil
	case messages.DeliveredInTurn:
		return Text(fmt.Sprintf("Message delivered to session '%s' as the user's word, inside the turn it is working on (it was %s). %s", res.To.Name, stateWords(res.To), replyNote)), nil
	}
	return Text(t.queuedReply(res)), nil
}

// answerQuestion chooses Koe's answers in the open question dialog of a
// session (autonomy.KoeSendService.AnswerQuestion), for the question
// question_id names.
func (t *Tools) answerQuestion(c Call, args Args) (map[string]any, error) {
	query := strings.TrimSpace(args.str("session"))
	if query == "" {
		return nil, toolFailure("missing `session`")
	}
	answers, ok := answerList(args["answers"])
	if !ok {
		return nil, toolFailure("`answers` must be a non-empty list, one per question: the option's label or number")
	}
	byUser, local := t.koeTurn(c.Session)
	req := autonomy.AnswerRequest{QuestionID: args.str("question_id"), Answers: answers,
		Reason: args.str("reason"), ByUser: byUser, FootprintTurn: t.koeFootprintTurn(c.Session), LocalTurn: local}
	r := t.deps.Messages.Resolve(query)
	if r.Found {
		req.SessionID = r.Session.ID
	} else {
		req.Unresolved = rejection(messages.Result{Reason: unresolved(r), Candidates: r.Candidates}, query)
	}
	out := t.deps.KoeSends.AnswerQuestion(c.Ctx, req)
	if out.Refusal != "" {
		return nil, toolFailure("answer_question refused: " + out.Refusal + ". The attempt is recorded in the user's log.")
	}
	return map[string]any{"success": true, "session": out.Session, "chosen": out.Chosen,
		"note": "KoeCode is choosing those options in the question dialog of '" + out.Session + "'. " + replyNote}, nil
}

// passQuestion hands a session's open question to the user with Koe's
// note (autonomy.KoeSendService.PassQuestion).
func (t *Tools) passQuestion(c Call, args Args) (map[string]any, error) {
	query := strings.TrimSpace(args.str("session"))
	if query == "" {
		return nil, toolFailure("missing `session`")
	}
	req := autonomy.PassRequest{QuestionID: args.str("question_id"), Note: args.str("note")}
	r := t.deps.Messages.Resolve(query)
	if r.Found {
		req.SessionID = r.Session.ID
	} else {
		req.Unresolved = rejection(messages.Result{Reason: unresolved(r), Candidates: r.Candidates}, query)
	}
	out := t.deps.KoeSends.PassQuestion(c.Ctx, req)
	if out.Refusal != "" {
		return nil, toolFailure("pass_question refused: " + out.Refusal + ". The attempt is recorded in the user's log.")
	}
	note := "The question of '" + out.Session + "' is the user's now, with your note on their card."
	if !out.Route.Moved {
		note = "The user already had the question of '" + out.Session + "': your note is on their card, with no new notification."
	}
	return map[string]any{"success": true, "session": out.Session, "question_id": out.Route.QuestionID,
		"route": string(out.Route.Route), "note": note}, nil
}

// unresolved is the reason a recipient named no single session.
func unresolved(r messages.Resolution) messages.Reason {
	if len(r.Candidates) > 0 {
		return messages.ReasonAmbiguous
	}
	return messages.ReasonUnknown
}

// answerList reads answer_question's answers: strings or numbers (an
// option's position: «la segunda» → 2), at least one.
func answerList(raw any) ([]string, bool) {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		switch a := v.(type) {
		case string:
			out = append(out, a)
		case float64:
			out = append(out, strconv.FormatFloat(a, 'f', -1, 64))
		default:
			return nil, false
		}
	}
	return out, true
}

// rejection is why a message to the recipient to was not sent, for the
// agent.
func rejection(res messages.Result, to string) string {
	name := res.To.Name
	switch res.Reason {
	case messages.ReasonEmpty:
		return "the message is empty"
	case messages.ReasonSelf:
		return "that is your own session"
	case messages.ReasonAmbiguous:
		forms := make([]string, 0, len(res.Candidates))
		for _, c := range res.Candidates {
			form := "'" + c.Address + "'"
			if c.Project != "" && c.Address != c.Project+"/"+c.Name {
				form += " (project " + c.Project + ")"
			}
			forms = append(forms, form)
		}
		return fmt.Sprintf("'%s' names more than one session; send it again to one of: %s", to, strings.Join(forms, ", "))
	case messages.ReasonTooLong:
		return fmt.Sprintf("the message is longer than %d characters: send a shorter one, or put the details in a file and say where", messages.MaxMessageRunes)
	case messages.ReasonQueueFull:
		return fmt.Sprintf("%d messages already wait for session '%s': wait until it reads them", messages.MaxQueue, name)
	case messages.ReasonTooMany:
		return fmt.Sprintf("%d of your messages already wait for session '%s': wait until it reads them. Your messages to other sessions are not held back by it", messages.MaxPendingPerTarget, name)
	case messages.ReasonTooFast:
		return fmt.Sprintf("you sent %d messages in the last minute: wait before sending more", messages.MaxPerMinute)
	case messages.ReasonStopped:
		return fmt.Sprintf("session '%s' is stopped and sending never starts it. Start it with open_session (open: false), then send the message again.", name)
	case messages.ReasonNoCapability:
		if res.To.Kind != koewire.SessionKindAgent {
			return fmt.Sprintf("session '%s' has no agent to receive messages", name)
		}
		return fmt.Sprintf("session '%s' cannot receive messages from other sessions (its agent, %s, does not support them)", name, agentOf(res.To))
	case messages.ReasonNoSender:
		return "only a session of this engine can send messages to other sessions"
	case messages.ReasonRefused:
		return "the message was not sent: " + res.Detail
	case messages.ReasonNotDelivered:
		return fmt.Sprintf("the message was typed into session '%s' and not delivered: %s. It is not typed again", name, res.Detail)
	case messages.ReasonNotSaved:
		return "the message was not sent: " + res.Detail
	}
	return fmt.Sprintf("no session of this engine is called '%s'. Call list_recipients to see the sessions you can write to.", to)
}

// MARK: - list_recipients

func (t *Tools) listRecipients(c Call, _ Args) (*koewire.McpCallResult, error) {
	all := t.deps.Sessions.Sessions()
	projects := t.projectsByID()
	addresses := session.CountRecipients(all, projects)
	out := make([]map[string]any, 0, len(all))
	for _, s := range all {
		if ids.Norm(s.ID) == ids.Norm(c.Session) || !canMessage(s) {
			continue
		}
		d := map[string]any{
			"to":    addresses.Address(s),
			"name":  s.Name,
			"agent": agentOf(s),
		}
		addState(d, s)
		if s.ProjectID != nil {
			if p, ok := projects.Project(*s.ProjectID); ok {
				d["project"] = p.Name
			}
		}
		if s.IsOrchestrator {
			d["is_orchestrator"] = true
		}
		if c.Role == catalog.RoleOrchestrator {
			addFootprint(d, s)
		}
		if w := t.waitingFrom(c.Session, s.ID); len(w) > 0 {
			d["your_waiting_messages"] = w
		}
		// Koe is written to with send_message only: its SendMessage
		// address is denied.
		if addr := t.nativeAddress(s); addr != "" && !s.IsOrchestrator {
			d["claude_code_address"] = addr
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		return Text("No other session of this engine can receive messages."), nil
	}
	return Text(jsonText(out)), nil
}

// waitingFrom are the messages the session from sent that wait in session
// to's queue, in delivery order: each one's id (withdraw_message takes it),
// what it waits for, when it was queued and an excerpt.
func (t *Tools) waitingFrom(from, to string) []map[string]any {
	if t.deps.Messages == nil || from == "" {
		return nil
	}
	var out []map[string]any
	for _, e := range t.deps.Messages.View(to) {
		if e.Sender.SessionID == nil || ids.Norm(*e.Sender.SessionID) != ids.Norm(from) {
			continue
		}
		out = append(out, map[string]any{
			"message_id": e.ID,
			"waits_for":  string(e.Waiting),
			"queued_at":  time.UnixMilli(e.QueuedAt).UTC().Format(time.RFC3339),
			"excerpt":    e.Excerpt,
		})
	}
	return out
}

// MARK: - withdraw_message

// withdrawMessage takes one of the caller's messages back from its
// target's queue while it waits (messages.Service.WithdrawSent): its
// target is not told. Koe's is logged in the user's log.
func (t *Tools) withdrawMessage(c Call, args Args) (*koewire.McpCallResult, error) {
	if c.Session == "" {
		return nil, toolFailure("only a session can withdraw its messages")
	}
	id := strings.TrimSpace(args.str("message_id"))
	e, err := t.deps.Messages.WithdrawSent(c.Session, id)
	if err != nil && !errors.Is(err, messages.ErrNotWaiting) {
		return nil, toolFailure("the message was not withdrawn and may still be delivered: " + err.Error())
	}
	if err != nil {
		return nil, toolFailure(fmt.Sprintf("no message of yours with id '%s' is waiting: it was delivered, dropped (you got a notice), is being delivered now, or the id is not one list_recipients gives in your_waiting_messages", id))
	}
	if c.Role == catalog.RoleOrchestrator && t.deps.KoeSends != nil {
		t.deps.KoeSends.KoeWithdrew(e.Target, e.TargetName, e.Text)
	}
	return Text(fmt.Sprintf("Withdrawn: your message to session '%s' will not be delivered, and the session is not told. It said: %q", e.TargetName, messages.Excerpt(e.Text))), nil
}

// canMessage tells whether s takes messages from other sessions.
func canMessage(s koewire.Session) bool {
	return s.Kind == koewire.SessionKindAgent &&
		slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityCrossSessionMessaging)
}

// agentOf is the kind of s's agent: its catalogue id (an ACP agent's),
// else its provider.
func agentOf(s koewire.Session) string {
	if s.Agent != nil && *s.Agent != "" {
		return *s.Agent
	}
	if s.Provider != nil {
		return string(*s.Provider)
	}
	return string(koewire.AgentProviderClaudeCode)
}

// nativeAddress is the address of a Claude Code session for Claude
// Code's own SendMessage: Deps.NativeAddress, else its name; "" for the
// other agents.
func (t *Tools) nativeAddress(s koewire.Session) string {
	if agentOf(s) != string(koewire.AgentProviderClaudeCode) {
		return ""
	}
	if t.deps.NativeAddress != nil {
		return t.deps.NativeAddress(s)
	}
	return s.Name
}

// queuedReply is send_message's answer when the target cannot take the
// message now: the target's state (with what it waits for, when it waits
// for the user), what the message waits for, how many wait for the
// target with it, and that it never expires.
func (t *Tools) queuedReply(res messages.Result) string {
	target := res.To
	if s, ok := t.deps.Sessions.Session(target.ID); ok {
		target = s
	}
	n := res.Pending
	if n < 1 {
		n = 1
	}
	count := "it is the only message waiting for it"
	if n > 1 {
		count = fmt.Sprintf("%d messages wait for it, this one included", n)
	}
	return fmt.Sprintf("Session '%s' cannot take it now: %s. Its state: %s. The message is queued, after the ones sent to it before (%s), and never expires; it is dropped, with a notice to you, only if the session stops or is deleted first. Its id is %s: withdraw_message takes it back while it waits, and list_recipients shows your messages waiting.",
		target.Name, t.waitingReason(target.ID, res.Waiting), stateWords(target), count, res.ID)
}

// waitingReason says what a queued message for session id waits for. The
// user's use of the session says which one holds it now: a voice
// exchange, a key typed into its terminal or a draft in its input box.
func (t *Tools) waitingReason(id string, w messages.Waiting) string {
	switch w {
	case messages.WaitSafePoint:
		return "it is working; the message goes into its current turn at the next safe point (after a tool call), or when the turn ends"
	case messages.WaitTurnEnd:
		return "it is working, and gets the message when its turn ends"
	case messages.WaitUser:
		return "it is waiting for the user (a question, a permission or a dialog), and gets the message once that is answered"
	case messages.WaitTyping:
		if t.deps.Input != nil {
			if r := userUseReason(t.deps.Input.CanTakeInput(id)); r != "" {
				return r
			}
		}
		return "the user is typing or speaking to it"
	case messages.WaitStarting:
		return "it is starting"
	case messages.WaitHeld:
		return "its messages are held while Koe is paused"
	}
	return "messages sent to it before go first"
}

// userUseReason says how the user is using a session when h holds it for
// that (session.HoldVoice, session.HoldsUserTyping); "" when it does not.
func userUseReason(h session.InputHolds) string {
	var why []string
	if h.Has(session.HoldVoice) {
		why = append(why, "the user is in a voice exchange with it")
	}
	if h.Has(session.HoldInputBox) {
		why = append(why, "its input box holds text not sent yet")
	}
	if h.Has(session.HoldTyping) {
		why = append(why, fmt.Sprintf("a key was typed into its terminal less than %d seconds ago", int(session.RecentTyping.Seconds())))
	}
	return strings.Join(why, ", and ")
}
