// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.ChatPeerKind
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalResources

/**
 * Who the other side of a message between sessions is, read through [string] (the app's strings): the app's label
 * for its `peer_kind`, or for another session its name as it came («Otra sesión» without one). A kind this app does
 * not know is named like a session.
 */
internal fun ChatPeer.shownName(string: (Int) -> String): String = when (peerKind) {
    ChatPeerKind.Koe -> string(R.string.peer_message_delegated_by_koe)
    ChatPeerKind.App -> string(R.string.app_name)
    ChatPeerKind.BackgroundTask -> string(R.string.chat_peer_background_task)
    ChatPeerKind.Subagent -> string(R.string.chat_peer_subagent)
    ChatPeerKind.Session, is ChatPeerKind.Unknown -> sessionName?.takeIf { it.isNotBlank() } ?: string(R.string.queue_sender_session)
}

/** [peer]'s [shownName] in the app's language, again when the language changes. */
@Composable
internal fun chatPeerName(peer: ChatPeer): String = peer.shownName(LocalResources.current::getString)
