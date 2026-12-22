package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.LocalImageLoader
import dev.margbug.mydouyin.tv.ui.LocalTouchLayout
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.TouchLayout
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics
import dev.margbug.mydouyin.tv.ui.valueOrNull
import java.util.Locale
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull

internal val ZhihuBlue = Color(0xFF1772F6)
internal val ZhihuRankGold1 = Color(0xFFFF4D4F)
internal val ZhihuRankGold2 = Color(0xFFFF7A00)
internal val ZhihuRankGold3 = Color(0xFFFAAD14)

internal fun zhihuMutedInk(dark: Boolean): Color =
    if (dark) Color(0x7AFFFFFF) else Color(0xFF8590A6)

internal fun zhihuExcerptInk(dark: Boolean): Color =
    if (dark) Color(0xD6FFFFFF) else Color(0xDB191B1F)

internal fun zhihuSeparatorBand(dark: Boolean): Color =
    if (dark) Color(0x0DFFFFFF) else Color(0xFFF6F7F9)

internal fun zhihuFollowFill(dark: Boolean): Color =
    if (dark) Color(0x331772F6) else Color(0xFFEBF5FF)

internal fun zhihuChipFill(dark: Boolean): Color =
    if (dark) Color(0x14FFFFFF) else Color(0xFFF6F7F9)

internal const val ZHIHU_FEED_LIST_TAG = "zhihuFeedList"

/** Presentation model for a single Zhihu-style Q&A / article feed card (parity with iOS `ZhihuFeedCardModel`). */
internal data class ZhihuFeedCardModel(
    val hotRank: Int?,
    val momentText: String,
    val title: String,
    val authorName: String,
    val authorHeadline: String,
    val excerpt: String,
    val hasMedia: Boolean,
    val isVideo: Boolean,
    val isQuestion: Boolean,
    val isPortraitMedia: Boolean,
    val upvoteText: String,
    val collectText: String,
    val commentText: String,
    val questionMetaText: String,
) {
    val showQuestionSummary: Boolean
        get() = isQuestion && upvoteText.isEmpty() && questionMetaText.isNotEmpty()

    companion object {
        fun from(card: MediaCard, hotRank: Int? = null): ZhihuFeedCardModel {
            val contentKind = card.extraText("contentKind").lowercase(Locale.ROOT)
            val isVideo = contentKind == "video"
            val isQuestion = contentKind == "question"

            val momentText = card.extraText("moment").trim()
            val title = card.title.trim()
            val authorName = card.author.trim()
            val rawHeadline = card.extraText("authorHeadline").trim()
            val authorHeadline = if (rawHeadline == authorName) "" else rawHeadline

            val rawExcerpt = card.extraText("excerpt").trim()
            val excerpt = if (rawExcerpt.isNotEmpty()) {
                rawExcerpt
            } else {
                val sub = card.subtitle.trim()
                if (sub != card.badge.trim() && sub != authorName && sub != momentText) sub else ""
            }

            val hasMedia = card.cover.isNotBlank()
            val aspectVal = card.extra["posterAspect"]?.let {
                runCatching { it.jsonPrimitive.doubleOrNull }.getOrNull()
            } ?: 0.0
            val isPortraitMedia = !isVideo &&
                ((aspectVal > 0.0 && aspectVal < 0.92) || contentKind == "gallery" || contentKind == "answer")

            val upvotes = (card.extraCount("upvoteCount", "likeCount", "likes") ?: 0L).coerceAtLeast(0L)
            val collects = (card.extraCount("collectCount", "collects") ?: 0L).coerceAtLeast(0L)
            val comments = (card.extraCount("commentCount", "comments") ?: 0L).coerceAtLeast(0L)

            val upvoteText = if (upvotes > 0L) formatCount(upvotes) else ""
            val collectText = if (collects > 0L) formatCount(collects) else "收藏"
            val commentText = if (comments > 0L) formatCount(comments) else "评论"

            val questionMetaText = if (isQuestion) {
                val ansCount = (card.extraCount("answerCount") ?: 0L).coerceAtLeast(0L)
                when {
                    card.badge.isNotBlank() -> card.badge.trim()
                    ansCount > 0L -> "${formatCount(ansCount)} 回答"
                    else -> card.subtitle.trim()
                }
            } else {
                ""
            }

            return ZhihuFeedCardModel(
                hotRank = hotRank,
                momentText = momentText,
                title = title,
                authorName = authorName,
                authorHeadline = authorHeadline,
                excerpt = excerpt,
                hasMedia = hasMedia,
                isVideo = isVideo,
                isQuestion = isQuestion,
                isPortraitMedia = isPortraitMedia,
                upvoteText = upvoteText,
                collectText = collectText,
                commentText = commentText,
                questionMetaText = questionMetaText,
            )
        }

        fun formatCount(value: Long): String {
            if (value <= 0L) return ""
            if (value >= 10_000L) {
                val wan = value.toDouble() / 10_000.0
                return String.format(Locale.US, "%.1f万", wan).replace(".0万", "万")
            }
            return value.toString()
        }
    }
}

/**
 * Official Zhihu mobile vertical feed screen for Android phones and tablets:
 * channel tabs live in the phone shell header / tablet strip, cards flow in a clean single-column
 * vertical feed with hot-list rank badges on `热榜`, pull-to-refresh, and infinite scroll.
 */
@Composable
internal fun PhoneZhihuScreen(vm: AppViewModel) {
    val tablet = LocalTouchLayout.current == TouchLayout.Tablet
    val channels = vm.channels
    val tab = vm.currentChannel()
    DisposableEffect(Unit) {
        vm.immersiveBrowseChrome = false
        onDispose { }
    }
    Column(Modifier.fillMaxSize()) {
        if (tablet) TabletChannelStrip(vm)
        val body: @Composable () -> Unit = {
            when {
                channels is Load.Failed -> ErrorPane(vm, channels.error) { vm.selectMode(vm.mode) }
                channels is Load.Loading -> StatusMessage("加载中…")
                tab == null -> StatusMessage(if (channels.valueOrNull.isNullOrEmpty()) "这个模式还没有频道" else "选择一个频道")
                else -> ZhihuChannelFeed(vm, tab)
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth().channelSwipe(vm, enabled = true)) {
            if (tablet) {
                PhonePullToRefreshBox(
                    refreshing = tab != null && vm.feeds[vm.feedKey(vm.mode, tab.id)]?.load is Load.Loading,
                    onRefresh = vm::refreshCurrentBrowseList,
                    modifier = Modifier.fillMaxSize(),
                ) { body() }
            } else {
                body()
            }
        }
    }
}

@Composable
private fun ZhihuChannelFeed(vm: AppViewModel, tab: ChannelTab) {
    val mode = vm.mode
    val key = vm.feedKey(mode, tab.id)
    val state = vm.feeds[key]
    LaunchedEffect(key, state == null) { if (state == null) vm.reloadFeed() }
    var menu by remember { mutableStateOf<CardMenuTarget?>(null) }
    val listState = rememberLazyListState()
    var handledRefreshGeneration by remember(key) { mutableIntStateOf(vm.browseRefreshGeneration) }
    LaunchedEffect(vm.browseRefreshGeneration, key) {
        val generation = vm.browseRefreshGeneration
        if (generation > handledRefreshGeneration) {
            handledRefreshGeneration = generation
            listState.scrollToItem(0)
        }
    }

    val load = state?.load
    when (load) {
        null, Load.Loading -> return StatusMessage("加载中…")
        is Load.Failed -> return ErrorPane(vm, load.error) { vm.reloadFeed() }
        is Load.Ready -> Unit
    }

    val page = load.value
    val directItems = vm.shownCards(key, page.items)
    val feedItems = if (directItems.isNotEmpty()) directItems else page.shelves.flatMap { vm.shownCards(key, it.items) }
    val showRanks = tab.id == "hot"
    val tokens = MyDouyinColors.current

    if (page.hasMore) {
        if (feedItems.size < 6) LaunchedEffect(key, page.nextCursor) { vm.loadMore(mode, tab.id) }
        LoadMoreNearEnd(listState, key, page.nextCursor) { vm.loadMore(mode, tab.id) }
    }

    val open: (MediaCard) -> Unit = { vm.openCard(it, feedItems, key) }
    val longPress: (MediaCard) -> Unit = { menu = CardMenuTarget(it, feedItems, key) }

    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            state = listState,
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 720.dp)
                .testTag(ZHIHU_FEED_LIST_TAG),
            contentPadding = PaddingValues(bottom = phoneListBottomPadding()),
        ) {
            if (feedItems.isEmpty()) {
                item(key = "zhihu-empty") {
                    val signedIn = vm.isSignedIn(mode)
                    if (!signedIn && tab.id != "hot" && tab.id != "recommend") {
                        StatusMessage(
                            "登录知乎账号后即可浏览「${tab.title}」内容",
                            actionLabel = "登录知乎",
                            onAction = { vm.startLogin(mode) },
                        )
                    } else {
                        StatusMessage("暂无内容，下拉刷新试试")
                    }
                }
            } else {
                itemsIndexed(
                    feedItems,
                    key = { i, c -> "${c.source.id}:${c.id}:$i" },
                ) { index, card ->
                    ZhihuFeedCard(
                        vm = vm,
                        card = card,
                        hotRank = if (showRanks) index + 1 else null,
                        onClick = { open(card) },
                        onLongClick = { longPress(card) },
                        onAuthorClick = if (card.canOpenZhihuAuthor()) {
                            { vm.openCreator(card) }
                        } else {
                            null
                        },
                    )
                }
                if (page.hasMore || state.loadingMore) {
                    item(key = "zhihu-more") {
                        PhoneText(
                            text = "正在加载更多…",
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 14.dp),
                            style = PhoneTypography.meta,
                            color = tokens.textTertiary,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
            }
        }
    }

    menu?.let { PhoneCardActionSheet(vm, it) { menu = null } }
}

private fun MediaCard.canOpenZhihuAuthor(): Boolean =
    creatorAuthorId.isNotBlank() || extraText("authorToken").isNotBlank()

/**
 * Single Zhihu feed row used in Discover (推荐 / 热榜 / 关注 / 专栏 / 圈子 / 视频), Search, and Library.
 */
@Composable
internal fun ZhihuFeedCard(
    vm: AppViewModel,
    card: MediaCard,
    modifier: Modifier = Modifier,
    hotRank: Int? = null,
    onClick: () -> Unit,
    onLongClick: (() -> Unit)? = null,
    onAuthorClick: (() -> Unit)? = null,
) {
    val tokens = MyDouyinColors.current
    val dark = tokens.isDark
    val mutedInk = zhihuMutedInk(dark)
    val excerptInk = zhihuExcerptInk(dark)
    val bandColor = zhihuSeparatorBand(dark)
    val haptics = rememberPhoneHaptics()
    val model = remember(card, hotRank) { ZhihuFeedCardModel.from(card, hotRank) }
    val coverUrl = LocalCoverUrl.current(card)
    val avatarUrl = remember(card.authorAvatarUrl, card.source, vm.client) {
        card.authorAvatarUrl.takeIf { it.isNotBlank() }?.let { vm.imageUrl(it, card.source) }.orEmpty()
    }
    val clickMod = if (onLongClick != null) {
        Modifier.combinedClickable(
            role = Role.Button,
            onClick = onClick,
            onLongClick = { haptics.longPress(); onLongClick() },
        )
    } else {
        Modifier.clickable(role = Role.Button, onClick = onClick)
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(tokens.surface)
            .then(clickMod),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 16.dp, end = 16.dp, top = 14.dp, bottom = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (model.momentText.isNotEmpty()) {
                PhoneText(
                    text = model.momentText,
                    style = PhoneTypography.meta.copy(fontSize = 12.5.sp),
                    color = mutedInk,
                    maxLines = 1,
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (model.hotRank != null) {
                    val rankColor = when (model.hotRank) {
                        1 -> ZhihuRankGold1
                        2 -> ZhihuRankGold2
                        3 -> ZhihuRankGold3
                        else -> mutedInk
                    }
                    PhoneText(
                        text = model.hotRank.toString(),
                        modifier = Modifier
                            .widthIn(min = 20.dp)
                            .padding(top = 1.dp)
                            .semantics { contentDescription = "热榜第 ${model.hotRank} 名" },
                        style = PhoneTypography.tabularMeta(size = 16.sp, weight = FontWeight.Bold),
                        color = rankColor,
                        maxLines = 1,
                        textAlign = TextAlign.Center,
                    )
                }
                PhoneText(
                    text = model.title,
                    modifier = Modifier.weight(1f),
                    style = PhoneTypography.body.copy(
                        fontSize = 17.sp,
                        lineHeight = 24.sp,
                        fontWeight = FontWeight.Bold,
                    ),
                    color = tokens.textPrimary,
                    maxLines = 2,
                )
            }

            if (model.authorName.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .then(
                            if (onAuthorClick != null) {
                                Modifier.clickable(role = Role.Button, onClick = onAuthorClick)
                            } else {
                                Modifier
                            },
                        )
                        .padding(vertical = 1.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    AvatarBadgeView(
                        name = model.authorName,
                        url = avatarUrl,
                        size = 20.dp,
                    )
                    PhoneText(
                        text = model.authorName,
                        style = PhoneTypography.caption.copy(fontSize = 13.5.sp, fontWeight = FontWeight.Medium),
                        color = tokens.textSecondary,
                        maxLines = 1,
                    )
                    if (model.authorHeadline.isNotEmpty()) {
                        PhoneText(
                            text = model.authorHeadline,
                            modifier = Modifier.weight(1f, fill = false),
                            style = PhoneTypography.meta.copy(fontSize = 12.5.sp),
                            color = mutedInk,
                            maxLines = 1,
                        )
                    }
                }
            }

            if (model.excerpt.isNotEmpty()) {
                PhoneText(
                    text = model.excerpt,
                    style = PhoneTypography.body.copy(fontSize = 15.sp, lineHeight = 22.sp),
                    color = excerptInk,
                    maxLines = 2,
                )
            }

            if (model.hasMedia && coverUrl.isNotBlank()) {
                ZhihuFeedMediaThumbnail(
                    url = coverUrl,
                    isVideo = model.isVideo,
                    isPortrait = model.isPortraitMedia,
                )
            }

            Spacer(Modifier.height(2.dp))

            if (model.showQuestionSummary) {
                PhoneText(
                    text = model.questionMetaText,
                    style = PhoneTypography.tabularMeta(size = 13.sp, weight = FontWeight.Normal),
                    color = mutedInk,
                    maxLines = 1,
                )
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(24.dp),
                ) {
                    ZhihuFeedStatItem(
                        icon = PhoneIcons.ArrowUpTriangle,
                        text = model.upvoteText.ifEmpty { "赞同" },
                        color = mutedInk,
                    )
                    ZhihuFeedStatItem(
                        icon = PhoneIcons.Star,
                        text = model.collectText,
                        color = mutedInk,
                    )
                    ZhihuFeedStatItem(
                        icon = PhoneIcons.Comment,
                        text = model.commentText,
                        color = mutedInk,
                    )
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(6.dp)
                .background(bandColor),
        )
    }
}

@Composable
private fun ZhihuFeedMediaThumbnail(
    url: String,
    isVideo: Boolean,
    isPortrait: Boolean,
) {
    val tokens = MyDouyinColors.current
    val loader = LocalImageLoader.current
    val boxMod = when {
        isVideo -> Modifier.fillMaxWidth().height(192.dp)
        isPortrait -> Modifier.width(160.dp).height(196.dp)
        else -> Modifier.width(216.dp).height(132.dp)
    }
    Box(
        modifier = boxMod
            .clip(RoundedCornerShape(8.dp))
            .background(tokens.surfaceElevated),
        contentAlignment = Alignment.Center,
    ) {
        if (loader != null) {
            AsyncImage(
                model = url,
                imageLoader = loader,
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        }
        if (isVideo) {
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .clip(CircleShape)
                    .background(Color(0x99000000)),
                contentAlignment = Alignment.Center,
            ) {
                PhoneIcon(
                    icon = PhoneIcons.Play,
                    contentDescription = "播放视频",
                    modifier = Modifier.size(16.dp),
                    tint = Color.White,
                )
            }
        }
    }
}

@Composable
private fun ZhihuFeedStatItem(
    icon: ImageVector,
    text: String,
    color: Color,
) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        PhoneIcon(
            icon = icon,
            contentDescription = null,
            modifier = Modifier.size(14.dp),
            tint = color,
        )
        PhoneText(
            text = text,
            style = PhoneTypography.tabularMeta(size = 13.sp, weight = FontWeight.Normal),
            color = color,
            maxLines = 1,
        )
    }
}
