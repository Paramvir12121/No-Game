package app.nogame

import android.content.Context
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager

/** What an app is for, as far as focus goes. */
enum class AppCategory(val key: String) { Productive("productive"), Distracting("distracting"), Neutral("neutral") }

/**
 * Each phone app's category: the one the user chose in Stats, else what
 * Android says the app is (games, social, video and audio are
 * distracting; productivity apps productive; the rest neutral).
 */
class AppCategories(private val ctx: Context, private val prefs: Prefs) {
    private val chosen = prefs.categories().toMutableMap()
    private val guessed = HashMap<String, AppCategory>()

    fun of(pkg: String): AppCategory =
        chosen[pkg]?.let { k -> AppCategory.entries.firstOrNull { it.key == k } } ?: guessed.getOrPut(pkg) { guess(pkg) }

    fun set(pkg: String, c: AppCategory) {
        chosen[pkg] = c.key
        prefs.setCategory(pkg, c.key)
    }

    private fun guess(pkg: String): AppCategory {
        val info = try {
            ctx.packageManager.getApplicationInfo(pkg, 0)
        } catch (e: PackageManager.NameNotFoundException) {
            return AppCategory.Neutral // the home screen, an app gone
        }
        return when (info.category) {
            ApplicationInfo.CATEGORY_GAME, ApplicationInfo.CATEGORY_SOCIAL,
            ApplicationInfo.CATEGORY_VIDEO, ApplicationInfo.CATEGORY_AUDIO -> AppCategory.Distracting
            ApplicationInfo.CATEGORY_PRODUCTIVITY -> AppCategory.Productive
            else -> AppCategory.Neutral
        }
    }
}
