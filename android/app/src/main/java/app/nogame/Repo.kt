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
)

/** A task on Home's list (the core's TaskItem). */
data class TaskItem(val id: Long, val title: String, val done: Boolean, val due: String, val late: Boolean)

data class AppTime(val label: String, val sec: Int)
data class DayTime(val day: String, val sec: Int)

/** The phone's use over some days (the core's Usage). */
data class UsageState(val totalSec: Int = 0, val days: List<DayTime> = emptyList(), val apps: List<AppTime> = emptyList())

/**
 * What the screens show, read from the core as JSON and kept as state;
 * read again when the core says something changed.
 */
class Repo(private val core: Core) {
    private val _timer = MutableStateFlow(TimerState())
    private val _today = MutableStateFlow(TodayState())
    private val _tasks = MutableStateFlow<List<TaskItem>>(emptyList())
    private val _error = MutableStateFlow<String?>(null)
    val timer: StateFlow<TimerState> = _timer
    val today: StateFlow<TodayState> = _today
    val tasks: StateFlow<List<TaskItem>> = _tasks
    /** The last thing the core refused or failed at, to show once. */
    val error: StateFlow<String?> = _error

    init {
        core.setListener(object : Listener {
            override fun changed(what: String) {
                when (what) {
                    "timer" -> { refreshTimer(); refreshToday() }
                    "tasks" -> { refreshTasks(); refreshToday() }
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
        )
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
    fun usage(days: Int): UsageState {
        val o = JSONObject(core.usageJSON(days.toLong()))
        val d = o.getJSONArray("days")
        val a = o.getJSONArray("apps")
        return UsageState(
            totalSec = o.optInt("total_sec"),
            days = (0 until d.length()).map { DayTime(d.getJSONObject(it).getString("day"), d.getJSONObject(it).getInt("sec")) },
            apps = (0 until a.length()).map { AppTime(a.getJSONObject(it).getString("label"), a.getJSONObject(it).getInt("sec")) },
        )
    }

    /** A timer command ("start", "pause", "resume", "stop", "skip"). */
    fun command(name: String, arg: Long = 0) = attempt { core.command(name, arg) }

    fun addTask(text: String) = attempt { core.addTask(text) }

    fun setTaskDone(id: Long, done: Boolean) = attempt { core.setTaskDone(id, done) }

    fun clearError() {
        _error.value = null
    }

    private fun attempt(f: () -> Unit) {
        try {
            f()
        } catch (e: Exception) {
            _error.value = e.message ?: e.toString()
        }
    }
}
