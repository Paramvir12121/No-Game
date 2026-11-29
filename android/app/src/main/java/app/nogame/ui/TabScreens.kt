package app.nogame.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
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
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.CalDay
import app.nogame.FullTask
import app.nogame.Note
import app.nogame.NoteItem
import app.nogame.R
import app.nogame.Repo
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale

/** Reads data again when tasks change, or a sync brings something. */
@Composable
private fun <T> rememberData(repo: Repo, extra: Any? = null, read: () -> T): T? {
    val synced by repo.synced.collectAsState()
    val tasks by repo.tasks.collectAsState()
    return remember(synced, tasks, extra) {
        try {
            read()
        } catch (e: Exception) {
            null
        }
    }
}

@Composable
private fun Empty(text: String) {
    Text(text, style = NG.small, modifier = Modifier.padding(vertical = 8.dp))
}

// ---- Tasks

/** Every task, with its subtasks; tick either, add a task. */
@Composable
fun TasksScreen(repo: Repo) {
    val tasks = rememberData(repo) { repo.allTasks() } ?: emptyList()
    var text by remember { mutableStateOf("") }
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Panel(Modifier.fillMaxWidth()) {
            OutlinedTextField(
                value = text,
                onValueChange = { text = it },
                placeholder = { Text("Add a task (\"Essay tomorrow\")", style = NG.small) },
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
                modifier = Modifier.fillMaxWidth(),
            )
            if (tasks.isEmpty()) Empty("No tasks. Add one above, or on your computer.")
            for (t in tasks) TaskRow(t, repo)
        }
    }
}

@Composable
private fun TaskRow(t: FullTask, repo: Repo) {
    val it = t.item
    Column(Modifier.fillMaxWidth().padding(top = 4.dp)) {
        Row(Modifier.fillMaxWidth().heightIn(min = 44.dp), verticalAlignment = Alignment.CenterVertically) {
            Checkbox(
                checked = it.done,
                onCheckedChange = { done -> repo.setTaskDone(it.id, done) },
                colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted),
            )
            Text(
                it.title,
                style = NG.body.copy(
                    color = if (it.done) NG.muted else NG.ink,
                    textDecoration = if (it.done) TextDecoration.LineThrough else null,
                    fontWeight = if (t.priority == 3) FontWeight.SemiBold else FontWeight.Normal,
                ),
                modifier = Modifier.weight(1f),
            )
            if (t.priority == 3) Text("High", style = NG.caption.copy(color = NG.emberInk), modifier = Modifier.padding(end = 8.dp))
            if (it.due.isNotEmpty()) Text(it.due, style = NG.caption.copy(color = if (it.late) NG.emberInk else NG.muted))
        }
        for (s in t.subtasks) {
            Row(Modifier.fillMaxWidth().padding(start = 32.dp).heightIn(min = 40.dp), verticalAlignment = Alignment.CenterVertically) {
                Checkbox(
                    checked = s.done,
                    onCheckedChange = { done -> repo.setSubtaskDone(s.id, done); repo.refreshTasks() },
                    colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted),
                )
                Text(
                    s.title,
                    style = NG.small.copy(
                        color = if (s.done) NG.muted else NG.ink,
                        textDecoration = if (s.done) TextDecoration.LineThrough else null,
                    ),
                )
            }
        }
    }
}

// ---- Calendar

private val dayKey = SimpleDateFormat("yyyy-MM-dd", Locale.US)

/** One day at a time: the desktop's blocks, and the sessions on both devices. */
@Composable
fun CalendarScreen(repo: Repo) {
    var dayMs by rememberSaveable { mutableLongStateOf(System.currentTimeMillis()) }
    val day = dayKey.format(Date(dayMs))
    val cal = rememberData(repo, day) { repo.calendar(day) }
    fun move(days: Int) {
        val c = Calendar.getInstance().apply { timeInMillis = dayMs; add(Calendar.DAY_OF_MONTH, days) }
        dayMs = c.timeInMillis
    }
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = { move(-1) }) { Icon(painterResource(R.drawable.ic_back), "The day before", tint = NG.ink) }
            Text(
                SimpleDateFormat("EEEE, MMMM d", Locale.getDefault()).format(Date(dayMs)),
                style = NG.body.copy(fontWeight = FontWeight.SemiBold),
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = { move(1) }) {
                // The back arrow, mirrored.
                Icon(painterResource(R.drawable.ic_back), "The day after", tint = NG.ink, modifier = Modifier.size(24.dp).graphicsLayer { scaleX = -1f })
            }
        }
        DayPanel(cal)
    }
}

@Composable
private fun DayPanel(day: CalDay?) {
    val time = SimpleDateFormat("HH:mm", Locale.getDefault())
    Panel(Modifier.fillMaxWidth()) {
        Heading("Blocks")
        if (day == null || day.blocks.isEmpty()) Empty("No blocking that day.")
        day?.blocks?.forEach { b ->
            Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(10.dp).background(Color(0xFFBD413D), RoundedCornerShape(2.dp)))
                Spacer(Modifier.width(10.dp))
                Text(b.title, style = NG.body, modifier = Modifier.weight(1f))
                Text("${hhmm(b.startMin)}–${hhmm(b.endMin)}", style = NG.small)
            }
        }
    }
    Panel(Modifier.fillMaxWidth()) {
        Heading("Sessions")
        if (day == null || day.sessions.isEmpty()) Empty("No sessions that day.")
        day?.sessions?.forEach { s ->
            val focus = s.kind == "focus"
            Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(10.dp).background(if (focus) NG.focus else NG.breakFill, RoundedCornerShape(5.dp)))
                Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    val what = when (s.kind) {
                        "focus" -> "Focus"
                        "long_break" -> "Long break"
                        else -> "Short break"
                    }
                    Text(if (s.task.isNotEmpty()) "$what · ${s.task}" else what, style = NG.body)
                    Text(s.device, style = NG.caption)
                }
                Text("${time.format(Date(s.start))}–${time.format(Date(s.end))}", style = NG.small)
            }
        }
    }
}

/** Minutes from midnight as "19:00" (past midnight: the next day's). */
private fun hhmm(min: Int): String = "%02d:%02d".format((min / 60) % 24, min % 60)

// ---- Notes

/** The desktop's notes, to read (they're written on the computer). */
@Composable
fun NotesScreen(repo: Repo) {
    var open by rememberSaveable { mutableLongStateOf(0L) }
    if (open != 0L) {
        NoteScreen(rememberData(repo, open) { repo.note(open) }) { open = 0L }
        return
    }
    val notes = rememberData(repo) { repo.notes() } ?: emptyList()
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (notes.isEmpty()) {
            Panel(Modifier.fillMaxWidth()) { Empty("No notes. Write them in No-Game on your computer; they show here to read.") }
        }
        for (n in notes) NoteRow(n) { open = n.id }
    }
}

@Composable
private fun NoteRow(n: NoteItem, onOpen: () -> Unit) {
    Panel(Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = onOpen)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(n.title.ifEmpty { "Untitled" }, style = NG.body.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
            if (n.pinned) Text("Pinned", style = NG.caption)
        }
        if (n.preview.isNotEmpty()) Text(n.preview, style = NG.small, maxLines = 2, modifier = Modifier.padding(top = 2.dp))
    }
}

@Composable
private fun NoteScreen(note: Note?, onBack: () -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(painterResource(R.drawable.ic_back), "Back to notes", tint = NG.ink) }
            Text(note?.title?.ifEmpty { "Untitled" } ?: "", style = NG.heading.copy(fontSize = 20.sp))
        }
        Panel(Modifier.fillMaxWidth().padding(top = 8.dp)) {
            Text(note?.body ?: "This note isn't here any more.", style = NG.body.copy(lineHeight = 22.sp))
        }
    }
}
