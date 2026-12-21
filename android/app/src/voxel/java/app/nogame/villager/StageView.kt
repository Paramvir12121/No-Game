package app.nogame.villager

import android.animation.ValueAnimator
import android.content.Context
import android.os.PowerManager
import android.os.SystemClock
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import app.nogame.NoGameApp
import app.nogame.TimerState
import app.nogame.ui.Skin
import kotlinx.coroutines.delay
import kotlin.math.roundToInt

/** A stage pixel's size. */
private val PIXEL = 3.dp

/** Between looks, with nobody moving: the fire and the work still come along. */
private const val STILL_MS = 10_000L

/** When a focus session was last seen to end: the cheer starts from it. */
private object LastFocus {
    var phase = ""
    var endedAt = 0L

    fun see(now: String) {
        if (phase == "focus" && now != "focus") endedAt = SystemClock.elapsedRealtime()
        phase = now
    }
}

private val colours = Sprites.colours.mapValues { Color(it.value) }

/**
 * The villager on the timer card's top edge, put right above the card.
 * Drawn a few times a second while on screen, and still in battery saver,
 * with the phone's animations off, or when Settings says so. It says
 * nothing to TalkBack: the timer's words do.
 */
@Composable
fun StageView(t: TimerState, modifier: Modifier = Modifier) {
    val ctx = LocalContext.current
    val prefs = remember { (ctx.applicationContext as NoGameApp).prefs }
    val s by prefs.settings.collectAsState()
    if (!s.showVillager) return
    // What the computer's villager does, or was last heard doing.
    val (job, rests) = if (t.villager.isNotEmpty()) t.villager to t.villagerRests else remember(t.remote) { prefs.villager }
    LaunchedEffect(t.phase) { LastFocus.see(t.phase) }

    var now by remember { mutableLongStateOf(SystemClock.elapsedRealtime()) }
    var calm by remember { mutableStateOf(quiet(ctx)) }
    val still = calm || !s.moveVillager || t.paused
    fun moment(at: Long): Moment {
        val stage = when {
            t.phase == "focus" -> Stage.Focus
            t.active -> Stage.Break
            t.next != "focus" -> Stage.Done
            else -> Stage.Idle
        }
        val elapsed = when {
            t.active -> t.elapsedAt(at)
            LastFocus.endedAt == 0L -> Long.MAX_VALUE / 2
            else -> at - LastFocus.endedAt
        }
        val total = if (t.mode == "flow" || !t.active) 0 else elapsed + t.remainingAt(at)
        return Moment(stage, Job.of(job), rests, elapsed, total, t.cycle, still)
    }

    BoxWithConstraints(modifier.fillMaxWidth()) {
        val px = with(LocalDensity.current) { PIXEL.toPx() }.roundToInt().coerceAtLeast(1)
        val cols = constraints.maxWidth / px
        val owner = LocalLifecycleOwner.current
        LaunchedEffect(t, still, cols, job, rests) {
            owner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                while (true) {
                    calm = quiet(ctx)
                    now = SystemClock.elapsedRealtime()
                    delay(if (still) STILL_MS else if (Scene.lively(cols, moment(now))) 125 else 250)
                }
            }
        }
        val night = Skin.dark
        Canvas(Modifier.fillMaxWidth().height(with(LocalDensity.current) { (Scene.ROWS * px).toDp() }).clipToBounds()) {
            if (night) glow(px)
            for (item in Scene.at(cols, moment(now), now)) sprite(item, px)
        }
    }
}

/** Battery saver, or the phone's animations off. */
private fun quiet(ctx: Context) =
    !ValueAnimator.areAnimatorsEnabled() || ctx.getSystemService(PowerManager::class.java).isPowerSaveMode

/** At night the fire lights the edge around it. */
private fun DrawScope.glow(px: Int) {
    val at = Offset(Scene.FIRE_X * px.toFloat(), (Scene.ROWS - 3) * px.toFloat())
    withTransform({ scale(1f, 0.5f, at) }) {
        drawCircle(Brush.radialGradient(listOf(Color(0x73F0A552), Color(0x00F0A552)), at, 11f * px), 11f * px, at)
    }
}

private fun DrawScope.sprite(i: Item, px: Int) {
    val top = Scene.ROWS - i.sprite.h - i.lift
    for (r in if (i.flip) i.sprite.flipped else i.sprite.runs) {
        drawRect(
            colours.getValue(r.c),
            Offset(((i.x + r.x) * px).toFloat(), ((top + r.y) * px).toFloat()),
            Size((r.len * px).toFloat(), px.toFloat()),
            alpha = i.alpha,
        )
    }
}
