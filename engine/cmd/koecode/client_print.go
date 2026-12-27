// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// How `koecode client` prints sessions, turns, prompts and chat items.

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// providerText is the session's provider, with its model when known.
func providerText(s koewire.Session) string {
	if s.Provider == nil {
		return "-"
	}
	out := string(*s.Provider)
	if s.Model != nil && *s.Model != "" {
		out += " (" + *s.Model + ")"
	}
	return out
}

// allProviderCapabilities are the capabilities this client knows, in the
// schema's order.
var allProviderCapabilities = []koewire.ProviderCapability{
	koewire.ProviderCapabilityPTYTerminal,
	koewire.ProviderCapabilityHooks,
	koewire.ProviderCapabilityToolDeny,
	koewire.ProviderCapabilityCrossSessionMessaging,
	koewire.ProviderCapabilityBackgroundTurns,
	koewire.ProviderCapabilityAskUserQuestion,
	koewire.ProviderCapabilityResume,
	koewire.ProviderCapabilityInternalMessages,
}

// capabilitiesText is what the session's agent supports (unknown values
// included, as the engine sent them) and the known capabilities it lacks.
func capabilitiesText(caps []koewire.ProviderCapability) (has, lacks string) {
	var h, l []string
	for _, c := range caps {
		h = append(h, string(c))
	}
	for _, c := range allProviderCapabilities {
		if !slices.Contains(caps, c) {
			l = append(l, string(c))
		}
	}
	join := func(v []string) string {
		if len(v) == 0 {
			return "-"
		}
		return strings.Join(v, ", ")
	}
	return join(h), join(l)
}

// turnPrinter prints the tools, permissions and questions of a turn as
// they happen.
type turnPrinter struct {
	w         io.Writer
	sessionID string
	tools     map[string]koewire.ChatToolState
	prompt    *koewire.PendingPermission
	session   koewire.Session
}

func (p *turnPrinter) event(f koewire.Frame) {
	switch m := f.Msg.(type) {
	case *koewire.ChatUpsert:
		t := m.Item.Tool
		if t == nil || p.tools[t.ToolUseID] == t.State {
			return
		}
		p.tools[t.ToolUseID] = t.State
		switch t.State {
		case koewire.ChatToolStateRunning:
			fmt.Fprintf(p.w, "→ %s%s\n", t.Name, toolInput(t.Input))
		case koewire.ChatToolStateSucceeded:
			fmt.Fprintf(p.w, "✓ %s\n", t.Name)
		default:
			fmt.Fprintf(p.w, "✗ %s (%s)\n", t.Name, t.State)
		}
	case *koewire.SessionUpsert, *koewire.SessionPatch:
		if client.ApplySessionEvent(&p.session, f) {
			p.pending()
		}
	}
}

// pending prints the session's open prompt when it is a new one.
func (p *turnPrinter) pending() {
	pp := p.session.PendingPermission
	if pp != nil && (p.prompt == nil || p.prompt.RequestID != pp.RequestID) {
		printPrompt(p.w, p.sessionID, *pp)
	}
	p.prompt = pp
}

func toolInput(in map[string]any) string {
	if len(in) == 0 {
		return ""
	}
	data, err := json.Marshal(in)
	if err != nil {
		return ""
	}
	return " " + abbreviate(string(data), 120)
}

// printPrompt prints a permission prompt or a question, with how to answer.
func printPrompt(w io.Writer, sessionID string, p koewire.PendingPermission) {
	if q := p.Question; q != nil && int(q.CurrentIndex) < len(q.Questions) {
		item := q.Questions[q.CurrentIndex]
		fmt.Fprintf(w, "? %s\n", item.Question)
		for i, o := range item.Options {
			fmt.Fprintf(w, "  %d) %s\n", i, o.Label)
		}
		fmt.Fprintf(w, "  answer with: koecode client answer %s <option>\n", sessionID)
		return
	}
	// Whole: it is what the user approves.
	fmt.Fprintf(w, "! Permission for %s: %s\n", p.Tool, p.Message.Text)
	always := ""
	if p.AllowAlways {
		always = " [--always]"
	}
	fmt.Fprintf(w, "  answer with: koecode client permission %s allow|deny%s\n", sessionID, always)
}

// abbreviate is s on one line in at most n characters.
func abbreviate(s string, n int) string {
	return ids.ClipWithin(strings.ReplaceAll(s, "\n", " "), n)
}

// chatItemText is a chat item in one line.
func chatItemText(it koewire.ChatItem) string {
	switch {
	case it.User != nil:
		return abbreviate(it.User.Text, 200)
	case it.Assistant != nil:
		return abbreviate(it.Assistant.Text, 200)
	case it.Tool != nil:
		return it.Tool.Name + " (" + string(it.Tool.State) + ")" + toolInput(it.Tool.Input)
	case it.Permission != nil:
		out := it.Permission.Tool + ": " + abbreviate(it.Permission.Message.Text, 160)
		if o := it.Permission.Outcome; o != nil {
			out += " → " + string(*o)
		}
		return out
	case it.Peer != nil:
		// A message between sessions (or Koe's, the app's, an order): who
		// it is from or to, then its text.
		who := string(it.Peer.PeerKind)
		if name := client.Deref(it.Peer.SessionName); name != "" {
			who = name
		}
		way := "from"
		if it.Peer.Outgoing {
			way = "to"
		}
		return way + " " + who + ": " + abbreviate(it.Peer.Text, 200)
	case it.Status != nil:
		return string(it.Status.Code) + " " + client.Deref(it.Status.Text)
	case it.Error != nil:
		return abbreviate(it.Error.Message.Text, 200)
	}
	return ""
}
