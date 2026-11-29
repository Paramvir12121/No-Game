package app.nogame.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Repo
import app.nogame.StatsDay
import app.nogame.StatsView
import app.nogame.UsageState
import java.text.SimpleDateFormat
import java.util.Locale

/**
 * Stats: focus today against the goal, then this week and all along; a
 * grid of the last weeks' focus and one of the phone's use, a day a
 * square; when in the week and day you focus; then screen time, the
 * phone's and the computer's.
 */
@Composable
fun StatsScreen(repo: Repo) {
    val today by repo.today.collectAsState()
    val synced by repo.synced.collectAsState()
    val desktop by repo.desktop.collectAsState()
    val view = rememberLoaded(StatsView(), today, synced) { repo.stats() }
    var period by rememberSaveable { mutableIntStateOf(0) }
    val days = listOf(1, 7, 30)[period]
    val usage = rememberLoaded(UsageState(), days, today) { repo.usage(days) }
    val computer = rememberLoaded<UsageState?>(null, days, today, desktop, synced) { if (desktop.paired) repo.desktopUsage(days) else null }
    SyncOnPull(repo) {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Overview(view, today.pickups)
            Panel(Modifier.fillMaxWidth()) {
                SectionTitle("Focus", summary = "last ${view.days.size / 7 + if (view.days.size % 7 > 0) 1 else 0} weeks")
                DayGrid(view.days, NG.focus, "focus", describe = { d ->
                    if (d.focusSec == 0) "no focus" else "${hm(d.focusSec)} focus, ${d.pomodoros} pomodoro${if (d.pomodoros == 1) "" else "s"}"
                }) { it.focusSec }
            }
            Panel(Modifier.fillMaxWidth()) {
                SectionTitle("Phone activity", summary = "screen time a day")
                DayGrid(view.days, NG.phone, "phone use", describe = { d ->
                    val pick = if (d.pickups > 0) ", picked up ${d.pickups} time${if (d.pickups == 1) "" else "s"} during focus" else ""
                    "${hm(d.phoneSec)} on the phone$pick"
                }) { it.phoneSec }
            }
            Panel(Modifier.fillMaxWidth()) {
                SectionTitle("When you focus", summary = "by weekday and hour")
                HourGrid(view.hours)
            }
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                SectionTitle("Screen time")
                SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
                    listOf("Today", "Week", "Month").forEachIndexed { i, label ->
                        SegmentedButton(
                            selected = period == i,
                            onClick = { period = i },
                            shape = SegmentedButtonDefaults.itemShape(i, 3),
                            colors = SegmentedButtonDefaults.colors(activeContainerColor = NG.accent, activeContentColor = NG.ink),
                        ) { Text(label, style = NG.small.copy(color = NG.ink)) }
                    }
                }
                UsagePanel("Phone", "Most used on this phone", "No app use counted yet. It's read about every hour.", usage, days)
                if (computer != null) {
                    UsagePanel(
                        "Computer",
                        "Most used on ${desktop.name.ifEmpty { "your computer" }}",
                        "Nothing from your computer yet. It comes with each sync; app tracking must be on there.",
                        computer,
                        days,
                    )
                }
            }
            Spacer(Modifier.height(8.dp))
        }
    }
}

private val dayIn = SimpleDateFormat("yyyy-MM-dd", Locale.US)
/** "Tue 12 Nov" for "2026-11-12", in the phone's language as it is now. */
private fun dayName(day: String): String = try {
    SimpleDateFormat("EEE d MMM", Locale.getDefault()).format(dayIn.parse(day)!!)
} catch (e: Exception) {
    day
}

/** Today against the goal, the streak, and the totals. */
@Composable
private fun Overview(v: StatsView, pickupsToday: Int) {
    Panel(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.Bottom) {
            Column(Modifier.weight(1f)) {
                Text("Focus today", style = NG.small)
                Text(hm(v.todayFocusSec), style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 34.sp, color = NG.focusInk))
            }
            Column(horizontalAlignment = Alignment.End) {
                Text("${v.streak}", style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 22.sp))
                Text("day streak", style = NG.caption)
            }
        }
        if (v.goalSec > 0) {
            val frac = (v.todayFocusSec.toFloat() / v.goalSec).coerceIn(0f, 1f)
            Box(Modifier.fillMaxWidth().padding(top = 10.dp).height(6.dp).background(NG.stroke, RoundedCornerShape(3.dp))) {
                Box(Modifier.fillMaxWidth(frac).height(6.dp).background(NG.focus, RoundedCornerShape(3.dp)))
            }
            val left = v.goalSec - v.todayFocusSec
            Text(
                if (left <= 0) "Goal of ${hm(v.goalSec)} reached" else "${hm(left)} to your ${hm(v.goalSec)} goal",
                style = NG.caption,
                modifier = Modifier.padding(top = 6.dp),
            )
        }
        // Labels may take two lines (a big font size, a narrow phone): tiles keep one height.
        Row(Modifier.fillMaxWidth().padding(top = 14.dp).height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Figure(Modifier.weight(1f), hm(v.weekFocusSec), "last 7 days")
            Figure(Modifier.weight(1f), hm(v.totalFocusSec), "all time")
            Figure(Modifier.weight(1f), "${v.totalPomodoros}", "pomodoros")
            Figure(Modifier.weight(1f), "$pickupsToday", "pickups today", if (pickupsToday > 0) NG.emberInk else NG.ink)
        }
        if (v.bestDaySec > 0) {
            Text("Best day: ${dayName(v.bestDay)}, ${hm(v.bestDaySec)}", style = NG.caption, modifier = Modifier.padding(top = 10.dp))
        }
    }
}

@Composable
private fun Figure(modifier: Modifier, value: String, label: String, color: Color = NG.ink) {
    Tile(modifier.fillMaxHeight().semantics(mergeDescendants = true) {}) {
        Text(value, style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 16.sp, color = color), maxLines = 1)
        Text(label, style = NG.caption, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** The colour of a square: none, or one of four steps up to the busiest day. */
private fun step(v: Int, top: Int, base: Color): Color = when {
    v <= 0 || top <= 0 -> NG.tile
    else -> base.copy(alpha = 0.25f + 0.75f * (kotlin.math.ceil(4f * v / top) / 4f).coerceIn(0.25f, 1f))
}

/**
 * A square a day, a column a week (Monday at the top), coloured by value
 * against the busiest day; a tap names the day and its numbers.
 */
@Composable
private fun DayGrid(days: List<StatsDay>, base: Color, what: String, describe: (StatsDay) -> String, value: (StatsDay) -> Int) {
    if (days.isEmpty()) {
        EmptyHint("Nothing yet", "Each day you use No-Game fills a square here.")
        return
    }
    var picked by remember(days) { mutableIntStateOf(days.size - 1) }
    val weeks = (days.size + 6) / 7
    val top = days.maxOf(value)
    val labels = listOf("M", "", "W", "", "F", "", "S")
    Row(Modifier.fillMaxWidth()) {
        // The weekdays, a row each, as tall as the squares.
        Column(Modifier.padding(end = 6.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            for (l in labels) {
                Box(Modifier.height(15.dp).width(12.dp), contentAlignment = Alignment.CenterStart) {
                    Text(l, style = NG.caption.copy(fontSize = 10.sp))
                }
            }
        }
        Box(Modifier.weight(1f)) {
            Canvas(
                Modifier.fillMaxWidth().height(((7 * 15) + 6 * 3).dp)
                    .pointerInput(days) {
                        detectTapGestures { at ->
                            val gap = 3.dp.toPx()
                            val cell = (size.width - gap * (weeks - 1)) / weeks
                            val col = (at.x / (cell + gap)).toInt().coerceIn(0, weeks - 1)
                            val row = (at.y / (size.height / 7f)).toInt().coerceIn(0, 6)
                            val i = col * 7 + row
                            if (i < days.size) picked = i
                        }
                    }
                    .semantics { contentDescription = "Grid of $what by day; tap a day for its numbers" },
            ) {
                val gap = 3.dp.toPx()
                val cellW = (size.width - gap * (weeks - 1)) / weeks
                val cellH = (size.height - gap * 6) / 7
                val side = minOf(cellW, cellH)
                for ((i, d) in days.withIndex()) {
                    val x = (i / 7) * (cellW + gap)
                    val y = (i % 7) * (cellH + gap)
                    drawRoundRect(step(value(d), top, base), Offset(x, y), Size(cellW, cellH), CornerRadius(side * 0.22f))
                    if (i == picked) {
                        drawRoundRect(NG.ink, Offset(x, y), Size(cellW, cellH), CornerRadius(side * 0.22f), style = Stroke(1.5.dp.toPx()))
                    }
                }
            }
        }
    }
    Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        val d = days.getOrNull(picked)
        Text(
            if (d == null) "" else "${dayName(d.day)}: ${describe(d)}",
            style = NG.small.copy(color = NG.ink),
            maxLines = 2,
            modifier = Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
        )
        Legend(base)
    }
}

@Composable
private fun Legend(base: Color) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 8.dp)) {
        Text("Less", style = NG.caption)
        for (s in listOf(0, 1, 2, 3, 4)) {
            Box(
                Modifier.padding(horizontal = 1.5.dp).size(10.dp)
                    .background(if (s == 0) NG.tile else base.copy(alpha = 0.25f + 0.75f * s / 4f), RoundedCornerShape(2.dp)),
            )
        }
        Text("More", style = NG.caption)
    }
}

/** Focus by weekday (rows) and hour (columns): when in the week you focus. */
@Composable
private fun HourGrid(hours: List<List<Int>>) {
    if (hours.size != 7 || hours.all { r -> r.all { it == 0 } }) {
        EmptyHint("Nothing yet", "Once you've focused a few times, this shows the hours you do it most.")
        return
    }
    val top = hours.maxOf { r -> r.max() }
    val names = listOf("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun")
    // The busiest hour, in words, for screen readers and at a glance.
    var bestDay = 0
    var bestHour = 0
    for (d in 0 until 7) for (h in 0 until 24) if (hours[d][h] > hours[bestDay][bestHour]) { bestDay = d; bestHour = h }
    Column(Modifier.semantics(mergeDescendants = true) { contentDescription = "Most focus on ${names[bestDay]} around ${bestHour}:00" }) {
        for (d in 0 until 7) {
            Row(Modifier.fillMaxWidth().padding(vertical = 1.5.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(names[d], style = NG.caption, modifier = Modifier.width(32.dp))
                Canvas(Modifier.weight(1f).height(12.dp)) {
                    val gap = 2.dp.toPx()
                    val w = (size.width - gap * 23) / 24
                    for (h in 0 until 24) {
                        drawRoundRect(step(hours[d][h], top, NG.focus), Offset(h * (w + gap), 0f), Size(w, size.height), CornerRadius(2.dp.toPx()))
                    }
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(start = 32.dp, top = 4.dp)) {
            for (label in listOf("0", "6", "12", "18")) Text(label, style = NG.caption, modifier = Modifier.weight(1f))
        }
        Text("Most focus: ${names[bestDay]} around ${bestHour}:00", style = NG.small.copy(color = NG.ink), modifier = Modifier.padding(top = 8.dp))
    }
}

/** A device's screen time: the total, a bar a day, its most used apps. */
@Composable
private fun UsagePanel(title: String, mostTitle: String, empty: String, usage: UsageState, days: Int) {
    Panel(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Heading(title, Modifier.weight(1f))
            Text(hm(usage.totalSec), style = NG.heading.copy(fontSize = 22.sp))
        }
        if (days > 1 && usage.days.isNotEmpty()) {
            // A bar per day, the most used day full height.
            val top = usage.days.maxOf { it.sec }.coerceAtLeast(1)
            Row(
                Modifier.fillMaxWidth().height(64.dp).padding(top = 10.dp),
                horizontalArrangement = Arrangement.spacedBy(2.dp),
                verticalAlignment = Alignment.Bottom,
            ) {
                for (d in usage.days) {
                    Box(
                        Modifier.weight(1f).fillMaxWidth()
                            .height((54 * d.sec / top).coerceAtLeast(2).dp)
                            .background(NG.muted, RoundedCornerShape(2.dp)),
                    )
                }
            }
        }
        Text(mostTitle, style = NG.small, modifier = Modifier.padding(top = 10.dp, bottom = 6.dp))
        if (usage.apps.isEmpty()) {
            Text(empty, style = NG.small)
        }
        val most = usage.apps.firstOrNull()?.sec?.coerceAtLeast(1) ?: 1
        for (a in usage.apps.take(8)) {
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(a.label, style = NG.body.copy(fontSize = 13.sp), maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.width(104.dp))
                Box(Modifier.weight(1f).padding(horizontal = 8.dp)) {
                    Box(Modifier.fillMaxWidth(a.sec.toFloat() / most).height(8.dp).background(NG.muted, RoundedCornerShape(4.dp)))
                }
                Text(hm(a.sec), style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.SemiBold, fontSize = 12.sp))
            }
        }
    }
}
