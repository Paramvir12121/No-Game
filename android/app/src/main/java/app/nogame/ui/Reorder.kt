package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.zIndex
import app.nogame.R
import app.nogame.Repo

/**
 * Tasks in the order kept, to put in another order: hold a task and drag
 * it, or drag its handle (row gets the handle's Modifier) at once;
 * TalkBack: Move up, Move down. The new order is kept when the drag ends.
 * A tap still opens the task, and a plain swipe still scrolls: the hold
 * comes first.
 */
@Composable
fun <T> Reorderable(items: List<T>, idOf: (T) -> Long, repo: Repo, row: @Composable (T, Modifier) -> Unit) {
    var order by remember(items) { mutableStateOf(items) }
    var dragged by remember { mutableStateOf<Long?>(null) }
    var offset by remember { mutableFloatStateOf(0f) }
    val heights = remember { mutableStateMapOf<Long, Int>() }
    val haptics = LocalHapticFeedback.current
    val shown = items.map(idOf)
    fun moveTo(id: Long, to: Int) {
        if (to != shown.indexOf(id)) repo.moveTask(shown, id, to)
    }
    Column {
        for ((i, t) in order.withIndex()) key(idOf(t)) {
            // Keyed by the task: its row (and the drag going on in it)
            // moves with it as the order changes, rather than being made
            // anew, which would end the drag.
            val id = idOf(t)
            val isDragged = id == dragged
            val start: (Offset) -> Unit = {
                dragged = id
                offset = 0f
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
            }
            val end: () -> Unit = {
                moveTo(id, order.indexOfFirst { idOf(it) == id })
                dragged = null
                offset = 0f
            }
            val cancel: () -> Unit = {
                dragged = null
                offset = 0f
                order = items
            }
            val drag: (PointerInputChange, Offset) -> Unit = { change, amount ->
                change.consume()
                offset += amount.y
                // Past half the next task's height: it takes the dragged one's place.
                val at = order.indexOfFirst { idOf(it) == id }
                if (offset > 0 && at < order.lastIndex) {
                    val h = heights[idOf(order[at + 1])] ?: 0
                    if (offset > h / 2f) {
                        order = order.toMutableList().apply { add(at + 1, removeAt(at)) }
                        offset -= h
                    }
                } else if (offset < 0 && at > 0) {
                    val h = heights[idOf(order[at - 1])] ?: 0
                    if (-offset > h / 2f) {
                        order = order.toMutableList().apply { add(at - 1, removeAt(at)) }
                        offset += h
                    }
                }
            }
            val handle = Modifier.pointerInput(id) { detectDragGestures(start, end, cancel, drag) }
            val moveUp = stringResource(R.string.move_up)
            val moveDown = stringResource(R.string.move_down)
            Box(
                Modifier
                    .onSizeChanged { heights[id] = it.height }
                    .zIndex(if (isDragged) 1f else 0f)
                    .graphicsLayer {
                        translationY = if (isDragged) offset else 0f
                        shadowElevation = if (isDragged) 12f else 0f
                        ambientShadowColor = NG.shadow // the teal's darkest, not black
                        spotShadowColor = NG.shadow
                        shape = RoundedCornerShape(NG.rSmall)
                        clip = isDragged
                    }
                    .background(if (isDragged) NG.panelSolid else Color.Transparent)
                    // Hold anywhere on the task, then drag.
                    .pointerInput(id) { detectDragGesturesAfterLongPress(start, end, cancel, drag) }
                    .semantics {
                        customActions = buildList {
                            if (i > 0) add(CustomAccessibilityAction(moveUp) { moveTo(id, i - 1); true })
                            if (i < order.lastIndex) add(CustomAccessibilityAction(moveDown) { moveTo(id, i + 1); true })
                        }
                    },
            ) { row(t, handle) }
        }
    }
}
