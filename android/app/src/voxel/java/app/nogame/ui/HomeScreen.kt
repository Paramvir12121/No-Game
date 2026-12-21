package app.nogame.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.TimerLengths
import app.nogame.TimerState
import app.nogame.TodayState
import app.nogame.villager.StageView
import kotlin.math.abs

/** Home: the timer with the villager on its edge, then today's numbers, then today's tasks. */
@Composable
fun HomeScreen(repo: Repo) {
    val today by repo.today.collectAsState()
    val timer by repo.timer.collectAsState()
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column {
            StageView(timer, Modifier.padding(horizontal = 2.dp))
            TimerCard(timer, repo)
        }
        TodayTiles(today)
        ScreenTimes(today)
        TasksPanel(timer.taskId, repo)
        Spacer(Modifier.heightIn(min = 8.dp))
    }
}

@Composable
private fun TimerCard(t: TimerState, repo: Repo) {
    val now = rememberNow(t.running)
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
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            if (t.active) Text(stepName(t), style = NG.small.copy(letterSpacing = 1.5.sp), modifier = Modifier.weight(1f))
            else Box(Modifier.weight(1f)) { ModeTabs(flow) { repo.command("set_mode", if (it) 1 else 0) } }
            CycleDots(t)
        }
        if (!t.active) Text(stepName(t), style = NG.small.copy(letterSpacing = 1.5.sp), modifier = Modifier.padding(top = 10.dp))
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(
                clock(shownMs(t, now)),
                style = NG.body,
                maxLines = 1,
                softWrap = false,
                autoSize = TextAutoSize.StepBased(minFontSize = 28.sp, maxFontSize = 56.sp, stepSize = 1.sp),
                modifier = Modifier.weight(1f).height(64.dp),
            )
            if (!t.active) {
                Spacer(Modifier.width(12.dp))
                SolidButton(onClick = { repo.command("start", t.taskId) }, modifier = Modifier.widthIn(min = 118.dp).heightIn(min = 52.dp)) {
                    Text(stringResource(R.string.big_start), style = NG.button.copy(fontSize = 17.sp, letterSpacing = 1.sp), maxLines = 1)
                }
            }
        }
        TaskLine(t, repo)
        if (t.active) {
            val endSession = LocalEndSession.current
            Row(Modifier.fillMaxWidth().padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                SolidButton(onClick = { repo.command(if (t.paused) "resume" else "pause") }, modifier = Modifier.weight(1f)) {
                    Text(stringResource(if (t.paused) R.string.resume else R.string.pause), style = NG.button)
                }
                LineButton(onClick = { endSession("stop") }, modifier = Modifier.weight(1f)) {
                    Text(stringResource(R.string.stop), style = NG.body)
                }
            }
        } else {
            Lengths(t, repo, flow)
        }
    }
}

/** Pomodoro or Flow: two tabs, the chosen one underlined; a swipe does the same. */
@Composable
private fun ModeTabs(flow: Boolean, choose: (Boolean) -> Unit) {
    Row(Modifier.selectableGroup()) {
        for ((label, isFlow) in listOf(stringResource(R.string.mode_pomodoro) to false, stringResource(R.string.mode_flow) to true)) {
            val on = flow == isFlow
            Box(
                Modifier
                    .selectable(selected = on, role = Role.Tab) { if (!on) choose(isFlow) }
                    .heightIn(min = 44.dp)
                    .drawBehind {
                        val h = (if (on) 3.dp else 2.dp).toPx()
                        drawRect(if (on) NG.accent else NG.stroke, Offset(0f, size.height - h), Size(size.width, h))
                    }
                    .padding(horizontal = 12.dp),
                contentAlignment = Alignment.Center,
            ) { Text(label, style = NG.body.copy(fontSize = 13.sp, color = if (on) NG.ink else NG.muted)) }
        }
    }
}

/** What the session is for: a tap chooses another of today's tasks. */
@Composable
private fun TaskLine(t: TimerState, repo: Repo) {
    val tasks = rememberData(repo) { repo.allTasks() }.orEmpty()
    var choosing by remember { mutableStateOf(false) }
    Box(Modifier.padding(top = 8.dp)) {
        Row(
            Modifier.fillMaxWidth().background(Skin.paper.row).border(2.dp, NG.stroke)
                .clickable(onClickLabel = stringResource(R.string.choose_task), role = Role.DropdownList) { choosing = true }
                .heightIn(min = 48.dp).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(stringResource(R.string.task_label), style = NG.small)
            Spacer(Modifier.width(10.dp))
            Text(
                if (t.taskId == 0L) stringResource(R.string.no_task) else t.taskTitle,
                style = NG.body.copy(color = if (t.taskId == 0L) NG.muted else NG.ink),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            StepsDone(tasks.firstOrNull { it.item.id == t.taskId }?.subtasks.orEmpty())
            Icon(painterResource(R.drawable.ic_expand), null, tint = NG.muted, modifier = Modifier.padding(start = 6.dp).size(18.dp))
        }
        DropdownMenu(choosing, { choosing = false }, containerColor = NG.panelSolid, border = BorderStroke(2.dp, Skin.paper.edge)) {
            val pick = { id: Long ->
                choosing = false
                repo.command("set_task", id)
            }
            DropdownMenuItem({ Text(stringResource(R.string.no_task), style = NG.body.copy(color = NG.muted)) }, { pick(0) })
            for (task in tasks.filter { !it.item.done }) {
                DropdownMenuItem(
                    { Text(task.item.title, style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                    { pick(task.item.id) },
                )
            }
        }
    }
}

/** The lengths in two chips; a tap brings up the arrows that change them. */
@Composable
private fun Lengths(t: TimerState, repo: Repo, flow: Boolean) {
    var changing by rememberSaveable { mutableStateOf(false) }
    if (changing) {
        LengthSteppers(repo, flow, Modifier.padding(top = 10.dp))
        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.CenterEnd) {
            TextButton(onClick = { changing = false }, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(stringResource(R.string.lengths_done), style = NG.body.copy(color = NG.accentInk))
            }
        }
        return
    }
    val synced by repo.synced.collectAsState()
    // Read again once the timer changes too: a new length moves it.
    val v = rememberLoaded<TimerLengths?>(null, synced, t.readAt) { repo.lengths() }?.values ?: return
    fun of(cmd: String) = v[cmd] ?: 0
    val chips = if (flow) {
        listOf(
            stringResource(R.string.chip_flow_long, of("set_flow_long_break_min")),
            stringResource(R.string.chip_flow_after, of("set_flow_long_after_min")),
        )
    } else {
        listOf(
            stringResource(R.string.chip_lengths, of("set_focus_min"), of("set_short_break_min"), of("set_long_break_min")),
            stringResource(R.string.chip_long_every, of("set_long_break_every")),
        )
    }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp)
            .clickable(onClickLabel = stringResource(R.string.change_lengths), role = Role.Button) { changing = true }
            .semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for (c in chips) {
            Text(
                c, style = NG.small.copy(color = NG.ink), maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false).background(Skin.paper.row).border(2.dp, NG.stroke).padding(horizontal = 8.dp, vertical = 5.dp),
            )
        }
    }
}

/** Today in four tiles; the first fills up as the goal is reached. */
@Composable
private fun TodayTiles(t: TodayState) {
    val frac = if (t.goalSec > 0) (t.focusSec.toFloat() / t.goalSec).coerceIn(0f, 1f) else 0f
    Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Number(hm(t.focusSec), if (t.goalSec > 0) stringResource(R.string.home_goal_of, hm(t.goalSec)) else stringResource(R.string.home_focus), frac)
        Number("${t.pomodoros}", stringResource(R.string.home_pomodoros))
        Number("${t.streak}", stringResource(R.string.home_streak))
        Number("${t.tasksDone}/${t.tasksTotal}", stringResource(R.string.home_due_done))
    }
}

@Composable
private fun RowScope.Number(value: String, label: String, fill: Float = 0f) {
    Column(
        Modifier.weight(1f).fillMaxHeight().panel()
            .drawBehind {
                val line = 2.dp.toPx()
                val h = (size.height - 2 * line) * fill
                drawRect(NG.breakFill.copy(alpha = 0.3f), Offset(line, size.height - line - h), Size(size.width - 2 * line, h))
            }
            .padding(horizontal = 4.dp, vertical = 8.dp).semantics(mergeDescendants = true) {},
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(
            value, style = NG.body, maxLines = 1, softWrap = false, textAlign = TextAlign.Center,
            autoSize = TextAutoSize.StepBased(minFontSize = 11.sp, maxFontSize = 19.sp, stepSize = 0.5.sp),
            modifier = Modifier.fillMaxWidth().height(26.dp),
        )
        Text(label, style = NG.caption, maxLines = 2, overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center)
    }
}

/** Time on the phone, and at the computer. */
@Composable
private fun ScreenTimes(t: TodayState) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
        ScreenTime(R.drawable.ic_phone, stringResource(R.string.home_phone), t.phoneSec)
        if (t.desktopSec > 0) ScreenTime(R.drawable.ic_computer, stringResource(R.string.home_computer), t.desktopSec)
    }
}

@Composable
private fun ScreenTime(icon: Int, label: String, sec: Int) {
    Row(Modifier.semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
        Icon(painterResource(icon), null, tint = NG.muted, modifier = Modifier.size(22.dp).padding(2.dp))
        Text(label, style = NG.small, modifier = Modifier.padding(start = 6.dp, end = 6.dp))
        Text(hm(sec), style = NG.small.copy(color = NG.ink))
    }
}
