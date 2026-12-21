package app.nogame.ui

import androidx.compose.ui.res.stringResource
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import app.nogame.R
import app.nogame.Repo

/** Today's tasks on Home, and a field to add one: both apps' Home ends with it. */
@Composable
fun TasksPanel(activeTask: Long, repo: Repo) {
    var text by remember { mutableStateOf("") }
    var editing by rememberSaveable { mutableLongStateOf(0L) }
    if (editing != 0L) EditTaskSheet(repo, editing) { editing = 0L }
    // The Tasks tab's list (the same Checklist), with each task's
    // sub-tasks open under it.
    val loaded = rememberData(repo) { repo.allTasks() }
    val tasks = loaded ?: emptyList()
    val fields = remember { mutableStateListOf<Long>() }
    // On the page itself, no card: a title, the tasks (hold one and drag
    // it to put it elsewhere), and the field to add one.
    Column(Modifier.fillMaxWidth().padding(top = 4.dp)) {
        SectionTitle(stringResource(R.string.tasks))
        if (loaded != null && tasks.isEmpty()) EmptyHint(stringResource(R.string.home_empty), stringResource(R.string.home_empty_hint))
        Reorderable(tasks, { it.item.id }, repo) { t, _ ->
            TaskRow(t, repo, activeTask, null, { editing = it }, fields, openAtFirst = true)
        }
        OutlinedTextField(
            shape = RoundedCornerShape(NG.rControl),
            value = text,
            onValueChange = { text = it },
            placeholder = { Text(stringResource(R.string.add_task), style = NG.small) },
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
