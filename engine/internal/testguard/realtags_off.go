// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !(claude_real || claude_record || codex_real || codex_record || opencode_real || opencode_record || acp_real || acp_record || qwen_real || qwen_record || copilot_record)

package testguard

// realTags: built with a real agent's tag (realtags_on.go).
const realTags = false
