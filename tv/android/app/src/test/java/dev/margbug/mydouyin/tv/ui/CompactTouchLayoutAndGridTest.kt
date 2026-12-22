package dev.margbug.mydouyin.tv.ui

import android.graphics.Bitmap
import android.util.Base64
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.io.ByteArrayOutputStream
import java.util.concurrent.atomic.AtomicInteger
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

private val videos = List(39) { index ->
    MediaCard(Mode.BILI, "$index", "第${index}集 关于轻小说与动画的长标题", subtitle = "作者 · 今天")
}
private val mixed = SearchSection(Mode.BILI, items = listOf(
    MediaCard(Mode.BILI, "series", "番剧", aspect = Aspect.PORTRAIT),
) + videos)

class CompactGridTest {
    @Test fun landscapeWinsAtHalfOrMoreEvenWhenTheFirstResultIsAPoster() {
        assertEquals(Aspect.LANDSCAPE, sectionGridAspect(mixed))
        assertEquals(Aspect.LANDSCAPE, sectionGridAspect(mixed.copy(items = mixed.items.take(2))))
        assertEquals(Aspect.PORTRAIT, sectionGridAspect(mixed.copy(items = mixed.items.take(1))))
        val vertical = listOf(videos[0], videos[1].copy(isVertical = true), videos[2].copy(source = Mode.DOUYIN))
        assertEquals(Aspect.VERTICAL, sectionGridAspect(mixed.copy(items = vertical)))
    }

    @Test fun narrowTouchGridsHaveTwoColumnsRegardlessOfCoverShape() {
        for (aspect in Aspect.entries) {
            assertEquals(1, searchGridColumns(239.dp, false, aspect))
            assertEquals(2, searchGridColumns(240.dp, false, aspect))
            assertEquals(2, searchGridColumns(420.dp, false, aspect))
            assertEquals(2, touchGridColumns(366.dp, aspect, 16.dp))
            assertEquals(2, searchGridColumns(599.dp, false, aspect))
        }
        assertEquals(4, searchGridColumns(600.dp, false, Aspect.VERTICAL))
        assertEquals(4, searchGridColumns(500.dp, true, Aspect.VERTICAL))
    }
}

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CompactTouchLayoutAndGridTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val popularRequests = AtomicInteger()
    private lateinit var vm: AppViewModel

    private fun awaitResponse(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun openBrowse(mode: Mode = Mode.BILI, isTv: Boolean = false) {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = when (url.encodedPath) {
                    // On a phone or tablet Hongguo's 推荐 is the embedded 刷剧 swipe feed (iOS `.dramaFeed`), so the
                    // plain poster grid these tests measure opens on 追剧; TV keeps 推荐 as a grid.
                    "/api/v1/modes/hongguo/channels" -> if (isTv) {
                        """{"channels":[{"id":"recommend","title":"推荐","kind":"grid"},{"id":"track","title":"追剧","kind":"mine"}]}"""
                    } else {
                        """{"channels":[{"id":"track","title":"追剧","kind":"mine"},{"id":"recommend","title":"推荐","kind":"grid"}]}"""
                    }
                    "/api/v1/modes/hongguo/feed" -> {
                        val filters = if (url.queryParameter("channel") == "track") listOf(
                            FilterGroup("track", "追剧", listOf(FilterOption("favorites", "我的追剧"), FilterOption("recent", "最近观看"))),
                            FilterGroup("source", "来源", listOf(FilterOption("all", "全部"), FilterOption("hongguo", "红果"), FilterOption("fanqie", "番茄"))),
                        ) else emptyList()
                        CoreJson.encodeToString(FeedPage.serializer(), FeedPage(items = dramas, filters = filters))
                    }
                    "/api/v1/modes/bili/channels" -> """{"channels":[{"id":"home","title":"推荐","kind":"grid"},{"id":"hot","title":"热门","kind":"grid"}]}"""
                    "/api/v1/modes/bili/feed" -> {
                        val cards = if (url.queryParameter("channel") == "hot") {
                            listOf(MediaCard(Mode.BILI, "hot", "热门第${popularRequests.incrementAndGet()}次"))
                        } else videos
                        CoreJson.encodeToString(FeedPage.serializer(), FeedPage(items = cards))
                    }
                    "/api/v1/auth/douyin/qr/start" -> """{"sessionId":"qr","qrUrl":"https://sso.douyin.com/login?a=1&b=2"}"""
                    "/api/v1/play/interact" -> {
                        val action = CoreJson.decodeFromString(InteractRequest.serializer(), request.body.readUtf8())
                        if (action.action != InteractAction.FOLLOW || action.authorId != "creator") return MockResponse().addHeader("Connection", "close").setResponseCode(400)
                        """{"canFollow":true,"followed":${action.on}}"""
                    }
                    "/api/v1/search" -> {
                        val section = if (mode == Mode.HONGGUO) SearchSection(mode, items = dramas) else mixed
                        CoreJson.encodeToString(SearchResponse.serializer(), SearchResponse(listOf(section)))
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        awaitResponse { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.selectMode(mode)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides isTv) { AppRoot(vm) } }
        awaitResponse { vm.feeds["${mode.id}/${vm.channelId}"]?.load is Load.Ready }
    }

    @After fun close() {
        if (::vm.isInitialized) vm.playback.close()
        server.shutdown()
    }

    @Test fun longCreatorNameLeavesBothFollowButtonsVisibleAndTappable() {
        openBrowse()
        val session = PlaySession(
            sessionId = "play", source = Mode.DOUYIN, id = "video", streamUrl = server.url("/video.mp4").toString(),
            author = "这是很长的抖音作者昵称".repeat(5), authorId = "creator",
            actions = PlayActions(canLike = true, canCollect = true, canFollow = true),
        )
        compose.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id), startAtSec = 0)
        }
        // The phone feed follows from the avatar badge on the rail, which a long name cannot push off screen.
        val follow = compose.onNodeWithContentDescription("关注")
        assertTrue(follow.assertIsDisplayed().getUnclippedBoundsInRoot().right <= 390.dp)
        follow.performClick()
        awaitResponse { vm.playback.session?.actions?.followed == true }
        compose.onNodeWithContentDescription("已关注").assertIsDisplayed().performClick()
        awaitResponse { vm.playback.session?.actions?.followed == false }
        compose.onNodeWithContentDescription("关注").assertIsDisplayed()
    }

    @Test fun phoneCanGoFromWebLoginToTheDouyinAppWithoutWaitingForQrFailure() {
        openBrowse()
        compose.runMain { vm.startLogin(Mode.DOUYIN, preferWeb = true) }
        compose.onNodeWithText("扫码 / App 登录").assertIsDisplayed().performClick()
        awaitResponse { vm.login?.start is Load.Ready }
        for (label in listOf("网页登录", "桌面伴侣同步")) compose.onNodeWithText(label).assertIsDisplayed()
        compose.onNodeWithText("打开抖音 App 确认登录").assertIsDisplayed().performClick()
        val app = shadowOf(compose.activity.application)
        awaitResponse { app.peekNextStartedActivity()?.data?.scheme == "snssdk1128" }
        val intent = app.nextStartedActivity
        assertEquals("com.ss.android.ugc.aweme", intent.`package`)
        assertEquals("https://sso.douyin.com/login?a=1&b=2", intent.data?.getQueryParameter("url"))
        compose.runMain { vm.closeLogin() }
    }

    @Test fun imageQrOpensTheEncodedAddressInsideDouyin() {
        val target = "https://sso.douyin.com/login?from=qr&next=%2F"
        val png = ByteArrayOutputStream()
        requireNotNull(qrBitmap(target, 480)).asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, png)
        val code = "data:image/png;base64," + Base64.encodeToString(png.toByteArray(), Base64.NO_WRAP)
        assertEquals(target, douyinLoginUri(code)?.getQueryParameter("url"))
    }

    @Test fun modeDeckBottomSheetDismissesOnBackdropAndSwitchesChannelsAndModes() {
        openBrowse()
        compose.onNodeWithText("哔哩哔哩").performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
        compose.onNodeWithContentDescription("关闭").performClick()
        compose.onNodeWithText("切换平台").assertDoesNotExist()
        compose.onNodeWithText("热门").performClick()
        awaitResponse { vm.feeds["bili/hot"]?.load is Load.Ready }
        compose.onNodeWithText("热门第1次").assertIsDisplayed()
        compose.onNodeWithText("哔哩哔哩").performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
        compose.onNodeWithText("红果短剧").performClick()
        compose.onNodeWithText("切换平台").assertDoesNotExist()
        assertEquals(Mode.HONGGUO, vm.mode)
    }

    private val dramas = List(25) { i ->
        MediaCard(Mode.HONGGUO, "$i", "夏日的约定第${i}季", subtitle = "全30集", aspect = Aspect.PORTRAIT,
            isVertical = true, badge = "都市", score = "9.2")
    }

    private fun dramaBounds(index: Int) = compose.onNodeWithText(dramas[index].title).getUnclippedBoundsInRoot()

    private fun assertFirstRowThrough(index: Int) {
        // Grid cells split spare pixels, so 3:4 posters can differ slightly in height.
        assertEquals(dramaBounds(0).top.value, dramaBounds(index).top.value, 2f)
    }

    @Test fun hongguoPhoneFitsThreePostersAndRemembersListAcrossChannels() {
        openBrowse(Mode.HONGGUO)
        assertFirstRowThrough(2)
        assertTrue(dramaBounds(3).top > dramaBounds(0).top)
        // The poster's meta line reads 「都市 · 全30集」.
        assertTrue(compose.onAllNodes(hasText("全30集", substring = true))[8].getUnclippedBoundsInRoot().bottom <= 844.dp)
        compose.onNodeWithText("列表").performClick()
        assertTrue(dramaBounds(1).top > dramaBounds(0).top)
        val reopened = AppViewModel(compose.activity.application, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        try {
            assertTrue(reopened.hongguoList)
        } finally {
            reopened.playback.close()
        }
        compose.onNodeWithText("追剧").performClick()
        awaitResponse { vm.feeds["hongguo/track"]?.load is Load.Ready }
        assertTrue(dramaBounds(1).top > dramaBounds(0).top)
        compose.onNodeWithText("网格").performClick()
        assertFirstRowThrough(2)
    }

    @Test fun hongguoSearchCanSwitchBetweenPostersAndRows() {
        openBrowse(Mode.HONGGUO)
        compose.onNodeWithContentDescription("搜索").performClick()
        val field = compose.onNode(hasSetTextAction())
        field.performTextInput("夏日")
        field.performImeAction()
        awaitResponse { vm.search.submission?.load is Load.Ready }
        assertFirstRowThrough(2)
        compose.onNodeWithText("列表视图").performClick()
        assertTrue(dramaBounds(1).top > dramaBounds(0).top)
    }

    @Test @Config(qualifiers = "w800dp-h360dp-land-xhdpi")
    fun hongguoLandscapePhoneFitsSevenPostersInEveryChannel() {
        openBrowse(Mode.HONGGUO)
        assertFirstRowThrough(6)
        compose.onNodeWithText(dramas[6].title).assertIsDisplayed()
        // A landscape phone keeps the phone header, whose channel tabs are text.
        compose.onNodeWithText("追剧").performClick()
        awaitResponse { vm.feeds["hongguo/track"]?.load is Load.Ready }
        assertFirstRowThrough(6)
    }

    @Test @Config(qualifiers = "w1024dp-h768dp-land-mdpi")
    fun hongguoTabletFitsMorePostersAndMultipleCompactColumns() {
        openBrowse(Mode.HONGGUO)
        // Beside the 240dp sidebar the tablet still fits seven posters a row.
        assertFirstRowThrough(6)
        compose.onNodeWithText("列表视图").performClick()
        assertEquals(dramaBounds(0).top, dramaBounds(1).top)
        assertTrue(dramaBounds(3).top > dramaBounds(0).top)
    }

    @Test @Config(qualifiers = "w1280dp-h720dp-land-mdpi")
    fun hongguoTvCanSwitchLayoutAndMoveFocusIntoList() {
        openBrowse(Mode.HONGGUO, isTv = true)
        assertFirstRowThrough(7)
        val toggle = compose.onNodeWithText("列表")
        compose.onRoot().performKeyInput { pressKey(Key.DirectionRight) }
        toggle.assertIsFocused()
        toggle.performKeyInput { pressKey(Key.DirectionCenter) }
        compose.onNodeWithText("网格").assertIsFocused().performKeyInput { pressKey(Key.DirectionDown) }
        compose.onNodeWithText(dramas[2].title).assertIsFocused().performKeyInput { pressKey(Key.DirectionUp) }
        compose.onNodeWithText("网格").assertIsFocused().performKeyInput { pressKey(Key.DirectionCenter) }
        assertFirstRowThrough(7)
    }

    @Test fun phoneUsesFullWidthAndCanSwitchRefreshAndNavigate() {
        openBrowse()
        // Option A floating bottom dock exposes 4 primary tabs directly on phones.
        compose.onNodeWithText("发现").assertIsDisplayed()
        compose.onNodeWithText("搜索").assertIsDisplayed()
        compose.onNodeWithText("片库").assertIsDisplayed()
        compose.onNodeWithText("设置").assertIsDisplayed()
        // The primary tab opens on a banner of the first four; the full-width grid starts at the fifth.
        val first = compose.onNodeWithText(videos[4].title).getUnclippedBoundsInRoot()
        val second = compose.onNodeWithText(videos[5].title).getUnclippedBoundsInRoot()
        val third = compose.onNodeWithText(videos[6].title).getUnclippedBoundsInRoot()
        assertTrue(first.left < 24.dp && second.right > 366.dp)
        assertEquals(first.top, second.top)
        assertTrue(third.top > first.top && third.left == first.left)
        compose.onNodeWithText("热门").performClick()
        awaitResponse { vm.feeds["bili/hot"]?.load is Load.Ready }
        compose.onNodeWithText("热门第1次").assertIsDisplayed()
        compose.onNodeWithContentDescription("刷新").performClick()
        awaitResponse { popularRequests.get() == 2 && vm.feeds["bili/hot"]?.load is Load.Ready }
        compose.onNodeWithText("热门第2次").assertIsDisplayed()
        compose.onNodeWithText("设置").performClick()
        assertEquals(Page.SETTINGS, vm.page)
        compose.onNodeWithText("发现").performClick()
        assertEquals(Page.FEED, vm.page)
        compose.onNodeWithText("热门第2次").assertIsDisplayed()
        compose.onNodeWithText("哔哩哔哩").performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
    }

    @Test fun phoneSearchAlignsPosterWithLandscapeVideosAndBackDismissesDrawerFirst() {
        openBrowse()
        compose.onNodeWithContentDescription("搜索").performClick()
        compose.idleMain()
        assertEquals(Mode.BILI, vm.search.lockedMode)
        val field = compose.onNode(hasSetTextAction())
        field.performTextInput("动画")
        field.performImeAction()
        awaitResponse { vm.search.submission?.load is Load.Ready }
        val poster = compose.onNodeWithText("番剧").getUnclippedBoundsInRoot()
        val video = compose.onNodeWithText(videos[0].title).getUnclippedBoundsInRoot()
        val next = compose.onNodeWithText(videos[1].title).getUnclippedBoundsInRoot()
        assertEquals(poster.top, video.top)
        assertTrue(next.top > video.top && next.left == poster.left)
        val layouts = mutableListOf<TextLayoutResult>()
        // The card merges its texts (cover monogram first); measure the title itself.
        compose.onNodeWithText(videos[0].title, useUnmergedTree = true).performSemanticsAction(SemanticsActions.GetTextLayoutResult) { it(layouts) }
        // Landscape cards reserve a fixed two-line title; Robolectric's CJK font fits this one on a line.
        assertEquals(2, layouts.single().layoutInput.maxLines)
        compose.onNodeWithText("发现").performClick()
        assertEquals(Page.FEED, vm.page)
        compose.onNodeWithText("哔哩哔哩").performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithText("切换平台").assertDoesNotExist()
        assertEquals(Page.FEED, vm.page)
    }

    @Test @Config(qualifiers = "w800dp-h360dp-land-xhdpi")
    fun landscapePhoneKeepsThePhoneShellDeckAndDetail() {
        openBrowse()
        compose.onNodeWithText("发现").assertIsDisplayed()
        compose.onNodeWithContentDescription("MyBili · 切换模式").assertDoesNotExist()
        compose.onNodeWithText("哔哩哔哩").performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
        compose.onNodeWithText("切换模式").assertDoesNotExist()
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithText("切换平台").assertDoesNotExist()

        compose.runMain { vm.openDetail(videos[0]) }
        compose.idleMain()
        // The phone detail page has an icon back button; the wide (tablet/TV) page has a 「‹ 返回」 pill.
        compose.onNodeWithContentDescription("返回").assertIsDisplayed()
        compose.onNodeWithText("返回", substring = true).assertDoesNotExist()
    }

    @Test @Config(qualifiers = "w800dp-h600dp-land-xhdpi")
    fun tabletUsesTheSidebarShellAndModeSearchBar() {
        openBrowse()
        compose.onNodeWithText("内置平台").assertIsDisplayed()
        compose.onNodeWithContentDescription("MyBili · 切换模式").assertDoesNotExist()
        compose.onNodeWithText("搜索${vm.modeInfo().label}", substring = true).assertIsDisplayed()
        compose.onNodeWithContentDescription("刷新").assertDoesNotExist()
        compose.onNodeWithText("设置").performClick()
        compose.runMain { assertEquals(Page.SETTINGS, vm.page) }
        compose.onNodeWithText("展开平台面板").performScrollTo().performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
    }
}
