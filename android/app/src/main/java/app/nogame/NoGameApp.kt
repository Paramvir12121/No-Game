package app.nogame

import android.app.Application
import android.os.Build
import android.provider.Settings
import app.nogame.mobile.Core
import app.nogame.mobile.Mobile

/**
 * The app: opens No-Game's core (the Go library, the same timer, tasks and
 * stats as the desktop) once, and schedules the hourly usage reading.
 */
class NoGameApp : Application() {
    lateinit var core: Core
        private set
    lateinit var repo: Repo
        private set

    override fun onCreate() {
        super.onCreate()
        core = Mobile.open(filesDir.path, deviceName())
        repo = Repo(core)
        UsageWorker.schedule(this)
        SyncWorker.schedule(this)
    }

    /** The phone's name as the user set it ("Pixel 8"), else its model. */
    private fun deviceName(): String {
        val set = Settings.Global.getString(contentResolver, Settings.Global.DEVICE_NAME)
        return if (set.isNullOrBlank()) Build.MODEL else set
    }
}
