package dev.margbug.mydouyin.tv.ui

import android.content.pm.PackageManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.InputMode
import androidx.compose.ui.input.InputModeManager
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.platform.LocalInputModeManager
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyChild
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.util.concurrent.TimeUnit
import okhttp3.mockwebserver.RecordedRequest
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
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * #1074: on a TV the remote alone lists a platform's saved accounts from 设置 → 平台账号, switches with OK,
 * removes one only after 确认移除, and adds one by QR login that joins the list instead of replacing it.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-mdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TvAccounts1074Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    /** The core's saved accounts of each mode, as id to name, and which one is in use. */
    private class Saved(val names: MutableMap<String, String>, var active: String?)
    private val saved = mutableMapOf<Mode, Saved>()
    private var qrAdds: Pair<String, String>? = null

    private fun accountsJson(m: Mode): String {
        val s = saved.getValue(m)
        val list = s.names.entries.joinToString(",") { (id, name) ->
            """{"id":"$id","name":"$name","handle":"UID $id","active":${id == s.active}}"""
        }
        return """{"accounts":[$list]}"""
    }

    private fun authJson(): String = saved.entries.joinToString(",", """{"modes":{""", "}}") { (m, s) ->
        """"${m.id}":{"signedIn":${s.active != null},"account":"${s.names[s.active].orEmpty()}","canQr":true,"multiAccount":true}"""
    }

    private fun answer(req: RecordedRequest): String? {
        val path = req.requestUrl!!.encodedPath
        if (path == "/api/v1/auth/status") return authJson()
        val m = saved.keys.firstOrNull { path.startsWith("/api/v1/auth/${it.id}/") } ?: return null
        val s = saved.getValue(m)
        val rest = path.removePrefix("/api/v1/auth/${m.id}/")
        return when {
            rest == "accounts" -> accountsJson(m)
            rest.endsWith("/switch") -> {
                s.active = rest.removePrefix("accounts/").removeSuffix("/switch")
                accountsJson(m)
            }
            req.method == "DELETE" && rest.startsWith("accounts/") -> {
                val id = rest.removePrefix("accounts/")
                s.names.remove(id)
                if (s.active == id) s.active = s.names.keys.firstOrNull()
                accountsJson(m)
            }
            rest == "qr/start" -> """{"sessionId":"qr-1","qrUrl":"https://passport.bilibili.com/scan?k=1","expiresInSec":180,"pollIntervalSec":2}"""
            rest == "qr/poll" -> {
                val (id, name) = requireNotNull(qrAdds)
                s.names[id] = name
                s.active = id
                """{"status":"confirmed","account":"$name"}"""
            }
            else -> null
        }
    }

    @Before fun setUp() {
        Shadows.shadowOf(compose.activity.application.packageManager).setSystemFeature(PackageManager.FEATURE_LEANBACK, true)
        saved[Mode.BILI] = Saved(linkedMapOf("1001" to "老账号", "2002" to "小明"), "1001")
        saved[Mode.DOUYIN] = Saved(linkedMapOf("sec-a" to "抖音甲", "sec-b" to "抖音乙"), "sec-a")
        core.route = { req, _ -> synchronized(saved) { answer(req) }?.let { PhoneTestCore.json(it) } }
        core.start()
        vm = core.readyVm(Mode.BILI)
        core.setState(
            vm,
            "auth",
            AuthStatus(
                mapOf(
                    "bili" to AuthModeStatus(signedIn = true, account = "老账号", canQr = true, multiAccount = true),
                    "douyin" to AuthModeStatus(signedIn = true, account = "抖音甲", multiAccount = true),
                ),
            ),
        )
        var inputMode: InputModeManager? = null
        compose.setContent {
            inputMode = LocalInputModeManager.current
            CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) }
        }
        compose.runMain { inputMode!!.requestInputMode(InputMode.Keyboard) }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.idleMain()
    }

    private fun focused(): SemanticsNodeInteraction = compose.onNode(isFocused())

    private fun sent(method: String, path: String) = core.requests.count { it.first.method == method && it.first.requestUrl!!.encodedPath == path }

    private fun accountsShown(m: Mode) = (vm.remote as? RemoteState.Modal)?.kind == ModalKind.LOGOUT && vm.accountMode == m

    /** Moves to the mode's row in 设置 → 平台账号 and opens it with OK. */
    private fun openFromSettings(m: Mode) {
        compose.runMain {
            vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        }
        val label = vm.modeInfo(m).label
        val row = hasText(label) and hasText("切换 / 添加账号", substring = true) and hasClickAction()
        compose.onNode(hasScrollToIndexAction() and hasAnyChild(hasClickAction()) and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange))
            .performScrollToNode(row)
        compose.onNode(row).performSemanticsAction(SemanticsActions.RequestFocus)
        press(Key.DirectionCenter)
        core.await { accountsShown(m) && vm.savedAccounts.size == saved.getValue(m).names.size }
    }

    @Test fun biliAccountsSwitchWithOkAndRemoveOnlyAfterConfirming() {
        openFromSettings(Mode.BILI)
        compose.onNodeWithText("使用中").assertIsDisplayed()
        // Focus starts on the account in use; the remote moves down to 小明 and OK switches to it.
        focused().assert(hasText("老账号"))
        press(Key.DirectionDown)
        focused().assert(hasText("小明"))
        press(Key.DirectionCenter)
        core.await { vm.savedAccounts.singleOrNull { it.active }?.name == "小明" }
        assertEquals(1, sent("POST", "/api/v1/auth/bili/accounts/2002/switch"))
        assertEquals("已切换至账号「小明」", vm.toast?.message)
        core.await { vm.accountName(Mode.BILI) == "小明" }
        focused().assert(hasText("小明"))

        // 移除 asks first: OK on it turns it into 确认移除 with focus on 取消, so a second OK keeps the account.
        press(Key.DirectionRight)
        focused().assert(hasText("移除"))
        press(Key.DirectionCenter)
        focused().assert(hasText("取消"))
        press(Key.DirectionCenter)
        focused().assert(hasText("移除"))
        assertEquals(0, sent("DELETE", "/api/v1/auth/bili/accounts/2002"))

        // Asked again, the remote moves left onto 确认移除: the one in use goes and the account left takes over.
        press(Key.DirectionCenter)
        press(Key.DirectionLeft)
        focused().assert(hasText("确认移除"))
        press(Key.DirectionCenter)
        core.await { vm.savedAccounts.map { it.name } == listOf("老账号") }
        assertEquals(1, sent("DELETE", "/api/v1/auth/bili/accounts/2002"))
        assertEquals("已移除账号「小明」", vm.toast?.message)
        core.await { vm.accountName(Mode.BILI) == "老账号" }
        focused().assert(hasText("老账号"))
    }

    @Test fun addingABiliAccountByQrJoinsTheListAndShowsItInUse() {
        qrAdds = "3003" to "小红"
        openFromSettings(Mode.BILI)
        compose.onNode(hasText("添加新账号", substring = true) and hasClickAction()).performSemanticsAction(SemanticsActions.RequestFocus)
        press(Key.DirectionCenter)
        core.await { vm.login?.mode == Mode.BILI }

        // The QR login confirms after its first poll; the accounts come back with 小红 added and in use.
        compose.waitUntil(60_000) {
            ShadowLooper.idleMainLooper(1, TimeUnit.SECONDS)
            vm.login == null && accountsShown(Mode.BILI) && vm.savedAccounts.size == 3
        }
        compose.idleMain()
        assertEquals(listOf("老账号", "小明", "小红"), vm.savedAccounts.map { it.name })
        assertEquals("小红", vm.savedAccounts.single { it.active }.name)
        assertEquals("小红", vm.accountName(Mode.BILI))
        compose.onNodeWithText("小红").assertIsDisplayed()
        focused().assert(hasText("小红"))
    }

    @Test fun douyinAccountsSwitchWithTheRemoteToo() {
        openFromSettings(Mode.DOUYIN)
        focused().assert(hasText("抖音甲"))
        press(Key.DirectionDown)
        press(Key.DirectionCenter)
        core.await { vm.savedAccounts.singleOrNull { it.active }?.name == "抖音乙" }
        assertEquals(1, sent("POST", "/api/v1/auth/douyin/accounts/sec-b/switch"))
        assertTrue(vm.toast?.message.orEmpty().contains("抖音乙"))
    }
}
