package app.nogame.ui

import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.foundation.selection.selectable
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.Checkbox
import android.os.SystemClock
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import android.view.accessibility.AccessibilityManager
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.draw.shadow
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.ui.unit.sp
import app.nogame.PhoneSettings
import app.nogame.R
import app.nogame.Repo
import app.nogame.TimerState
import kotlinx.coroutines.delay

/**
 * While a session runs: the timer alone (docs/android/DESIGN.md, The
 * timer screen). The step, the time and its progress, the task, Pause,
 * Stop and Skip, and the session's pickups; the step named in the
 * session's colour. A tap brings up a sheet (the task, Notes, 5 minutes
 * more, Home) that goes again after a few seconds untouched.
 */
@Composable
fun FocusScreen(repo: Repo, settings: PhoneSettings, onNotes: () -> Unit, onHome: () -> Unit) {
    val t by repo.timer.collectAsState()
    val pickups by repo.sessionPickups.collectAsState()
    val now = rememberNow(t.running)
    val view = LocalView.current
    DisposableEffect(settings.keepScreenOn) {
        view.keepScreenOn = settings.keepScreenOn
        onDispose { view.keepScreenOn = false }
    }

    val breakPhase = t.phase == "short_break" || t.phase == "long_break"
    val edge = when {
        t.paused -> NG.muted
        breakPhase -> NG.breakInk
        else -> NG.focusInk
    }
    var sheet by remember { mutableStateOf(false) }
    var sheetHeight by remember { mutableIntStateOf(0) }
    BackHandler(sheet) { sheet = false }

    Box(
        Modifier.fillMaxSize()
            .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) { sheet = !sheet }
            .safeDrawingPadding(),
    ) {
        // With the sheet up, the timer and its buttons move up above it.
        val lift by animateDpAsState(if (sheet) with(LocalDensity.current) { sheetHeight.toDp() } else 0.dp, label = "lift")
        Column(
            Modifier.fillMaxSize().padding(start = 24.dp, end = 24.dp, bottom = lift),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            TimerFace(t, edge, now)
            Spacer(Modifier.height(32.dp))
            Controls(t, repo)
            Spacer(Modifier.height(20.dp))
            Text(
                if (pickups == 0) stringResource(R.string.pickups_none) else pluralStringResource(R.plurals.pickups, pickups, pickups),
                style = NG.small.copy(color = if (pickups > 0) NG.emberInk else NG.muted),
            )
            Text(stringResource(R.string.focus_tap_more), style = NG.caption, modifier = Modifier.padding(top = 4.dp))
        }
        AnimatedVisibility(
            visible = sheet,
            modifier = Modifier.align(Alignment.BottomCenter),
            enter = slideInVertically { it / 2 } + fadeIn(),
            exit = slideOutVertically { it / 2 } + fadeOut(),
        ) {
            Box(Modifier.onSizeChanged { sheetHeight = it.height }) {
                Sheet(repo, t, { sheet = false }, onNotes, onHome)
            }
        }
    }
}

@Composable
private fun TimerFace(t: TimerState, edge: Color, now: Long) {
    val flow = t.mode == "flow" && t.phase == "focus"
    val step = when (t.phase) {
        "focus" -> if (t.mode == "flow") stringResource(R.string.big_flow) else stringResource(R.string.big_focus_of, minOf(t.cycle + 1, t.longEvery), t.longEvery)
        "short_break" -> stringResource(R.string.big_short_break)
        "long_break" -> stringResource(R.string.big_long_break)
        else -> ""
    }
    Text(
        if (t.paused) stringResource(R.string.big_paused, step) else step,
        style = NG.heading.copy(fontSize = 14.sp, letterSpacing = 2.4.sp, color = edge),
    )
    val elapsed = t.elapsedAt(now)
    val left = t.remainingAt(now)
    val ms = if (flow) elapsed else left
    val minSoFar = (ms / 60000).toInt()
    val minLeft = ((ms + 59999) / 60000).toInt()
    val spoken = if (flow) pluralStringResource(R.plurals.minutes_so_far, minSoFar, minSoFar) else pluralStringResource(R.plurals.minutes_left, minLeft, minLeft)
    Text(
        clock(ms),
        style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 84.sp),
        modifier = Modifier.semantics {
            contentDescription = spoken
            liveRegion = LiveRegionMode.Polite
        },
    )
    if (!flow) {
        val total = elapsed + left
        val frac = if (total > 0) (elapsed.toFloat() / total).coerceIn(0f, 1f) else 0f
        Box(Modifier.fillMaxWidth(0.8f).padding(top = 8.dp).height(6.dp).background(NG.tile, RoundedCornerShape(3.dp))) {
            Box(Modifier.fillMaxWidth(frac).height(6.dp).background(edge, RoundedCornerShape(3.dp)))
        }
    }
    val startedOn = stringResource(R.string.started_on, t.startedBy)
    val onComputer = stringResource(R.string.on_your_computer)
    val sub = buildList {
        if (t.taskTitle.isNotEmpty()) add(t.taskTitle)
        when {
            t.startedBy.isNotEmpty() -> add(startedOn)
            t.remote -> add(onComputer)
        }
    }.joinToString(" · ")
    if (sub.isNotEmpty()) {
        Text(
            sub,
            style = NG.body.copy(color = Color(0xFFD9D5CF)),
            textAlign = TextAlign.Center,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(top = 14.dp),
        )
    }
}

@Composable
private fun Controls(t: TimerState, repo: Repo) {
    val flowFocus = t.mode == "flow" && t.phase == "focus"
    val flowBreak = t.mode == "flow" && t.phase != "focus"
    val endSession = LocalEndSession.current
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(
            onClick = { repo.command(if (t.paused) "resume" else "pause") },
            // A little wider with four in the row: "Reprendre" fits.
            modifier = Modifier.weight(if (flowFocus) 1.3f else 1f).heightIn(min = 52.dp),
            shape = RoundedCornerShape(NG.rControl),
            colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
            contentPadding = PaddingValues(horizontal = 8.dp),
        ) {
            Icon(painterResource(if (t.paused) R.drawable.ic_play else R.drawable.ic_pause), null, modifier = Modifier.size(14.dp))
            Spacer(Modifier.width(6.dp))
            Text(if (t.paused) stringResource(R.string.resume) else stringResource(R.string.pause), style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, autoSize = fitLabel())
        }
        Outlined(stringResource(R.string.stop), R.drawable.ic_stop) { endSession("stop") }
        when {
            flowFocus -> {
                // Ticks so the breaks open when the focus they need is in.
                var now by remember { mutableLongStateOf(SystemClock.elapsedRealtime()) }
                LaunchedEffect(t) {
                    while (true) {
                        now = SystemClock.elapsedRealtime()
                        delay(1_000)
                    }
                }
                Outlined(stringResource(R.string.take_break), R.drawable.ic_skip, t.breakOpen(now, false)) { repo.command("take_break", 0) }
                Outlined(stringResource(R.string.long_break_short), R.drawable.ic_skip, t.breakOpen(now, true)) { repo.command("take_break", 1) }
            }
            flowBreak -> Outlined(stringResource(R.string.step_focus), R.drawable.ic_skip) { repo.command("end_break") }
            else -> Outlined(stringResource(R.string.skip), R.drawable.ic_skip) { endSession("skip") }
        }
    }
}

@Composable
private fun RowScope.Outlined(label: String, icon: Int, enabled: Boolean = true, onClick: () -> Unit) {
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.weight(1f).heightIn(min = 52.dp),
        shape = RoundedCornerShape(NG.rControl),
        contentPadding = PaddingValues(horizontal = 8.dp),
    ) {
        val ink = if (enabled) NG.ink else NG.ink.copy(alpha = 0.38f)
        Icon(painterResource(icon), null, tint = ink, modifier = Modifier.size(14.dp))
        Spacer(Modifier.width(6.dp))
        Text(label, style = NG.body.copy(fontWeight = FontWeight.SemiBold, color = ink), maxLines = 1, autoSize = fitLabel())
    }
}

/** A button's word shrinks to fit when four share the row (Flow's focus). */
private fun fitLabel() = TextAutoSize.StepBased(minFontSize = 10.sp, maxFontSize = NG.body.fontSize, stepSize = 0.5.sp)

/**
 * The sheet: the active task (each task with its sub-tasks), Notes,
 * 5 minutes more, Home. It hides
 * after 5 seconds untouched, but not while TalkBack or a
 * keyboard is in it.
 */
/** The sheet hides after this long untouched. */
private const val SHEET_HIDES_MS = 5_000L

@Composable
private fun Sheet(repo: Repo, t: TimerState, hide: () -> Unit, onNotes: () -> Unit, onHome: () -> Unit) {
    val tasks by repo.tasks.collectAsState()
    var touched by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var focused by remember { mutableStateOf(false) }
    val ctx = LocalContext.current
    LaunchedEffect(touched, focused) {
        delay(SHEET_HIDES_MS)
        val am = ctx.getSystemService(AccessibilityManager::class.java)
        if (!focused && am?.isTouchExplorationEnabled != true) hide()
    }
    Panel(
        // Solid under the glass, with a shadow: the timer's words don't show through.
        Modifier.fillMaxWidth().padding(12.dp)
            .shadow(12.dp, RoundedCornerShape(NG.rPanel), ambientColor = NG.shadow, spotColor = NG.shadow)
            .background(NG.ground, RoundedCornerShape(NG.rPanel))
            .pointerInput(Unit) {
                awaitPointerEventScope {
                    while (true) {
                        awaitPointerEvent(PointerEventPass.Initial)
                        touched = System.currentTimeMillis()
                    }
                }
            }
            .onFocusChanged { focused = it.hasFocus }
            // Taps inside don't fall through to the screen behind.
            .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {},
    ) {
        Heading(stringResource(R.string.working_on))
        val open = tasks.filter { !it.done }.take(5)
        // Each task's sub-tasks under it, to tick off without leaving the
        // timer (the Tasks tab's, as loaded there).
        val full = rememberData(repo) { repo.allTasks() }
        val subsOf = full?.associate { it.item.id to it.subtasks } ?: emptyMap()
        // Scrolls when there's more than fits: the timer stays in view above.
        Column(Modifier.padding(top = 6.dp).heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
            TaskChoice(stringResource(R.string.no_task), t.taskId == 0L) { repo.command("set_task", 0) }
            for (task in open) {
                TaskChoice(task.title, task.id == t.taskId, onDone = { repo.setTaskDone(task.id, true, task.title) }) {
                    repo.command("set_task", task.id)
                }
                for (st in subsOf[task.id].orEmpty()) {
                    SubtaskTick(st.title, st.done) { done -> repo.setSubtaskDone(st.id, done, task.id, task.title) }
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            val canAdd = t.mode != "flow" || t.phase != "focus"
            if (canAdd) SheetButton(stringResource(R.string.plus_5)) { repo.command("add_min", 5) }
            SheetButton(stringResource(R.string.notes), onNotes)
            SheetButton(stringResource(R.string.home), onHome)
        }
    }
}

/**
 * A task to work on: tapping it makes it the active one (tinted), and
 * its box (as on Home) ticks it done. "No task" has no box.
 */
@Composable
private fun TaskChoice(title: String, selected: Boolean, onDone: (() -> Unit)? = null, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp)
            .background(if (selected) NG.accent.copy(alpha = 0.35f) else Color.Transparent, RoundedCornerShape(NG.rSmall))
            .selectable(selected = selected, onClick = onClick)
            .padding(end = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onDone != null) {
            Checkbox(
                checked = false,
                onCheckedChange = { onDone() },
                colors = CheckboxDefaults.colors(uncheckedColor = NG.muted),
            )
        } else {
            Spacer(Modifier.width(48.dp))
        }
        Text(title, style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
    }
}

/** A sub-task under its task in the sheet: its box ticks it. */
@Composable
private fun SubtaskTick(title: String, done: Boolean, onTick: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 44.dp).padding(start = 36.dp, end = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(
            checked = done,
            onCheckedChange = onTick,
            colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted, checkmarkColor = NG.ink),
            modifier = Modifier.semantics { contentDescription = title },
        )
        Text(
            title,
            style = NG.body.copy(
                color = if (done) NG.muted else NG.ink,
                textDecoration = if (done) TextDecoration.LineThrough else null,
            ),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun RowScope.SheetButton(label: String, onClick: () -> Unit) {
    OutlinedButton(onClick = onClick, modifier = Modifier.weight(1f).heightIn(min = 44.dp), shape = RoundedCornerShape(NG.rControl)) {
        Text(label, style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
