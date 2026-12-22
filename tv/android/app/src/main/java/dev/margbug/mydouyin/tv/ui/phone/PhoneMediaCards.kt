package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.DiskEntry
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SourceEntry
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CompactTouchWidth
import dev.margbug.mydouyin.tv.ui.DynamicTextCardSurface
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.designsystem.ArtworkBadge
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MediaArtworkView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.YouTubeProgressRed
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics
import dev.margbug.mydouyin.tv.ui.formatCountCN
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.tabletColumns
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull

/** How a card renders in the phone editorial layouts (iOS `MediaCardCells`); each mode has one. */
internal enum class PhoneCardStyle(val phoneColumns: Int, val minTabletWidth: Dp, val gutter: Dp) {
    SHORT_VIDEO(2, 168.dp, 10.dp),
    DRAMA_POSTER(3, 92.dp, 10.dp),
    HONGGUO_ROW(1, 320.dp, 10.dp),
    LANDSCAPE(2, 220.dp, 8.dp),
    LIVE_ROOM(2, 220.dp, 10.dp),
    BOOK_ROW(1, 340.dp, 10.dp),
    AUDIO_ROW(1, 340.dp, 10.dp),
    ZHIHU_FEED(1, 560.dp, 0.dp),
}

/** The card style a mode's grid uses; a live card always shows as a live room. */
internal fun phoneCardStyleFor(mode: Mode, hongguoList: Boolean, sample: MediaCard? = null): PhoneCardStyle = when {
    sample?.isLive == true || mode == Mode.LIVE -> PhoneCardStyle.LIVE_ROOM
    dev.margbug.mydouyin.tv.ui.isFeedLayoutMode(mode) -> PhoneCardStyle.ZHIHU_FEED
    mode == Mode.HONGGUO -> if (hongguoList) PhoneCardStyle.HONGGUO_ROW else PhoneCardStyle.DRAMA_POSTER
    mode == Mode.RENREN || mode == Mode.TVBOX || mode == Mode.DONGPIAN -> PhoneCardStyle.DRAMA_POSTER
    mode == Mode.BILI || mode == Mode.YOUTUBE -> PhoneCardStyle.LANDSCAPE
    mode == Mode.DOUYIN || mode == Mode.TIKTOK -> PhoneCardStyle.SHORT_VIDEO
    mode == Mode.FANQIE -> PhoneCardStyle.BOOK_ROW
    mode == Mode.XIMALAYA -> PhoneCardStyle.AUDIO_ROW
    sample?.aspect == Aspect.VERTICAL -> PhoneCardStyle.SHORT_VIDEO
    sample?.aspect == Aspect.POSTER || sample?.aspect == Aspect.PORTRAIT -> PhoneCardStyle.DRAMA_POSTER
    else -> PhoneCardStyle.LANDSCAPE
}

/** A horizontal rail shows tiles: row styles become posters there. */
internal fun PhoneCardStyle.inRail(): PhoneCardStyle = when (this) {
    PhoneCardStyle.HONGGUO_ROW, PhoneCardStyle.BOOK_ROW, PhoneCardStyle.AUDIO_ROW -> PhoneCardStyle.DRAMA_POSTER
    PhoneCardStyle.ZHIHU_FEED -> PhoneCardStyle.LANDSCAPE
    else -> this
}

internal val PhoneCardStyle.railWidth: Dp
    get() = when (this) {
        PhoneCardStyle.DRAMA_POSTER, PhoneCardStyle.HONGGUO_ROW, PhoneCardStyle.BOOK_ROW, PhoneCardStyle.AUDIO_ROW -> 108.dp
        PhoneCardStyle.SHORT_VIDEO -> 132.dp
        PhoneCardStyle.LANDSCAPE, PhoneCardStyle.LIVE_ROOM, PhoneCardStyle.ZHIHU_FEED -> 196.dp
    }

internal val PhoneCardStyle.isRow: Boolean
    get() = this == PhoneCardStyle.HONGGUO_ROW || this == PhoneCardStyle.BOOK_ROW ||
        this == PhoneCardStyle.AUDIO_ROW || this == PhoneCardStyle.ZHIHU_FEED

/** Fixed phone columns below 600dp (portrait phones); wider windows fit as many as the style's minimum width allows. */
internal fun phoneGridColumns(style: PhoneCardStyle, width: Dp): Int =
    if (width < CompactTouchWidth) style.phoneColumns
    else maxOf(style.phoneColumns, tabletColumns(width, style.minTabletWidth, style.gutter))

/**
 * The shape of Douyin 推荐's grid cards (#990, the desktop's #964): upright 3:4 as before, or wide
 * 16:9 / 4:3 with the cover cropped from the middle. Wider cards need a wider minimum on tablets.
 */
internal enum class DouyinGridAspect(val key: String, val label: String, val ratio: Float, val minTabletWidth: Dp) {
    PORTRAIT("3:4", "竖屏 3:4", 3f / 4f, PhoneCardStyle.SHORT_VIDEO.minTabletWidth),
    WIDE("16:9", "横屏 16:9", 16f / 9f, PhoneCardStyle.LANDSCAPE.minTabletWidth),
    STANDARD("4:3", "横屏 4:3", 4f / 3f, 200.dp),
    ;

    val next: DouyinGridAspect get() = entries[(ordinal + 1) % entries.size]

    companion object {
        fun of(key: String?): DouyinGridAspect = entries.firstOrNull { it.key == key } ?: PORTRAIT
    }
}

/** Douyin 推荐's grid: two columns on a phone so title, author and likes stay legible (#936); tablets fit by [aspect]. */
internal fun douyinGridColumns(aspect: DouyinGridAspect, width: Dp): Int =
    if (width < CompactTouchWidth) 2
    else maxOf(2, tabletColumns(width, aspect.minTabletWidth, PhoneCardStyle.SHORT_VIDEO.gutter))

internal const val SHORT_CARD_COVER_TAG = "shortCardCover"

internal fun MediaCard.extraText(key: String): String =
    extra[key]?.let { runCatching { it.jsonPrimitive.contentOrNull }.getOrNull() }.orEmpty()

internal fun MediaCard.extraCount(vararg keys: String): Long? =
    keys.firstNotNullOfOrNull { key -> extra[key]?.let { runCatching { it.jsonPrimitive.longOrNull }.getOrNull() } }

private fun cardCompactCount(n: Long): String = formatCountCN(n.coerceAtMost(Int.MAX_VALUE.toLong()).toInt())

/** 漫剧 vs 真人剧: Hongguo marks the kind in `contentTypeLabel`. */
internal fun MediaCard.isComicDrama(): Boolean = extraText("contentTypeLabel").contains("漫") || badge.contains("漫剧")

private val HongguoLiveCoral = Color(0xFFFF5A4E)
private val HongguoComicIndigo = Color(0xFF6366F1)
private val LiveGreen = Color(0xFF22C55E)

private fun Modifier.cardClicks(onClick: () -> Unit, onLongClick: (() -> Unit)?, longPress: () -> Unit): Modifier =
    if (onLongClick == null) clickable(role = Role.Button, onClick = onClick)
    else combinedClickable(role = Role.Button, onClick = onClick, onLongClick = { longPress(); onLongClick() })

/**
 * One card in the style its mode uses; every phone screen (Browse, Search, Library) renders cards
 * through here. [list] is the row or grid the card plays in, for audio's inline play button.
 */
@Composable
internal fun PhoneEditorialCard(
    vm: AppViewModel,
    style: PhoneCardStyle,
    card: MediaCard,
    onClick: () -> Unit,
    onLongClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    shortCoverRatio: Float = DouyinGridAspect.PORTRAIT.ratio,
    list: List<MediaCard> = listOf(card),
) {
    val haptics = rememberPhoneHaptics()
    val clicks = Modifier.cardClicks(onClick, onLongClick, haptics::longPress)
    val cover = LocalCoverUrl.current(card)
    val avatar = card.authorAvatarUrl.takeIf { it.isNotBlank() }?.let { vm.imageUrl(it, card.source) }.orEmpty()
    when (style) {
        PhoneCardStyle.SHORT_VIDEO -> ShortVideoCard(card, cover, avatar, modifier.then(clicks), shortCoverRatio)
        PhoneCardStyle.DRAMA_POSTER -> DramaPosterCard(card, cover, modifier.then(clicks))
        PhoneCardStyle.HONGGUO_ROW -> HongguoCompactRow(card, cover, modifier.then(clicks))
        PhoneCardStyle.LANDSCAPE -> LandscapeVideoCard(vm, card, cover, avatar, modifier.then(clicks))
        PhoneCardStyle.LIVE_ROOM -> LiveRoomCard(card, cover, avatar, modifier.then(clicks))
        PhoneCardStyle.BOOK_ROW -> BookListRow(card, cover, modifier.then(clicks))
        PhoneCardStyle.AUDIO_ROW -> {
            val session = vm.playback.session
            val active = session != null && session.source == card.source && session.id == card.id
            AudioRow(
                card = card,
                cover = cover,
                active = active,
                playing = active && vm.playback.isPlaying,
                onPlayPause = { if (active) vm.playback.togglePlayPause() else vm.openCard(card, list) },
                modifier = modifier.then(clicks),
            )
        }
        PhoneCardStyle.ZHIHU_FEED -> ZhihuFeedCard(
            vm = vm,
            card = card,
            modifier = modifier,
            onClick = onClick,
            onLongClick = onLongClick,
        )
    }
}

/** [items] in [style] as lazy rows of [columns] cards, one LazyColumn item per row. */
internal fun LazyListScope.phoneCardRows(
    vm: AppViewModel,
    keyPrefix: String,
    style: PhoneCardStyle,
    items: List<MediaCard>,
    columns: Int,
    onClick: (MediaCard) -> Unit,
    shortCoverRatio: Float = DouyinGridAspect.PORTRAIT.ratio,
    onLongClick: ((MediaCard) -> Unit)?,
) {
    val rows = items.chunked(columns.coerceAtLeast(1))
    val horizontalPad = if (style == PhoneCardStyle.ZHIHU_FEED && columns <= 1) 0.dp else 16.dp
    itemsIndexed(rows, key = { i, row -> "$keyPrefix:$i:${row.first().source.id}:${row.first().id}" }) { _, row ->
        Row(Modifier.fillMaxWidth().padding(horizontal = horizontalPad), horizontalArrangement = Arrangement.spacedBy(style.gutter)) {
            row.forEach { card ->
                PhoneEditorialCard(
                    vm, style, card,
                    onClick = { onClick(card) },
                    onLongClick = onLongClick?.let { { it(card) } },
                    modifier = Modifier.weight(1f),
                    list = items,
                    shortCoverRatio = shortCoverRatio,
                )
            }
            repeat(columns - row.size) { Spacer(Modifier.weight(1f)) }
        }
    }
}

@Composable
private fun MetaText(text: String, modifier: Modifier = Modifier, color: Color = MyDouyinColors.current.textSecondary) {
    PhoneText(text, modifier, style = PhoneTypography.meta, color = color, maxLines = 1)
}

@Composable
private fun TitleText(text: String, lines: Int, modifier: Modifier = Modifier) {
    PhoneText(text, modifier, style = PhoneTypography.cardTitleCompact, maxLines = lines)
}

/** Douyin / TikTok non-swipe: 3:4 cover (or [coverRatio]) with duration, two-line title, avatar, author and likes. */
@Composable
internal fun ShortVideoCard(
    card: MediaCard,
    cover: String,
    avatar: String,
    modifier: Modifier = Modifier,
    coverRatio: Float = DouyinGridAspect.PORTRAIT.ratio,
) {
    val tokens = MyDouyinColors.current
    Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        MediaArtworkView(
            url = cover,
            seed = "${card.source.id}/${card.id}",
            title = card.title,
            modifier = Modifier.fillMaxWidth().aspectRatio(coverRatio).testTag(SHORT_CARD_COVER_TAG),
            topStart = card.badge.takeIf { it.isNotEmpty() }?.let { { ArtworkBadge(it) } },
            bottomEnd = card.durationSec.takeIf { it > 0 }?.let { { ArtworkBadge(formatTime(it.toLong())) } },
        )
        TitleText(card.title.ifBlank { card.subtitle }, lines = 2)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
            AvatarBadgeView(card.author.ifBlank { card.title }, url = avatar, size = 16.dp)
            MetaText(card.author, Modifier.weight(1f))
            val likes = card.extraCount("likeCount", "likes")
            if (likes != null && likes > 0) {
                PhoneIcon(PhoneIcons.Heart, null, Modifier.size(12.dp), tint = tokens.textTertiary)
                MetaText(cardCompactCount(likes), color = tokens.textTertiary)
            }
        }
    }
}

private fun MediaCard.hongguoMetrics(star: String): List<String> {
    val value = score.trim().removeSuffix("分").trim()
    val heat = score.takeIf { it.isNotBlank() && value.toDoubleOrNull() == null }
    val rating = extraText("rating").ifBlank { value }
        .takeIf { it.toDoubleOrNull()?.let { n -> n > 0 && n <= 10 } == true }
    return listOfNotNull(heat, rating?.let { "$star$it 分" })
}

@Composable
private fun PosterMetrics(card: MediaCard) {
    Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(2.dp)) {
        if (card.source == Mode.HONGGUO) {
            card.hongguoMetrics("★ ").forEach { ArtworkBadge(it, fill = Color(0xD9201A0E)) }
        } else if (card.score.isNotEmpty()) {
            ArtworkBadge("★ ${card.score}", fill = Color(0xD9201A0E))
        }
    }
}

/** Hongguo / Renren / MyTV / Dongpian poster: score or episode badge, title, category · year. */
@Composable
internal fun DramaPosterCard(card: MediaCard, cover: String, modifier: Modifier = Modifier) {
    val tokens = MyDouyinColors.current
    val ratio = if (card.source == Mode.HONGGUO) 3f / 4f else 2f / 3f
    Column(modifier, verticalArrangement = Arrangement.spacedBy(5.dp)) {
        MediaArtworkView(
            url = cover,
            seed = "${card.source.id}/${card.id}",
            title = card.title,
            modifier = Modifier.fillMaxWidth().aspectRatio(ratio),
            topEnd = { PosterMetrics(card) },
            bottomEnd = episodeBadge(card)?.let { { ArtworkBadge(it) } },
        )
        TitleText(card.title, lines = 1)
        val meta = listOf(card.extraText("contentTypeLabel").ifEmpty { card.badge.takeIf { card.score.isNotEmpty() }.orEmpty() }, card.subtitle)
            .filter { it.isNotBlank() }
            .joinToString(" · ")
        if (meta.isNotEmpty()) MetaText(meta, color = tokens.textTertiary)
    }
}

private fun episodeBadge(card: MediaCard): String? = when {
    card.totalEpisodes > 0 && card.episode > 0 -> "${card.episode}/${card.totalEpisodes}集"
    card.totalEpisodes > 0 -> "全${card.totalEpisodes}集"
    card.badge.isNotEmpty() && card.score.isEmpty() -> card.badge
    else -> null
}

/** Hongguo 列表视图: dense row with a 真人剧 coral / 漫剧 indigo pill, episode badge and chevron. */
@Composable
internal fun HongguoCompactRow(card: MediaCard, cover: String, modifier: Modifier = Modifier) {
    val tokens = MyDouyinColors.current
    val comic = card.isComicDrama()
    val kindColor = if (comic) HongguoComicIndigo else HongguoLiveCoral
    PhoneCard(modifier.fillMaxWidth(), shape = RoundedCornerShape(MyDouyinRadius.card)) {
        Row(
            Modifier.fillMaxWidth().padding(8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            MediaArtworkView(cover, "${card.source.id}/${card.id}", Modifier.size(width = 60.dp, height = 80.dp), title = card.title)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                TitleText(card.title, lines = 2)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Row(
                        Modifier.background(kindColor.copy(alpha = 0.14f), CircleShape).padding(horizontal = 7.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Box(Modifier.size(5.dp).background(kindColor, CircleShape))
                        PhoneText(if (comic) "漫剧" else "真人剧", style = PhoneTypography.badge, color = kindColor, maxLines = 1)
                    }
                    episodeBadge(card)?.let { MetaText(it) }
                }
                val metrics = card.hongguoMetrics("")
                if (metrics.isNotEmpty()) MetaText(metrics.joinToString(" · "), color = tokens.scoreGold)
                if (card.subtitle.isNotEmpty()) MetaText(card.subtitle, color = tokens.textTertiary)
            }
            PhoneIcon(PhoneIcons.ChevronRight, null, Modifier.size(16.dp), tint = tokens.textTertiary)
        }
    }
}

/** Bilibili / YouTube: dense 16:10 tile with play and danmaku counts, a fixed two-line title, badge, avatar and author. */
@Composable
internal fun LandscapeVideoCard(vm: AppViewModel, card: MediaCard, cover: String, avatar: String, modifier: Modifier = Modifier) {
    val tokens = MyDouyinColors.current
    val accent = modeAccentFor(card.source, vm.modeInfo(card.source), tokens.isDark)
    val plays = card.extraText("viewCount").ifEmpty { card.extraCount("playCount", "views")?.let(::cardCompactCount).orEmpty() }
    val danmaku = card.extraCount("danmakuCount")
    PhoneCard(modifier, shape = RoundedCornerShape(MyDouyinRadius.tile), borderColor = Color.Transparent) {
        Column {
            val progress = card.progressFraction().takeIf { it > 0f }
            val youtube = card.source == Mode.YOUTUBE
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 10f)) {
                if (card.isDynamicPostCard && cover.isBlank()) {
                    DynamicTextCardSurface(
                        card,
                        Modifier.fillMaxSize().clip(RoundedCornerShape(topStart = MyDouyinRadius.tile, topEnd = MyDouyinRadius.tile)),
                    )
                } else {
                    MediaArtworkView(
                        cover, "${card.source.id}/${card.id}", Modifier.fillMaxSize(), title = card.title,
                        shape = RoundedCornerShape(topStart = MyDouyinRadius.tile, topEnd = MyDouyinRadius.tile),
                        progress = progress.takeUnless { youtube },
                    )
                }
                Box(
                    Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(28.dp)
                        .background(Brush.verticalGradient(listOf(Color.Transparent, Color(0x99000000)))),
                )
                Row(
                    Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(horizontal = 6.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    if (plays.isNotEmpty()) {
                        PhoneIcon(PhoneIcons.Play, null, Modifier.size(10.dp), tint = Color.White)
                        PhoneText(plays, style = PhoneTypography.badge, color = Color.White, maxLines = 1)
                    }
                    if (danmaku != null && danmaku > 0) {
                        PhoneIcon(PhoneIcons.Comment, null, Modifier.size(10.dp), tint = Color.White)
                        PhoneText(cardCompactCount(danmaku), style = PhoneTypography.badge, color = Color.White, maxLines = 1)
                    }
                    Spacer(Modifier.weight(1f))
                    if (card.durationSec > 0) PhoneText(formatTime(card.durationSec.toLong()), style = PhoneTypography.badge, color = Color.White, maxLines = 1)
                }
                // YouTube's red watch bar runs along the thumbnail's bottom edge, over the scrim (#758).
                if (youtube && progress != null) {
                    Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(3.dp).background(Color.White.copy(alpha = 0.3f))) {
                        Box(Modifier.fillMaxWidth(progress).fillMaxHeight().background(YouTubeProgressRed))
                    }
                }
            }
            Column(Modifier.padding(horizontal = 7.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                Box(Modifier.fillMaxWidth().height(38.dp)) { TitleText(card.title, lines = 2) }
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    if (card.badge.isNotEmpty()) {
                        PhoneText(
                            card.badge,
                            Modifier.border(1.dp, accent.copy(alpha = 0.6f), RoundedCornerShape(3.dp)).padding(horizontal = 3.dp),
                            style = PhoneTypography.badge.copy(fontSize = 9.5.sp),
                            color = accent,
                            maxLines = 1,
                        )
                    } else if (card.author.isNotEmpty()) {
                        AvatarBadgeView(card.author, url = avatar, size = 16.dp)
                    }
                    val meta = if (card.source == Mode.YOUTUBE) {
                        listOf(card.author, card.subtitle).filter { it.isNotBlank() }.joinToString(" · ")
                    } else {
                        card.author.ifEmpty { card.subtitle }
                    }
                    MetaText(meta, Modifier.weight(1f), color = tokens.textTertiary)
                }
            }
        }
    }
}

private fun MediaCard.progressFraction(): Float =
    if (progressSec > 0 && durationSec > 0) (progressSec.toFloat() / durationSec).coerceIn(0.02f, 1f) else 0f

/** Live room: green LIVE pill, category, viewer count, one-line title, streamer avatar and name. */
@Composable
internal fun LiveRoomCard(card: MediaCard, cover: String, avatar: String, modifier: Modifier = Modifier) {
    val tokens = MyDouyinColors.current
    val viewers = card.extraText("viewCount").ifEmpty { card.extraCount("online", "viewers")?.let(::cardCompactCount).orEmpty() }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        MediaArtworkView(
            url = cover,
            seed = "${card.source.id}/${card.id}",
            title = card.title,
            modifier = Modifier.fillMaxWidth().aspectRatio(16f / 9f),
            topStart = {
                Row(
                    Modifier.background(Color(0xCC000000), CircleShape).padding(horizontal = 6.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Box(Modifier.size(6.dp).background(LiveGreen, CircleShape))
                    PhoneText("LIVE", style = PhoneTypography.badge, color = Color.White, maxLines = 1)
                }
            },
            topEnd = card.badge.takeIf { it.isNotEmpty() }?.let { { ArtworkBadge(it) } },
            bottomEnd = viewers.takeIf { it.isNotEmpty() }?.let { { ArtworkBadge("$it 人在看") } },
        )
        TitleText(card.title, lines = 1)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
            AvatarBadgeView(card.author.ifBlank { card.title }, url = avatar, size = 16.dp, live = true, ringColor = LiveGreen)
            MetaText(card.author.ifEmpty { card.subtitle }, Modifier.weight(1f))
            card.extraText("quality").takeIf { it.isNotEmpty() }?.let { MetaText(it, color = tokens.textTertiary) }
        }
    }
}

/** Fanqie book: spine cover, author, score and category pills, two-line synopsis, reading progress or 免费直读. */
@Composable
internal fun BookListRow(card: MediaCard, cover: String, modifier: Modifier = Modifier) {
    val tokens = MyDouyinColors.current
    val progress = card.progressFraction()
    Row(modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        MediaArtworkView(cover, "${card.source.id}/${card.id}", Modifier.size(width = 72.dp, height = 96.dp), title = card.title, showBookSpine = true)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            TitleText(card.title, lines = 1)
            if (card.author.isNotEmpty()) MetaText(card.author)
            Row(horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                if (card.score.isNotEmpty()) Pill("${card.score} 分", tokens.scoreGold)
                val category = card.extraText("category").ifEmpty { card.badge }
                if (category.isNotEmpty()) Pill(category, tokens.textSecondary)
            }
            if (card.subtitle.isNotEmpty()) PhoneText(card.subtitle, style = PhoneTypography.meta, color = tokens.textTertiary, maxLines = 2)
            if (progress > 0f) {
                Box(Modifier.fillMaxWidth().height(3.dp).clip(CircleShape).background(tokens.hairline)) {
                    Box(Modifier.fillMaxWidth(progress).fillMaxHeight().background(modeAccentFor(card.source, null, tokens.isDark)))
                }
            } else {
                MetaText("免费直读", color = tokens.positive)
            }
        }
    }
}

@Composable
private fun Pill(text: String, color: Color) {
    PhoneText(
        text,
        Modifier.background(color.copy(alpha = 0.13f), CircleShape).padding(horizontal = 7.dp, vertical = 1.dp),
        style = PhoneTypography.badge,
        color = color,
        maxLines = 1,
    )
}

/** Ximalaya album: square cover, anchor · episodes · plays, and a play/pause button that follows the audio playing now. */
@Composable
internal fun AudioRow(
    card: MediaCard,
    cover: String,
    active: Boolean,
    playing: Boolean,
    onPlayPause: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    val accent = modeAccentFor(card.source, null, tokens.isDark)
    val meta = listOfNotNull(
        card.author.takeIf { it.isNotEmpty() },
        card.totalEpisodes.takeIf { it > 0 }?.let { "${it}集" },
        card.extraText("viewCount").ifEmpty { card.extraCount("playCount", "plays")?.let(::cardCompactCount).orEmpty() }
            .takeIf { it.isNotEmpty() }?.let { "$it 播放" },
    ).joinToString(" · ")
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        MediaArtworkView(cover, "${card.source.id}/${card.id}", Modifier.size(64.dp), title = card.title)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            PhoneText(card.title, style = PhoneTypography.cardTitleCompact, color = if (active) accent else tokens.textPrimary, maxLines = 2)
            if (meta.isNotEmpty()) MetaText(meta, color = tokens.textTertiary)
        }
        Box(
            Modifier.size(36.dp).clip(CircleShape)
                .background(if (active) accent else tokens.surfaceElevated)
                .semantics { contentDescription = if (playing) "暂停" else "播放" }
                .clickable(role = Role.Button, onClick = onPlayPause),
            contentAlignment = Alignment.Center,
        ) {
            PhoneIcon(
                if (playing) PhoneIcons.Pause else PhoneIcons.Play,
                null,
                Modifier.size(15.dp),
                tint = if (active) Color.White else tokens.textPrimary,
            )
        }
    }
}

/** A MyTV subscription, drive or live source: tap activates it (subscriptions), long press deletes it. */
@Composable
internal fun BrowseSourceRow(entry: SourceEntry, kind: String, onClick: () -> Unit, onDelete: () -> Unit) {
    val tokens = MyDouyinColors.current
    val haptics = rememberPhoneHaptics()
    val icon: ImageVector = when (kind) {
        "sub" -> PhoneIcons.Tv
        "disk" -> PhoneIcons.Globe
        else -> PhoneIcons.Wifi
    }
    Row(
        Modifier.fillMaxWidth()
            .combinedClickable(role = Role.Button, onClick = onClick, onLongClick = { haptics.longPress(); onDelete() })
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.size(36.dp).clip(RoundedCornerShape(MyDouyinRadius.tile)).background(tokens.surfaceElevated), contentAlignment = Alignment.Center) {
            PhoneIcon(icon, null, Modifier.size(18.dp), tint = if (entry.active) modeAccentFor(Mode.TVBOX, null, tokens.isDark) else tokens.textSecondary)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            PhoneText(entry.name.ifBlank { entry.url }, style = PhoneTypography.label, maxLines = 1)
            PhoneText(entry.url, style = PhoneTypography.meta, color = tokens.textTertiary, maxLines = 1)
        }
        if (entry.active) Pill("使用中", tokens.positive)
        Box(
            Modifier.size(32.dp).clip(CircleShape).semantics { contentDescription = "删除${entry.name}" }
                .clickable(role = Role.Button, onClick = onDelete),
            contentAlignment = Alignment.Center,
        ) {
            PhoneIcon(PhoneIcons.Trash, null, Modifier.size(15.dp), tint = tokens.textTertiary)
        }
    }
}

/** One row of the MyTV drive browser: a folder, a video, or the way back up ([entry] null). */
@Composable
internal fun BrowseDiskRow(entry: DiskEntry?, upLabel: String, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    val icon = when {
        entry == null -> PhoneIcons.ArrowLeft
        entry.isDir -> PhoneIcons.Library
        entry.isVideo -> PhoneIcons.Play
        else -> PhoneIcons.More
    }
    Row(
        Modifier.fillMaxWidth().clickable(role = Role.Button, onClick = onClick).padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        PhoneIcon(icon, null, Modifier.size(18.dp), tint = if (entry?.isVideo == true) modeAccentFor(Mode.TVBOX, null, tokens.isDark) else tokens.textSecondary)
        PhoneText(
            entry?.name ?: upLabel,
            Modifier.weight(1f),
            style = PhoneTypography.label,
            color = if (entry == null || entry.isDir || entry.isVideo) tokens.textPrimary else tokens.textTertiary,
            maxLines = 1,
        )
        if (entry != null && !entry.isDir && entry.size > 0) MetaText(formatBytes(entry.size), color = tokens.textTertiary)
        if (entry == null || entry.isDir) PhoneIcon(PhoneIcons.ChevronRight, null, Modifier.size(14.dp), tint = tokens.textTertiary)
    }
}

internal fun formatBytes(bytes: Long): String = when {
    bytes >= 1L shl 30 -> "%.1f GB".format(bytes / (1L shl 30).toDouble())
    bytes >= 1L shl 20 -> "%.1f MB".format(bytes / (1L shl 20).toDouble())
    bytes >= 1L shl 10 -> "%.0f KB".format(bytes / (1L shl 10).toDouble())
    else -> "$bytes B"
}

/**
 * The banner over a mode's primary tab (iOS `CinematicHeroCell`): 3-4 cards in a pager, each on a
 * blurred mood backdrop with a vignette that melts into the canvas, title, meta, a round play button
 * and the collect toggle.
 */
@Composable
internal fun CinematicHeroCarousel(
    vm: AppViewModel,
    items: List<MediaCard>,
    onPlay: (MediaCard) -> Unit,
    onLongClick: (MediaCard) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (items.isEmpty()) return
    val tokens = MyDouyinColors.current
    val haptics = rememberPhoneHaptics()
    BoxWithConstraints(modifier.fillMaxWidth()) {
        // Page count and page keys must come from the same composition: BoxWithConstraints recomposes
        // its content later, so a count set outside it ran ahead of the keys and read past a shorter list (#895).
        val pager = rememberPagerState { items.size }
        val height = if (maxWidth >= 700.dp) 420.dp else (maxWidth * 0.84f).coerceIn(300.dp, 360.dp)
        HorizontalPager(pager, Modifier.fillMaxWidth().height(height), key = { "${items[it].source.id}:${items[it].id}" }) { page ->
            val card = items[page]
            val cover = LocalCoverUrl.current(card)
            val accent = modeAccentFor(card.source, vm.modeInfo(card.source), tokens.isDark)
            Box(
                Modifier.fillMaxSize().combinedClickable(
                    role = Role.Button,
                    onClick = { onPlay(card) },
                    onLongClick = { haptics.longPress(); onLongClick(card) },
                ),
            ) {
                MediaArtworkView(cover, "${card.source.id}/${card.id}", Modifier.fillMaxSize().blur(24.dp), title = "", shape = RoundedCornerShape(0.dp))
                Box(Modifier.fillMaxSize().background(Color(0x33000000)))
                MediaArtworkView(
                    cover, "${card.source.id}/${card.id}",
                    Modifier.align(Alignment.Center).offset(y = (-28).dp).fillMaxHeight(0.62f).aspectRatio(heroArtRatio(card)),
                    title = card.title,
                    shape = RoundedCornerShape(MyDouyinRadius.card),
                )
                Box(
                    Modifier.fillMaxSize().background(
                        Brush.verticalGradient(0.45f to Color.Transparent, 0.82f to tokens.canvas.copy(alpha = 0.86f), 1f to tokens.canvas),
                    ),
                )
                Row(
                    Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 22.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        PhoneText(card.title, style = PhoneTypography.sectionTitle.copy(fontWeight = FontWeight.Bold), maxLines = 2)
                        val meta = listOfNotNull(
                            card.score.takeIf { it.isNotEmpty() }?.let { "★ $it" },
                            card.badge.takeIf { it.isNotEmpty() },
                            card.author.takeIf { it.isNotEmpty() },
                            card.subtitle.takeIf { it.isNotEmpty() },
                        ).joinToString(" · ")
                        if (meta.isNotEmpty()) MetaText(meta)
                    }
                    val collected = vm.isCardCollected(card)
                    Box(
                        Modifier.size(40.dp).clip(CircleShape).background(tokens.surface.copy(alpha = 0.72f))
                            .border(1.dp, tokens.hairline, CircleShape)
                            .semantics { contentDescription = if (collected) "移出收藏" else "加入收藏" }
                            .clickable(role = Role.Button) { haptics.tap(); vm.toggleCollectCard(card) },
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(if (collected) PhoneIcons.StarFilled else PhoneIcons.Star, null, Modifier.size(18.dp), tint = if (collected) tokens.scoreGold else tokens.textPrimary)
                    }
                    Box(
                        Modifier.size(48.dp).clip(CircleShape).background(accent)
                            .semantics { contentDescription = "播放${card.title}" }
                            .clickable(role = Role.Button) { onPlay(card) },
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(PhoneIcons.Play, null, Modifier.size(20.dp), tint = MyDouyinColors.onAccent)
                    }
                }
            }
        }
        if (items.size > 1) {
            Row(Modifier.align(Alignment.BottomCenter).padding(bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                repeat(items.size) { i ->
                    Box(
                        Modifier.size(width = if (i == pager.currentPage) 14.dp else 5.dp, height = 5.dp).clip(CircleShape)
                            .background(if (i == pager.currentPage) tokens.textPrimary else tokens.textTertiary.copy(alpha = 0.5f)),
                    )
                }
            }
        }
    }
}

private fun heroArtRatio(card: MediaCard): Float = when (card.aspect) {
    Aspect.LANDSCAPE -> 16f / 9f
    Aspect.POSTER -> 2f / 3f
    Aspect.PORTRAIT -> 3f / 4f
    Aspect.VERTICAL -> 9f / 16f
}

/** Netflix-style Top 10: outlined rank numerals behind 2:3 posters. */
@Composable
internal fun RankedPosterRail(
    vm: AppViewModel,
    title: String,
    items: List<MediaCard>,
    onClick: (MediaCard) -> Unit,
    onLongClick: (MediaCard) -> Unit,
) {
    val tokens = MyDouyinColors.current
    val haptics = rememberPhoneHaptics()
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        PhoneSectionHeader(title)
        LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            itemsIndexed(items, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { index, card ->
                Row(
                    Modifier.combinedClickable(role = Role.Button, onClick = { onClick(card) }, onLongClick = { haptics.longPress(); onLongClick(card) }),
                    verticalAlignment = Alignment.Bottom,
                ) {
                    PhoneText(
                        "${index + 1}",
                        Modifier.offset(x = 6.dp),
                        style = PhoneTypography.pageTitle.copy(
                            fontSize = 72.sp,
                            lineHeight = 72.sp,
                            fontWeight = FontWeight.Black,
                            drawStyle = Stroke(width = 4f),
                        ),
                        color = tokens.textSecondary,
                        maxLines = 1,
                    )
                    MediaArtworkView(
                        LocalCoverUrl.current(card), "${card.source.id}/${card.id}",
                        Modifier.width(96.dp).aspectRatio(2f / 3f),
                        title = card.title,
                        topEnd = { PosterMetrics(card) },
                    )
                }
            }
        }
    }
}

/** Hongguo's 「海报视图 / 列表视图」 pair, remembered across channels and in search. */
@Composable
internal fun HongguoViewToggle(vm: AppViewModel) {
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        PhoneChip("海报视图", !vm.hongguoList, onClick = { if (vm.hongguoList) vm.toggleHongguoLayout() }, leadingIcon = PhoneIcons.Grid)
        PhoneChip("列表视图", vm.hongguoList, onClick = { if (!vm.hongguoList) vm.toggleHongguoLayout() }, leadingIcon = PhoneIcons.ListIcon)
    }
}

/** Section title row used across the phone browse, search and library lists, with an optional trailing action. */
@Composable
internal fun PhoneSectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    leading: (@Composable () -> Unit)? = null,
    actionLabel: String? = null,
    onAction: () -> Unit = {},
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier.fillMaxWidth().padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(7.dp),
    ) {
        leading?.invoke()
        PhoneText(title, Modifier.weight(1f), style = PhoneTypography.sectionTitle.copy(fontSize = 17.sp), maxLines = 1)
        if (actionLabel != null) {
            PhoneText(
                actionLabel,
                Modifier.clip(CircleShape).clickable(role = Role.Button, onClick = onAction).padding(horizontal = 6.dp, vertical = 4.dp),
                style = PhoneTypography.meta.copy(fontWeight = FontWeight.Medium),
                color = tokens.textSecondary,
                maxLines = 1,
            )
        }
    }
}

/**
 * Feed filters folded to one row (iOS `FilterChipBar`): the 「筛选 · N」 toggle and the first group;
 * expanded, every group gets its own row. Not [collapsible], every group always has its row and there
 * is no toggle (YouTube's few short groups, #758).
 */
@Composable
internal fun FilterChipBar(
    groups: List<FilterGroup>,
    filter: Map<String, String>,
    expanded: Boolean,
    onToggle: () -> Unit,
    collapsible: Boolean = true,
    onSelect: (String, String) -> Unit,
) {
    if (groups.isEmpty()) return
    val active = groups.count { g ->
        val v = filter[g.key]
        !v.isNullOrEmpty() && v != "-1" && v != g.options.firstOrNull()?.value
    }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val shown = if (expanded || !collapsible) groups else groups.take(1)
        shown.forEachIndexed { index, group ->
            LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                if (collapsible && index == 0 && groups.size > 1) {
                    item(key = "toggle") {
                        PhoneChip(
                            label = when {
                                expanded -> "收起"
                                active > 0 -> "筛选 · $active"
                                else -> "筛选"
                            },
                            selected = expanded || active > 0,
                            onClick = onToggle,
                            trailingIcon = PhoneIcons.ChevronDown,
                        )
                    }
                }
                itemsIndexed(group.options, key = { i, o -> "${group.key}:${o.value}:$i" }) { _, option ->
                    val selected = (filter[group.key] ?: group.options.firstOrNull()?.value.orEmpty()) == option.value
                    PhoneChip(option.label, selected, onClick = { onSelect(group.key, option.value) })
                }
            }
        }
    }
}

/** The 2×2 live-room callout above a live grid: opens the first room, and the player steps through the rest. */
@Composable
internal fun MultiLiveCallout(rooms: List<MediaCard>, onOpen: () -> Unit, modifier: Modifier = Modifier) {
    if (rooms.isEmpty()) return
    val tokens = MyDouyinColors.current
    PhoneCard(modifier.fillMaxWidth().padding(horizontal = 16.dp), onClick = onOpen) {
        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Column(Modifier.size(width = 96.dp, height = 56.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                rooms.take(4).chunked(2).forEach { pair ->
                    Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                        pair.forEach { room ->
                            MediaArtworkView(LocalCoverUrl.current(room), "${room.source.id}/${room.id}", Modifier.weight(1f).fillMaxHeight(), shape = RoundedCornerShape(4.dp))
                        }
                        if (pair.size == 1) Spacer(Modifier.weight(1f))
                    }
                }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                PhoneText("连看直播间", style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
                PhoneText("${rooms.size} 个直播间正在播，播放器里上下切换", style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 2)
            }
            PhoneIcon(PhoneIcons.ChevronRight, null, Modifier.size(16.dp), tint = tokens.textTertiary)
        }
    }
}
