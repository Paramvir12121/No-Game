package app.nogame.ui

import androidx.compose.ui.res.stringResource
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.key
import androidx.compose.material3.IconButton
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.zIndex
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.FullTask
import app.nogame.R
import app.nogame.Repo

/**
 * Tasks: the daily tasks (habits, back each day they're set for) and the
 * to-dos (once, maybe by a date), each in its section; what was done
 * today folded away under them. One button adds either.
 */
@Composable
fun TasksScreen(repo: Repo) {
    val loaded = rememberData(repo) { repo.allTasks() }
    val tasks = loaded ?: emptyList()
    val timer by repo.timer.collectAsState()
    val active = timer.taskId
    var adding by rememberSaveable { mutableStateOf(false) }
    var editing by rememberSaveable { mutableLongStateOf(0L) }
    val open: (Long) -> Unit = { editing = it }
    var showDone by rememberSaveable { mutableStateOf(false) }

    val daily = tasks.filter { it.item.daily }
    // In the order kept (the desktop's, and as dragged here).
    val todos = tasks.filter { !it.item.daily && !it.item.done }
    val doneToday = tasks.filter { !it.item.daily && it.item.done }
    val dailyDone = daily.count { it.item.done }

    Box(Modifier.fillMaxSize()) {
        SyncOnPull(repo) {
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Panel(Modifier.fillMaxWidth()) {
                    SectionTitle(stringResource(R.string.tasks_daily), summary = if (daily.isEmpty()) "" else stringResource(R.string.tasks_daily_done, dailyDone, daily.size))
                    if (daily.isNotEmpty()) {
                        Progress(dailyDone.toFloat() / daily.size)
                        Reorderable(daily, repo) { t, handle -> TaskRow(t, repo, active, handle, open) }
                    } else if (loaded != null) {
                        EmptyHint(stringResource(R.string.tasks_daily_empty), stringResource(R.string.tasks_daily_hint))
                    }
                }
                Panel(Modifier.fillMaxWidth()) {
                    SectionTitle(stringResource(R.string.tasks_todos), summary = if (todos.isEmpty()) "" else stringResource(R.string.tasks_open, todos.size))
                    if (todos.isEmpty() && loaded != null) {
                        EmptyHint(
                            if (doneToday.isEmpty()) stringResource(R.string.tasks_nothing) else stringResource(R.string.tasks_all_done),
                            stringResource(R.string.tasks_todos_hint),
                        )
                    }
                    Reorderable(todos, repo) { t, handle -> TaskRow(t, repo, active, handle, open) }
                    if (doneToday.isNotEmpty()) {
                        DoneToggle(doneToday.size, showDone) { showDone = !showDone }
                        AnimatedVisibility(showDone) {
                            Column { for (t in doneToday) TaskRow(t, repo, active, null, open) }
                        }
                    }
                }
                FabRoom()
            }
        }
        ExtendedFloatingActionButton(
            onClick = { adding = true },
            icon = { Icon(painterResource(R.drawable.ic_add), null) },
            text = { Text(stringResource(R.string.tasks_add), style = NG.body.copy(fontWeight = FontWeight.SemiBold)) },
            containerColor = NG.accent,
            contentColor = NG.ink,
            modifier = Modifier.align(Alignment.BottomEnd).padding(16.dp),
        )
    }
    if (adding) AddTaskSheet(repo) { adding = false }
    if (editing != 0L) EditTaskSheet(repo, editing) { editing = 0L }
}

/**
 * A section's tasks, in the order kept, each with a handle to drag it to
 * another place (TalkBack: Move up, Move down). The new order is kept
 * when the drag ends.
 */
@Composable
private fun Reorderable(items: List<FullTask>, repo: Repo, row: @Composable (FullTask, Modifier) -> Unit) {
    var order by remember(items) { mutableStateOf(items) }
    var dragged by remember { mutableStateOf<Long?>(null) }
    var offset by remember { mutableFloatStateOf(0f) }
    val heights = remember { mutableStateMapOf<Long, Int>() }
    val haptics = LocalHapticFeedback.current
    val shown = items.map { it.item.id }
    fun moveTo(id: Long, to: Int) {
        if (to != shown.indexOf(id)) repo.moveTask(shown, id, to)
    }
    Column {
        for ((i, t) in order.withIndex()) key(t.item.id) {
            // Keyed by the task: its row (and the drag going on in it)
            // moves with it as the order changes, rather than being made
            // anew, which would end the drag.
            val id = t.item.id
            val isDragged = id == dragged
            val handle = Modifier.pointerInput(id) {
                detectDragGestures(
                    onDragStart = {
                        dragged = id
                        offset = 0f
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    },
                    onDragEnd = {
                        moveTo(id, order.indexOfFirst { it.item.id == id })
                        dragged = null
                        offset = 0f
                    },
                    onDragCancel = {
                        dragged = null
                        offset = 0f
                        order = items
                    },
                ) { change, amount ->
                    change.consume()
                    offset += amount.y
                    // Past half the next task's height: it takes the dragged one's place.
                    val at = order.indexOfFirst { it.item.id == id }
                    if (offset > 0 && at < order.lastIndex) {
                        val h = heights[order[at + 1].item.id] ?: 0
                        if (offset > h / 2f) {
                            order = order.toMutableList().apply { add(at + 1, removeAt(at)) }
                            offset -= h
                        }
                    } else if (offset < 0 && at > 0) {
                        val h = heights[order[at - 1].item.id] ?: 0
                        if (-offset > h / 2f) {
                            order = order.toMutableList().apply { add(at - 1, removeAt(at)) }
                            offset += h
                        }
                    }
                }
            }
            val moveUp = stringResource(R.string.move_up)
            val moveDown = stringResource(R.string.move_down)
            Box(
                Modifier
                    .onSizeChanged { heights[id] = it.height }
                    .zIndex(if (isDragged) 1f else 0f)
                    .graphicsLayer {
                        translationY = if (isDragged) offset else 0f
                        shadowElevation = if (isDragged) 12f else 0f
                        shape = RoundedCornerShape(NG.rSmall)
                        clip = isDragged
                    }
                    .background(if (isDragged) NG.panelSolid else Color.Transparent)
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

/** A slim bar: how much of a section is done. */
@Composable
private fun Progress(frac: Float) {
    Box(Modifier.fillMaxWidth().padding(bottom = 4.dp).height(4.dp).background(NG.stroke, RoundedCornerShape(2.dp))) {
        Box(Modifier.fillMaxWidth(frac.coerceIn(0f, 1f)).height(4.dp).background(NG.breakFill, RoundedCornerShape(2.dp)))
    }
}

@Composable
private fun DoneToggle(n: Int, open: Boolean, toggle: () -> Unit) {
    val turn by animateFloatAsState(if (open) 180f else 0f, label = "chevron")
    val shown = stringResource(R.string.shown)
    val hidden = stringResource(R.string.hidden)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClick = toggle)
            .semantics { stateDescription = if (open) shown else hidden },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(stringResource(R.string.done_today, n), style = NG.small.copy(color = NG.ink), modifier = Modifier.weight(1f))
        Icon(painterResource(R.drawable.ic_expand), null, tint = NG.muted, modifier = Modifier.size(20.dp).rotate(turn))
    }
}

/**
 * A task: its drag handle (none: it can't be moved), tick box, title, and
 * under it when it's due, its priority and its steps; on the right, the
 * button that makes it the task being worked on. A tap opens its steps.
 */
@Composable
private fun TaskRow(t: FullTask, repo: Repo, active: Long, handle: Modifier?, onOpen: (Long) -> Unit) {
    val it = t.item
    var open by rememberSaveable(it.id) { mutableStateOf(false) }
    val steps = t.subtasks
    val working = it.id == active
    Column(Modifier.fillMaxWidth()) {
        Row(
            // A tap opens the task to edit; the arrow shows its steps.
            Modifier.fillMaxWidth().heightIn(min = 56.dp)
                .clickable(onClickLabel = stringResource(R.string.edit)) { onOpen(it.id) },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (handle != null) {
                Box(handle.size(width = 28.dp, height = 48.dp), contentAlignment = Alignment.Center) {
                    Icon(painterResource(R.drawable.ic_drag), stringResource(R.string.drag), tint = NG.muted, modifier = Modifier.size(20.dp))
                }
            }
            Checkbox(
                checked = it.done,
                onCheckedChange = { done -> repo.setTaskDone(it.id, done, it.title) },
                colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted, checkmarkColor = NG.ink),
                modifier = Modifier.semantics { contentDescription = it.title },
            )
            Column(Modifier.weight(1f).padding(vertical = 6.dp)) {
                Text(
                    it.title,
                    style = NG.body.copy(
                        color = if (it.done) NG.muted else NG.ink,
                        textDecoration = if (it.done) TextDecoration.LineThrough else null,
                    ),
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                val wWorking = stringResource(R.string.working_on)
                val wDue = stringResource(R.string.due, it.due)
                val wHigh = stringResource(R.string.high_priority)
                val wMedium = stringResource(R.string.medium_priority)
                val wSteps = stringResource(R.string.steps_done, steps.count { s -> s.done }, steps.size)
                val meta = buildList {
                    if (working) add(wWorking)
                    if (it.due.isNotEmpty()) add(if (it.late) it.due else wDue)
                    when (t.priority) {
                        3 -> add(wHigh)
                        2 -> add(wMedium)
                    }
                    if (steps.isNotEmpty()) add(wSteps)
                }
                if (meta.isNotEmpty() && !it.done) {
                    Text(
                        meta.joinToString(" · "),
                        style = NG.caption.copy(color = if (it.late) NG.emberInk else if (working) NG.focusInk else NG.muted),
                        modifier = Modifier.padding(top = 2.dp),
                    )
                }
            }
            if (steps.isNotEmpty()) {
                val turn by animateFloatAsState(if (open) 180f else 0f, label = "chevron")
                IconButton(onClick = { open = !open }) {
                    Icon(
                        painterResource(R.drawable.ic_expand),
                        if (open) stringResource(R.string.hide_steps) else stringResource(R.string.show_steps),
                        tint = NG.muted,
                        modifier = Modifier.size(20.dp).rotate(turn),
                    )
                }
            }
            if (!it.done) {
                IconButton(onClick = { repo.workOn(if (working) 0 else it.id, it.title) }) {
                    Icon(
                        painterResource(R.drawable.ic_target),
                        if (working) stringResource(R.string.working_on_stop, it.title) else stringResource(R.string.work_on, it.title),
                        tint = if (working) NG.focusInk else NG.muted,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
        }
        AnimatedVisibility(open && steps.isNotEmpty()) {
            Column(Modifier.padding(start = 40.dp)) {
                for (s in steps) {
                    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(
                            checked = s.done,
                            onCheckedChange = { done -> repo.setSubtaskDone(s.id, done); repo.refreshTasks() },
                            colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted, checkmarkColor = NG.ink),
                            modifier = Modifier.semantics { contentDescription = s.title },
                        )
                        Text(
                            s.title,
                            style = NG.small.copy(
                                color = if (s.done) NG.muted else NG.ink,
                                textDecoration = if (s.done) TextDecoration.LineThrough else null,
                            ),
                        )
                    }
                }
            }
        }
    }
}

/**
 * Adding a task: daily or to-do, then its name. Dates and priority can
 * go in the name, as on the desktop ("Essay friday !3").
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AddTaskSheet(repo: Repo, close: () -> Unit) {
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var daily by rememberSaveable { mutableStateOf(false) }
    var text by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    val dailyAdded = stringResource(R.string.daily_added)
    val todoAdded = stringResource(R.string.todo_added)
    val add = {
        val name = text.trim()
        if (name.isNotEmpty()) {
            if (daily) repo.addDailyTask(name) else repo.addTask(name)
            repo.notify(if (daily) dailyAdded else todoAdded)
            close()
        }
    }
    ModalBottomSheet(onDismissRequest = close, sheetState = sheet, containerColor = NG.ground) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp).padding(bottom = 20.dp).navigationBarsPadding().imePadding()) {
            Text(stringResource(R.string.new_task), style = NG.heading.copy(fontSize = 18.sp))
            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(top = 16.dp)) {
                listOf(stringResource(R.string.kind_todo) to false, stringResource(R.string.kind_daily) to true).forEachIndexed { i, (label, isDaily) ->
                    SegmentedButton(
                        selected = daily == isDaily,
                        onClick = { daily = isDaily },
                        shape = SegmentedButtonDefaults.itemShape(i, 2),
                        colors = SegmentedButtonDefaults.colors(activeContainerColor = NG.accent, activeContentColor = NG.ink),
                    ) { Text(label, style = NG.small.copy(color = NG.ink)) }
                }
            }
            OutlinedTextField(
                shape = RoundedCornerShape(NG.rControl),
                value = text,
                onValueChange = { text = it },
                label = { Text(if (daily) stringResource(R.string.daily_task) else stringResource(R.string.kind_todo)) },
                supportingText = {
                    Text(
                        if (daily) stringResource(R.string.daily_hint)
                        else stringResource(R.string.todo_hint),
                        style = NG.caption,
                    )
                },
                singleLine = true,
                textStyle = NG.body,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { add() }),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = NG.accent,
                    unfocusedBorderColor = NG.stroke,
                    cursorColor = NG.accent,
                    focusedLabelColor = NG.ink,
                    unfocusedLabelColor = NG.muted,
                ),
                modifier = Modifier.fillMaxWidth().padding(top = 12.dp).focusRequester(focus),
            )
            Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.End) {
                TextButton(onClick = close, modifier = Modifier.heightIn(min = 48.dp)) { Text(stringResource(R.string.cancel), style = NG.body) }
                Spacer(Modifier.width(8.dp))
                Button(
                    onClick = { add() },
                    enabled = text.isNotBlank(),
                    shape = RoundedCornerShape(NG.rControl),
                    colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                    modifier = Modifier.heightIn(min = 48.dp),
                ) { Text(stringResource(R.string.add), style = NG.body.copy(fontWeight = FontWeight.SemiBold)) }
            }
        }
    }
}
