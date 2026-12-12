package app.nogame

import android.content.Context
import app.nogame.mobile.Core
import app.nogame.mobile.Listener
import android.os.SystemClock
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import java.util.concurrent.Executors
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.StateFlow
import org.json.JSONArray
import org.json.JSONObject

/** The timer's state (the core's Timer). Times in unix ms. */
data class TimerState(
    val phase: String = "idle",
    val next: String = "focus",
    val mode: String = "pomodoro",
    val running: Boolean = false,
    val paused: Boolean = false,
    val cycle: Int = 0,
    val longEvery: Int = 4,
    val endsAt: Long = 0,
    val remainingMs: Long = 0,
    val elapsedMs: Long = 0,
    val taskId: Long = 0,
    val taskTitle: String = "",
    val nextMs: Long = 0,
    /** The phase's start. */
    val startedAt: Long = 0,
    /** The device that started the session, if not this one. */
    val startedBy: String = "",
    /** Flow's focus: the short and the long break, and the focus still needed before each. */
    val canBreak: Boolean = false,
    val canLong: Boolean = false,
    val breakInMs: Long = 0,
    val longInMs: Long = 0,
    /** The timer is the desktop's (linked). */
    val remote: Boolean = false,
    /** When it was read (SystemClock.elapsedRealtime): the time left moves on from there. */
    val readAt: Long = SystemClock.elapsedRealtime(),
) {
    val active get() = phase != "idle"

    /** Whether Flow's short (or long) break can be taken at now (elapsedRealtime). */
    fun breakOpen(now: Long, long: Boolean): Boolean {
        val can = if (long) canLong else canBreak
        val left = if (long) longInMs else breakInMs
        if (can) return true
        if (left <= 0 || paused) return false
        // The focus still needed runs out by this phone's clock; the short
        // break needs it too, so the long one waits on both.
        val gone = now - readAt
        return left - gone <= 0 && (!long || breakInMs - gone <= 0)
    }

    /** Time left of the phase at now (elapsedRealtime), counted on from when it was read. */
    fun remainingAt(now: Long): Long = if (running) (remainingMs - (now - readAt)).coerceAtLeast(0) else remainingMs

    /** Time spent in the phase at now (Flow counts up). */
    fun elapsedAt(now: Long): Long = if (running) elapsedMs + (now - readAt).coerceAtLeast(0) else elapsedMs
}

/**
 * What ending (or skipping) the session asks before it's done (the core's
 * UnlockAsk): nothing, or the protection's unlock: a countdown, characters
 * to type, the password, a reason. Times are left, by this phone's clock.
 */
data class UnlockAsk(
    val needed: Boolean = false,
    val text: String = "",
    val password: Boolean = false,
    val reason: Boolean = false,
    val minWords: Int = 0,
    val waitMs: Long = 0,
    val lockedMs: Long = 0,
    /** When it was asked (elapsedRealtime): the times count down from there. */
    val askedAt: Long = SystemClock.elapsedRealtime(),
)

/** The timer's lengths (the core's Lengths): by command, the value and its low, high and step. */
data class TimerLengths(val values: Map<String, Int>, val ranges: Map<String, IntArray>)

/** Today's numbers (the core's Today). */
data class TodayState(
    val focusSec: Int = 0,
    val goalSec: Int = 0,
    val pomodoros: Int = 0,
    val streak: Int = 0,
    val tasksDone: Int = 0,
    val tasksTotal: Int = 0,
    val phoneSec: Int = 0,
    val topApp: String = "",
    val topAppSec: Int = 0,
    val desktopSec: Int = 0,
    val pickups: Int = 0,
)

/** A task on Home's list (the core's TaskItem). */
data class TaskItem(
    val id: Long,
    val title: String,
    val done: Boolean,
    val due: String,
    val late: Boolean,
    /** Comes back each day it's set for; else a to-do. */
    val daily: Boolean = false,
    /** Its due date (unix ms; 0: none), for ordering. */
    val dueAt: Long = 0,
)

/** An app's time; app is its package on the phone (its program on the computer). */
data class AppTime(val label: String, val sec: Int, val app: String = "")
data class DayTime(val day: String, val sec: Int)

/** The paired desktop (the core's Desktop). */
data class DesktopState(
    val paired: Boolean = false,
    val name: String = "",
    val lastSyncAt: Long = 0,
    /** The last sync that failed, as the core says it ("" since one worked), and when (unix ms). */
    val lastError: String = "",
    val errorAt: Long = 0,
    /** The computer's changes that couldn't be saved here this past week. */
    val rejected: Int = 0,
)

data class Subtask(val id: Long, val title: String, val done: Boolean)

/** One task in full, to edit (the core's TaskDetail). */
data class TaskDetail(
    val id: Long,
    val title: String,
    val notes: String,
    val priority: Int,
    /** Unix ms; 0: none. */
    val dueAt: Long,
    val daily: Boolean,
    val subtasks: List<Subtask>,
)
data class FullTask(val item: TaskItem, val priority: Int, val subtasks: List<Subtask>)
data class NoteItem(val id: Long, val title: String, val preview: String, val pinned: Boolean, val updated: Long)
data class Note(val id: Long, val title: String, val body: String, val updated: Long)
data class CalSession(val start: Long, val end: Long, val kind: String, val task: String, val device: String)
data class CalBlock(val title: String, val startMin: Int, val endMin: Int)
data class CalDue(val id: Long, val title: String, val at: Long)
data class CalDay(val day: String, val sessions: List<CalSession>, val blocks: List<CalBlock>, val due: List<CalDue> = emptyList())

/** One day on the Stats grids. */
data class StatsDay(val day: String, val focusSec: Int, val pomodoros: Int, val tasksDone: Int, val phoneSec: Int, val pickups: Int)

/** The Stats tab's numbers (the core's StatsView). */
data class StatsView(
    val todayFocusSec: Int = 0,
    val goalSec: Int = 0,
    val weekFocusSec: Int = 0,
    val totalFocusSec: Int = 0,
    val totalPomodoros: Int = 0,
    val totalTasksDone: Int = 0,
    val streak: Int = 0,
    val bestDay: String = "",
    val bestDaySec: Int = 0,
    val days: List<StatsDay> = emptyList(),
    /** Focus seconds by weekday (0 Monday) and hour. */
    val hours: List<List<Int>> = emptyList(),
)

/** A short message at the screen's foot, with an action ("Undo") if any. */
data class Notice(val text: String, val action: String? = null, val id: Long = System.nanoTime(), val run: () -> Unit = {})

/** The phone's use over some days (the core's Usage). */
data class UsageState(val totalSec: Int = 0, val days: List<DayTime> = emptyList(), val apps: List<AppTime> = emptyList())

/**
 * What the screens show, read from the core as JSON and kept as state;
 * read again when the core says something changed.
 */
class Repo(private val ctx: Context, private val core: Core, private val prefs: Prefs, private val onTimer: () -> Unit) {
    /** The phone's apps' categories (productive, distracting, neutral). */
    val categories = AppCategories(ctx, core, prefs)

    /** The app's words, in the phone's language. */
    private fun words(id: Int, vararg args: Any): String = ctx.getString(id, *args)

    private val computerName get() = _desktop.value.name.ifEmpty { words(R.string.your_computer) }

    private val _timer = MutableStateFlow(TimerState())
    private val _today = MutableStateFlow(TodayState())
    private val _tasks = MutableStateFlow<List<TaskItem>>(emptyList())
    private val _error = MutableStateFlow<String?>(null)
    private val _desktop = MutableStateFlow(DesktopState())
    private val _syncing = MutableStateFlow(false)
    private val _pairing = MutableStateFlow(false)
    /** Pairing: waiting for the desktop's user to say yes. */
    val pairing: StateFlow<Boolean> = _pairing
    /** Counts syncs that brought something: the tabs read their data again. */
    private val _synced = MutableStateFlow(0)
    val desktop: StateFlow<DesktopState> = _desktop
    val syncing: StateFlow<Boolean> = _syncing
    val synced: StateFlow<Int> = _synced
    val timer: StateFlow<TimerState> = _timer
    val today: StateFlow<TodayState> = _today
    val tasks: StateFlow<List<TaskItem>> = _tasks
    /** The last thing the core refused or failed at, to show once. */
    val error: StateFlow<String?> = _error
    private val _notice = MutableStateFlow<Notice?>(null)
    /** The message to show at the screen's foot. */
    val notice: StateFlow<Notice?> = _notice
    private val _syncProblem = MutableStateFlow<String?>(null)
    /** Why the last sync didn't happen ("can't reach …"); null after one that did. */
    val syncProblem: StateFlow<String?> = _syncProblem
    private val _sessionPickups = MutableStateFlow(0)
    /** Pickups during the running session. */
    val sessionPickups: StateFlow<Int> = _sessionPickups

    init {
        core.setListener(object : Listener {
            override fun changed(what: String) {
                when (what) {
                    "timer" -> { refreshTimer(); refreshToday(); onTimer() }
                    "tasks" -> { refreshTasks(); refreshToday(); bump() }
                    "notes" -> bump()
                    "settings" -> { refreshDesktop(); refreshTimer() }
                    // A sync by itself brought or sent something.
                    "synced" -> { _syncProblem.value = null; categories.reload(); refreshAll(); bump() }
                    else -> refreshToday()
                }
            }
        })
        refreshAll()
    }

    /** The tabs read their data again. */
    private fun bump() = _synced.update { it + 1 }

    fun refreshAll() {
        refreshTimer()
        refreshToday()
        refreshTasks()
        refreshDesktop()
    }

    fun refreshDesktop() = attempt {
        val o = JSONObject(core.desktopJSON())
        val d = DesktopState(
            o.optBoolean("paired"), o.optString("name"), o.optLong("last_sync_at"),
            o.optString("last_error"), o.optLong("error_at"), o.optInt("rejected"),
        )
        _desktop.value = d
        // The core keeps the last failure, automatic syncs' too, and after a
        // restart: what it says goes, while no sync is under way.
        if (!_syncing.value) _syncProblem.value = if (d.paired && d.lastError.isNotEmpty()) failureText(d.lastError) else null
    }

    /**
     * Pairs with the desktop whose code this is (scanned or pasted). It
     * waits for the desktop's user to say yes: call it off the UI thread.
     */
    fun pair(invite: String): Boolean {
        _pairing.value = true
        try {
            return attemptOk { core.pair(invite.trim()) }
        } finally {
            _pairing.value = false
            refreshAll()
            bump()
        }
    }

    /**
     * Syncs with the paired desktop, off the UI thread. quiet: an
     * automatic sync, whose failure (the desktop off, another Wi-Fi) isn't
     * shown.
     */
    fun syncNow(quiet: Boolean = false) {
        // One sync at a time, whoever asks (the app, the workers, the Wi-Fi watch).
        if (!_desktop.value.paired || !_syncing.compareAndSet(false, true)) return
        try {
            try {
                core.syncNow()
            } catch (e: Exception) {
                if (!unreachable(e)) throw e
                // Not where it was (a new address from the router, or
                // another port): look for it on the Wi-Fi, then once more.
                (ctx.applicationContext as? NoGameApp)?.let { Discovery.look(it) }
                Thread.sleep(Discovery.FIND_MS)
                core.syncNow()
            }
            _syncProblem.value = null
            if (!quiet) notify(words(R.string.synced_with, computerName))
        } catch (e: Exception) {
            val why = syncFailure(e)
            _syncProblem.value = why
            if (!quiet) notify(why, words(R.string.retry)) { Thread { syncNow() }.start() }
        } finally {
            _syncing.value = false
            refreshDesktop()
            bump()
        }
    }

    /** The desktop didn't answer: off, on another Wi-Fi, or not where it was. */
    private fun unreachable(e: Exception): Boolean = unreachableText(e.message ?: "")

    private fun unreachableText(msg: String): Boolean =
        msg.contains("unreachable", ignoreCase = true) || msg.contains("can't reach", ignoreCase = true) ||
            msg.contains("timeout", ignoreCase = true)

    /** A sync's failure in words: what happened and what to do. */
    private fun syncFailure(e: Exception): String = failureText(e.message ?: "")

    /** The core's reason a sync failed, in words: what happened and what to do. */
    private fun failureText(msg: String): String {
        val name = computerName
        return when {
            unreachableText(msg) -> words(R.string.sync_unreachable, name)
            msg.contains("isn't the one this phone was paired with", ignoreCase = true) -> words(R.string.sync_desktop_changed, name)
            msg.contains("know this phone", ignoreCase = true) || msg.contains("not paired", ignoreCase = true) ->
                words(R.string.sync_unpaired, name)
            else -> words(R.string.sync_failed, msg)
        }
    }

    /** Shows a short message; action runs if its button is pressed. */
    fun notify(text: String, action: String? = null, run: () -> Unit = {}) {
        _notice.value = Notice(text, action, run = run)
    }

    fun clearNotice(n: Notice) {
        if (_notice.value?.id == n.id) _notice.value = null
    }

    fun unpair() = attempt {
        core.unpair()
        refreshDesktop()
    }

    fun allTasks(): List<FullTask> {
        val a = JSONArray(core.allTasksJSON())
        return (0 until a.length()).map { i ->
            val o = a.getJSONObject(i)
            val subs = o.getJSONArray("subtasks")
            FullTask(
                taskItem(o),
                o.optInt("priority"),
                (0 until subs.length()).map { j ->
                    val s = subs.getJSONObject(j)
                    Subtask(s.getLong("id"), s.getString("title"), s.optBoolean("done"))
                },
            )
        }
    }

    /**
     * Ticks a sub-task off or unticks it. Ticking a task's last one ticks
     * the task off too, if the phone's setting says so (title: the task's,
     * for the notice, with Undo).
     */
    fun setSubtaskDone(id: Long, done: Boolean, taskId: Long = 0, title: String = "") {
        try {
            val completed = core.setSubtaskDone(id, done, prefs.settings.value.subtasksComplete)
            if (completed && taskId != 0L) {
                refreshTasks()
                notify(words(R.string.done_task, title), words(R.string.undo)) { attempt { core.setTaskDone(taskId, false) }; refreshTasks(); edited() }
            }
        } catch (e: Exception) {
            _error.value = e.message ?: e.toString()
        }
        edited()
    }

    /** Counts changes the task list alone doesn't show (sub-tasks), for the screens that do. */
    private val _edits = MutableStateFlow(0)
    val edits: StateFlow<Int> = _edits
    private fun edited() {
        _edits.value++
    }

    fun notes(): List<NoteItem> {
        val a = JSONArray(core.notesJSON())
        return (0 until a.length()).map { i ->
            val o = a.getJSONObject(i)
            NoteItem(o.getLong("id"), o.optString("title"), o.optString("preview"), o.optBoolean("pinned"), o.optLong("updated"))
        }
    }

    fun note(id: Long): Note {
        val o = JSONObject(core.noteJSON(id))
        return Note(o.getLong("id"), o.optString("title"), o.optString("body"), o.optLong("updated"))
    }

    /** One day (YYYY-MM-DD) on the calendar. */
    fun calendar(day: String): CalDay {
        val o = JSONObject(core.calendarJSON(day))
        val ss = o.getJSONArray("sessions")
        val bs = o.getJSONArray("blocks")
        val ds = o.optJSONArray("due") ?: JSONArray()
        return CalDay(
            day,
            (0 until ss.length()).map {
                val s = ss.getJSONObject(it)
                CalSession(s.getLong("start"), s.getLong("end"), s.getString("kind"), s.optString("task"), s.optString("device"))
            },
            (0 until bs.length()).map {
                val b = bs.getJSONObject(it)
                CalBlock(b.getString("title"), b.getInt("start_min"), b.getInt("end_min"))
            },
            (0 until ds.length()).map {
                val d = ds.getJSONObject(it)
                CalDue(d.getLong("id"), d.optString("title"), d.getLong("at"))
            },
        )
    }

    /** What the command cmd (stop, skip) asks before it's done; again: a new set, the countdown going on. */
    fun askUnlock(cmd: String, again: Boolean = false): UnlockAsk {
        val o = JSONObject(core.askUnlockJSON(cmd, again))
        return UnlockAsk(
            needed = o.optBoolean("needed"),
            text = o.optString("text"),
            password = o.optBoolean("password"),
            reason = o.optBoolean("reason"),
            minWords = o.optInt("min_words"),
            waitMs = o.optLong("wait_ms"),
            lockedMs = o.optLong("locked_ms"),
        )
    }

    /**
     * Unlocks and runs cmd (stop, skip) with the answers asked for; done
     * gets null, or the refusal ("mistyped: …", "wait: …", "password: …",
     * "reason: …", "locked: …", or the core's words). In order with the
     * other timer commands.
     */
    fun commandUnlocked(cmd: String, typed: String, password: String, reason: String, done: (String?) -> Unit) {
        commands.execute {
            val err = try {
                core.commandUnlocked(cmd, typed, password, reason)
                null
            } catch (e: Exception) {
                e.message ?: e.toString()
            }
            done(err)
        }
    }

    /** The timer's lengths, as Home's tiles show them (the computer's, while paired). */
    fun lengths(): TimerLengths {
        val o = JSONObject(core.lengthsJSON())
        val v = o.getJSONObject("values")
        val r = o.getJSONObject("ranges")
        return TimerLengths(
            v.keys().asSequence().associateWith { v.getInt(it) },
            r.keys().asSequence().associateWith { k -> r.getJSONArray(k).let { a -> IntArray(a.length()) { a.getInt(it) } } },
        )
    }

    fun refreshTimer() {
        val o = JSONObject(core.timerJSON())
        _timer.value = TimerState(
            phase = o.optString("phase", "idle"),
            next = o.optString("next", "focus"),
            mode = o.optString("mode", "pomodoro"),
            running = o.optBoolean("running"),
            paused = o.optBoolean("paused"),
            cycle = o.optInt("cycle"),
            longEvery = o.optInt("long_every", 4),
            endsAt = o.optLong("ends_at"),
            remainingMs = o.optLong("remaining_ms"),
            elapsedMs = o.optLong("elapsed_ms"),
            taskId = o.optLong("task_id"),
            taskTitle = o.optString("task_title"),
            nextMs = o.optLong("next_ms"),
            startedAt = o.optLong("started_at"),
            startedBy = o.optString("started_by"),
            canBreak = o.optBoolean("can_break"),
            canLong = o.optBoolean("can_long"),
            breakInMs = o.optLong("break_in_ms"),
            longInMs = o.optLong("long_in_ms"),
            remote = o.optBoolean("remote"),
        )
    }

    /**
     * Keeps when the running session began (its first phase), for its
     * pickups; forgets it once the timer is idle.
     */
    fun trackSession(s: TimerState) {
        if (!s.active) {
            if (prefs.sessionStart != 0L) prefs.sessionStart = 0
            _sessionPickups.value = 0
            return
        }
        if (prefs.sessionStart == 0L) prefs.sessionStart = if (s.startedAt > 0) s.startedAt else System.currentTimeMillis()
        _sessionPickups.value = try { core.pickupsSince(prefs.sessionStart).toInt() } catch (e: Exception) { 0 }
    }

    fun addPickup(at: Long) = attempt {
        core.addPickup(at)
        trackSession(_timer.value)
        refreshToday()
    }

    fun refreshToday() = attempt {
        val o = JSONObject(core.todayJSON())
        _today.value = TodayState(
            focusSec = o.optInt("focus_sec"),
            goalSec = o.optInt("goal_sec"),
            pomodoros = o.optInt("pomodoros"),
            streak = o.optInt("streak"),
            tasksDone = o.optInt("tasks_done"),
            tasksTotal = o.optInt("tasks_total"),
            phoneSec = o.optInt("phone_sec"),
            topApp = o.optString("top_app"),
            topAppSec = o.optInt("top_app_sec"),
            desktopSec = o.optInt("desktop_sec"),
            pickups = o.optInt("pickups"),
        )
    }

    fun refreshTasks() = attempt {
        val a = JSONArray(core.tasksJSON())
        _tasks.value = (0 until a.length()).map { i ->
            val o = a.getJSONObject(i)
            taskItem(o)
        }
        // A to-do due, moved or done: the next reminder set again.
        DueReminders.schedule(ctx, prefs, _tasks.value)
    }

    private fun taskItem(o: JSONObject): TaskItem {
        val dueAt = o.optLong("due_at")
        val (due, late) = dueWords(dueAt)
        return TaskItem(o.getLong("id"), o.getString("title"), o.optBoolean("done"), due, late, o.optBoolean("daily"), dueAt)
    }

    /**
     * When a task is due, in words (the phone's language): "today",
     * "tomorrow", its weekday within the week, its date after; "2 days
     * late". True if late.
     */
    private fun dueWords(at: Long): Pair<String, Boolean> {
        if (at == 0L) return "" to false
        fun midnight(ms: Long) = Calendar.getInstance().apply {
            timeInMillis = ms
            set(Calendar.HOUR_OF_DAY, 0); set(Calendar.MINUTE, 0); set(Calendar.SECOND, 0); set(Calendar.MILLISECOND, 0)
        }.timeInMillis
        // Whole days (rounded: a day with a clock change is 23 or 25 hours).
        val days = ((midnight(at) - midnight(System.currentTimeMillis())) / 86_400_000.0).roundToInt()
        return when {
            days < 0 -> ctx.resources.getQuantityString(R.plurals.days_late, -days, -days) to true
            days == 0 -> words(R.string.due_today) to false
            days == 1 -> words(R.string.due_tomorrow) to false
            days < 7 -> SimpleDateFormat("EEE", Locale.getDefault()).format(Date(at)) to false
            else -> SimpleDateFormat("d MMM", Locale.getDefault()).format(Date(at)) to false
        }
    }

    /** The Stats tab's numbers. */
    fun stats(): StatsView {
        val o = JSONObject(core.statsJSON())
        val d = o.getJSONArray("days")
        val h = o.getJSONArray("hours")
        return StatsView(
            todayFocusSec = o.optInt("today_focus_sec"),
            goalSec = o.optInt("goal_sec"),
            weekFocusSec = o.optInt("week_focus_sec"),
            totalFocusSec = o.optInt("total_focus_sec"),
            totalPomodoros = o.optInt("total_pomodoros"),
            totalTasksDone = o.optInt("total_tasks_done"),
            streak = o.optInt("streak"),
            bestDay = o.optString("best_day"),
            bestDaySec = o.optInt("best_day_sec"),
            days = (0 until d.length()).map {
                val x = d.getJSONObject(it)
                StatsDay(x.getString("day"), x.optInt("focus_sec"), x.optInt("pomodoros"), x.optInt("tasks_done"), x.optInt("phone_sec"), x.optInt("pickups"))
            },
            hours = (0 until h.length()).map { r -> h.getJSONArray(r).let { a -> (0 until a.length()).map { a.getInt(it) } } },
        )
    }

    /** The phone's use over the last days days (today one). */
    fun usage(days: Int): UsageState = parseUsage(JSONObject(core.usageJSON(days.toLong())))

    private fun parseUsage(o: JSONObject): UsageState {
        val d = o.getJSONArray("days")
        val a = o.getJSONArray("apps")
        return UsageState(
            totalSec = o.optInt("total_sec"),
            days = (0 until d.length()).map { DayTime(d.getJSONObject(it).getString("day"), d.getJSONObject(it).getInt("sec")) },
            apps = (0 until a.length()).map { a.getJSONObject(it).let { o -> AppTime(o.getString("label"), o.getInt("sec"), o.optString("app")) } },
        )
    }

    /** The paired desktop's screen time over the last days days, as sync brought it. */
    fun desktopUsage(days: Int): UsageState = parseUsage(JSONObject(core.desktopUsageJSON(days.toLong())))

    /**
     * A timer command ("start", "pause", "resume", "stop", "skip",
     * "set_task", "add_min", ...). Off the UI thread: linked, it goes to
     * the desktop.
     */
    fun command(name: String, arg: Long = 0, done: (String?) -> Unit = {}) {
        commands.execute {
            val err = try {
                core.command(name, arg)
                null
            } catch (e: Exception) {
                e.message ?: e.toString()
            }
            if (err != null) _error.value = err
            done(err)
        }
    }

    /** Timer commands, one at a time and in order (a quick Pause, Resume can't swap). */
    private val commands = Executors.newSingleThreadExecutor { r -> Thread(r, "timer-commands") }

    fun addTask(text: String) = attempt { core.addTask(text) }

    fun addDailyTask(text: String) = attempt { core.addDailyTask(text) }

    /** One task in full, to edit. */
    fun taskDetail(id: Long): TaskDetail {
        val o = JSONObject(core.taskJSON(id))
        val subs = o.getJSONArray("subtasks")
        return TaskDetail(
            o.getLong("id"), o.optString("title"), o.optString("notes"), o.optInt("priority"), o.optLong("due_at"), o.optBoolean("daily"),
            (0 until subs.length()).map { j -> subs.getJSONObject(j).let { Subtask(it.getLong("id"), it.optString("title"), it.optBoolean("done")) } },
        )
    }

    /** Saves a task's edit; false (and the reason shown) if it can't be saved. */
    fun updateTask(id: Long, title: String, notes: String, priority: Int, dueAt: Long, daily: Boolean): Boolean =
        attemptOk { core.updateTask(id, title.trim(), notes.trim(), priority.toLong(), dueAt, daily) }

    /** Deletes a task, with Undo. */
    fun deleteTask(id: Long, title: String) {
        var saved = ""
        if (attemptOk { saved = core.deleteTask(id) }) {
            notify(words(R.string.deleted, title), words(R.string.undo)) { attempt { core.restoreTask(saved) } }
        }
    }

    fun addSubtask(taskId: Long, title: String) = attempt {
        core.addSubtask(taskId, title.trim())
        edited()
    }

    fun deleteSubtask(id: Long) = attempt {
        core.deleteSubtask(id)
        edited()
    }

    /** Moves a task to place to among the tasks shown with it (shown: their ids, in order). */
    fun moveTask(shown: List<Long>, id: Long, to: Int) = attempt { core.moveTask(shown.joinToString(","), id, to.toLong()) }

    /** Makes a task the one the timer counts for (0: none); says so. */
    fun workOn(id: Long, title: String) {
        command("set_task", id) { err ->
            if (err == null) notify(if (id == 0L) words(R.string.no_task_chosen) else words(R.string.now_working_on, title))
        }
    }

    /** Ticks a task off (with Undo) or back on. */
    fun setTaskDone(id: Long, done: Boolean, title: String = "") {
        if (attemptOk { core.setTaskDone(id, done) } && done && title.isNotEmpty()) {
            notify(words(R.string.done_task, title), words(R.string.undo)) { attempt { core.setTaskDone(id, false) } }
        }
    }

    fun clearError() {
        _error.value = null
    }

    private fun attemptOk(f: () -> Unit): Boolean = try {
        f()
        true
    } catch (e: Exception) {
        _error.value = e.message ?: e.toString()
        false
    }

    private fun attempt(f: () -> Unit) {
        try {
            f()
        } catch (e: Exception) {
            _error.value = e.message ?: e.toString()
        }
    }
}
