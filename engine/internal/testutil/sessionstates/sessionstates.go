// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package sessionstates enumerates session snapshots for the tests that pin
// how the engine classifies what a session is doing or waits for: every
// status, activity, pending permission (none, a tool, a question), held
// peer message and awaited reply (All), and every combination of the
// classifier's inputs with their sources (Classified).
package sessionstates

import (
	"fmt"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Case is one combination, Name telling it apart in a golden table.
type Case struct {
	Name    string
	Session koewire.Session
}

// Statuses, Activities and the rest are the values each field takes.
var (
	Statuses   = []koewire.SessionStatus{koewire.SessionStatusStopped, koewire.SessionStatusStarting, koewire.SessionStatusRunning}
	Activities = []koewire.SessionActivity{
		koewire.SessionActivityIdle, koewire.SessionActivityWorking, koewire.SessionActivityCompacting,
		koewire.SessionActivityWaitingPermission, koewire.SessionActivityWaitingFolderTrust, koewire.SessionActivityWaitingDialog,
	}
	permissions = []string{"none", "tool", "question"}
)

// All is every combination, in a fixed order.
func All() []Case {
	var out []Case
	for _, st := range Statuses {
		for _, act := range Activities {
			for _, perm := range permissions {
				for _, holding := range []bool{false, true} {
					for _, awaiting := range []bool{false, true} {
						s := koewire.Session{ID: "s1", Status: st, Activity: act, HoldingPeerMessage: holding}
						switch perm {
						case "tool":
							s.PendingPermission = &koewire.PendingPermission{Tool: "Bash", Message: koewire.Text{Text: "rm -rf build"}}
						case "question":
							s.PendingPermission = &koewire.PendingPermission{Tool: "AskUserQuestion", Message: koewire.Text{Text: "asks"},
								Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which one?"}}}}
						}
						if awaiting {
							s.AwaitingReplySince = new(int64(1000))
						}
						out = append(out, Case{
							Name:    fmt.Sprintf("%s/%s/perm=%s/holding=%t/awaiting=%t", st, act, perm, holding, awaiting),
							Session: s,
						})
					}
				}
			}
		}
	}
	return out
}

// Classified is every combination of the classifier's inputs
// (session.Inputs): each status with the activities its FSM gives it, the
// request shown with its source, the agent's dialog with its source, a
// held peer message and an MCP elicitation (compaction is the activity
// compacting); then the blocks the engine adds (the agent's retry, a block
// it keeps, the session's plans). Session is what the projection writes from them
// (session.Inputs.Project), classified fields included.
func Classified() []Case {
	type base struct {
		st  koewire.SessionStatus
		act koewire.SessionActivity
	}
	bases := []base{
		{koewire.SessionStatusStopped, koewire.SessionActivityIdle},
		{koewire.SessionStatusStarting, koewire.SessionActivityIdle},
		{koewire.SessionStatusRunning, koewire.SessionActivityIdle},
		{koewire.SessionStatusRunning, koewire.SessionActivityWorking},
		{koewire.SessionStatusRunning, koewire.SessionActivityCompacting},
		{koewire.SessionStatusRunning, koewire.SessionActivityWaitingPermission},
	}
	type pending struct {
		name string
		pp   *koewire.PendingPermission
		sig  provider.WaitSignal
	}
	tool := &koewire.PendingPermission{Tool: "Bash", Message: koewire.Text{Text: "rm -rf build"}}
	question := &koewire.PendingPermission{Tool: "AskUserQuestion", Message: koewire.Text{Text: "asks"},
		Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which one?"}}}}
	pendings := []pending{
		{"none", nil, provider.SignalNone},
		{"tool/hook", tool, provider.SignalHook},
		{"tool/protocol", tool, provider.SignalProtocol},
		{"question/hook", question, provider.SignalHook},
		{"question/protocol", question, provider.SignalProtocol},
	}
	type dialog struct {
		name string
		d    provider.Dialog
		sig  provider.WaitSignal
	}
	dialogs := []dialog{
		{"none", provider.DialogNone, provider.SignalNone},
		{"folder_trust/protocol", provider.DialogFolderTrust, provider.SignalProtocol},
		{"folder_trust/terminal", provider.DialogFolderTrust, provider.SignalTerminal},
		{"other/protocol", provider.DialogOther, provider.SignalProtocol},
		{"other/terminal", provider.DialogOther, provider.SignalTerminal},
	}
	var out []Case
	for _, b := range bases {
		for _, p := range pendings {
			for _, d := range dialogs {
				for _, held := range []bool{false, true} {
					for _, elicitation := range []bool{false, true} {
						in := session.Inputs{
							Status: b.st, Activity: b.act,
							Pending: clonePending(p.pp), PendingSignal: p.sig,
							Dialog: d.d, DialogSignal: d.sig,
							Held: held, Elicitation: elicitation,
						}
						if held {
							in.HeldSignal = provider.SignalProtocol
						}
						s := koewire.Session{ID: "s1"}
						in.Project(&s)
						out = append(out, Case{
							Name: fmt.Sprintf("%s/%s/perm=%s/dialog=%s/held=%t/elicitation=%t",
								b.st, b.act, p.name, d.name, held, elicitation),
							Session: s,
						})
					}
				}
			}
		}
	}
	// The blocks the engine adds to the agent's waits: the agent's retry
	// after a limit, a block the engine keeps (an agent that ended on its
	// own), and the session's plans that need something; each with every
	// status, with no request and with a permission over it.
	retry := &session.Block{Reason: koewire.SessionBlockReasonUsageLimit, Since: 2000, RetryAt: 9000}
	kept := &session.Block{Reason: koewire.SessionBlockReasonAgentExited, Since: 3000}
	blocks := []struct {
		name string
		in   session.Inputs
	}{
		{"retry=usage_limit", session.Inputs{Retry: retry}},
		{"saved=agent_exited", session.Inputs{Saved: kept}},
		{"plans=p1", session.Inputs{PlanIDs: []string{"p1"}}},
		{"saved=agent_exited/plans=p1", session.Inputs{Saved: kept, PlanIDs: []string{"p1"}}},
	}
	for _, b := range bases {
		for _, p := range pendings[:2] {
			for _, bl := range blocks {
				in := bl.in
				in.Status, in.Activity = b.st, b.act
				in.Pending, in.PendingSignal = clonePending(p.pp), p.sig
				s := koewire.Session{ID: "s1"}
				in.Project(&s)
				out = append(out, Case{
					Name:    fmt.Sprintf("%s/%s/perm=%s/%s", b.st, b.act, p.name, bl.name),
					Session: s,
				})
			}
		}
	}
	return out
}

func clonePending(p *koewire.PendingPermission) *koewire.PendingPermission {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}
