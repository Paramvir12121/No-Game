package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.unit.dp
import app.nogame.R
import app.nogame.TimerState

/** The step's name: "FOCUS · 3 OF 4", "SHORT BREAK"; idle, the step Start begins. */
@Composable
fun stepName(t: TimerState): String {
    val step = when (if (t.active) t.phase else t.next) {
        "short_break" -> stringResource(R.string.big_short_break)
        "long_break" -> stringResource(R.string.big_long_break)
        else ->
            if (t.mode == "flow") stringResource(R.string.big_flow)
            else stringResource(R.string.big_focus_of, minOf(t.cycle + 1, t.longEvery), t.longEvery)
    }
    return if (t.active && t.paused) stringResource(R.string.big_paused, step) else step
}

/** The time the timer shows at now. */
fun shownMs(t: TimerState, now: Long): Long = when {
    !t.active -> t.nextMs
    t.mode == "flow" && t.phase == "focus" -> t.elapsedAt(now)
    else -> t.remainingAt(now)
}

/** The pomodoros up to the long break, a square each: done, and the one under way. */
@Composable
fun CycleDots(t: TimerState, modifier: Modifier = Modifier) {
    if (t.mode == "flow") return
    val words = stringResource(R.string.cycle_dots, minOf(t.cycle, t.longEvery), t.longEvery)
    if (t.longEvery > 6) { // more than fit: in figures
        Text("${minOf(t.cycle, t.longEvery)}/${t.longEvery}", style = NG.small, modifier = modifier.clearAndSetSemantics { contentDescription = words })
        return
    }
    val filled = t.cycle + if (t.phase == "focus") 1 else 0
    Row(modifier.clearAndSetSemantics { contentDescription = words }, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        repeat(t.longEvery) { i ->
            val on = i < filled
            Box(
                Modifier.size(11.dp).background(if (on) NG.accent else NG.panel)
                    .border(2.dp, if (on) Skin.paper.accentEdge else Skin.paper.boxEdge),
            )
        }
    }
}
