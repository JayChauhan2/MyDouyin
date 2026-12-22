package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.phone.CommentScope
import dev.margbug.mydouyin.tv.ui.phone.CommentTarget
import dev.margbug.mydouyin.tv.ui.phone.CommentsController
import dev.margbug.mydouyin.tv.ui.phone.PhoneCommentsSheet
import dev.margbug.mydouyin.tv.ui.phone.PhoneDetailScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneZhihuDetailScreen
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims

const val EPISODES_PER_GROUP = 30

internal data class DetailEpisodeGroup(
    val label: String,
    val episodes: List<Episode>,
)

/**
 * Splits [episodes] into range buckets of [perGroup]. When [reversed] is true, both the bucket
 * order and the episodes inside each bucket are reversed while preserving every [Episode.index]
 * and [Episode.id] untouched.
 */
internal fun buildDetailEpisodeGroups(
    episodes: List<Episode>,
    reversed: Boolean,
    perGroup: Int = EPISODES_PER_GROUP,
): List<DetailEpisodeGroup> {
    if (episodes.isEmpty() || perGroup <= 0) return emptyList()
    val count = (episodes.size + perGroup - 1) / perGroup
    return List(count) { g ->
        val origGroup = if (reversed) count - 1 - g else g
        val start = origGroup * perGroup
        val end = minOf(episodes.size - 1, start + perGroup - 1)
        val slice = episodes.subList(start, end + 1)
        if (reversed) {
            DetailEpisodeGroup(label = "${end + 1}-${start + 1}", episodes = slice.asReversed())
        } else {
            DetailEpisodeGroup(label = "${start + 1}-${end + 1}", episodes = slice)
        }
    }
}

/** Rich detail: resume CTA, routes, grouped episodes and related titles. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DetailScreen(vm: AppViewModel, blocked: Boolean) {
    val ui = vm.detail ?: return
    val isTv = LocalIsTv.current
    var episodesReversed by rememberSaveable(ui.card.source.id, ui.card.id, ui.routeId) { mutableStateOf(false) }
    if (!isTv) {
        if (vm.isFeedLayoutMode(ui.card.source)) {
            PhoneZhihuDetailScreen(vm = vm, ui = ui, blocked = blocked)
            return
        }
        // A phone keeps the phone page in landscape too; only a tablet gets the wide layout.
        if (LocalTouchLayout.current == TouchLayout.Phone) {
            PhoneDetailScreen(
                vm = vm,
                ui = ui,
                blocked = blocked,
                episodesReversed = episodesReversed,
                onToggleEpisodeOrder = {
                    episodesReversed = !episodesReversed
                    vm.selectEpisodeGroup(0)
                },
                commentsSheet = { card, epId, onDismiss ->
                    val core = vm.client
                    if (core == null) {
                        LaunchedEffect(Unit) {
                            vm.showToast("评论暂不可用")
                            onDismiss()
                        }
                    } else {
                        val scope = rememberCoroutineScope()
                        val epNum = remember(ui.load.valueOrNull, epId) {
                            val eps = ui.load.valueOrNull?.routes?.flatMap { it.episodes }.orEmpty()
                            val idx = epId?.let { id -> eps.indexOfFirst { it.id == id } } ?: -1
                            if (idx >= 0) idx + 1 else 0
                        }
                        val target = remember(card.source, card.id, epId, epNum) {
                            CommentTarget(
                                mode = card.source,
                                itemId = card.id,
                                episodeId = epId.orEmpty(),
                                episodeNumber = epNum,
                            )
                        }
                        val controller = remember(target, core) {
                            CommentsController(
                                core = core,
                                scope = scope,
                                target = target,
                                initialScope = CommentScope.SERIES,
                                onMessage = { vm.showToast(it) },
                            )
                        }
                        PhoneCommentsSheet(controller, core, vm::startVerification, onDismiss = onDismiss)
                    }
                },
            )
            return
        }
        WideDetailScreen(vm, ui, blocked, isTv = false, episodesReversed) {
            episodesReversed = !episodesReversed
            vm.selectEpisodeGroup(0)
        }
        return
    }
    WideDetailScreen(vm, ui, blocked, isTv = true, episodesReversed) {
        episodesReversed = !episodesReversed
        vm.selectEpisodeGroup(0)
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun WideDetailScreen(
    vm: AppViewModel,
    ui: DetailUi,
    blocked: Boolean,
    isTv: Boolean,
    episodesReversed: Boolean,
    onToggleEpisodeOrder: () -> Unit,
) {
    val det = ui.load.valueOrNull
    val card = det?.card ?: ui.card
    val play = remember { FocusRequester() }
    val ground = TvColors.ground
    Box(
        Modifier
            .fillMaxSize()
            .background(ground)
            .focusProperties { onEnter = { if (blocked) cancelFocusChange() } }
            .focusGroup(),
    ) {
        Cover(LocalCoverUrl.current(card), Modifier.fillMaxWidth(0.62f).fillMaxHeight(0.75f).align(Alignment.TopEnd), alpha = if (TvColors.isDark) 0.5f else 0.26f)
        Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(0.3f to ground, 0.75f to ground.copy(alpha = 0.5f), 1f to Color.Transparent)))
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0.45f to Color.Transparent, 0.8f to ground)))
        CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
            LazyColumn(
                modifier = if (isTv) Modifier.fillMaxSize().padding(start = TvDims.overscanH + 24.dp, end = TvDims.overscanH)
                else Modifier.fillMaxSize().safeDrawingPadding().padding(horizontal = 16.dp),
                contentPadding = PaddingValues(top = if (isTv) TvDims.overscanV + 24.dp else 8.dp, bottom = if (isTv) 120.dp else 20.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                if (!isTv) item("back") {
                    PillButton("返回", { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }, leading = Glyph.Back)
                }
                item("head") {
                    Column(Modifier.width(560.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(card.title, style = MaterialTheme.typography.displaySmall, color = TvColors.text, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        val meta = listOfNotNull(
                            card.author.takeIf { (card.source == Mode.FANQIE || card.source == Mode.XIMALAYA || vm.isComicMode(card.source)) && it.isNotEmpty() },
                            card.score.takeIf { it.isNotEmpty() }?.let { "评分 $it" },
                            det?.year?.takeIf { it.isNotEmpty() },
                            det?.area?.takeIf { it.isNotEmpty() },
                            card.badge.takeIf { it.isNotEmpty() },
                        ) + det?.tags.orEmpty().take(4)
                        if (meta.isNotEmpty()) Text(meta.joinToString("  ·  "), style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                        if (det != null && det.description.isNotEmpty()) {
                            Text(det.description, style = MaterialTheme.typography.bodyMedium, color = TvColors.text, maxLines = 4, overflow = TextOverflow.Ellipsis)
                        }
                        if (det != null && det.actors.isNotEmpty()) {
                            val roleLabel = when {
                                card.source == Mode.XIMALAYA -> "主播："
                                vm.isComicMode(card.source) -> "作者："
                                else -> "主演："
                            }
                            Text(roleLabel + det.actors.take(6).joinToString(" / "), style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 1)
                        }
                    }
                }
                when (val load = ui.load) {
                    Load.Loading -> item("loading") { StatusMessage("加载详情…") }
                    is Load.Failed -> item("error") { ErrorPane(vm, load.error, autoFocus = true) { vm.openDetail(ui.card) } }
                    is Load.Ready -> detailBody(
                        vm = vm,
                        ui = ui,
                        det = load.value,
                        play = play,
                        isTv = isTv,
                        episodesReversed = episodesReversed,
                        onToggleEpisodeOrder = onToggleEpisodeOrder,
                    )
                }
            }
        }
    }
    if (isTv) LaunchedEffect(det != null, blocked) {
        if (det != null && !blocked) {
            withFrameNanos { }
            runCatching { play.requestFocus() }
        }
    }
}

private fun androidx.compose.foundation.lazy.LazyListScope.detailBody(
    vm: AppViewModel,
    ui: DetailUi,
    det: Detail,
    play: FocusRequester,
    isTv: Boolean,
    episodesReversed: Boolean,
    onToggleEpisodeOrder: () -> Unit,
) {
    val route = det.routes.firstOrNull { it.id == ui.routeId } ?: det.routes.firstOrNull()
    val episodes = route?.episodes.orEmpty()
    val resumeEp = episodes.firstOrNull { it.index == det.resumeEpisodeIndex }
    val card = det.card ?: ui.card
    val source = card.source
    val collection = card.isCollection && episodes.size > 1
    // A book (MyFanqie) or comic reads its chapters; it has been read when the core names a resume route.
    val comic = vm.isComicMode(source)
    val book = source == Mode.FANQIE || comic
    val audio = source == Mode.XIMALAYA
    val canResume = resumeEp != null && if (book) det.resumeRouteId.isNotEmpty() || det.resumeEpisodeIndex > 0 else det.resumePositionSec > 0
    item("actions") {
        val modifier = if (LocalIsTv.current) Modifier.focusRestorer() else Modifier.horizontalScroll(rememberScrollState())
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = modifier) {
            PillButton(
                when {
                    book && canResume -> "继续阅读 ${resumeEp.title}"
                    book -> "开始阅读"
                    collection && canResume -> "继续播放 第${resumeEp.index + 1}集 ${formatTime(det.resumePositionSec.toLong())}"
                    collection && det.resumeEpisodeIndex > 0 -> "从第${det.resumeEpisodeIndex + 1}集连播"
                    collection -> "全部播放"
                    canResume -> "继续播放 ${resumeEp.title.ifEmpty { "第${resumeEp.index + 1}集" }} ${formatTime(det.resumePositionSec.toLong())}"
                    audio && resumeEp != null && det.resumeEpisodeIndex > 0 -> "播放 ${resumeEp.title.ifEmpty { "第${resumeEp.index + 1}集" }}"
                    else -> "播放"
                },
                { vm.playFromDetail(resumeEp?.index ?: episodes.firstOrNull()?.index ?: 0, resume = canResume) },
                Modifier.focusRequester(play),
                selected = true,
                leading = Glyph.Play,
            )
            if (collection && (canResume || det.resumeEpisodeIndex > 0)) {
                PillButton("从头全部播放", { vm.playFromDetail(episodes.first().index, resume = false) })
            } else if (canResume) {
                PillButton(if (book) "从第一章读" else "从头播放", { vm.playFromDetail(episodes.firstOrNull()?.index ?: 0, resume = false) })
            }
            if (det.canCollect) {
                val label = when {
                    book -> if (det.collected) "已在书架" else "加入书架"
                    audio -> if (det.collected) "已订阅" else "订阅"
                    else -> if (det.collected) "已收藏" else "收藏"
                }
                PillButton(label, { vm.toggleDetailAction(InteractAction.COLLECT) }, selected = det.collected, leading = if (det.collected) Glyph.Star else Glyph.StarOutline)
            }
            if (card.cover.isNotBlank()) {
                PillButton("下载封面", { vm.downloadCover(vm.coverUrl(card)) }, leading = Glyph.Download)
            }
            if (det.canFollow) {
                val followText = if (source == Mode.LIVE) {
                    if (det.followed) "已关注" else "关注主播"
                } else {
                    if (det.followed) "已追" else "追剧"
                }
                PillButton(followText, { vm.toggleDetailAction(InteractAction.FOLLOW) }, selected = det.followed)
            }
        }
    }
            if (det.routes.size > 1) {
        item("routes") {
            Column {
                SectionTitle(when {
                    audio -> "选集区间"
                    comic -> "分卷 / 分组"
                    else -> "线路"
                })
                LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp), contentPadding = PaddingValues(4.dp), modifier = Modifier.focusRestorer()) {
                    itemsIndexed(det.routes, key = { i, r -> "${r.id}:$i" }) { _, r ->
                        PillButton("${r.name.ifEmpty { r.id }} (${r.episodes.size})", { vm.selectRoute(r.id) }, selected = r.id == route?.id)
                    }
                }
            }
        }
    }
    if (episodes.size > 1) {
        val episodeGroups = buildDetailEpisodeGroups(episodes, reversed = episodesReversed)
        val safeGroup = ui.group.coerceIn(0, (episodeGroups.size - 1).coerceAtLeast(0))
        val shown = episodeGroups.getOrNull(safeGroup)?.episodes.orEmpty()
        item("episodes_head") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(bottom = 2.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        when {
                            comic -> "目录 · 共 ${episodes.size} 话"
                            book -> "目录 · 共 ${episodes.size} 章"
                            else -> "选集 · 共 ${episodes.size} 集"
                        },
                        style = MaterialTheme.typography.titleLarge,
                        color = TvColors.text,
                    )
                    PillButton(
                        text = if (episodesReversed) "倒序" else "正序",
                        onClick = onToggleEpisodeOrder,
                        selected = episodesReversed,
                    )
                }
                if (episodeGroups.size > 1) {
                    val groupRowState = rememberLazyListState()
                    LaunchedEffect(safeGroup, episodeGroups.size, episodesReversed) {
                        if (safeGroup in episodeGroups.indices) groupRowState.scrollToItem(safeGroup)
                    }
                    LazyRow(
                        state = groupRowState,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        contentPadding = PaddingValues(4.dp),
                        modifier = Modifier.focusRestorer(),
                    ) {
                        itemsIndexed(episodeGroups, key = { i, g -> "${g.label}:$i" }) { g, group ->
                            PillButton(group.label, { vm.selectEpisodeGroup(g) }, selected = g == safeGroup)
                        }
                    }
                }
                if (isTv || !book) {
                    val episodeRowState = rememberLazyListState()
                    LaunchedEffect(safeGroup, episodesReversed, ui.routeId) {
                        episodeRowState.scrollToItem(0)
                    }
                    LazyRow(
                        state = episodeRowState,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        contentPadding = PaddingValues(4.dp),
                        modifier = Modifier.focusRestorer(),
                    ) {
                        itemsIndexed(shown, key = { i, e -> "${e.index}:${e.id}:$i" }) { _, ep ->
                            val here = canResume && ep.index == det.resumeEpisodeIndex
                            PillButton(
                                ep.title.ifEmpty { "第${ep.index + 1}集" },
                                { vm.playFromDetail(ep.index, resume = source == Mode.HONGGUO || here) },
                                selected = here,
                                watched = ep.watched,
                            )
                        }
                    }
                }
            }
        }
        if (!isTv && book) {
            itemsIndexed(shown, key = { i, e -> "book_ch:${e.index}:$i" }) { _, ep ->
                val here = canResume && ep.index == det.resumeEpisodeIndex
                val accent = LocalAccent.current
                TvSurface(
                    onClick = { vm.playFromDetail(ep.index, resume = here) },
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(10.dp),
                    container = if (here) accent.copy(alpha = 0.24f) else TvColors.surface.copy(alpha = 0.85f),
                    focusedContainer = if (here) accent.copy(alpha = 0.44f) else TvColors.focusFill,
                ) {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            "${ep.index + 1}",
                            style = MaterialTheme.typography.labelMedium,
                            color = if (here) accent else TvColors.textDim,
                            maxLines = 1,
                        )
                        Text(
                            ep.title.ifEmpty { "第${ep.index + 1}章" },
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = if (here) FontWeight.SemiBold else FontWeight.Normal,
                            color = TvColors.text,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        if (here) {
                            Text(
                                "正在读",
                                style = MaterialTheme.typography.labelSmall,
                                color = accent,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }
        }
    }
    if (det.related.isNotEmpty()) {
        item("related") {
            Column {
                SectionTitle(if (source == Mode.HONGGUO) "相关作品" else "相关推荐")
                LazyRow(
                    horizontalArrangement = Arrangement.spacedBy(16.dp),
                    contentPadding = PaddingValues(vertical = 10.dp, horizontal = 6.dp),
                    modifier = Modifier.onFocusChanged {
                        if (!it.hasFocus && (vm.focusedTarget as? FocusedTarget.Card)?.list === det.related) {
                            vm.onNonCardContentFocused()
                        }
                    }.focusRestorer(),
                ) {
                    itemsIndexed(det.related, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, c ->
                        val key = "related/${c.id}/$i"
                        MediaCardView(
                            c, if (c.aspect == Aspect.LANDSCAPE) Aspect.LANDSCAPE else Aspect.POSTER,
                            onClick = { vm.openDetail(c) },
                            onLongClick = { vm.openCardMenu(c, key, det.related, null) },
                            onFocused = { vm.onCardFocused(c, key, det.related) },
                        )
                    }
                }
            }
        }
    }
}
