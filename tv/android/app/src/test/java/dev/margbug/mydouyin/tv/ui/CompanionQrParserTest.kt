package dev.margbug.mydouyin.tv.ui

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.google.zxing.BarcodeFormat
import com.google.zxing.qrcode.QRCodeWriter
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.ui.phone.CompanionPairQR
import dev.margbug.mydouyin.tv.ui.phone.CompanionPairQRParser
import dev.margbug.mydouyin.tv.ui.phone.decodeQrPixels
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** Every pairing QR form a desktop or a screenshot may carry, and scanning one from the gallery to pairing. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CompanionQrParserTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val pairBodies = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = when (request.requestUrl?.encodedPath) {
                    "/api/v1/companion/pair" -> {
                        pairBodies.add(request.body.readUtf8())
                        """{"paired":true,"peerId":"p1","peerName":"书房电脑"}"""
                    }
                    "/api/v1/companion/discover" -> """{"peers":[]}"""
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun parsesEveryForm() {
        val full = CompanionPairQR(host = "192.168.1.10", port = 43220, code = "123456", name = "书房电脑")
        assertEquals(full, CompanionPairQRParser.parse("mydouyin://pair?host=192.168.1.10&port=43220&code=123456&name=%E4%B9%A6%E6%88%BF%E7%94%B5%E8%84%91"))
        assertEquals(full, CompanionPairQRParser.parse("""{"host":"192.168.1.10","port":43220,"code":"123456","name":"书房电脑"}"""))
        assertEquals(full, CompanionPairQRParser.parse(""" {"host":"192.168.1.10","port":"43220","code":123456,"name":"书房电脑"} """))

        val plain = CompanionPairQR(host = "192.168.1.10", port = 43221, code = "654321")
        assertEquals(plain, CompanionPairQRParser.parse("http://192.168.1.10:43221/pair?code=654321"))
        assertEquals(plain, CompanionPairQRParser.parse("https://example.com/pair?host=192.168.1.10&port=43221&code=654321"))
        assertEquals(plain, CompanionPairQRParser.parse("""{"addr":"192.168.1.10:43221","code":"654321"}"""))
        assertEquals(plain, CompanionPairQRParser.parse("192.168.1.10:43221/654321"))
        assertEquals(plain, CompanionPairQRParser.parse("192.168.1.10:43221 654321"))
        assertEquals(plain, CompanionPairQRParser.parse("192.168.1.10:43221?code=654321"))
        assertEquals(plain, CompanionPairQRParser.parse("192.168.1.10:43221#654321"))

        assertEquals(CompanionPairQR("fd7a:115c::1", 43221, "654321"), CompanionPairQRParser.parse("[fd7a:115c::1]:43221/654321"))
        assertEquals(CompanionPairQR("nas.local", 43220, "654321"), CompanionPairQRParser.parse("nas.local/654321"))
        assertEquals(43220, CompanionPairQRParser.parse("mydouyin://pair?host=nas.local&code=654321")?.port)
    }

    @Test
    fun bareCodeLeavesThePeerOpen() {
        val payload = CompanionPairQRParser.parse("\n012345 ")!!
        assertTrue(payload.isCodeOnly)
        assertEquals("012345", payload.code)
        assertEquals(CompanionPairQRParser.DEFAULT_PORT, payload.port)
        assertFalse(CompanionPairQRParser.parse("10.0.0.2:43220/012345")!!.isCodeOnly)
    }

    @Test
    fun rejectsWhatIsNotAPairingCode() {
        listOf(
            "", "12345", "1234567", "12345a", "１２３４５６",
            "https://www.douyin.com/video/7300000000000000000",
            "mydouyin://pair?host=10.0.0.2&code=12345",
            "mydouyin://pair?code=123456",
            "ftp://10.0.0.2/123456",
            "10.0.0.2:99999/123456",
            "10.0.0.2:43220",
            """{"host":"10.0.0.2","port":43220}""",
            """{"code":"123456"}""",
            """{"addr":"10.0.0.2:x","code":"123456"}""",
            "{not json",
            "bad host!:43220/123456",
        ).forEach { raw -> assertNull(raw, CompanionPairQRParser.parse(raw)) }
    }

    @Test
    fun galleryScreenshotPairsWithTheScannedDesktop() {
        val text = "mydouyin://pair?host=192.168.1.10&port=43221&code=654321"
        val qr = qrBitmap(text)
        val pixels = IntArray(qr.width * qr.height).also { qr.getPixels(it, 0, qr.width, 0, 0, qr.width, qr.height) }
        assertEquals(text, decodeQrPixels(pixels, qr.width, qr.height))

        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.showPage(Page.COMPANION) }
        compose.onNodeWithText("扫码配对").performClick()
        compose.onNodeWithText("扫描电脑上的配对二维码").assertExists()

        // Without camera permission (an emulator), a screenshot from the gallery still pairs.
        val shot = File(compose.activity.cacheDir, "pair-qr.png")
        shot.outputStream().use { qr.compress(Bitmap.CompressFormat.PNG, 100, it) }
        compose.onNodeWithText("从相册识别").performClick()
        val shadow = shadowOf(compose.activity)
        val picker = generateSequence { shadow.nextStartedActivityForResult }.first { it.intent.action == Intent.ACTION_GET_CONTENT }
        compose.runMain { shadow.receiveResult(picker.intent, Activity.RESULT_OK, Intent().setData(Uri.fromFile(shot))) }

        awaitCondition { pairBodies.isNotEmpty() }
        val body = pairBodies.single()
        assertTrue(body, body.contains("\"host\":\"192.168.1.10\"") && body.contains("\"port\":43221") && body.contains("\"code\":\"654321\""))
        compose.onNodeWithContentDescription("关闭扫码").assertDoesNotExist()
    }

    @Test
    fun bareCodeWaitsForAPeerThenPairsWithIt() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.showPage(Page.COMPANION) }
        compose.onNodeWithText("扫码配对").performClick()
        val shot = File(compose.activity.cacheDir, "code-qr.png")
        shot.outputStream().use { qrBitmap("246810").compress(Bitmap.CompressFormat.PNG, 100, it) }
        compose.onNodeWithText("从相册识别").performClick()
        val shadow = shadowOf(compose.activity)
        val picker = generateSequence { shadow.nextStartedActivityForResult }.first { it.intent.action == Intent.ACTION_GET_CONTENT }
        compose.runMain { shadow.receiveResult(picker.intent, Activity.RESULT_OK, Intent().setData(Uri.fromFile(shot))) }

        awaitCondition { vm.peers != null }
        compose.onNodeWithText("已识别配对码 246810", substring = true).assertExists()
        assertTrue(pairBodies.isEmpty())

        // Entering the desktop's address then pairs with the waiting code, no second typing.
        compose.onAllNodes(hasSetTextAction())[0].performTextInput("192.168.1.30:43220")
        compose.onNodeWithText("连接配对").performClick()
        awaitCondition { pairBodies.isNotEmpty() }
        val body = pairBodies.single()
        assertTrue(body, body.contains("\"host\":\"192.168.1.30\"") && body.contains("\"code\":\"246810\""))
    }

    private fun qrBitmap(text: String): Bitmap {
        val matrix = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 360, 360)
        val bmp = Bitmap.createBitmap(matrix.width, matrix.height, Bitmap.Config.ARGB_8888)
        for (y in 0 until matrix.height) for (x in 0 until matrix.width) {
            bmp.setPixel(x, y, if (matrix[x, y]) android.graphics.Color.BLACK else android.graphics.Color.WHITE)
        }
        return bmp
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun createReadyVm(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        awaitCondition { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }
}
