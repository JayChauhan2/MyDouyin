package dev.margbug.mydouyin.tv.remote

import android.content.SharedPreferences

internal const val PREF_TV_UP_DOWN_KEY_BEHAVIOR = "tvUpDownKeyBehavior"

/**
 * Configurable behavior for D-pad Up/Down keys during TV VOD / plugin playback (#1316).
 *
 * - [SWITCH_EPISODE]: default, Up/Down switches to the previous/next episode (or queue video).
 * - [TOGGLE_CONTROL_BAR]: Xiaomi TV remote habit, Up/Down opens or closes the playback control bar.
 */
enum class TvUpDownKeyBehavior(
    val id: String,
    val label: String,
    val shortLabel: String,
) {
    SWITCH_EPISODE("switch_episode", "切换上一集 / 下一集", "切换集数"),
    TOGGLE_CONTROL_BAR("toggle_control_bar", "呼出 / 收起功能栏", "呼出功能栏");

    companion object {
        fun fromId(id: String?): TvUpDownKeyBehavior =
            entries.firstOrNull { it.id == id } ?: SWITCH_EPISODE

        fun next(current: TvUpDownKeyBehavior): TvUpDownKeyBehavior =
            entries[(current.ordinal + 1) % entries.size]
    }
}

fun loadTvUpDownKeyBehavior(prefs: SharedPreferences): TvUpDownKeyBehavior =
    TvUpDownKeyBehavior.fromId(prefs.getString(PREF_TV_UP_DOWN_KEY_BEHAVIOR, null))

fun saveTvUpDownKeyBehavior(
    prefs: SharedPreferences,
    behavior: TvUpDownKeyBehavior,
): TvUpDownKeyBehavior {
    prefs.edit().putString(PREF_TV_UP_DOWN_KEY_BEHAVIOR, behavior.id).apply()
    return behavior
}
