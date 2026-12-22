package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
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
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isPhotoNote
import dev.margbug.mydouyin.tv.core.isHongguoReservation
import dev.margbug.mydouyin.tv.core.hongguoReservationOnline
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.openActionFor
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CompactTouchWidth
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalTouchLayout
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.TouchLayout
import dev.margbug.mydouyin.tv.ui.canShowDouyinDislike
import dev.margbug.mydouyin.tv.ui.cardSupportsCreatorMenu
import dev.margbug.mydouyin.tv.ui.cardSupportsDetailMenu
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics
import dev.margbug.mydouyin.tv.ui.gridEmptyState
import dev.margbug.mydouyin.tv.ui.modeSearchButtonLabel
import dev.margbug.mydouyin.tv.ui.modeSupportsSearch
import dev.margbug.mydouyin.tv.ui.reservationOnly
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlin.math.abs

/**
 * Swipe channels (Douyin 推荐, TikTok For You, Hongguo 刷剧) play full screen; every other channel is editorial
 * (iOS `isImmersiveSwipe`). The core lists Hongguo's 刷剧 as `recommend`, short_feed (#935); before that it
 * was a grid the phone swiped all the same (#896).
 */
internal fun ChannelTab.isImmersiveSwipe(mode: Mode): Boolean =
    kind == ChannelKind.SHORT_FEED || (mode == Mode.HONGGUO && id == "recommend")

/** The blocks one editorial channel stacks top to bottom (iOS `BrowseSection`). */
internal sealed interface PhoneBrowseSection {
    data class Hero(val items: List<MediaCard>) : PhoneBrowseSection
    data object Resume : PhoneBrowseSection
    data class Top10(val title: String, val items: List<MediaCard>) : PhoneBrowseSection
    data class Rail(val shelf: Shelf) : PhoneBrowseSection
    data class MultiLive(val rooms: List<MediaCard>) : PhoneBrowseSection
    data class Grid(val title: String?, val style: PhoneCardStyle, val items: List<MediaCard>) : PhoneBrowseSection
}

/**
 * Netflix-style composition of one feed page per mode (iOS `editorialSections`). Only the primary
 * (first non-swipe) tab opens on a banner and the resume strip; banner and Top 10 cards leave the
 * grid so nothing shows twice. [firstPageCount] is how many cards the first page brought: the
 * Top 10 rail is decided on it, so later pages never reshuffle the rail.
 */
internal fun phoneBrowseSections(
    mode: Mode,
    tab: ChannelTab,
    channels: List<ChannelTab>,
    page: FeedPage,
    firstPageCount: Int,
    hongguoList: Boolean,
): List<PhoneBrowseSection> {
    val result = mutableListOf<PhoneBrowseSection>()
    var items = page.items.filterNot { it.isUserCard }
    val primary = channels.firstOrNull { !it.isImmersiveSwipe(mode) }?.id == tab.id

    fun hero(limit: Int) {
        // The banner is for discovery: never over a personal list.
        if (!primary || tab.kind == ChannelKind.MINE || tab.id == "track" || tab.id == "mine") return
        val seen = HashSet<String>()
        val picked = (listOfNotNull(page.hero) + items).filter { seen.add("${it.source.id}-${it.id}") }.take(limit)
        if (picked.isEmpty()) return
        result += PhoneBrowseSection.Hero(picked)
        val shown = picked.mapTo(HashSet()) { it.id }
        items = items.filterNot { it.id in shown }
    }
    fun resume() {
        if (primary && tab.kind != ChannelKind.LIVE && tab.id != "rank" && tab.id != "track") result += PhoneBrowseSection.Resume
    }
    fun shelves() {
        page.shelves.filter { it.items.isNotEmpty() }.forEach { result += PhoneBrowseSection.Rail(it) }
    }
    fun top10(title: String, byScore: Boolean = false) {
        val firstPage = firstPageCount - (page.items.size - items.size)
        if (firstPage <= 10) return
        val head = items.take(firstPage)
        val top = (if (byScore) head.sortedWith(compareByDescending<MediaCard> { it.score.toDoubleOrNull() ?: 0.0 }.thenBy { it.id }) else head).take(10)
        result += PhoneBrowseSection.Top10(title, top)
        val shown = top.mapTo(HashSet()) { it.id }
        items = items.filterNot { it.id in shown }
    }
    fun grid(title: String?, style: PhoneCardStyle) {
        if (items.isNotEmpty()) result += PhoneBrowseSection.Grid(title, style, items)
    }

    // A swipe channel shown as cards (before the embedded swipe feed takes it over) is just its cards.
    if (tab.isImmersiveSwipe(mode)) {
        shelves()
        val landscape = items.isNotEmpty() && items.all { it.aspect == Aspect.LANDSCAPE }
        grid(null, if (landscape) PhoneCardStyle.LANDSCAPE else phoneCardStyleFor(mode, hongguoList, items.firstOrNull()))
        return result
    }
    if (tab.kind == ChannelKind.LIVE || mode == Mode.LIVE) {
        hero(if (tab.kind == ChannelKind.LIVE) 3 else 4)
        if (items.isNotEmpty()) result += PhoneBrowseSection.MultiLive(items)
        shelves()
        grid("全部直播间", PhoneCardStyle.LIVE_ROOM)
        return result
    }
    when (mode) {
        Mode.HONGGUO -> {
            hero(4)
            resume()
            if (tab.id != "track") top10(if (tab.id == "rank") "Top 10 飙升热榜" else "Top 10 热播榜")
            shelves()
            val title = when (tab.id) {
                "rank" -> "完整榜单"
                "track" -> "我的追剧单"
                else -> "全部剧场"
            }
            grid(title, if (hongguoList) PhoneCardStyle.HONGGUO_ROW else PhoneCardStyle.DRAMA_POSTER)
        }
        Mode.BILI -> {
            hero(4); resume(); shelves()
            grid(null, PhoneCardStyle.LANDSCAPE)
        }
        Mode.YOUTUBE -> {
            if (page.hero != null) hero(4)
            resume(); shelves()
            grid(null, PhoneCardStyle.LANDSCAPE)
        }
        Mode.RENREN, Mode.TVBOX, Mode.DONGPIAN -> {
            hero(4); resume()
            if (tab.id != "mine") top10(if (mode == Mode.RENREN) "Top 10 口碑热播" else "Top 10 热播片单", byScore = true)
            shelves()
            grid("全部片单", PhoneCardStyle.DRAMA_POSTER)
        }
        Mode.DOUYIN, Mode.TIKTOK -> {
            if (page.hero != null) hero(4)
            resume(); shelves()
            val landscape = items.isNotEmpty() && items.all { it.aspect == Aspect.LANDSCAPE }
            grid(tab.title, if (landscape) PhoneCardStyle.LANDSCAPE else PhoneCardStyle.SHORT_VIDEO)
        }
        Mode.FANQIE -> {
            hero(4); resume(); shelves()
            grid(tab.title, PhoneCardStyle.BOOK_ROW)
        }
        Mode.XIMALAYA -> {
            hero(4); resume(); shelves()
            grid(tab.title, PhoneCardStyle.AUDIO_ROW)
        }
        else -> {
            hero(4); resume()
            // Avoid duplicating a single synthetic explore shelf that mirrors page.items.
            val syntheticSingleShelf = page.items.isNotEmpty() &&
                page.shelves.size == 1 &&
                page.shelves[0].items.map { it.id } == page.items.map { it.id }
            if (!syntheticSingleShelf) shelves()
            grid(tab.title, phoneCardStyleFor(mode, hongguoList, items.firstOrNull()))
        }
    }
    return result
}

/**
 * Where tab screens put their sheets: [AppRoot] draws [sheet] above the shell, so the floating
 * dock (drawn over tab content) never covers a sheet's bottom rows.
 */
internal class PhoneSheetHost {
    var sheet by mutableStateOf<(@Composable () -> Unit)?>(null)
}

internal val LocalPhoneSheetHost = staticCompositionLocalOf<PhoneSheetHost?> { null }

/** Shows [content] in the root sheet host while this is composed (inline when there is no host). */
@Composable
internal fun PhoneRootSheet(content: @Composable () -> Unit) {
    val host = LocalPhoneSheetHost.current ?: return content()
    val latest by rememberUpdatedState(content)
    DisposableEffect(host) {
        val entry: @Composable () -> Unit = { latest() }
        host.sheet = entry
        onDispose { if (host.sheet === entry) host.sheet = null }
    }
}

/** A long-pressed card and the list and feed it came from. */
internal data class CardMenuTarget(val card: MediaCard, val list: List<MediaCard>, val feedKey: String?)

/**
 * The 发现 tab on phones and tablets (iOS `BrowseViewController`): the active channel as editorial
 * sections, MyTV's sources, drives and live groups, and, when [embeddedShortFeed] is given, the
 * full-screen swipe feed for 推荐 / For You / 刷剧 under the shell's dark floating header.
 */
@Composable
internal fun PhoneBrowseScreen(
    vm: AppViewModel,
    embeddedShortFeed: (@Composable (Mode, List<MediaCard>) -> Unit)? = null,
) {
    val tablet = LocalTouchLayout.current == TouchLayout.Tablet
    val channels = vm.channels
    val tab = vm.currentChannel()
    val immersive = embeddedShortFeed != null && tab?.isImmersiveSwipe(vm.mode) == true && !vm.showsDouyinRecommendGrid(tab.id)
    DisposableEffect(immersive) {
        vm.immersiveBrowseChrome = immersive
        onDispose { vm.immersiveBrowseChrome = false }
    }
    Column(Modifier.fillMaxSize()) {
        if (tablet && !(immersive && vm.cleanScreenChromeHidden)) TabletChannelStrip(vm)
        val body: @Composable () -> Unit = {
            when {
                channels is Load.Failed -> ErrorPane(vm, channels.error) { vm.selectMode(vm.mode) }
                channels is Load.Loading -> StatusMessage("加载中…")
                tab == null -> StatusMessage(if (channels.valueOrNull.isNullOrEmpty()) "这个模式还没有频道" else "选择一个频道")
                else -> ChannelBody(vm, tab, immersive, embeddedShortFeed)
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth().channelSwipe(vm, enabled = !immersive)) {
            // The phone shell already wraps 发现 in pull-to-refresh; the tablet sidebar shell does not.
            if (tablet) {
                PhonePullToRefreshBox(
                    refreshing = tab != null && vm.feeds[vm.feedKey(vm.mode, tab.id)]?.load is Load.Loading,
                    onRefresh = vm::refreshCurrentBrowseList,
                    modifier = Modifier.fillMaxSize(),
                ) { body() }
            } else body()
        }
    }
}

/** Swiping across the content steps to the neighbouring channel; rails and the banner keep their own swipes. */
internal fun Modifier.channelSwipe(vm: AppViewModel, enabled: Boolean): Modifier = if (!enabled) this else pointerInput(vm.mode, vm.channelId) {
    val threshold = 72.dp.toPx()
    var total = 0f
    detectHorizontalDragGestures(
        onDragStart = { total = 0f },
        onDragEnd = {
            val list = vm.channels.valueOrNull.orEmpty()
            val index = list.indexOfFirst { it.id == vm.channelId }
            val target = if (total < 0) index + 1 else index - 1
            if (index >= 0 && abs(total) > threshold && target in list.indices) vm.selectChannel(list[target])
        },
    ) { _, dx -> total += dx }
}

/** Bottom space so the last row clears the floating dock (phone) or the screen edge (tablet). */
@Composable
internal fun phoneListBottomPadding(): Dp =
    if (LocalTouchLayout.current == TouchLayout.Tablet) 24.dp
    else PhoneDockBottomClearance + WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

@Composable
private fun ChannelBody(
    vm: AppViewModel,
    tab: ChannelTab,
    immersive: Boolean,
    embeddedShortFeed: (@Composable (Mode, List<MediaCard>) -> Unit)?,
) {
    when {
        tab.kind == ChannelKind.SOURCES -> PhoneSourcesList(vm, inBrowse = true, bottomPadding = phoneListBottomPadding())
        tab.kind == ChannelKind.DISK -> PhoneDiskBrowser(vm)
        tab.kind == ChannelKind.LIVE && vm.mode == Mode.TVBOX -> PhoneTvboxLive(vm)
        immersive && embeddedShortFeed != null -> {
            val key = vm.feedKey(vm.mode, tab.id)
            embeddedShortFeed(vm.mode, vm.shownCards(key, vm.feeds[key]?.load?.valueOrNull?.items.orEmpty()))
        }
        else -> EditorialFeed(vm, tab)
    }
}

@Composable
private fun EditorialFeed(vm: AppViewModel, tab: ChannelTab) {
    val key = vm.feedKey(vm.mode, tab.id)
    val state = vm.feeds[key]
    // A feed dropped while on screen (a login or source change) loads again here instead of spinning forever.
    LaunchedEffect(key, state == null) { if (state == null) vm.reloadFeed() }
    var firstPageCount by remember(key) { mutableIntStateOf(0) }
    var filtersExpanded by rememberSaveable(key) { mutableStateOf(false) }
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
    LaunchedEffect(load is Load.Loading) { if (load is Load.Loading) firstPageCount = 0 }
    when (load) {
        null, Load.Loading -> return StatusMessage("加载中…")
        is Load.Failed -> {
            val prevFilters = state.previous?.filters.orEmpty()
            if (vm.isComicMode(vm.mode) && prevFilters.isNotEmpty()) {
                Column(Modifier.fillMaxSize().padding(top = 10.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    FilterChipBar(prevFilters, state.filter, filtersExpanded, { filtersExpanded = !filtersExpanded }, collapsible = false, onSelect = vm::setFilter)
                    Box(Modifier.weight(1f).fillMaxWidth()) { ErrorPane(vm, load.error) { vm.reloadFeed() } }
                }
                return
            }
            return ErrorPane(vm, load.error) { vm.reloadFeed() }
        }
        is Load.Ready -> Unit
    }
    val page = load.value.let { it.copy(items = vm.shownCards(key, it.items)) }
    if (firstPageCount == 0) firstPageCount = page.items.size
    val mode = vm.mode
    val sections = remember(page, firstPageCount, vm.hongguoList, mode, tab) {
        phoneBrowseSections(mode, tab, vm.channels.valueOrNull.orEmpty(), page, firstPageCount, vm.hongguoList)
    }
    val gridItems = sections.filterIsInstance<PhoneBrowseSection.Grid>().flatMap { it.items }
    val playlist = page.items
    if (page.hasMore) {
        if (page.items.size < 6) LaunchedEffect(key, page.nextCursor) { vm.loadMore(mode, tab.id) }
        LoadMoreNearEnd(listState, key, page.nextCursor) { vm.loadMore(mode, tab.id) }
    }
    val open: (MediaCard) -> Unit = { vm.openCard(it, playlist, key) }
    val longPress: (MediaCard) -> Unit = { menu = CardMenuTarget(it, playlist, key) }
    BoxWithConstraints(Modifier.fillMaxSize()) {
        val contentWidth = maxWidth - 32.dp
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(top = if (sections.firstOrNull() is PhoneBrowseSection.Hero) 0.dp else 10.dp, bottom = phoneListBottomPadding()),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            if (mode == Mode.BILI && tab.id == "mine") item(key = "bili-mine-tabs") {
                val collections = vm.feeds[key]?.filter?.get("tab") == "collections"
                PhoneSegmentedControl(
                    items = listOf(false, true),
                    selected = collections,
                    label = { if (it) "合集与订阅" else "概览" },
                    onSelect = { vm.setFilter("tab", if (it) "collections" else "") },
                    modifier = Modifier.padding(horizontal = 16.dp),
                )
            }
            // Filters sit under the banner, or on top when the channel has none.
            val heroFirst = sections.firstOrNull() is PhoneBrowseSection.Hero
            val filters: () -> Unit = {
                if (page.filters.isNotEmpty()) item(key = "filters") {
                    FilterChipBar(
                        page.filters,
                        state.filter,
                        filtersExpanded,
                        { filtersExpanded = !filtersExpanded },
                        collapsible = mode != Mode.YOUTUBE && !vm.isComicMode(mode),
                        onSelect = vm::setFilter,
                    )
                }
            }
            if (!heroFirst) filters()
            sections.forEachIndexed { index, section ->
                when (section) {
                    is PhoneBrowseSection.Hero -> item(key = "hero") {
                        CinematicHeroCarousel(vm, section.items, onPlay = open, onLongClick = longPress)
                    }
                    PhoneBrowseSection.Resume -> item(key = "resume") {
                        PhoneContinueResumeStrip(vm, Modifier.padding(horizontal = 16.dp))
                    }
                    is PhoneBrowseSection.Top10 -> item(key = "top10") {
                        RankedPosterRail(vm, section.title, section.items, onClick = open, onLongClick = longPress)
                    }
                    is PhoneBrowseSection.Rail -> item(key = "rail:${section.shelf.id}:$index") {
                        ShelfRail(vm, section.shelf, open, { menu = CardMenuTarget(it, section.shelf.items, null) }) { vm.loadMoreShelf(mode, tab.id, section.shelf.id) }
                    }
                    is PhoneBrowseSection.MultiLive -> item(key = "multilive") {
                        MultiLiveCallout(section.rooms, onOpen = { open(section.rooms.first()) })
                    }
                    is PhoneBrowseSection.Grid -> {
                        item(key = "grid-head:$index") { GridHeader(vm, section) }
                        val douyinGrid = vm.showsDouyinRecommendGrid(tab.id)
                        val aspect = if (douyinGrid) vm.douyinGridAspect else DouyinGridAspect.PORTRAIT
                        val columns = when {
                            mode == Mode.YOUTUBE && section.style == PhoneCardStyle.LANDSCAPE && vm.youtubeList -> 1
                            douyinGrid && section.style == PhoneCardStyle.SHORT_VIDEO -> douyinGridColumns(aspect, contentWidth)
                            // Douyin 推荐's grid keeps title, author, likes and duration legible on a phone (#936).
                            douyinGrid && contentWidth < CompactTouchWidth -> 2
                            section.style == PhoneCardStyle.SHORT_VIDEO && contentWidth < CompactTouchWidth -> if (vm.shortCoversLarge) 2 else 3
                            else -> phoneGridColumns(section.style, contentWidth)
                        }
                        phoneCardRows(vm, "grid:$index", section.style, section.items, columns, open, aspect.ratio, longPress)
                    }
                }
                if (index == 0 && heroFirst) filters()
            }
            if (mode == Mode.HONGGUO && tab.id == "track" && state.filter["track"] == "reservations" && gridItems.isNotEmpty()) {
                item(key = "reservation-hint") {
                    PhoneText("长按卡片可移除「已上线」或取消预约", Modifier.padding(horizontal = 16.dp), style = PhoneTypography.meta, color = MyDouyinColors.current.textTertiary)
                }
            }
            if (sections.none { it is PhoneBrowseSection.Grid || it is PhoneBrowseSection.Rail || it is PhoneBrowseSection.Hero }) {
                item(key = "empty") { EmptyFeed(vm, tab, state.filter) }
            } else if (page.hasMore || state.loadingMore) {
                item(key = "more") {
                    PhoneText("正在加载更多…", Modifier.fillMaxWidth().padding(8.dp), style = PhoneTypography.meta, color = MyDouyinColors.current.textTertiary)
                }
            }
        }
    }
    menu?.let { PhoneCardActionSheet(vm, it) { menu = null } }
}

@Composable
internal fun LoadMoreNearEnd(listState: LazyListState, key: String, cursor: String, loadMore: () -> Unit) {
    val current by rememberUpdatedState(loadMore)
    LaunchedEffect(listState, key, cursor) {
        snapshotFlow {
            val layout = listState.layoutInfo
            val last = layout.visibleItemsInfo.lastOrNull()?.index ?: -1
            layout.totalItemsCount > 0 && last >= layout.totalItemsCount - 4
        }.collect { if (it) current() }
    }
}

@Composable
private fun GridHeader(vm: AppViewModel, section: PhoneBrowseSection.Grid) {
    val hongguo = vm.mode == Mode.HONGGUO
    val youtube = vm.mode == Mode.YOUTUBE
    if (section.title == null && !hongguo && !youtube) return
    Row(Modifier.fillMaxWidth().padding(end = 16.dp), verticalAlignment = Alignment.CenterVertically) {
        PhoneSectionHeader(section.title.orEmpty(), Modifier.weight(1f))
        if (hongguo) HongguoViewToggle(vm)
        if (youtube) PhoneChip(if (vm.youtubeList) "网格" else "列表", selected = false, onClick = vm::toggleYouTubeLayout)
    }
}

@Composable
private fun ShelfRail(vm: AppViewModel, shelf: Shelf, open: (MediaCard) -> Unit, longPress: (MediaCard) -> Unit, loadMore: () -> Unit) {
    val railStyle = phoneCardStyleFor(vm.mode, hongguoList = false, sample = shelf.items.firstOrNull()).inRail()
    val rowState = rememberLazyListState()
    if (shelf.hasMore) LoadMoreNearEnd(rowState, shelf.id, shelf.cursor, loadMore)
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        PhoneSectionHeader(shelf.title)
        LazyRow(state = rowState, contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            itemsIndexed(shelf.items, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { _, card ->
                PhoneEditorialCard(
                    vm, railStyle, card,
                    onClick = { vm.openCard(card, shelf.items) },
                    onLongClick = { longPress(card) },
                    modifier = Modifier.width(railStyle.railWidth),
                    list = shelf.items,
                )
            }
        }
    }
}

@Composable
private fun EmptyFeed(vm: AppViewModel, tab: ChannelTab, filter: Map<String, String>) {
    if (vm.supportsComicSources(vm.mode)) {
        StatusMessage(
            "还没有可用的漫画内容，请先添加 Venera 漫源仓库或 .js 漫源",
            actionLabel = "漫源管理",
            onAction = { vm.openComicSources() },
        )
        return
    }
    if (vm.modeSupportsPluginSettings(vm.mode)) {
        StatusMessage(
            "还没有可用内容，请先在插件设置中完成配置",
            actionLabel = "打开插件设置",
            onAction = { vm.openPluginSettings(vm.mode) },
        )
        return
    }
    val empty = gridEmptyState(vm.mode, tab.id, filter, vm.isSignedIn(Mode.FANQIE))
    if (empty.showFanqieLoginActions) {
        StatusMessage(
            empty.message,
            actionLabel = if (WebLoginSite.forMode(Mode.FANQIE) != null) "网页登录" else "登录番茄小说",
            onAction = { vm.startLogin(Mode.FANQIE, preferWeb = true) },
            secondLabel = "桌面伴侣同步",
            onSecond = { vm.showPage(Page.COMPANION) },
        )
    } else {
        StatusMessage(empty.message)
    }
}

/** MyTV 网盘: the drives, then the folder being browsed with a way back up. */
@Composable
private fun PhoneDiskBrowser(vm: AppViewModel) {
    val disk = vm.disk
    val bottom = phoneListBottomPadding()
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 12.dp, bottom = bottom), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (disk == null) {
            val disks = vm.sources.valueOrNull?.disks.orEmpty()
            if (disks.isEmpty()) {
                item(key = "no-disk") { StatusMessage("还没有网盘：在「片库 › 影视源」添加 WebDAV 或 OpenList") }
            } else item(key = "disks") {
                PhoneSectionGroup(title = "网盘", modifier = Modifier.padding(horizontal = 16.dp)) {
                    disks.forEachIndexed { i, d ->
                        BrowseSourceRow(d, "disk", onClick = { vm.openDisk(d.id, d.name) }, onDelete = { vm.deleteSource(d.id, "disk") })
                        if (i < disks.lastIndex) PhoneHairlineDivider(Modifier.padding(start = 62.dp))
                    }
                }
            }
        } else item(key = "folder:${disk.path.joinToString("/")}") {
            PhoneSectionGroup(title = "${disk.sourceName} · ${disk.path.last()}", modifier = Modifier.padding(horizontal = 16.dp)) {
                BrowseDiskRow(null, if (disk.path.size > 1) "返回上一级" else "返回网盘列表") { vm.diskUp() }
                when (val e = disk.entries) {
                    Load.Loading -> PhoneText("正在读取…", Modifier.padding(16.dp), style = PhoneTypography.caption, color = MyDouyinColors.current.textSecondary)
                    is Load.Failed -> PhoneText(e.error.message, Modifier.padding(16.dp), style = PhoneTypography.caption, color = MyDouyinColors.current.danger)
                    is Load.Ready -> {
                        if (e.value.isEmpty()) PhoneText("这个文件夹是空的", Modifier.padding(16.dp), style = PhoneTypography.caption, color = MyDouyinColors.current.textSecondary)
                        e.value.forEach { entry ->
                            PhoneHairlineDivider(Modifier.padding(start = 44.dp))
                            BrowseDiskRow(entry, "") {
                                if (entry.isDir || entry.isVideo) vm.diskEnter(entry) else vm.showToast("「${entry.name}」不是视频文件")
                            }
                        }
                    }
                }
            }
        }
    }
}

/** MyTV live: a chip per group and its channels as rows. */
@Composable
private fun PhoneTvboxLive(vm: AppViewModel) {
    val groups = when (val g = vm.liveGroups) {
        Load.Loading -> return StatusMessage("加载中…")
        is Load.Failed -> return ErrorPane(vm, g.error) { vm.refreshLiveGroups() }
        is Load.Ready -> g.value
    }
    if (groups.isEmpty()) return StatusMessage("还没有直播源：在「片库 › 影视源」添加 M3U / TXT 直播源")
    var selected by rememberSaveable { mutableIntStateOf(0) }
    val gi = selected.coerceIn(0, groups.lastIndex)
    val tokens = MyDouyinColors.current
    Column(Modifier.fillMaxSize()) {
        LazyRow(contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            itemsIndexed(groups, key = { i, g -> "${g.name}:$i" }) { i, g ->
                PhoneChip("${g.name} · ${g.channels.size}", i == gi, onClick = { selected = i })
            }
        }
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = phoneListBottomPadding())) {
            itemsIndexed(groups[gi].channels, key = { i, ch -> "${ch.id}:$i" }) { ci, ch ->
                Row(
                    Modifier.fillMaxWidth().clickable(role = Role.Button) { vm.playTvboxLive(groups, gi, ci) }.padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    PhoneText("${ci + 1}", style = PhoneTypography.tabularMeta(), color = tokens.textTertiary)
                    PhoneText(ch.name, Modifier.weight(1f), style = PhoneTypography.label, maxLines = 1)
                    PhoneIcon(PhoneIcons.Play, null, Modifier.size(14.dp), tint = tokens.textTertiary)
                }
                PhoneHairlineDivider(Modifier.padding(start = 48.dp))
            }
        }
    }
}

/**
 * The tablet's channel strip, fading at both edges, and the mode's own search (the phone has both
 * in the shell header; the tablet sidebar's 搜索 searches every platform).
 */
@Composable
internal fun TabletChannelStrip(vm: AppViewModel) {
    val channels = vm.channels.valueOrNull.orEmpty()
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val info = vm.modeInfo()
    Row(Modifier.fillMaxWidth().height(48.dp), verticalAlignment = Alignment.CenterVertically) {
        LazyRow(
            Modifier.weight(1f).fillMaxHeight()
                .graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }
                .drawWithContent {
                    drawContent()
                    drawRect(
                        Brush.horizontalGradient(0f to Color.Transparent, 0.04f to Color.Black, 0.96f to Color.Black, 1f to Color.Transparent),
                        blendMode = BlendMode.DstIn,
                    )
                },
            contentPadding = PaddingValues(horizontal = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            itemsIndexed(channels, key = { i, t -> "${t.id}:$i" }) { _, t ->
                val active = t.id == vm.channelId
                Column(
                    Modifier.clip(RoundedCornerShape(10.dp)).semantics { selected = active }
                        .clickable(role = Role.Tab) { vm.selectChannel(t) }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    PhoneText(
                        t.title,
                        style = PhoneTypography.label.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
                        color = if (active) tokens.textPrimary else tokens.textSecondary,
                        maxLines = 1,
                    )
                    Spacer(Modifier.height(3.dp))
                    Box(Modifier.size(width = 18.dp, height = 2.5.dp).clip(CircleShape).background(if (active) accent else Color.Transparent))
                }
            }
        }
        DouyinRecommendViewToggle(vm)
        if (vm.supportsComicSources(vm.mode)) {
            PhoneSecondaryButton(
                label = "漫源管理",
                onClick = { vm.openComicSources() },
                leadingIcon = PhoneIcons.Sliders,
                height = 34.dp,
            )
            Spacer(Modifier.width(6.dp))
        }
        if (vm.modeSupportsPluginSettings(vm.mode)) {
            PhoneSecondaryButton(
                label = "插件设置",
                onClick = { vm.openPluginSettings(vm.mode) },
                leadingIcon = PhoneIcons.Settings,
                height = 34.dp,
            )
            Spacer(Modifier.width(6.dp))
        }
        if (modeSupportsSearch(vm.mode, info)) {
            PhoneSecondaryButton(
                label = modeSearchButtonLabel(info),
                onClick = { vm.openModeSearch() },
                leadingIcon = PhoneIcons.Search,
                height = 34.dp,
            )
        }
    }
}

/** Douyin 推荐's switch between the single-video swipe feed and the grid of videos (#936), in its top bar. */
@Composable
internal fun DouyinRecommendViewToggle(vm: AppViewModel) {
    if (vm.mode != Mode.DOUYIN || vm.channelId != "recommend") return
    val tokens = MyDouyinColors.current
    val grid = vm.douyinRecommendGrid
    PhoneIconButton(
        icon = if (grid) PhoneIcons.Play else PhoneIcons.Grid,
        contentDescription = if (grid) "切换到单视频" else "切换到多视频网格",
        onClick = vm::toggleDouyinRecommendGrid,
        size = 34.dp,
        iconSize = 16.dp,
        containerColor = tokens.surface,
        borderColor = tokens.hairline,
        tint = tokens.textPrimary,
    )
    if (grid) DouyinGridAspectChip(vm)
}

/** The grid's card shape beside its view toggle (#990): shows the current ratio, a tap moves to the next. */
@Composable
private fun DouyinGridAspectChip(vm: AppViewModel) {
    val tokens = MyDouyinColors.current
    val aspect = vm.douyinGridAspect
    Box(
        modifier = Modifier
            .height(34.dp)
            .clip(CircleShape)
            .background(tokens.surface)
            .border(1.dp, tokens.hairline, CircleShape)
            .semantics { contentDescription = "卡片比例 ${aspect.label}，点按切换到 ${aspect.next.label}" }
            .clickable(role = Role.Button) { vm.updateDouyinGridAspect(aspect.next) }
            .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        PhoneText(aspect.key, style = PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
    }
}

/** What a long press on a phone card offers (iOS browse context menu plus the TV menu's extras). */
internal enum class PhoneCardAction(val icon: ImageVector, val destructive: Boolean = false) {
    PLAY(PhoneIcons.Play),
    DETAIL(PhoneIcons.More),
    COLLECT(PhoneIcons.Star),
    CREATOR(PhoneIcons.User),
    COVER(PhoneIcons.Download),
    DISLIKE(PhoneIcons.EyeOff),
    /** YouTube's 不感兴趣 and 不看此频道 on a recommendation (#758). */
    NOT_INTERESTED(PhoneIcons.EyeOff),
    BLOCK_CHANNEL(PhoneIcons.User),
    /** A card in YouTube 媒体库's 观看记录 (#758). */
    REMOVE_YOUTUBE_HISTORY(PhoneIcons.Trash, destructive = true),
    REMOVE_RESERVATION(PhoneIcons.Trash, destructive = true),
    REMOVE_HISTORY(PhoneIcons.Trash, destructive = true),
}

internal fun phoneCardActionsFor(
    card: MediaCard, canDislike: Boolean, fromHistory: Boolean, youtubeRecommended: Boolean = false, youtubeHistory: Boolean = false,
): List<PhoneCardAction> = buildList {
    val reservation = card.reservationOnly()
    if (!card.isUserCard && !card.isDynamicPostCard && !reservation) add(PhoneCardAction.PLAY)
    if (cardSupportsDetailMenu(card) && !reservation) add(PhoneCardAction.DETAIL)
    if (!card.isUserCard && (!card.isDynamicPostCard || card.isPhotoNote) && !card.isLive && !reservation) add(PhoneCardAction.COLLECT)
    if (cardSupportsCreatorMenu(card)) add(PhoneCardAction.CREATOR)
    if (card.cover.isNotBlank()) add(PhoneCardAction.COVER)
    if (canDislike && card.source == Mode.DOUYIN && openActionFor(card) == OpenAction.SHORT_FEED) add(PhoneCardAction.DISLIKE)
    if (youtubeRecommended) {
        add(PhoneCardAction.NOT_INTERESTED)
        if (card.authorId.isNotEmpty()) add(PhoneCardAction.BLOCK_CHANNEL)
    }
    if (youtubeHistory) add(PhoneCardAction.REMOVE_YOUTUBE_HISTORY)
    if (card.isHongguoReservation) add(PhoneCardAction.REMOVE_RESERVATION)
    if (fromHistory) add(PhoneCardAction.REMOVE_HISTORY)
}

internal fun phoneCardActionLabel(action: PhoneCardAction, card: MediaCard, collected: Boolean): String = when (action) {
    PhoneCardAction.PLAY -> when {
        card.source == Mode.FANQIE -> "立即阅读"
        dev.margbug.mydouyin.tv.ui.isFeedLayoutMode(card.source) -> "阅读全文"
        else -> "立即播放"
    }
    PhoneCardAction.DETAIL -> "查看详情"
    PhoneCardAction.COLLECT -> when (card.source) {
        Mode.FANQIE -> if (collected) "移出书架" else "加入书架"
        Mode.HONGGUO, Mode.RENREN, Mode.TVBOX, Mode.DONGPIAN -> if (collected) "取消追剧" else "加入追剧"
        else -> if (collected) "移出收藏" else "加入收藏"
    }
    PhoneCardAction.CREATOR -> if (card.author.isNotBlank()) "查看创作者 · ${card.author}" else "进入作者主页"
    PhoneCardAction.COVER -> "下载封面"
    PhoneCardAction.DISLIKE, PhoneCardAction.NOT_INTERESTED -> "不感兴趣"
    PhoneCardAction.BLOCK_CHANNEL -> if (card.author.isNotBlank()) "不看此频道 · ${card.author}" else "不看此频道"
    PhoneCardAction.REMOVE_YOUTUBE_HISTORY -> "删除这条记录"
    PhoneCardAction.REMOVE_RESERVATION -> if (card.hongguoReservationOnline) "从「已上线」移除" else "取消预约"
    PhoneCardAction.REMOVE_HISTORY -> "从历史记录移除"
}

/** The long-press sheet of a phone card in Browse, Search or Library. */
@Composable
internal fun PhoneCardActionSheet(vm: AppViewModel, target: CardMenuTarget, onDismiss: () -> Unit) {
    val card = target.card
    val tokens = MyDouyinColors.current
    val collected = vm.isCardCollected(card)
    val actions = phoneCardActionsFor(
        card, vm.canShowDouyinDislike(target.feedKey), fromHistory = vm.page == Page.HISTORY && target.feedKey == null,
        youtubeRecommended = vm.page != Page.HISTORY && vm.canHideYouTube(card, target.feedKey),
        youtubeHistory = card.source == Mode.YOUTUBE && vm.isYouTubeHistory(target.list),
    )
    val haptics = rememberPhoneHaptics()
    PhoneRootSheet { PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(bottom = 12.dp)) {
            PhoneText(card.title.ifBlank { card.author }, Modifier.padding(horizontal = 20.dp, vertical = 8.dp), style = PhoneTypography.sheetTitle, maxLines = 2)
            val meta = listOf(vm.modeInfo(card.source).label, card.author, card.badge).filter { it.isNotBlank() }.distinct().joinToString(" · ")
            PhoneText(meta, Modifier.padding(horizontal = 20.dp), style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
            Spacer(Modifier.height(8.dp))
            actions.forEach { action ->
                Row(
                    Modifier.fillMaxWidth().clickable(role = Role.Button) {
                        haptics.tap()
                        sheet.dismiss { runCardAction(vm, action, target) }
                    }.padding(horizontal = 20.dp, vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    val color = if (action.destructive) tokens.danger else tokens.textPrimary
                    val icon = if (action == PhoneCardAction.COLLECT && collected) PhoneIcons.StarFilled else action.icon
                    PhoneIcon(icon, null, Modifier.size(18.dp), tint = color)
                    PhoneText(phoneCardActionLabel(action, card, collected), style = PhoneTypography.body, color = color, maxLines = 1)
                }
            }
        }
    } }
}

private fun runCardAction(vm: AppViewModel, action: PhoneCardAction, target: CardMenuTarget) {
    val card = target.card
    when (action) {
        PhoneCardAction.PLAY -> vm.playCardImmediately(card, target.list, target.feedKey)
        PhoneCardAction.DETAIL -> vm.openDetail(card)
        PhoneCardAction.COLLECT -> vm.toggleCollectCard(card)
        PhoneCardAction.CREATOR -> vm.openCreator(card)
        PhoneCardAction.COVER -> vm.downloadCover(vm.coverUrl(card))
        PhoneCardAction.DISLIKE -> vm.dislikeDouyinVideo(card)
        PhoneCardAction.NOT_INTERESTED -> vm.hideYouTube(card, channel = false)
        PhoneCardAction.BLOCK_CHANNEL -> vm.hideYouTube(card, channel = true)
        PhoneCardAction.REMOVE_YOUTUBE_HISTORY -> vm.removeYouTubeHistory(card)
        PhoneCardAction.REMOVE_RESERVATION -> vm.deleteHongguoReservation(card)
        PhoneCardAction.REMOVE_HISTORY -> vm.deleteHistory(card)
    }
}
