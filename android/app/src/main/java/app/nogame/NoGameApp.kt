package app.nogame

import android.app.Application
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import app.nogame.mobile.Core
import app.nogame.mobile.Mobile
import java.util.concurrent.CountDownLatch

/**
 * The app: opens No-Game's core (the Go library, the same timer, tasks and
 * stats as the desktop) once, and schedules the hourly usage reading.
 *
 * The core opens on its own thread, so the first frame needn't wait for
 * the database: the screen shows the ground until [ready], and work that
 * needs the core waits for it ([whenReady]; [core] and [repo] wait too).
 */
class NoGameApp : Application() {
    private val opened = CountDownLatch(1)
    private lateinit var openedCore: Core
    private lateinit var openedRepo: Repo
    private val waiting = mutableListOf<() -> Unit>()
    private val main by lazy { Handler(Looper.getMainLooper()) }

    /** The core; waits for it to open. */
    val core: Core get() { opened.await(); return openedCore }
    /** The screens' state; waits for the core to open. */
    val repo: Repo get() { opened.await(); return openedRepo }

    lateinit var prefs: Prefs
        private set
    /** No-Game is on screen (a pickup landing here isn't counted). */
    @Volatile
    var inFront = false
    /** The core and the screens' state are open (a core event can come before). */
    val ready get() = opened.count == 0L

    override fun attachBaseContext(base: android.content.Context) {
        super.attachBaseContext(Language.wrap(base))
    }

    override fun onCreate() {
        super.onCreate()
        prefs = Prefs(this)
        Thread({
            openedCore = Mobile.open(filesDir.path, deviceName())
            openedRepo = Repo(this, openedCore, prefs) {
                TimerService.update(this)
                QuickTimer.refresh(this)
            }
            opened.countDown()
            main.post {
                val run = synchronized(waiting) { waiting.toList().also { waiting.clear() } }
                run.forEach { it() }
                UsageWorker.schedule(this)
                SyncWorker.schedule(this)
                NetworkWatch.start(this)
                QuickTimer.refresh(this)
                // A session that ended while the app was stopped: Do Not Disturb back.
                FocusDnd.follow(this, openedRepo.timer.value)
            }
        }, "core-open").start()
    }

    /** Runs block on the main thread once the core is open: now, if it is. */
    fun whenReady(block: () -> Unit) {
        synchronized(waiting) {
            if (!ready) {
                waiting += block
                return
            }
        }
        if (Looper.myLooper() == Looper.getMainLooper()) block() else main.post(block)
    }

    /** The phone's name as the user set it ("Pixel 8"), else its model. */
    private fun deviceName(): String {
        val set = Settings.Global.getString(contentResolver, Settings.Global.DEVICE_NAME)
        return if (set.isNullOrBlank()) Build.MODEL else set
    }
}
