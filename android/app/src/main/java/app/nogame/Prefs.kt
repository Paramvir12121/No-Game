package app.nogame

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/** The phone's own settings (docs/android/DESIGN.md, Phone settings), never synced. */
data class PhoneSettings(
    val vibratePickup: Boolean = true,
    val vibrateStep: Boolean = true,
    val keepScreenOn: Boolean = false,
    val stayLinked: Boolean = true,
    /** Do Not Disturb (priority only) while a focus session runs: off unless asked for. */
    val focusDnd: Boolean = false,
    /** A notification when a to-do is due. */
    val remindDue: Boolean = true,
    /** Ticking a task's last sub-task ticks the task off too. */
    val subtasksComplete: Boolean = true,
)

class Prefs(ctx: Context) {
    private val sp = ctx.getSharedPreferences("phone", Context.MODE_PRIVATE)
    private val _settings = MutableStateFlow(read())
    val settings: StateFlow<PhoneSettings> = _settings

    private fun read() = PhoneSettings(
        vibratePickup = sp.getBoolean("vibrate_pickup", true),
        vibrateStep = sp.getBoolean("vibrate_step", true),
        keepScreenOn = sp.getBoolean("keep_screen_on", false),
        stayLinked = sp.getBoolean("stay_linked", true),
        focusDnd = sp.getBoolean("focus_dnd", false),
        remindDue = sp.getBoolean("remind_due", true),
        subtasksComplete = sp.getBoolean("subtasks_complete", true),
    )

    fun update(f: (PhoneSettings) -> PhoneSettings) {
        val s = f(_settings.value)
        sp.edit()
            .putBoolean("vibrate_pickup", s.vibratePickup)
            .putBoolean("vibrate_step", s.vibrateStep)
            .putBoolean("keep_screen_on", s.keepScreenOn)
            .putBoolean("stay_linked", s.stayLinked)
            .putBoolean("focus_dnd", s.focusDnd)
            .putBoolean("remind_due", s.remindDue)
            .putBoolean("subtasks_complete", s.subtasksComplete)
            .apply()
        _settings.value = s
    }

    /**
     * When the running session began (unix ms; 0: none), for its pickup
     * count. Kept here so it outlives the process.
     */
    var sessionStart: Long
        get() = sp.getLong("session_start", 0)
        set(v) = sp.edit().putLong("session_start", v).apply()

    /**
     * Do Not Disturb was turned on by No-Game for focus (to turn off after,
     * and only then). Kept here so it outlives the process.
     */
    var dndByUs: Boolean
        get() = sp.getBoolean("dnd_by_us", false)
        set(v) = sp.edit().putBoolean("dnd_by_us", v).apply()

    /** Each app's category the user chose (package: productive, distracting or neutral). */
    fun categories(): Map<String, String> =
        sp.getStringSet("categories", emptySet())!!.mapNotNull { e -> e.split('=', limit = 2).takeIf { it.size == 2 }?.let { it[0] to it[1] } }.toMap()

    fun setCategory(pkg: String, category: String) {
        val m = categories().toMutableMap().apply { put(pkg, category) }
        sp.edit().putStringSet("categories", m.map { "${it.key}=${it.value}" }.toSet()).apply()
    }

    /** The reminders already shown ("task id@time"), so each shows once. */
    var reminded: Set<String>
        get() = sp.getStringSet("reminded", emptySet())!!
        set(v) = sp.edit().putStringSet("reminded", v).apply()
}
