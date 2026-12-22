package dev.margbug.mydouyin.tv.ui

import android.webkit.CookieManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.core.clearDouyinCookies
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #787: the Douyin accounts synced from the desktop list on the phone, switch with one tap, and grow by a web login. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class DouyinAccountsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val requests = CopyOnWriteArrayList<String>()
    private lateinit var vm: AppViewModel

    private fun accounts(bobActive: Boolean) =
        """{"accounts":[{"id":"sec-alice","name":"Alice","active":${!bobActive}},{"id":"sec-bob","name":"Bob","active":$bobActive}]}"""

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun open() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val key = "${request.method} ${request.requestUrl?.encodedPath}"
                requests += key
                return MockResponse().addHeader("Connection", "close").setBody(
                    when (key) {
                        "GET /api/v1/auth/douyin/accounts" -> accounts(bobActive = false)
                        "POST /api/v1/auth/douyin/accounts/sec-bob/switch" -> accounts(bobActive = true)
                        else -> "{}"
                    },
                )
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
        AppViewModel::class.java.getDeclaredMethod("setAuth", AuthStatus::class.java).apply {
            isAccessible = true
            invoke(vm, AuthStatus(mapOf("douyin" to AuthModeStatus(signedIn = true, account = "Alice", multiAccount = true))))
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
    }

    @After fun close() {
        if (::vm.isInitialized) vm.playback.close()
        server.shutdown()
    }

    @Test fun syncedAccountsSwitchWithOneTapAndAddByWebLogin() {
        open()
        compose.runMain { vm.openAccount(Mode.DOUYIN) }
        await { vm.savedAccounts.size == 2 }
        compose.onNodeWithText("✓ Alice").assertIsDisplayed()
        compose.onNodeWithText("Bob").performClick()
        await { vm.savedAccounts.singleOrNull { it.active }?.name == "Bob" }
        assertEquals(1, requests.count { it == "POST /api/v1/auth/douyin/accounts/sec-bob/switch" })

        compose.onNodeWithText("+ 添加账号").performClick()
        await { vm.webLogin != null }
        assertEquals(WebLoginSite.DOUYIN, vm.webLogin?.site)
    }

    @Test fun addingAnAccountForgetsOnlyDouyinsWebLogin() {
        val manager = CookieManager.getInstance()
        manager.setCookie("https://www.douyin.com/", "sessionid=alice; Domain=.douyin.com; Path=/")
        manager.setCookie("https://www.tiktok.com/", "sessionid=tt; Domain=.tiktok.com; Path=/")
        clearDouyinCookies(manager)
        assertFalse(manager.getCookie("https://www.douyin.com/").orEmpty().contains("sessionid=alice"))
        assertTrue(manager.getCookie("https://www.tiktok.com/").orEmpty().contains("sessionid=tt"))
    }
}
