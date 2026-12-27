// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"strings"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The voice tool: end_voice_mode. The engine has no voice of its own: the Mac
// app is one more client.
//
// The rule has one source, the record of the last prompt the session's
// agent accepted (session.Manager.LastPrompt): whether it was spoken, and
// the client that sent it. Nothing is read from a prompt's text nor from
// when it came, and no other session's record is looked at, so a session
// closes only the voice of the device that last spoke to it.

// Voice is what end_voice_mode reads and writes of a session
// (session.Manager).
type Voice interface {
	// LastPrompt is the last prompt the session's agent accepted.
	LastPrompt(sessionID string) (session.LastPrompt, bool)
	// VoiceEndedByAgent writes the chat line that says the agent turned
	// voice mode off, and why.
	VoiceEndedByAgent(sessionID, reason string) bool
}

// The refusals of end_voice_mode, for the agent.
const (
	notSpoken      = "your last message was not spoken by the user, so there is no voice mode to close"
	speakerGone    = "the device the user spoke from is not connected now, or its KoeCode app cannot close voice mode until it is updated; nothing was closed"
	voiceNotOnHere = "voice mode is no longer on for this session there (the user closed it or moved to another session); nothing was closed"
)

func (t *Tools) addVoiceTools() {
	ready := func() bool { return t.devicesReady() && t.deps.Voice != nil }
	t.funcs[agenttext.VoiceEndTool] = tool(agenttext.VoiceEndTool,
		toolSpec{required: []string{"reason"}, unavailable: unless(noDevices, ready), failed: heading("Voice mode was not closed: ")},
		t.endVoiceMode)
}

// endVoiceMode turns voice mode off on the device that sent the calling
// session's last prompt, when that prompt was spoken: the device rpc
// voice.end goes to that client alone, and once it says it turned voice
// off the session's chat says so with the agent's reason.
func (t *Tools) endVoiceMode(c Call, args Args) (*koewire.McpCallResult, error) {
	reason := strings.TrimSpace(args.str("reason"))
	if reason == "" {
		return nil, bareFailure("Missing required parameter: reason")
	}
	last, ok := t.deps.Voice.LastPrompt(c.Session)
	if !ok || !last.Voice || last.Origin.DeviceID == "" {
		return nil, toolFailure(notSpoken)
	}
	// Able lists the most recent connection first: of several of the same
	// device, the one it uses now.
	var speaker *devices.Target
	for _, tg := range t.deps.Devices.Able(koewire.MethodVoiceEnd) {
		if tg.Identity == last.Origin.DeviceID {
			speaker = &tg
			break
		}
	}
	if speaker == nil {
		return nil, toolFailure(speakerGone)
	}
	v, tg, err := t.deps.Devices.CallOn(c.Ctx, c.Session, koewire.MethodVoiceEnd, speaker.ClientID, &koewire.VoiceEndParams{})
	if err != nil {
		return nil, err
	}
	if r, ok := v.(*koewire.VoiceEndResult); !ok || !r.Ended {
		return nil, toolFailure(voiceNotOnHere)
	}
	t.deps.Voice.VoiceEndedByAgent(c.Session, reason)
	return Text("Voice mode closed on " + targetLabel(withPicked(tg, *speaker)) + ". The user heard a closing tone and reads your reason in the chat. Do not answer what you heard."), nil
}
