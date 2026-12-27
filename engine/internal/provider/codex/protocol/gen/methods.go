// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// SchemaVersion is the Codex release the schema copy comes from.
const SchemaVersion = "0.175.0"

// clientRequests are the requests the engine sends: their parameters
// (<Name>Params) and results (<Name>Response) are generated.
var clientRequests = []string{
	"initialize",
	"thread/start",
	"thread/resume",
	"thread/read",
	"thread/turns/list",
	"thread/items/list",
	"thread/name/set",
	"thread/compact/start",
	"thread/inject_items",
	"turn/start",
	"turn/steer",
	"turn/interrupt",
	"account/rateLimits/read",
	"account/read",
}

// clientNotifications are the notifications the engine sends (no
// parameters).
var clientNotifications = []string{
	"initialized",
}

// serverNotifications are the notifications the provider reads.
var serverNotifications = []string{
	"error",
	"warning",
	"configWarning",
	"deprecationNotice",
	"thread/started",
	"thread/status/changed",
	"thread/closed",
	"thread/name/updated",
	"thread/tokenUsage/updated",
	"thread/compacted",
	"turn/started",
	"turn/completed",
	"turn/diff/updated",
	// The turn's plan (Codex's update_plan tool), whole on every update.
	"turn/plan/updated",
	"item/started",
	"item/completed",
	"item/agentMessage/delta",
	"item/commandExecution/outputDelta",
	"item/fileChange/outputDelta",
	"item/mcpToolCall/progress",
	// [UNSTABLE] in Codex's schema: the reviewer's (auto_review) decision
	// on an escalation, read for its rejections only.
	"item/autoApprovalReview/completed",
	"serverRequest/resolved",
	"mcpServer/startupStatus/updated",
	"account/rateLimits/updated",
}

// Every server request gets its method name, and the stable ones their
// parameters and results: the provider answers each of them.
