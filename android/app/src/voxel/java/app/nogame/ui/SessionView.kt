package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.Subtask
import app.nogame.TimerState
import app.nogame.villager.StageView
import kotlinx.coroutines.delay

/** The timer screen's middle: one card, the villager at work on its top edge, and the pickups under it. */
@Composable
fun ColumnScope.SessionView(t: TimerState, repo: Repo, now: Long, pickups: Int) {
    val onBreak = t.phase != "focus"
    val colour = when {
        t.paused -> NG.muted
        onBreak -> NG.breakFill
        else -> NG.accent
    }
    // On its side a phone has no room over the card.
    if (LocalConfiguration.current.screenHeightDp >= 480) StageView(t, Modifier.padding(horizontal = 2.dp))
    Column(
        Modifier.fillMaxWidth()
            // The edge the villager stands on, in the session's colour, over the frame's line.
            .drawWithContent { drawContent(); drawRect(colour, size = Size(size.width, 6.dp.toPx())) }
            .panel()
            .padding(start = 16.dp, end = 16.dp, top = 20.dp, bottom = 16.dp),
    ) {
        Text(stepName(t), style = NG.small.copy(letterSpacing = 1.5.sp))
        Time(t, now)
        if (onBreak) {
            val next = if (t.mode == "flow") stringResource(R.string.next_flow) else stringResource(R.string.next_session, t.cycle % t.longEvery + 1, t.longEvery)
            Text(stringResource(R.string.next, next) + if (t.taskTitle.isEmpty()) "" else " · ${t.taskTitle}", style = NG.small, maxLines = 2, overflow = TextOverflow.Ellipsis)
        } else {
            FocusTask(t, repo)
        }
        Buttons(t, repo, now)
    }
    val from = when {
        t.startedBy.isNotEmpty() -> stringResource(R.string.started_on, t.startedBy)
        t.remote -> stringResource(R.string.on_your_computer)
        else -> ""
    }.replaceFirstChar { it.uppercase() }
    val said = when {
        pickups > 0 -> pluralStringResource(R.plurals.pickups, pickups, pickups)
        onBreak -> stringResource(R.string.break_rest)
        else -> stringResource(R.string.pickups_none)
    }
    Text(
        listOf(said, from).filter { it.isNotEmpty() }.joinToString(" · "),
        style = NG.small.copy(color = if (pickups > 0) NG.emberInk else NG.muted, textAlign = TextAlign.Center),
        modifier = Modifier.padding(top = 24.dp),
    )
    Text(stringResource(R.string.focus_tap_more), style = NG.caption, modifier = Modifier.padding(top = 6.dp))
}

/** The time, large, with the pomodoros beside it and how far along it is under. */
@Composable
private fun Time(t: TimerState, now: Long) {
    val flow = t.mode == "flow" && t.phase == "focus"
    val ms = shownMs(t, now)
    val soFar = (ms / 60_000).toInt()
    val left = ((ms + 59_999) / 60_000).toInt()
    val spoken = if (flow) pluralStringResource(R.plurals.minutes_so_far, soFar, soFar) else pluralStringResource(R.plurals.minutes_left, left, left)
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Bottom) {
        Text(
            clock(ms),
            style = NG.body,
            maxLines = 1,
            softWrap = false,
            autoSize = TextAutoSize.StepBased(minFontSize = 32.sp, maxFontSize = 78.sp, stepSize = 1.sp),
            modifier = Modifier.weight(1f).height(92.dp).semantics {
                contentDescription = spoken
                liveRegion = LiveRegionMode.Polite
            },
        )
        CycleDots(t, Modifier.padding(start = 8.dp, bottom = 18.dp))
    }
    if (flow) {
        Spacer(Modifier.height(12.dp))
        return
    }
    val elapsed = t.elapsedAt(now)
    val total = elapsed + t.remainingAt(now)
    val frac = if (total > 0) (elapsed.toFloat() / total).coerceIn(0f, 1f) else 0f
    Box(Modifier.fillMaxWidth().padding(top = 6.dp, bottom = 12.dp).height(12.dp).background(NG.panel).border(2.dp, Skin.paper.boxEdge).padding(2.dp)) {
        Box(Modifier.fillMaxWidth(frac).fillMaxHeight().background(if (t.phase == "focus") NG.focus else NG.breakFill))
    }
}

/** The task worked on, to tick off when it's done. */
@Composable
private fun FocusTask(t: TimerState, repo: Repo) {
    val steps = rememberData(repo) { repo.allTasks() }?.firstOrNull { it.item.id == t.taskId }?.subtasks.orEmpty()
    Row(
        Modifier.fillMaxWidth().background(Skin.paper.row).border(2.dp, NG.stroke).heightIn(min = 48.dp).padding(end = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (t.taskId == 0L) {
            Text(stringResource(R.string.no_task), style = NG.body.copy(color = NG.muted), modifier = Modifier.padding(start = 12.dp))
        } else {
            TickBox(false, { repo.setTaskDone(t.taskId, true, t.taskTitle) }, Modifier.semantics { contentDescription = t.taskTitle })
            Text(t.taskTitle, style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            StepsDone(steps)
        }
    }
}

/** "2/5": a task's sub-tasks done. */
@Composable
fun StepsDone(steps: List<Subtask>) {
    if (steps.isNotEmpty()) Text("${steps.count { it.done }}/${steps.size}", style = NG.small, modifier = Modifier.padding(start = 8.dp))
}

@Composable
private fun Buttons(t: TimerState, repo: Repo, now: Long) {
    val endSession = LocalEndSession.current
    val flow = t.mode == "flow"
    val focus = t.phase == "focus"
    ButtonRow(12) {
        Plain(stringResource(if (t.paused) R.string.resume else R.string.pause)) { repo.command(if (t.paused) "resume" else "pause") }
        Plain(stringResource(R.string.stop)) { endSession("stop") }
        if (focus && !flow) Plain(stringResource(R.string.skip)) { endSession("skip") }
    }
    if (focus && flow) {
        ButtonRow(10) {
            Plain(stringResource(R.string.take_break), t.breakOpen(now, false)) { repo.command("take_break", 0) }
            Plain(stringResource(R.string.long_break_short), t.breakOpen(now, true)) { repo.command("take_break", 1) }
        }
    }
    if (!focus) {
        // The break ends and focus begins: Flow does both; a skipped
        // Pomodoro break waits for its Start.
        // Once: until the new focus shows, a second tap would skip that.
        var going by remember { mutableStateOf(false) }
        LaunchedEffect(going) {
            if (going) {
                delay(2_000)
                going = false
            }
        }
        SolidButton(
            enabled = !going,
            onClick = {
                going = true
                if (flow) repo.command("end_break") else endSession.end("skip") { repo.command("start", t.taskId) }
            },
            modifier = Modifier.fillMaxWidth().padding(top = 10.dp),
        ) { Text(stringResource(R.string.back_to_focus), style = NG.button) }
    }
}

@Composable
private fun ButtonRow(top: Int, content: @Composable RowScope.() -> Unit) =
    Row(Modifier.fillMaxWidth().padding(top = top.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), content = content)

@Composable
private fun RowScope.Plain(label: String, enabled: Boolean = true, onClick: () -> Unit) {
    LineButton(onClick, Modifier.weight(1f), enabled, PaddingValues(horizontal = 6.dp)) {
        Text(
            label, style = NG.body.copy(color = if (enabled) NG.ink else NG.muted.copy(alpha = 0.6f)), maxLines = 1,
            autoSize = TextAutoSize.StepBased(minFontSize = 10.sp, maxFontSize = 14.sp, stepSize = 0.5.sp),
        )
    }
}
