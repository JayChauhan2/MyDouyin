package dev.margbug.mydouyin.tv.ui

import android.content.pm.PackageManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/**
 * #1217: 番茄小说's 听书 on TV stops on a timer set from the reader's menu. A countdown pauses the voice when it runs
 * out, 读完本章 stops it at the chapter's end instead of turning on, 关闭 or leaving the reader takes the timer away.
 */
@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class ReaderSleepTimer1217Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val sleepScope = TestScope(StandardTestDispatcher())
    private lateinit var vm: AppViewModel
    private val book = MediaCard(Mode.FANQIE, "book-1217", title = "助眠小说")
    private val ids = listOf("c1", "c2")

    private fun chapter(i: Int) = ReadChapter(
        bookId = book.id, bookTitle = book.title, itemId = ids[i], title = "第${i + 1}章", index = i, total = ids.size,
        prevId = ids.getOrElse(i - 1) { "" }, nextId = ids.getOrElse(i + 1) { "" },
        paragraphs = List(6) { p -> "第${i + 1}章第${p + 1}段，夜色很静。" },
    )

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                return when (url.encodedPath) {
                    "/api/v1/modes/fanqie/chapter" ->
                        MockResponse().setBody(CoreJson.encodeToString(chapter(ids.indexOf(url.queryParameter("item")).coerceAtLeast(0))))
                    // The voice stays on its way, so it is still 听书 when the timer acts on it.
                    "/api/v1/fanqie/audio/play" -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                    else -> MockResponse().setBody("{}")
                }
            }
        }
        server.start()
        val app = compose.activity.application
        Shadows.shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_LEANBACK, true)
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        compose.awaitMain { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
    }

    @After fun tearDown() {
        vm.readerAudio.stop()
        vm.viewModelScope.cancel()
        vm.playback.close()
        server.shutdown()
    }

    private fun advanceMinutes(min: Int) = compose.runMain {
        sleepScope.testScheduler.advanceTimeBy(min * 60_000L)
        sleepScope.testScheduler.runCurrent()
    }

    private fun openBook() {
        compose.runMain { vm.openReader(book) }
        compose.awaitMain { vm.reader?.chapter?.valueOrNull?.itemId == "c1" }
    }

    /** Picks [label] in the reader menu's 定时停止 row, as the remote's OK on it does. */
    private fun pickInMenu(label: String) {
        compose.runMain { vm.intent(UiIntent.OpenReaderMenu) }
        compose.onNode(hasText(label) and hasClickAction()).performScrollTo().performClick()
        compose.runMain { vm.intent(UiIntent.CloseReaderMenu) }
        compose.waitForIdle()
    }

    /** The reading voice's chapter-end call, as [dev.margbug.mydouyin.tv.player.ReaderAudioController] makes it. */
    private fun chapterSpoken() = compose.runMain {
        AppViewModel::class.java.getDeclaredMethod("onReaderAudioChapterFinished").apply { isAccessible = true }.invoke(vm)
    }

    @Test fun aCountdownFromTheMenuPausesTheVoiceWhenItRunsOut() {
        openBook()
        compose.runMain { vm.toggleReaderAudio() }
        compose.awaitMain { vm.readerAudio.active }

        pickInMenu("15 分钟")
        compose.onNodeWithText("定时 · 15:00").assertExists()
        advanceMinutes(14)
        assertTrue(vm.readerAudio.active && !vm.readerAudio.paused)

        advanceMinutes(1)
        compose.waitForIdle()
        assertTrue("the voice paused", vm.readerAudio.paused)
        compose.onNodeWithText("定时停止时间已到，已停止朗读").assertExists()
        compose.onNodeWithText("继续阅读").assertExists()
    }

    @Test fun readToTheEndOfTheChapterStopsThereInsteadOfTurningOn() {
        openBook()
        pickInMenu("读完本章")
        chapterSpoken()
        compose.waitForIdle()
        assertTrue(vm.sleepTimer.state.isExpired)
        assertEquals("c1", vm.reader?.chapter?.valueOrNull?.itemId)
        compose.onNodeWithText("定时停止时间已到，已停止朗读").assertExists()

        // Without the timer the same chapter end turns on to the next one.
        compose.runMain { vm.dismissSleepExpired() }
        chapterSpoken()
        compose.awaitMain { vm.reader?.chapter?.valueOrNull?.itemId == "c2" }
    }

    @Test fun offOrLeavingTheReaderTakesTheTimerAwayButASettingsTimerStays() {
        openBook()
        pickInMenu("30 分钟")
        compose.runMain { vm.selectReaderSleepTimer(SleepTimerPreset.OFF) }
        advanceMinutes(31)
        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)

        pickInMenu("30 分钟")
        compose.runMain { vm.intent(UiIntent.CloseReader) }
        compose.awaitMain { vm.remote !is RemoteState.Reader }
        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)
        advanceMinutes(31)
        assertEquals("no countdown was left running", SleepTimerState.Off, vm.sleepTimer.state)

        // A timer set in 设置 is the whole app's: reading and leaving the reader keeps it.
        compose.runMain { vm.selectSleepTimer(SleepTimerPreset.MIN_30) }
        openBook()
        compose.runMain { vm.intent(UiIntent.CloseReader) }
        compose.awaitMain { vm.remote !is RemoteState.Reader }
        assertTrue(vm.sleepTimer.state is SleepTimerState.Countdown)
    }
}
