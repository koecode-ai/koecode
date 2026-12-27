// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/agents/icons: do not edit. Regenerate with `go -C assets/agents run ./cmd/generate`.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import androidx.annotation.DrawableRes

/** The drawable of every agent icon of the common source, by catalog id. Dark variants are in drawable-night. */
internal object AgentIconResources {
    /** The generic icon: the one of every id without an icon of its own. */
    @DrawableRes
    val generic: Int = R.drawable.agent_icon_generic

    /** The ids with an icon of their own. */
    val byId: Map<String, Int> = mapOf(
        "antigravity" to R.drawable.agent_icon_antigravity,
        "auggie" to R.drawable.agent_icon_auggie,
        "claude_code" to R.drawable.agent_icon_claude_code,
        "cline" to R.drawable.agent_icon_cline,
        "codex" to R.drawable.agent_icon_codex,
        "copilot" to R.drawable.agent_icon_copilot,
        "gemini" to R.drawable.agent_icon_gemini,
        "goose" to R.drawable.agent_icon_goose,
        "grok" to R.drawable.agent_icon_grok,
        "junie" to R.drawable.agent_icon_junie,
        "kimi" to R.drawable.agent_icon_kimi,
        "kiro" to R.drawable.agent_icon_kiro,
        "mistral-vibe" to R.drawable.agent_icon_mistral_vibe,
        "opencode" to R.drawable.agent_icon_opencode,
        "qwen" to R.drawable.agent_icon_qwen,
    )

    /** The drawable of [id]: its own icon, else the generic one. */
    @DrawableRes
    fun of(id: String?): Int = id?.let(byId::get) ?: generic
}
