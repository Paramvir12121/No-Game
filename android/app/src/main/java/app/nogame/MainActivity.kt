package app.nogame

import androidx.compose.ui.res.stringResource
import android.Manifest
import android.os.Build
import app.nogame.ui.UnlockGate
import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.heightIn
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.snapshotFlow
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import kotlin.math.abs
import androidx.compose.ui.text.font.FontWeight
import app.nogame.ui.clock
import app.nogame.ui.currentLocale
import app.nogame.ui.SyncOnPull
import app.nogame.ui.rememberNow
import app.nogame.ui.syncedText
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.width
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.ui.CalendarScreen
import app.nogame.ui.FocusScreen
import app.nogame.ui.NotesScreen
import app.nogame.ui.TasksScreen
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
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
    companion object {
        /** The timer command (stop) to end the session with, through the unlock sheet. */
        const val EXTRA_END = "app.nogame.END"
    }

    /** Counts the activity's returns (from Settings, say): screens read permissions again. */
    private var resumes by mutableIntStateOf(0)

    /** A stop asked for outside the app (the notification's, refused for its unlock): the unlock sheet shows. */
    private var pendingEnd by mutableStateOf<String?>(null)

    /** The core is open: the screens can show. */
    private var opened by mutableStateOf(false)

    private val askNotifications = registerForActivityResult(ActivityResultContracts.RequestPermission()) { resumes++ }

    /** Scans the desktop's pairing QR code, then pairs (off the UI thread). */
    private val scanCode = registerForActivityResult(ScanContract()) { result ->
        val invite = result.contents ?: return@registerForActivityResult
        val app = application as NoGameApp
        Thread { app.repo.pair(invite) }.start()
    }

    private fun scan() {
        scanCode.launch(
            ScanOptions()
                .setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                .setPrompt(getString(R.string.scan_prompt))
                .setBeepEnabled(false)
                .setOrientationLocked(false),
        )
    }

    override fun attachBaseContext(base: android.content.Context) {
        super.attachBaseContext(Language.wrap(base))
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val app = application as NoGameApp
        app.whenReady { opened = true }
        pendingEnd = intent?.getStringExtra(EXTRA_END)
        setContent {
            NoGameTheme {
                Ground {
                    // The core opens on its own thread: the ground alone, the moment it takes.
                    if (opened) {
                        UnlockGate(app.repo, pendingEnd, taken = { pendingEnd = null }) {
                            Root(app, resumes, ::scan) {
                                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                                    askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        intent.getStringExtra(EXTRA_END)?.let { pendingEnd = it }
    }

    override fun onResume() {
        super.onResume()
        resumes++
        val app = application as NoGameApp
        app.inFront = true
        app.whenReady { caughtUp(app) }
    }

    private fun caughtUp(app: NoGameApp) {
        // Bring the phone's time up to date and sync with the desktop (off
        // the UI thread), then the timer.
        Discovery.look(app) // where the desktop is now, for this sync and the next
        // Off the main thread: the core's database may be busy with a sync.
        Thread {
            app.repo.refreshAll()
            UsageReader.read(app)
            app.repo.syncNow(quiet = true)
        }.start()
        TimerService.update(app) // a session running, or the link wanted
    }

    override fun onPause() {
        (application as NoGameApp).inFront = false
        super.onPause()
    }
}

private enum class Tab(val label: Int, val icon: Int) {
    Home(R.string.home, R.drawable.ic_home),
    Tasks(R.string.tasks, R.drawable.ic_tasks),
    Notes(R.string.notes, R.drawable.ic_notes),
    Calendar(R.string.tab_calendar, R.drawable.ic_calendar),
    Stats(R.string.tab_stats, R.drawable.ic_stats),
}

@Composable
private fun Root(app: NoGameApp, resumes: Int, scan: () -> Unit, requestNotifications: () -> Unit) {
    val ctx = LocalContext.current
    val setupDone = remember(resumes) { Setup.done(ctx) }
    var settings by rememberSaveable { mutableStateOf(false) }
    var tab by rememberSaveable { mutableStateOf(Tab.Home) }
    val timer by app.repo.timer.collectAsState()
    val phone by app.prefs.settings.collectAsState()
    // While a session runs the timer is shown alone, unless its sheet's
    // Home or Notes was chosen; the next session shows it alone again.
    var browsing by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(timer.active) { if (!timer.active) browsing = false }
    val focusOnly = setupDone && !settings && timer.active && !browsing
    // Back: from Settings to Home, from the tabs during a session to the
    // timer; only from Home itself out of the app.
    BackHandler(settings) { settings = false }
    BackHandler(!settings && setupDone && timer.active && browsing) { browsing = false }
    BackHandler(!settings && setupDone && !focusOnly && !(timer.active && browsing) && tab != Tab.Home) { tab = Tab.Home }
    if (focusOnly) {
        Box(Modifier.fillMaxSize()) {
            FocusScreen(app.repo, phone, onNotes = { tab = Tab.Notes; browsing = true }, onHome = { tab = Tab.Home; browsing = true })
            Box(Modifier.safeDrawingPadding()) { ErrorBanner(app.repo) }
        }
        return
    }
    Column(Modifier.fillMaxSize().safeDrawingPadding()) {
        ErrorBanner(app.repo)
        if (setupDone && !settings && timer.active) BackToTimer(timer) { browsing = false }
        Box(Modifier.weight(1f)) {
            when {
                !setupDone -> SetupScreen(requestNotifications, resumes)
                settings -> SettingsScreen(app.repo, app.prefs, scan, requestNotifications, resumes) { settings = false }
                else -> Column {
                    TopBar(tab, app.repo) { settings = true }
                    TabPager(tab, { tab = it }, Modifier.weight(1f)) { t ->
                        when (t) {
                            Tab.Home -> SyncOnPull(app.repo) { HomeScreen(app.repo) }
                            Tab.Stats -> StatsScreen(app.repo)
                            Tab.Tasks -> TasksScreen(app.repo)
                            Tab.Calendar -> SyncOnPull(app.repo) { CalendarScreen(app.repo) }
                            Tab.Notes -> SyncOnPull(app.repo) { NotesScreen(app.repo) }
                        }
                    }
                }
            }
            // Above the Tasks tab's Add task button, as Material puts them.
            val overFab = setupDone && !settings && tab == Tab.Tasks
            Notices(app.repo, Modifier.align(Alignment.BottomCenter).padding(bottom = if (overFab) 80.dp else 0.dp))
        }
        if (setupDone && !settings) {
            NavigationBar(containerColor = Color(0xEB0A1416)) {
                for (t in Tab.entries) {
                    NavigationBarItem(
                        selected = tab == t,
                        onClick = { tab = t },
                        icon = { Icon(painterResource(t.icon), null, modifier = Modifier.size(20.dp)) },
                        label = { Text(stringResource(t.label), style = NG.caption.copy(color = if (tab == t) NG.ink else NG.muted)) },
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

/**
 * The tabs side by side: a swipe left or right moves to the next or the
 * previous one, as the bottom bar does. A swipe the page uses itself (the
 * Tasks tab's Daily and To-dos, the idle timer's mode) is the page's first;
 * at its edge the swipe moves the tab.
 */
@Composable
private fun TabPager(tab: Tab, onTab: (Tab) -> Unit, modifier: Modifier, page: @Composable (Tab) -> Unit) {
    val pager = rememberPagerState(initialPage = tab.ordinal) { Tab.entries.size }
    // A swipe that settles on a page chooses its tab.
    LaunchedEffect(pager) { snapshotFlow { pager.settledPage }.collect { onTab(Tab.entries[it]) } }
    // A tab chosen elsewhere (the bar, Back, the timer's sheet) brings its
    // page: sliding to a neighbour, jumping further.
    LaunchedEffect(tab) {
        val to = tab.ordinal
        if (pager.settledPage == to && !pager.isScrollInProgress) return@LaunchedEffect
        if (abs(pager.currentPage - to) <= 1) pager.animateScrollToPage(to) else pager.scrollToPage(to)
    }
    HorizontalPager(pager, modifier, verticalAlignment = Alignment.Top, key = { it }) { i ->
        Box(Modifier.fillMaxSize()) { page(Tab.entries[i]) }
    }
}

@Composable
private fun TopBar(tab: Tab, repo: Repo, openSettings: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            if (tab == Tab.Home) {
                Text(SimpleDateFormat(android.text.format.DateFormat.getBestDateTimePattern(currentLocale(), "EEEEMMMMd"), currentLocale()).format(Date()), style = NG.small)
                Text(stringResource(R.string.today), style = NG.heading.copy(fontSize = 24.sp))
            } else {
                Text(stringResource(tab.label), style = NG.heading.copy(fontSize = 24.sp))
            }
        }
        SyncStatus(repo)
        IconButton(onClick = openSettings) {
            Icon(painterResource(R.drawable.ic_settings), stringResource(R.string.settings), tint = NG.ink)
        }
    }
}

/** While a session runs and the tabs are shown: the time, and the way back to the timer alone. */
@Composable
private fun BackToTimer(t: TimerState, onClick: () -> Unit) {
    val step = when (t.phase) {
        "focus" -> stringResource(R.string.step_focus)
        "short_break" -> stringResource(R.string.step_short_break)
        "long_break" -> stringResource(R.string.step_long_break)
        else -> stringResource(R.string.session)
    }
    val flow = t.mode == "flow" && t.phase == "focus"
    val now = rememberNow(t.running)
    val brk = t.phase == "short_break" || t.phase == "long_break"
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)
            .background(NG.panel, RoundedCornerShape(NG.rTile))
            .border(1.dp, NG.stroke, RoundedCornerShape(NG.rTile))
            .clickable(onClick = onClick)
            .heightIn(min = 44.dp)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            "$step · ${clock(if (flow) t.elapsedAt(now) else t.remainingAt(now))}${if (t.paused) stringResource(R.string.paused_suffix) else ""}",
            style = NG.body.copy(fontFamily = NG.mono, fontWeight = FontWeight.SemiBold),
            modifier = Modifier.weight(1f),
        )
        Text(stringResource(R.string.back_to_timer), style = NG.small.copy(color = if (brk) NG.breakInk else NG.focusInk))
    }
}

/**
 * Whether the phone is in step with the desktop: when it last synced,
 * that it's syncing, or that it can't reach it. A tap syncs (or says
 * why it can't).
 */
@Composable
private fun SyncStatus(repo: Repo) {
    val desktop by repo.desktop.collectAsState()
    val syncing by repo.syncing.collectAsState()
    val problem by repo.syncProblem.collectAsState()
    if (!desktop.paired) return
    // Read again each minute: "1 min ago" moves on.
    var tick by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) {
        while (true) {
            kotlinx.coroutines.delay(60_000)
            tick++
        }
    }
    val res = LocalContext.current.resources
    val retry = stringResource(R.string.retry)
    val text = remember(desktop.lastSyncAt, syncing, problem, tick) {
        if (problem != null && !syncing) res.getString(R.string.not_synced) else syncedText(res, desktop.lastSyncAt, syncing, short = true)
    }
    Row(
        Modifier.heightIn(min = 48.dp).clickable(onClickLabel = stringResource(R.string.sync_now)) {
            val why = problem
            if (why != null && !syncing) repo.notify(why, retry) { Thread { repo.syncNow() }.start() }
            else Thread { repo.syncNow() }.start()
        }.padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(8.dp).background(if (problem != null) NG.emberInk else NG.breakInk, RoundedCornerShape(4.dp)))
        Spacer(Modifier.width(6.dp))
        Icon(painterResource(R.drawable.ic_sync), null, tint = NG.muted, modifier = Modifier.size(14.dp))
        Spacer(Modifier.width(4.dp))
        Text(text, style = NG.caption.copy(color = if (problem != null) NG.emberInk else NG.muted))
    }
}

/** The short messages at the screen's foot ("Done: Essay · Undo"). */
@Composable
private fun Notices(repo: Repo, modifier: Modifier) {
    val notice by repo.notice.collectAsState()
    val host = remember { SnackbarHostState() }
    LaunchedEffect(notice) {
        val n = notice ?: return@LaunchedEffect
        val r = host.showSnackbar(n.text, actionLabel = n.action, withDismissAction = n.action == null, duration = SnackbarDuration.Short)
        if (r == SnackbarResult.ActionPerformed) n.run()
        repo.clearNotice(n)
    }
    SnackbarHost(host, modifier.padding(8.dp)) { data ->
        Snackbar(data, shape = RoundedCornerShape(NG.rControl), containerColor = Color(0xFF1E3133), contentColor = NG.ink, actionColor = NG.accentInk, dismissActionContentColor = NG.muted)
    }
}

/** What the core last refused or failed at ("Stop a focus session needs unlocking first"). */
@Composable
private fun ErrorBanner(repo: Repo) {
    val error by repo.error.collectAsState()
    val msg = error ?: return
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)
            .background(Color(0x33BD413D), RoundedCornerShape(NG.rTile)).padding(start = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(msg, style = NG.small.copy(color = NG.emberInk), modifier = Modifier.weight(1f))
        TextButton(onClick = { repo.clearError() }) { Text(stringResource(R.string.ok), style = NG.small.copy(color = NG.ink), maxLines = 1, overflow = TextOverflow.Ellipsis) }
    }
}
