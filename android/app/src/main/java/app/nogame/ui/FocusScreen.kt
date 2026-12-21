package app.nogame.ui

import androidx.compose.foundation.selection.selectable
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
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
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
        // Centred; on its side, or with large text, it scrolls to its last button.
        Column(
            Modifier.fillMaxSize().padding(bottom = lift).verticalScroll(rememberScrollState()).padding(horizontal = Skin.sessionPad),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            SessionView(t, repo, now, pickups)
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
            .shadow(12.dp, RoundedCornerShape(NG.rPanel))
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
            TickBox(
                checked = false,
                onCheckedChange = { onDone() },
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
        TickBox(
            checked = done,
            onCheckedChange = onTick,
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
    LineButton(onClick = onClick, modifier = Modifier.weight(1f).heightIn(min = 44.dp)) {
        Text(label, style = NG.body)
    }
}
