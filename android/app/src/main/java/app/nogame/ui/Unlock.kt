package app.nogame.ui

import android.os.SystemClock
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Repo
import app.nogame.UnlockAsk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Ends (stop) or skips the session: at once when nothing is asked, else
 * through the unlock sheet. Any screen's Stop and Skip call it.
 */
val LocalEndSession = staticCompositionLocalOf<(String) -> Unit> { {} }

/**
 * Gives content LocalEndSession, and shows the unlock sheet when ending
 * the session asks for one: the computer's protection while linked, the
 * phone's own copy of it otherwise. pending is a stop asked for elsewhere
 * (the notification's Stop, refused): done() once taken up.
 */
@Composable
fun UnlockGate(repo: Repo, pending: String?, taken: () -> Unit, content: @Composable () -> Unit) {
    var asking by remember { mutableStateOf<Pair<String, UnlockAsk>?>(null) }
    val scope = rememberCoroutineScope()
    val end: (String) -> Unit = { cmd ->
        scope.launch {
            val ask = withContext(Dispatchers.IO) {
                try {
                    repo.askUnlock(cmd)
                } catch (e: Exception) {
                    null // not reached: the command says why
                }
            }
            if (ask == null || !ask.needed) repo.command(cmd) else asking = cmd to ask
        }
    }
    LaunchedEffect(pending) {
        if (pending != null) {
            end(pending)
            taken()
        }
    }
    CompositionLocalProvider(LocalEndSession provides end) { content() }
    asking?.let { (cmd, ask) ->
        UnlockSheet(repo, cmd, ask, onAsk = { asking = cmd to it }) { asking = null }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun UnlockSheet(repo: Repo, cmd: String, ask: UnlockAsk, onAsk: (UnlockAsk) -> Unit, close: () -> Unit) {
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var typed by remember(ask.text) { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var reason by remember { mutableStateOf("") }
    var problem by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    // The countdown, and the lock after wrong passwords, by this phone's clock.
    var now by remember { mutableLongStateOf(SystemClock.elapsedRealtime()) }
    LaunchedEffect(ask) {
        while (true) {
            now = SystemClock.elapsedRealtime()
            delay(250)
        }
    }
    val waitLeft = (ask.waitMs - (now - ask.askedAt)).coerceAtLeast(0)
    val lockedLeft = (ask.lockedMs - (now - ask.askedAt)).coerceAtLeast(0)
    val words = reason.trim().split(Regex("\\s+")).count { it.isNotEmpty() }
    val ready = waitLeft == 0L && lockedLeft == 0L && !busy &&
        (ask.text.isEmpty() || typed.isNotBlank()) &&
        (!ask.password || password.isNotEmpty()) &&
        (!ask.reason || words >= ask.minWords)

    val msgMistyped = stringResource(R.string.unlock_mistyped)
    val msgPassword = stringResource(R.string.unlock_wrong_password)
    val msgWait = stringResource(R.string.unlock_not_yet)
    val msgReason = stringResource(R.string.unlock_reason_short, ask.minWords)
    val msgLocked = stringResource(R.string.unlock_locked_now)
    val skipping = cmd == "skip"

    ModalBottomSheet(onDismissRequest = close, sheetState = sheet, containerColor = NG.panelSolid) {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 20.dp).padding(bottom = 16.dp).navigationBarsPadding(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                stringResource(if (skipping) R.string.unlock_title_skip else R.string.unlock_title_stop),
                style = NG.heading.copy(fontSize = 18.sp),
            )
            Text(stringResource(R.string.unlock_why), style = NG.small)

            if (lockedLeft > 0) {
                Text(stringResource(R.string.unlock_locked, clock(lockedLeft)), style = NG.body.copy(color = NG.emberInk))
            } else if (waitLeft > 0) {
                Text(
                    stringResource(R.string.unlock_wait, clock(waitLeft)),
                    style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.SemiBold),
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
            if (ask.text.isNotEmpty()) {
                Text(stringResource(R.string.unlock_type), style = NG.small)
                Text(ask.text, style = NG.body.copy(fontFamily = NG.mono, fontSize = 18.sp, letterSpacing = 1.5.sp))
                OutlinedTextField(
                    value = typed,
                    onValueChange = { typed = it },
                    label = { Text(stringResource(R.string.unlock_typed)) },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Password),
                    shape = RoundedCornerShape(NG.rControl),
                    colors = fieldColors(),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (ask.password) {
                OutlinedTextField(
                    value = password,
                    onValueChange = { password = it },
                    label = { Text(stringResource(R.string.unlock_password)) },
                    singleLine = true,
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                    shape = RoundedCornerShape(NG.rControl),
                    colors = fieldColors(),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (ask.reason) {
                OutlinedTextField(
                    value = reason,
                    onValueChange = { reason = it },
                    label = { Text(stringResource(R.string.unlock_reason, ask.minWords)) },
                    minLines = 2,
                    shape = RoundedCornerShape(NG.rControl),
                    colors = fieldColors(),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            problem?.let {
                Text(it, style = NG.small.copy(color = NG.emberInk), modifier = Modifier.semantics { liveRegion = LiveRegionMode.Assertive })
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                TextButton(onClick = close, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(stringResource(R.string.cancel), style = NG.body.copy(color = NG.accentInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                Button(
                    onClick = {
                        busy = true
                        problem = null
                        repo.commandUnlocked(cmd, typed, password, reason) { err ->
                            scope.launch {
                                busy = false
                                when {
                                    err == null -> close()
                                    err.startsWith("mistyped") -> {
                                        problem = msgMistyped
                                        onAsk(withContext(Dispatchers.IO) { repo.askUnlock(cmd, again = true) })
                                    }
                                    err.startsWith("password") -> { problem = msgPassword; password = "" }
                                    err.startsWith("wait") -> problem = msgWait
                                    err.startsWith("reason") -> problem = msgReason
                                    err.startsWith("locked") -> {
                                        problem = msgLocked
                                        onAsk(withContext(Dispatchers.IO) { repo.askUnlock(cmd, again = true) })
                                    }
                                    else -> problem = err
                                }
                            }
                        }
                    },
                    enabled = ready,
                    shape = RoundedCornerShape(NG.rControl),
                    colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                    modifier = Modifier.heightIn(min = 48.dp),
                ) {
                    Text(
                        stringResource(if (skipping) R.string.skip else R.string.unlock_stop),
                        style = NG.body.copy(fontWeight = FontWeight.SemiBold),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun fieldColors() = OutlinedTextFieldDefaults.colors(
    focusedBorderColor = NG.accent,
    unfocusedBorderColor = NG.stroke,
    cursorColor = NG.accent,
)
