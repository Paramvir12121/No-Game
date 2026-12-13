package app.nogame.ui

import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.CalDay
import app.nogame.R
import app.nogame.Repo
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale

/**
 * The calendar: a day, or a week, hour by hour. Focus sessions and breaks
 * (both devices), the desktop's blocking schedules behind them, and the
 * to-dos due, at their time. A tap on a to-do opens it; on a day of the
 * week, that day.
 */
@Composable
fun CalendarScreen(repo: Repo) {
    var week by rememberSaveable { mutableStateOf(false) }
    var dayMs by rememberSaveable { mutableLongStateOf(startOfDay(System.currentTimeMillis())) }
    var editing by rememberSaveable { mutableLongStateOf(0L) }
    val synced by repo.synced.collectAsState()
    val tasks by repo.tasks.collectAsState()

    val days = if (week) weekOf(dayMs) else listOf(dayMs)
    val keys = days.map { dayKey(it) }
    val data = rememberLoaded<List<CalDay>?>(null, keys, synced, tasks) { keys.map { repo.calendar(it) } }

    fun move(step: Int) {
        dayMs = Calendar.getInstance().apply {
            timeInMillis = dayMs
            add(Calendar.DAY_OF_MONTH, if (week) 7 * step else step)
        }.timeInMillis
    }
    val today = startOfDay(System.currentTimeMillis())
    val showsToday = today in days

    Column(Modifier.fillMaxSize().padding(horizontal = 16.dp, vertical = 8.dp)) {
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
            listOf(stringResource(R.string.cal_day) to false, stringResource(R.string.cal_week) to true).forEachIndexed { i, (label, isWeek) ->
                SegmentedButton(
                    selected = week == isWeek,
                    onClick = { week = isWeek },
                    shape = SegmentedButtonDefaults.itemShape(i, 2),
                    colors = SegmentedButtonDefaults.colors(activeContainerColor = NG.accent, activeContentColor = NG.ink),
                ) { Text(label, style = NG.small.copy(color = NG.ink)) }
            }
        }
        Row(Modifier.fillMaxWidth().padding(top = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = { move(-1) }) {
                Icon(painterResource(R.drawable.ic_back), if (week) stringResource(R.string.cal_week_before) else stringResource(R.string.cal_day_before), tint = NG.ink)
            }
            Text(
                if (week) weekTitle(days) else SimpleDateFormat("EEEE d MMMM", currentLocale()).format(Date(dayMs)),
                style = NG.body.copy(fontWeight = FontWeight.SemiBold),
                modifier = Modifier.weight(1f).semantics { heading() },
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!showsToday) {
                TextButton(onClick = { dayMs = today }, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(stringResource(R.string.today), style = NG.small.copy(color = NG.accentInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            IconButton(onClick = { move(1) }) {
                Icon(
                    painterResource(R.drawable.ic_back),
                    if (week) stringResource(R.string.cal_week_after) else stringResource(R.string.cal_day_after),
                    tint = NG.ink,
                    modifier = Modifier.size(24.dp).graphicsLayer { scaleX = -1f },
                )
            }
        }
        Legend()
        Timeline(
            days = days,
            data = data,
            hourHeight = if (week) 40.dp else 56.dp,
            detailed = !week,
            onDay = { dayMs = it; week = false },
            onTask = { editing = it },
            onSession = { repo.notify(it) },
        )
    }
    if (editing != 0L) EditTaskSheet(repo, editing) { editing = 0L }
}

@Composable
private fun Legend() {
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Key(NG.focus, stringResource(R.string.step_focus))
        Key(NG.breakFill, stringResource(R.string.cal_break))
        Key(BLOCKING.copy(alpha = 0.6f), stringResource(R.string.cal_blocking))
        Key(NG.accentInk, stringResource(R.string.cal_due))
    }
}

@Composable
private fun Key(color: Color, label: String) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(10.dp).background(color, RoundedCornerShape(3.dp)))
        Spacer(Modifier.width(5.dp))
        Text(label, style = NG.caption)
    }
}

private val BLOCKING = Color(0xFFBD413D)

/**
 * The hours of the days shown, side by side: the blocking schedules as
 * bands, the sessions as blocks, the to-dos due as markers, and now as a
 * line. Scrolled to the morning (or to now, today).
 */
@Composable
private fun Timeline(
    days: List<Long>,
    data: List<CalDay>?,
    hourHeight: Dp,
    detailed: Boolean,
    onDay: (Long) -> Unit,
    onTask: (Long) -> Unit,
    onSession: (String) -> Unit,
) {
    val scroll = rememberScrollState()
    val density = LocalDensity.current
    val now = System.currentTimeMillis()
    val today = startOfDay(now)
    LaunchedEffect(days.first(), hourHeight) {
        val hour = if (today in days) (Calendar.getInstance().get(Calendar.HOUR_OF_DAY) - 1).coerceAtLeast(0) else 7
        scroll.scrollTo(with(density) { (hourHeight * hour).roundToPx() })
    }
    val gutter = 40.dp
    Column(Modifier.fillMaxSize()) {
        if (days.size > 1) {
            // The days' names, a tap to see one.
            Row(Modifier.fillMaxWidth().padding(start = gutter)) {
                for (d in days) {
                    val isToday = d == today
                    Column(
                        Modifier.weight(1f).heightIn(min = 48.dp).clickable(onClickLabel = stringResource(R.string.cal_show_day)) { onDay(d) }
                            .background(if (isToday) NG.accent.copy(alpha = 0.3f) else Color.Transparent, RoundedCornerShape(NG.rSmall)),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        Text(SimpleDateFormat("EEE", currentLocale()).format(Date(d)), style = NG.caption)
                        Text(SimpleDateFormat("d", currentLocale()).format(Date(d)), style = NG.body.copy(fontWeight = FontWeight.SemiBold))
                    }
                }
            }
        }
        // On the page itself, no card: the hour lines are enough.
        Column(Modifier.fillMaxWidth().weight(1f).padding(top = 6.dp)) {
            Row(Modifier.fillMaxWidth().verticalScroll(scroll)) {
                Column(Modifier.width(gutter)) {
                    for (h in 0 until 24) {
                        Box(Modifier.height(hourHeight)) {
                            Text("%02d:00".format(h), style = NG.caption.copy(fontSize = 10.sp))
                        }
                    }
                }
                for ((i, d) in days.withIndex()) {
                    DayColumn(
                        day = d,
                        data = data?.getOrNull(i),
                        hourHeight = hourHeight,
                        detailed = detailed,
                        now = if (d == today) now else null,
                        onTask = onTask,
                        onSession = onSession,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

@Composable
private fun DayColumn(
    day: Long,
    data: CalDay?,
    hourHeight: Dp,
    detailed: Boolean,
    now: Long?,
    onTask: (Long) -> Unit,
    onSession: (String) -> Unit,
    modifier: Modifier,
) {
    fun y(min: Float): Dp = hourHeight * (min / 60f)
    val clock = SimpleDateFormat("HH:mm", currentLocale())
    Box(modifier.height(hourHeight * 24).padding(horizontal = 1.dp)) {
        // The hour lines.
        Canvas(Modifier.fillMaxSize()) {
            val step = hourHeight.toPx()
            for (h in 0..24) {
                drawLine(NG.stroke, Offset(0f, h * step), Offset(size.width, h * step), strokeWidth = 1f)
            }
        }
        if (data != null) {
            for (b in data.blocks) {
                val top = b.startMin.toFloat()
                val bottom = b.endMin.coerceAtMost(24 * 60).toFloat()
                val blockWords = stringResource(R.string.cal_blocking_what, b.title)
                Box(
                    Modifier.offset(y = y(top)).height(y(bottom - top)).fillMaxWidth()
                        .background(BLOCKING.copy(alpha = 0.16f), RoundedCornerShape(4.dp))
                        .semantics { contentDescription = blockWords },
                ) {
                    if (detailed) {
                        Text(
                            stringResource(R.string.cal_blocking_band, b.title),
                            style = NG.caption.copy(color = Color(0xFFF2A49C)),
                            modifier = Modifier.align(Alignment.TopEnd).padding(4.dp),
                            maxLines = 1,
                        )
                    }
                }
            }
            for (s in data.sessions) {
                val top = ((s.start - day) / 60_000f).coerceIn(0f, 24 * 60f)
                val bottom = ((s.end - day) / 60_000f).coerceIn(0f, 24 * 60f)
                if (bottom <= top) continue
                val focus = s.kind == "focus"
                val what = when (s.kind) {
                    "focus" -> stringResource(R.string.step_focus)
                    "long_break" -> stringResource(R.string.step_long_break)
                    else -> stringResource(R.string.step_short_break)
                }
                val where = s.device.ifEmpty { stringResource(R.string.this_phone) }
                val words = buildString {
                    append(what)
                    if (s.task.isNotEmpty()) append(" · ").append(s.task)
                    append(", ").append(clock.format(Date(s.start))).append("–").append(clock.format(Date(s.end)))
                    append(", ").append(where)
                }
                Box(
                    Modifier.offset(y = y(top)).height(y(bottom - top).coerceAtLeast(3.dp))
                        .fillMaxWidth(if (detailed) 0.72f else 1f)
                        .background((if (focus) NG.focus else NG.breakFill).copy(alpha = 0.85f), RoundedCornerShape(5.dp))
                        .clickable(onClickLabel = stringResource(R.string.details)) { onSession(words) }
                        .semantics { contentDescription = words },
                ) {
                    if (detailed && y(bottom - top) >= 20.dp) {
                        Text(
                            if (s.task.isNotEmpty()) "$what · ${s.task}" else what,
                            style = NG.caption.copy(color = Color(0xFF14110A), fontWeight = FontWeight.SemiBold),
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
            for (t in data.due) {
                val at = ((t.at - day) / 60_000f).coerceIn(0f, 24 * 60f - 10f)
                val dueWords = stringResource(R.string.cal_due_what, t.title, clock.format(Date(t.at)))
                Row(
                    Modifier.offset(y = y(at) - 9.dp).fillMaxWidth().heightIn(min = 18.dp)
                        .clickable(onClickLabel = stringResource(R.string.edit)) { onTask(t.id) }
                        .semantics(mergeDescendants = true) { contentDescription = dueWords },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.End,
                ) {
                    if (detailed) {
                        Text(
                            t.title,
                            style = NG.caption.copy(color = NG.accentInk),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false).padding(end = 4.dp),
                        )
                    }
                    Box(Modifier.size(8.dp).background(NG.accentInk, RoundedCornerShape(4.dp)))
                }
            }
        }
        if (now != null) {
            val at = (now - day) / 60_000f
            Box(Modifier.offset(y = y(at)).height(2.dp).fillMaxWidth().background(NG.emberInk))
        }
    }
}

/** The day's start (local midnight) of ms. */
private fun startOfDay(ms: Long): Long = Calendar.getInstance().apply {
    timeInMillis = ms
    set(Calendar.HOUR_OF_DAY, 0)
    set(Calendar.MINUTE, 0)
    set(Calendar.SECOND, 0)
    set(Calendar.MILLISECOND, 0)
}.timeInMillis

/** The week (Monday to Sunday) that holds the day dayMs, each day's start. */
private fun weekOf(dayMs: Long): List<Long> {
    val c = Calendar.getInstance().apply { timeInMillis = startOfDay(dayMs) }
    val back = (c.get(Calendar.DAY_OF_WEEK) + 5) % 7 // Monday: 0
    c.add(Calendar.DAY_OF_MONTH, -back)
    return (0 until 7).map {
        val d = c.timeInMillis
        c.add(Calendar.DAY_OF_MONTH, 1)
        d
    }
}

private fun dayKey(ms: Long): String = SimpleDateFormat("yyyy-MM-dd", Locale.US).format(Date(ms))

/** "30 Nov – 6 Dec". */
private fun weekTitle(days: List<Long>): String {
    val f = SimpleDateFormat("d MMM", Locale.getDefault())
    return f.format(Date(days.first())) + " – " + f.format(Date(days.last()))
}
