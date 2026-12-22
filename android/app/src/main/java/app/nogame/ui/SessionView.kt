package app.nogame.ui

import androidx.compose.foundation.text.TextAutoSize
import android.os.SystemClock
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.TimerState
import kotlinx.coroutines.delay

/** The timer screen's middle: the step, the time and its progress, the task, the buttons, and the pickups. */
@Composable
fun ColumnScope.SessionView(t: TimerState, repo: Repo, now: Long, pickups: Int) {
    val breakPhase = t.phase == "short_break" || t.phase == "long_break"
    val edge = when {
        t.paused -> NG.muted
        breakPhase -> NG.breakInk
        else -> NG.focusInk
    }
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
        Box(Modifier.fillMaxWidth(0.8f).padding(top = 8.dp).height(6.dp).background(NG.tile, NG.round(3.dp))) {
            Box(Modifier.fillMaxWidth(frac).height(6.dp).background(edge, NG.round(3.dp)))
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
            style = NG.body.copy(color = NG.soft),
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
        SolidButton(
            onClick = { repo.command(if (t.paused) "resume" else "pause") },
            // A little wider with four in the row: "Reprendre" fits.
            modifier = Modifier.weight(if (flowFocus) 1.3f else 1f).heightIn(min = 52.dp),
            contentPadding = PaddingValues(horizontal = 8.dp),
        ) {
            Icon(painterResource(if (t.paused) R.drawable.ic_play else R.drawable.ic_pause), null, modifier = Modifier.size(14.dp))
            Spacer(Modifier.width(6.dp))
            Text(if (t.paused) stringResource(R.string.resume) else stringResource(R.string.pause), style = NG.button, maxLines = 1, autoSize = fitLabel())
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
    LineButton(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.weight(1f).heightIn(min = 52.dp),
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
