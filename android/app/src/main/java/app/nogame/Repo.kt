package app.nogame

import app.nogame.mobile.Core
import app.nogame.mobile.Listener
import kotlinx.coroutines.flow.MutableStateFlow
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
    /** The timer is the desktop's (linked). */
    val remote: Boolean = false,
) {
    val active get() = phase != "idle"
}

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
data class TaskItem(val id: Long, val title: String, val done: Boolean, val due: String, val late: Boolean)

data class AppTime(val label: String, val sec: Int)
data class DayTime(val day: String, val sec: Int)

/** The paired desktop (the core's Desktop). */
data class DesktopState(val paired: Boolean = false, val name: String = "", val lastSyncAt: Long = 0)

data class Subtask(val id: Long, val title: String, val done: Boolean)
data class FullTask(val item: TaskItem, val priority: Int, val subtasks: List<Subtask>)
data class NoteItem(val id: Long, val title: String, val preview: String, val pinned: Boolean, val updated: Long)
data class Note(val id: Long, val title: String, val body: String, val updated: Long)
data class CalSession(val start: Long, val end: Long, val kind: String, val task: String, val device: String)
data class CalBlock(val title: String, val startMin: Int, val endMin: Int)
data class CalDay(val day: String, val sessions: List<CalSession>, val blocks: List<CalBlock>)

/** The phone's use over some days (the core's Usage). */
data class UsageState(val totalSec: Int = 0, val days: List<DayTime> = emptyList(), val apps: List<AppTime> = emptyList())

/**
 * What the screens show, read from the core as JSON and kept as state;
 * read again when the core says something changed.
 */
class Repo(private val core: Core, private val prefs: Prefs, private val onTimer: () -> Unit) {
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
    private val _sessionPickups = MutableStateFlow(0)
    /** Pickups during the running session. */
    val sessionPickups: StateFlow<Int> = _sessionPickups

    init {
        core.setListener(object : Listener {
            override fun changed(what: String) {
                when (what) {
                    "timer" -> { refreshTimer(); refreshToday(); onTimer() }
                    "tasks" -> { refreshTasks(); refreshToday(); _synced.value++ }
                    "notes" -> _synced.value++
                    "settings" -> { refreshDesktop(); refreshTimer() }
                    // A sync by itself brought or sent something.
                    "synced" -> { refreshAll(); _synced.value++ }
                    else -> refreshToday()
                }
            }
        })
        refreshAll()
    }

    fun refreshAll() {
        refreshTimer()
        refreshToday()
        refreshTasks()
        refreshDesktop()
    }

    fun refreshDesktop() = attempt {
        val o = JSONObject(core.desktopJSON())
        _desktop.value = DesktopState(o.optBoolean("paired"), o.optString("name"), o.optLong("last_sync_at"))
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
            _synced.value++
        }
    }

    /**
     * Syncs with the paired desktop, off the UI thread. quiet: an
     * automatic sync, whose failure (the desktop off, another Wi-Fi) isn't
     * shown.
     */
    fun syncNow(quiet: Boolean = false) {
        if (!_desktop.value.paired || _syncing.value) return
        _syncing.value = true
        try {
            if (quiet) {
                try { core.syncNow() } catch (e: Exception) { }
            } else {
                attempt { core.syncNow() }
            }
        } finally {
            _syncing.value = false
            refreshDesktop()
            _synced.value++
        }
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
                TaskItem(o.getLong("id"), o.getString("title"), o.optBoolean("done"), o.optString("due"), o.optBoolean("late")),
                o.optInt("priority"),
                (0 until subs.length()).map { j ->
                    val s = subs.getJSONObject(j)
                    Subtask(s.getLong("id"), s.getString("title"), s.optBoolean("done"))
                },
            )
        }
    }

    fun setSubtaskDone(id: Long, done: Boolean) = attempt { core.setSubtaskDone(id, done) }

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
            TaskItem(o.getLong("id"), o.getString("title"), o.optBoolean("done"), o.optString("due"), o.optBoolean("late"))
        }
    }

    /** The phone's use over the last days days (today one). */
    fun usage(days: Int): UsageState = parseUsage(JSONObject(core.usageJSON(days.toLong())))

    private fun parseUsage(o: JSONObject): UsageState {
        val d = o.getJSONArray("days")
        val a = o.getJSONArray("apps")
        return UsageState(
            totalSec = o.optInt("total_sec"),
            days = (0 until d.length()).map { DayTime(d.getJSONObject(it).getString("day"), d.getJSONObject(it).getInt("sec")) },
            apps = (0 until a.length()).map { AppTime(a.getJSONObject(it).getString("label"), a.getJSONObject(it).getInt("sec")) },
        )
    }

    /** The paired desktop's screen time over the last days days, as sync brought it. */
    fun desktopUsage(days: Int): UsageState = parseUsage(JSONObject(core.desktopUsageJSON(days.toLong())))

    /**
     * A timer command ("start", "pause", "resume", "stop", "skip",
     * "set_task", "add_min", ...). Off the UI thread: linked, it goes to
     * the desktop.
     */
    fun command(name: String, arg: Long = 0) {
        Thread { attempt { core.command(name, arg) } }.start()
    }

    fun addTask(text: String) = attempt { core.addTask(text) }

    fun setTaskDone(id: Long, done: Boolean) = attempt { core.setTaskDone(id, done) }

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
