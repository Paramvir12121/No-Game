package app.nogame.ui

import androidx.compose.ui.res.stringResource
import androidx.activity.compose.BackHandler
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
fun <T> rememberData(repo: Repo, extra: Any? = null, read: () -> T): T? {
    val synced by repo.synced.collectAsState()
    val tasks by repo.tasks.collectAsState()
    val edits by repo.edits.collectAsState()
    return rememberLoaded<T?>(null, synced, tasks, edits, extra) { read() }
}

@Composable
private fun Empty(text: String) {
    Text(text, style = NG.small, modifier = Modifier.padding(vertical = 8.dp))
}

// ---- Notes

/** The desktop's notes, to read (they're written on the computer). */
@Composable
fun NotesScreen(repo: Repo) {
    var open by rememberSaveable { mutableLongStateOf(0L) }
    BackHandler(open != 0L) { open = 0L } // Back: from a note to the list
    if (open != 0L) {
        NoteScreen(rememberData(repo, open) { repo.note(open) }) { open = 0L }
        return
    }
    val loaded = rememberData(repo) { repo.notes() }
    val notes = loaded ?: emptyList()
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (loaded != null && notes.isEmpty()) {
            Panel(Modifier.fillMaxWidth()) { Empty(stringResource(R.string.notes_empty)) }
        }
        for (n in notes) NoteRow(n) { open = n.id }
    }
}

@Composable
private fun NoteRow(n: NoteItem, onOpen: () -> Unit) {
    Panel(Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = onOpen)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(n.title.ifEmpty { stringResource(R.string.untitled) }, style = NG.body.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
            if (n.pinned) Text(stringResource(R.string.pinned), style = NG.caption)
        }
        if (n.preview.isNotEmpty()) Text(n.preview, style = NG.small, maxLines = 2, modifier = Modifier.padding(top = 2.dp))
    }
}

@Composable
private fun NoteScreen(note: Note?, onBack: () -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(painterResource(R.drawable.ic_back), stringResource(R.string.back_to_notes), tint = NG.ink) }
            Text(note?.title?.ifEmpty { stringResource(R.string.untitled) } ?: "", style = NG.heading.copy(fontSize = 20.sp))
        }
        Panel(Modifier.fillMaxWidth().padding(top = 8.dp)) {
            Text(note?.body ?: stringResource(R.string.note_gone), style = NG.body.copy(lineHeight = 22.sp))
        }
    }
}
