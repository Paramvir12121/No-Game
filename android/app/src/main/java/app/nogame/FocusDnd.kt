package app.nogame

import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.provider.Settings

/**
 * Do Not Disturb during focus (Phone settings, off by default): priority
 * only while a focus phase runs, not paused, on this phone or the linked
 * computer. No-Game turns it on only if it was off, and back off only if
 * it's still as No-Game left it: the user's own Do Not Disturb is never
 * changed. Alarms still sound, and the pickup buzz is an alarm's.
 */
object FocusDnd {
    fun allowed(ctx: Context): Boolean =
        ctx.getSystemService(NotificationManager::class.java).isNotificationPolicyAccessGranted

    /** Settings › Do Not Disturb access, where the user allows it. */
    fun accessIntent(): Intent = Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS)

    /** Turns Do Not Disturb on or back off for the timer s, as the setting says. */
    fun follow(ctx: Context, s: TimerState) {
        val app = ctx.applicationContext as NoGameApp
        val prefs = app.prefs
        val nm = ctx.getSystemService(NotificationManager::class.java)
        if (!nm.isNotificationPolicyAccessGranted) {
            prefs.dndByUs = false // can't change it either way
            return
        }
        val want = prefs.settings.value.focusDnd && s.phase == "focus" && !s.paused
        val now = nm.currentInterruptionFilter
        when {
            want && !prefs.dndByUs && now == NotificationManager.INTERRUPTION_FILTER_ALL -> {
                nm.setInterruptionFilter(NotificationManager.INTERRUPTION_FILTER_PRIORITY)
                prefs.dndByUs = true
            }
            !want && prefs.dndByUs -> {
                // Still as No-Game left it: back to what the user had.
                if (now == NotificationManager.INTERRUPTION_FILTER_PRIORITY) {
                    nm.setInterruptionFilter(NotificationManager.INTERRUPTION_FILTER_ALL)
                }
                prefs.dndByUs = false
            }
        }
    }
}
