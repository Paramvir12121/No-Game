package app.nogame.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import android.os.SystemClock
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.nogame.Repo

/**
 * A tab's content that syncs when pulled down (with the desktop, if
 * paired; else it reads its data again).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SyncOnPull(repo: Repo, content: @Composable () -> Unit) {
    val syncing by repo.syncing.collectAsState()
    PullToRefreshBox(
        isRefreshing = syncing,
        onRefresh = {
            Thread { if (repo.desktop.value.paired) repo.syncNow() else repo.refreshAll() }.start()
        },
        modifier = Modifier.fillMaxSize(),
    ) { content() }
}

/** A section's title, with what sums it up on the right ("2 of 5 done"). */
@Composable
fun SectionTitle(title: String, modifier: Modifier = Modifier, summary: String = "") {
    Row(modifier.fillMaxWidth().padding(top = 4.dp, bottom = 8.dp), verticalAlignment = Alignment.Bottom) {
        Text(title, style = NG.heading.copy(fontSize = 16.sp), modifier = Modifier.weight(1f).semantics { heading() })
        if (summary.isNotEmpty()) Text(summary, style = NG.small)
    }
}

/** What an empty list is for, and how to fill it. */
@Composable
fun EmptyHint(title: String, text: String) {
    Column(Modifier.fillMaxWidth().padding(vertical = 12.dp)) {
        Text(title, style = NG.body)
        Text(text, style = NG.small, modifier = Modifier.padding(top = 2.dp))
    }
}

/** A box for a list's foot: room above the floating button. */
@Composable
fun FabRoom() = Box(Modifier.padding(bottom = 88.dp))

/**
 * The clock the timer's time is shown by (SystemClock.elapsedRealtime),
 * moving on while running: the time left is worked out from it, so the
 * screens don't ask the core each second.
 */
@Composable
fun rememberNow(running: Boolean): Long {
    var now by remember { mutableLongStateOf(SystemClock.elapsedRealtime()) }
    LaunchedEffect(running) {
        now = SystemClock.elapsedRealtime()
        while (running) {
            delay(500)
            now = SystemClock.elapsedRealtime()
        }
    }
    return now
}

/**
 * What load reads from the core, read off the main thread (the database
 * may be busy with a sync): initial until it's read, then the last read
 * while keys change and it's read again.
 */
@Composable
fun <T> rememberLoaded(initial: T, vararg keys: Any?, load: () -> T): T {
    var v by remember { mutableStateOf(initial) }
    LaunchedEffect(*keys) {
        v = withContext(Dispatchers.IO) {
            try {
                load()
            } catch (e: Exception) {
                initial
            }
        }
    }
    return v
}

/**
 * The phone's language as the screen knows it: read from the composition,
 * so a change of language draws the screen again (Locale.getDefault()
 * isn't watched).
 */
@Composable
fun currentLocale(): java.util.Locale = androidx.compose.ui.platform.LocalConfiguration.current.locales[0]
