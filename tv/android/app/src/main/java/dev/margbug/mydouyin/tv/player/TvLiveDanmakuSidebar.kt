package dev.margbug.mydouyin.tv.player

import android.content.Context
import android.content.SharedPreferences
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims

internal const val TV_LIVE_DANMAKU_SIDEBAR_PREFS = "tv_live_danmaku_sidebar"
internal const val TV_LIVE_DANMAKU_MAX_ITEMS = 200
internal const val TV_LIVE_SIDEBAR_WIDTH_RATIO = 0.28f
internal val TV_LIVE_SIDEBAR_MIN_WIDTH = 240.dp
internal val TV_LIVE_SIDEBAR_MAX_WIDTH = 560.dp

internal const val TV_LIVE_VIDEO_PANE_TAG = "tv_live_video_pane"
internal const val TV_LIVE_SIDEBAR_TAG = "tv_live_danmaku_sidebar"
internal const val TV_LIVE_SIDEBAR_TOGGLE_TAG = "tv_live_danmaku_sidebar_toggle"
internal const val TV_LIVE_SIDEBAR_CHROME_TOGGLE_TAG = "tv_live_danmaku_sidebar_chrome_toggle"
internal const val TV_LIVE_SIDEBAR_FLOATING_TOGGLE_TAG = "tv_live_danmaku_floating_toggle"
internal const val TV_LIVE_SIDEBAR_LIST_TAG = "tv_live_danmaku_sidebar_list"
internal const val TV_LIVE_SIDEBAR_EMPTY_TAG = "tv_live_danmaku_sidebar_empty"

private val SidebarBackground = Color(0xEB0C0D12)
private val SidebarBorder = Color(0x26FFFFFF)
private val SidebarHeaderDivider = Color(0x1FFFFFFF)
private val SidebarRowSurface = Color(0x1AFFFFFF)
private val SidebarMessageInk = Color(0xFFF5F5F7)

/** True when a TV player session is a live room with a live danmaku/chat stream (#1339). */
internal fun supportsTvLiveDanmakuSidebar(session: PlaySession?): Boolean =
    session != null && session.isLive && session.danmaku.supported

internal fun tvLiveSidebarToggleLabel(open: Boolean): String =
    if (open) "收起弹幕列表" else "弹幕列表"

/** Width of the right live danmaku panel (~28% of screen width, leaving ~72% for video). */
internal fun tvLiveSidebarWidth(totalWidth: Dp): Dp {
    if (totalWidth <= 0.dp) return 0.dp
    val maxWidth = minOf(TV_LIVE_SIDEBAR_MAX_WIDTH, totalWidth * 0.30f)
    val minWidth = minOf(TV_LIVE_SIDEBAR_MIN_WIDTH, maxWidth)
    return (totalWidth * TV_LIVE_SIDEBAR_WIDTH_RATIO).coerceIn(minWidth, maxWidth)
}

/** Keeps floating danmaku hidden while the sidebar is open unless the user enables both. */
internal fun shouldShowTvLiveFloatingDanmaku(sidebarOpen: Boolean, floatingOverlayWithSidebar: Boolean): Boolean =
    !sidebarOpen || floatingOverlayWithSidebar

/** Keeps only the newest [maxItems] messages so live sidebar memory stays bounded. */
internal fun boundTvLiveDanmakuItems(
    items: List<DanmakuItem>,
    maxItems: Int = TV_LIVE_DANMAKU_MAX_ITEMS,
): List<DanmakuItem> = when {
    maxItems <= 0 -> emptyList()
    items.size <= maxItems -> items
    else -> items.takeLast(maxItems)
}

/**
 * Reads the reactive live chat stream from [pb] and caps it to [maxItems] messages while honoring
 * [PlaybackController.danmaku] block rules.
 */
internal fun resolveTvLiveDanmakuItems(
    pb: PlaybackController,
    maxItems: Int = TV_LIVE_DANMAKU_MAX_ITEMS,
): List<DanmakuItem> {
    val latest = pb.liveChatItems
    if (latest.isEmpty()) return emptyList()
    val history = pb.danmaku.loaded()
    val source = if (history.isNotEmpty()) {
        history.filterNot { pb.danmaku.isBlocked(it.text) }
    } else {
        latest
    }
    return boundTvLiveDanmakuItems(source.ifEmpty { latest }, maxItems)
}

internal fun tvLiveNicknameColor(accent: Color): Color = lerp(accent, Color.White, 0.35f)

/** Persisted Android TV live danmaku sidebar preferences (#1339). */
internal class TvLiveDanmakuSidebarPrefs(private val prefs: SharedPreferences) {
    var sidebarOpen by mutableStateOf(prefs.getBoolean(KEY_SIDEBAR_OPEN, false))
        private set
    var floatingOverlayWithSidebar by mutableStateOf(prefs.getBoolean(KEY_FLOATING_WITH_SIDEBAR, false))
        private set

    fun updateSidebarOpen(open: Boolean) {
        if (sidebarOpen == open) return
        sidebarOpen = open
        prefs.edit().putBoolean(KEY_SIDEBAR_OPEN, open).apply()
    }

    fun toggleSidebar(): Boolean {
        val next = !sidebarOpen
        updateSidebarOpen(next)
        return next
    }

    fun toggleFloatingOverlayWithSidebar(): Boolean {
        val next = !floatingOverlayWithSidebar
        floatingOverlayWithSidebar = next
        prefs.edit().putBoolean(KEY_FLOATING_WITH_SIDEBAR, next).apply()
        return next
    }

    companion object {
        private const val KEY_SIDEBAR_OPEN = "sidebar_open"
        private const val KEY_FLOATING_WITH_SIDEBAR = "floating_with_sidebar"

        fun from(context: Context): TvLiveDanmakuSidebarPrefs =
            TvLiveDanmakuSidebarPrefs(
                context.applicationContext.getSharedPreferences(TV_LIVE_DANMAKU_SIDEBAR_PREFS, Context.MODE_PRIVATE),
            )
    }
}

@Composable
internal fun rememberTvLiveDanmakuSidebarPrefs(context: Context): TvLiveDanmakuSidebarPrefs =
    remember(context.applicationContext) { TvLiveDanmakuSidebarPrefs.from(context) }

/**
 * 10-foot Android TV live danmaku/chat sidebar (#1339). Sits on the right side of the split layout
 * without stealing D-pad playback focus, auto-scrolling to incoming live messages.
 */
@Composable
internal fun TvLiveDanmakuSidebar(
    items: List<DanmakuItem>,
    danmakuEnabled: Boolean,
    modifier: Modifier = Modifier,
) {
    val accent = LocalAccent.current
    val nicknameColor = remember(accent) { tvLiveNicknameColor(accent) }
    val listState = rememberLazyListState()

    LaunchedEffect(items.size, items.lastOrNull()) {
        if (items.isEmpty()) return@LaunchedEffect
        val total = listState.layoutInfo.totalItemsCount
        val lastVisible = listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1
        if (total == 0 || lastVisible < 0 || lastVisible >= total - 3) {
            listState.scrollToItem(items.lastIndex)
        }
    }

    Row(
        modifier
            .fillMaxHeight()
            .background(SidebarBackground)
            .focusProperties { canFocus = false }
            .testTag(TV_LIVE_SIDEBAR_TAG),
    ) {
        Box(Modifier.width(1.dp).fillMaxHeight().background(SidebarBorder))
        Column(
            Modifier
                .fillMaxSize()
                .padding(start = 14.dp, end = 20.dp, top = TvDims.overscanV, bottom = TvDims.overscanV),
        ) {
            Row(
                Modifier.fillMaxWidth().padding(bottom = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Box(
                    Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(if (danmakuEnabled) TvColors.danger else TvColors.textFaint),
                )
                Text(
                    "实时弹幕",
                    style = MaterialTheme.typography.titleMedium,
                    color = Color.White,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                val statusText = when {
                    !danmakuEnabled -> "已关闭"
                    items.isEmpty() -> "连接中"
                    else -> "${items.size} 条"
                }
                Text(
                    statusText,
                    style = MaterialTheme.typography.labelMedium,
                    color = TvColors.textDim,
                    maxLines = 1,
                )
            }
            Box(Modifier.fillMaxWidth().height(1.dp).background(SidebarHeaderDivider))
            if (items.isEmpty()) {
                Box(
                    Modifier.fillMaxSize().testTag(TV_LIVE_SIDEBAR_EMPTY_TAG),
                    contentAlignment = Alignment.Center,
                ) {
                    Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                        modifier = Modifier.padding(horizontal = 12.dp),
                    ) {
                        Text(
                            if (danmakuEnabled) "等待直播弹幕…" else "弹幕已关闭",
                            style = MaterialTheme.typography.bodyLarge,
                            color = TvColors.textDim,
                            textAlign = TextAlign.Center,
                        )
                        Text(
                            if (danmakuEnabled) "直播间聊天将在此实时滚动" else "在菜单中开启弹幕后查看实时聊天",
                            style = MaterialTheme.typography.bodySmall,
                            color = TvColors.textFaint,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxSize().testTag(TV_LIVE_SIDEBAR_LIST_TAG),
                    state = listState,
                    contentPadding = PaddingValues(top = 10.dp, bottom = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    itemsIndexed(items) { _, item ->
                        TvLiveDanmakuRow(item, nicknameColor, accent)
                    }
                }
            }
        }
    }
}

@Composable
private fun TvLiveDanmakuRow(
    item: DanmakuItem,
    nicknameColor: Color,
    accent: Color,
) {
    val line = remember(item.user, item.text, nicknameColor) {
        buildAnnotatedString {
            if (item.user.isNotBlank()) {
                withStyle(SpanStyle(color = nicknameColor, fontWeight = FontWeight.SemiBold)) {
                    append(item.user)
                    append("：")
                }
            }
            withStyle(SpanStyle(color = SidebarMessageInk)) {
                append(item.text)
            }
        }
    }
    Row(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(SidebarRowSurface)
            .padding(horizontal = 10.dp, vertical = 7.dp),
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (item.badge.isNotBlank()) {
            Text(
                item.badge,
                style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.SemiBold),
                color = Color.White,
                maxLines = 1,
                modifier = Modifier
                    .padding(top = 2.dp)
                    .clip(RoundedCornerShape(4.dp))
                    .background(accent.copy(alpha = 0.85f))
                    .padding(horizontal = 5.dp, vertical = 1.dp),
            )
        }
        Text(
            line,
            style = MaterialTheme.typography.bodyMedium.copy(lineHeight = 21.sp),
            color = SidebarMessageInk,
            modifier = Modifier.weight(1f),
        )
    }
}
