package dev.margbug.mydouyin.tv.ui

import android.webkit.CookieManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.ui.phone.PhoneWebLoginSheet
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/**
 * #970: a user already signed in to Douyin opens the search verification page. The page rotating its other
 * cookies is no new login, so the sheet stays open until the user confirms the verification; a session that
 * really changes still imports by itself.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [23, 35], qualifiers = "w390dp-h844dp-port-xhdpi")
class DouyinSearchVerify970Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val imports = CopyOnWriteArrayList<String>()
    private val searches = CopyOnWriteArrayList<String>()
    private lateinit var vm: AppViewModel
    private val cookies get() = CookieManager.getInstance()

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun setCookie(pair: String) = cookies.setCookie("https://www.douyin.com/", "$pair; Domain=.douyin.com; Path=/")

    /** Lets the sheet's cookie watch look several times. */
    private fun watchSeveralTimes() {
        repeat(4) {
            compose.mainClock.advanceTimeBy(1_600)
            ShadowLooper.idleMainLooper()
            compose.idleMain()
        }
    }

    private fun open() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath
                return when {
                    path == "/api/v1/auth/douyin/import" -> {
                        imports += request.body.readUtf8()
                        MockResponse().addHeader("Connection", "close").setBody("""{"signedIn":true,"account":"Alice","canImport":true}""")
                    }
                    path == "/api/v1/search" -> {
                        searches += request.requestUrl?.queryParameter("q").orEmpty()
                        MockResponse().addHeader("Connection", "close").setBody("""{"sections":[{"source":"douyin","errorCode":"need_companion","error":"抖音要求先完成验证"}]}""")
                    }
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        await { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { PhoneWebLoginSheet(vm) } }
    }

    @After fun close() {
        if (::vm.isInitialized) vm.playback.close()
        server.shutdown()
        cookies.removeAllCookies(null)
    }

    @Test fun signedInUserOpeningSearchVerificationIsNotImportedUntilTheyConfirm() {
        setCookie("sessionid=alice")
        setCookie("msToken=first")
        setCookie("s_v_web_id=verify_old")
        open()
        compose.runMain {
            vm.openModeSearch(Mode.DOUYIN)
            vm.submitSearch("猫")
        }
        await { searches.size == 1 }
        compose.runMain { vm.startLogin(Mode.DOUYIN, preferWeb = true, searchQuery = "猫") }
        compose.idleMain()
        compose.onNodeWithText("完成页面里的验证后，点「已完成验证」").assertExists()

        // The verification page loads and rotates every cookie but the session.
        setCookie("msToken=second")
        setCookie("s_v_web_id=verify_new")
        setCookie("ttwid=guest")
        watchSeveralTimes()

        assertEquals(emptyList<String>(), imports)
        assertNotNull(vm.webLogin)
        assertEquals(1, searches.size)

        compose.onNodeWithText("已完成验证").performClick()
        await { vm.webLogin == null && searches.size == 2 }
        assertEquals(1, imports.size)
        assertTrue(imports.single(), imports.single().contains("\"s_v_web_id\",\"value\":\"verify_new\""))
        assertEquals(listOf("猫", "猫"), searches)
    }

    @Test fun aNewSessionStillImportsByItself() {
        setCookie("msToken=first")
        open()
        compose.runMain { vm.startLogin(Mode.DOUYIN, preferWeb = true) }
        compose.idleMain()
        watchSeveralTimes()
        assertEquals(emptyList<String>(), imports)

        setCookie("sessionid=bob")
        watchSeveralTimes()
        await { vm.webLogin == null }
        assertEquals(1, imports.size)
        assertTrue(imports.single(), imports.single().contains("\"sessionid\",\"value\":\"bob\""))
        assertNull(vm.webLogin)
        assertEquals(emptyList<String>(), searches)
    }

    @Test fun sessionKeyIgnoresCookiesThePageRotates() {
        val site = WebLoginSite.DOUYIN
        assertNull(site.sessionKey("msToken=a; ttwid=b"))
        assertEquals(
            site.sessionKey("sessionid=alice; msToken=a; s_v_web_id=one"),
            site.sessionKey("ttwid=x; s_v_web_id=two; sessionid=alice; msToken=b"),
        )
        assertTrue(site.sessionKey("sessionid=alice") != site.sessionKey("sessionid=bob"))
    }
}
