package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRowScope
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * An app's colours. Two apps are built from these screens, No-Game and
 * Voxel Study; each says how it looks in its own folder (src/nogame,
 * src/voxel: Skin.kt) and the screens read it through [NG].
 */
class Look(
    val ground: Color,
    val panel: Color,
    /** The panel made solid: what's lifted over the rest (a dragged task). */
    val panelSolid: Color,
    val stroke: Color,
    val tile: Color,
    val ink: Color,
    val muted: Color,
    /** Actions and selection only. */
    val accent: Color,
    /** Text and marks on accent. */
    val onAccent: Color,
    /** The accent as text on a panel (text buttons, snackbar actions). */
    val accentInk: Color,
    /** Focus, as a fill (bars) and as text. */
    val focus: Color,
    val focusInk: Color,
    /** Breaks, likewise: a break is always named too. */
    val breakFill: Color,
    val breakInk: Color,
    /** Late, distracting. */
    val emberInk: Color,
    /** The phone's use, apart from the accent and the session colours. */
    val phone: Color,
    /** The session's line under the timer: a little quieter than ink. */
    val soft: Color,
    /** The short messages at the screen's foot, and the errors at its top. */
    val toast: Color,
    val error: Color,
    /** The calendar: sessions, the words on them, and the blocking schedules. */
    val calFocus: Color,
    val calBreak: Color,
    val calInk: Color,
    val block: Color,
    val blockInk: Color,
)

/** What the screens draw with: the app's [Skin], by name. */
object NG {
    private val look get() = Skin.look
    val ground get() = look.ground
    val panel get() = look.panel
    val panelSolid get() = look.panelSolid
    val stroke get() = look.stroke
    val tile get() = look.tile
    val ink get() = look.ink
    val muted get() = look.muted
    val accent get() = look.accent
    val onAccent get() = look.onAccent
    val accentInk get() = look.accentInk
    val focus get() = look.focus
    val focusInk get() = look.focusInk
    val breakFill get() = look.breakFill
    val breakInk get() = look.breakInk
    val emberInk get() = look.emberInk
    val phone get() = look.phone
    val soft get() = look.soft
    val toast get() = look.toast
    val error get() = look.error
    val calFocus get() = look.calFocus
    val calBreak get() = look.calBreak
    val calInk get() = look.calInk
    val block get() = look.block
    val blockInk get() = look.blockInk

    val rPanel get() = Skin.rPanel
    val rTile get() = Skin.rTile
    val rControl get() = Skin.rControl // buttons, fields, chips
    val rSmall get() = Skin.rSmall

    /** A small thing's corners (a bar, a dot): as given, or square where the look is. */
    fun round(r: Dp): Shape = if (Skin.square) RectangleShape else RoundedCornerShape(r)

    /** The same for what a Canvas draws (px). */
    fun corner(r: Float): CornerRadius = if (Skin.square) CornerRadius.Zero else CornerRadius(r)

    val sans get() = Skin.sans
    val mono get() = Skin.mono

    val heading get() = TextStyle(fontFamily = mono, fontWeight = FontWeight.Bold, fontSize = 15.sp, letterSpacing = 0.6.sp, color = ink)
    val body get() = TextStyle(fontFamily = sans, fontSize = 14.sp, color = ink)
    val small get() = TextStyle(fontFamily = sans, fontSize = 12.sp, color = muted)
    val caption get() = TextStyle(fontFamily = sans, fontSize = 11.sp, color = muted)
    /** The words on a filled button. */
    val button get() = body.copy(fontWeight = FontWeight.SemiBold, color = onAccent)
}

/** A panel: the app's card. */
@Composable
fun Panel(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier.panel().padding(14.dp), content = content)
}

/** A lighter area inside a panel. */
@Composable
fun Tile(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier.background(NG.tile, RoundedCornerShape(NG.rTile)).padding(horizontal = 10.dp, vertical = 10.dp), content = content)
}

/** A segmented button's place in its row, square where the look is. */
@Composable
fun SingleChoiceSegmentedButtonRowScope.segmentShape(i: Int, n: Int): Shape =
    if (Skin.square) RectangleShape else SegmentedButtonDefaults.itemShape(i, n)

/** The words of a segmented button's choice. */
@Composable
fun SegmentText(label: String, on: Boolean) {
    Text(label, style = NG.small.copy(color = if (on) NG.onAccent else NG.ink), maxLines = 1)
}

@Composable
fun Heading(text: String, modifier: Modifier = Modifier) {
    Text(text.uppercase(), style = NG.heading, modifier = modifier)
}

/** "1h 24m", "2h", "12m", "0m". */
fun hm(sec: Int): String {
    val m = sec / 60
    return when {
        m < 60 -> "${m}m"
        m % 60 == 0 -> "${m / 60}h"
        else -> "${m / 60}h ${"%02d".format(m % 60)}m"
    }
}

/** "25:00", "1:02:03". */
fun clock(ms: Long): String {
    val s = (ms.coerceAtLeast(0) + 999) / 1000
    return if (s >= 3600) "%d:%02d:%02d".format(s / 3600, s % 3600 / 60, s % 60) else "%02d:%02d".format(s / 60, s % 60)
}
