package app.nogame.ui

import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.ExperimentalMaterial3Api
import app.nogame.Language
import android.content.ContextWrapper
import android.app.Activity
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Prefs
import androidx.compose.material3.TextButton
import app.nogame.DueReminders
import app.nogame.NoGameApp
import app.nogame.FocusDnd
import app.nogame.R
import app.nogame.TimerService
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.ui.semantics.Role
import app.nogame.Repo
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import app.nogame.Setup
import app.nogame.UsageReader

/** Opens a settings page, the plain one if the phone has no page for the app. */
fun open(ctx: Context, intent: Intent, fallback: String) {
    try {
        ctx.startActivity(intent)
    } catch (e: ActivityNotFoundException) {
        ctx.startActivity(Intent(fallback))
    }
}

/** One permission: what it's for, and whether it's given. */
@Composable
private fun Step(title: String, why: String, done: Boolean, action: String, onClick: () -> Unit) {
    Panel(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(title, style = NG.body.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.weight(1f))
            if (done) {
                Icon(painterResource(R.drawable.ic_check), null, tint = NG.breakInk, modifier = Modifier.size(16.dp))
                Spacer(Modifier.width(6.dp))
                Text(stringResource(R.string.allowed), style = NG.small.copy(color = NG.breakInk))
            }
        }
        Text(why, style = NG.small, modifier = Modifier.padding(top = 4.dp))
        if (!done) {
            Button(
                onClick = onClick,
                modifier = Modifier.padding(top = 10.dp).heightIn(min = 44.dp),
                shape = RoundedCornerShape(NG.rControl),
                colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
            ) { Text(action, style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, overflow = TextOverflow.Ellipsis) }
        }
    }
}

/**
 * Setup (first run) and the same steps in Settings: usage access (needed),
 * notifications, and battery use. requestNotifications asks for the
 * notification permission (the activity's launcher).
 */
@Composable
fun SetupSteps(requestNotifications: () -> Unit, refresh: Int) {
    val ctx = LocalContext.current
    // refresh: read again when the activity comes back (from Settings).
    val usage = remember(refresh) { UsageReader.allowed(ctx) }
    val notes = remember(refresh) { Setup.notificationsAllowed(ctx) }
    val battery = remember(refresh) { Setup.batteryUnrestricted(ctx) }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Step(
            stringResource(R.string.usage_access),
            stringResource(R.string.usage_why),
            usage,
            stringResource(R.string.usage_open),
        ) { open(ctx, Setup.usageAccessIntent(ctx), Settings.ACTION_USAGE_ACCESS_SETTINGS) }
        if (!usage && Build.VERSION.SDK_INT >= 33) RestrictedHelp(ctx)
        Step(
            stringResource(R.string.notifications),
            stringResource(R.string.notifications_why),
            notes,
            stringResource(R.string.notifications_allow),
            requestNotifications,
        )
        Step(
            stringResource(R.string.battery),
            stringResource(R.string.battery_why),
            battery,
            stringResource(R.string.battery_allow),
        ) { open(ctx, Setup.batteryIntent(ctx), Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS) }
    }
}

/**
 * Android 13 and later grey out usage access for an app installed from a
 * file, not a store ("Controlled by restricted settings"), until it's
 * allowed on the app's info page.
 */
@Composable
private fun RestrictedHelp(ctx: Context) {
    Panel(Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.restricted_q), style = NG.body.copy(fontWeight = FontWeight.SemiBold))
        Text(
            stringResource(R.string.restricted_how),
            style = NG.small,
            modifier = Modifier.padding(top = 4.dp),
        )
        OutlinedButton(
            onClick = {
                open(
                    ctx,
                    Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", ctx.packageName, null)),
                    Settings.ACTION_APPLICATION_SETTINGS,
                )
            },
            modifier = Modifier.padding(top = 10.dp).heightIn(min = 44.dp),
            shape = RoundedCornerShape(NG.rControl),
        ) { Text(stringResource(R.string.app_info), style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis) }
    }
}

/** The first run: Setup, until usage access is given. */
@Composable
fun SetupScreen(requestNotifications: () -> Unit, refresh: Int) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(stringResource(R.string.app_name), style = NG.heading.copy(fontSize = 28.sp))
        Text(stringResource(R.string.setup_intro), style = NG.small)
        SetupSteps(requestNotifications, refresh)
    }
}

/** The phone's own settings: the paired desktop, and the permissions. */
@Composable
fun SettingsScreen(repo: Repo, prefs: Prefs, scan: () -> Unit, requestNotifications: () -> Unit, refresh: Int, onBack: () -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) {
                Icon(painterResource(R.drawable.ic_back), stringResource(R.string.back), tint = NG.ink)
            }
            Text(stringResource(R.string.settings), style = NG.heading.copy(fontSize = 24.sp))
        }
        DesktopPanel(repo, scan)
        PhonePanel(prefs, refresh)
        LanguagePanel()
        SetupSteps(requestNotifications, refresh)
    }
}

/** The phone's own settings: during focus, and staying linked. */
@Composable
private fun PhonePanel(prefs: Prefs, refresh: Int) {
    val s by prefs.settings.collectAsState()
    val ctx = LocalContext.current
    Panel(Modifier.fillMaxWidth()) {
        Heading(stringResource(R.string.during_focus))
        Toggle(stringResource(R.string.vibrate_pickup), stringResource(R.string.vibrate_pickup_hint), s.vibratePickup) { v ->
            prefs.update { it.copy(vibratePickup = v) }
        }
        Toggle(stringResource(R.string.vibrate_step), null, s.vibrateStep) { v -> prefs.update { it.copy(vibrateStep = v) } }
        Toggle(stringResource(R.string.screen_on), stringResource(R.string.screen_on_hint), s.keepScreenOn) { v -> prefs.update { it.copy(keepScreenOn = v) } }
        Toggle(stringResource(R.string.focus_dnd), stringResource(R.string.focus_dnd_hint), s.focusDnd) { v ->
            prefs.update { it.copy(focusDnd = v) }
            // On: Android asks the user to allow it, once. Off: back at once.
            if (v && !FocusDnd.allowed(ctx)) open(ctx, FocusDnd.accessIntent(), Settings.ACTION_SETTINGS)
            (ctx.applicationContext as NoGameApp).let { app -> if (app.ready) FocusDnd.follow(ctx, app.repo.timer.value) }
        }
        if (s.focusDnd && !remember(refresh) { FocusDnd.allowed(ctx) }) {
            TextButton(onClick = { open(ctx, FocusDnd.accessIntent(), Settings.ACTION_SETTINGS) }, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(stringResource(R.string.focus_dnd_allow), style = NG.small.copy(color = NG.accentInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        Heading(stringResource(R.string.settings_tasks), Modifier.padding(top = 16.dp))
        Toggle(stringResource(R.string.subtasks_complete), stringResource(R.string.subtasks_complete_what), s.subtasksComplete) { v ->
            prefs.update { it.copy(subtasksComplete = v) }
        }
        Heading(stringResource(R.string.reminders), Modifier.padding(top = 16.dp))
        Toggle(stringResource(R.string.remind_due), stringResource(R.string.remind_due_hint), s.remindDue) { v ->
            prefs.update { it.copy(remindDue = v) }
            DueReminders.schedule(ctx)
        }
        Heading(stringResource(R.string.stay_linked), Modifier.padding(top = 16.dp))
        Toggle(
            stringResource(R.string.stay_linked_what),
            stringResource(R.string.stay_linked_hint),
            s.stayLinked,
        ) { v ->
            prefs.update { it.copy(stayLinked = v) }
            TimerService.update(ctx)
        }
    }
}

/** The app's language: the phone's, English or French, each named in itself. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LanguagePanel() {
    val ctx = LocalContext.current
    val picked = remember { Language.current(ctx) }
    val names = listOf(stringResource(R.string.language_phone), "English", "Français")
    Panel(Modifier.fillMaxWidth()) {
        Heading(stringResource(R.string.language))
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(top = 10.dp)) {
            Language.tags.forEachIndexed { i, tag ->
                SegmentedButton(
                    selected = tag == picked,
                    onClick = { ctx.activity()?.let { Language.set(it, tag) } },
                    shape = SegmentedButtonDefaults.itemShape(i, Language.tags.size),
                    colors = SegmentedButtonDefaults.colors(activeContainerColor = NG.accent, activeContentColor = NG.ink),
                    icon = {},
                ) { Text(names[i], style = NG.small.copy(color = NG.ink), maxLines = 1) }
            }
        }
    }
}

private tailrec fun Context.activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}

@Composable
private fun Toggle(title: String, why: String?, on: Boolean, set: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 48.dp).toggleable(value = on, role = Role.Switch, onValueChange = set).padding(top = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f).padding(end = 12.dp)) {
            Text(title, style = NG.body)
            if (why != null) Text(why, style = NG.caption)
        }
        Switch(
            checked = on,
            onCheckedChange = null,
            colors = SwitchDefaults.colors(checkedTrackColor = NG.accent, checkedThumbColor = NG.ink),
        )
    }
}

/**
 * The paired desktop: its name, when it last synced, Sync now and
 * Unpair; or, unpaired, how to pair (scan the code, or paste it).
 */
@Composable
private fun DesktopPanel(repo: Repo, scan: () -> Unit) {
    val desktop by repo.desktop.collectAsState()
    val syncing by repo.syncing.collectAsState()
    val pairing by repo.pairing.collectAsState()
    val scope = rememberCoroutineScope()
    Panel(Modifier.fillMaxWidth()) {
        Heading(stringResource(R.string.your_computer_title))
        when {
            pairing -> {
                Text(stringResource(R.string.pair_waiting), style = NG.small, modifier = Modifier.padding(top = 6.dp))
            }
            desktop.paired -> {
                Text(desktop.name, style = NG.body.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.padding(top = 6.dp))
                Text(syncedText(LocalContext.current.resources, desktop.lastSyncAt, syncing), style = NG.small.copy(color = NG.breakInk))
                val problem by repo.syncProblem.collectAsState()
                val why = problem
                if (why != null && !syncing) {
                    Text(why, style = NG.small.copy(color = NG.emberInk), modifier = Modifier.padding(top = 4.dp))
                }
                if (desktop.rejected > 0) {
                    Text(
                        pluralStringResource(R.plurals.sync_rejected, desktop.rejected, desktop.rejected),
                        style = NG.caption.copy(color = NG.emberInk),
                        modifier = Modifier.padding(top = 4.dp),
                    )
                }
                Text(stringResource(R.string.computer_sets), style = NG.caption, modifier = Modifier.padding(top = 4.dp))
                FlowRow(
                    Modifier.padding(top = 10.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Button(
                        onClick = { scope.launch(Dispatchers.IO) { repo.syncNow() } },
                        enabled = !syncing,
                        shape = RoundedCornerShape(NG.rControl),
                        colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                        modifier = Modifier.heightIn(min = 44.dp),
                    ) { Text(stringResource(R.string.sync_now), style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, overflow = TextOverflow.Ellipsis) }
                    // Destructive: in ember, as Delete is (law of similarity).
                    OutlinedButton(
                        onClick = { repo.unpair() },
                        shape = RoundedCornerShape(NG.rControl),
                        border = BorderStroke(1.dp, NG.emberInk.copy(alpha = 0.6f)),
                        modifier = Modifier.heightIn(min = 44.dp),
                    ) {
                        Text(stringResource(R.string.unpair), style = NG.body.copy(color = NG.emberInk), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            else -> PairSteps(repo, scan)
        }
    }
}

@Composable
private fun PairSteps(repo: Repo, scan: () -> Unit) {
    var code by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    Text(
        stringResource(R.string.pair_how),
        style = NG.small,
        modifier = Modifier.padding(top = 6.dp),
    )
    Button(
        onClick = scan,
        shape = RoundedCornerShape(NG.rControl),
        colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
        modifier = Modifier.padding(top = 10.dp).heightIn(min = 44.dp),
    ) { Text(stringResource(R.string.scan), style = NG.body.copy(fontWeight = FontWeight.SemiBold), maxLines = 1, overflow = TextOverflow.Ellipsis) }
    Text(stringResource(R.string.paste_code), style = NG.caption, modifier = Modifier.padding(top = 10.dp))
    OutlinedTextField(
        shape = RoundedCornerShape(NG.rControl),
        value = code,
        onValueChange = { code = it },
        singleLine = true,
        textStyle = NG.small.copy(color = NG.ink),
        colors = OutlinedTextFieldDefaults.colors(focusedBorderColor = NG.accent, unfocusedBorderColor = NG.stroke, cursorColor = NG.accent),
        modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
    )
    OutlinedButton(
        onClick = {
            val invite = code
            scope.launch(Dispatchers.IO) { if (repo.pair(invite)) code = "" }
        },
        enabled = code.isNotBlank(),
        shape = RoundedCornerShape(NG.rControl),
        modifier = Modifier.padding(top = 8.dp).heightIn(min = 44.dp),
    ) { Text(stringResource(R.string.pair), style = NG.body, maxLines = 1, overflow = TextOverflow.Ellipsis) }
}

/** "Synced just now", "Synced 5 min ago", "Syncing…"; short, without "Synced" ("5 min ago"). */
fun syncedText(res: android.content.res.Resources, at: Long, syncing: Boolean, short: Boolean = false): String {
    if (syncing) return res.getString(R.string.syncing)
    if (at == 0L) return res.getString(if (short) R.string.not_synced else R.string.not_synced_yet)
    val min = ((System.currentTimeMillis() - at) / 60_000).toInt()
    return when {
        min < 1 -> res.getString(if (short) R.string.just_now else R.string.synced_now)
        min < 60 -> res.getString(if (short) R.string.min_ago else R.string.synced_min, min)
        min < 24 * 60 -> res.getString(if (short) R.string.h_ago else R.string.synced_h, min / 60)
        else -> {
            val day = java.text.SimpleDateFormat("d MMM", java.util.Locale.getDefault()).format(java.util.Date(at))
            if (short) day else res.getString(R.string.synced_on, day)
        }
    }
}
