package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.TaskItem
import app.nogame.TimerState
import app.nogame.TodayState
import kotlinx.coroutines.delay

/** Home: today's numbers, then the timer, then today's tasks. */
@Composable
fun HomeScreen(repo: Repo) {
    val today by repo.today.collectAsState()
    val timer by repo.timer.collectAsState()
    val tasks by repo.tasks.collectAsState()
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        TodayPanel(today)
        TimerPanel(timer, repo)
        TasksPanel(tasks, timer.taskId, repo)
        Spacer(Modifier.heightIn(min = 8.dp))
    }
}

@Composable
private fun TodayPanel(t: TodayState) {
    Panel(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}) {
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            // Focus against the goal: the tile fills amber as it's reached.
            val frac = if (t.goalSec > 0) (t.focusSec.toFloat() / t.goalSec).coerceIn(0f, 1f) else 0f
            Box(Modifier.weight(1f)) {
                Box(
                    Modifier.matchParentSize().padding(2.dp),
                ) {
                    Box(Modifier.fillMaxHeight().fillMaxWidth(frac).background(Color(0x6BBF881E), RoundedCornerShape(6.dp)))
                }
                Tile(Modifier.fillMaxWidth()) {
                    Stat(hm(t.focusSec), NG.ink)
                    Text("of ${hm(t.goalSec)} goal", style = NG.caption.copy(color = Color(0xFFD9D5CF)))
                }
            }
            Tile(Modifier.weight(1f)) { Stat("${t.pomodoros}", NG.focusInk); Text("pomodoros", style = NG.caption) }
            Tile(Modifier.weight(1f)) { Stat("${t.streak}", NG.focusInk); Text("day streak", style = NG.caption) }
            Tile(Modifier.weight(1f)) { Stat("${t.tasksDone}/${t.tasksTotal}", NG.breakInk); Text("tasks done", style = NG.caption) }
        }
        Row(Modifier.padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(painterResource(R.drawable.ic_phone), null, tint = NG.muted, modifier = Modifier.size(14.dp))
            Spacer(Modifier.width(8.dp))
            val desk = if (t.desktopSec > 0) " · Desktop ${hm(t.desktopSec)}" else ""
            val top = if (t.topApp.isNotEmpty()) " · most: ${t.topApp} ${hm(t.topAppSec)}" else ""
            Text("Phone ${hm(t.phoneSec)}$desk$top", style = NG.small)
        }
    }
}

@Composable
private fun Stat(text: String, color: Color) {
    Text(text, style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 17.sp, color = color))
}

@Composable
private fun TimerPanel(t: TimerState, repo: Repo) {
    // While a phase runs, the time is read again every second.
    LaunchedEffect(t.running) {
        while (t.running) {
            delay(1000)
            repo.refreshTimer()
        }
    }
    val breakPhase = t.phase == "short_break" || t.phase == "long_break"
    val edge = when {
        !t.active -> NG.stroke
        t.paused -> NG.muted
        breakPhase -> NG.breakInk
        else -> NG.focusInk
    }
    Panel(Modifier.fillMaxWidth()) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            val step = when (t.phase) {
                "focus" -> if (t.mode == "flow") "FOCUS" else "FOCUS · ${minOf(t.cycle + 1, t.longEvery)} OF ${t.longEvery}"
                "short_break" -> "SHORT BREAK"
                "long_break" -> "LONG BREAK"
                else -> if (t.mode == "flow") "FLOW" else "POMODORO"
            }
            Text(
                if (t.paused) "$step · PAUSED" else step,
                style = NG.heading.copy(fontSize = 13.sp, letterSpacing = 2.sp, color = if (t.active) edge else NG.muted),
            )
            val time = when {
                !t.active -> clock(t.nextMs)
                t.mode == "flow" && t.phase == "focus" -> clock(t.elapsedMs)
                else -> clock(t.remainingMs)
            }
            Text(time, style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.Bold, fontSize = 64.sp))
            if (t.taskTitle.isNotEmpty()) Text(t.taskTitle, style = NG.small)
            if (!t.active) {
                val next = if (t.next == "focus") "focus session ${minOf(t.cycle + 1, t.longEvery)} of ${t.longEvery}" else t.next.replace('_', ' ')
                Text("Next: $next", style = NG.small.copy(color = NG.ink, fontWeight = FontWeight.SemiBold))
                Text("Lengths are set on the desktop", style = NG.caption)
            }
            Spacer(Modifier.heightIn(min = 8.dp))
            if (!t.active) {
                Button(
                    onClick = { repo.command("start") },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                    shape = RoundedCornerShape(9.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                ) {
                    Icon(painterResource(R.drawable.ic_play), null, modifier = Modifier.size(14.dp))
                    Spacer(Modifier.width(8.dp))
                    Text("START SESSION", style = NG.body.copy(fontWeight = FontWeight.SemiBold, letterSpacing = 0.6.sp))
                }
            } else {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        onClick = { repo.command(if (t.paused) "resume" else "pause") },
                        modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                        shape = RoundedCornerShape(9.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                    ) {
                        Icon(painterResource(if (t.paused) R.drawable.ic_play else R.drawable.ic_pause), null, modifier = Modifier.size(14.dp))
                        Spacer(Modifier.width(8.dp))
                        Text(if (t.paused) "RESUME" else "PAUSE", style = NG.body.copy(fontWeight = FontWeight.SemiBold))
                    }
                    OutlinedButton(
                        onClick = { repo.command("stop") },
                        modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                        shape = RoundedCornerShape(9.dp),
                    ) {
                        Icon(painterResource(R.drawable.ic_stop), null, tint = NG.ink, modifier = Modifier.size(14.dp))
                        Spacer(Modifier.width(8.dp))
                        Text("STOP", style = NG.body.copy(fontWeight = FontWeight.SemiBold))
                    }
                }
            }
        }
    }
}

@Composable
private fun TasksPanel(tasks: List<TaskItem>, activeTask: Long, repo: Repo) {
    var text by remember { mutableStateOf("") }
    Panel(Modifier.fillMaxWidth()) {
        Heading("Tasks", Modifier.padding(bottom = 4.dp))
        if (tasks.isEmpty()) Text("Nothing for today yet.", style = NG.small, modifier = Modifier.padding(vertical = 8.dp))
        for (t in tasks) {
            Row(Modifier.fillMaxWidth().heightIn(min = 44.dp), verticalAlignment = Alignment.CenterVertically) {
                Checkbox(
                    checked = t.done,
                    onCheckedChange = { repo.setTaskDone(t.id, it) },
                    colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted),
                )
                Text(
                    t.title,
                    style = NG.body.copy(
                        color = if (t.done) NG.muted else NG.ink,
                        textDecoration = if (t.done) TextDecoration.LineThrough else null,
                    ),
                    modifier = Modifier.weight(1f),
                )
                if (t.due.isNotEmpty()) Text(t.due, style = NG.caption.copy(color = if (t.late) NG.emberInk else NG.muted))
                if (t.id == activeTask) {
                    Spacer(Modifier.width(8.dp))
                    Box(Modifier.size(10.dp).background(NG.focusInk, RoundedCornerShape(5.dp)).semantics { contentDescription = "Active task" })
                }
            }
        }
        OutlinedTextField(
            value = text,
            onValueChange = { text = it },
            placeholder = { Text("Add a task", style = NG.small) },
            singleLine = true,
            textStyle = NG.body,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = {
                if (text.isNotBlank()) {
                    repo.addTask(text.trim())
                    text = ""
                }
            }),
            colors = OutlinedTextFieldDefaults.colors(focusedBorderColor = NG.accent, unfocusedBorderColor = NG.stroke, cursorColor = NG.accent),
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
        )
    }
}
