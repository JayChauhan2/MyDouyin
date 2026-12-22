package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

/**
 * In-reader vertical chapter table of contents drawer (#481).
 * Works on both touch phones (`!isTv`) and Android TV D-pad (`isTv`).
 * Auto-centers the current reading chapter on open and preserves manual scroll offset within the same book session.
 */
@Composable
internal fun ReaderTocSheet(vm: AppViewModel, bookTitle: String, ch: ReadChapter?) {
    val toc = vm.readerToc ?: return
    val isTv = LocalIsTv.current
    val close = { vm.intent(UiIntent.CloseReaderToc) }
    val fallbackFocus = remember { FocusRequester() }

    OverlayFrame(Color(0x99000000), close, alignment = Alignment.CenterStart) {
        Column(
            Modifier
                .fillMaxHeight()
                .fillMaxWidth(if (isTv) 0.44f else 0.86f)
                .widthIn(min = 280.dp, max = 440.dp)
                .background(TvColors.surface)
                .pointerInput(Unit) { detectTapGestures {} }
                .then(if (isTv) Modifier else Modifier.safeDrawingPadding())
                .padding(horizontal = 18.dp, vertical = 16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            val total = (toc.load as? Load.Ready)?.value?.size ?: ch?.total ?: 0
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(
                        bookTitle.ifEmpty { "目录" },
                        style = MaterialTheme.typography.titleMedium,
                        color = TvColors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        if (total > 0) "共 $total 章" else "章节目录",
                        style = MaterialTheme.typography.bodySmall,
                        color = TvColors.textDim,
                    )
                }
                if (!isTv) {
                    PillButton("关闭", close)
                }
            }

            when (val load = toc.load) {
                Load.Loading -> {
                    Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                        Text("正在加载目录…", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                    }
                }
                is Load.Failed -> {
                    Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                        StatusMessage(
                            text = "目录加载失败：${load.error.message}",
                            actionLabel = "重试",
                            onAction = { vm.reloadReaderToc() },
                            focusAction = isTv,
                        )
                    }
                }
                is Load.Ready -> {
                    ReaderTocReadyContent(
                        vm = vm,
                        toc = toc,
                        episodes = load.value,
                        currentItemId = ch?.itemId.orEmpty(),
                        currentChapterIndex = ch?.index ?: -1,
                        isTv = isTv,
                        fallbackFocus = fallbackFocus,
                    )
                }
            }
        }
    }
}

@Composable
private fun androidx.compose.foundation.layout.ColumnScope.ReaderTocReadyContent(
    vm: AppViewModel,
    toc: ReaderTocUi,
    episodes: List<Episode>,
    currentItemId: String,
    currentChapterIndex: Int,
    isTv: Boolean,
    fallbackFocus: FocusRequester,
) {
    if (episodes.isEmpty()) {
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            Text("暂无章节", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
        }
        return
    }

    val displayed = remember(episodes, toc.reversed) {
        if (toc.reversed) episodes.asReversed() else episodes
    }
    val currentDisplayIdx = remember(episodes, currentItemId, currentChapterIndex, toc.reversed) {
        findTocDisplayIndex(episodes, currentItemId, currentChapterIndex, toc.reversed)
    }
    val ranges = remember(episodes.size, toc.reversed) {
        if (episodes.size > TOC_RANGE_SIZE) buildTocRanges(episodes.size, toc.reversed) else emptyList()
    }
    val listState = rememberLazyListState()
    val rangeRowState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val currentRowFocus = remember { FocusRequester() }
    var userScrolled by remember(toc.bookId, toc.reversed) { mutableStateOf(false) }

    suspend fun scrollToCurrentChapter() {
        if (currentDisplayIdx < 0) {
            listState.scrollToItem(0)
            return
        }
        val visibleCount = listState.layoutInfo.visibleItemsInfo.size
        val target = centeredTocTargetIndex(
            targetIndex = currentDisplayIdx,
            totalCount = displayed.size,
            visibleItemsEstimate = if (visibleCount > 0) visibleCount else 9,
        )
        listState.scrollToItem(target)
        // Refine centering once layout info has real viewport/item height.
        withFrameNanos { }
        val info = listState.layoutInfo
        val itemInfo = info.visibleItemsInfo.firstOrNull { it.index == currentDisplayIdx }
        val vpHeight = info.viewportEndOffset - info.viewportStartOffset
        if (itemInfo != null && vpHeight > itemInfo.size) {
            val centerOffset = -((vpHeight - itemInfo.size) / 2)
            listState.scrollToItem(currentDisplayIdx, centerOffset)
        }
    }

    // Initial positioning on open or sort toggle: restore manual scroll if present, else center current chapter.
    LaunchedEffect(toc.bookId, displayed.size, toc.reversed) {
        if (toc.hasManualScroll && toc.firstVisibleIndex in displayed.indices) {
            listState.scrollToItem(toc.firstVisibleIndex, toc.firstVisibleOffset)
        } else {
            scrollToCurrentChapter()
        }
        if (isTv) {
            withFrameNanos { }
            val focusedCurrent = currentDisplayIdx >= 0 && runCatching { currentRowFocus.requestFocus() }.getOrDefault(false)
            if (!focusedCurrent) runCatching { fallbackFocus.requestFocus() }
        }
    }

    // Persist manual scroll offset when user scrolls the TOC so re-opening resumes their place.
    LaunchedEffect(listState, toc.bookId, toc.reversed) {
        snapshotFlow { listState.isScrollInProgress }
            .distinctUntilChanged()
            .collect { scrolling ->
                if (scrolling) {
                    userScrolled = true
                } else if (userScrolled) {
                    vm.onReaderTocScrolled(listState.firstVisibleItemIndex, listState.firstVisibleItemScrollOffset)
                }
            }
    }

    // Determine which range chip matches the first visible chapter.
    val activeRangeIdx by remember(ranges, displayed) {
        derivedStateOf {
            if (ranges.isEmpty()) -1
            else {
                val first = listState.firstVisibleItemIndex.coerceIn(0, displayed.lastIndex)
                val chapterPos = if (toc.reversed) episodes.lastIndex - first else first
                ranges.indexOfFirst { chapterPos in it.startIndex..it.endIndexInclusive }
            }
        }
    }
    LaunchedEffect(activeRangeIdx) {
        if (activeRangeIdx >= 0) {
            runCatching { rangeRowState.scrollToItem(activeRangeIdx) }
        }
    }

    // Top controls: Locate current chapter + Refresh + Ascending/Descending toggle.
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        PillButton(
            text = "定位当前",
            onClick = {
                vm.resetReaderTocScroll()
                userScrolled = false
                scope.launch { scrollToCurrentChapter() }
            },
            modifier = if (isTv) Modifier.focusRequester(fallbackFocus) else Modifier,
        )
        PillButton(
            text = "刷新",
            onClick = { vm.reloadReaderToc() },
        )
        PillButton(
            text = if (toc.reversed) "倒序" else "正序",
            onClick = { vm.toggleReaderTocOrder() },
            selected = toc.reversed,
        )
    }

    // Quick range-jump chips for long novels (100+ chapters).
    if (ranges.isNotEmpty()) {
        LazyRow(
            state = rangeRowState,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            contentPadding = PaddingValues(vertical = 2.dp),
        ) {
            itemsIndexed(ranges, key = { _, r -> r.label }) { idx, range ->
                PillButton(
                    text = range.label,
                    onClick = {
                        userScrolled = true
                        scope.launch {
                            listState.scrollToItem(range.listStartIndex)
                            vm.onReaderTocScrolled(range.listStartIndex, 0)
                        }
                    },
                    selected = idx == activeRangeIdx,
                )
            }
        }
    }

    val accent = LocalAccent.current
    LazyColumn(
        state = listState,
        modifier = Modifier.weight(1f).fillMaxWidth(),
        contentPadding = PaddingValues(vertical = 4.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        itemsIndexed(displayed, key = { _, ep -> ep.id.ifEmpty { "ch:${ep.index}" } }) { displayIdx, ep ->
            val isCurrent = displayIdx == currentDisplayIdx
            val rowMod = if (isTv && isCurrent) {
                Modifier.fillMaxWidth().focusRequester(currentRowFocus)
            } else {
                Modifier.fillMaxWidth()
            }
            TvSurface(
                onClick = { vm.openReaderChapter(ep.id) },
                modifier = rowMod,
                shape = RoundedCornerShape(8.dp),
                container = if (isCurrent) accent.copy(alpha = 0.22f) else TvColors.surfaceHigh.copy(alpha = 0.55f),
                focusedContainer = if (isCurrent) accent.copy(alpha = 0.44f) else TvColors.focusFill,
            ) {
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        "${ep.index + 1}",
                        style = MaterialTheme.typography.labelMedium,
                        color = if (isCurrent) accent else TvColors.textDim,
                        maxLines = 1,
                    )
                    Text(
                        ep.title.ifEmpty { "第${ep.index + 1}章" },
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = if (isCurrent) FontWeight.SemiBold else FontWeight.Normal,
                        color = if (isCurrent) TvColors.text else TvColors.text.copy(alpha = 0.9f),
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    if (isCurrent) {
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
