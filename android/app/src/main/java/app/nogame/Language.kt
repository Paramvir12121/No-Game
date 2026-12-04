package app.nogame

import android.app.Activity
import android.app.LocaleManager
import android.content.Context
import android.content.res.Configuration
import android.os.Build
import android.os.LocaleList
import java.util.Locale

/**
 * The app's language, picked in Settings: the phone's ("" ), English or
 * French. Android 13 and later keep it themselves (and show it in the
 * system's per-app language settings too); on Android 10 to 12 it's kept
 * here and put on each context as it's made ([wrap]).
 */
object Language {
    /** The choices, in Settings' order: the phone's language, English, French. */
    val tags = listOf("", "en", "fr")

    private const val KEY = "language"

    /** The language picked ("" : the phone's). */
    fun current(ctx: Context): String =
        if (Build.VERSION.SDK_INT >= 33) {
            val list = ctx.getSystemService(LocaleManager::class.java).applicationLocales
            if (list.isEmpty) "" else list[0].language
        } else {
            saved(ctx)
        }

    /** Picks the language; the activity shows again in it. */
    fun set(activity: Activity, tag: String) {
        if (tag == current(activity)) return
        if (Build.VERSION.SDK_INT >= 33) {
            // Android recreates the activity itself.
            activity.getSystemService(LocaleManager::class.java).applicationLocales = LocaleList.forLanguageTags(tag)
            return
        }
        activity.getSharedPreferences("phone", Context.MODE_PRIVATE).edit().putString(KEY, tag).apply()
        // The app's own words (notifications) follow at once too.
        val app = activity.applicationContext
        @Suppress("DEPRECATION")
        app.resources.updateConfiguration(configFor(app, tag), app.resources.displayMetrics)
        activity.recreate()
    }

    /** base, in the language picked (Android 10 to 12; later ones do it themselves). */
    fun wrap(base: Context): Context {
        if (Build.VERSION.SDK_INT >= 33) return base
        val tag = saved(base)
        return if (tag.isEmpty()) base else base.createConfigurationContext(configFor(base, tag))
    }

    private fun saved(ctx: Context) = ctx.getSharedPreferences("phone", Context.MODE_PRIVATE).getString(KEY, "") ?: ""

    private fun configFor(ctx: Context, tag: String): Configuration {
        val locales = if (tag.isEmpty()) LocaleList.getDefault() else LocaleList(Locale.forLanguageTag(tag))
        return Configuration(ctx.resources.configuration).apply { setLocales(locales) }
    }
}
