// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.koewire.Task
import android.content.ClipData
import androidx.compose.foundation.draganddrop.dragAndDropTarget
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draganddrop.DragAndDropEvent
import androidx.compose.ui.draganddrop.DragAndDropSourceModifierNode
import androidx.compose.ui.draganddrop.DragAndDropTarget
import androidx.compose.ui.draganddrop.DragAndDropTransferData
import androidx.compose.ui.draganddrop.toAndroidDragEvent
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.center
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.node.DelegatingNode
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.requireGraphicsContext
import androidx.compose.ui.platform.InspectorInfo

/*
 * Dragging a card to another column, or above another pending card, as on the iPhone. A long press picks the card
 * up (Android's gesture for dragging; the card's menu stays on ⋮), started by the card's own long click so that a
 * tap still opens its detail: Compose's dragAndDropSource detects the long press itself and takes the tap with it.
 * The drag carries the task in its local state, which only this app's windows see, so nothing dropped from another
 * app is taken for a task.
 */

private data class DraggedTask(val id: String)

/** Picks up the card it is put on ([taskDragSource]) as the platform's drag, its shadow the card as drawn. */
class TaskDragSource {
    internal var node: TaskDragNode? = null

    /** Starts dragging the card, from its long press. */
    fun start() {
        node?.start()
    }
}

@Composable
fun rememberTaskDragSource(): TaskDragSource = remember { TaskDragSource() }

/** This is [task]'s card, which [source] drags. */
fun Modifier.taskDragSource(source: TaskDragSource, task: Task): Modifier = this then TaskDragElement(source, task.id, task.title)

private data class TaskDragElement(val source: TaskDragSource, val id: String, val title: String) : ModifierNodeElement<TaskDragNode>() {
    override fun create() = TaskDragNode(source, id, title)

    override fun update(node: TaskDragNode) = node.update(source, id, title)

    override fun InspectorInfo.inspectableProperties() {
        name = "taskDragSource"
    }
}

internal class TaskDragNode(private var source: TaskDragSource, private var id: String, private var title: String) : DelegatingNode(), DrawModifierNode {
    private var layer: GraphicsLayer? = null
    private var drawn = Size.Zero

    private val drag = delegate(
        DragAndDropSourceModifierNode { _ ->
            val shadow = layer ?: return@DragAndDropSourceModifierNode
            startDragAndDropTransfer(DragAndDropTransferData(ClipData.newPlainText(title, title), localState = DraggedTask(id)), drawn) { drawLayer(shadow) }
        },
    )

    fun update(source: TaskDragSource, id: String, title: String) {
        if (this.source !== source) {
            if (this.source.node === this) this.source.node = null
            source.node = this
        }
        this.source = source
        this.id = id
        this.title = title
    }

    fun start() {
        if (drawn != Size.Zero) drag.requestDragAndDropTransfer(drawn.center)
    }

    override fun onAttach() {
        layer = requireGraphicsContext().createGraphicsLayer()
        source.node = this
    }

    override fun onDetach() {
        layer?.let { requireGraphicsContext().releaseGraphicsLayer(it) }
        layer = null
        if (source.node === this) source.node = null
    }

    /** Draws the card through a layer, which the drag's shadow draws again. */
    override fun ContentDrawScope.draw() {
        val shadow = layer ?: return drawContent()
        drawn = size
        shadow.record { this@draw.drawContent() }
        drawLayer(shadow)
    }
}

/** The task a drag carries, or null when it is not one of the board's cards. */
private fun DragAndDropEvent.taskId(): String? = (toAndroidDragEvent().localState as? DraggedTask)?.id

/** A place a card can be dropped on, [targeted] while one is over it. */
class TaskDropTarget internal constructor(private val onDrop: (String) -> Unit) : DragAndDropTarget {
    var targeted by mutableStateOf(false)
        private set

    override fun onEntered(event: DragAndDropEvent) {
        targeted = true
    }

    override fun onExited(event: DragAndDropEvent) {
        targeted = false
    }

    override fun onEnded(event: DragAndDropEvent) {
        targeted = false
    }

    override fun onDrop(event: DragAndDropEvent): Boolean {
        targeted = false
        val id = event.taskId() ?: return false
        onDrop(id)
        return true
    }
}

/** A drop target that hands the dropped task's id to [onDrop]. */
@Composable
fun rememberTaskDropTarget(onDrop: (String) -> Unit): TaskDropTarget {
    val current by rememberUpdatedState(onDrop)
    return remember { TaskDropTarget { current(it) } }
}

/** Takes the board's cards dropped here, when [enabled]. */
fun Modifier.taskDropTarget(target: TaskDropTarget, enabled: Boolean): Modifier =
    if (!enabled) this else dragAndDropTarget(shouldStartDragAndDrop = { it.taskId() != null }, target = target)
