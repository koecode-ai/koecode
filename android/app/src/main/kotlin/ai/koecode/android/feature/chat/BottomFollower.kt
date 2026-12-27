// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop

/**
 * The chat's one rule of scrolling, pure: what the list does on each [Event], from whether it follows its bottom.
 * - A drag stops following; the end of a scroll follows again when it ends at the bottom.
 * - Disclosure pauses following before remeasurement, including for the next streaming update.
 * - A permission card that arrives while the chat is scrolled up is brought into view.
 * - A prompt the user sends follows the bottom again.
 * Apple's counterpart is apple/Shared/Models/ChatFollowRule.swift.
 */
internal object ChatScrollRule {
    data class State(val following: Boolean = true)

    sealed interface Event {
        data object Drag : Event

        data class ScrollEnded(val atBottom: Boolean) : Event

        data object Arrived : Event

        data object Disclosure : Event

        data class PermissionArrived(val blockId: String) : Event

        data object Sent : Event
    }

    sealed interface Action {
        data object None : Action

        data object ToBottom : Action

        data class ToBlock(val blockId: String) : Action
    }

    fun decide(state: State, event: Event): Pair<State, Action> = when (event) {
        Event.Drag, Event.Disclosure -> State(following = false) to Action.None
        is Event.ScrollEnded -> State(following = event.atBottom) to Action.None
        Event.Arrived -> state to if (state.following) Action.ToBottom else Action.None
        is Event.PermissionArrived -> state to if (state.following) Action.ToBottom else Action.ToBlock(event.blockId)
        Event.Sent -> State(following = true) to Action.ToBottom
    }
}

/** Whether a list follows what arrives at its bottom: [ChatScrollRule]'s state, held for a page. */
@Stable
internal class BottomFollower(private val list: LazyListState, following: Boolean = true) {
    // When the whole conversation fits, Bottom arrangement leaves space above its first item.
    // Keep that space as scrollable padding when the detail makes the conversation taller.
    var leadingSpace by mutableStateOf(0)
        private set

    private var disclosureLayout: LazyListLayoutInfo? = null

    fun measured(layout: LazyListLayoutInfo) {
        val previous = disclosureLayout ?: return
        if (layout === previous) return
        disclosureLayout = null
        on(ChatScrollRule.Event.ScrollEnded(!list.canScrollForward))
    }

    var state by mutableStateOf(ChatScrollRule.State(following))
        private set

    /** The action to apply to the list after [event]. */
    fun on(event: ChatScrollRule.Event): ChatScrollRule.Action {
        val (next, action) = ChatScrollRule.decide(state, event)
        when (event) {
            ChatScrollRule.Event.Disclosure -> disclosureLayout = list.layoutInfo
            ChatScrollRule.Event.Arrived -> Unit
            else -> disclosureLayout = null
        }
        if (event == ChatScrollRule.Event.Disclosure && !list.canScrollBackward) {
            leadingSpace += list.layoutInfo.visibleItemsInfo.firstOrNull()?.offset?.coerceAtLeast(0) ?: 0
        } else if (next.following) {
            leadingSpace = 0
        }
        state = next
        return action
    }
}

/** All inline disclosures, including those nested in older message types. */
internal val LocalChatDisclosure = staticCompositionLocalOf<() -> Unit> { {} }

/** The trailing spacer is an end target even when the last reply is taller than the viewport. */
@Composable
internal fun rememberBottomFollower(listState: LazyListState): BottomFollower {
    // Restore the intent with the list position. The saved index alone cannot say
    // whether more text arrived while the chat was off screen.
    val follower = rememberSaveable(listState, saver = Saver<BottomFollower, Boolean>(
        save = { it.state.following },
        restore = { BottomFollower(listState, it) },
    )) { BottomFollower(listState) }
    LaunchedEffect(listState) {
        listState.interactionSource.interactions.collect { if (it is DragInteraction.Start) follower.on(ChatScrollRule.Event.Drag) }
    }
    LaunchedEffect(listState) {
        snapshotFlow { listState.isScrollInProgress }
            .distinctUntilChanged()
            .drop(1)
            .collect { moving ->
                if (!moving) follower.on(ChatScrollRule.Event.ScrollEnded(atBottom = !listState.canScrollForward))
            }
    }
    LaunchedEffect(listState) {
        var previous = 0
        snapshotFlow { listState.layoutInfo }.collect { layout ->
            follower.measured(layout)
            val height = layout.viewportSize.height
            if (previous > 0 && height > 0 && height != previous && !follower.state.following && !listState.isScrollInProgress) {
                listState.scrollBy((previous - height).toFloat())
            }
            previous = height
        }
    }
    LaunchedEffect(listState) {
        // React to the measured edge, including late text layout and viewport changes.
        // A message revision can precede its measure, when the old end index is stale.
        snapshotFlow { listState.canScrollForward && !listState.isScrollInProgress }
            .collect { below ->
                if (below) listState.apply(follower.on(ChatScrollRule.Event.Arrived))
            }
    }
    return follower
}

/** Applies [action] to the list. */
internal suspend fun LazyListState.apply(action: ChatScrollRule.Action, indexOf: (String) -> Int = { -1 }) {
    when (action) {
        ChatScrollRule.Action.None -> Unit
        ChatScrollRule.Action.ToBottom -> requestScrollToItem((layoutInfo.totalItemsCount - 1).coerceAtLeast(0))
        is ChatScrollRule.Action.ToBlock -> indexOf(action.blockId).takeIf { it >= 0 }?.let { animateScrollToItem(it) }
    }
}
