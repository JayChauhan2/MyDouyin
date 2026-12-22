package dev.margbug.mydouyin.tv.ui.phone

import android.content.Context
import android.content.Intent
import androidx.compose.animation.Crossfade
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.DownloadRequest
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.player.shareIntent
import dev.margbug.mydouyin.tv.player.shareUrl
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.DetailUi
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.WATCHED_LABEL
import dev.margbug.mydouyin.tv.ui.buildDetailEpisodeGroups
import dev.margbug.mydouyin.tv.ui.formatCountCN
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.initialDetailGroup
import dev.margbug.mydouyin.tv.ui.reservationOnly
import dev.margbug.mydouyin.tv.ui.valueOrNull
import dev.margbug.mydouyin.tv.ui.designsystem.ArtworkMood
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MediaArtworkView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull

/** Prefix of the author id a tapped cast member opens: that creator page searches the name instead of loading a feed. */
internal const val CAST_AUTHOR_PREFIX = "cast:"

private val HeroStageHeight = 420.dp
private val StarGold = Color(0xFFFFCA4B)

/** iOS `MoodSurfaceTheme`: the dark canvas, the CTA fill and the glow a detail page takes from its artwork mood. */
internal data class DetailMoodTheme(val canvas: Color, val action: Color, val glow: Color)

internal fun detailMoodTheme(mood: ArtworkMood): DetailMoodTheme = when (mood) {
    ArtworkMood.CRIMSON_GOLD -> DetailMoodTheme(Color(0xFF120A0E), Color(0xFFD9453B), Color(0xFFE6A15C))
    ArtworkMood.INDIGO_MIST, ArtworkMood.VIOLET_NOIR -> DetailMoodTheme(Color(0xFF0E0E1C), Color(0xFF5E60EC), Color(0xFF818CF8))
    ArtworkMood.SLATE_COBALT, ArtworkMood.MIDNIGHT_CYAN -> DetailMoodTheme(Color(0xFF0B111C), Color(0xFF2A74EA), Color(0xFF4DA3FF))
    ArtworkMood.OBSIDIAN_EMBER, ArtworkMood.WARM_OCHRE -> DetailMoodTheme(Color(0xFF120D0B), Color(0xFFD65B2B), Color(0xFFFF7B4A))
    ArtworkMood.FOREST_JADE -> DetailMoodTheme(Color(0xFF0A1411), Color(0xFF1B8E64), Color(0xFF34D399))
    ArtworkMood.CORAL_ROSE -> DetailMoodTheme(Color(0xFF140B11), Color(0xFFD64272), Color(0xFFFB7299))
    ArtworkMood.INK_PORCELAIN -> DetailMoodTheme(Color(0xFF101218), Color(0xFF5462E6), Color(0xFF93A3C2))
}

/** One season of a series: from `card.extra.seasons`, or a sibling the core put in `related` (iOS `parseSeasons`). */
internal data class DetailSeason(
    val id: String,
    val number: Int,
    val label: String,
    val title: String,
    val card: MediaCard,
    val current: Boolean,
    val upcoming: Boolean,
    val episodeCount: Int,
    val statusText: String,
)

private fun JsonObject.text(key: String): String = (this[key] as? JsonPrimitive)?.contentOrNull.orEmpty()
private fun JsonObject.flag(key: String): Boolean = (this[key] as? JsonPrimitive)?.booleanOrNull == true
private fun JsonObject.int(key: String): Int? = (this[key] as? JsonPrimitive)?.intOrNull

private val SeasonNumberPattern = Regex("第\\s*([0-9一二三四五六七八九十]+)\\s*季")
private val ChineseNumbers = mapOf("一" to 1, "二" to 2, "三" to 3, "四" to 4, "五" to 5, "六" to 6, "七" to 7, "八" to 8, "九" to 9, "十" to 10)

internal fun seasonNumberOf(text: String): Int? {
    val token = SeasonNumberPattern.find(text)?.groupValues?.get(1) ?: return null
    return token.toIntOrNull() ?: ChineseNumbers[token]
}

internal fun MediaCard.isSeasonAdaptation(): Boolean =
    extra.text("adaptationKind") == "season" || (badge.contains("季") && subtitle.contains("同系列"))

internal fun parseDetailSeasons(card: MediaCard, related: List<MediaCard>, currentEpisodes: Int = 0): List<DetailSeason> {
    val raw = card.extra["seasons"] as? JsonArray
    if (raw != null && raw.size >= 2) {
        val parsed = raw.mapIndexedNotNull { idx, elem ->
            val obj = elem as? JsonObject ?: return@mapIndexedNotNull null
            val sid = obj.text("id")
            if (sid.isEmpty()) return@mapIndexedNotNull null
            val number = obj.int("seasonNumber") ?: (idx + 1)
            val label = obj.text("label").ifEmpty { "第 $number 季" }
            val title = obj.text("title").ifEmpty { card.title }
            val current = obj.flag("current") || sid == card.id
            val seasonCard = if (sid == card.id) card else MediaCard(
                source = card.source,
                id = sid,
                title = title,
                cover = obj.text("cover").ifEmpty { if (current) card.cover else "" },
                aspect = card.aspect,
                isVertical = card.isVertical,
                badge = label,
            )
            DetailSeason(
                id = sid,
                number = number,
                label = label,
                title = title,
                card = seasonCard,
                current = current,
                upcoming = obj.flag("upcoming"),
                episodeCount = obj.int("episodeCount") ?: if (current) maxOf(currentEpisodes, card.totalEpisodes) else 0,
                statusText = obj.text("statusText"),
            )
        }
        if (parsed.size >= 2) return parsed
    }
    val siblings = related.filter { it.id != card.id && it.isSeasonAdaptation() }
    if (siblings.isEmpty()) return emptyList()
    val currentNumber = seasonNumberOf(card.title) ?: 1
    val current = DetailSeason(
        id = card.id,
        number = currentNumber,
        label = "第 $currentNumber 季",
        title = card.title,
        card = card,
        current = true,
        upcoming = false,
        episodeCount = maxOf(currentEpisodes, card.totalEpisodes),
        statusText = "",
    )
    val others = siblings.mapIndexed { i, rel ->
        val label = rel.extra.text("seasonLabel").ifEmpty { rel.badge }
        val number = seasonNumberOf(label) ?: seasonNumberOf(rel.title) ?: (i + 2)
        DetailSeason(
            id = rel.id,
            number = number,
            label = label.ifEmpty { "第 $number 季" },
            title = rel.title,
            card = rel,
            current = false,
            upcoming = rel.reservationOnly() || rel.badge == "待上线",
            episodeCount = rel.totalEpisodes,
            statusText = rel.subtitle,
        )
    }
    return (listOf(current) + others).sortedBy { it.number }
}

/** The adapted novel a drama names: a `related` card with `adaptationKind == "novel"`, or `card.extra.originalNovel`. */
internal fun originalNovelOf(card: MediaCard, related: List<MediaCard>): MediaCard? =
    related.firstOrNull { it.extra.text("adaptationKind") == "novel" }
        ?: (card.extra["originalNovel"] as? JsonObject)?.let { obj ->
            runCatching { CoreJson.decodeFromJsonElement(MediaCard.serializer(), obj) }.getOrNull()
        }

/** The season title with the series name and separators stripped (iOS `seasonArcHeadline`). */
internal fun seasonArcHeadline(season: DetailSeason, seriesTitle: String, fallback: String): String {
    val cleaned = season.title.trim().removePrefix(seriesTitle).trim { it.isWhitespace() || it in "·•-—:：" }
    return cleaned.ifEmpty { fallback }
}

private fun unitOf(source: Mode, comic: Boolean = false) = when {
    comic -> "话"
    source == Mode.FANQIE -> "章"
    source == Mode.XIMALAYA -> "期"
    else -> "集"
}

/**
 * The 46dp CTA's title (iOS `updatePrimaryActionTitle`). A [collection] (Douyin mix, Bilibili season)
 * plays its videos in a row from the CTA, which iOS has no page for, so it keeps Android's wording.
 */
internal fun detailPrimaryLabel(
    source: Mode,
    det: Detail?,
    episodes: List<Episode>,
    upcoming: Boolean,
    collection: Boolean = false,
    comic: Boolean = false,
): String {
    if (upcoming) return "暂未上线"
    val n = (det?.resumeEpisodeIndex ?: 0) + 1
    val position = det?.resumePositionSec ?: 0
    if (collection && episodes.size > 1) {
        return when {
            position > 0 && episodes.any { it.index == n - 1 } -> "继续播放 第${n}集 ${formatTime(position.toLong())}"
            n > 1 -> "从第${n}集连播"
            else -> "▶ 全部播放"
        }
    }
    if (comic) {
        return if (det != null && (det.resumeRouteId.isNotEmpty() || det.resumeEpisodeIndex > 0)) "继续阅读 第${n}话" else "开始阅读"
    }
    return when (source) {
        Mode.FANQIE -> if (det != null && det.resumeRouteId.isNotEmpty()) "续读 第${n}章" else "立即阅读"
        Mode.XIMALAYA -> if (position > 0 || n > 1) "续听 第${n}期" else "立即收听"
        else -> when {
            episodes.size > 1 && (position > 0 || n > 1) -> "续播 第${n}集"
            position > 0 -> "续播 ${formatTime(position.toLong())}"
            else -> "开始观看"
        }
    }
}

internal data class CastMember(val name: String, val role: String)

/** `actors` as shelf tiles; a "角色 · 演员" entry shows the actor with the role under it. */
internal fun castMembersOf(actors: List<String>, source: Mode): List<CastMember> {
    val defaultRole = when (source) {
        Mode.FANQIE -> "作者"
        Mode.XIMALAYA -> "主播"
        Mode.DOUYIN, Mode.TIKTOK, Mode.BILI, Mode.YOUTUBE -> "创作者"
        else -> "主演"
    }
    return actors.map { it.trim() }.filter { it.isNotEmpty() }.map { raw ->
        val parts = raw.split(" · ")
        if (parts.size == 2 && parts[1].isNotBlank()) CastMember(parts[1].trim(), parts[0].trim().ifEmpty { defaultRole })
        else CastMember(raw, defaultRole)
    }
}

/** The card's own uploader opens their feed; anyone else opens a page that searches their name. */
internal fun castCreatorAuthorId(card: MediaCard, name: String): String =
    card.creatorAuthorId.takeIf { it.isNotEmpty() && name == card.author } ?: (CAST_AUTHOR_PREFIX + name)

/** Hongguo keeps comments per episode (`series:episode`); every other mode per title. */
internal fun detailCommentTargetId(card: MediaCard, episodeId: String?): String =
    if (card.source == Mode.HONGGUO && !episodeId.isNullOrEmpty()) "${card.id}:$episodeId" else card.id

private fun routeOf(det: Detail, routeId: String): Route? =
    det.routes.firstOrNull { it.id == routeId }
        ?: det.routes.firstOrNull { it.id == det.resumeRouteId }
        ?: det.routes.firstOrNull()

private fun aspectWire(aspect: Aspect) = when (aspect) {
    Aspect.LANDSCAPE -> "16:9"
    Aspect.POSTER -> "2:3"
    Aspect.PORTRAIT -> "3:4"
    Aspect.VERTICAL -> "9:16"
}

internal fun sharePlainText(context: Context, text: String, chooserTitle: String = "分享") {
    val send = Intent(Intent.ACTION_SEND).apply {
        type = "text/plain"
        putExtra(Intent.EXTRA_TEXT, text)
    }
    runCatching { context.startActivity(Intent.createChooser(send, chooserTitle).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
}

private class HeroCircle(val icon: ImageVector, val description: String, val tint: Color, val onClick: () -> Unit)

private class MoreRow(val icon: ImageVector, val label: String, val onClick: () -> Unit)

private sealed interface ShelfItem {
    data class Novel(val card: MediaCard) : ShelfItem
    data class Season(val season: DetailSeason) : ShelfItem
    data class Related(val card: MediaCard) : ShelfItem
}

/**
 * Phone media detail matching iOS `MediaDetailViewController`: a 420dp stretchy cinema stage dissolving
 * into the artwork mood's canvas, a nav bar that turns solid past the stage, in-place season tabs,
 * a cast shelf, badge-aware episode tiles, the related shelf and three ways into the comments.
 * [commentsSheet] replaces the built-in comment list; it gets the card, Hongguo's episode id and a dismiss.
 */
@Composable
internal fun PhoneDetailScreen(
    vm: AppViewModel,
    ui: DetailUi,
    blocked: Boolean,
    episodesReversed: Boolean,
    onToggleEpisodeOrder: () -> Unit,
    commentsSheet: (@Composable (MediaCard, String?, () -> Unit) -> Unit)? = null,
) {
    val baseDet = ui.load.valueOrNull
    val baseCard = baseDet?.card ?: ui.card
    val source = baseCard.source
    val comic = vm.isComicMode(source)
    val book = source == Mode.FANQIE || comic
    val audio = source == Mode.XIMALAYA
    val unit = unitOf(source, comic)
    val scope = rememberCoroutineScope()
    val haptics = rememberPhoneHaptics()
    val context = LocalContext.current
    val density = LocalDensity.current
    val listState = rememberLazyListState()
    val pageKey = ui.card.source.id + "/" + ui.card.id

    val seasonDetails = remember(pageKey) { mutableStateMapOf<String, Detail>() }
    var selectedSeasonId by rememberSaveable(pageKey) { mutableStateOf<String?>(null) }
    var seasonLoadingId by remember(pageKey) { mutableStateOf<String?>(null) }
    var synopsisExpanded by rememberSaveable(pageKey) { mutableStateOf(false) }
    var commentsFor by remember { mutableStateOf<Pair<MediaCard, String?>?>(null) }
    var moreOpen by remember { mutableStateOf(false) }

    val baseEpisodes = baseDet?.let { routeOf(it, ui.routeId) }?.episodes.orEmpty()
    val seasons = parseDetailSeasons(baseCard, baseDet?.related.orEmpty(), baseEpisodes.size)
    val activeSeason = seasons.firstOrNull { it.id == selectedSeasonId } ?: seasons.firstOrNull { it.current }
    val onBase = activeSeason == null || activeSeason.current
    val activeDet: Detail? = if (onBase) baseDet else seasonDetails[activeSeason!!.id]
    val activeCard = if (onBase) baseCard else activeDet?.card ?: activeSeason!!.card
    val collectionRoute = activeDet?.let { biliCollectionRoute(activeCard, it) }
    val regularRoutes = activeDet?.routes.orEmpty().let { if (collectionRoute == null) it else it - collectionRoute }
    val route = regularRoutes.firstOrNull { it.id == ui.routeId } ?: regularRoutes.firstOrNull()
    val episodes = route?.episodes.orEmpty()
    val resumeEp = activeDet?.let { d -> episodes.firstOrNull { it.index == d.resumeEpisodeIndex } }
    val canResume = activeDet != null && resumeEp != null &&
        if (book) activeDet.resumeRouteId.isNotEmpty() || activeDet.resumeEpisodeIndex > 0 else activeDet.resumePositionSec > 0
    val upcoming = activeSeason?.upcoming == true
    val related = baseDet?.related.orEmpty()
    val novel = originalNovelOf(baseCard, related)
    val relatedCards = related.filter { rel ->
        rel !== novel && !(seasons.size > 1 && (rel.isSeasonAdaptation() || seasons.any { it.id == rel.id }))
    }
    val studio = baseCard.author.ifEmpty { vm.modeInfo(source).label }
    val yearArea = listOf(baseDet?.year.orEmpty(), baseDet?.area.orEmpty()).filter { it.isNotEmpty() }.joinToString(" · ")
    val commentLabel = if (book) "书评" else "剧评"
    val canDownload = !activeCard.isLive && source != Mode.LIVE && source != Mode.FANQIE && !comic

    val theme = detailMoodTheme(ArtworkMood.of("${source.id}/${activeCard.id}"))
    val canvas by animateColorAsState(theme.canvas, tween(340), label = "detailCanvas")
    val actionColor by animateColorAsState(if (upcoming) Color(0x2EFFFFFF) else theme.action, tween(340), label = "detailAction")
    val glow by animateColorAsState(theme.glow, tween(340), label = "detailGlow")

    fun applySeasonRoute(det: Detail) {
        val routeId = det.resumeRouteId.ifEmpty { det.routes.firstOrNull()?.id.orEmpty() }
        vm.selectRoute(routeId)
        vm.selectEpisodeGroup(initialDetailGroup(det, routeId))
    }

    fun selectSeason(season: DetailSeason, scrollToTop: Boolean) {
        if (season.id != activeSeason?.id) {
            haptics.tap()
            selectedSeasonId = season.id
            synopsisExpanded = false
            val cached = if (season.current) baseDet else seasonDetails[season.id]
            val client = vm.client
            when {
                cached != null -> applySeasonRoute(cached)
                season.upcoming || client == null -> Unit
                else -> {
                    seasonLoadingId = season.id
                    scope.launch {
                        val result = runCatching { client.detail(season.card) }
                        if (seasonLoadingId == season.id) seasonLoadingId = null
                        result.onSuccess { det ->
                            seasonDetails[season.id] = det
                            if (selectedSeasonId == season.id) applySeasonRoute(det)
                        }.onFailure { e ->
                            if (e is CancellationException) throw e
                            if (selectedSeasonId == season.id) vm.showToast("加载 ${season.label} 失败：${e.message.orEmpty()}", ToastLevel.ERROR)
                        }
                    }
                }
            }
        }
        if (scrollToTop) scope.launch { listState.animateScrollToItem(0) }
    }

    fun playEpisode(index: Int, resume: Boolean) {
        if (upcoming) {
            vm.showToast("「${activeSeason?.label.orEmpty()}」暂未上线")
            return
        }
        val det = activeDet ?: return
        if (onBase) return vm.playFromDetail(index, resume)
        val ep = episodes.firstOrNull { it.index == index }
        if (vm.isComicMode(activeCard.source)) {
            return vm.openComicReader(
                book = activeCard,
                chapterId = if (resume) "" else ep?.id.orEmpty(),
                routeId = route?.id.orEmpty(),
                routes = det.routes,
            )
        }
        vm.playCardEpisode(
            activeCard,
            PlayRequest(activeCard.source, activeCard.id, routeId = route?.id.orEmpty(), episodeIndex = index, episodeId = ep?.id.orEmpty(), extra = activeCard.extra),
            startAtSec = if (resume) det.resumePositionSec else 0,
        )
    }

    fun openComments() {
        val episodeId = if (source == Mode.HONGGUO) (resumeEp ?: episodes.firstOrNull())?.id?.takeIf { it.isNotEmpty() } else null
        commentsFor = activeCard to episodeId
    }

    fun share() {
        val arc = activeSeason?.let { seasonArcHeadline(it, baseCard.title, "") }.orEmpty()
        val title = if (arc.isEmpty()) baseCard.title else "${baseCard.title}（$arc）"
        sharePlainText(context, "$title · $studio")
    }

    fun download() {
        val client = vm.client ?: return vm.showToast("下载失败：核心尚未就绪", ToastLevel.ERROR)
        val ep = resumeEp ?: episodes.firstOrNull()
        val request = DownloadRequest(
            source = activeCard.source,
            id = activeCard.id,
            title = activeCard.title,
            subtitle = ep?.title.orEmpty(),
            author = activeCard.author,
            cover = activeCard.cover,
            aspect = aspectWire(activeCard.aspect),
            routeId = route?.id.orEmpty(),
            episodeIndex = ep?.index ?: 0,
            episodeId = ep?.id.orEmpty(),
        )
        scope.launch {
            runCatching { client.enqueueDownload(request) }
                .onSuccess { vm.showToast("已加入离线下载") }
                .onFailure { e ->
                    if (e is CancellationException) throw e
                    vm.showToast("下载失败：${(e as? CoreException)?.detail?.message ?: e.message.orEmpty()}", ToastLevel.ERROR)
                }
        }
    }

    val collectLabel = when {
        baseDet == null -> ""
        book -> if (baseDet.collected) "移出书架" else "加入书架"
        audio -> if (baseDet.collected) "取消订阅" else "订阅"
        else -> if (baseDet.collected) "取消收藏" else "收藏"
    }
    val followLabel = when {
        baseDet == null || !baseDet.canFollow -> null
        source == Mode.LIVE -> if (baseDet.followed) "已关注" else "关注主播"
        else -> if (baseDet.followed) "已追剧" else "追剧"
    }
    val toggleCollect = {
        haptics.tap()
        vm.toggleDetailAction(InteractAction.COLLECT)
    }
    val toggleFollow = {
        haptics.tap()
        vm.toggleDetailAction(InteractAction.FOLLOW)
    }

    // Pulling down at the top stretches the stage (iOS rubber-band); the list scrolls once it has sprung back.
    var stretchPx by remember { mutableFloatStateOf(0f) }
    val maxStretchPx = with(density) { 180.dp.toPx() }
    val stretch = remember(listState) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (available.y >= 0f || stretchPx <= 0f) return Offset.Zero
                val used = maxOf(available.y, -stretchPx)
                stretchPx += used
                return Offset(0f, used)
            }

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                if (available.y <= 0f || source != NestedScrollSource.UserInput) return Offset.Zero
                stretchPx = (stretchPx + available.y * 0.5f).coerceAtMost(maxStretchPx)
                return Offset(0f, available.y)
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (stretchPx <= 0f) return Velocity.Zero
                animate(stretchPx, 0f, animationSpec = spring(dampingRatio = 0.86f, stiffness = 520f)) { v, _ -> stretchPx = v }
                return available
            }
        }
    }
    val navProgress by remember(listState) {
        derivedStateOf {
            if (listState.firstVisibleItemIndex > 0) 1f
            else ((listState.firstVisibleItemScrollOffset / density.density - 260f) / 48f).coerceIn(0f, 1f)
        }
    }

    MyDouyinTvTheme(accent = theme.action, darkTheme = true, onAccent = Color.White) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(canvas)
                .focusProperties { onEnter = { if (blocked) cancelFocusChange() } },
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize().nestedScroll(stretch),
                verticalArrangement = Arrangement.spacedBy(22.dp),
            ) {
                item("hero") {
                    val heroCircles = buildList {
                        if (baseDet?.canCollect == true) {
                            add(HeroCircle(if (baseDet.collected) PhoneIcons.StarFilled else PhoneIcons.Star, collectLabel, if (baseDet.collected) StarGold else Color.White, toggleCollect))
                        }
                        if (canDownload && activeDet != null) add(HeroCircle(PhoneIcons.Download, "离线下载", Color.White, ::download))
                        if (novel != null) add(HeroCircle(PhoneIcons.BookOpen, "阅读原著小说", Color.White) { vm.openReader(novel) })
                    }
                    DetailHeroStage(
                        coverUrl = LocalCoverUrl.current(activeSeason?.takeIf { !it.current }?.card ?: activeCard),
                        seed = "${source.id}/${activeCard.id}",
                        height = HeroStageHeight + with(density) { stretchPx.toDp() },
                        canvas = canvas,
                        eyebrow = listOfNotNull(studio, seasons.size.takeIf { it > 1 }?.let { "更新至 $it 季" }).joinToString(" · "),
                        onStudio = if (baseCard.creatorAuthorId.isNotEmpty()) ({ vm.openCreator(baseCard) }) else null,
                        followLabel = followLabel,
                        followed = baseDet?.followed == true,
                        onFollow = toggleFollow,
                        title = baseCard.title,
                        score = activeCard.score,
                        metaParts = detailHeroMeta(baseCard, baseDet, activeSeason, episodes.size, unit),
                        commentLabel = commentLabel,
                        onMeta = ::openComments,
                        primaryLabel = detailPrimaryLabel(source, activeDet, episodes, upcoming, collection = activeCard.isCollection, comic = comic),
                        primaryIcon = when {
                            upcoming -> PhoneIcons.Timer
                            book -> PhoneIcons.BookOpen
                            audio -> PhoneIcons.Headphones
                            else -> PhoneIcons.Play
                        },
                        primaryColor = actionColor,
                        onPrimary = { playEpisode(resumeEp?.index ?: episodes.firstOrNull()?.index ?: 0, resume = canResume) },
                        circles = heroCircles,
                    )
                }

                when (val load = ui.load) {
                    Load.Loading -> item("loading") { DetailStatusText("加载详情…") }
                    is Load.Failed -> item("error") {
                        Box(Modifier.padding(horizontal = 16.dp)) {
                            ErrorPane(vm, load.error, autoFocus = false) { vm.openDetail(ui.card) }
                        }
                    }
                    is Load.Ready -> Unit
                }

                val restartVisible = !upcoming && episodes.isNotEmpty() &&
                    (canResume || (baseCard.isCollection && (activeDet?.resumeEpisodeIndex ?: 0) > 0))
                if (restartVisible) item("restart") {
                    PhoneSecondaryButton(
                        label = when {
                            baseCard.isCollection -> "从头全部播放"
                            book -> "从第一章读"
                            audio -> "从第一期听"
                            else -> "从头播放"
                        },
                        onClick = { playEpisode(episodes.first().index, resume = false) },
                        modifier = Modifier.padding(horizontal = 20.dp),
                        leadingIcon = PhoneIcons.Refresh,
                        height = 32.dp,
                        containerColor = Color(0x14FFFFFF),
                        contentColor = Color(0xB3FFFFFF),
                    )
                }

                if (seasons.size >= 2 && activeSeason != null) item("seasons") {
                    val progress = if (onBase && (baseDet?.resumeEpisodeIndex ?: 0) > 0) {
                        "已看至第 ${baseDet!!.resumeEpisodeIndex + 1} $unit"
                    } else {
                        (activeSeason.episodeCount.takeIf { it > 0 } ?: episodes.size.takeIf { it > 0 })?.let { "全 $it $unit" }
                    }
                    val caption = listOfNotNull(
                        seasonArcHeadline(activeSeason, baseCard.title, yearArea.ifEmpty { studio }).takeIf { it.isNotEmpty() },
                        progress,
                    ).joinToString(" · ")
                    SeasonTabs(
                        seasons = seasons,
                        activeId = activeSeason.id,
                        glow = glow,
                        caption = caption,
                        loadingLabel = seasonLoadingId?.let { id -> seasons.firstOrNull { it.id == id }?.label },
                        onSelect = { selectSeason(it, scrollToTop = false) },
                    )
                }

                val synopsis = activeDet?.description?.ifEmpty { null } ?: activeSeason?.statusText?.takeIf { !onBase }.orEmpty()
                val tags = baseDet?.tags.orEmpty().map { it.trim() }.filter { it.isNotEmpty() }
                if (synopsis.isNotBlank() || tags.isNotEmpty()) item("info") {
                    DetailInfo(synopsis, tags, synopsisExpanded) { synopsisExpanded = !synopsisExpanded }
                }

                val routes = regularRoutes
                if (routes.size > 1) item("routes") {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        DetailSectionHeader(if (audio) "选集区间" else "播放线路")
                        LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(horizontal = 20.dp)) {
                            itemsIndexed(routes, key = { i, r -> "${r.id}:$i" }) { _, r ->
                                PhoneChip(label = "${r.name.ifEmpty { r.id }} (${r.episodes.size})", selected = r.id == route?.id, onClick = { vm.selectRoute(r.id) })
                            }
                        }
                    }
                }

                if (episodes.size > 1) {
                    val groups = buildDetailEpisodeGroups(episodes, reversed = episodesReversed)
                    val safeGroup = ui.group.coerceIn(0, (groups.size - 1).coerceAtLeast(0))
                    val shown = groups.getOrNull(safeGroup)?.episodes.orEmpty()
                    val resumeIndex = activeDet?.resumeEpisodeIndex ?: -1
                    item("episodes_header") {
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(end = 20.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                DetailSectionHeader("${if (book) "目录" else "选集"} · 共 ${episodes.size} $unit")
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                    if (source == Mode.FANQIE) {
                                        PhoneChip(label = "刷新", selected = false, onClick = { vm.refreshDetail() })
                                    }
                                    PhoneChip(label = if (episodesReversed) "倒序" else "正序", selected = episodesReversed, onClick = onToggleEpisodeOrder)
                                }
                            }
                            if (groups.size > 1) {
                                val groupRowState = rememberLazyListState()
                                LaunchedEffect(safeGroup, groups.size, episodesReversed) {
                                    if (safeGroup in groups.indices) groupRowState.scrollToItem(safeGroup)
                                }
                                LazyRow(state = groupRowState, horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(horizontal = 20.dp)) {
                                    itemsIndexed(groups, key = { i, g -> "${g.label}:$i" }) { g, group ->
                                        PhoneChip(label = group.label, selected = g == safeGroup, onClick = { vm.selectEpisodeGroup(g) })
                                    }
                                }
                            }
                        }
                    }
                    if (book) {
                        itemsIndexed(shown, key = { i, ep -> "chapter:${ep.index}:${ep.id}:$i" }) { _, ep ->
                            val here = canResume && ep.index == resumeIndex
                            PhoneChapterRow(ep, active = here, accent = glow, onClick = { playEpisode(ep.index, resume = here) })
                        }
                    } else {
                        itemsIndexed(shown.chunked(5), key = { i, row -> "eprow:${activeCard.id}:$safeGroup:$episodesReversed:$i:${row.first().index}" }) { _, row ->
                            Row(Modifier.fillMaxWidth().padding(horizontal = 20.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                row.forEach { ep ->
                                    val here = ep.index == resumeIndex && (canResume || resumeIndex > 0)
                                    PhoneEpisodeTile(
                                        episode = ep,
                                        active = here,
                                        theme = theme,
                                        onClick = { playEpisode(ep.index, resume = source == Mode.HONGGUO || (canResume && ep.index == resumeIndex)) },
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                repeat(5 - row.size) { Spacer(Modifier.weight(1f)) }
                            }
                        }
                    }
                }

                if (collectionRoute != null) item("bili_collection") {
                    BiliCollectionSection(collectionRoute, playingId = activeCard.id, accent = glow) { ep ->
                        vm.playFromDetail(ep.index, resume = false, routeId = collectionRoute.id)
                    }
                }

                val cast = castMembersOf(baseDet?.actors.orEmpty(), source)
                if (cast.isNotEmpty()) item("cast") {
                    CastShelf(
                        title = when (source) {
                            Mode.FANQIE -> "作者"
                            Mode.XIMALAYA -> "主播"
                            Mode.DOUYIN, Mode.TIKTOK, Mode.BILI, Mode.YOUTUBE -> "创作者"
                            else -> "主演"
                        },
                        members = cast,
                        onTap = { member -> vm.openCreator(source, castCreatorAuthorId(baseCard, member.name), member.name) },
                    )
                }

                val shelf = buildList {
                    novel?.let { add(ShelfItem.Novel(it)) }
                    seasons.filter { it.id != activeSeason?.id }.forEach { add(ShelfItem.Season(it)) }
                    relatedCards.forEach { add(ShelfItem.Related(it)) }
                }
                if (shelf.isNotEmpty()) item("related") {
                    RelatedShelf(
                        title = if (source == Mode.HONGGUO || seasons.size > 1) "相关作品" else "相关推荐",
                        items = shelf,
                        unit = unit,
                        arcOf = { seasonArcHeadline(it, baseCard.title, yearArea.ifEmpty { studio }) },
                        onNovel = { vm.openReader(it) },
                        onSeason = { selectSeason(it, scrollToTop = true) },
                        onRelated = { vm.openCard(it, relatedCards) },
                        onRelatedLong = { card, i -> vm.openCardMenu(card, "related/${card.id}/$i", relatedCards, null) },
                    )
                }

                if (baseDet != null) item("comments_row") {
                    val count = (activeCard.extra["commentCount"] ?: baseCard.extra["commentCount"])
                        ?.let { (it as? JsonPrimitive)?.longOrNull }
                        ?.takeIf { it > 0 }
                        ?.let { "${formatCountCN(it.coerceAtMost(Int.MAX_VALUE.toLong()).toInt())} 条" }
                    BottomCommentsRow("查看全部$commentLabel", count, ::openComments)
                }

                item("bottom_spacer") { Spacer(Modifier.fillMaxWidth().navigationBarsPadding().height(12.dp)) }
            }

            DetailNavBar(
                progress = navProgress,
                canvas = canvas,
                title = baseCard.title,
                commentLabel = commentLabel,
                onBack = { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) },
                onComments = ::openComments,
                onShare = ::share,
                onMore = { moreOpen = true },
            )

            if (moreOpen) {
                val rows = buildList {
                    if (baseDet?.canCollect == true) add(MoreRow(if (baseDet.collected) PhoneIcons.StarFilled else PhoneIcons.Star, collectLabel, toggleCollect))
                    if (followLabel != null) add(MoreRow(if (baseDet?.followed == true) PhoneIcons.HeartFilled else PhoneIcons.Heart, "$followLabel · $studio", toggleFollow))
                    add(MoreRow(PhoneIcons.Comment, "查看$commentLabel", ::openComments))
                    if (canDownload && activeDet != null) add(MoreRow(PhoneIcons.Download, "离线下载", ::download))
                    if (activeCard.cover.isNotBlank()) add(MoreRow(PhoneIcons.Grid, "保存封面") { vm.downloadCover(vm.coverUrl(activeCard)) })
                    if (novel != null) add(MoreRow(PhoneIcons.BookOpen, "阅读原著小说") { vm.openReader(novel) })
                    add(MoreRow(PhoneIcons.Share, "分享给好友", ::share))
                }
                DetailMoreSheet(rows) { moreOpen = false }
            }

            commentsFor?.let { (card, episodeId) ->
                val dismiss = { commentsFor = null }
                if (commentsSheet != null) commentsSheet(card, episodeId, dismiss)
                else DetailCommentsSheet(vm, card, episodeId, commentLabel, dismiss)
            }
        }
    }
}

/** The tappable metadata line under the title (iOS `updateHeroMetadataAndActions`). */
internal fun detailHeroMeta(card: MediaCard, det: Detail?, season: DetailSeason?, episodeCount: Int, unit: String): List<String> {
    val followCount = (card.extra["followCount"] as? JsonPrimitive)?.longOrNull?.takeIf { it > 0 }
        ?.let { "${formatCountCN(it.coerceAtMost(Int.MAX_VALUE.toLong()).toInt())}追剧" }
    if (season != null) {
        val count = season.episodeCount.takeIf { it > 0 } ?: episodeCount.takeIf { it > 0 }
        return listOfNotNull(followCount.takeIf { season.current }, count?.let { "全 $it $unit" })
    }
    val count = maxOf(episodeCount, card.totalEpisodes).takeIf { it > 0 }
    return when (card.source) {
        Mode.FANQIE -> listOfNotNull(card.author.ifEmpty { null }, count?.let { "全 $it 章" }, if (card.episode > 1) "已读至第 ${card.episode} 章" else null)
        Mode.XIMALAYA -> listOfNotNull(card.author.ifEmpty { null }, count?.let { "全 $it 期" }, if (card.episode > 1) "已听至第 ${card.episode} 期" else null)
        else -> listOfNotNull(
            followCount,
            det?.year?.ifEmpty { null },
            when {
                count != null && count > 1 -> "全 $count $unit"
                card.durationSec > 0 -> formatTime(card.durationSec.toLong())
                else -> det?.area?.ifEmpty { null }
            },
        )
    }
}

@Composable
private fun DetailHeroStage(
    coverUrl: String,
    seed: String,
    height: Dp,
    canvas: Color,
    eyebrow: String,
    onStudio: (() -> Unit)?,
    followLabel: String?,
    followed: Boolean,
    onFollow: () -> Unit,
    title: String,
    score: String,
    metaParts: List<String>,
    commentLabel: String,
    onMeta: () -> Unit,
    primaryLabel: String,
    primaryIcon: ImageVector,
    primaryColor: Color,
    onPrimary: () -> Unit,
    circles: List<HeroCircle>,
) {
    Box(Modifier.fillMaxWidth().height(height)) {
        Crossfade(targetState = coverUrl to seed, animationSpec = tween(360), label = "heroArtwork") { (url, s) ->
            MediaArtworkView(url = url, seed = s, modifier = Modifier.fillMaxSize(), shape = RectangleShape)
        }
        Box(
            Modifier.fillMaxWidth().height(110.dp).background(
                Brush.verticalGradient(0f to Color(0x7A000000), 0.52f to Color(0x33000000), 1f to Color.Transparent),
            ),
        )
        Box(
            Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(240.dp).background(
                Brush.verticalGradient(
                    0f to canvas.copy(alpha = 0f),
                    0.22f to canvas.copy(alpha = 0.18f),
                    0.46f to canvas.copy(alpha = 0.52f),
                    0.70f to canvas.copy(alpha = 0.82f),
                    0.88f to canvas.copy(alpha = 0.96f),
                    1f to canvas,
                ),
            ),
        )
        Column(
            modifier = Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 20.dp, end = 20.dp, bottom = 16.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                PhoneText(
                    text = eyebrow,
                    modifier = Modifier
                        .weight(1f, fill = false)
                        .then(if (onStudio != null) Modifier.clickable(role = Role.Button, onClick = onStudio) else Modifier),
                    style = PhoneTypography.meta.copy(fontSize = 12.5.sp, fontWeight = FontWeight.Medium),
                    color = Color(0xB8FFFFFF),
                    maxLines = 1,
                )
                if (followLabel != null) {
                    PhoneText("·", style = PhoneTypography.meta.copy(fontSize = 12.5.sp), color = Color(0x6BFFFFFF))
                    PhoneText(
                        text = followLabel,
                        modifier = Modifier.clickable(role = Role.Button, onClick = onFollow).padding(horizontal = 2.dp),
                        style = PhoneTypography.meta.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                        color = if (followed) Color(0x8FFFFFFF) else Color.White,
                        maxLines = 1,
                    )
                }
            }
            Spacer(Modifier.height(6.dp))
            PhoneText(
                text = title,
                style = PhoneTypography.pageTitle.copy(fontSize = 25.sp, lineHeight = 31.sp, fontWeight = FontWeight.Bold),
                color = Color.White,
                maxLines = 2,
            )
            if (score.isNotEmpty() || metaParts.isNotEmpty()) {
                Spacer(Modifier.height(8.dp))
                Row(
                    modifier = Modifier
                        .clickable(role = Role.Button, onClickLabel = "查看全部$commentLabel", onClick = onMeta)
                        .padding(vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.5.dp),
                ) {
                    if (score.isNotEmpty()) {
                        PhoneIcon(PhoneIcons.StarFilled, null, Modifier.size(12.dp), tint = StarGold)
                        PhoneText(score, style = PhoneTypography.tabularMeta(13.sp, FontWeight.SemiBold), color = Color(0xF0FFFFFF), maxLines = 1)
                    }
                    val trailing = metaParts.joinToString("  ·  ")
                    if (trailing.isNotEmpty()) {
                        PhoneText(
                            text = if (score.isNotEmpty()) "  ·  $trailing" else trailing,
                            style = PhoneTypography.tabularMeta(13.sp),
                            color = Color(0xC7FFFFFF),
                            maxLines = 1,
                        )
                    }
                }
            }
            Spacer(Modifier.height(12.dp))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PhonePrimaryButton(
                    label = primaryLabel,
                    onClick = onPrimary,
                    modifier = Modifier.weight(1f),
                    accent = primaryColor,
                    onAccent = Color.White,
                    leadingIcon = primaryIcon,
                    height = 46.dp,
                )
                circles.forEach { c ->
                    PhoneIconButton(
                        icon = c.icon,
                        contentDescription = c.description,
                        onClick = c.onClick,
                        size = 46.dp,
                        iconSize = 20.dp,
                        containerColor = Color(0x24FFFFFF),
                        borderColor = Color(0x30FFFFFF),
                        tint = c.tint,
                    )
                }
            }
        }
    }
}

@Composable
private fun DetailNavBar(
    progress: Float,
    canvas: Color,
    title: String,
    commentLabel: String,
    onBack: () -> Unit,
    onComments: () -> Unit,
    onShare: () -> Unit,
    onMore: () -> Unit,
) {
    val circle = Color.Black.copy(alpha = 0.34f * (1f - progress))
    Box(Modifier.fillMaxWidth()) {
        Box(Modifier.matchParentSize().graphicsLayer { alpha = progress }.background(canvas.copy(alpha = 0.92f)))
        Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(0.5.dp).graphicsLayer { alpha = progress }.background(Color(0x1AFFFFFF)))
        Row(
            modifier = Modifier.fillMaxWidth().statusBarsPadding().height(52.dp).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            NavCircle(PhoneIcons.ArrowLeft, "返回", circle, onBack)
            Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                if (progress > 0.01f) {
                    PhoneText(
                        text = title,
                        modifier = Modifier.graphicsLayer {
                            alpha = progress
                            translationY = (1f - progress) * 4.dp.toPx()
                        },
                        style = PhoneTypography.label.copy(fontSize = 16.sp, fontWeight = FontWeight.SemiBold),
                        color = Color.White,
                        maxLines = 1,
                        textAlign = TextAlign.Center,
                    )
                }
            }
            NavCircle(PhoneIcons.Comment, commentLabel, circle, onComments)
            NavCircle(PhoneIcons.Share, "分享", circle, onShare)
            NavCircle(PhoneIcons.More, "更多选项", circle, onMore)
        }
    }
}

@Composable
private fun NavCircle(icon: ImageVector, description: String, container: Color, onClick: () -> Unit) {
    PhoneIconButton(
        icon = icon,
        contentDescription = description,
        onClick = onClick,
        size = 36.dp,
        iconSize = 18.dp,
        containerColor = container,
        borderColor = Color.Transparent,
        tint = Color.White,
    )
}

@Composable
private fun DetailStatusText(text: String) {
    PhoneText(
        text = text,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp),
        style = PhoneTypography.caption,
        color = Color(0x8FFFFFFF),
        textAlign = TextAlign.Center,
    )
}

@Composable
private fun DetailSectionHeader(title: String) {
    PhoneText(
        text = title,
        modifier = Modifier.padding(horizontal = 20.dp),
        style = PhoneTypography.sectionTitle.copy(fontSize = 17.sp),
        color = Color.White,
        maxLines = 1,
    )
}

@Composable
private fun SeasonTabs(
    seasons: List<DetailSeason>,
    activeId: String,
    glow: Color,
    caption: String,
    loadingLabel: String?,
    onSelect: (DetailSeason) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        LazyRow(horizontalArrangement = Arrangement.spacedBy(22.dp), contentPadding = PaddingValues(horizontal = 20.dp)) {
            items(seasons, key = { it.id }) { season ->
                val selected = season.id == activeId
                val indicator by animateFloatAsState(if (selected) 1f else 0f, tween(220), label = "seasonIndicator")
                Column(
                    modifier = Modifier
                        .semantics { this.selected = selected }
                        .clickable(role = Role.Tab) { onSelect(season) }
                        .padding(top = 4.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    PhoneText(
                        text = if (season.number > 0) "第 ${season.number} 季" else season.label,
                        style = PhoneTypography.label.copy(
                            fontSize = if (selected) 15.5.sp else 15.sp,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                        ),
                        color = if (selected) Color.White else Color(0x7AFFFFFF),
                        maxLines = 1,
                    )
                    Spacer(Modifier.height(8.dp))
                    Box(
                        Modifier
                            .width(22.dp)
                            .height(2.dp)
                            .graphicsLayer {
                                alpha = indicator
                                scaleX = 0.4f + 0.6f * indicator
                            }
                            .background(glow, CircleShape),
                    )
                }
            }
        }
        val line = loadingLabel?.let { "正在加载「$it」选集…" } ?: caption
        if (line.isNotEmpty()) {
            PhoneText(
                text = line,
                modifier = Modifier.padding(horizontal = 20.dp),
                style = PhoneTypography.caption,
                color = Color(0x99FFFFFF),
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun DetailInfo(synopsis: String, tags: List<String>, expanded: Boolean, onToggle: () -> Unit) {
    var overflow by remember(synopsis) { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (synopsis.isNotBlank()) {
            BasicText(
                text = synopsis,
                modifier = Modifier.clickable(role = Role.Button, onClick = onToggle),
                style = PhoneTypography.body.copy(fontSize = 14.sp, lineHeight = 22.sp, color = Color(0xC2FFFFFF)),
                maxLines = if (expanded) Int.MAX_VALUE else 3,
                overflow = TextOverflow.Ellipsis,
                onTextLayout = { if (!expanded) overflow = it.hasVisualOverflow },
            )
            if (overflow || expanded) {
                PhoneText(
                    text = if (expanded) "收起" else "展开",
                    modifier = Modifier.clickable(role = Role.Button, onClick = onToggle).padding(vertical = 2.dp),
                    style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium),
                    color = Color(0xDBFFFFFF),
                )
            }
        }
        if (tags.isNotEmpty()) {
            PhoneText(tags.joinToString(" · "), style = PhoneTypography.meta.copy(fontSize = 12.5.sp), color = Color(0x80FFFFFF), maxLines = 2)
        }
    }
}

@Composable
private fun PhoneEpisodeTile(
    episode: Episode,
    active: Boolean,
    theme: DetailMoodTheme,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val shape = RoundedCornerShape(MyDouyinRadius.tile)
    val watched = episode.watched && !active
    val bg = when {
        active -> theme.action.copy(alpha = 0.26f)
        watched -> theme.action.copy(alpha = 0.12f)
        else -> Color(0x0FFFFFFF)
    }
    val border = when {
        active -> theme.glow.copy(alpha = 0.72f)
        watched -> theme.glow.copy(alpha = 0.36f)
        else -> Color(0x0FFFFFFF)
    }
    val fullTitle = episode.title.ifEmpty { "第${episode.index + 1}集" }
    val badge = (episode.extra["badge"] as? JsonPrimitive)?.contentOrNull.orEmpty()
    Box(
        modifier = modifier
            .height(42.dp)
            .background(bg, shape)
            .border(if (active || watched) 1.dp else 0.5.dp, border, shape)
            .semantics {
                contentDescription = if (badge.isEmpty()) fullTitle else "$fullTitle，$badge"
                selected = active
                if (episode.watched) stateDescription = WATCHED_LABEL
            }
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PhoneText(
            text = compactEpisodeTileLabel(episode),
            modifier = Modifier.padding(horizontal = 4.dp),
            style = PhoneTypography.tabularMeta(14.sp, if (active) FontWeight.SemiBold else FontWeight.Medium),
            color = when {
                active -> Color.White
                watched -> theme.glow
                else -> Color(0xD6FFFFFF)
            },
            maxLines = 1,
        )
        if (badge.isNotEmpty()) {
            PhoneText(
                text = badge,
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .padding(2.dp)
                    .background(theme.action, RoundedCornerShape(4.dp))
                    .padding(horizontal = 3.dp),
                style = PhoneTypography.badge.copy(fontSize = 9.sp, lineHeight = 13.sp, fontWeight = FontWeight.Bold),
                color = Color.White,
                maxLines = 1,
            )
        }
    }
}

private fun compactEpisodeTileLabel(ep: Episode): String {
    val raw = ep.title.trim()
    if (raw.isEmpty()) return "${ep.index + 1}"
    val stripped = raw.removePrefix("第").removeSuffix("集").removeSuffix("期").trim()
    return if (stripped.isNotEmpty() && stripped.all { it.isDigit() }) stripped else raw
}

@Composable
private fun PhoneChapterRow(episode: Episode, active: Boolean, accent: Color, onClick: () -> Unit) {
    val shape = RoundedCornerShape(MyDouyinRadius.tile)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 20.dp)
            .background(if (active) accent.copy(alpha = 0.20f) else Color(0x14FFFFFF), shape)
            .border(1.dp, if (active) accent.copy(alpha = 0.50f) else Color(0x18FFFFFF), shape)
            .semantics { selected = active }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        PhoneText("${episode.index + 1}", style = PhoneTypography.tabularMeta(12.5.sp), color = if (active) accent else Color(0x8FFFFFFF), maxLines = 1)
        PhoneText(
            text = episode.title.ifEmpty { "第${episode.index + 1}章" },
            modifier = Modifier.weight(1f),
            style = PhoneTypography.body.copy(fontSize = 14.sp, fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal),
            color = Color(0xF0FFFFFF),
            maxLines = 2,
        )
        if (active) {
            PhoneText(
                text = "正在读",
                modifier = Modifier.background(accent.copy(alpha = 0.16f), CircleShape).padding(horizontal = 8.dp, vertical = 2.dp),
                style = PhoneTypography.badge,
                color = accent,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun CastShelf(title: String, members: List<CastMember>, onTap: (CastMember) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        DetailSectionHeader(title)
        LazyRow(horizontalArrangement = Arrangement.spacedBy(14.dp), contentPadding = PaddingValues(horizontal = 20.dp)) {
            itemsIndexed(members, key = { i, m -> "${m.name}:$i" }) { _, member ->
                Column(
                    modifier = Modifier
                        .width(68.dp)
                        .semantics(mergeDescendants = true) { contentDescription = "${member.name}，${member.role}" }
                        .clickable(role = Role.Button) { onTap(member) },
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    AvatarBadgeView(name = member.name, size = 54.dp, modifier = Modifier.border(0.5.dp, Color(0x29FFFFFF), CircleShape))
                    Spacer(Modifier.height(8.dp))
                    PhoneText(member.name, style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium), color = Color.White, maxLines = 1, textAlign = TextAlign.Center)
                    PhoneText(member.role, style = PhoneTypography.meta.copy(fontSize = 11.5.sp), color = Color(0x80FFFFFF), maxLines = 1, textAlign = TextAlign.Center)
                }
            }
        }
    }
}

@Composable
private fun RelatedShelf(
    title: String,
    items: List<ShelfItem>,
    unit: String,
    arcOf: (DetailSeason) -> String,
    onNovel: (MediaCard) -> Unit,
    onSeason: (DetailSeason) -> Unit,
    onRelated: (MediaCard) -> Unit,
    onRelatedLong: (MediaCard, Int) -> Unit,
) {
    val coverUrl = LocalCoverUrl.current
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        DetailSectionHeader(title)
        LazyRow(horizontalArrangement = Arrangement.spacedBy(12.dp), contentPadding = PaddingValues(horizontal = 20.dp)) {
            itemsIndexed(items, key = { i, item ->
                when (item) {
                    is ShelfItem.Novel -> "novel:${item.card.id}"
                    is ShelfItem.Season -> "season:${item.season.id}"
                    is ShelfItem.Related -> "rel:${item.card.source.id}:${item.card.id}:$i"
                }
            }) { i, item ->
                when (item) {
                    is ShelfItem.Novel -> RelatedPosterTile(
                        url = coverUrl(item.card), seed = "${item.card.source.id}/${item.card.id}", title = item.card.title,
                        subtitle = item.card.author, badge = "原著小说", badgeFill = Color(0xFFE7AD3E), badgeInk = Color(0xFF1E1404),
                        book = true, onClick = { onNovel(item.card) },
                    )
                    is ShelfItem.Season -> RelatedPosterTile(
                        url = coverUrl(item.season.card), seed = "${item.season.card.source.id}/${item.season.id}", title = arcOf(item.season),
                        subtitle = item.season.episodeCount.takeIf { it > 0 }?.let { "全 $it $unit" } ?: item.season.statusText,
                        badge = if (item.season.number > 0) "第 ${item.season.number} 季" else item.season.label,
                        badgeFill = Color(0x9E000000), badgeInk = Color.White, book = false, onClick = { onSeason(item.season) },
                    )
                    is ShelfItem.Related -> RelatedPosterTile(
                        url = coverUrl(item.card), seed = "${item.card.source.id}/${item.card.id}", title = item.card.title,
                        subtitle = item.card.author.ifEmpty { item.card.subtitle }, badge = item.card.score.takeIf { it.isNotEmpty() }?.let { "${it}分" },
                        badgeFill = Color(0x99000000), badgeInk = Color(0xFFFFD26A), book = item.card.source == Mode.FANQIE,
                        onClick = { onRelated(item.card) }, onLongClick = { onRelatedLong(item.card, i) },
                    )
                }
            }
        }
    }
}

@Composable
private fun RelatedPosterTile(
    url: String,
    seed: String,
    title: String,
    subtitle: String,
    badge: String?,
    badgeFill: Color,
    badgeInk: Color,
    book: Boolean,
    onClick: () -> Unit,
    onLongClick: (() -> Unit)? = null,
) {
    Column(
        modifier = Modifier
            .width(98.dp)
            .combinedClickable(role = Role.Button, onClick = onClick, onLongClick = onLongClick),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        MediaArtworkView(
            url = url,
            seed = seed,
            title = title,
            modifier = Modifier.fillMaxWidth().height(138.dp).border(0.5.dp, Color(0x1AFFFFFF), RoundedCornerShape(11.dp)),
            shape = RoundedCornerShape(11.dp),
            showBookSpine = book,
            topEnd = badge?.let { text ->
                {
                    PhoneText(
                        text = text,
                        modifier = Modifier.background(badgeFill, RoundedCornerShape(5.dp)).padding(horizontal = 5.5.dp, vertical = 2.5.dp),
                        style = PhoneTypography.badge.copy(fontSize = 10.sp, fontWeight = FontWeight.Bold),
                        color = badgeInk,
                        maxLines = 1,
                    )
                }
            },
        )
        Column {
            PhoneText(title, style = PhoneTypography.caption.copy(fontSize = 12.5.sp, fontWeight = FontWeight.Medium), color = Color(0xE6FFFFFF), maxLines = 2)
            if (subtitle.isNotEmpty()) PhoneText(subtitle, style = PhoneTypography.meta.copy(fontSize = 11.sp), color = Color(0x80FFFFFF), maxLines = 1)
        }
    }
}

@Composable
private fun BottomCommentsRow(label: String, count: String?, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp)) {
        Box(Modifier.fillMaxWidth().height(0.5.dp).background(Color(0x1AFFFFFF)))
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(54.dp)
                .clickable(role = Role.Button, onClick = onClick),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PhoneIcon(PhoneIcons.Comment, null, Modifier.size(15.dp), tint = Color(0x8FFFFFFF))
            PhoneText(label, modifier = Modifier.weight(1f), style = PhoneTypography.label.copy(fontSize = 14.5.sp), color = Color(0xDBFFFFFF), maxLines = 1)
            if (count != null) PhoneText(count, style = PhoneTypography.tabularMeta(13.sp, FontWeight.Normal), color = Color(0x73FFFFFF), maxLines = 1)
            PhoneIcon(PhoneIcons.ChevronRight, null, Modifier.size(13.dp), tint = Color(0x5CFFFFFF))
        }
    }
}

@Composable
private fun DetailMoreSheet(rows: List<MoreRow>, onDismiss: () -> Unit) {
    val tokens = MyDouyinColors.current
    PhoneBottomSheet(onDismiss = onDismiss) {
        rows.forEach { row ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(role = Role.Button) { dismiss(row.onClick) }
                    .padding(horizontal = 20.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                PhoneIcon(row.icon, null, Modifier.size(20.dp), tint = tokens.textPrimary)
                PhoneText(row.label, style = PhoneTypography.label.copy(fontSize = 15.sp), color = tokens.textPrimary, maxLines = 1)
            }
        }
        Spacer(Modifier.height(12.dp))
    }
}

/** First page of comments until the comments wave's sheet is passed in as `commentsSheet`. */
@Composable
private fun DetailCommentsSheet(vm: AppViewModel, card: MediaCard, episodeId: String?, label: String, onDismiss: () -> Unit) {
    val tokens = MyDouyinColors.current
    val target = detailCommentTargetId(card, episodeId)
    val result by produceState<Result<CommentPage>?>(null, card.source, target) {
        val client = vm.client
        value = if (client == null) Result.failure(IllegalStateException("核心尚未就绪")) else runCatching { client.comments(card.source, target) }
    }
    PhoneBottomSheet(onDismiss = onDismiss, detent = 0.72f) {
        val page = result?.getOrNull()
        PhoneText(
            text = if (page != null && page.total > 0) "$label · ${page.total}" else label,
            modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
            style = PhoneTypography.sheetTitle.copy(fontSize = 17.sp),
            color = tokens.textPrimary,
        )
        val status = when {
            result == null -> "加载中…"
            result?.isFailure == true -> "加载失败：${(result?.exceptionOrNull() as? CoreException)?.detail?.message ?: result?.exceptionOrNull()?.message.orEmpty()}"
            page?.items.isNullOrEmpty() -> "还没有$label"
            else -> null
        }
        if (status != null) {
            PhoneText(status, Modifier.fillMaxWidth().padding(24.dp), style = PhoneTypography.caption, color = tokens.textSecondary, textAlign = TextAlign.Center)
        } else {
            LazyColumn(Modifier.weight(1f), contentPadding = PaddingValues(horizontal = 20.dp, vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                items(page!!.items, key = { it.id }) { comment ->
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        AvatarBadgeView(name = comment.author, url = vm.imageUrl(comment.avatar, card.source), size = 32.dp)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                            PhoneText(comment.author, style = PhoneTypography.meta.copy(fontSize = 12.5.sp), color = tokens.textSecondary, maxLines = 1)
                            PhoneText(comment.text, style = PhoneTypography.body.copy(fontSize = 14.5.sp), color = tokens.textPrimary)
                            val meta = listOf(comment.timeText, comment.location).filter { it.isNotEmpty() }.joinToString(" · ")
                            if (meta.isNotEmpty()) PhoneText(meta, style = PhoneTypography.meta, color = tokens.textTertiary, maxLines = 1)
                        }
                    }
                }
            }
        }
    }
}

/** Bili's 合集 route (#699): it gets its own section, so the 线路 chips and 选集 keep only the 分P. */
private fun biliCollectionRoute(card: MediaCard, det: Detail): Route? =
    det.routes.firstOrNull { it.id == "season" && it.episodes.size > 1 }?.takeIf { card.source == Mode.BILI }

/** 合集 · title · count, then every video in it, the one on this page marked and scrolled into view. */
@Composable
private fun BiliCollectionSection(route: Route, playingId: String, accent: Color, onPlay: (Episode) -> Unit) {
    val playing = route.episodes.indexOfFirst { it.id == playingId }
    val list = rememberLazyListState(initialFirstVisibleItemIndex = playing.coerceAtLeast(0))
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        val title = route.name.removePrefix("合集·").takeIf { it != route.name && it.isNotBlank() }
        DetailSectionHeader(listOfNotNull("合集", title, "共 ${route.episodes.size} 个").joinToString(" · "))
        LazyRow(state = list, horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(horizontal = 20.dp)) {
            itemsIndexed(route.episodes, key = { i, ep -> "collection:${ep.id}:$i" }) { i, ep ->
                val here = i == playing
                val shape = RoundedCornerShape(MyDouyinRadius.tile)
                Column(
                    Modifier
                        .width(168.dp)
                        .background(if (here) accent.copy(alpha = 0.24f) else Color(0x14FFFFFF), shape)
                        .border(1.dp, if (here) accent.copy(alpha = 0.72f) else Color(0x1EFFFFFF), shape)
                        .semantics { selected = here }
                        .clickable(role = Role.Button) { onPlay(ep) }
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    PhoneText(
                        text = if (here) "${i + 1} · 正在看" else "${i + 1}",
                        style = PhoneTypography.meta.copy(fontSize = 11.sp),
                        color = if (here) accent else Color(0x8FFFFFFF),
                        maxLines = 1,
                    )
                    PhoneText(
                        text = ep.title.ifEmpty { "第${i + 1}个" },
                        style = PhoneTypography.caption.copy(fontSize = 13.sp, fontWeight = if (here) FontWeight.SemiBold else FontWeight.Normal),
                        color = Color(0xF0FFFFFF),
                        maxLines = 2,
                    )
                }
            }
        }
    }
}
