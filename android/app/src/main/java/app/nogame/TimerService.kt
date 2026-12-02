package app.nogame

import android.Manifest
import android.app.AlarmManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.media.AudioAttributes
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.Looper
import android.os.SystemClock
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.widget.Toast
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import app.nogame.ui.clock

/**
 * The one foreground service (docs/android/DESIGN.md, The service), in
 * two modes:
 *
 * - linked: no session, the desktop paired, on Wi-Fi, "Stay linked" on.
 *   It holds the link to the desktop's timer open (so a session started
 *   there starts here at once), under a quiet notification.
 * - session: a session runs, here or on the desktop. The ongoing
 *   notification counts down, with Pause and Stop; the phone buzzes when
 *   a step ends, and counts (and buzzes at) pickups during focus.
 *
 * Off otherwise. [update] starts it when either applies; it stops itself
 * when neither does.
 */
class TimerService : Service() {
    private val main = Handler(Looper.getMainLooper())
    // The service's own thread: the core (and its database) is asked from
    // here, never on the main thread, which a sync could hold up.
    private val thread = HandlerThread("timer-service").apply { start() }
    private val work = Handler(thread.looper)
    private val app get() = application as NoGameApp
    private var mode = Mode.Off
    private var last: TimerState? = null
    /** When the last step ended (elapsedRealtime): pickups just after aren't counted. */
    private var stepEndedAt = 0L
    private var shownKey = ""

    private enum class Mode { Off, Linked, Session }

    // A look every few seconds, in case an event was missed; the step-end
    // alarm and the timer's own events (update) bring one at once.
    private val tick = object : Runnable {
        override fun run() {
            check()
            work.postDelayed(this, TICK_MS)
        }
    }

    private val unlocked = object : BroadcastReceiver() {
        override fun onReceive(ctx: Context, intent: Intent) {
            if (intent.action == Intent.ACTION_USER_PRESENT) work.post { pickedUp() }
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        running = this
        channels(this)
        ContextCompat.registerReceiver(this, unlocked, IntentFilter(Intent.ACTION_USER_PRESENT), ContextCompat.RECEIVER_NOT_EXPORTED)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        // Android wants the notification at once.
        val s = app.repo.timer.value
        goForeground(if (s.active) sessionNotification(s) else linkedNotification())
        when (intent?.action) {
            ACTION_PAUSE -> command(if (s.paused) "resume" else "pause")
            ACTION_STOP -> command("stop")
        }
        work.removeCallbacks(tick)
        work.post(tick)
        return START_STICKY
    }

    override fun onDestroy() {
        work.removeCallbacksAndMessages(null)
        thread.quitSafely()
        unregisterReceiver(unlocked)
        cancelAlarm()
        if (running === this) running = null
        app.core.stopLink()
        super.onDestroy()
    }

    /** Asks for a look, on the service's thread. */
    fun checkSoon() {
        work.post { check() }
    }

    /** Every few seconds, at the step-end alarm and at each timer change: which mode, and what to show. On the service's thread. */
    private fun check() {
        val repo = app.repo
        repo.refreshTimer()
        val s = repo.timer.value
        val prev = last
        last = s
        if (prev != null && prev.active && prev.running && stepKey(prev) != stepKey(s) &&
            prev.endsAt > 0 && prev.endsAt - System.currentTimeMillis() < 2500
        ) {
            // The step ran out (not stopped or skipped by hand).
            stepEndedAt = SystemClock.elapsedRealtime()
            if (app.prefs.settings.value.vibrateStep) buzz(this, STEP_END)
        }
        repo.trackSession(s)
        FocusDnd.follow(this, s)
        val want = when {
            s.active -> Mode.Session
            wantLinked(this) -> Mode.Linked
            else -> Mode.Off
        }
        if (want == Mode.Off) {
            stopSelf()
            return
        }
        // The link stays open in a session too, if wanted: the desktop may
        // stop it.
        if (wantLinked(this)) app.core.startLink() else app.core.stopLink()
        val key = "$want ${stepKey(s)} ${s.paused} ${s.taskTitle} ${repo.sessionPickups.value}"
        if (key != shownKey || want != mode) {
            shownKey = key
            mode = want
            val n = if (want == Mode.Session) sessionNotification(s) else linkedNotification()
            getSystemService(NotificationManager::class.java).notify(NOTE_ID, n)
            alarmAt(if (s.running && s.endsAt > 0) s.endsAt else 0)
        }
    }

    private fun stepKey(s: TimerState) = "${s.phase} ${s.startedAt}"

    private fun pickedUp() {
        val s = app.repo.timer.value
        if (s.phase != "focus" || s.paused) return
        if (SystemClock.elapsedRealtime() - stepEndedAt < 30_000) return // answering the timer
        // Wait to see where the unlock lands: in No-Game, it's checking the timer.
        work.postDelayed({
            if (app.inFront) return@postDelayed
            app.repo.addPickup(System.currentTimeMillis())
            if (app.prefs.settings.value.vibratePickup) buzz(this, PICKUP)
            check()
        }, 1500)
    }

    private fun command(name: String) {
        app.repo.command(name) { err ->
            when {
                // Stop needs an unlock: the app opens on it, to give it there.
                err != null && name == "stop" && err.contains("unlock") -> main.post {
                    app.repo.clearError()
                    startActivity(
                        Intent(this, MainActivity::class.java)
                            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
                            .putExtra(MainActivity.EXTRA_END, "stop"),
                    )
                }
                // Refused otherwise: say why.
                err != null -> main.post { Toast.makeText(this, err, Toast.LENGTH_LONG).show() }
            }
            checkSoon()
        }
    }

    private fun goForeground(n: Notification) {
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTE_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTE_ID, n)
        }
    }

    private fun openApp() = PendingIntent.getActivity(
        this, 0, Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE,
    )

    private fun action(name: String) = PendingIntent.getService(
        this, name.hashCode(), Intent(this, TimerService::class.java).setAction(name),
        PendingIntent.FLAG_IMMUTABLE,
    )

    private fun sessionNotification(s: TimerState): Notification {
        val step = when (s.phase) {
            "focus" -> getString(R.string.step_focus)
            "short_break" -> getString(R.string.step_short_break)
            "long_break" -> getString(R.string.step_long_break)
            else -> getString(R.string.session)
        }
        val b = NotificationCompat.Builder(this, CH_SESSION)
            .setSmallIcon(R.drawable.ic_notify)
            .setContentTitle(if (s.paused) getString(R.string.paused_title, step) else step)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_STOPWATCH)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setContentIntent(openApp())
            .addAction(
                if (s.paused) R.drawable.ic_play else R.drawable.ic_pause,
                getString(if (s.paused) R.string.resume else R.string.pause),
                action(ACTION_PAUSE),
            )
            .addAction(R.drawable.ic_stop, getString(R.string.stop), action(ACTION_STOP))
        val text = buildList {
            if (s.taskTitle.isNotEmpty()) add(s.taskTitle)
            if (s.remote && s.startedBy.isEmpty()) add(getString(R.string.on_your_computer))
            val n = app.repo.sessionPickups.value
            if (n > 0) add(resources.getQuantityString(R.plurals.pickups_count, n, n))
        }.joinToString(" · ")
        if (text.isNotEmpty()) b.setContentText(text)
        val flow = s.mode == "flow" && s.phase == "focus"
        if (!s.paused && s.running) {
            // Android counts the time itself.
            b.setUsesChronometer(true).setShowWhen(true)
            if (flow) {
                b.setWhen(System.currentTimeMillis() - s.elapsedMs)
            } else {
                b.setWhen(System.currentTimeMillis() + s.remainingMs).setChronometerCountDown(true)
            }
        } else {
            b.setShowWhen(false)
            val left = clock(if (flow) s.elapsedMs else s.remainingMs)
            b.setSubText(if (flow) left else getString(R.string.time_left, left))
        }
        return b.build()
    }

    private fun linkedNotification(): Notification {
        val name = app.repo.desktop.value.name.ifEmpty { getString(R.string.your_computer) }
        return NotificationCompat.Builder(this, CH_LINKED)
            .setSmallIcon(R.drawable.ic_notify)
            .setContentTitle(getString(R.string.linked_with, name))
            .setContentText(getString(R.string.linked_text))
            .setOngoing(true)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .setContentIntent(openApp())
            .build()
    }

    /** Wakes the service at the step's end, even in Doze, for its buzz. */
    private fun alarmAt(at: Long) {
        val am = getSystemService(AlarmManager::class.java)
        val pi = alarmIntent()
        am.cancel(pi)
        if (at <= 0) return
        val exact = Build.VERSION.SDK_INT < 31 || am.canScheduleExactAlarms()
        if (exact) {
            am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at + 300, pi)
        } else {
            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at + 300, pi)
        }
    }

    private fun cancelAlarm() = getSystemService(AlarmManager::class.java).cancel(alarmIntent())

    private fun alarmIntent() = PendingIntent.getBroadcast(
        this, 1, Intent(this, StepAlarm::class.java), PendingIntent.FLAG_IMMUTABLE,
    )

    companion object {
        const val ACTION_PAUSE = "app.nogame.PAUSE"
        const val ACTION_STOP = "app.nogame.STOP"
        private const val NOTE_ID = 1
        private const val TICK_MS = 5_000L
        private const val CH_SESSION = "session"
        private const val CH_LINKED = "linked"

        /** A step's end: one long buzz. A pickup: a short double one, unlike Android's own. */
        private val STEP_END = longArrayOf(0, 600)
        private val PICKUP = longArrayOf(0, 70, 90, 70)

        @Volatile
        var running: TimerService? = null
            private set

        /** Starts the service if a session runs or the link is wanted; it stops itself otherwise. */
        fun update(ctx: Context) {
            val app = ctx.applicationContext as NoGameApp
            if (!app.ready) return
            val r = running
            if (r != null) {
                r.checkSoon()
                return
            }
            if (!app.repo.timer.value.active && !wantLinked(ctx)) {
                app.core.stopLink()
                return
            }
            try {
                val intent = Intent(ctx, TimerService::class.java)
                if (app.inFront) {
                    // On screen, a plain start is allowed, and has no deadline
                    // for the notification (a foreground start must show it
                    // within seconds, which a slow phone starting up can miss).
                    ctx.startService(intent)
                } else {
                    ContextCompat.startForegroundService(ctx, intent)
                }
            } catch (e: Exception) {
                // In the background, Android 12 and later refuse unless the
                // app may ignore battery optimisation (Setup asks): the app
                // starts it when it's next opened.
            }
        }

        /** Stay linked: on, the desktop paired, and on Wi-Fi. */
        fun wantLinked(ctx: Context): Boolean {
            val app = ctx.applicationContext as NoGameApp
            if (!app.prefs.settings.value.stayLinked || !app.repo.desktop.value.paired) return false
            val cm = ctx.getSystemService(ConnectivityManager::class.java)
            val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
            return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
        }

        fun channels(ctx: Context) {
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(
                NotificationChannel(CH_SESSION, ctx.getString(R.string.session), NotificationManager.IMPORTANCE_LOW).apply {
                    description = ctx.getString(R.string.channel_session_what)
                    setShowBadge(false)
                },
            )
            nm.createNotificationChannel(
                NotificationChannel(CH_LINKED, ctx.getString(R.string.channel_linked), NotificationManager.IMPORTANCE_MIN).apply {
                    description = ctx.getString(R.string.channel_linked_what)
                    setShowBadge(false)
                },
            )
        }

        /**
         * Buzzes as an alarm, so Do Not Disturb (which a session may turn
         * on) doesn't silence it.
         */
        fun buzz(ctx: Context, pattern: LongArray) {
            if (ContextCompat.checkSelfPermission(ctx, Manifest.permission.VIBRATE) != PackageManager.PERMISSION_GRANTED) return
            val v = if (Build.VERSION.SDK_INT >= 31) {
                ctx.getSystemService(VibratorManager::class.java).defaultVibrator
            } else {
                @Suppress("DEPRECATION")
                ctx.getSystemService(Vibrator::class.java)
            }
            if (!v.hasVibrator()) return
            val effect = VibrationEffect.createWaveform(pattern, -1)
            if (Build.VERSION.SDK_INT >= 33) {
                v.vibrate(effect, VibrationAttributes.createForUsage(VibrationAttributes.USAGE_ALARM))
            } else {
                @Suppress("DEPRECATION")
                v.vibrate(effect, AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).build())
            }
        }
    }
}

/** The step-end alarm: the service looks at once (the buzz, the next step's notification). */
class StepAlarm : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        TimerService.running?.checkSoon() ?: TimerService.update(ctx)
    }
}
