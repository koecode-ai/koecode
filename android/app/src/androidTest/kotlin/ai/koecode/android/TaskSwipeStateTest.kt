// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.tasks.rememberTaskSwipeState
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxState
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A task card's swipe state: a card that leaves the board swiped (the
 * engine's event moved its task before the swipe settled) comes back settled in its next column, not
 * swiped. With a saved state the lazy list gave it back swiped, and the card moved its task again, or
 * crashed the app on the last column.
 */
@RunWith(AndroidJUnit4::class)
class TaskSwipeStateTest {

    @get:Rule
    val compose = createComposeRule()

    @Test
    fun aCardThatLeavesSwipedComesBackSettled() {
        var shown by mutableStateOf(true)
        val composedWith = mutableListOf<SwipeToDismissBoxValue>()
        lateinit var state: SwipeToDismissBoxState
        lateinit var scope: CoroutineScope
        compose.setContent {
            scope = rememberCoroutineScope()
            LazyColumn {
                if (shown) {
                    item(key = "task-1") {
                        state = rememberTaskSwipeState()
                        composedWith += state.currentValue
                        SwipeToDismissBox(state = state, backgroundContent = {}) { Text(text = "Tarea") }
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.runOnUiThread { scope.launch { state.snapTo(SwipeToDismissBoxValue.StartToEnd) } }
        compose.waitForIdle()
        assertEquals(SwipeToDismissBoxValue.StartToEnd, state.currentValue)

        // The event takes it out swiped; it comes back (its next column, the same key in the same list).
        shown = false
        compose.waitForIdle()
        composedWith.clear()
        shown = true
        compose.waitForIdle()
        assertEquals(SwipeToDismissBoxValue.Settled, composedWith.first())
        assertEquals(SwipeToDismissBoxValue.Settled, state.currentValue)
    }
}
