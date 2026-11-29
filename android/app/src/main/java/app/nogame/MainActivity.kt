package app.nogame

import android.Manifest
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.ui.ComingScreen
import app.nogame.ui.Ground
import app.nogame.ui.HomeScreen
import app.nogame.ui.NG
import app.nogame.ui.NoGameTheme
import app.nogame.ui.SettingsScreen
import app.nogame.ui.SetupScreen
import app.nogame.ui.StatsScreen
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class MainActivity : ComponentActivity() {
    /** Counts the activity's returns (from Settings, say): screens read permissions again. */
    private var resumes by mutableIntStateOf(0)

    private val askNotifications = registerForActivityResult(ActivityResultContracts.RequestPermission()) { resumes++ }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val app = application as NoGameApp
        setContent {
            NoGameTheme {
                Ground {
                    Root(app, resumes) {
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                            askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
                        }
                    }
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        resumes++
        val app = application as NoGameApp
        // Bring the phone's time up to date (off the UI thread), then the timer.
        Thread { UsageReader.read(app) }.start()
        app.repo.refreshAll()
    }
}

private enum class Tab(val label: String, val icon: Int) {
    Home("Home", R.drawable.ic_home),
    Tasks("Tasks", R.drawable.ic_tasks),
    Calendar("Calendar", R.drawable.ic_calendar),
    Notes("Notes", R.drawable.ic_notes),
    Stats("Stats", R.drawable.ic_stats),
}

@Composable
private fun Root(app: NoGameApp, resumes: Int, requestNotifications: () -> Unit) {
    val ctx = LocalContext.current
    val setupDone = remember(resumes) { Setup.done(ctx) }
    var settings by rememberSaveable { mutableStateOf(false) }
    var tab by rememberSaveable { mutableStateOf(Tab.Home) }
    Column(Modifier.fillMaxSize().safeDrawingPadding()) {
        ErrorBanner(app.repo)
        Box(Modifier.weight(1f)) {
            when {
                !setupDone -> SetupScreen(requestNotifications, resumes)
                settings -> SettingsScreen(requestNotifications, resumes) { settings = false }
                else -> Column {
                    TopBar(tab) { settings = true }
                    Box(Modifier.weight(1f)) {
                        when (tab) {
                            Tab.Home -> HomeScreen(app.repo)
                            Tab.Stats -> StatsScreen(app.repo)
                            Tab.Tasks -> ComingScreen("Tasks", "All your tasks, with their subtasks and due dates, come with syncing to your desktop. Today's are on Home.")
                            Tab.Calendar -> ComingScreen("Calendar", "Your sessions and the desktop's blocks, day by day, come with syncing to your desktop.")
                            Tab.Notes -> ComingScreen("Notes", "Your desktop's notes, to read here, come with syncing to your desktop.")
                        }
                    }
                }
            }
        }
        if (setupDone && !settings) {
            NavigationBar(containerColor = Color(0xEB0A1416)) {
                for (t in Tab.entries) {
                    NavigationBarItem(
                        selected = tab == t,
                        onClick = { tab = t },
                        icon = { Icon(painterResource(t.icon), null, modifier = Modifier.size(20.dp)) },
                        label = { Text(t.label, style = NG.caption.copy(color = if (tab == t) NG.ink else NG.muted)) },
                        colors = NavigationBarItemDefaults.colors(
                            selectedIconColor = Color.White,
                            indicatorColor = NG.accent,
                            unselectedIconColor = NG.muted,
                        ),
                    )
                }
            }
        }
    }
}

@Composable
private fun TopBar(tab: Tab, openSettings: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            if (tab == Tab.Home) {
                Text(SimpleDateFormat("EEEE, MMMM d", Locale.getDefault()).format(Date()), style = NG.small)
                Text("Today", style = NG.heading.copy(fontSize = 24.sp))
            } else {
                Text(tab.label, style = NG.heading.copy(fontSize = 24.sp))
            }
        }
        IconButton(onClick = openSettings) {
            Icon(painterResource(R.drawable.ic_settings), "Settings", tint = NG.ink)
        }
    }
}

/** What the core last refused or failed at ("Stop a focus session needs unlocking first"). */
@Composable
private fun ErrorBanner(repo: Repo) {
    val error by repo.error.collectAsState()
    val msg = error ?: return
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)
            .background(Color(0x33BD413D), RoundedCornerShape(10.dp)).padding(start = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(msg, style = NG.small.copy(color = NG.emberInk), modifier = Modifier.weight(1f))
        TextButton(onClick = { repo.clearError() }) { Text("OK", style = NG.small.copy(color = NG.ink)) }
    }
}
