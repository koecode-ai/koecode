// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package catalog

import _ "embed"

// Instructions are the MCP server's instructions (initialize): the rules
// that change what an agent does with the tools, most important first.
// Claude Code and OpenCode show them to the agent; Claude Code cuts them at
// 4,096 characters, so a test keeps them well under that.
//
//go:embed instructions.txt
var Instructions string
