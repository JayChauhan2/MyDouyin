package dev.margbug.mydouyin.tv.ui

import android.view.KeyCharacterMap
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.animateScrollBy
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CompanionPeer
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.INCOGNITO_HISTORY_NOTE
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.SavedCompanion
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.TvUpdate
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.core.pickId
import dev.margbug.mydouyin.tv.player.DANMAKU_LINES
import dev.margbug.mydouyin.tv.player.danmakuLinesLabel
import dev.margbug.mydouyin.tv.ui.phone.PhoneCompanionScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneLibraryScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneSearchScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneSettingsScreen
import dev.margbug.mydouyin.tv.ui.phone.TVBOX_DISK_TAB_SETTING
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims
import kotlinx.coroutines.launch

// ------------------------------------------------------------------ search

private val LETTER_KEYS = ("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789").map { it.toString() }

/** What the search box says it takes, focused or not (#1203). */
internal const val SEARCH_IME_HINT = "选中输入框按确认键，可用电视输入法打中文"
internal const val SEARCH_IME_FOCUSED_HINT = "确认键打开输入法 · 返回键收起"
internal const val SEARCH_BOX_LABEL = "搜索框"

/**
 * The search box. The remote keyboards below type into it, and OK on it opens the TV's own input
 * method, for Chinese, voice or a Bluetooth keyboard (#1203). Focus alone does not raise the input
 * method, so moving through the page never covers it, and Back closes it before leaving the page.
 */
@Composable
private fun SearchImeField(vm: AppViewModel, text: String, placeholder: String) {
    var focused by remember { mutableStateOf(false) }
    // Typing, and so the input method, only once OK asked for it: a read-only field opens no input
    // session on focus. Turning editable while focused opens one, which raises the input method;
    // turning read-only again closes it. (The String BasicTextField raises it on any focus.)
    var editing by remember { mutableStateOf(false) }
    var raises by remember { mutableIntStateOf(0) }
    LaunchedEffect(raises) {
        if (raises == 0) return@LaunchedEffect
        // After Back put the input method away, OK opens a fresh session to raise it again.
        editing = false
        withFrameNanos { }
        editing = true
    }
    val state = rememberTextFieldState(text)
    LaunchedEffect(text) { if (state.text.toString() != text) state.setTextAndPlaceCursorAtEnd(text) }
    LaunchedEffect(state) { snapshotFlow { state.text.toString() }.collect { if (it != vm.search.text) vm.setSearchText(it) } }
    DisposableEffect(Unit) { onDispose { vm.searchFieldFocused = false } }
    fun submit() {
        editing = false
        vm.submitSearch(state.text.toString())
    }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        BasicTextField(
            state = state,
            readOnly = !editing,
            lineLimits = TextFieldLineLimits.SingleLine,
            textStyle = MaterialTheme.typography.titleMedium.copy(color = TvColors.text),
            cursorBrush = SolidColor(LocalAccent.current),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            onKeyboardAction = { submit() },
            modifier = Modifier
                .fillMaxWidth()
                .semantics { contentDescription = SEARCH_BOX_LABEL }
                .onFocusChanged {
                    focused = it.isFocused
                    if (!it.isFocused) editing = false
                    vm.searchFieldFocused = it.isFocused
                    if (it.isFocused) vm.onNonCardContentFocused()
                }
                .pointerInput(Unit) {
                    awaitEachGesture {
                        awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                        if (!editing) raises++
                    }
                }
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (e.key) {
                        Key.DirectionCenter -> raises++
                        // A keyboard's Enter searches what it typed; a remote sending Enter for OK opens the input method on an empty box.
                        Key.Enter, Key.NumPadEnter -> if (state.text.isBlank()) raises++ else submit()
                        Key.Backspace -> {
                            if (editing || state.text.isEmpty()) return@onPreviewKeyEvent false
                            vm.backspace()
                            editing = true
                        }
                        else -> {
                            if (!editing && e.nativeKeyEvent.isPrintingKey) {
                                val ch = e.nativeKeyEvent.unicodeChar
                                if (ch != 0 && (ch and KeyCharacterMap.COMBINING_ACCENT) == 0 && !Character.isISOControl(ch)) {
                                    state.setTextAndPlaceCursorAtEnd(state.text.toString() + ch.toChar())
                                    editing = true
                                    return@onPreviewKeyEvent true
                                }
                            }
                            return@onPreviewKeyEvent false
                        }
                    }
                    true
                }
                .background(if (focused) TvColors.surfaceHigh else TvColors.surface, RoundedCornerShape(10.dp))
                .border(TvDims.focusBorder, if (focused) TvColors.focusRing else Color.Transparent, RoundedCornerShape(10.dp))
                .padding(14.dp),
            decorator = { field ->
                // One height typed or not, so the keypad below never jumps.
                Box(Modifier.height(26.dp), contentAlignment = Alignment.CenterStart) {
                    if (state.text.isEmpty()) {
                        Text(placeholder, style = MaterialTheme.typography.titleMedium, color = TvColors.textFaint, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    field()
                }
            },
        )
        Text(
            if (focused) SEARCH_IME_FOCUSED_HINT else SEARCH_IME_HINT,
            style = MaterialTheme.typography.labelSmall,
            color = if (focused) LocalAccent.current else TvColors.textDim,
        )
    }
}

/** Remote keyboard (T9 pinyin initials or A–Z), candidates, and results per source. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SearchPane(vm: AppViewModel) {
    if (!LocalIsTv.current) {
        if (LocalCompactTouch.current) PhoneSearchScreen(vm) else TouchSearchPane(vm)
        return
    }
    val s = vm.search
    val locked = s.lockedMode
    val lockedInfo = locked?.let { vm.modeInfo(it) }
    val firstKeyFocus = remember { FocusRequester() }
    LaunchedEffect(locked, s.layout) {
        if (locked != null) {
            repeat(3) {
                withFrameNanos { }
                if (runCatching { firstKeyFocus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
            }
        }
    }
    Column(Modifier.fillMaxSize().padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (lockedInfo != null) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(modeSearchButtonLabel(lockedInfo), style = MaterialTheme.typography.titleLarge, color = TvColors.text)
                    Text(
                        "仅当前平台",
                        style = MaterialTheme.typography.labelSmall,
                        color = LocalAccent.current,
                        modifier = Modifier
                            .background(LocalAccent.current.copy(alpha = 0.2f), RoundedCornerShape(50))
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                    )
                }
                PillButton(
                    "返回${lockedInfo.label}",
                    { vm.exitModeSearch() },
                    leading = Glyph.Back,
                    onFocus = { if (it) vm.onNonCardContentFocused() },
                )
            }
        }
        Row(Modifier.weight(1f).fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            Column(Modifier.width(264.dp).focusRestorer(firstKeyFocus), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                SearchImeField(
                    vm,
                    s.text,
                    placeholder = if (lockedInfo != null) "搜索 ${lockedInfo.label}（${if (s.layout == KeyboardLayout.T9) "按数字键选首字母" else "输入首字母或英文"}）"
                    else if (s.layout == KeyboardLayout.T9) "按数字键选首字母" else "输入拼音首字母或英文",
                )
                if (s.layout == KeyboardLayout.T9) T9Keypad(vm, s.picking, firstKeyFocus) else LetterKeypad(vm, firstKeyFocus)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PillButton("删除", vm::backspace, leading = Glyph.Backspace, onFocus = { if (it) vm.onNonCardContentFocused() })
                    PillButton("清空", vm::clearInput, onFocus = { if (it) vm.onNonCardContentFocused() })
                    PillButton(if (s.layout == KeyboardLayout.T9) "A–Z" else "T9", vm::toggleKeyboard, onFocus = { if (it) vm.onNonCardContentFocused() })
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PillButton("搜索", { vm.submitSearch(s.text) }, selected = true, onFocus = { if (it) vm.onNonCardContentFocused() })
                    PillButton("手机输入", vm::openPhoneRemote, leading = Glyph.Phone, onFocus = { if (it) vm.onNonCardContentFocused() })
                }
            }
            val candidates = s.candidates()
            LazyColumn(
                Modifier.width(200.dp).fillMaxHeight().focusRestorer(),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                contentPadding = PaddingValues(vertical = 6.dp, horizontal = 8.dp),
            ) {
                item { Text(if (s.text.isNotEmpty()) "猜你想搜" else if (s.suggest.hot.isEmpty()) "最近搜索" else "热搜与最近", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim) }
                itemsIndexed(candidates, key = { i, word -> "$word:$i" }) { _, word ->
                    val recent = word in s.suggest.recent
                    PillButton(
                        word,
                        { vm.submitSearch(word) },
                        Modifier.fillMaxWidth(),
                        leading = if (recent) Glyph.History else if (word in s.suggest.hot) Glyph.Hot else null,
                        onFocus = { if (it) vm.onNonCardContentFocused() },
                    )
                }
                if (s.suggest.recent.isNotEmpty()) {
                    item { PillButton("清空最近搜索", { vm.deleteRecent("") }, onFocus = { if (it) vm.onNonCardContentFocused() }) }
                }
            }
            Column(Modifier.weight(1f).fillMaxHeight(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                val submission = s.submission
                val query = submission?.query ?: s.text.trim()
                if (locked == null) {
                    SearchScopeButton(query, submission, vm::submitSearch)
                }
                if (submission != null) SearchFilters(vm, submission)
                var novelTagFilter by remember(submission?.query, submission?.mode) { mutableStateOf("") }
                var novelScoreFilter by remember(submission?.query, submission?.mode) { mutableStateOf("") }
                if (submission == null) {
                    StatusMessage(if (lockedInfo != null) "输入关键词搜索 ${lockedInfo.label}，或用手机扫码输入" else "挑一个词，或者用手机扫码输入")
                } else when (val r = submission.load) {
                    Load.Loading -> StatusMessage("正在搜索「${submission.query}」…")
                    is Load.Failed -> ErrorPane(vm, r.error, retry = vm::retrySearch)
                    is Load.Ready -> {
                        val novelItems = remember(r.value, submission.mode) {
                            r.value.sections
                                .filter { it.source == Mode.FANQIE || submission.mode == Mode.FANQIE }
                                .flatMap { it.items }
                        }
                        val novelFilterGroups = remember(novelItems, submission.mode) {
                            if (submission.mode == Mode.FANQIE || novelItems.any { fanqieCardTags(it).isNotEmpty() || fanqieCardScore(it) != null }) {
                                fanqieSearchFilterGroups(novelItems)
                            } else {
                                emptyList()
                            }
                        }
                        if (novelFilterGroups.isNotEmpty()) {
                            val activeMap = buildMap {
                                if (novelTagFilter.isNotEmpty()) put(FANQIE_SEARCH_TAG_KEY, novelTagFilter)
                                if (novelScoreFilter.isNotEmpty()) put(FANQIE_SEARCH_SCORE_KEY, novelScoreFilter)
                            }
                            GridFilters(
                                groups = novelFilterGroups,
                                filter = activeMap,
                                filtersExpanded = true,
                                toggleFilters = {},
                                allRows = true,
                                optionModifier = Modifier.onFocusChanged { if (it.isFocused) vm.onNonCardContentFocused() },
                                onSelect = { k, v ->
                                    when (k) {
                                        FANQIE_SEARCH_TAG_KEY -> novelTagFilter = v
                                        FANQIE_SEARCH_SCORE_KEY -> novelScoreFilter = v
                                    }
                                },
                            )
                        }
                        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
                            val listWidth = maxWidth
                            CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
                                LazyColumn(Modifier.fillMaxSize().focusRestorer(), verticalArrangement = Arrangement.spacedBy(16.dp), contentPadding = PaddingValues(bottom = 120.dp)) {
                                    searchResultItems(
                                        vm, submission, r.value, listWidth, isTv = true,
                                        novelTagFilter = novelTagFilter,
                                        novelScoreFilter = novelScoreFilter,
                                        onResetNovelFilters = {
                                            novelTagFilter = ""
                                            novelScoreFilter = ""
                                        },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

/** A single-mode search's 筛选 (YouTube's 上传时间/排序/类型, #758), each group a row of pills; a pick searches again. */
@Composable
private fun SearchFilters(vm: AppViewModel, submission: SearchSubmission) {
    val groups = submission.filterGroups
    if (submission.mode == null || groups.isEmpty()) return
    GridFilters(groups, submission.filter, filtersExpanded = true, toggleFilters = {}, onSelect = vm::setSearchFilter, allRows = true)
}

@Composable
private fun SearchScopeButton(query: String, submission: SearchSubmission?, submit: (String, Boolean) -> Unit) {
    if (query.isEmpty()) return
    val all = submission != null && submission.query == query && submission.mode == null
    PillButton(if (all) "仅搜索当前模式" else "在所有来源中搜索", { submit(query, !all) })
}

internal fun sectionGridAspect(section: SearchSection): Aspect {
    val counts = section.items.groupingBy {
        if (it.source.vertical || it.isVertical) Aspect.VERTICAL else it.aspect
    }.eachCount()
    val landscape = counts[Aspect.LANDSCAPE] ?: 0
    if (landscape * 2 >= section.items.size) return Aspect.LANDSCAPE
    return counts.filterKeys { it != Aspect.LANDSCAPE }.maxBy { it.value }.key
}

internal fun searchGridColumns(availableWidth: Dp, isTv: Boolean, aspect: Aspect): Int {
    val spacing = 12.dp
    if (!isTv) return touchGridColumns(availableWidth, aspect, spacing)
    val targetWidth = if (aspect == Aspect.LANDSCAPE) 160.dp else 104.dp
    val cols = tabletColumns((availableWidth - 12.dp).coerceAtLeast(targetWidth), targetWidth, spacing)
    return cols.coerceIn(2, if (aspect == Aspect.LANDSCAPE) 4 else 5)
}

internal fun nearRowEnd(lastVisible: Int?, total: Int): Boolean =
    lastVisible != null && total > 0 && lastVisible >= total - 3

private fun SearchSection.renderAsGrid(singleMode: Boolean): Boolean =
    singleMode && kind != "user" && kind != "live"

internal const val FANQIE_SEARCH_TAG_KEY = "tag"
internal const val FANQIE_SEARCH_SCORE_KEY = "score"

/** Extracts genre/category tags from a Fanqie book card for search filtering (#1308). */
internal fun fanqieCardTags(card: MediaCard): List<String> {
    val tags = LinkedHashSet<String>()
    fun addSplit(raw: String?) {
        raw?.split('·', '/', ',', '，', '、', '|')
            ?.map { it.trim() }
            ?.filter { it.isNotEmpty() && it != "连载中" && it != "已完结" && it != "完结" && it != "连载" }
            ?.forEach(tags::add)
    }
    (card.extra["tags"] as? JsonArray)?.forEach { elem ->
        addSplit(runCatching { elem.jsonPrimitive.contentOrNull }.getOrNull())
    }
    addSplit(runCatching { card.extra["category"]?.jsonPrimitive?.contentOrNull }.getOrNull())
    if (tags.isEmpty()) addSplit(card.badge)
    if (tags.isEmpty()) addSplit(card.subtitle)
    return tags.toList()
}

/** Parses a Fanqie card's numeric rating (e.g. "9.2" or "9.2分") for score filtering (#1308). */
internal fun fanqieCardScore(card: MediaCard): Double? =
    card.score.trim().removeSuffix("分").trim().toDoubleOrNull()?.takeIf { it > 0.0 }

/** Builds D-pad filter rows (标签 + 评分) for Fanqie search results (#1308). */
internal fun fanqieSearchFilterGroups(cards: List<MediaCard>): List<FilterGroup> {
    if (cards.isEmpty()) return emptyList()
    val tags = LinkedHashSet<String>()
    cards.forEach { tags.addAll(fanqieCardTags(it)) }
    val tagOptions = buildList {
        add(FilterOption(value = "", label = "全部"))
        tags.forEach { add(FilterOption(value = it, label = it)) }
    }
    val scoreOptions = listOf(
        FilterOption(value = "", label = "全部"),
        FilterOption(value = "9.0", label = "9.0分+"),
        FilterOption(value = "8.5", label = "8.5分+"),
        FilterOption(value = "8.0", label = "8.0分+"),
    )
    return buildList {
        if (tagOptions.size > 1) add(FilterGroup(key = FANQIE_SEARCH_TAG_KEY, label = "标签", options = tagOptions))
        add(FilterGroup(key = FANQIE_SEARCH_SCORE_KEY, label = "评分", options = scoreOptions))
    }
}

/** Filters Fanqie search cards by selected tag and minimum score threshold (#1308). */
internal fun filterFanqieSearchCards(cards: List<MediaCard>, tag: String, minScore: String): List<MediaCard> {
    val wantTag = tag.trim()
    val threshold = minScore.trim().removeSuffix("分").toDoubleOrNull()?.takeIf { it > 0.0 }
    if (wantTag.isEmpty() && threshold == null) return cards
    return cards.filter { card ->
        val tagOk = wantTag.isEmpty() || wantTag in fanqieCardTags(card)
        val scoreOk = threshold == null || (fanqieCardScore(card)?.let { it >= threshold } == true)
        tagOk && scoreOk
    }
}

private fun LazyListScope.searchResultItems(
    vm: AppViewModel,
    submission: SearchSubmission,
    result: SearchResponse,
    availableWidth: Dp,
    isTv: Boolean,
    gridInset: Dp = 4.dp,
    novelTagFilter: String = "",
    novelScoreFilter: String = "",
    onResetNovelFilters: (() -> Unit)? = null,
) {
    val scope = submission.mode?.let { vm.modeInfo(it).label } ?: "所有来源"
    val singleMode = submission.mode != null
    val hongguo = submission.mode == Mode.HONGGUO
    val list = hongguo && vm.hongguoList
    val novelFilterActive = novelTagFilter.isNotEmpty() || novelScoreFilter.isNotEmpty()
    item(key = "search-header") {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("「${submission.query}」的结果 · $scope", style = MaterialTheme.typography.titleLarge,
                color = TvColors.text, modifier = Modifier.weight(1f))
            if (hongguo) HongguoLayoutButton(vm)
        }
    }
    result.sections.forEach { rawSection ->
        val applyNovelFilter = novelFilterActive && (rawSection.source == Mode.FANQIE || submission.mode == Mode.FANQIE)
        val section = if (applyNovelFilter) {
            rawSection.copy(items = filterFanqieSearchCards(rawSection.items, novelTagFilter, novelScoreFilter))
        } else {
            rawSection
        }
        val secKey = section.sectionKey
        val loadingMore = secKey in submission.loadingMoreKeys
        val countSuffix = if (section.nextCursor.isNotEmpty()) "+" else ""
        val countText = if (applyNovelFilter) "${section.items.size}/${rawSection.items.size}$countSuffix" else "${section.items.size}$countSuffix"
        item(key = "sec-title:$secKey") {
            SectionTitle("${section.label} · $countText", Modifier.padding(top = 4.dp, bottom = 2.dp))
            if (section.source == Mode.TVBOX && vm.settings.tvboxLocalT3) {
                T3Diagnostics(section.localType3, section.skippedType3)
            }
        }
        if (section.items.isEmpty()) {
            if (applyNovelFilter && rawSection.items.isNotEmpty()) {
                item(key = "sec-filtered-empty:$secKey") {
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text("当前筛选条件下没有匹配的小说", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                        if (onResetNovelFilters != null) {
                            PillButton("重置筛选", onResetNovelFilters, onFocus = { if (it) vm.onNonCardContentFocused() })
                        }
                    }
                }
            } else if (singleMode && section.error.isEmpty()) {
                item(key = "sec-empty:$secKey") {
                    Text("没有找到相关结果", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                }
            }
        } else if (section.kind == "user") {
            item(key = "sec-users:$secKey") {
                LazyRow(
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    contentPadding = PaddingValues(vertical = 6.dp, horizontal = 4.dp),
                    modifier = Modifier.focusRestorer(),
                ) {
                    itemsIndexed(section.items, key = { _, it -> "${it.source.id}:${it.id}" }) { idx, card ->
                        val focusKey = "search/$secKey/user/${card.id}/$idx"
                        UserCardView(
                            card = card,
                            onClick = { vm.openCard(card, section.items) },
                            onFocused = { vm.onCardFocused(card, focusKey, section.items, null) },
                        )
                    }
                }
            }
        } else if (section.renderAsGrid(singleMode)) {
            val sectionAspect = if (hongguo) Aspect.PORTRAIT else sectionGridAspect(section)
            val columns = if (hongguo) {
                hongguoColumns(availableWidth - gridInset * 2, isTv, list)
            } else searchGridColumns(availableWidth, isTv, sectionAspect)
            val rows = section.items.chunked(columns)
            val qKey = searchQueueFeedKey(submission.query, secKey)
            itemsIndexed(rows, key = { rowIndex, row -> "sec-grid:$secKey:$rowIndex:${row.first().id}" }) { rowIndex, row ->
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = gridInset),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    row.forEachIndexed { colIndex, card ->
                        val flatIndex = rowIndex * columns + colIndex
                        val focusKey = "search/$secKey/grid/${card.id}/$flatIndex"
                        MediaCardView(
                            card = card,
                            aspect = sectionAspect,
                            width = null,
                            compactRow = list,
                            modifier = Modifier.weight(1f),
                            onClick = { vm.openCard(card, section.items, qKey) },
                            onLongClick = { vm.openCardMenu(card, focusKey, section.items, qKey) },
                            onFocused = {
                                vm.onCardFocused(card, focusKey, section.items, qKey)
                                if (isTv && section.nextCursor.isNotEmpty() && nearGridEnd(flatIndex, section.items.size, columns)) {
                                    vm.loadMoreSearch(section)
                                }
                            },
                            restoreFocus = vm.restoreFocusKey == focusKey,
                            onRestored = { vm.restoreFocusKey = null },
                        )
                    }
                    repeat(columns - row.size) {
                        Spacer(Modifier.weight(1f))
                    }
                }
            }
            if (section.error.isEmpty() && (section.nextCursor.isNotEmpty() || loadingMore)) {
                item(key = "sec-more:$secKey") {
                    Box(Modifier.fillMaxWidth().padding(vertical = 8.dp), contentAlignment = Alignment.Center) {
                        if (loadingMore) {
                            Text("正在加载更多…", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                        } else {
                            PillButton("加载更多", { vm.loadMoreSearch(section) })
                        }
                    }
                }
            }
        } else {
            item(key = "sec-row:$secKey") {
                SearchHorizontalRow(vm, submission.query, section, loadingMore, isTv)
            }
        }
        if (section.error.isNotEmpty()) {
            item(key = "sec-err:$secKey") {
                val verify = section.source == Mode.DOUYIN && section.errorCode == "need_companion"
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        if (verify && !isTv) "请在抖音网页完成验证，点「完成登录」后重试。" else section.error,
                        style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (verify && !isTv) {
                            PillButton("去抖音验证", { vm.startLogin(Mode.DOUYIN, preferWeb = true, searchQuery = submission.query) })
                        } else if (verify) {
                            PillButton("连接桌面伴侣", { vm.showPage(Page.COMPANION) })
                        } else if (section.errorCode == "need_login") {
                            PillButton("登录", { vm.startLogin(section.source, preferWeb = !isTv) })
                        } else if (section.errorCode == NEED_LOCAL_T3) {
                            PillButton("本机解析 T3", { vm.enableLocalT3(vm::retrySearch) })
                        }
                        if (loadingMore) {
                            Text("正在加载更多…", color = TvColors.textDim)
                        } else {
                            PillButton("重试加载", {
                                if (section.nextCursor.isEmpty() || section.errorCode == "cursor_expired") vm.retrySearch()
                                else vm.loadMoreSearch(section, retry = true)
                            })
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SearchHorizontalRow(
    vm: AppViewModel,
    query: String,
    section: SearchSection,
    loadingMore: Boolean,
    isTv: Boolean,
) {
    val rowState = rememberLazyListState()
    val qKey = searchQueueFeedKey(query, section.sectionKey)
    if (!isTv && section.nextCursor.isNotEmpty()) {
        LaunchedEffect(rowState, section.sectionKey, section.nextCursor, section.items.size) {
            snapshotFlow {
                nearRowEnd(rowState.layoutInfo.visibleItemsInfo.lastOrNull()?.index, section.items.size)
            }.collect { nearEnd ->
                if (nearEnd) vm.loadMoreSearch(section)
            }
        }
    }
    LazyRow(
        state = rowState,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
        contentPadding = PaddingValues(vertical = 8.dp, horizontal = 6.dp),
        verticalAlignment = Alignment.Top,
        modifier = Modifier.focusRestorer(),
    ) {
        itemsIndexed(section.items, key = { _, c -> "${c.source.id}:${c.id}" }) { index, card ->
            val focusKey = "search/${section.sectionKey}/row/${card.id}/$index"
            if (card.isUserCard) {
                UserCardView(
                    card = card,
                    onClick = { vm.openCard(card, section.items) },
                    onFocused = { vm.onCardFocused(card, focusKey, section.items, qKey) },
                )
            } else {
                val aspect = if (card.source.vertical || card.isVertical) Aspect.VERTICAL else card.aspect
                MediaCardView(
                    card = card,
                    aspect = aspect,
                    onClick = { vm.openCard(card, section.items, qKey) },
                    onLongClick = { vm.openCardMenu(card, focusKey, section.items, qKey) },
                    width = if (aspect == Aspect.LANDSCAPE) 160.dp else 104.dp,
                    onFocused = {
                        vm.onCardFocused(card, focusKey, section.items, qKey)
                        if (isTv && section.nextCursor.isNotEmpty() && nearRowEnd(index, section.items.size)) {
                            vm.loadMoreSearch(section)
                        }
                    },
                    restoreFocus = vm.restoreFocusKey == focusKey,
                    onRestored = { vm.restoreFocusKey = null },
                )
            }
        }
        if (section.error.isEmpty() && (section.nextCursor.isNotEmpty() || loadingMore)) {
            item(key = "row-more:${section.sectionKey}") {
                Box(Modifier.padding(top = 48.dp, end = 8.dp), contentAlignment = Alignment.Center) {
                    if (loadingMore) {
                        Text("加载中…", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                    } else {
                        PillButton("更多", { vm.loadMoreSearch(section) })
                    }
                }
            }
        }
    }
}

@Composable
private fun UserCardView(card: MediaCard, onClick: () -> Unit, onFocused: (() -> Unit)? = null) {
    val coverUrl = LocalCoverUrl.current(card)
    TvSurface(
        onClick = onClick,
        onFocus = onFocused?.let { cb -> { if (it) cb() } },
        modifier = Modifier.width(176.dp),
        shape = RoundedCornerShape(14.dp),
    ) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 10.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(48.dp)) {
                Cover(coverUrl, Modifier.fillMaxSize().clip(CircleShape))
                if (card.badge.isNotEmpty()) {
                    Text(
                        card.badge,
                        style = MaterialTheme.typography.labelSmall,
                        color = Color.White,
                        maxLines = 1,
                        modifier = Modifier.align(Alignment.BottomCenter)
                            .background(TvColors.danger, RoundedCornerShape(4.dp))
                            .padding(horizontal = 4.dp, vertical = 1.dp),
                    )
                }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(card.title, style = MaterialTheme.typography.titleSmall, color = TvColors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (card.subtitle.isNotEmpty()) {
                    Text(card.subtitle, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
private fun LetterKeypad(vm: AppViewModel, firstKeyFocus: FocusRequester) {
    LETTER_KEYS.chunked(6).forEach { row ->
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            row.forEach { k ->
                TvSurface(
                    onClick = { vm.pressKey(k) },
                    onFocus = { if (it) vm.onNonCardContentFocused() },
                    modifier = Modifier
                        .size(37.dp)
                        .then(if (k == "A") Modifier.focusRequester(firstKeyFocus) else Modifier),
                    shape = RoundedCornerShape(8.dp),
                ) {
                    Text(k, style = MaterialTheme.typography.titleSmall, color = TvColors.text, modifier = Modifier.align(Alignment.Center))
                }
            }
        }
    }
}

/**
 * Nine-key pad. A lettered key opens a picker over the pad with its letters and digit; OK types the
 * focused one, Back cancels ([AppViewModel.backInsidePage]), and focus goes back to the key either way.
 */
@Composable
private fun T9Keypad(vm: AppViewModel, picking: String?, firstKeyFocus: FocusRequester) {
    val keyFocus = remember(firstKeyFocus) {
        T9.KEYS.keys.associateWith { k -> if (k == "1") firstKeyFocus else FocusRequester() }
    }
    val firstOption = remember { FocusRequester() }
    var returnTo by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(picking) {
        if (picking != null) {
            returnTo = picking
            runCatching { firstOption.requestFocus() }
        } else {
            returnTo?.let { runCatching { keyFocus.getValue(it).requestFocus() } }
            returnTo = null
        }
    }
    BackHandler(enabled = picking != null) { vm.cancelPick() }
    Box {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            T9.KEYS.keys.chunked(3).forEach { row ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    row.forEach { k ->
                        TvSurface(
                            onClick = { vm.pressKey(k) },
                            onFocus = { if (it) vm.onNonCardContentFocused() },
                            modifier = Modifier.size(width = 82.dp, height = 54.dp).focusRequester(keyFocus.getValue(k))
                                .focusProperties { canFocus = picking == null },
                            shape = RoundedCornerShape(8.dp),
                        ) {
                            Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally) {
                                Text(k, style = MaterialTheme.typography.titleSmall, color = TvColors.text)
                                Text(T9.KEYS[k].orEmpty(), style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
                            }
                        }
                    }
                }
            }
        }
        if (picking != null) {
            Column(
                Modifier.matchParentSize().background(TvColors.ground.copy(alpha = 0.92f), RoundedCornerShape(12.dp)),
                verticalArrangement = Arrangement.Center,
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text("按键 $picking · 选一个字符", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim)
                Spacer(Modifier.height(10.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    val options = T9.options(picking)
                    options.forEachIndexed { i, option ->
                        TvSurface(
                            onClick = { vm.pickLetter(option) },
                            // The D-pad stays in the picker until a pick or Back.
                            modifier = Modifier.size(width = 46.dp, height = 60.dp)
                                .focusProperties {
                                    up = FocusRequester.Cancel
                                    down = FocusRequester.Cancel
                                    if (i == 0) left = FocusRequester.Cancel
                                    if (i == options.lastIndex) right = FocusRequester.Cancel
                                }
                                .then(if (i == 0) Modifier.focusRequester(firstOption) else Modifier),
                            shape = RoundedCornerShape(10.dp),
                        ) {
                            Text(option, style = MaterialTheme.typography.headlineSmall, color = TvColors.text, modifier = Modifier.align(Alignment.Center))
                        }
                    }
                }
                Spacer(Modifier.height(10.dp))
                KeyHint("返回", "取消")
            }
        }
    }
}

@Composable
private fun TouchSearchPane(vm: AppViewModel) {
    val state = vm.search
    val locked = state.lockedMode
    val lockedInfo = locked?.let { vm.modeInfo(it) }
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    val fieldFocus = remember { FocusRequester() }
    var fieldFocused by remember { mutableStateOf(false) }
    val accent = LocalAccent.current
    BackHandler(enabled = locked != null) { vm.exitModeSearch() }
    LaunchedEffect(locked) {
        if (locked != null) {
            withFrameNanos { }
            runCatching { fieldFocus.requestFocus() }
        }
    }
    fun submit(word: String, allSources: Boolean = false) {
        if (word.isBlank()) return
        if (word != state.text) vm.setSearchText(word)
        vm.submitSearch(word, allSources)
        keyboard?.hide()
        focus.clearFocus()
    }
    Column(Modifier.fillMaxSize().imePadding(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(
            Modifier
                .fillMaxWidth()
                .background(if (fieldFocused) TvColors.surfaceHigh else TvColors.surface, RoundedCornerShape(12.dp))
                .border(TvDims.focusBorder, if (fieldFocused) TvColors.focusRing else Color.Transparent, RoundedCornerShape(12.dp))
                .padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (lockedInfo != null && !LocalCompactTouch.current) {
                PillButton("返回", { vm.exitModeSearch() }, leading = Glyph.Back)
            }
            BasicTextField(
                value = state.text,
                onValueChange = vm::setSearchText,
                modifier = Modifier
                    .weight(1f)
                    .heightIn(min = 48.dp)
                    .focusRequester(fieldFocus)
                    .onFocusChanged { fieldFocused = it.isFocused },
                singleLine = true,
                textStyle = MaterialTheme.typography.bodyLarge.copy(color = TvColors.text),
                cursorBrush = SolidColor(accent),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { submit(state.text) }),
                decorationBox = { field ->
                    Box(contentAlignment = Alignment.CenterStart) {
                        if (state.text.isEmpty()) {
                            Text(
                                if (lockedInfo != null) "搜索 ${lockedInfo.label}…" else "搜索视频、剧集或作者",
                                color = TvColors.textDim,
                                style = MaterialTheme.typography.bodyLarge,
                            )
                        }
                        field()
                    }
                },
            )
            if (state.text.isNotEmpty()) PillButton("清空", vm::clearInput)
            PillButton("搜索", { submit(state.text) }, selected = true)
        }
        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
            val listWidth = maxWidth
            val gridInset = if (LocalCompactTouch.current) 0.dp else 4.dp
            val listState = rememberLazyListState()
            val submission = state.submission
            val ready = submission?.load?.valueOrNull
            val primaryGridSection = remember(submission?.mode, ready) {
                if (submission?.mode == null) null
                else ready?.sections?.lastOrNull { it.renderAsGrid(singleMode = true) && it.nextCursor.isNotEmpty() }
            }
            if (primaryGridSection != null) {
                LaunchedEffect(listState, primaryGridSection.sectionKey, primaryGridSection.nextCursor, primaryGridSection.items.size) {
                    snapshotFlow {
                        val layout = listState.layoutInfo
                        val total = layout.totalItemsCount
                        val last = layout.visibleItemsInfo.lastOrNull()?.index
                        last != null && total > 0 && last >= total - 3
                    }.collect { nearEnd ->
                        if (nearEnd) vm.loadMoreSearch(primaryGridSection)
                    }
                }
            }
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
                verticalArrangement = Arrangement.spacedBy(12.dp),
                contentPadding = PaddingValues(bottom = 24.dp),
            ) {
                if (state.text.isBlank()) {
                    if (state.suggest.recent.isNotEmpty()) item {
                        SearchWords("最近搜索", state.suggest.recent, ::submit)
                        PillButton("清空最近搜索", { vm.deleteRecent("") })
                    }
                    if (state.suggest.hot.isNotEmpty()) item { SearchWords("热搜", state.suggest.hot, ::submit) }
                } else if (state.suggest.suggestions.isNotEmpty()) {
                    item { SearchWords("猜你想搜", state.suggest.suggestions, ::submit) }
                }
                val query = state.text.trim().ifEmpty { submission?.query.orEmpty() }
                if (locked == null && query.isNotEmpty()) item { SearchScopeButton(query, submission, ::submit) }
                if (submission != null) item { SearchFilters(vm, submission) }
                if (submission != null) when (val result = submission.load) {
                    Load.Loading -> item { StatusMessage("正在搜索「${submission.query}」…") }
                    is Load.Failed -> item { ErrorPane(vm, result.error, retry = vm::retrySearch) }
                    is Load.Ready -> searchResultItems(vm, submission, result.value, listWidth, isTv = false, gridInset = gridInset)
                }
            }
        }
    }
}

@Composable
private fun SearchWords(title: String, words: List<String>, search: (String) -> Unit) {
    Text(title, style = MaterialTheme.typography.titleSmall, color = TvColors.textDim)
    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(vertical = 8.dp)) {
        items(words.distinct(), key = { it }) { word -> PillButton(word, { search(word) }) }
    }
}

// ------------------------------------------------------------------ history

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun HistoryPane(vm: AppViewModel) {
    if (LocalCompactTouch.current) {
        PhoneLibraryScreen(vm)
        return
    }
    val isTv = LocalIsTv.current
    val picks = vm.historyPicks
    Column(Modifier.fillMaxSize().padding(top = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("继续观看 · 七端同步", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
            val shown = vm.history.valueOrNull.orEmpty()
            // One button both enters and leaves 批量删除, so the focus on it stays put (#887).
            if (shown.isNotEmpty() || picks != null) {
                PillButton(if (picks == null) "批量删除" else "完成", { if (picks == null) vm.startHistoryPicks() else vm.endHistoryPicks() })
            }
            if (picks == null && shown.any { it.source == Mode.YOUTUBE }) {
                ConfirmTwice("清空 YouTube 观看记录", "再按一次确认清空", vm::clearYouTubeHistory) { label, armed, tap ->
                    PillButton(label, tap, selected = armed)
                }
            }
            if (picks != null) {
                HistoryPickActions(vm, picks, shown)
            } else if (isTv) {
                KeyHint("长按 OK", "删除记录")
            } else {
                Text("长按删除", style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
            }
        }
        when (val h = vm.history) {
            Load.Loading -> StatusMessage("加载中…")
            is Load.Failed -> ErrorPane(vm, h.error, retry = vm::refreshHistory)
            is Load.Ready -> if (h.value.isEmpty()) {
                StatusMessage(if (vm.settings.incognito) INCOGNITO_HISTORY_NOTE else "还没有观看记录")
            } else {
                BoxWithConstraints(Modifier.fillMaxSize()) {
                    val columns = if (isTv) 4 else tabletColumns(maxWidth - 12.dp, cardWidth(Aspect.LANDSCAPE), 16.dp)
                    CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
                        LazyVerticalGrid(
                            GridCells.Fixed(columns),
                            Modifier.fillMaxSize().focusRestorer(),
                            contentPadding = PaddingValues(top = 16.dp, bottom = if (isTv) 120.dp else 20.dp, start = 6.dp, end = 6.dp),
                            horizontalArrangement = Arrangement.spacedBy(16.dp),
                            verticalArrangement = Arrangement.spacedBy(18.dp),
                        ) {
                            itemsIndexed(h.value, key = { i, c -> "${c.source.id}:${c.id}:$i" }) { i, card ->
                                val focusKey = "history/${card.source.id}/${card.id}/$i"
                                MediaCardView(
                                    card.copy(badge = card.badge.ifEmpty { vm.modeInfo(card.source).label }),
                                    Aspect.LANDSCAPE,
                                    width = null,
                                    onClick = { if (picks != null) vm.toggleHistoryPick(card) else vm.openCard(card) },
                                    onLongClick = { if (picks != null) vm.toggleHistoryPick(card) else vm.openCardMenu(card, focusKey, h.value, null) },
                                    onFocused = { vm.onCardFocused(card, focusKey, h.value, null) },
                                    restoreFocus = vm.restoreFocusKey == focusKey || (i == 0 && vm.restoreFocusKey == FOCUS_FIRST),
                                    onRestored = { vm.restoreFocusKey = null },
                                    picked = picks?.let { vm.historyPickKey(card) in it },
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * 批量删除's actions: pick all or none, and delete the picked after a second press,
 * the first only arming it so a stray OK deletes nothing (#887).
 */
@Composable
private fun HistoryPickActions(vm: AppViewModel, picks: Set<String>, shown: List<MediaCard>) {
    var armed by remember { mutableStateOf(false) }
    LaunchedEffect(picks) { armed = false }
    val allPicked = shown.isNotEmpty() && shown.all { vm.historyPickKey(it) in picks }
    PillButton(if (allPicked) "全不选" else "全选", vm::toggleAllHistoryPicks)
    PillButton(
        when {
            picks.isEmpty() -> "删除所选"
            armed -> "确认删除 ${picks.size} 条"
            else -> "删除所选（${picks.size}）"
        },
        { if (armed || picks.isEmpty()) vm.deletePickedHistory() else armed = true },
        selected = armed,
        onFocus = { if (!it) armed = false },
    )
    KeyHint("返回", "退出")
}

// ------------------------------------------------------------------ settings

private fun <T> cycle(options: List<T>, current: T): T = options[(options.indexOf(current) + 1).mod(options.size)]

private fun pct(v: Float) = "${(v * 100).toInt()}%"

private val biliAudioTiers = linkedMapOf(
    "" to "最高（含杜比）",
    "flac" to "无损（跳过杜比）",
    "192k" to "高音质 192K",
    "132k" to "标准 132K",
    "64k" to "流畅 64K",
)

internal fun biliAudioTierLabel(tier: String) = biliAudioTiers[tier] ?: biliAudioTiers.getValue("")
internal fun nextBiliAudioTier(tier: String) = cycle(biliAudioTiers.keys.toList(), tier)

/**
 * Settings.PreferredQuality's values (internal/core qualityRank and 最高画质), "" for Douyin's 智能,
 * named as the player's 画质 menu names them (#835).
 */
internal val PREFERRED_QUALITIES = listOf("", "最高画质", "4K", "2K", "1080P", "720P", "540P")

/** Settings.DouyinLiveQuality's values (internal/core liveQualityRanks and 最高画质), "" for 智能 (#835). */
internal val DOUYIN_LIVE_QUALITIES = listOf("", "最高画质", "原画", "蓝光", "超清", "高清", "标清", "流畅")

/** A Douyin quality preference as the settings show it: "" is 智能, as in the player. */
internal fun douyinQualityLabel(quality: String): String = quality.ifEmpty { "智能" }
private val HONGGUO_RESOLUTIONS = listOf(0, 1080, 720, 540, 480, 360)

/** Settings.YouTubeQuality's heights (internal/core youtubeQualities, the desktop's 固定画质), 0 for 自动. */
internal val YOUTUBE_QUALITIES = listOf(0, 2160, 1440, 1080, 720, 480, 360, 240, 144)

internal fun youtubeQualityLabel(height: Int): String = when (height) {
    0 -> "自动"
    2160 -> "4K（2160p）"
    1440 -> "2K（1440p）"
    else -> "${height}p"
}

internal fun nextYouTubeQuality(height: Int): Int = cycle(YOUTUBE_QUALITIES, height)

internal enum class SettingsCategory(val title: String) {
    GENERAL("通用与播放"),
    DANMAKU_SUBTITLE("弹幕与字幕"),
    PLATFORMS("平台管理"),
    PLATFORM_ACCOUNTS("平台与账号"),
}

internal data class PlatformSettingsVisibility(
    val showShortVideoQuality: Boolean,
    val showShortVideoSkipLive: Boolean,
    val showDouyinOptions: Boolean,
    val showTikTokRegion: Boolean,
    val accountModes: List<Mode>,
)

internal fun platformSettingsVisibility(
    hiddenModes: Set<Mode>,
    modeInfos: List<ModeInfo> = emptyList(),
): PlatformSettingsVisibility {
    val douyinVisible = Mode.DOUYIN !in hiddenModes
    val tiktokVisible = Mode.TIKTOK !in hiddenModes
    val shortVideoVisible = douyinVisible || tiktokVisible
    return PlatformSettingsVisibility(
        showShortVideoQuality = shortVideoVisible,
        showShortVideoSkipLive = shortVideoVisible,
        showDouyinOptions = douyinVisible,
        showTikTokRegion = tiktokVisible,
        accountModes = accountSettingsModes(hiddenModes, modeInfos),
    )
}

internal fun shortVideoSettingsHeader(hiddenModes: Set<Mode>): String = when {
    Mode.DOUYIN !in hiddenModes && Mode.TIKTOK !in hiddenModes -> "抖音 / TikTok"
    Mode.DOUYIN !in hiddenModes -> "抖音"
    else -> "TikTok"
}

internal fun tvboxProxySummary(s: TvSettings): String = when {
    !s.tvboxUseProxy -> "关（默认直连）"
    s.proxyUrl.isNotEmpty() -> "开 · ${s.proxyUrl}"
    else -> "开 · 跟随系统代理"
}

internal fun nextDefaultMode(
    current: Mode,
    hiddenModes: Set<Mode>,
    modeInfos: List<ModeInfo> = emptyList(),
): Mode {
    val visible = ModeGroup.visibleModes(hiddenModes, modeInfos)
    if (visible.isEmpty()) return current
    val idx = visible.indexOf(current)
    return if (idx < 0) visible.first() else visible[(idx + 1).mod(visible.size)]
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SettingsPane(vm: AppViewModel) {
    // Phones and tablets get the touch settings; only TV renders the pane below.
    if (!LocalIsTv.current) {
        PhoneSettingsScreen(vm)
        return
    }
    val s = vm.settings
    val hidden = vm.hiddenModes
    val isTv = LocalIsTv.current
    val category = vm.settingsCategory
    var picksExpanded by rememberSaveable { mutableStateOf(false) }
    val tabRequesters = remember { SettingsCategory.entries.associateWith { FocusRequester() } }
    val selectedTabFocus = tabRequesters.getValue(category)
    fun set(t: (TvSettings) -> TvSettings) = vm.updateSettings(t)

    if (isTv) LaunchedEffect(vm.pendingSettingsCategoryFocus) {
        val target = vm.pendingSettingsCategoryFocus ?: return@LaunchedEffect
        repeat(3) {
            withFrameNanos { }
            if (runCatching { tabRequesters.getValue(target).requestFocus() }.getOrDefault(false)) {
                vm.pendingSettingsCategoryFocus = null
                return@LaunchedEffect
            }
        }
        vm.pendingSettingsCategoryFocus = null
    }

    Column(
        Modifier.fillMaxSize().padding(top = 8.dp, end = if (isTv) 120.dp else 0.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text("设置", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
        LazyRow(
            modifier = Modifier.fillMaxWidth().focusRestorer(selectedTabFocus),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            contentPadding = PaddingValues(vertical = 6.dp, horizontal = 6.dp),
        ) {
            items(SettingsCategory.entries, key = { it.name }) { tab ->
                PillButton(
                    text = tab.title,
                    onClick = { vm.settingsCategory = tab },
                    modifier = if (isTv) Modifier.focusRequester(tabRequesters.getValue(tab)) else Modifier,
                    selected = category == tab,
                    onFocus = if (isTv) {
                        { focused ->
                            if (focused) {
                                vm.onNonCardContentFocused()
                                vm.settingsCategory = tab
                            }
                        }
                    } else null,
                )
            }
        }
        key(category) {
            CompositionLocalProvider(LocalBringIntoViewSpec provides PivotSpec(0.4f)) {
                LazyColumn(
                    Modifier.weight(1f).fillMaxWidth().focusRestorer(),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                    contentPadding = PaddingValues(top = 4.dp, bottom = if (isTv) 120.dp else 20.dp),
                ) {
                    when (category) {
                        SettingsCategory.GENERAL -> generalSettingsItems(vm, s, hidden, isTv, ::set)
                        SettingsCategory.DANMAKU_SUBTITLE -> danmakuSubtitleSettingsItems(s, ::set)
                        SettingsCategory.PLATFORMS -> platformManagementItems(vm, s, hidden, ::set)
                        SettingsCategory.PLATFORM_ACCOUNTS -> platformAccountSettingsItems(vm, s, hidden, isTv, ::set, picksExpanded) {
                            picksExpanded = !picksExpanded
                        }
                    }
                }
            }
        }
    }
}

private fun LazyListScope.generalSettingsItems(
    vm: AppViewModel,
    s: TvSettings,
    hidden: Set<Mode>,
    isTv: Boolean,
    set: ((TvSettings) -> TvSettings) -> Unit,
) {
    val effectiveDefault = if (s.defaultMode in hidden) ModeGroup.visibleModes(hidden, vm.modes).firstOrNull() ?: s.defaultMode else s.defaultMode
    item { SettingsHeader("启动与播放") }
    item {
        // Keep the playback controls composed together as TV focus scrolls to the timer.
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SettingRow("默认启动平台", vm.modeInfo(effectiveDefault).label) {
                set { it.copy(defaultMode = nextDefaultMode(it.defaultMode, hidden, vm.modes)) }
            }
            SettingRow("自动连播下一集", onOff(s.autoplayNext)) { set { it.copy(autoplayNext = !it.autoplayNext) } }
            SettingRow("跳过片头片尾", onOff(s.skipIntroOutro)) { set { it.copy(skipIntroOutro = !it.skipIntroOutro) } }
            BoxWithConstraints(Modifier.fillMaxWidth()) {
                androidx.compose.foundation.layout.FlowRow(
                    maxItemsInEachRow = if (maxWidth >= 560.dp) 2 else 1,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(Modifier.weight(1f)) {
                        SettingRow("音量均衡", onOff(s.loudnessNorm)) { set { it.copy(loudnessNorm = !it.loudnessNorm) } }
                    }
                    Box(Modifier.weight(1f)) {
                        val rates = dev.margbug.mydouyin.tv.player.PlaybackController
                        SettingRow("默认播放倍速", "${rates.normalizeDefaultSpeed(s.defaultSpeed)}x") {
                            set { it.copy(defaultSpeed = cycle(rates.SPEEDS, rates.normalizeDefaultSpeed(it.defaultSpeed))) }
                        }
                    }
                }
            }
        }
    }
    item {
        SettingRow(
            label = "定时关闭",
            value = sleepTimerSettingsSummary(vm.sleepTimer.state, vm.sleepSettings),
            valueColor = if (vm.sleepTimer.state.isActive || vm.sleepSettings.daily) LocalAccent.current else TvColors.textDim,
        ) {
            vm.openSleepTimerModal()
        }
    }
    if (isTv) item {
        SettingRow("遥控器上下键行为", vm.tvUpDownKeyBehavior.label) {
            vm.cycleTvUpDownKeyBehavior()
        }
    }
    item { SettingsHeader("外观") }
    item {
        SettingRow("外观主题", vm.themeMode.label) {
            vm.cycleThemeMode()
        }
    }
    item { SettingRow("界面模式", vm.interfaceMode.label) { vm.cycleInterfaceMode() } }
    item {
        if (isTv) {
            SettingRow("播放时间显示", vm.tvPlayerClockMode.label) { vm.cycleTvPlayerClockMode() }
        } else {
            SettingRow("屏幕方向", vm.touchOrientation.label) { vm.cycleTouchOrientation() }
        }
    }
    if (isTv) item { SettingRow("短视频底部进度条", if (vm.tvShortProgressHidden) "隐藏" else "显示") { vm.toggleTvShortProgressHidden() } }
    item { SettingRow("竖屏氛围光", if (s.oledPureBlack) "OLED 纯黑" else "柔光") { set { it.copy(oledPureBlack = !it.oledPureBlack) } } }
    item {
        SettingRow("短视频画面缩放", s.shortVideoScale.label) {
            set { it.copy(shortVideoScale = cycle(VideoScaleMode.entries, it.shortVideoScale)) }
        }
    }
    item { SettingsHeader("浏览与隐私") }
    item {
        SettingRow("进入抖音 / 红果 / TikTok 时刷新新内容", onOff(s.refreshOnEnter)) { set { it.copy(refreshOnEnter = !it.refreshOnEnter) } }
    }
    item {
        SettingRow("无痕模式（停止并隐藏观看记录）", onOff(s.incognito)) { set { it.copy(incognito = !it.incognito) } }
    }
    item { SettingsHeader("版本与更新") }
    item { SettingRow("当前版本", appVersionLine(LocalContext.current)) { vm.checkUpdate() } }
    item { SettingRow("检查更新", updateLabel(vm.update)) { vm.checkUpdate() } }
    item { SettingRow("诊断信息", "查看与复制") { vm.openDiagnostics() } }
    vm.update.release?.let { release -> item(key = "update-card") { UpdateCard(vm, vm.update, release) } }
}

private fun LazyListScope.danmakuSubtitleSettingsItems(
    s: TvSettings,
    set: ((TvSettings) -> TvSettings) -> Unit,
) {
    item { SettingsHeader("弹幕") }
    item { SettingRow("弹幕", onOff(s.danmakuEnabled)) { set { it.copy(danmakuEnabled = !it.danmakuEnabled) } } }
    item { SettingRow("密度", pct(s.danmakuDensity)) { set { it.copy(danmakuDensity = cycle(listOf(0.3f, 0.6f, 1f), it.danmakuDensity)) } } }
    item { SettingRow("字号", pct(s.danmakuFontScale)) { set { it.copy(danmakuFontScale = cycle(listOf(0.8f, 1f, 1.2f, 1.4f), it.danmakuFontScale)) } } }
    item { SettingRow("不透明度", pct(s.danmakuOpacity)) { set { it.copy(danmakuOpacity = cycle(listOf(0.5f, 0.7f, 0.85f, 1f), it.danmakuOpacity)) } } }
    item { SettingRow("显示区域", "顶部 ${pct(s.danmakuArea)}") { set { it.copy(danmakuArea = cycle(listOf(0.25f, 0.35f, 0.5f, 1f), it.danmakuArea)) } } }
    item { SettingRow("最多行数", danmakuLinesLabel(s.danmakuLines)) { set { it.copy(danmakuLines = cycle(DANMAKU_LINES, it.danmakuLines)) } } }
    item { SettingsHeader("字幕") }
    item { SettingRow("字幕", onOff(s.subtitlesEnabled)) { set { it.copy(subtitlesEnabled = !it.subtitlesEnabled) } } }
    item { SettingRow("中英双语", onOff(s.subtitlesBilingual)) { set { it.copy(subtitlesBilingual = !it.subtitlesBilingual) } } }
    item { SettingRow("字号", pct(s.subtitleFontScale)) { set { it.copy(subtitleFontScale = cycle(listOf(0.8f, 1f, 1.2f, 1.5f), it.subtitleFontScale)) } } }
}

private fun LazyListScope.platformManagementItems(
    vm: AppViewModel,
    s: TvSettings,
    hidden: Set<Mode>,
    set: ((TvSettings) -> TvSettings) -> Unit,
) {
    item { SettingsHeader("新增平台策略") }
    item {
        SettingRow(
            label = "后续新增平台默认状态",
            value = if (s.newModesDisabled) "默认隐藏" else "默认启用",
            valueColor = if (s.newModesDisabled) TvColors.textDim else TvColors.ok,
        ) {
            set { it.copy(newModesDisabled = !it.newModesDisabled) }
        }
    }
    ModeGroup.entries.forEach { group ->
        val groupModes = group.modes(vm.modes)
        if (groupModes.isEmpty()) return@forEach
        item(key = "grp-${group.name}") { SettingsHeader(group.title) }
        items(groupModes, key = { "vis-${it.id}" }) { m ->
            val enabled = m !in hidden
            val info = vm.modeInfo(m)
            SettingRow(
                label = "${info.label} · ${info.name}",
                value = if (enabled) "已启用" else "已隐藏",
                valueColor = if (enabled) TvColors.ok else TvColors.textFaint,
            ) {
                vm.toggleModeVisibility(m)
            }
        }
    }
}

private fun LazyListScope.platformAccountSettingsItems(
    vm: AppViewModel,
    s: TvSettings,
    hidden: Set<Mode>,
    isTv: Boolean,
    set: ((TvSettings) -> TvSettings) -> Unit,
    picksExpanded: Boolean,
    togglePicks: () -> Unit,
) {
    item {
        var marketOpen by rememberSaveable { mutableStateOf(false) }
        SettingRow("插件市场", "安装与管理插件") { marketOpen = true }
        if (marketOpen) TvPluginMarketDialog(vm) { marketOpen = false }
    }
    val configurablePlugins = vm.modes.filter { it.id !in hidden && vm.modeSupportsPluginSettings(it.id) }
    if (configurablePlugins.isNotEmpty()) {
        item { SettingsHeader("插件设置") }
        items(configurablePlugins, key = { "plugin-settings-${it.id.id}" }) { info ->
            SettingRow(
                label = "${info.label} · 插件设置",
                value = if (info.signedIn) "已连接" else "配置",
                valueColor = if (info.signedIn) TvColors.ok else TvColors.textDim,
            ) {
                vm.openPluginSettings(info.id)
            }
        }
    }
    val vis = platformSettingsVisibility(hidden, vm.modes)
    if (vis.showShortVideoQuality || vis.showShortVideoSkipLive || vis.showDouyinOptions || vis.showTikTokRegion) {
        item { SettingsHeader(shortVideoSettingsHeader(hidden)) }
        if (vis.showShortVideoQuality) {
            item {
                SettingRow("短视频偏好分辨率", douyinQualityLabel(s.preferredQuality)) {
                    set { it.copy(preferredQuality = cycle(PREFERRED_QUALITIES, it.preferredQuality)) }
                }
            }
        }
        if (vis.showDouyinOptions) {
            item {
                SettingRow("抖音直播清晰度", douyinQualityLabel(s.douyinLiveQuality)) {
                    set { it.copy(douyinLiveQuality = cycle(DOUYIN_LIVE_QUALITIES, it.douyinLiveQuality)) }
                }
            }
        }
        if (vis.showShortVideoSkipLive) {
            item { SettingRow("刷视频时跳过直播", onOff(s.skipLive)) { set { it.copy(skipLive = !it.skipLive) } } }
        }
        if (vis.showDouyinOptions) {
            item {
                LaunchedEffect(Unit) { vm.loadDouyinChannelCatalog() }
                SettingRow("抖音热搜榜", onOff(!s.hideDouyinHot)) {
                    set { it.copy(hideDouyinHot = !it.hideDouyinHot) }
                }
            }
            items(vm.douyinChannelCatalog, key = { "douyin-tab:${it.id}" }) { tab ->
                SettingRow("抖音「${tab.title}」栏目", onOff(tab.id !in s.hiddenDouyinChannels)) {
                    vm.toggleDouyinChannel(tab.id)
                }
            }
            if (s.douyinPickTabs.isNotEmpty()) {
                item {
                    SettingRow(
                        stringResource(R.string.pick_tabs_manage),
                        stringResource(if (picksExpanded) R.string.pick_tabs_collapse else R.string.pick_tabs_expand),
                        onClick = togglePicks,
                    )
                }
                if (picksExpanded) {
                    item {
                        SettingRow(stringResource(R.string.pick_tabs_reset), "") {
                            set { it.copy(hiddenDouyinPickTabs = emptyList()) }
                        }
                    }
                    items(s.douyinPickTabs, key = { "douyin-pick:${it.value}" }) { tab ->
                        SettingRow(tab.label, onOff(tab.pickId !in s.hiddenDouyinPickTabs)) {
                            vm.toggleDouyinPickTab(tab.pickId)
                        }
                    }
                }
            }
        }
        if (vis.showTikTokRegion) {
            item {
                SettingRow("TikTok 地区", s.tiktokRegion) {
                    set { it.copy(tiktokRegion = cycle(listOf("US", "JP", "GB", "SG", "TW", "KR", "DE"), it.tiktokRegion)) }
                }
            }
        }
    }
    if (Mode.HONGGUO !in hidden) {
        item { SettingsHeader("红果短剧") }
        item {
            val label = if (s.hongguoResolution == 0) "自动" else "${s.hongguoResolution}p"
            SettingRow("红果偏好分辨率", label) {
                set { it.copy(hongguoResolution = cycle(HONGGUO_RESOLUTIONS, it.hongguoResolution)) }
            }
        }
    }
    if (Mode.BILI !in hidden) {
        item { SettingsHeader("哔哩哔哩") }
        item {
            SettingRow("B 站默认最高音质", biliAudioTierLabel(s.biliAudioQuality)) {
                set { it.copy(biliAudioQuality = nextBiliAudioTier(it.biliAudioQuality)) }
            }
        }
        item { SettingRow("B 站空降助手", biliSponsorSummary(s)) { set { it.copy(biliSponsor = !it.biliSponsor) } } }
        if (s.biliSponsor) item { BiliSponsorServerField(vm) }
    }
    if (Mode.YOUTUBE !in hidden) {
        item { SettingsHeader("YouTube") }
        item {
            SettingRow("YouTube 默认画质", youtubeQualityLabel(s.youtubeQuality)) {
                set { it.copy(youtubeQuality = nextYouTubeQuality(it.youtubeQuality)) }
            }
        }
        item { SettingRow("YouTube 浏览布局", if (vm.youtubeList) "单列列表" else "网格") { vm.toggleYouTubeLayout() } }
        item {
            SettingRow("YouTube 空降助手（SponsorBlock）", if (vm.youtubeSponsorBlock) "开 · 跳过赞助、片头与片尾" else "关") {
                vm.setYouTubeSponsorBlock(!vm.youtubeSponsorBlock)
            }
        }
    }
    item { SettingsHeader("网络与代理") }
    item { SettingRow("海外代理（YouTube / TikTok）", s.proxyUrl.ifEmpty { "跟随系统" } + " · 用手机修改") { vm.openPhoneRemote() } }
    item {
        SettingRow(
            label = "MyTV（影视）使用代理",
            value = tvboxProxySummary(s),
            valueColor = if (s.tvboxUseProxy) LocalAccent.current else TvColors.textDim,
        ) {
            set { it.copy(tvboxUseProxy = !it.tvboxUseProxy) }
        }
    }
    if (Mode.TVBOX !in hidden) {
        item { LocalT3Setting(vm) }
        item {
            SettingRow(TVBOX_DISK_TAB_SETTING, if (s.hideTvboxDisk) "关 · 网盘仍在片源里管理" else "开") {
                set { it.copy(hideTvboxDisk = !it.hideTvboxDisk) }
            }
        }
    }
    if (vis.accountModes.isNotEmpty()) {
        item { SettingsHeader("平台账号") }
        items(vis.accountModes, key = { "acct-${it.id}" }) { m -> // MyTV has no account
            val st = vm.auth.modes[m.id]
            val info = vm.modeInfo(m)
            val signedIn = st?.signedIn ?: info.signedIn
            val action = when {
                signedIn -> listOfNotNull(
                    "已登录",
                    st?.account?.takeIf { it.isNotBlank() },
                    if (st?.multiAccount == true) "切换 / 添加账号" else "管理",
                ).joinToString(" · ")
                m == Mode.LIVE -> "未导入 · 用手机导入虎牙/斗鱼 Cookie"
                !isTv && WebLoginSite.forMode(m) != null -> "未登录 · 网页登录"
                !modeSupportsQrLogin(m, info) -> "未登录 · 手机导入 / 桌面伴侣"
                isTv -> "未登录 · OK 扫码"
                else -> "未登录 · 扫码登录"
            }
            SettingRow(info.label, action) {
                when {
                    signedIn -> vm.openAccount(m)
                    m == Mode.LIVE -> vm.openPhoneRemote()
                    !isTv && WebLoginSite.forMode(m) != null -> vm.startLogin(m, preferWeb = true)
                    !modeSupportsQrLogin(m, info) -> vm.openPhoneRemote(m)
                    else -> vm.startLogin(m, preferWeb = !isTv)
                }
            }
        }
    }
}

private fun updateLabel(u: UpdateUi): String = when (u) {
    UpdateUi.Idle -> "检查"
    UpdateUi.Checking -> "检查中…"
    is UpdateUi.Latest -> "已是最新（${u.version}）"
    is UpdateUi.Found -> "发现新版本 ${u.update.latest}"
    is UpdateUi.Downloading -> "下载中"
    is UpdateUi.Ready -> when {
        u.installing -> "准备安装中…"
        u.needsPermission -> "等待允许安装"
        else -> "已下载"
    }
    is UpdateUi.Failed -> if (u.update == null) "${u.message} · 重试" else "更新出错"
}

private fun mb(bytes: Long) = "%.1f MB".format(bytes / 1048576.0)

/** The found release: its notes, and one button whose action follows the download, so focus stays on it. */
@Composable
private fun UpdateCard(vm: AppViewModel, u: UpdateUi, release: TvUpdate) {
    Column(
        Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(12.dp)).padding(18.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("新版本 ${release.latest}（当前 ${release.current}）", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
        ReleaseNotes(plainNotes(release.notes))
        Text("覆盖安装，设置、登录和观看记录都会保留。", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
        when (u) {
            is UpdateUi.Downloading -> {
                val fraction = if (u.total > 0) (u.done.toFloat() / u.total).coerceIn(0f, 1f) else 0f
                Box(Modifier.fillMaxWidth().height(6.dp).background(TvColors.surfaceHigh, RoundedCornerShape(3.dp))) {
                    Box(Modifier.fillMaxWidth(fraction).fillMaxHeight().background(LocalAccent.current, RoundedCornerShape(3.dp)))
                }
                Text(
                    if (u.total > 0) "${(fraction * 100).toInt()}% · ${mb(u.done)} / ${mb(u.total)}" else mb(u.done),
                    style = MaterialTheme.typography.bodySmall,
                    color = TvColors.textDim,
                )
            }
            is UpdateUi.Ready -> when {
                u.installing -> Text(
                    "正在校验并写入系统安装程序…",
                    style = MaterialTheme.typography.bodySmall,
                    color = TvColors.textDim,
                )
                u.needsPermission -> Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        "系统还没允许 MyDouyin 安装应用：可点「去允许安装」在系统设置中开启；部分电视（如小米电视）无独立开关，可直接点「直接尝试安装」。",
                        style = MaterialTheme.typography.bodySmall,
                        color = TvColors.textDim,
                    )
                    if (u.path.isNotBlank()) {
                        Text(
                            "安装包路径：${u.path}",
                            style = MaterialTheme.typography.labelSmall,
                            color = TvColors.textFaint,
                        )
                    }
                }
            }
            is UpdateUi.Failed -> Text(u.message, style = MaterialTheme.typography.bodySmall, color = TvColors.danger)
            else -> Unit
        }
        if (u is UpdateUi.Ready && u.needsPermission && !u.installing) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                PillButton("去允许安装", vm::allowInstalls, selected = !u.permissionAttempted)
                PillButton("直接尝试安装", { vm.installUpdate(force = true) }, selected = u.permissionAttempted)
            }
        } else {
            val (label, action) = when (u) {
                is UpdateUi.Downloading -> "取消下载" to vm::cancelUpdate
                is UpdateUi.Ready -> if (u.installing) "准备安装中…" to {} else "安装" to { vm.installUpdate() }
                is UpdateUi.Failed -> "重试下载" to vm::downloadUpdate
                else -> "下载并安装" to vm::downloadUpdate
            }
            PillButton(label, action, selected = true)
        }
    }
}

/** Release notes in a box the remote scrolls: Up and Down move the text until it ends, then move focus on. */
@Composable
private fun ReleaseNotes(notes: String) {
    val scroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    var focused by remember { mutableStateOf(false) }
    Box(
        Modifier.fillMaxWidth().heightIn(max = 240.dp)
            .background(if (focused) TvColors.surfaceHigh else TvColors.ground, RoundedCornerShape(10.dp))
            .border(TvDims.focusBorder, if (focused) TvColors.focusRing else Color.Transparent, RoundedCornerShape(10.dp))
            .onFocusChanged { focused = it.isFocused }
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                val step = scroll.viewportSize * 0.8f
                when {
                    e.key == Key.DirectionDown && scroll.value < scroll.maxValue -> { scope.launch { scroll.animateScrollBy(step) }; true }
                    e.key == Key.DirectionUp && scroll.value > 0 -> { scope.launch { scroll.animateScrollBy(-step) }; true }
                    else -> false
                }
            }
            .focusable()
            .verticalScroll(scroll)
            .padding(14.dp),
    ) {
        Text(notes.ifEmpty { "这个版本没有更新说明" }, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
    }
}

private fun onOff(v: Boolean) = if (v) "开" else "关"

internal fun modeSupportsAccount(mode: Mode, info: ModeInfo? = null): Boolean {
    if (mode == Mode.TVBOX) return false
    if (info?.isPlugin == true || mode !in Mode.entries) {
        val caps = info?.capabilities.orEmpty()
        return caps.isEmpty() || caps.any { it.equals(CAP_COOKIE_AUTH, ignoreCase = true) || it.equals(CAP_QR_LOGIN, ignoreCase = true) }
    }
    return true
}

internal fun accountSettingsModes(
    hiddenModes: Set<Mode> = emptySet(),
    modeInfos: List<ModeInfo> = emptyList(),
): List<Mode> =
    ModeGroup.allModes(modeInfos).filter { m ->
        m !in hiddenModes && modeSupportsAccount(m, modeInfos.firstOrNull { it.id == m })
    }

@Composable
private fun SettingsHeader(text: String) {
    Text(text, style = MaterialTheme.typography.titleMedium, color = LocalAccent.current, modifier = Modifier.padding(top = 14.dp, bottom = 2.dp))
}

@Composable
internal fun SettingRow(
    label: String,
    value: String,
    valueColor: Color = TvColors.textDim,
    onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    val labelStyle = MaterialTheme.typography.bodyLarge
    TvSurface(
        onClick = onClick,
        modifier = Modifier.fillMaxWidth().height(52.dp),
        shape = RoundedCornerShape(12.dp),
        onFocus = { focused = it },
        focusScale = 1.0f,
    ) {
        Row(Modifier.fillMaxSize().padding(horizontal = 18.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                label,
                style = if (focused) labelStyle.copy(fontWeight = FontWeight.SemiBold) else labelStyle,
                color = if (focused) TvColors.focusText else TvColors.text,
                modifier = Modifier.weight(1f),
            )
            Text(
                value,
                style = MaterialTheme.typography.bodyMedium,
                color = if (focused && valueColor == TvColors.textDim) TvColors.text else valueColor,
            )
        }
    }
}

// ------------------------------------------------------------------ companion

@Composable
fun CompanionPane(vm: AppViewModel) {
    if (!LocalIsTv.current) {
        PhoneCompanionScreen(vm)
        return
    }
    val isTv = LocalIsTv.current
    val accent = LocalAccent.current
    val c = vm.companion
    val pairing = vm.pairing
    val manualOpen = vm.companionManualOpen
    var manualInput by remember { mutableStateOf("") }
    var manualError by remember { mutableStateOf("") }
    val discoverFocus = remember { FocusRequester() }
    val manualFocus = remember { FocusRequester() }
    var wasManualOpen by remember { mutableStateOf(false) }
    var wasPairing by remember { mutableStateOf(false) }
    val savedById = remember(c.saved) { c.saved.associateBy { it.peerId } }
    LaunchedEffect(manualOpen, pairing != null) {
        if (pairing != null) {
            wasPairing = true
        } else if (wasPairing) {
            wasPairing = false
            if (isTv && !runCatching { discoverFocus.requestFocus() }.getOrDefault(false)) {
                withFrameNanos { }
                runCatching { discoverFocus.requestFocus() }
            }
        }
        if (manualOpen) {
            wasManualOpen = true
        } else if (wasManualOpen) {
            wasManualOpen = false
            if (pairing == null && isTv && !runCatching { manualFocus.requestFocus() }.getOrDefault(false)) {
                withFrameNanos { }
                runCatching { manualFocus.requestFocus() }
            }
        }
    }
    Column(
        Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(top = 8.dp, end = if (isTv) 80.dp else 0.dp, bottom = 24.dp)
            .focusRestorer(),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text("桌面 / NAS 伴侣", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
        Text(
            "电脑上的 MyDouyin 打开「客厅伴侣服务」后，电视可以一键同步订阅、登录与观看记录，并把 YouTube 签名、抖音/TikTok 签名和 MyTV 引擎交给电脑来跑。配对过的伴侣会自动保存离线配置，方便在多台电脑 / NAS 之间随时切换。",
            style = MaterialTheme.typography.bodyMedium,
            color = TvColors.textDim,
        )
        Row(
            Modifier.background(TvColors.surface, RoundedCornerShape(14.dp)).padding(18.dp).fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(12.dp).background(if (c.online) TvColors.ok else if (c.paired) Color(0xFFFFB020) else TvColors.textFaint, RoundedCornerShape(6.dp)))
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    when {
                        c.online -> "已连接 ${c.peerName}"
                        c.paired -> "已配对 ${c.peerName}，当前离线"
                        else -> "未配对"
                    },
                    style = MaterialTheme.typography.titleMedium,
                    color = TvColors.text,
                )
                if (c.capabilities.isNotEmpty()) Text("能力：" + c.capabilities.joinToString(" · "), style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                if (c.lastSyncAt.isNotEmpty()) Text("上次同步：${c.lastSyncAt}", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
            }
            if (c.paired && c.saved.isEmpty()) {
                PillButton("立即同步", vm::syncCompanion, selected = true)
                Spacer(Modifier.width(10.dp))
                PillButton("断开", vm::unpairCompanion)
            }
        }
        if (pairing != null) {
            PairingPad(vm, pairing)
            return@Column
        }
        if (c.saved.isNotEmpty()) {
            SectionTitle("历史配对记录 · ${c.saved.size}")
            Column(verticalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                c.saved.forEach { item ->
                    SavedCompanionRow(item = item, vm = vm)
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            PillButton(
                if (vm.peers == Load.Loading) "正在搜索局域网…" else "搜索局域网里的电脑",
                {
                    vm.closeCompanionManual()
                    vm.discoverCompanions()
                },
                modifier = if (isTv) Modifier.focusRequester(discoverFocus) else Modifier,
                leading = Glyph.Search,
            )
            PillButton(
                "手动输入地址",
                {
                    manualError = ""
                    vm.toggleCompanionManual()
                },
                modifier = if (isTv) Modifier.focusRequester(manualFocus) else Modifier,
                selected = manualOpen,
            )
        }
        if (manualOpen) {
            ManualCompanionPad(
                value = manualInput,
                onValueChange = { manualInput = it },
                error = manualError,
                onError = { manualError = it },
                onConfirm = { peer ->
                    vm.beginPairing(peer)
                },
                onCancel = {
                    manualError = ""
                    vm.closeCompanionManual()
                },
            )
        }
        when (val p = vm.peers) {
            null, Load.Loading -> Unit
            is Load.Failed -> Text(p.error.message, color = TvColors.danger)
            is Load.Ready -> if (p.value.isEmpty()) {
                Text(
                    "没找到。确认电脑和电视在同一个 Wi-Fi 且已开启「客厅伴侣服务」；若 5G Wi-Fi 下搜不到，点「手动输入地址」填写电脑显示的 IP:端口。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TvColors.textDim,
                )
            } else {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(12.dp), contentPadding = PaddingValues(4.dp)) {
                    itemsIndexed(p.value, key = { i, peer -> "${peer.host}:${peer.port}:$i" }) { _, peer ->
                        val saved = peer.id.takeIf { it.isNotEmpty() }?.let { savedById[it] }
                        TvSurface(
                            onClick = {
                                if (saved != null) {
                                    vm.activateCompanion(peer.id, peer.name)
                                } else {
                                    vm.beginPairing(peer)
                                }
                            },
                            modifier = Modifier.size(width = 236.dp, height = 96.dp),
                            shape = RoundedCornerShape(14.dp),
                        ) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text(peer.name.ifEmpty { peer.host }, style = MaterialTheme.typography.titleSmall, color = TvColors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text("${peer.host}:${peer.port} · ${peer.version}", style = MaterialTheme.typography.labelSmall, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (saved != null) {
                                    Text(
                                        if (saved.active) "已保存 · 当前使用" else "已保存 · 点击切换",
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
        }
        SectionTitle("WebDAV 云同步")
        WebDavSyncSection(
            vm,
            WebDavColors(text = TvColors.text, dim = TvColors.textDim, faint = TvColors.textFaint, field = TvColors.ground, accent = accent),
        ) { label, onClick -> PillButton(label, onClick) }
    }
}

@Composable
private fun SavedCompanionRow(item: SavedCompanion, vm: AppViewModel) {
    val accent = LocalAccent.current
    val title = item.peerName.ifEmpty { "${item.host}:${item.port}" }
    val dotColor = when {
        item.active && item.online -> TvColors.ok
        item.active -> Color(0xFFFFB020)
        item.hasSnapshot -> accent
        else -> TvColors.textFaint
    }
    val (badgeText, badgeColor) = when {
        item.active && item.online -> "当前使用 · 在线" to TvColors.ok
        item.active && item.hasSnapshot -> "当前使用 · 离线缓存生效中" to Color(0xFFFFB020)
        item.active -> "当前使用 · 离线" to Color(0xFFFFB020)
        item.hasSnapshot -> "离线可用缓存" to accent
        else -> "已配对" to TvColors.textDim
    }
    val subtitle = buildString {
        append("${item.host}:${item.port}")
        if (item.lastSyncAt.isNotEmpty()) {
            append(" · 上次同步：${item.lastSyncAt}")
        }
        if (item.hasSnapshot) {
            append("（已缓存 ${item.snapshotFiles} 项配置）")
        }
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .padding(16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.size(10.dp).background(dotColor, CircleShape))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    title,
                    style = MaterialTheme.typography.titleMedium,
                    color = TvColors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Text(
                    badgeText,
                    style = MaterialTheme.typography.labelSmall,
                    color = badgeColor,
                    maxLines = 1,
                    modifier = Modifier
                        .background(badgeColor.copy(alpha = 0.16f), RoundedCornerShape(6.dp))
                        .padding(horizontal = 8.dp, vertical = 2.dp),
                )
            }
            Text(
                subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = TvColors.textDim,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            if (item.active) {
                PillButton("立即同步", vm::syncCompanion, selected = true)
                PillButton("断开", vm::unpairCompanion)
                PillButton("移除", { vm.removeSavedCompanion(item.peerId) })
            } else {
                PillButton("切换", { vm.activateCompanion(item.peerId, item.peerName) }, selected = true)
                PillButton(
                    "重配对",
                    {
                        vm.beginPairing(
                            CompanionPeer(
                                id = item.peerId,
                                name = item.peerName,
                                host = item.host,
                                port = item.port,
                                version = item.version,
                            ),
                        )
                    },
                )
                PillButton("移除", { vm.removeSavedCompanion(item.peerId) })
            }
        }
    }
}

/** 6-digit pairing code typed with the D-pad (and the number keys on remotes that have them). */
@Composable
private fun PairingPad(vm: AppViewModel, p: PairUi) {
    val isTv = LocalIsTv.current
    val firstDigit = remember { FocusRequester() }
    if (isTv) {
        LaunchedEffect(Unit) {
            withFrameNanos { }
            runCatching { firstDigit.requestFocus() }
        }
    }
    BackHandler { vm.cancelPairing() }
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text("输入「${p.peer.name.ifEmpty { p.peer.host }}」上显示的 6 位配对码", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            (0 until 6).forEach { i ->
                Text(
                    p.code.getOrNull(i)?.toString() ?: "",
                    style = MaterialTheme.typography.headlineMedium,
                    color = TvColors.text,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.size(width = 52.dp, height = 64.dp).background(TvColors.surface, RoundedCornerShape(10.dp)).padding(top = 10.dp),
                )
            }
        }
        if (p.error.isNotEmpty()) Text(p.error, color = TvColors.danger, style = MaterialTheme.typography.bodySmall)
        if (p.busy) Text("正在配对…", color = TvColors.textDim, style = MaterialTheme.typography.bodySmall)
        listOf(listOf("1", "2", "3", "4", "5"), listOf("6", "7", "8", "9", "0", "删除")).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { d ->
                    PillButton(
                        d,
                        { vm.pairDigit(d) },
                        modifier = if (isTv && d == "1") Modifier.focusRequester(firstDigit) else Modifier,
                    )
                }
            }
        }
        PillButton("取消", vm::cancelPairing)
    }
}

/** B站空降助手's row value (#1140): on, it needs a server before it skips anything. */
internal fun biliSponsorSummary(s: TvSettings): String = when {
    !s.biliSponsor -> "关"
    s.biliSponsorServer.isEmpty() -> "开 · 请先填写服务器"
    else -> "开 · 跳过广告、片头与片尾"
}

/** The 空降助手 server, saved via the keyboard's 完成 or the 保存 button below it. */
@Composable
private fun BiliSponsorServerField(vm: AppViewModel) {
    val saved = vm.settings.biliSponsorServer
    var draft by remember(saved) { mutableStateOf(saved) }
    val dirty = draft.trim() != saved
    Column(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SourceInputField(
            label = "空降助手服务器（兼容 SponsorBlock 协议）",
            value = draft,
            placeholder = "https:// 开头；原公共服务器 bsbsb.top 已停服，请填自建或可用的服务器",
            keyboardType = KeyboardType.Uri,
            imeAction = ImeAction.Done,
            onDone = { if (dirty) vm.saveBiliSponsorServer(draft) },
        ) { draft = it }
        if (dirty) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PillButton("保存", { vm.saveBiliSponsorServer(draft) }, selected = true)
                PillButton("还原", { draft = saved })
            }
        }
    }
}
