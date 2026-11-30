package app.nogame

import android.content.Context
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import java.util.concurrent.TimeUnit

/**
 * Syncs with the paired desktop in the background: every 15 minutes (the
 * least Android allows) while on Wi-Fi. The app also syncs when it opens.
 * The desktop off, or another Wi-Fi: it tries again next time.
 */
class SyncWorker(ctx: Context, params: WorkerParameters) : CoroutineWorker(ctx, params) {
    override suspend fun doWork(): Result {
        val app = applicationContext as NoGameApp
        UsageReader.read(app) // the latest phone time goes with it
        app.repo.syncNow(quiet = true)
        return Result.success()
    }

    companion object {
        fun schedule(ctx: Context) {
            val wifi = Constraints.Builder().setRequiredNetworkType(NetworkType.UNMETERED).build()
            val req = PeriodicWorkRequestBuilder<SyncWorker>(15, TimeUnit.MINUTES).setConstraints(wifi).build()
            WorkManager.getInstance(ctx).enqueueUniquePeriodicWork("sync", ExistingPeriodicWorkPolicy.KEEP, req)
        }
    }
}
