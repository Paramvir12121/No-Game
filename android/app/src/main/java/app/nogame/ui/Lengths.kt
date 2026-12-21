package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.TimerLengths
import kotlinx.coroutines.delay
import kotlin.math.roundToInt

/** One of the timer's lengths, as a tile shows it: its command, words and unit. */
private class Length(val cmd: String, val label: Int, val unit: Int, val halfMinutes: Boolean = false)

/** Pomodoro's lengths, as the desktop's Home shows them. */
private val POMODORO = listOf(
    Length("set_focus_min", R.string.len_focus, R.string.len_min),
    Length("set_short_break_min", R.string.len_short_break, R.string.len_min),
    Length("set_long_break_min", R.string.len_long_break, R.string.len_min),
    Length("set_long_break_every", R.string.len_long_after, R.string.len_sessions),
)

/** Flow's, likewise. */
private val FLOW = listOf(
    Length("set_flow_long_break_min", R.string.len_long_break, R.string.len_min),
    Length("set_flow_long_after_min", R.string.len_long_after, R.string.len_min_focus),
    Length("set_flow_earn_every_sec", R.string.len_earn, R.string.len_min_focus, halfMinutes = true),
    Length("set_flow_min_focus_min", R.string.len_break_after, R.string.len_min),
)

/** Quiet this long after the last change, the changes are sent together (as the desktop asks once). */
private const val SEND_AFTER_MS = 1_500L

/**
 * The timer's lengths, idle, as on the desktop's Home: a tile each, with
 * an arrow up and down, and a swipe up or down on the tile doing the
 * same, a step a notch. Changes show in teal and go together once the
 * tiles rest; while paired they're the computer's, which keeps its rule:
 * a looser timer (a shorter session, a longer break) needs its unlock,
 * there.
 */
@Composable
fun LengthSteppers(repo: Repo, flow: Boolean, modifier: Modifier = Modifier) {
    val synced by repo.synced.collectAsState()
    val pending = remember { mutableStateMapOf<String, Int>() }
    val sent = remember { mutableStateMapOf<String, Int>() }
    var edits by remember { mutableIntStateOf(0) }
    var reload by remember { mutableIntStateOf(0) }
    // Read again after a sync (the computer's changed) and after sending.
    val shown = rememberLoaded<TimerLengths?>(null, synced, reload) { repo.lengths() } ?: return
    val needsUnlock = stringResource(R.string.len_needs_unlock)

    // The changes go together, one after another, in order.
    val send = {
        val changes = pending.toMap()
        pending.clear()
        sent.putAll(changes)
        var left = changes.size
        for ((cmd, v) in changes) {
            repo.command(cmd, v.toLong()) { err ->
                if (err != null && err.contains("unlock")) {
                    repo.clearError()
                    repo.notify(needsUnlock)
                }
                if (--left == 0) reload++
            }
        }
    }
    // Once the tiles rest; or at once when they go away.
    LaunchedEffect(edits) {
        if (edits == 0 || pending.isEmpty()) return@LaunchedEffect
        delay(SEND_AFTER_MS)
        send()
    }
    val leave by rememberUpdatedState(send)
    DisposableEffect(Unit) { onDispose { if (pending.isNotEmpty()) leave() } }
    // Read again: the tiles show what was kept.
    LaunchedEffect(shown) { sent.clear() }
    val items = if (flow) FLOW else POMODORO
    Row(
        modifier.fillMaxWidth().height(IntrinsicSize.Min),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        items.forEachIndexed { i, l ->
            val range = shown.ranges[l.cmd] ?: return@forEachIndexed
            val saved = shown.values[l.cmd] ?: return@forEachIndexed
            Stepper(
                length = l,
                value = pending[l.cmd] ?: sent[l.cmd] ?: saved,
                changed = l.cmd in pending || l.cmd in sent,
                lead = i == 0,
                lo = range[0], hi = range[1], step = range[2],
                set = { v ->
                    if (v == saved && l.cmd !in sent) pending.remove(l.cmd) else pending[l.cmd] = v
                    edits++
                },
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }
    }
}

@Composable
private fun Stepper(
    length: Length,
    value: Int,
    changed: Boolean,
    lead: Boolean,
    lo: Int,
    hi: Int,
    step: Int,
    set: (Int) -> Unit,
    modifier: Modifier,
) {
    val haptics = LocalHapticFeedback.current
    val current by rememberUpdatedState(value)
    // Into the range, but never against the way asked (a value set lower
    // on the computer stays put when lowered), as the desktop's arrows.
    fun move(d: Int) {
        val v = current + d
        val to = when {
            v < lo -> minOf(lo, current)
            v > hi -> maxOf(hi, current)
            else -> v
        }
        if (to != current) {
            set(to)
            haptics.performHapticFeedback(HapticFeedbackType.SegmentTick)
        }
    }
    val label = stringResource(length.label)
    val unit = stringResource(length.unit)
    val text = if (length.halfMinutes) halfMinutes(value) else value.toString()
    val more = stringResource(R.string.len_more, label)
    val less = stringResource(R.string.len_less, label)
    val notch = with(LocalDensity.current) { 20.dp.toPx() }
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally) {
        // The labels take the same room, so the tiles line up.
        Box(Modifier.height(34.dp).padding(bottom = 4.dp), contentAlignment = Alignment.BottomCenter) {
            Text(label, style = NG.caption, textAlign = TextAlign.Center, maxLines = 2)
        }
        Column(
            Modifier.fillMaxWidth().weight(1f)
                .background(NG.tile, RoundedCornerShape(NG.rTile))
                // Up or down on the tile: a step a notch, as the arrows.
                .pointerInput(lo, hi, step) {
                    var dy = 0f
                    detectVerticalDragGestures(onDragStart = { dy = 0f }) { change, d ->
                        change.consume()
                        dy += d
                        while (dy <= -notch) { dy += notch; move(step) }
                        while (dy >= notch) { dy -= notch; move(-step) }
                    }
                }
                .semantics(mergeDescendants = true) {
                    contentDescription = label
                    stateDescription = "$text $unit"
                    progressBarRangeInfo = ProgressBarRangeInfo(value.toFloat(), lo.toFloat()..hi.toFloat(), ((hi - lo) / step - 1).coerceAtLeast(0))
                    // TalkBack's adjusting: a step at a time.
                    setProgress { target ->
                        val want = (target.roundToInt() - lo) / step * step + lo
                        val d = want - current
                        if (d != 0) move(if (d > 0) step else -step)
                        true
                    }
                },
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            IconButton(onClick = { move(step) }, modifier = Modifier.size(40.dp)) {
                Icon(painterResource(R.drawable.ic_expand), more, tint = NG.muted, modifier = Modifier.size(20.dp).graphicsLayer { rotationZ = 180f })
            }
            // Every value keeps the leading one's height, so the units line up.
            Box(Modifier.height(36.dp), contentAlignment = Alignment.Center) {
                Text(
                    text,
                    style = NG.body.copy(
                        fontFamily = NG.mono,
                        fontWeight = FontWeight.Bold,
                        fontSize = if (lead) 26.sp else 22.sp,
                        color = if (changed) NG.accentInk else NG.ink,
                    ),
                    maxLines = 1,
                )
            }
            Text(unit, style = NG.caption, textAlign = TextAlign.Center, maxLines = 1)
            IconButton(onClick = { move(-step) }, modifier = Modifier.size(40.dp)) {
                Icon(painterResource(R.drawable.ic_expand), less, tint = NG.muted, modifier = Modifier.size(20.dp))
            }
        }
    }
}

/** Seconds as minutes to the half: 210 is "3½", as the desktop writes it. */
private fun halfMinutes(sec: Int): String {
    val half = (sec + 15) / 30
    return if (half % 2 == 0) "${half / 2}" else "${half / 2}½"
}
