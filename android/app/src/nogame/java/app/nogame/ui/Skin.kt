package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Prefs
import app.nogame.R

/**
 * No-Game's look: the desktop's design, made for a phone
 * (docs/android/DESIGN.md, The look): dark frosted panels on a gradient,
 * IBM Plex Sans for text and IBM Plex Mono for headings and numbers, teal
 * for actions, and the session colours: amber focus, sage break, ember
 * for late. Voxel Study's (src/voxel) has the same names.
 */
object Skin {
    val look = Look(
        ground = Color(0xFF0A1416),
        panel = Color(0xD10E1C1E), // the glass: 82 % over the gradient
        panelSolid = Color(0xFF0E1C1E),
        stroke = Color(0x1FFFFFFF),
        tile = Color(0x0EFFFFFF),
        ink = Color(0xFFF3F3F3),
        muted = Color(0xFFA5A29C), // 4.5:1 or more on the glass
        accent = Color(0xFF0E7C7B), // teal
        onAccent = Color(0xFFF3F3F3),
        accentInk = Color(0xFF7FD1CF), // teal light enough for text on the glass
        focus = Color(0xFFBF881E), // amber
        focusInk = Color(0xFFE5B568),
        breakFill = Color(0xFF45A075), // sage
        breakInk = Color(0xFF89D0AA),
        emberInk = Color(0xFFF08A80),
        phone = Color(0xFF7FA7D9), // a cool blue
        soft = Color(0xFFD9D5CF),
        toast = Color(0xFF1E3133),
        error = Color(0x33BD413D),
        calFocus = Color(0xFFBF881E),
        calBreak = Color(0xFF45A075),
        calInk = Color(0xFF14110A),
        block = Color(0xFFBD413D),
        blockInk = Color(0xFFF2A49C),
    )

    // Corners: the desktop's at 175 % roundness (Settings › Appearance ›
    // Corners): its 12 px glass panels become 21, and every other corner
    // in step. Thin bars and dots keep theirs.
    val rPanel = 21.dp
    val rTile = 18.dp
    val rControl = 16.dp
    val rSmall = 13.dp
    const val square = false

    /** The timer screen's side margins. */
    val sessionPad = 24.dp
    /** Home's date ("Friday, December 4"). */
    const val datePattern = "EEEEMMMMd"

    val sans = FontFamily(
        Font(R.font.plex_sans_regular, FontWeight.Normal),
        Font(R.font.plex_sans_semibold, FontWeight.SemiBold),
    )
    val mono = FontFamily(
        Font(R.font.plex_mono_semibold, FontWeight.SemiBold),
        Font(R.font.plex_mono_bold, FontWeight.Bold),
    )
}

@Composable
fun AppTheme(content: @Composable () -> Unit) {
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

/** The card's own drawing: frosted, with a hairline. */
fun Modifier.panel(r: Dp = NG.rPanel): Modifier {
    val shape = RoundedCornerShape(r)
    return background(NG.panel, shape).border(1.dp, NG.stroke, shape)
}

/** A filled button: the one thing to do. */
@Composable
fun SolidButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = ButtonDefaults.ContentPadding,
    content: @Composable RowScope.() -> Unit,
) = Button(onClick, modifier, enabled, RoundedCornerShape(NG.rControl), ButtonDefaults.buttonColors(containerColor = NG.accent), contentPadding = contentPadding, content = content)

/** An outlined button: the others. */
@Composable
fun LineButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = ButtonDefaults.ContentPadding,
    content: @Composable RowScope.() -> Unit,
) = OutlinedButton(onClick, modifier, enabled, RoundedCornerShape(NG.rControl), contentPadding = contentPadding, content = content)

/** A task's box, to tick. */
@Composable
fun TickBox(checked: Boolean, onCheckedChange: (Boolean) -> Unit, modifier: Modifier = Modifier) = Checkbox(
    checked = checked,
    onCheckedChange = onCheckedChange,
    modifier = modifier,
    colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted, checkmarkColor = NG.ink),
)

/** A setting's switch (its row is what's tapped). */
@Composable
fun SwitchMark(on: Boolean) = Switch(
    checked = on,
    onCheckedChange = null,
    colors = SwitchDefaults.colors(checkedTrackColor = NG.accent, checkedThumbColor = NG.ink),
)

/** The tabs along the bottom: each its name and icon. */
@Composable
fun TabBar(tabs: List<Pair<String, Int>>, selected: Int, pick: (Int) -> Unit) {
    NavigationBar(containerColor = Color(0xEB0A1416)) {
        tabs.forEachIndexed { i, (label, icon) ->
            NavigationBarItem(
                selected = selected == i,
                onClick = { pick(i) },
                icon = { Icon(painterResource(icon), null, modifier = Modifier.size(20.dp)) },
                label = { Text(label, style = NG.caption.copy(color = if (selected == i) NG.ink else NG.muted)) },
                colors = NavigationBarItemDefaults.colors(
                    selectedIconColor = Color.White,
                    indicatorColor = NG.accent,
                    unselectedIconColor = NG.muted,
                ),
            )
        }
    }
}

/** A tab's top: its title (on Home, the date over it), the sync status, and Settings. */
@Composable
fun TopRow(title: String, date: String?, openSettings: () -> Unit, status: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            if (date != null) Text(date, style = NG.small)
            Text(title, style = NG.heading.copy(fontSize = 24.sp))
        }
        status()
        IconButton(onClick = openSettings) {
            Icon(painterResource(R.drawable.ic_settings), stringResource(R.string.settings), tint = NG.ink)
        }
    }
}

/** Settings only this look has: none. */
@Composable
fun SkinSettings(prefs: Prefs) = Unit
