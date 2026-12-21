package app.nogame

import android.app.AppOpsManager
import android.app.usage.UsageEvents
import android.app.usage.UsageStatsManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Process
import android.util.Log
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import org.json.JSONArray
import org.json.JSONObject
import java.util.concurrent.TimeUnit

/**
 * Reads which apps were used, from Android's own record of it, and hands
 * the events to the core, which counts the time (mobile/usage.go). Android
 * keeps the events itself, so nothing is lost while No-Game isn't running:
 * each reading picks up where the last ended.
 */
object UsageReader {
    /** No-Game's phone app and Voxel Study's. */
    private val OURS = setOf("app.nogame", "app.voxelstudy")

    /** Whether the user has given No-Game usage access. */
    fun allowed(ctx: Context): Boolean {
        val ops = ctx.getSystemService(AppOpsManager::class.java)
        return ops.unsafeCheckOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), ctx.packageName) ==
            AppOpsManager.MODE_ALLOWED
    }

    /**
     * Reads the events since the last reading into the core. One reading
     * at a time (the app, the hourly worker and the sync worker all read):
     * two at once would read the same events. A reading that fails is
     * logged; the next starts from where this one would have.
     */
    @Synchronized
    fun read(app: NoGameApp) {
        try {
            readNow(app)
        } catch (e: Exception) {
            Log.w("NoGame", "reading app usage", e)
        }
    }

    private fun readNow(app: NoGameApp) {
        if (!allowed(app)) return
        val core = app.core
        val from = core.usageFrom()
        val to = System.currentTimeMillis()
        if (to <= from) return
        val usm = app.getSystemService(UsageStatsManager::class.java)
        val events = usm.queryEvents(from, to)
        val list = JSONArray()
        val labels = JSONObject()
        val pm = app.packageManager
        val e = UsageEvents.Event()
        while (events.hasNextEvent()) {
            events.getNextEvent(e)
            val type = when (e.eventType) {
                UsageEvents.Event.ACTIVITY_RESUMED -> "resumed"
                UsageEvents.Event.ACTIVITY_PAUSED -> "paused"
                UsageEvents.Event.SCREEN_INTERACTIVE -> "screen_on"
                UsageEvents.Event.SCREEN_NON_INTERACTIVE -> "screen_off"
                else -> continue
            }
            // The other phone app built from this code counts as this one:
            // time in either isn't time spent on the phone.
            val pkg = e.packageName?.let { if (it in OURS) app.packageName else it } ?: ""
            list.put(JSONObject().put("t", type).put("pkg", pkg).put("at", e.timeStamp))
            if (pkg.isNotEmpty() && !labels.has(pkg)) labels.put(pkg, label(pm, pkg))
        }
        val batch = JSONObject()
            .put("from", from)
            .put("to", to)
            .put("self", app.packageName)
            .put("home", homePackage(app))
            .put("events", list)
            .put("labels", labels)
        core.addUsage(batch.toString())
        app.repo.refreshToday()
    }

    private fun label(pm: PackageManager, pkg: String): String = try {
        pm.getApplicationLabel(pm.getApplicationInfo(pkg, 0)).toString()
    } catch (e: PackageManager.NameNotFoundException) {
        pkg
    }

    /** The launcher (the home screen), counted as "Home screen". */
    private fun homePackage(ctx: Context): String {
        val home = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
        return ctx.packageManager.resolveActivity(home, PackageManager.MATCH_DEFAULT_ONLY)?.activityInfo?.packageName ?: ""
    }
}

/** The hourly reading, run by WorkManager whether No-Game is open or not. */
class UsageWorker(ctx: Context, params: WorkerParameters) : CoroutineWorker(ctx, params) {
    override suspend fun doWork(): Result {
        UsageReader.read(applicationContext as NoGameApp)
        return Result.success()
    }

    companion object {
        fun schedule(ctx: Context) {
            val req = PeriodicWorkRequestBuilder<UsageWorker>(1, TimeUnit.HOURS).build()
            WorkManager.getInstance(ctx).enqueueUniquePeriodicWork("usage", ExistingPeriodicWorkPolicy.KEEP, req)
        }
    }
}
