package app.nogame.ui

import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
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
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDefaults
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.TaskDetail
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import java.util.TimeZone

/**
 * Editing a task: its name, kind (to-do or daily), due date, priority,
 * notes and steps; Save, or Delete (with Undo). Steps are saved as they
 * change; the rest on Save.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EditTaskSheet(repo: Repo, id: Long, close: () -> Unit) {
    // Read again as steps change; null while reading or if it's gone.
    var version by remember { mutableIntStateOf(0) }
    val task = rememberLoaded<TaskDetail?>(null, id, version) { repo.taskDetail(id) }
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(onDismissRequest = close, sheetState = sheet, containerColor = NG.ground) {
        val t = task
        if (t == null) {
            Text("…", style = NG.small, modifier = Modifier.padding(20.dp))
            return@ModalBottomSheet
        }
        EditForm(repo, t, { version++ }, close)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun EditForm(repo: Repo, t: TaskDetail, reload: () -> Unit, close: () -> Unit) {
    var title by rememberSaveable(t.id) { mutableStateOf(t.title) }
    var notes by rememberSaveable(t.id) { mutableStateOf(t.notes) }
    var daily by rememberSaveable(t.id) { mutableStateOf(t.daily) }
    var priority by rememberSaveable(t.id) { mutableIntStateOf(t.priority) }
    var due by rememberSaveable(t.id) { mutableLongStateOf(t.dueAt) }
    var picking by remember { mutableStateOf(false) }
    var step by rememberSaveable(t.id) { mutableStateOf("") }
    val fieldColors = OutlinedTextFieldDefaults.colors(
        focusedBorderColor = NG.accent,
        unfocusedBorderColor = NG.stroke,
        cursorColor = NG.accent,
        focusedLabelColor = NG.ink,
        unfocusedLabelColor = NG.muted,
    )
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp).padding(bottom = 20.dp).navigationBarsPadding().imePadding(),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(stringResource(R.string.edit_task), style = NG.heading.copy(fontSize = 18.sp))
        OutlinedTextField(
            value = title,
            onValueChange = { title = it },
            label = { Text(stringResource(R.string.name)) },
            singleLine = true,
            textStyle = NG.body,
            shape = RoundedCornerShape(NG.rControl),
            colors = fieldColors,
            modifier = Modifier.fillMaxWidth(),
        )
        Choice(stringResource(R.string.kind), listOf(stringResource(R.string.kind_todo), stringResource(R.string.kind_daily)), if (daily) 1 else 0) { daily = it == 1 }
        if (!daily) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.due_label), style = NG.small)
                    Text(if (due == 0L) stringResource(R.string.no_due) else dueWords(due), style = NG.body)
                }
                TextButton(onClick = { picking = true }, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(if (due == 0L) stringResource(R.string.set_date) else stringResource(R.string.change), style = NG.body.copy(color = NG.accentInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (due != 0L) {
                    TextButton(onClick = { due = 0 }, modifier = Modifier.heightIn(min = 48.dp)) {
                        Text(stringResource(R.string.clear), style = NG.body.copy(color = NG.accentInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        } else {
            Text(stringResource(R.string.daily_edit_hint), style = NG.caption)
        }
        Choice(stringResource(R.string.priority), listOf(stringResource(R.string.prio_none), stringResource(R.string.prio_low), stringResource(R.string.prio_medium), stringResource(R.string.prio_high)), priority) { priority = it }
        OutlinedTextField(
            value = notes,
            onValueChange = { notes = it },
            label = { Text(stringResource(R.string.notes)) },
            minLines = 2,
            textStyle = NG.body,
            shape = RoundedCornerShape(NG.rControl),
            colors = fieldColors,
            modifier = Modifier.fillMaxWidth(),
        )

        Text(stringResource(R.string.steps), style = NG.small)
        Column {
            for (s in t.subtasks) {
                Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(
                        checked = s.done,
                        onCheckedChange = { done -> repo.setSubtaskDone(s.id, done, t.id, t.title); reload() },
                        colors = CheckboxDefaults.colors(checkedColor = NG.accent, uncheckedColor = NG.muted, checkmarkColor = NG.ink),
                        modifier = Modifier.semantics { contentDescription = s.title },
                    )
                    Text(
                        s.title,
                        style = NG.body.copy(
                            color = if (s.done) NG.muted else NG.ink,
                            textDecoration = if (s.done) TextDecoration.LineThrough else null,
                        ),
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(onClick = { repo.deleteSubtask(s.id); reload() }) {
                        Icon(painterResource(R.drawable.ic_delete), stringResource(R.string.delete_step, s.title), tint = NG.muted, modifier = Modifier.size(20.dp))
                    }
                }
            }
            val addStep = {
                if (step.isNotBlank()) {
                    repo.addSubtask(t.id, step)
                    step = ""
                    reload()
                }
            }
            OutlinedTextField(
                value = step,
                onValueChange = { step = it },
                placeholder = { Text(stringResource(R.string.add_step), style = NG.small) },
                singleLine = true,
                textStyle = NG.body,
                shape = RoundedCornerShape(NG.rControl),
                colors = fieldColors,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { addStep() }),
                modifier = Modifier.fillMaxWidth(),
            )
        }

        // The buttons stack when a large font leaves them no room on one line.
        FlowRow(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
            itemVerticalAlignment = Alignment.CenterVertically,
        ) {
            TextButton(
                onClick = { repo.deleteTask(t.id, t.title); close() },
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Icon(painterResource(R.drawable.ic_delete), null, tint = NG.emberInk, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(6.dp))
                Text(stringResource(R.string.delete), style = NG.body.copy(color = NG.emberInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Spacer(Modifier.weight(1f))
            TextButton(onClick = close, modifier = Modifier.heightIn(min = 48.dp)) { Text(stringResource(R.string.cancel), style = NG.body.copy(color = NG.accentInk), maxLines = 1, overflow = TextOverflow.Ellipsis) }
            Button(
                onClick = { if (repo.updateTask(t.id, title, notes, priority, if (daily) 0 else due, daily)) close() },
                enabled = title.isNotBlank(),
                shape = RoundedCornerShape(NG.rControl),
                colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                modifier = Modifier.heightIn(min = 48.dp),
            ) { Text(stringResource(R.string.save), style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, overflow = TextOverflow.Ellipsis) }
        }
    }

    if (picking) {
        // The picker speaks UTC midnights; the task is due by the end of
        // the chosen day where the phone is (or keeps the time it had).
        val state = rememberDatePickerState(initialSelectedDateMillis = if (due == 0L) null else utcMidnight(due))
        DatePickerDialog(
            onDismissRequest = { picking = false },
            confirmButton = {
                TextButton(onClick = {
                    state.selectedDateMillis?.let { due = localDue(it, due) }
                    picking = false
                }) { Text(stringResource(R.string.ok), maxLines = 1, overflow = TextOverflow.Ellipsis) }
            },
            dismissButton = { TextButton(onClick = { picking = false }) { Text(stringResource(R.string.cancel), maxLines = 1, overflow = TextOverflow.Ellipsis) } },
            colors = DatePickerDefaults.colors(containerColor = NG.ground),
        ) { DatePicker(state = state) }
    }
}

/** A row of choices, one picked. */
@Composable
private fun Choice(label: String, options: List<String>, picked: Int, pick: (Int) -> Unit) {
    Column {
        Text(label, style = NG.small, modifier = Modifier.padding(bottom = 6.dp))
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
            options.forEachIndexed { i, o ->
                SegmentedButton(
                    selected = picked == i,
                    onClick = { pick(i) },
                    shape = SegmentedButtonDefaults.itemShape(i, options.size),
                    colors = SegmentedButtonDefaults.colors(activeContainerColor = NG.accent, activeContentColor = NG.ink),
                ) { Text(o, style = NG.small.copy(color = NG.ink)) }
            }
        }
    }
}

/** "Fri 4 Dec" (and the time, unless it's the end of the day). */
private fun dueWords(ms: Long): String {
    val c = Calendar.getInstance().apply { timeInMillis = ms }
    val day = SimpleDateFormat("EEE d MMM", Locale.getDefault()).format(Date(ms))
    val endOfDay = c.get(Calendar.HOUR_OF_DAY) == 23 && c.get(Calendar.MINUTE) == 59
    return if (endOfDay) day else day + ", " + SimpleDateFormat.getTimeInstance(SimpleDateFormat.SHORT).format(Date(ms))
}

/** The UTC midnight of the local day of ms: what the date picker shows. */
private fun utcMidnight(ms: Long): Long {
    val local = Calendar.getInstance().apply { timeInMillis = ms }
    return Calendar.getInstance(TimeZone.getTimeZone("UTC")).apply {
        clear()
        set(local.get(Calendar.YEAR), local.get(Calendar.MONTH), local.get(Calendar.DAY_OF_MONTH))
    }.timeInMillis
}

/** The local due time on the picked day: the time it had, else 23:59. */
private fun localDue(pickedUtc: Long, old: Long): Long {
    val day = Calendar.getInstance(TimeZone.getTimeZone("UTC")).apply { timeInMillis = pickedUtc }
    val keep = if (old == 0L) null else Calendar.getInstance().apply { timeInMillis = old }
    return Calendar.getInstance().apply {
        clear()
        set(
            day.get(Calendar.YEAR), day.get(Calendar.MONTH), day.get(Calendar.DAY_OF_MONTH),
            keep?.get(Calendar.HOUR_OF_DAY) ?: 23, keep?.get(Calendar.MINUTE) ?: 59,
        )
    }.timeInMillis
}
