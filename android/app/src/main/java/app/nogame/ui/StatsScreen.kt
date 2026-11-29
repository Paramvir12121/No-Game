package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Repo
import app.nogame.UsageState

/**
 * Stats: focus today, and the phone's screen time and its most used apps
 * (today, or the last 7 or 30 days).
 */
@Composable
fun StatsScreen(repo: Repo) {
    val today by repo.today.collectAsState()
    var period by remember { mutableIntStateOf(0) }
    val days = listOf(1, 7, 30)[period]
    // Read again when the period changes, or today's numbers do.
    val desktop by repo.desktop.collectAsState()
    val usage = remember(days, today) {
        try {
            repo.usage(days)
        } catch (e: Exception) {
            UsageState()
        }
    }
    val computer = remember(days, today, desktop) {
        try {
            if (desktop.paired) repo.desktopUsage(days) else null
        } catch (e: Exception) {
            null
        }
    }
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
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
        Panel(Modifier.fillMaxWidth()) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Heading("Focus today", Modifier.weight(1f))
                Text(hm(today.focusSec), style = NG.heading.copy(fontSize = 22.sp, color = NG.focusInk))
            }
            val frac = if (today.goalSec > 0) (today.focusSec.toFloat() / today.goalSec).coerceIn(0f, 1f) else 0f
            Box(Modifier.fillMaxWidth().padding(top = 10.dp).height(10.dp).background(NG.tile, RoundedCornerShape(5.dp))) {
                Box(Modifier.fillMaxWidth(frac).height(10.dp).background(NG.focus, RoundedCornerShape(5.dp)))
            }
            Text("goal ${hm(today.goalSec)}", style = NG.caption, modifier = Modifier.padding(top = 6.dp))
        }
        Panel(Modifier.fillMaxWidth()) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Heading("Pickups during focus", Modifier.weight(1f))
                Text("${today.pickups}", style = NG.heading.copy(fontSize = 22.sp, color = if (today.pickups > 0) NG.emberInk else NG.ink))
            }
            Text(
                if (today.pickups == 0) "Today, the phone stayed down during focus." else "Times the phone was unlocked during focus today.",
                style = NG.caption,
                modifier = Modifier.padding(top = 6.dp),
            )
        }
        UsagePanel("Screen time", "Most used on this phone", "No app use counted yet. It's read about every hour.", usage, days)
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
