package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
import dev.margbug.mydouyin.tv.ui.theme.DarkTvPalette
import dev.margbug.mydouyin.tv.ui.theme.LightTvPalette
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** Unit and Robolectric Compose tests for Android dark/light/system appearance mode (#561). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class ThemeModeTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer

    @Before
    fun setUp() {
        val app = RuntimeEnvironment.getApplication()
        app.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse =
                MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun createReadyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "test-token")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        val setCore = AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }
        setCore.isAccessible = true
        setCore.invoke(vm, CoreUi.Ready)
        return vm
    }

    @Test
    fun appThemeModeResolutionCycleAndPersistence() {
        assertEquals(AppThemeMode.DARK, AppThemeMode.DEFAULT)
        assertEquals(AppThemeMode.DARK, AppThemeMode.fromId(null))
        assertEquals(AppThemeMode.DARK, AppThemeMode.fromId("unknown"))
        assertEquals(AppThemeMode.LIGHT, AppThemeMode.fromId("light"))
        assertEquals(AppThemeMode.SYSTEM, AppThemeMode.fromId("SYSTEM"))

        assertTrue(AppThemeMode.DARK.isDark(systemDark = false))
        assertTrue(AppThemeMode.DARK.isDark(systemDark = true))
        assertFalse(AppThemeMode.LIGHT.isDark(systemDark = false))
        assertFalse(AppThemeMode.LIGHT.isDark(systemDark = true))
        assertFalse(AppThemeMode.SYSTEM.isDark(systemDark = false))
        assertTrue(AppThemeMode.SYSTEM.isDark(systemDark = true))

        assertEquals(AppThemeMode.LIGHT, AppThemeMode.next(AppThemeMode.DARK))
        assertEquals(AppThemeMode.SYSTEM, AppThemeMode.next(AppThemeMode.LIGHT))
        assertEquals(AppThemeMode.DARK, AppThemeMode.next(AppThemeMode.SYSTEM))

        val prefs = RuntimeEnvironment.getApplication().getSharedPreferences("theme_test", Context.MODE_PRIVATE)
        assertEquals(AppThemeMode.DARK, loadThemeMode(prefs))
        assertEquals(AppThemeMode.DARK, loadThemeMode(prefs, isTv = true))
        assertEquals(AppThemeMode.SYSTEM, loadThemeMode(prefs, isTv = false))
        saveThemeMode(prefs, AppThemeMode.LIGHT)
        assertEquals(AppThemeMode.LIGHT, loadThemeMode(prefs))
        assertEquals(AppThemeMode.LIGHT, loadThemeMode(prefs, isTv = false))
        saveThemeMode(prefs, AppThemeMode.SYSTEM)
        assertEquals(AppThemeMode.SYSTEM, loadThemeMode(prefs))
        assertEquals(AppThemeMode.SYSTEM, loadThemeMode(prefs, isTv = true))
    }

    @Test
    fun themeSwitchesPaletteAndPreservesDarkScopedPlayer() {
        var darkApp by mutableStateOf(true)
        var appGround = Color.Unspecified
        var appText = Color.Unspecified
        var playerGround = Color.Unspecified
        var playerIsDark = false

        composeRule.setContent {
            val accent = accentOf(Mode.BILI, null)
            MyDouyinTvTheme(accent, darkTheme = darkApp) {
                appGround = TvColors.ground
                appText = TvColors.text
                MyDouyinTvTheme(accent, darkTheme = true) {
                    playerGround = TvColors.ground
                    playerIsDark = TvColors.isDark
                }
            }
        }

        composeRule.waitForIdle()
        assertEquals(DarkTvPalette.ground, appGround)
        assertEquals(DarkTvPalette.text, appText)
        assertEquals(DarkTvPalette.ground, playerGround)
        assertTrue(playerIsDark)

        composeRule.runOnIdle { darkApp = false }
        composeRule.waitForIdle()
        assertEquals(LightTvPalette.ground, appGround)
        assertEquals(LightTvPalette.text, appText)
        // Video player wrapper stays dark even when app theme is light.
        assertEquals(DarkTvPalette.ground, playerGround)
        assertTrue(playerIsDark)
    }

    @Test
    fun settingsThemeRowCyclesModesAndPersistsAcrossViewModels() {
        val vm = createReadyVm()
        // Touch/phone devices default to SYSTEM (跟随系统) when unset.
        assertEquals(AppThemeMode.SYSTEM, vm.themeMode)

        var renderedDark = false
        composeRule.setContent {
            val isDark = vm.themeMode.isDark(systemDark = false)
            MyDouyinTvTheme(accentOf(Mode.TVBOX, null, isDark), darkTheme = isDark) {
                renderedDark = TvColors.isDark
                CompositionLocalProvider(LocalIsTv provides false) {
                    Box(Modifier.size(960.dp, 540.dp)) {
                        SettingsPane(vm)
                    }
                }
            }
        }

        composeRule.waitForIdle()
        assertFalse(renderedDark)
        composeRule.onNodeWithText("外观主题").assertExists()
        composeRule.onNodeWithText("跟随系统").assertExists()

        // The touch theme row is a segmented control: 跟随系统 -> 深色
        composeRule.onNodeWithText("深色").performClick()
        composeRule.waitForIdle()
        assertEquals(AppThemeMode.DARK, vm.themeMode)
        assertTrue(renderedDark)
        composeRule.onNodeWithText("深色").assertExists()

        // 深色 -> 浅色
        composeRule.onNodeWithText("浅色").performClick()
        composeRule.waitForIdle()
        assertEquals(AppThemeMode.LIGHT, vm.themeMode)
        assertFalse(renderedDark)
        composeRule.onNodeWithText("浅色").assertExists()

        // Persisted to SharedPreferences so a freshly created ViewModel restores LIGHT.
        val reloaded = createReadyVm()
        assertEquals(AppThemeMode.LIGHT, reloaded.themeMode)

        // 浅色 -> 跟随系统
        composeRule.onNodeWithText("跟随系统").performClick()
        composeRule.waitForIdle()
        assertEquals(AppThemeMode.SYSTEM, vm.themeMode)
        composeRule.onNodeWithText("跟随系统").assertExists()
    }
}
