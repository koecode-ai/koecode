// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// SchemaVersion is the release of the ACP JSON schema the copy comes from
// (tag schema-v<SchemaVersion> of agentclientprotocol/agent-client-protocol).
const SchemaVersion = "1.32.0"

// protocolVersion is the ACP protocol version the types are for: the
// "version" of meta.json, which Generate checks. It is generated as
// ProtocolV1.
const protocolVersion = 1

// agentRequests are the requests the engine sends to the agent: their
// parameters (<…>Request) and results (<…>Response) are generated.
// authenticate, logout, session/list and session/delete are left out: the
// engine never calls them.
var agentRequests = []string{
	"initialize",
	"session/new",
	"session/load",
	"session/resume",
	"session/close",
	"session/set_mode",
	"session/set_config_option",
	"session/prompt",
}

// agentNotifications are the notifications the engine sends to the agent.
var agentNotifications = []string{
	"session/cancel",
}

// clientRequests are the requests the agent sends that the engine serves:
// their parameters and results are generated.
var clientRequests = []string{
	"session/request_permission",
	"fs/read_text_file",
	"fs/write_text_file",
	"terminal/create",
	"terminal/output",
	"terminal/release",
	"terminal/wait_for_exit",
	"terminal/kill",
}

// clientNotifications are the notifications from the agent the engine
// reads.
var clientNotifications = []string{
	"session/update",
}

// clientUnserved are client methods of the schema the engine does not
// announce nor serve (it answers -32601): only their method name is
// generated.
var clientUnserved = []string{
	"elicitation/create",
	"elicitation/complete",
}

// extraTypes are definitions generated besides what the methods reach:
// variants of a union kept as raw JSON that the engine builds.
var extraTypes = []string{
	// McpServer has no tag on its stdio variant; the engine hands its
	// own MCP server to the agent this way (every agent supports it).
	"McpServerStdio",
}
