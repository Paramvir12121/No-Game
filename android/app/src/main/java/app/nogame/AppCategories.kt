package app.nogame

import android.content.Context
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import app.nogame.mobile.Core
import org.json.JSONObject

/** What an app is for, as far as focus goes. */
enum class AppCategory(val key: String) { Productive("productive"), Distracting("distracting"), Neutral("neutral") }

/**
 * Each phone app's category: the one the user chose, here or on the
 * computer (the core keeps them, and sync keeps the later choice), else
 * what Android says the app is (games, social, video and audio are
 * distracting; productivity apps productive; the rest neutral). A guess is
 * kept too, so the computer shows the same.
 */
class AppCategories(private val ctx: Context, private val core: Core, prefs: Prefs) {
    @Volatile private var known: Map<String, String> = emptyMap()

    init {
        // Choices made before the core kept them come in once, older than
        // any made since.
        val old = prefs.categories()
        if (old.isNotEmpty()) {
            for ((pkg, c) in old) runCatching { core.keepOldAppCategory(pkg, c) }
            prefs.clearCategories()
        }
        reload()
    }

    /** Reads them again (a sync may have brought the computer's). */
    fun reload() {
        known = runCatching {
            val o = JSONObject(core.appCategoriesJSON())
            o.keys().asSequence().associateWith { o.getString(it) }
        }.getOrDefault(known)
    }

    fun of(pkg: String): AppCategory {
        known[pkg]?.let { k -> AppCategory.entries.firstOrNull { it.key == k } }?.let { return it }
        val g = guess(pkg)
        runCatching { core.guessAppCategory(pkg, g.key) }
        known = known + (pkg to g.key)
        return g
    }

    fun set(pkg: String, c: AppCategory) {
        known = known + (pkg to c.key)
        runCatching { core.chooseAppCategory(pkg, c.key) }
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
