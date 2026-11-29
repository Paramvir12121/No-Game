package app.nogame.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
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
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.R
import app.nogame.Setup
import app.nogame.UsageReader

/** A tab whose screen comes with syncing (step 4). */
@Composable
fun ComingScreen(title: String, what: String) {
    Column(Modifier.fillMaxSize().padding(16.dp)) {
        Panel(Modifier.fillMaxWidth()) {
            Heading(title)
            Text(what, style = NG.small, modifier = Modifier.padding(top = 8.dp))
        }
    }
}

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

/** The first run: Setup, until usage access is given. */
@Composable
fun SetupScreen(requestNotifications: () -> Unit, refresh: Int) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("No-Game", style = NG.heading.copy(fontSize = 28.sp))
        Text("A few permissions first. Each says what it's for.", style = NG.small)
        SetupSteps(requestNotifications, refresh)
    }
}

/** The phone's own settings (version 1: the permissions, and what's to come). */
@Composable
fun SettingsScreen(requestNotifications: () -> Unit, refresh: Int, onBack: () -> Unit) {
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            androidx.compose.material3.IconButton(onClick = onBack) {
                Icon(painterResource(R.drawable.ic_back), "Back", tint = NG.ink)
            }
            Text("Settings", style = NG.heading.copy(fontSize = 24.sp))
        }
        Panel(Modifier.fillMaxWidth()) {
            Heading("Desktop")
            Text("Pairing with No-Game on your computer comes in the next version.", style = NG.small, modifier = Modifier.padding(top = 6.dp))
        }
        SetupSteps(requestNotifications, refresh)
    }
}
