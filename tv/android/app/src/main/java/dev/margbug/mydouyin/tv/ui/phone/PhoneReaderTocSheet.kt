package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.TOC_RANGE_SIZE
import dev.margbug.mydouyin.tv.ui.buildTocRanges
import dev.margbug.mydouyin.tv.ui.centeredTocTargetIndex
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme
import dev.margbug.mydouyin.tv.ui.findTocDisplayIndex
import kotlinx.coroutines.launch

@Composable
internal fun PhoneReaderTocSheet(vm: AppViewModel, ch: ReadChapter?, paper: ReaderPaperTheme, bookmarks: Set<String>) {
    val toc = vm.readerToc ?: return
    val close = { vm.intent(UiIntent.CloseReaderToc) }
    PhoneBottomSheet(
        onDismiss = close,
        modifier = Modifier.fillMaxHeight(0.75f).pointerInput(Unit) { detectTapGestures {} },
        containerColor = paper.background,
    ) {
        Row(Modifier.padding(horizontal = 18.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(vm.reader?.book?.title.orEmpty().ifBlank { "章节目录" }, color = paper.ink,
                fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            Text("关闭", color = paper.inkDim, modifier = Modifier.clickable(onClick = close).padding(10.dp))
        }
        val episodes = when (val load = toc.load) {
            Load.Loading -> {
                Text("正在加载目录…", color = paper.inkDim, modifier = Modifier.padding(18.dp))
                return@PhoneBottomSheet
            }
            is Load.Failed -> {
                Text("目录加载失败，点击重试", color = paper.notice,
                    modifier = Modifier.clickable { vm.reloadReaderToc() }.padding(18.dp))
                return@PhoneBottomSheet
            }
            is Load.Ready -> load.value
        }
        if (episodes.isEmpty()) {
            Text("暂无章节", color = paper.inkDim, modifier = Modifier.padding(18.dp))
            return@PhoneBottomSheet
        }
        val displayed = remember(episodes, toc.reversed) { if (toc.reversed) episodes.asReversed() else episodes }
        val current = remember(episodes, ch, toc.reversed) {
            findTocDisplayIndex(episodes, ch?.itemId.orEmpty(), ch?.index ?: -1, toc.reversed)
        }
        val list = rememberLazyListState()
        val scope = rememberCoroutineScope()
        suspend fun locate() {
            val visible = list.layoutInfo.visibleItemsInfo.size.takeIf { it > 0 } ?: 9
            list.scrollToItem(centeredTocTargetIndex(current, displayed.size, visible))
        }
        LaunchedEffect(toc.bookId, toc.reversed, episodes) {
            if (toc.hasManualScroll && toc.firstVisibleIndex in displayed.indices) {
                list.scrollToItem(toc.firstVisibleIndex, toc.firstVisibleOffset)
            } else locate()
            var moved = false
            snapshotFlow { list.isScrollInProgress }.collect { scrolling ->
                if (moved && !scrolling) vm.onReaderTocScrolled(list.firstVisibleItemIndex, list.firstVisibleItemScrollOffset)
                moved = scrolling
            }
        }
        Row(Modifier.padding(horizontal = 18.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("共 ${episodes.size} 章", fontSize = 13.sp, color = paper.inkDim, modifier = Modifier.weight(1f))
            Text("刷新", color = paper.notice, modifier = Modifier.clickable { vm.reloadReaderToc() }.padding(10.dp))
            Text("定位当前", color = paper.notice, modifier = Modifier.clickable {
                vm.resetReaderTocScroll()
                scope.launch { locate() }
            }.padding(10.dp))
            Text(if (toc.reversed) "倒序" else "正序", color = paper.ink,
                modifier = Modifier.clickable { vm.toggleReaderTocOrder() }.padding(10.dp))
        }
        if (episodes.size > TOC_RANGE_SIZE) {
            val ranges = remember(episodes.size, toc.reversed) { buildTocRanges(episodes.size, toc.reversed) }
            val chips = rememberLazyListState()
            val selected by remember(ranges) {
                derivedStateOf { ranges.indexOfLast { it.listStartIndex <= list.firstVisibleItemIndex }.coerceAtLeast(0) }
            }
            LaunchedEffect(selected) { chips.scrollToItem(selected) }
            LazyRow(Modifier.padding(horizontal = 16.dp, vertical = 6.dp), state = chips, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                itemsIndexed(ranges) { i, range ->
                    Text(range.label, color = if (selected == i) paper.notice else paper.inkDim, fontSize = 13.sp,
                        modifier = Modifier.background(paper.surface, CircleShape).clickable {
                            scope.launch {
                                list.scrollToItem(range.listStartIndex)
                                vm.onReaderTocScrolled(range.listStartIndex, 0)
                            }
                        }.padding(horizontal = 12.dp, vertical = 8.dp))
                }
            }
        }
        LazyColumn(state = list, modifier = Modifier.weight(1f)) {
            itemsIndexed(displayed) { index, episode ->
                val active = index == current
                val mark = if (episode.id in bookmarks) "★ " else ""
                val title = episode.title.ifEmpty { "第${episode.index + 1}章" }
                Row(Modifier.fillMaxWidth().then(if (active) Modifier.background(paper.surface) else Modifier)
                    .clickable { vm.openReaderChapter(episode.id) }.padding(horizontal = 18.dp, vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Text(mark + title, color = if (active) paper.notice else paper.ink, fontSize = 15.sp,
                        modifier = Modifier.weight(1f), maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (active) Text("正在读", color = paper.notice, fontSize = 12.sp)
                }
            }
        }
    }
}
