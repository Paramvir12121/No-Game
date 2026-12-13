package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R

/**
 * The desktop's design, made for a phone (docs/android/DESIGN.md, The
 * look): dark frosted panels on a gradient, IBM Plex Sans for text and
 * IBM Plex Mono for headings and numbers, teal for actions, and the
 * session colours: amber focus, sage break, ember for late.
 */
object NG {
    val ground = Color(0xFF0A1416)
    val panel = Color(0xD10E1C1E) // the glass: 82 % over the gradient
    val panelSolid = Color(0xFF0E1C1E) // the glass made solid: what's lifted over the rest (a dragged task)
    val stroke = Color(0x1FBFEDEB) // every shade of the glass is of its teal hue
    val tile = Color(0x0EBFEDEB)
    val ink = Color(0xFFF3F3F3)
    val muted = Color(0xFF98ABA9) // a teal grey, 6.9:1 on the glass
    val accent = Color(0xFF0E7C7B) // teal: actions and selection only
    val accentInk = Color(0xFF7FD1CF) // teal light enough for text on the glass (text buttons, snackbar actions)
    val focus = Color(0xFFBF881E) // amber: fills, bars
    val focusInk = Color(0xFFE5B568) // amber text
    val breakFill = Color(0xFF45A075)
    val breakInk = Color(0xFF89D0AA) // sage text: a break is always named too
    val emberInk = Color(0xFFF08A80) // late, distracting
    val shadow = Color(0xFF021012) // shadows: the darkest of the teal, not black
    val phone = Color(0xFF7FA7D9) // the phone's use: a cool blue, apart from teal and the session colours

    // Corners: the desktop's at 175 % roundness (Settings › Appearance ›
    // Corners): its 12 px glass panels become 21, and every other corner
    // in step. Thin bars and dots keep theirs.
    val rPanel = 21.dp
    val rTile = 18.dp
    val rControl = 16.dp // buttons, fields, chips
    val rSmall = 13.dp

    val sans = FontFamily(
        Font(R.font.plex_sans_regular, FontWeight.Normal),
        Font(R.font.plex_sans_semibold, FontWeight.SemiBold),
    )
    val mono = FontFamily(
        Font(R.font.plex_mono_semibold, FontWeight.SemiBold),
        Font(R.font.plex_mono_bold, FontWeight.Bold),
    )

    val heading = TextStyle(fontFamily = mono, fontWeight = FontWeight.Bold, fontSize = 15.sp, letterSpacing = 0.6.sp, color = ink)
    val body = TextStyle(fontFamily = sans, fontSize = 14.sp, color = ink)
    val small = TextStyle(fontFamily = sans, fontSize = 12.sp, color = muted)
    val caption = TextStyle(fontFamily = sans, fontSize = 11.sp, color = muted)
}

@Composable
fun NoGameTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = darkColorScheme(
            primary = NG.accent,
            onPrimary = Color.White,
            background = NG.ground,
            surface = NG.panel,
            onSurface = NG.ink,
            onBackground = NG.ink,
        ),
        content = content,
    )
}

/** The ground: a dark gradient with a little of the accent's hue. */
@Composable
fun Ground(content: @Composable () -> Unit) {
    Box(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(listOf(Color(0xFF0F3A3B), NG.ground, Color(0xFF0B2428)))),
    ) { content() }
}

/** A frosted panel. */
@Composable
fun Panel(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    val shape = RoundedCornerShape(NG.rPanel)
    Column(
        modifier
            .background(NG.panel, shape)
            .border(1.dp, NG.stroke, shape)
            .padding(14.dp),
        content = content,
    )
}

/** A lighter area inside a panel. */
@Composable
fun Tile(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier.background(NG.tile, RoundedCornerShape(NG.rTile)).padding(horizontal = 10.dp, vertical = 10.dp), content = content)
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
