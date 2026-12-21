package app.nogame

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.SystemClock
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.view.View
import android.widget.RemoteViews

/**
 * The timer outside the app: a home-screen widget and a Quick Settings
 * tile, each with the step, the time left and one button, start or
 * pause. Both are drawn again at each timer change (the core's "timer"
 * event); the widget's clock counts down on its own between.
 */
object QuickTimer {
    /** Start, pause or resume: what the one button means now. */
    fun toggle(ctx: Context) {
        val app = ctx.applicationContext as NoGameApp
        app.whenReady {
            val s = app.repo.timer.value
            val name = when {
                !s.active -> "start"
                s.paused -> "resume"
                else -> "pause"
            }
            // Start names the chosen task (0 would be none).
            app.repo.command(name, if (name == "start") s.taskId else 0) { refresh(app) }
        }
    }

    /** Draws the widgets and the tile again. */
    fun refresh(ctx: Context) {
        val app = ctx.applicationContext as NoGameApp
        if (!app.ready) return
        val wm = AppWidgetManager.getInstance(app)
        val ids = wm.getAppWidgetIds(ComponentName(app, TimerWidget::class.java))
        if (ids.isNotEmpty()) wm.updateAppWidget(ids, views(app, app.repo.timer.value))
        try {
            TileService.requestListeningState(app, ComponentName(app, TimerTile::class.java))
        } catch (e: Exception) {
            // No tile added: nothing to draw.
        }
    }

    fun stepName(ctx: Context, s: TimerState): String = ctx.getString(
        when (s.phase) {
            "focus" -> R.string.step_focus
            "short_break" -> R.string.step_short_break
            "long_break" -> R.string.step_long_break
            else -> if (s.next == "focus") R.string.ready_to_focus else R.string.break_next
        },
    )

    /** The time left (or, in flow, so far) now, as 25:00. */
    fun clock(s: TimerState): String {
        val now = SystemClock.elapsedRealtime()
        val ms = if (!s.active) s.nextMs else if (s.mode == "flow" && s.phase == "focus") s.elapsedAt(now) else s.remainingAt(now)
        val sec = (ms + 999) / 1000
        return if (sec >= 3600) "%d:%02d:%02d".format(sec / 3600, sec / 60 % 60, sec % 60) else "%02d:%02d".format(sec / 60, sec % 60)
    }

    private fun views(app: NoGameApp, s: TimerState): RemoteViews {
        val v = RemoteViews(app.packageName, R.layout.widget_timer)
        val step = stepName(app, s) + if (s.paused) app.getString(R.string.paused_suffix) else ""
        v.setTextViewText(R.id.widget_step, step)
        val stepColor = if (s.phase == "focus" || !s.active) R.color.widget_focus else R.color.widget_break
        // By its name where Android can: it then follows day and night.
        if (Build.VERSION.SDK_INT >= 31) v.setColor(R.id.widget_step, "setTextColor", stepColor)
        else v.setTextColor(R.id.widget_step, app.getColor(stepColor))
        if (s.active) {
            val now = SystemClock.elapsedRealtime()
            val up = s.mode == "flow" && s.phase == "focus"
            val base = if (up) now - s.elapsedAt(now) else now + s.remainingAt(now)
            v.setViewVisibility(R.id.widget_time, View.VISIBLE)
            v.setViewVisibility(R.id.widget_idle, View.GONE)
            v.setChronometer(R.id.widget_time, base, null, s.running && !s.paused)
            v.setChronometerCountDown(R.id.widget_time, !up)
        } else {
            v.setViewVisibility(R.id.widget_time, View.GONE)
            v.setViewVisibility(R.id.widget_idle, View.VISIBLE)
            v.setTextViewText(R.id.widget_idle, clock(s))
        }
        v.setTextViewText(R.id.widget_task, s.taskTitle.ifEmpty { app.getString(if (s.active) R.string.no_task else R.string.tap_play) })
        val playing = s.active && !s.paused
        v.setImageViewResource(R.id.widget_toggle, if (playing) R.drawable.ic_pause else R.drawable.ic_play)
        v.setContentDescription(R.id.widget_toggle, app.getString(if (!s.active) R.string.start else if (s.paused) R.string.resume else R.string.pause))
        v.setOnClickPendingIntent(
            R.id.widget_toggle,
            PendingIntent.getBroadcast(
                app, 0, Intent(app, TimerWidget::class.java).setAction(ACTION_TOGGLE),
                PendingIntent.FLAG_IMMUTABLE,
            ),
        )
        v.setOnClickPendingIntent(
            R.id.widget_root,
            PendingIntent.getActivity(
                app, 0, Intent(app, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE,
            ),
        )
        return v
    }

    const val ACTION_TOGGLE = "app.nogame.TOGGLE"
}

/** The home-screen widget: see [QuickTimer]. */
class TimerWidget : AppWidgetProvider() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (intent.action == QuickTimer.ACTION_TOGGLE) {
            QuickTimer.toggle(ctx)
            return
        }
        super.onReceive(ctx, intent)
    }

    override fun onUpdate(ctx: Context, wm: AppWidgetManager, ids: IntArray) {
        (ctx.applicationContext as NoGameApp).whenReady { QuickTimer.refresh(ctx) }
    }
}

/** The Quick Settings tile: on while a step runs; a tap starts or pauses. */
class TimerTile : TileService() {
    override fun onStartListening() {
        super.onStartListening()
        val app = applicationContext as NoGameApp
        app.whenReady { draw(app) }
    }

    override fun onClick() {
        super.onClick()
        QuickTimer.toggle(this)
    }

    private fun draw(app: NoGameApp) {
        val tile = qsTile ?: return
        val s = app.repo.timer.value
        tile.state = if (s.active && !s.paused) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        tile.label = if (s.active) QuickTimer.stepName(this, s) else getString(R.string.tile_label)
        tile.subtitle = when {
            !s.active -> getString(R.string.start)
            s.paused -> getString(R.string.paused_at, QuickTimer.clock(s))
            else -> if (s.mode == "flow" && s.phase == "focus") QuickTimer.clock(s) else getString(R.string.time_left, QuickTimer.clock(s))
        }
        tile.contentDescription = tile.label.toString() + ", " + tile.subtitle
        if (Build.VERSION.SDK_INT >= 30) tile.stateDescription = getString(if (s.active && !s.paused) R.string.running else R.string.not_running)
        tile.updateTile()
    }
}
