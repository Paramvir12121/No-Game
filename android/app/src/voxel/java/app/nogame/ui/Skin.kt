package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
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
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Text
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Prefs
import app.nogame.R

/** Voxel Study's colours beyond the shared ones: its frames' line and square shadow. */
class Paper(
    val look: Look,
    /** A frame's line, and a small box's (lighter by night, to be seen). */
    val edge: Color,
    val boxEdge: Color,
    /** The hard shadow, down and to the right. */
    val shade: Color,
    /** A filled button's line; and the button's fill when it can't be used. */
    val accentEdge: Color,
    val off: Color,
    /** A row inside a frame (the task). */
    val row: Color,
)

private val DAY = Paper(
    Look(
        ground = Color(0xFFF6ECD4),
        panel = Color(0xFFFFFAF0),
        panelSolid = Color(0xFFFFFAF0),
        stroke = Color(0x385A4224),
        tile = Color(0x145A4224),
        ink = Color(0xFF43331F),
        muted = Color(0xFF74614A),
        accent = Color(0xFFB4562A),
        onAccent = Color(0xFFFFF6E8),
        accentInk = Color(0xFF93431C),
        focus = Color(0xFFB4562A),
        focusInk = Color(0xFF93431C),
        breakFill = Color(0xFF4F8A3A),
        breakInk = Color(0xFF3F7630),
        emberInk = Color(0xFFA83A2A),
        phone = Color(0xFF3F78A0),
        soft = Color(0xFF43331F),
        toast = Color(0xFFEAD9B4),
        error = Color(0x26B8402F),
        calFocus = Color(0xFFE09A68),
        calBreak = Color(0xFF93C77A),
        calInk = Color(0xFF2B1D0E),
        block = Color(0xFFB8402F),
        blockInk = Color(0xFFA83A2A),
    ),
    edge = Color(0xFF5A4226),
    boxEdge = Color(0xFF5A4226),
    shade = Color(0x52281A0A),
    accentEdge = Color(0xFF93431C),
    off = Color(0xFF74614A),
    row = Color(0xFFFFFDF6),
)

private val NIGHT = Paper(
    Look(
        ground = Color(0xFF1E222E),
        panel = Color(0xFF2C3344),
        panelSolid = Color(0xFF2C3344),
        stroke = Color(0x2EFFE8BE),
        tile = Color(0x0FFFF0D2),
        ink = Color(0xFFF1E4C8),
        muted = Color(0xFFB4A991),
        accent = Color(0xFFF0A552),
        onAccent = Color(0xFF2A1C0A),
        accentInk = Color(0xFFF0A552),
        focus = Color(0xFFF0A552),
        focusInk = Color(0xFFF0A552),
        breakFill = Color(0xFF8FC46C),
        breakInk = Color(0xFF8FC46C),
        emberInk = Color(0xFFFF8F78),
        phone = Color(0xFF7FB6E0),
        soft = Color(0xFFF1E4C8),
        toast = Color(0xFF39425A),
        error = Color(0x33FF8F78),
        calFocus = Color(0xFFCB7A45),
        calBreak = Color(0xFF8FC46C),
        calInk = Color(0xFF14110A),
        block = Color(0xFFFF8F78),
        blockInk = Color(0xFFFF8F78),
    ),
    edge = Color(0xFF0C0E14),
    boxEdge = Color(0xFFB4A991),
    shade = Color(0x80000000),
    accentEdge = Color(0xFFC47D2C),
    off = Color(0xFF8C836F),
    row = Color(0xFF363D4D),
)

/**
 * Voxel Study's look, as on the desktop: paper by day, dusk by night (as
 * the phone is set), square frames with a dark line and a hard shadow,
 * and its pixel font. No-Game's (src/nogame) has the same names.
 */
object Skin {
    /** Night: the phone's dark theme. */
    var dark by mutableStateOf(false)

    val paper get() = if (dark) NIGHT else DAY
    val look get() = paper.look

    val rPanel = 0.dp
    val rTile = 0.dp
    val rControl = 0.dp
    val rSmall = 0.dp
    const val square = true

    /** The timer screen's side margins. */
    val sessionPad = 16.dp
    /** Home's date ("Mon, Dec 21"). */
    const val datePattern = "EEEMMMd"

    // One weight, named for each asked for: nothing is thickened.
    val sans = FontFamily(
        Font(R.font.geist_pixel, FontWeight.Normal),
        Font(R.font.geist_pixel, FontWeight.Medium),
        Font(R.font.geist_pixel, FontWeight.SemiBold),
        Font(R.font.geist_pixel, FontWeight.Bold),
    )
    val mono = sans
}

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    Skin.dark = isSystemInDarkTheme()
    val base = if (Skin.dark) darkColorScheme() else lightColorScheme()
    fun TextStyle.pixel() = copy(fontFamily = Skin.sans)
    val t = Typography()
    MaterialTheme(
        colorScheme = base.copy(
            primary = NG.accentInk,
            onPrimary = NG.onAccent,
            primaryContainer = NG.accent,
            onPrimaryContainer = NG.onAccent,
            secondaryContainer = NG.accent,
            onSecondaryContainer = NG.onAccent,
            background = NG.ground,
            onBackground = NG.ink,
            surface = NG.panel,
            onSurface = NG.ink,
            onSurfaceVariant = NG.muted,
            surfaceTint = NG.panel,
            surfaceContainerLowest = NG.panel,
            surfaceContainerLow = NG.panel,
            surfaceContainer = NG.panel,
            surfaceContainerHigh = NG.panel,
            surfaceContainerHighest = NG.panel,
            outline = Skin.paper.boxEdge,
            outlineVariant = NG.stroke,
            error = NG.emberInk,
        ),
        shapes = RoundedCornerShape(0.dp).let { Shapes(it, it, it, it, it) },
        typography = Typography(
            t.displayLarge.pixel(), t.displayMedium.pixel(), t.displaySmall.pixel(),
            t.headlineLarge.pixel(), t.headlineMedium.pixel(), t.headlineSmall.pixel(),
            t.titleLarge.pixel(), t.titleMedium.pixel(), t.titleSmall.pixel(),
            t.bodyLarge.pixel(), t.bodyMedium.pixel(), t.bodySmall.pixel(),
            t.labelLarge.pixel(), t.labelMedium.pixel(), t.labelSmall.pixel(),
        ),
        content = content,
    )
}

/** The ground: plain paper. */
@Composable
fun Ground(content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize().background(NG.ground)) { content() }
}

/** The hard shadow of a frame, by its depth. */
fun Modifier.hardShadow(depth: Dp = 3.dp): Modifier = drawBehind {
    drawRect(Skin.paper.shade, Offset(depth.toPx(), depth.toPx()), size)
}

/** The card's own drawing: Voxel Study's frame. */
fun Modifier.panel(@Suppress("UNUSED_PARAMETER") r: Dp = NG.rPanel): Modifier =
    hardShadow().background(NG.panel).border(2.dp, Skin.paper.edge)

private val BUTTON_PADDING = PaddingValues(horizontal = 16.dp, vertical = 8.dp)

@Composable
private fun PixelButton(
    onClick: () -> Unit,
    modifier: Modifier,
    enabled: Boolean,
    padding: PaddingValues,
    fill: Color,
    edge: Color,
    ink: Color,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier.heightIn(min = 48.dp)
            .then(if (enabled) Modifier.hardShadow(2.dp) else Modifier)
            .background(fill)
            .border(2.dp, edge)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(padding),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        CompositionLocalProvider(LocalContentColor provides ink) { content() }
    }
}

/** A filled button: the one thing to do. */
@Composable
fun SolidButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = BUTTON_PADDING,
    content: @Composable RowScope.() -> Unit,
) = PixelButton(
    onClick, modifier, enabled, contentPadding,
    if (enabled) NG.accent else Skin.paper.off, if (enabled) Skin.paper.accentEdge else Skin.paper.off, NG.onAccent, content,
)

/** A framed button: the others. */
@Composable
fun LineButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = BUTTON_PADDING,
    content: @Composable RowScope.() -> Unit,
) = PixelButton(onClick, modifier, enabled, contentPadding, NG.panel, if (enabled) Skin.paper.edge else NG.stroke, NG.ink, content)

/** A task's box, to tick. */
@Composable
fun TickBox(checked: Boolean, onCheckedChange: (Boolean) -> Unit, modifier: Modifier = Modifier) {
    Box(
        modifier.size(48.dp).toggleable(checked, role = Role.Checkbox, onValueChange = onCheckedChange),
        contentAlignment = Alignment.Center,
    ) {
        Box(Modifier.size(20.dp).background(NG.panel).border(2.dp, Skin.paper.boxEdge), contentAlignment = Alignment.Center) {
            if (checked) Box(Modifier.size(10.dp).background(NG.breakFill))
        }
    }
}

/** A setting's switch (its row is what's tapped). */
@Composable
fun SwitchMark(on: Boolean) {
    Box(
        Modifier.size(46.dp, 26.dp).background(if (on) NG.breakFill else NG.panel).border(2.dp, Skin.paper.boxEdge),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(Modifier.offset(x = if (on) 24.dp else 5.dp).size(16.dp).background(if (on) NG.panel else NG.muted))
    }
}

/** The tabs along the bottom: each its name and icon, the one shown framed. */
@Composable
fun TabBar(tabs: List<Pair<String, Int>>, selected: Int, pick: (Int) -> Unit) {
    Column(Modifier.fillMaxWidth()) {
        Box(Modifier.fillMaxWidth().height(2.dp).background(Skin.paper.edge))
        Row(Modifier.fillMaxWidth().selectableGroup().padding(horizontal = 6.dp)) {
            tabs.forEachIndexed { i, (label, icon) ->
                val on = selected == i
                Column(
                    Modifier.weight(1f).selectable(selected = on, role = Role.Tab) { pick(i) }.padding(top = 8.dp, bottom = 6.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Box(
                        Modifier.size(34.dp, 30.dp)
                            .then(if (on) Modifier.background(NG.panel).border(2.dp, NG.accent) else Modifier),
                        contentAlignment = Alignment.Center,
                    ) { Icon(painterResource(icon), null, tint = if (on) NG.ink else NG.muted, modifier = Modifier.size(22.dp)) }
                    Text(label, style = NG.caption.copy(color = if (on) NG.ink else NG.muted), maxLines = 1, modifier = Modifier.padding(top = 3.dp))
                }
            }
        }
    }
}

/** A tab's top: its title (on Home, the date beside it), the sync status, and Settings. */
@Composable
fun TopRow(title: String, date: String?, openSettings: () -> Unit, status: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(start = 18.dp, end = 12.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.weight(1f)) {
            Text(title, style = NG.heading.copy(fontSize = 22.sp), modifier = Modifier.alignByBaseline(), maxLines = 1)
            if (date != null) {
                Spacer(Modifier.width(8.dp))
                Text(date, style = NG.small, modifier = Modifier.alignByBaseline(), maxLines = 1)
            }
        }
        status()
        val settings = stringResource(R.string.settings)
        Box(
            Modifier.size(48.dp).clickable(role = Role.Button, onClick = openSettings).semantics { contentDescription = settings },
            contentAlignment = Alignment.Center,
        ) {
            Box(Modifier.size(38.dp, 34.dp).panel(), contentAlignment = Alignment.Center) {
                Icon(painterResource(R.drawable.ic_settings), null, tint = NG.ink, modifier = Modifier.size(22.dp))
            }
        }
    }
}

/** Settings only this look has: the villager. */
@Composable
fun SkinSettings(prefs: Prefs) {
    val s by prefs.settings.collectAsState()
    Panel(Modifier.fillMaxWidth()) {
        Heading(stringResource(R.string.villager))
        Toggle(stringResource(R.string.villager_show), stringResource(R.string.villager_show_hint), s.showVillager) { v ->
            prefs.update { it.copy(showVillager = v) }
        }
        if (s.showVillager) {
            Toggle(stringResource(R.string.villager_move), stringResource(R.string.villager_move_hint), s.moveVillager) { v ->
                prefs.update { it.copy(moveVillager = v) }
            }
        }
    }
}
