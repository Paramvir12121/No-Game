package app.nogame.ui

import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.clickable
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.material3.IconButton
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.selection.selectable
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import kotlin.math.abs
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.TaskItem
import app.nogame.TimerState
import app.nogame.TodayState

/** Home: today's numbers, then the timer, then today's tasks. */
@Composable
fun HomeScreen(repo: Repo) {
    val today by repo.today.collectAsState()
    val timer by repo.timer.collectAsState()
    val tasks by repo.tasks.collectAsState()
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        TodayPanel(today)
        TimerPanel(timer, repo)
        TasksPanel(tasks, timer.taskId, repo)
        Spacer(Modifier.heightIn(min = 8.dp))
    }
}

@Composable
private fun TodayPanel(t: TodayState) {
    Panel(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}) {
        Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            // Focus against the goal, with a bar that fills as it's reached.
            val frac = if (t.goalSec > 0) (t.focusSec.toFloat() / t.goalSec).coerceIn(0f, 1f) else 0f
            Tile(Modifier.weight(1.25f).fillMaxHeight()) {
                Stat(hm(t.focusSec), NG.ink)
                Label(if (t.goalSec > 0) stringResource(R.string.home_goal_of, hm(t.goalSec)) else stringResource(R.string.home_focus))
                Spacer(Modifier.weight(1f).heightIn(min = 6.dp))
                Box(Modifier.fillMaxWidth().height(4.dp).background(NG.stroke, RoundedCornerShape(2.dp))) {
                    Box(Modifier.fillMaxWidth(frac).height(4.dp).background(NG.focus, RoundedCornerShape(2.dp)))
                }
            }
            Tile(Modifier.weight(1f).fillMaxHeight()) { Stat("${t.pomodoros}", NG.focusInk); Label(stringResource(R.string.home_pomodoros)) }
            Tile(Modifier.weight(1f).fillMaxHeight()) { Stat("${t.streak}", NG.focusInk); Label(stringResource(R.string.home_streak)) }
            Tile(Modifier.weight(1f).fillMaxHeight()) { Stat("${t.tasksDone}/${t.tasksTotal}", NG.breakInk); Label(stringResource(R.string.home_due_done)) }
        }
        Column(Modifier.padding(top = 12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            ScreenTime(R.drawable.ic_phone, stringResource(R.string.home_phone), t.phoneSec)
            if (t.desktopSec > 0) ScreenTime(R.drawable.ic_computer, stringResource(R.string.home_computer), t.desktopSec)
            if (t.topApp.isNotEmpty()) {
                Text(
                    stringResource(R.string.home_most_used, t.topApp, hm(t.topAppSec)),
                    style = NG.caption,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/** A tile's label, under its number: up to two lines (the tiles keep one height). */
@Composable
private fun Label(text: String) {
    Text(text, style = NG.caption, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 2.dp))
}

/** "[phone] Phone ............ 12h 05m" */
@Composable
private fun ScreenTime(icon: Int, label: String, sec: Int) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Icon(painterResource(icon), null, tint = NG.muted, modifier = Modifier.size(16.dp))
        Spacer(Modifier.width(8.dp))
        Text(label, style = NG.small, modifier = Modifier.weight(1f))
        Text(hm(sec), style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.SemiBold, fontSize = 13.sp))
    }
}

/** Pomodoro or Flow: two tabs, the chosen one filled; a swipe does the same. */
@Composable
private fun ModeSwitch(flow: Boolean, choose: (Boolean) -> Unit) {
    Row(
        Modifier.background(NG.tile, RoundedCornerShape(NG.rControl)).padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        for ((label, isFlow) in listOf(stringResource(R.string.mode_pomodoro) to false, stringResource(R.string.mode_flow) to true)) {
            val on = flow == isFlow
            Box(
                Modifier
                    .background(if (on) NG.accent else Color.Transparent, RoundedCornerShape(NG.rSmall))
                    .selectable(selected = on, role = Role.Tab) { if (!on) choose(isFlow) }
                    .heightIn(min = 36.dp)
                    .padding(horizontal = 16.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(label, style = NG.small.copy(color = if (on) NG.ink else NG.muted, fontWeight = FontWeight.SemiBold))
            }
        }
    }
    Spacer(Modifier.height(6.dp))
}

@Composable
private fun Stat(text: String, color: Color) {
    Text(text, style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 18.sp, color = color), maxLines = 1)
}

@Composable
private fun TimerPanel(t: TimerState, repo: Repo) {
    // While a phase runs, its time moves on by the phone's clock.
    val now = rememberNow(t.running)
    val breakPhase = t.phase == "short_break" || t.phase == "long_break"
    val edge = when {
        !t.active -> NG.stroke
        t.paused -> NG.muted
        breakPhase -> NG.breakInk
        else -> NG.focusInk
    }
    val flow = t.mode == "flow"
    // Idle, a swipe either way switches the timer: Pomodoro or Flow.
    val swipe = with(LocalDensity.current) { 56.dp.toPx() }
    Panel(
        Modifier.fillMaxWidth().pointerInput(t.active, flow) {
            if (t.active) return@pointerInput
            var dx = 0f
            detectHorizontalDragGestures(
                onDragStart = { dx = 0f },
                onDragEnd = { if (abs(dx) > swipe) repo.command("set_mode", if (flow) 0 else 1) },
            ) { _, d -> dx += d }
        },
    ) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            if (!t.active) ModeSwitch(flow) { repo.command("set_mode", if (it) 1 else 0) }
            val step = when (t.phase) {
                "focus" -> if (t.mode == "flow") stringResource(R.string.big_focus) else stringResource(R.string.big_focus_of, minOf(t.cycle + 1, t.longEvery), t.longEvery)
                "short_break" -> stringResource(R.string.big_short_break)
                "long_break" -> stringResource(R.string.big_long_break)
                else -> if (t.mode == "flow") stringResource(R.string.big_flow) else stringResource(R.string.big_pomodoro)
            }
            if (t.active) {
                Text(
                    if (t.paused) stringResource(R.string.big_paused, step) else step,
                    style = NG.heading.copy(fontSize = 13.sp, letterSpacing = 2.sp, color = edge),
                )
            }
            val time = when {
                !t.active -> clock(t.nextMs)
                t.mode == "flow" && t.phase == "focus" -> clock(t.elapsedAt(now))
                else -> clock(t.remainingAt(now))
            }
            Text(time, style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 64.sp))
            if (t.taskTitle.isNotEmpty()) Text(t.taskTitle, style = NG.small)
            if (!t.active) {
                val next = when {
                    t.next == "long_break" -> stringResource(R.string.next_long_break)
                    t.next != "focus" -> stringResource(R.string.next_short_break)
                    flow -> stringResource(R.string.next_flow)
                    else -> stringResource(R.string.next_session, minOf(t.cycle + 1, t.longEvery), t.longEvery)
                }
                Text(stringResource(R.string.next, next), style = NG.small.copy(color = NG.ink, fontWeight = FontWeight.SemiBold), textAlign = TextAlign.Center)
                Text(stringResource(R.string.home_swipe), style = NG.caption, textAlign = TextAlign.Center, modifier = Modifier.padding(top = 2.dp))
                // The lengths, as on the desktop's Home: arrows, or a swipe up or down.
                LengthSteppers(repo, flow, Modifier.padding(top = 12.dp))
            }
            Spacer(Modifier.heightIn(min = 8.dp))
            if (!t.active) {
                Button(
                    onClick = { repo.command("start") },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                    shape = RoundedCornerShape(NG.rControl),
                    colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                ) {
                    Icon(painterResource(R.drawable.ic_play), null, modifier = Modifier.size(14.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.start_session), style = NG.body.copy(fontWeight = FontWeight.SemiBold, letterSpacing = 0.6.sp))
                }
            } else {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        onClick = { repo.command(if (t.paused) "resume" else "pause") },
                        modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                        shape = RoundedCornerShape(NG.rControl),
                        colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                    ) {
                        Icon(painterResource(if (t.paused) R.drawable.ic_play else R.drawable.ic_pause), null, modifier = Modifier.size(14.dp))
                        Spacer(Modifier.width(8.dp))
                        Text(if (t.paused) stringResource(R.string.big_resume) else stringResource(R.string.big_pause), style = NG.body.copy(fontWeight = FontWeight.SemiBold))
                    }
                    OutlinedButton(
                        onClick = { repo.command("stop") },
                        modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                        shape = RoundedCornerShape(NG.rControl),
                    ) {
                        Icon(painterResource(R.drawable.ic_stop), null, tint = NG.ink, modifier = Modifier.size(14.dp))
                        Spacer(Modifier.width(8.dp))
                        Text(stringResource(R.string.big_stop), style = NG.body.copy(fontWeight = FontWeight.SemiBold))
                    }
                }
            }
        }
    }
}

@Composable
private fun TasksPanel(tasks: List<TaskItem>, activeTask: Long, repo: Repo) {
    var text by remember { mutableStateOf("") }
    var editing by rememberSaveable { mutableLongStateOf(0L) }
    if (editing != 0L) EditTaskSheet(repo, editing) { editing = 0L }
    Panel(Modifier.fillMaxWidth()) {
        Heading(stringResource(R.string.tasks), Modifier.padding(bottom = 4.dp))
        if (tasks.isEmpty()) EmptyHint(stringResource(R.string.home_empty), stringResource(R.string.home_empty_hint))
        for (t in tasks) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClickLabel = stringResource(R.string.edit)) { editing = t.id },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Checkbox(
                    checked = t.done,
                    onCheckedChange = { repo.setTaskDone(t.id, it, t.title) },
                    colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted),
                )
                Text(
                    t.title,
                    style = NG.body.copy(
                        color = if (t.done) NG.muted else NG.ink,
                        textDecoration = if (t.done) TextDecoration.LineThrough else null,
                    ),
                    modifier = Modifier.weight(1f),
                )
                when {
                    t.due.isNotEmpty() -> Text(t.due, style = NG.caption.copy(color = if (t.late) NG.emberInk else NG.muted))
                    t.daily -> Text(stringResource(R.string.daily), style = NG.caption)
                }
                if (!t.done) {
                    val working = t.id == activeTask
                    IconButton(onClick = { repo.workOn(if (working) 0 else t.id, t.title) }) {
                        Icon(
                            painterResource(R.drawable.ic_target),
                            if (working) stringResource(R.string.working_on_stop, t.title) else stringResource(R.string.work_on, t.title),
                            tint = if (working) NG.focusInk else NG.muted,
                            modifier = Modifier.size(22.dp),
                        )
                    }
                } else {
                    Spacer(Modifier.width(48.dp))
                }
            }
        }
        OutlinedTextField(
            shape = RoundedCornerShape(NG.rControl),
            value = text,
            onValueChange = { text = it },
            placeholder = { Text(stringResource(R.string.add_task), style = NG.small) },
            singleLine = true,
            textStyle = NG.body,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = {
                if (text.isNotBlank()) {
                    repo.addTask(text.trim())
                    text = ""
                }
            }),
            colors = OutlinedTextFieldDefaults.colors(focusedBorderColor = NG.accent, unfocusedBorderColor = NG.stroke, cursorColor = NG.accent),
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
        )
    }
}
