package app.nogame.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Prefs
import app.nogame.R
import app.nogame.TimerService
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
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
                Text("Allowed", style = NG.small.copy(color = NG.breakInk))
            }
        }
        Text(why, style = NG.small, modifier = Modifier.padding(top = 4.dp))
        if (!done) {
            Button(
                onClick = onClick,
                modifier = Modifier.padding(top = 10.dp).heightIn(min = 44.dp),
                shape = RoundedCornerShape(9.dp),
                colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
            ) { Text(action, style = NG.body.copy(fontWeight = FontWeight.SemiBold)) }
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
            "Usage access",
            "Lets No-Game see which apps you use and for how long, to count your phone time and the times you pick it up during focus. It stays on this phone and your desktop.",
            usage,
            "Open Usage access",
        ) { open(ctx, Setup.usageAccessIntent(ctx), Settings.ACTION_USAGE_ACCESS_SETTINGS) }
        if (!usage && Build.VERSION.SDK_INT >= 33) RestrictedHelp(ctx)
        Step(
            "Notifications",
            "Shows the timer while a session runs, and tells you when a step ends.",
            notes,
            "Allow notifications",
            requestNotifications,
        )
        Step(
            "Battery use",
            "Lets No-Game keep the timer running and stay in step with your desktop when the screen is off. Some phones stop apps in the background otherwise.",
            battery,
            "Allow background use",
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
        Text("Is the switch greyed out?", style = NG.body.copy(fontWeight = FontWeight.SemiBold))
        Text(
            "Android holds back usage access from apps installed from a file. To allow it:\n" +
                "1. Try the switch in Usage access once (it says it's restricted).\n" +
                "2. Open App info below, tap ⋮ at the top right, then Allow restricted settings, and confirm.\n" +
                "3. Come back and open Usage access again: the switch now works.",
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
            shape = RoundedCornerShape(9.dp),
        ) { Text("Open App info", style = NG.body) }
    }
}

/** The first run: Setup, until usage access is given. */
@Composable
fun SetupScreen(requestNotifications: () -> Unit, refresh: Int) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("No-Game", style = NG.heading.copy(fontSize = 28.sp))
        Text("A few permissions first. Each says what it's for.", style = NG.small)
        SetupSteps(requestNotifications, refresh)
    }
}

/** The phone's own settings: the paired desktop, and the permissions. */
@Composable
fun SettingsScreen(repo: Repo, prefs: Prefs, scan: () -> Unit, requestNotifications: () -> Unit, refresh: Int, onBack: () -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) {
                Icon(painterResource(R.drawable.ic_back), "Back", tint = NG.ink)
            }
            Text("Settings", style = NG.heading.copy(fontSize = 24.sp))
        }
        DesktopPanel(repo, scan)
        PhonePanel(prefs)
        SetupSteps(requestNotifications, refresh)
    }
}

/** The phone's own settings: during focus, and staying linked. */
@Composable
private fun PhonePanel(prefs: Prefs) {
    val s by prefs.settings.collectAsState()
    val ctx = LocalContext.current
    Panel(Modifier.fillMaxWidth()) {
        Heading("During focus")
        Toggle("Vibrate when you pick up the phone", "A short double buzz, each unlock during focus", s.vibratePickup) { v ->
            prefs.update { it.copy(vibratePickup = v) }
        }
        Toggle("Vibrate when a step ends", null, s.vibrateStep) { v -> prefs.update { it.copy(vibrateStep = v) } }
        Toggle("Keep the screen on", "While the timer is shown", s.keepScreenOn) { v -> prefs.update { it.copy(keepScreenOn = v) } }
        Text("Back to the timer alone after", style = NG.body, modifier = Modifier.padding(top = 10.dp))
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(top = 6.dp)) {
            val choices = listOf(5, 8, 15)
            choices.forEachIndexed { i, sec ->
                SegmentedButton(
                    selected = s.returnAfter == sec,
                    onClick = { prefs.update { it.copy(returnAfter = sec) } },
                    shape = SegmentedButtonDefaults.itemShape(i, choices.size),
                    colors = SegmentedButtonDefaults.colors(activeContainerColor = NG.accent, activeContentColor = NG.ink),
                ) { Text("$sec s", style = NG.small.copy(color = NG.ink)) }
            }
        }
        Heading("Stay linked", Modifier.padding(top = 16.dp))
        Toggle(
            "Keep in step with your computer on Wi-Fi",
            "A session started there starts here at once. Shows a quiet notification.",
            s.stayLinked,
        ) { v ->
            prefs.update { it.copy(stayLinked = v) }
            TimerService.update(ctx)
        }
    }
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
        Heading("Your computer")
        when {
            pairing -> {
                Text("Waiting for your computer: say yes there to pair.", style = NG.small, modifier = Modifier.padding(top = 6.dp))
            }
            desktop.paired -> {
                Text(desktop.name, style = NG.body.copy(fontWeight = FontWeight.SemiBold), modifier = Modifier.padding(top = 6.dp))
                Text(syncedText(desktop.lastSyncAt, syncing), style = NG.small.copy(color = NG.breakInk))
                Text("Timer lengths, block lists and music are set on your computer. Notes are read-only here.", style = NG.caption, modifier = Modifier.padding(top = 4.dp))
                Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        onClick = { scope.launch(Dispatchers.IO) { repo.syncNow() } },
                        enabled = !syncing,
                        shape = RoundedCornerShape(9.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
                        modifier = Modifier.heightIn(min = 44.dp),
                    ) { Text("Sync now", style = NG.body.copy(fontWeight = FontWeight.SemiBold)) }
                    OutlinedButton(onClick = { repo.unpair() }, shape = RoundedCornerShape(9.dp), modifier = Modifier.heightIn(min = 44.dp)) {
                        Text("Unpair", style = NG.body)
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
        "Pair with No-Game on your computer to keep the timer, tasks and stats in step, over your Wi-Fi. On your computer: Settings › Tracking & data › Phone › Pair a phone.",
        style = NG.small,
        modifier = Modifier.padding(top = 6.dp),
    )
    Button(
        onClick = scan,
        shape = RoundedCornerShape(9.dp),
        colors = ButtonDefaults.buttonColors(containerColor = NG.accent),
        modifier = Modifier.padding(top = 10.dp).heightIn(min = 44.dp),
    ) { Text("Scan the code", style = NG.body.copy(fontWeight = FontWeight.SemiBold)) }
    Text("Or paste the code your computer copied:", style = NG.caption, modifier = Modifier.padding(top = 10.dp))
    OutlinedTextField(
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
        shape = RoundedCornerShape(9.dp),
        modifier = Modifier.padding(top = 8.dp).heightIn(min = 44.dp),
    ) { Text("Pair", style = NG.body) }
}

/** "Synced just now", "Synced 5 min ago", "Syncing…". */
fun syncedText(at: Long, syncing: Boolean): String {
    if (syncing) return "Syncing…"
    if (at == 0L) return "Not synced yet"
    val min = (System.currentTimeMillis() - at) / 60_000
    return when {
        min < 1 -> "Synced just now"
        min < 60 -> "Synced $min min ago"
        min < 24 * 60 -> "Synced ${min / 60} h ago"
        else -> "Synced " + java.text.SimpleDateFormat("MMM d", java.util.Locale.getDefault()).format(java.util.Date(at))
    }
}
