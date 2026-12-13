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
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.mutableStateListOf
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
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.FullTask
import kotlinx.coroutines.launch
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.material3.TabRowDefaults
import androidx.compose.material3.Tab
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.pager.HorizontalPager
import app.nogame.R
import app.nogame.Repo

/**
 * Tasks: the daily tasks (habits, back each day they're set for) and the
 * to-dos (once, maybe by a date), each on its own tab: tap the tab, or
 * swipe across. On the page itself, no cards; what was done today folds
 * away under the to-dos. One button adds either; a task is held and
 * dragged to put it elsewhere.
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
    // The tasks whose sub-task field is open: the Add button hides while
    // there's one, so it doesn't cover the field.
    val fields = remember { mutableStateListOf<Long>() }

    val daily = tasks.filter { it.item.daily }
    // In the order kept (the desktop's, and as dragged here).
    val todos = tasks.filter { !it.item.daily && !it.item.done }
    val doneToday = tasks.filter { !it.item.daily && it.item.done }
    val dailyDone = daily.count { it.item.done }

    val pager = rememberPagerState { 2 }
    val scope = rememberCoroutineScope()
    Box(Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize()) {
            // Daily and To-dos side by side: a tab each, or a swipe across.
            PrimaryTabRow(
                selectedTabIndex = pager.currentPage,
                containerColor = Color.Transparent,
                contentColor = NG.ink,
                indicator = { TabRowDefaults.PrimaryIndicator(Modifier.tabIndicatorOffset(pager.currentPage), color = NG.accentInk, width = 56.dp) },
                divider = { Box(Modifier.fillMaxWidth().height(1.dp).background(NG.stroke)) },
            ) {
                val titles = listOf(
                    stringResource(R.string.tasks_daily) + if (daily.isEmpty()) "" else "  $dailyDone/${daily.size}",
                    stringResource(R.string.tasks_todos) + if (todos.isEmpty()) "" else "  ${todos.size}",
                )
                titles.forEachIndexed { i, title ->
                    Tab(
                        selected = pager.currentPage == i,
                        onClick = { scope.launch { pager.animateScrollToPage(i) } },
                        modifier = Modifier.heightIn(min = 48.dp),
                        text = {
                            Text(
                                title,
                                style = NG.body.copy(fontWeight = FontWeight.SemiBold, color = if (pager.currentPage == i) NG.ink else NG.muted),
                            )
                        },
                    )
                }
            }
            HorizontalPager(pager, Modifier.fillMaxWidth().weight(1f), verticalAlignment = Alignment.Top) { page ->
                SyncOnPull(repo) {
                    Column(
                        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
                    ) {
                        if (page == 0) {
                            if (daily.isNotEmpty()) {
                                Text(stringResource(R.string.tasks_daily_done, dailyDone, daily.size), style = NG.small, modifier = Modifier.padding(bottom = 6.dp))
                                Progress(dailyDone.toFloat() / daily.size)
                                Reorderable(daily, { it.item.id }, repo) { t, handle -> TaskRow(t, repo, active, handle, open, fields) }
                            } else if (loaded != null) {
                                EmptyHint(stringResource(R.string.tasks_daily_empty), stringResource(R.string.tasks_daily_hint))
                            }
                        } else {
                            if (todos.isEmpty() && loaded != null) {
                                EmptyHint(
                                    if (doneToday.isEmpty()) stringResource(R.string.tasks_nothing) else stringResource(R.string.tasks_all_done),
                                    stringResource(R.string.tasks_todos_hint),
                                )
                            }
                            Reorderable(todos, { it.item.id }, repo) { t, handle -> TaskRow(t, repo, active, handle, open, fields) }
                            if (doneToday.isNotEmpty()) {
                                DoneToggle(doneToday.size, showDone) { showDone = !showDone }
                                AnimatedVisibility(showDone) {
                                    Column { for (t in doneToday) TaskRow(t, repo, active, null, open, fields) }
                                }
                            }
                        }
                        FabRoom()
                    }
                }
            }
        }
        AnimatedVisibility(fields.isEmpty(), Modifier.align(Alignment.BottomEnd), enter = fadeIn(), exit = fadeOut()) {
            ExtendedFloatingActionButton(
                onClick = { adding = true },
                icon = { Icon(painterResource(R.drawable.ic_add), null) },
                text = { Text(stringResource(R.string.tasks_add), style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                containerColor = NG.accent,
                contentColor = NG.ink,
                modifier = Modifier.padding(16.dp),
            )
        }
    }
    if (adding) AddTaskSheet(repo) { adding = false }
    if (editing != 0L) EditTaskSheet(repo, editing) { editing = 0L }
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
 * under it when it's due, its priority and its sub-tasks; on the right,
 * the arrow that shows its sub-tasks, the small + that adds one, and the
 * button that makes it the task being worked on. A tap opens it to edit.
 * Home shows the same rows, with their sub-tasks open (openAtFirst).
 * fields: the tasks whose add field is open (the Tasks tab hides its Add
 * button while there's one).
 */
@Composable
internal fun TaskRow(
    t: FullTask,
    repo: Repo,
    active: Long,
    handle: Modifier?,
    onOpen: (Long) -> Unit,
    fields: MutableList<Long>,
    openAtFirst: Boolean = false,
) {
    val it = t.item
    var open by rememberSaveable(it.id) { mutableStateOf(openAtFirst) }
    var adding by rememberSaveable(it.id) { mutableStateOf(false) }
    if (adding) {
        val id = it.id
        DisposableEffect(id) {
            fields.add(id)
            onDispose { fields.remove(id) }
        }
    }
    var newStep by rememberSaveable(it.id) { mutableStateOf("") }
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
                IconButton(onClick = {
                    adding = !adding
                    if (adding) open = true
                }) {
                    Icon(painterResource(R.drawable.ic_add), stringResource(R.string.add_step), tint = if (adding) NG.accentInk else NG.muted, modifier = Modifier.size(20.dp))
                }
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
        AnimatedVisibility((open && steps.isNotEmpty()) || adding) {
            // The steps on one faint band, so they read as one group with
            // their task (uniform connectedness).
            Column(
                Modifier.padding(start = 40.dp, bottom = 4.dp)
                    .background(NG.tile, RoundedCornerShape(NG.rSmall))
                    .padding(end = 4.dp),
            ) {
                for (s in steps) {
                    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(
                            checked = s.done,
                            onCheckedChange = { done -> repo.setSubtaskDone(s.id, done, it.id, it.title) },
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
                if (adding) {
                    // Done adds it and keeps the field for the next; Done on
                    // an empty field closes it.
                    val focus = remember { FocusRequester() }
                    LaunchedEffect(Unit) { focus.requestFocus() }
                    OutlinedTextField(
                        value = newStep,
                        onValueChange = { v -> newStep = v },
                        placeholder = { Text(stringResource(R.string.new_subtask), style = NG.small) },
                        singleLine = true,
                        textStyle = NG.body,
                        shape = RoundedCornerShape(NG.rControl),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done, capitalization = KeyboardCapitalization.Sentences),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = NG.accent,
                            unfocusedBorderColor = NG.stroke,
                            cursorColor = NG.accent,
                        ),
                        keyboardActions = KeyboardActions(onDone = {
                            if (newStep.isBlank()) {
                                adding = false
                            } else {
                                repo.addSubtask(it.id, newStep)
                                newStep = ""
                                open = true
                            }
                        }),
                        modifier = Modifier.fillMaxWidth().padding(end = 8.dp, bottom = 8.dp).focusRequester(focus),
                    )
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
                TextButton(onClick = close, modifier = Modifier.heightIn(min = 48.dp)) { Text(stringResource(R.string.cancel), style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                Spacer(Modifier.width(8.dp))
                Button(
                    onClick = { add() },
                    enabled = text.isNotBlank(),
                    shape = RoundedCornerShape(NG.rControl),
                    colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                    modifier = Modifier.heightIn(min = 48.dp),
                ) { Text(stringResource(R.string.add), style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, overflow = TextOverflow.Ellipsis) }
            }
        }
    }
}
