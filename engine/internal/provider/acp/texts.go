// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The texts for the person that only ACP sessions and the ACP part of the
// agent catalogue give. Each agent is named by its name as the user sees
// it (AgentInfo.Name).

// ProtocolVersionText is the error of a session whose agent answered
// initialize with a protocol version other than the one the engine speaks.
func ProtocolVersionText(agent string, version protocol.ProtocolVersion) koewire.Text {
	return texts.AcpProtocolVersion(agent, int(version), int(protocol.ProtocolV1))
}

// NoResumeText is the status line of a session reopened with an agent that
// announces neither session/resume nor loadSession: a new conversation
// starts.
func NoResumeText(agent string) koewire.Text { return texts.AcpNoResume(agent) }

// RestartedText is the status line of a session whose agent did not end a
// cancelled turn within the cancel bound (Options.CancelBound): the
// engine stopped it and started it again on the same conversation.
func RestartedText(agent string) koewire.Text { return texts.AcpAgentRestarted(agent) }

// ModelNotAppliedText is the status line of a session that asked for a
// model the agent does not offer: it runs with the agent's own.
func ModelNotAppliedText(agent, model string) koewire.Text {
	return texts.AcpModelNotApplied(agent, model)
}

// LimitationsText is what is known not to work in KoeCode with the
// included agent of that catalogue id; zero for one with nothing known.
func LimitationsText(id string) koewire.Text {
	switch id {
	case "antigravity":
		return texts.AgentLimitationsAntigravity()
	case "gemini":
		return texts.AgentLimitationsGeminiCLI()
	case "copilot":
		return texts.AgentLimitationsCopilot()
	case "grok":
		return texts.AgentLimitationsGrok()
	}
	return koewire.Text{}
}
