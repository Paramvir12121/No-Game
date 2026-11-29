package app.nogame

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/** The phone's own settings (docs/android/DESIGN.md, Phone settings), never synced. */
data class PhoneSettings(
    val vibratePickup: Boolean = true,
    val vibrateStep: Boolean = true,
    /** Seconds before the timer screen's sheet hides: 5, 8 or 15. */
    val returnAfter: Int = 5,
    val keepScreenOn: Boolean = false,
    val stayLinked: Boolean = true,
)

class Prefs(ctx: Context) {
    private val sp = ctx.getSharedPreferences("phone", Context.MODE_PRIVATE)
    private val _settings = MutableStateFlow(read())
    val settings: StateFlow<PhoneSettings> = _settings

    private fun read() = PhoneSettings(
        vibratePickup = sp.getBoolean("vibrate_pickup", true),
        vibrateStep = sp.getBoolean("vibrate_step", true),
        returnAfter = sp.getInt("return_after", 5),
        keepScreenOn = sp.getBoolean("keep_screen_on", false),
        stayLinked = sp.getBoolean("stay_linked", true),
    )

    fun update(f: (PhoneSettings) -> PhoneSettings) {
        val s = f(_settings.value)
        sp.edit()
            .putBoolean("vibrate_pickup", s.vibratePickup)
            .putBoolean("vibrate_step", s.vibrateStep)
            .putInt("return_after", s.returnAfter)
            .putBoolean("keep_screen_on", s.keepScreenOn)
            .putBoolean("stay_linked", s.stayLinked)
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
}
