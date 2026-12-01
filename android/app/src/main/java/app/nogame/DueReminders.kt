package app.nogame

import android.app.AlarmManager
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationCompat
import java.util.Calendar

/**
 * A notification when a to-do is due (Phone settings, on unless turned
 * off): at its time, or at 9:00 on its day when it has none (a date
 * alone is due at 23:59). One alarm, for the next reminder; set again
 * each time the tasks change (here or synced from the computer), at each
 * reminder, and after the phone restarts. Each reminder shows once, with
 * Done to tick the to-do off.
 */
object DueReminders {
    private const val CHANNEL = "reminders"
    private const val ACTION_FIRE = "app.nogame.REMIND"
    private const val ACTION_DONE = "app.nogame.REMIND_DONE"
    private const val EXTRA_TASK = "task"
    private const val MORNING_HOUR = 9
    /** A reminder missed (the phone off) still shows this long after. */
    private const val GRACE_MS = 6 * 3_600_000L

    /** When the to-do due at dueAt is reminded: its time, or 9:00 that day for a date alone. */
    fun remindAt(dueAt: Long): Long {
        val c = Calendar.getInstance().apply { timeInMillis = dueAt }
        if (c.get(Calendar.HOUR_OF_DAY) == 23 && c.get(Calendar.MINUTE) == 59) {
            c.set(Calendar.HOUR_OF_DAY, MORNING_HOUR)
            c.set(Calendar.MINUTE, 0)
            c.set(Calendar.SECOND, 0)
            c.set(Calendar.MILLISECOND, 0)
        }
        return c.timeInMillis
    }

    private fun key(t: TaskItem) = "${t.id}@${t.dueAt}"

    /** The to-dos that are reminded: not done, not daily, with a due date. */
    private fun due(tasks: List<TaskItem>) = tasks.filter { !it.done && !it.daily && it.dueAt > 0 }

    /** Sets the alarm for the next reminder, from the app's tasks (once the core is open). */
    fun schedule(ctx: Context) {
        val app = ctx.applicationContext as NoGameApp
        app.whenReady { schedule(ctx, app.prefs, app.repo.tasks.value) }
    }

    /** Sets the alarm for the next reminder among tasks; none, none set. */
    fun schedule(ctx: Context, prefs: Prefs, tasks: List<TaskItem>) {
        val am = ctx.getSystemService(AlarmManager::class.java)
        val fire = fireIntent(ctx)
        val now = System.currentTimeMillis()
        val shown = prefs.reminded
        // Forget reminders of to-dos gone, done or moved.
        val keep = due(tasks).map(::key).toSet()
        if (!keep.containsAll(shown)) prefs.reminded = shown.intersect(keep)
        val next = if (!prefs.settings.value.remindDue) null else due(tasks)
            .filter { key(it) !in shown }
            .map { remindAt(it.dueAt) }
            .filter { it > now - GRACE_MS }
            .minOrNull()
        if (next == null) {
            am.cancel(fire)
            return
        }
        val at = maxOf(next, now + 1_000)
        if (Build.VERSION.SDK_INT < 31 || am.canScheduleExactAlarms()) {
            am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, fire)
        } else {
            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, fire)
        }
    }

    /** The alarm went off: the reminders due show, and the next is set. */
    internal fun fire(ctx: Context) {
        val app = ctx.applicationContext as NoGameApp
        app.whenReady {
            Thread {
                app.repo.refreshTasks()
                val prefs = app.prefs
                val tasks = app.repo.tasks.value
                val now = System.currentTimeMillis()
                if (prefs.settings.value.remindDue) {
                    val shown = prefs.reminded.toMutableSet()
                    for (t in due(tasks)) {
                        val at = remindAt(t.dueAt)
                        if (key(t) in shown || at > now + 30_000 || at < now - GRACE_MS) continue
                        show(ctx, t, at != t.dueAt)
                        shown += key(t)
                    }
                    prefs.reminded = shown
                }
                schedule(ctx, prefs, tasks)
            }.start()
        }
    }

    private fun show(ctx: Context, t: TaskItem, dayOnly: Boolean) {
        val nm = ctx.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL, ctx.getString(R.string.reminders), NotificationManager.IMPORTANCE_DEFAULT).apply {
                description = ctx.getString(R.string.remind_channel_what)
            },
        )
        val open = PendingIntent.getActivity(
            ctx, 0, Intent(ctx, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        val done = PendingIntent.getBroadcast(
            ctx, t.id.toInt(),
            Intent(ctx, DueAlarm::class.java).setAction(ACTION_DONE).putExtra(EXTRA_TASK, t.id),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val n = NotificationCompat.Builder(ctx, CHANNEL)
            .setSmallIcon(R.drawable.ic_tasks)
            .setContentTitle(t.title)
            .setContentText(ctx.getString(if (dayOnly) R.string.remind_due_today else R.string.remind_due_now))
            .setContentIntent(open)
            .setAutoCancel(true)
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .addAction(R.drawable.ic_check, ctx.getString(R.string.remind_done), done)
            .build()
        try {
            nm.notify(notificationId(t.id), n)
        } catch (e: SecurityException) {
            // Notifications not allowed: nothing to show.
        }
    }

    private fun notificationId(task: Long) = 1000 + (task % 100_000).toInt()

    /** Done from the notification: the to-do ticked off, the notification gone. */
    internal fun done(ctx: Context, task: Long) {
        ctx.getSystemService(NotificationManager::class.java).cancel(notificationId(task))
        val app = ctx.applicationContext as NoGameApp
        app.whenReady { Thread { app.repo.setTaskDone(task, true) }.start() }
    }

    private fun fireIntent(ctx: Context) = PendingIntent.getBroadcast(
        ctx, 0, Intent(ctx, DueAlarm::class.java).setAction(ACTION_FIRE),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    internal fun handle(ctx: Context, intent: Intent) {
        when (intent.action) {
            ACTION_FIRE -> fire(ctx)
            ACTION_DONE -> done(ctx, intent.getLongExtra(EXTRA_TASK, 0))
            // The phone restarted, or No-Game was updated: alarms are gone.
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> schedule(ctx)
        }
    }
}

/** The reminders' alarm, their Done, and the phone's restart. */
class DueAlarm : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) = DueReminders.handle(ctx, intent)
}
