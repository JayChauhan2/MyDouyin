package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.view.WindowManager
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
import androidx.lifecycle.viewModelScope
import androidx.compose.ui.zIndex
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.Mode
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadImage
import dev.margbug.mydouyin.tv.player.DEFAULT_READER_AUDIO_TONES
import dev.margbug.mydouyin.tv.player.NativeTtsController
import dev.margbug.mydouyin.tv.player.READER_AUDIO_SPEEDS
import dev.margbug.mydouyin.tv.player.formatReaderAudioSpeed
import dev.margbug.mydouyin.tv.player.formatReaderAudioTime
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.ReaderOverlay
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme
import dev.margbug.mydouyin.tv.ui.phone.PhoneReaderHudOverlay
import dev.margbug.mydouyin.tv.ui.phone.PhoneReaderTocSheet
import dev.margbug.mydouyin.tv.ui.phone.hostWindow
import dev.margbug.mydouyin.tv.ui.theme.LocalTvPalette
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import kotlin.math.abs
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

internal const val TV_READER_HINT = "左右键翻页 · 长按 OK 或菜单键：字号 · 目录"

@Composable
fun ReaderScreen(vm: AppViewModel, state: RemoteState.Reader) {
    val r = vm.reader ?: return
    val isTv = LocalIsTv.current
    val basePalette = LocalTvPalette.current
    val paperTheme = vm.readerPaperTheme ?: ReaderPaperTheme.defaultForAppDark(basePalette.isDark)
    val readerPalette = basePalette.copy(
        readerPaper = paperTheme.background,
        readerInk = paperTheme.ink,
        readerInkDim = paperTheme.inkDim,
        readerNotice = paperTheme.notice,
    )
    CompositionLocalProvider(LocalTvPalette provides readerPalette) {
        Box(Modifier.fillMaxSize().background(paperTheme.background)) {
            if (!isTv) {
                PhoneReader(vm, r, state.overlay, paperTheme)
                return@Box
            }
            when (val load = r.chapter) {
                Load.Loading -> Hint("正在打开 ${r.book.title}…")
                is Load.Failed -> Hint(
                    text = "没打开：${load.error.message}\n按 OK 重试，返回键退出",
                )
                is Load.Ready -> ChapterReader(
                    vm = vm,
                    r = r,
                    ch = load.value,
                    paperTheme = paperTheme,
                    overlayOpen = state.overlay != ReaderOverlay.NONE,
                )
            }
            when (state.overlay) {
                ReaderOverlay.MENU -> ReaderMenu(vm, r.chapter.valueOrNull)
                ReaderOverlay.TOC -> ReaderTocSheet(
                    vm = vm,
                    bookTitle = r.book.title.ifEmpty { r.chapter.valueOrNull?.bookTitle.orEmpty() },
                    ch = r.chapter.valueOrNull,
                )
                ReaderOverlay.NONE -> Unit
            }
        }
    }
}

@Composable
private fun PhoneReader(vm: AppViewModel, reader: ReaderUi, overlay: ReaderOverlay, paper: ReaderPaperTheme) {
    val context = LocalContext.current
    val book = reader.book
    val chapter = reader.chapter.valueOrNull
    val prefs = remember { context.getSharedPreferences("reader_bookmarks", Context.MODE_PRIVATE) }
    var marks by remember(book.id) { mutableStateOf(prefs.getStringSet(book.id, emptySet()).orEmpty().toSet()) }
    var voice by remember(book.id) { mutableStateOf<NativeTtsController?>(null) }
    var continueAt by remember(book.id) { mutableStateOf<String?>(null) }
    val speech = voice?.state
    val speaking = speech?.isSpeaking == true
    val accent = accentOf(Mode.FANQIE, vm.modeInfo(Mode.FANQIE), paper.isDarkPaper)
    val window = LocalView.current.hostWindow()
    var paused by remember(reader.gen, vm.readerAutoScrollSpeed, vm.readerMode) { mutableStateOf(false) }
    val automatic = vm.readerAutoScrollSpeed != ReaderAutoScrollSpeed.OFF && !paused &&
        !speaking && chapter != null && overlay == ReaderOverlay.NONE
    DisposableEffect(window, book.id) {
        val brightness = window?.attributes?.screenBrightness
        val keep = WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
        val wasAwake = (window?.attributes?.flags ?: 0) and keep != 0
        onDispose {
            voice?.release()
            if (window != null && brightness != null) {
                window.attributes = window.attributes.apply { screenBrightness = brightness }
                if (wasAwake) window.addFlags(keep) else window.clearFlags(keep)
            }
        }
    }
    DisposableEffect(window, paper.isDarkPaper) {
        val bars = window?.let { WindowCompat.getInsetsController(it, it.decorView) }
        val original = bars?.isAppearanceLightStatusBars ?: false
        bars?.isAppearanceLightStatusBars = !paper.isDarkPaper
        onDispose { bars?.isAppearanceLightStatusBars = original }
    }
    LaunchedEffect(window, automatic, speaking) {
        val flag = WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
        if (automatic || speaking) window?.addFlags(flag) else window?.clearFlags(flag)
    }
    LaunchedEffect(vm.sleepTimer.state.isExpired) {
        if (vm.sleepTimer.state.isExpired) {
            continueAt = null
            voice?.stop()
        }
    }
    LaunchedEffect(reader.gen, reader.chapter) {
        if (voice?.state?.isSpeaking == true) voice?.stop()
        if (chapter != null && continueAt == chapter.itemId && chapter.paragraphs.any { it.isNotBlank() }) {
            voice?.speak(chapter.paragraphs, 0)
        }
        if (reader.chapter !is Load.Loading) continueAt = null
    }
    when (val load = reader.chapter) {
        Load.Loading -> Hint("正在打开 ${book.title}…")
        is Load.Failed -> Hint("没打开：${load.error.message}\n点击重试，返回退出") { vm.turnPage(0) }
        is Load.Ready -> ChapterReader(vm, reader, load.value, paper, overlay != ReaderOverlay.NONE,
            spoken = speech?.paragraphIndex ?: -1, highlight = accent.copy(alpha = 0.16f),
            paused = paused, onPauseChanged = { paused = it })
    }
    if (speaking && overlay == ReaderOverlay.NONE) {
        Box(Modifier.fillMaxSize().safeDrawingPadding().padding(bottom = 28.dp), contentAlignment = Alignment.BottomCenter) {
            Row(Modifier.background(accent, CircleShape), verticalAlignment = Alignment.CenterVertically) {
                Text("听书中 · ${speech.rate}x · 点此变速", color = Color.White, fontSize = 13.sp,
                    modifier = Modifier.clickable { voice?.cycleRate() }.padding(12.dp))
                Text("停止", color = Color.White, fontSize = 13.sp,
                    modifier = Modifier.clickable { voice?.stop() }.padding(12.dp))
            }
        }
    }
    when (overlay) {
        ReaderOverlay.NONE -> Unit
        ReaderOverlay.TOC -> PhoneReaderTocSheet(vm, chapter, paper, marks)
        ReaderOverlay.MENU -> PhoneReaderHudOverlay(
            vm, paper, speaking, chapter?.itemId in marks,
            onListen = {
                if (speaking) voice?.stop()
                else if (chapter == null || chapter.paragraphs.none { it.isNotBlank() }) vm.showToast("本章没有可朗读的正文")
                else {
                    val tts = voice ?: NativeTtsController.create(context) { vm.showToast("朗读失败，请检查系统中文语音包") }
                    voice = tts
                    tts.onChapterFinished = {
                        if (vm.sleepTimer.onMediaEnded()) {
                            continueAt = null
                        } else {
                            val current = vm.reader?.chapter?.valueOrNull
                            if (current != null && current.nextId.isNotEmpty()) {
                                continueAt = current.nextId
                                vm.turnChapter(1, atEnd = false)
                            } else vm.showToast("已读完最新章节")
                        }
                    }
                    tts.speak(chapter.paragraphs, vm.readerAnchor.paragraphIndex)
                    vm.intent(UiIntent.CloseReaderMenu)
                }
            },
            onBookmark = {
                if (chapter != null) {
                    val add = chapter.itemId !in marks
                    marks = if (add) marks + chapter.itemId else marks - chapter.itemId
                    prefs.edit().putStringSet(book.id, marks).apply()
                    vm.showToast(if (add) "已添加书签 · 第 ${chapter.index + 1} 章" else "已移除本章书签")
                    if (add) {
                        val detail = vm.detail?.takeIf { it.card.id == book.id && it.card.source == book.source }?.load?.valueOrNull
                        if (detail?.canCollect == true && !detail.collected) vm.toggleDetailAction(InteractAction.COLLECT)
                        else if (detail == null) vm.viewModelScope.launch {
                            runCatching { vm.client?.interact(InteractRequest(book.source, book.id, InteractAction.COLLECT, true, book.authorId)) }
                                .onFailure { vm.showToast("书签已保留，加入书架失败") }
                        }
                    }
                }
            },
            onBack = { vm.intent(UiIntent.CloseReader) },
            onOpenToc = vm::openReaderToc,
            onDismissHud = { vm.intent(UiIntent.CloseReaderMenu) },
        )
    }
}

@Composable
private fun Hint(text: String, onTap: (() -> Unit)? = null) {
    val tapMod = if (onTap != null) {
        Modifier.pointerInput(onTap) { detectTapGestures { onTap() } }
    } else {
        Modifier
    }
    Box(
        Modifier
            .fillMaxSize()
            .then(if (LocalIsTv.current) Modifier else Modifier.safeDrawingPadding())
            .then(tapMod),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, style = MaterialTheme.typography.bodyLarge, color = TvColors.readerInkDim, textAlign = TextAlign.Center)
    }
}

@Composable
private fun ChapterReader(
    vm: AppViewModel,
    r: ReaderUi,
    ch: ReadChapter,
    paperTheme: ReaderPaperTheme,
    overlayOpen: Boolean,
    spoken: Int = -1,
    highlight: Color = Color.Transparent,
    paused: Boolean = false,
    onPauseChanged: (Boolean) -> Unit = {},
) {
    val isTv = LocalIsTv.current
    val mode = vm.readerMode
    val width = vm.readerWidth
    var pageProgressLabel by remember(r.gen, mode) { mutableStateOf("") }
    var consumedAtEnd by remember(r.gen) { mutableStateOf(false) }

    Column(
        Modifier
            .fillMaxSize()
            .then(if (isTv) Modifier else Modifier.safeDrawingPadding())
            .padding(
                horizontal = if (isTv) width.outerHorizontalPaddingDp(true).dp else 0.dp,
                vertical = if (isTv) 20.dp else 0.dp,
            ),
    ) {
        if (isTv) Text(
            listOf(r.book.title.ifEmpty { ch.bookTitle }, ch.title).filter { it.isNotEmpty() }.joinToString("  ·  "),
            style = MaterialTheme.typography.labelMedium,
            color = TvColors.readerInkDim,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )

        Box(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .padding(vertical = 10.dp),
        ) {
            when (mode) {
                ReaderMode.PAGED -> PagedChapterBody(
                    vm = vm,
                    r = r,
                    ch = ch,
                    paperTheme = paperTheme,
                    isTv = isTv,
                    openAtEnd = r.top == READER_AT_END && !consumedAtEnd,
                    onAtEndConsumed = { consumedAtEnd = true },
                    overlayOpen = overlayOpen, spoken = spoken, highlight = highlight,
                    onPageProgress = { current, total ->
                        pageProgressLabel = if (isTv) "第 ${current + 1} / $total 页" else "${current + 1}/${total}页"
                    },
                )
                ReaderMode.SCROLL -> ScrollChapterBody(
                    vm = vm,
                    r = r,
                    ch = ch,
                    paperTheme = paperTheme,
                    isTv = isTv,
                    openAtEnd = r.top == READER_AT_END && !consumedAtEnd,
                    onAtEndConsumed = { consumedAtEnd = true },
                    overlayOpen = overlayOpen,
                    spoken = spoken, highlight = highlight,
                    autoScrollPaused = paused || spoken >= 0,
                    onToggleAutoScrollPause = { onPauseChanged(!paused) },
                    onPauseAutoScroll = { onPauseChanged(true) },
                )
            }
        }

        if (vm.readerAudio.active) {
            ReaderAudioBar(
                vm = vm,
                paperTheme = paperTheme,
                isTv = isTv,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = if (isTv) 0.dp else 12.dp)
                    .padding(bottom = 8.dp),
            )
        }

        if (!isTv) {
            PhoneReaderFooter(ch, pageProgressLabel)
            return@Column
        }
        val leftMeta = buildString {
            append("第 ${ch.index + 1} / ${ch.total} 章")
            if (mode == ReaderMode.PAGED && pageProgressLabel.isNotEmpty()) {
                append("  ·  ")
                append(pageProgressLabel)
            }
        }
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                leftMeta,
                style = MaterialTheme.typography.labelMedium,
                color = TvColors.readerInkDim,
                maxLines = 1,
            )
            Text(
                TV_READER_HINT,
                style = MaterialTheme.typography.labelMedium,
                color = TvColors.readerInkDim,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.End,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

/**
 * Discrete measured pagination mode (`ReaderMode.PAGED`).
 * Slices paragraphs via Compose [TextMeasurer] against exact viewport width/height so lines never
 * clip or overlap, and the last page is naturally top-aligned.
 */
@Composable
private fun PagedChapterBody(
    vm: AppViewModel,
    r: ReaderUi,
    ch: ReadChapter,
    paperTheme: ReaderPaperTheme,
    isTv: Boolean,
    openAtEnd: Boolean,
    onAtEndConsumed: () -> Unit,
    overlayOpen: Boolean,
    spoken: Int,
    highlight: Color,
    onPageProgress: (current: Int, total: Int) -> Unit,
) {
    val density = LocalDensity.current
    val textMeasurer = rememberTextMeasurer()
    val fontSp = vm.readerFontSp
    val lineHeight = vm.readerLineHeight
    val width = vm.readerWidth
    val spokenPara = if (vm.readerAudio.active) vm.readerAudio.spokenParagraph else null
    val effectiveSpoken = spokenPara ?: spoken
    val accent = accentOf(Mode.FANQIE, vm.modeInfo(Mode.FANQIE), darkTheme = paperTheme.isDarkPaper)
    val effectiveHighlight = if (spokenPara != null) {
        accent.copy(alpha = if (paperTheme.isDarkPaper) 0.22f else 0.14f)
    } else {
        highlight
    }
    val listPadDp = (width.listHorizontalPaddingDp(isTv) + if (isTv) 0 else width.outerHorizontalPaddingDp(false)).dp
    val paraGapDp = (fontSp * 0.5f).dp
    val headerTopDp = 12.dp
    val headerBottomDp = 20.dp
    val noticeTopDp = 10.dp
    val endFooterTopDp = 24.dp

    val readerInk = TvColors.readerInk
    val readerInkDim = TvColors.readerInkDim
    val readerNotice = TvColors.readerNotice
    val bodyStyle = remember(fontSp, lineHeight, readerInk) {
        TextStyle(
            fontSize = fontSp.sp,
            lineHeight = (fontSp * lineHeight.multiplier).sp,
            color = readerInk,
            lineBreak = LineBreak.Simple,
        )
    }
    val titleStyle = remember(fontSp, readerInk) {
        TextStyle(
            fontSize = (fontSp + 6).sp,
            lineHeight = ((fontSp + 6) * 1.45f).sp,
            color = readerInk,
            lineBreak = LineBreak.Simple,
        )
    }
    val noticeBaseStyle = MaterialTheme.typography.bodyMedium
    val noticeStyle = remember(noticeBaseStyle, readerNotice) {
        noticeBaseStyle.copy(color = readerNotice, lineBreak = LineBreak.Simple)
    }
    val endFooterStyle = remember(noticeBaseStyle, readerInkDim) {
        noticeBaseStyle.copy(color = readerInkDim)
    }
    val endFooterText = readerEndFooterText(ch, isPaged = true)

    BoxWithConstraints(Modifier.fillMaxSize()) {
        val listPadPx = with(density) { listPadDp.roundToPx() }
        val contentWidthPx = (constraints.maxWidth - listPadPx * 2).coerceAtLeast(1)
        val viewportHeightPx = constraints.maxHeight.coerceAtLeast(1)

        val pages = remember(
            ch.itemId,
            ch.title,
            ch.notice,
            ch.locked,
            ch.nextId,
            ch.bookStatus,
            ch.paragraphs,
            ch.images,
            contentWidthPx,
            viewportHeightPx,
            fontSp,
            lineHeight,
            density,
        ) {
            val imageHeights = ch.images.associate { it.index to readerImageHeightPx(it.ratio, contentWidthPx.toFloat()) }
            val paraGapPx = with(density) { paraGapDp.toPx() }
            val titleHeightPx = textMeasurer.measure(
                text = ch.title,
                style = titleStyle,
                constraints = Constraints(maxWidth = contentWidthPx),
            ).size.height.toFloat()
            val noticeHeightPx = if (ch.notice.isNotEmpty()) {
                with(density) { noticeTopDp.toPx() } + textMeasurer.measure(
                    text = ch.notice,
                    style = noticeStyle,
                    constraints = Constraints(maxWidth = contentWidthPx),
                ).size.height.toFloat()
            } else {
                0f
            }
            val headerHeightPx = with(density) { (headerTopDp + headerBottomDp).toPx() } + titleHeightPx + noticeHeightPx
            val endFooterHeightPx = if (!ch.locked) {
                with(density) { endFooterTopDp.toPx() } + textMeasurer.measure(
                    text = endFooterText,
                    style = endFooterStyle,
                    constraints = Constraints(maxWidth = contentWidthPx),
                ).size.height.toFloat()
            } else {
                0f
            }
            paginateChapter(
                paragraphs = ch.paragraphs,
                viewportHeightPx = viewportHeightPx.toFloat(),
                headerHeightPx = headerHeightPx,
                paraGapPx = paraGapPx,
                endFooterHeightPx = endFooterHeightPx,
                imageHeightPx = { imageHeights[it] },
            ) { displayText ->
                measureTextLines(textMeasurer, displayText, bodyStyle, contentWidthPx)
            }
        }

        var pageIndex by remember(r.gen) { mutableIntStateOf(0) }
        val safeIndex = pageIndex.coerceIn(pages.indices)

        // Position on chapter load or re-anchor cleanly across typography, width, mode, or viewport changes.
        LaunchedEffect(r.gen, pages) {
            val target = if (openAtEnd) {
                onAtEndConsumed()
                pages.lastIndex
            } else {
                findPageForAnchor(pages, vm.readerAnchor)
            }
            pageIndex = target.coerceIn(0, pages.lastIndex)
            val anchor = pages[pageIndex].firstAnchor
            vm.onReaderAt(anchor.paragraphIndex, anchor.charOffset)
            onPageProgress(pageIndex, pages.size)
        }

        // A lambda, not a local fun: Compose memoizes `::turn` without seeing what a local fun captures, so the
        // reference kept chapter 1's pages and pageIndex after a prefetched chapter 2 replaced it in place (#1012).
        val turn: (Int) -> Unit = turn@{ delta ->
            val next = pageIndex + delta
            if (next !in pages.indices) {
                vm.turnChapter(delta, atEnd = delta < 0)
                return@turn
            }
            pageIndex = next
            val anchor = pages[next].firstAnchor
            vm.onReaderAt(anchor.paragraphIndex, anchor.charOffset)
            onPageProgress(next, pages.size)
        }
        LaunchedEffect(r.gen, pages, effectiveSpoken) {
            if (effectiveSpoken >= 0 && pages[pageIndex.coerceIn(pages.indices)].slices.none { it.paragraphIndex == effectiveSpoken }) {
                val target = findPageForAnchor(pages, ReaderAnchor(effectiveSpoken)).coerceIn(0, pages.lastIndex)
                if (target != pageIndex) turn(target - pageIndex)
            }
        }
        val render: @Composable (ReaderPage) -> Unit = { page ->
            ReaderPageContent(
                ch = ch,
                page = page,
                listPadDp = listPadDp,
                headerTopDp = headerTopDp,
                headerBottomDp = headerBottomDp,
                noticeTopDp = noticeTopDp,
                paraGapDp = paraGapDp,
                endFooterTopDp = endFooterTopDp,
                titleStyle = titleStyle,
                noticeStyle = noticeStyle,
                bodyStyle = bodyStyle,
                endFooterStyle = endFooterStyle,
                endFooterText = endFooterText,
                spoken = effectiveSpoken,
                highlight = effectiveHighlight,
                maxImageHeight = with(density) { viewportHeightPx.toDp() },
            )
        }
        if (isTv) {
            LaunchedEffect(r.gen, pages) { vm.readerPages.collect { if (it != 0) turn(it) } }
            render(pages[safeIndex])
        } else {
            PhonePageTurn(vm, ch, pages, safeIndex, overlayOpen, effectiveSpoken >= 0, turn, render)
        }
    }
}

@Composable
private fun ReaderPageContent(
    ch: ReadChapter,
    page: ReaderPage,
    listPadDp: Dp,
    headerTopDp: Dp,
    headerBottomDp: Dp,
    noticeTopDp: Dp,
    paraGapDp: Dp,
    endFooterTopDp: Dp,
    titleStyle: TextStyle,
    noticeStyle: TextStyle,
    bodyStyle: TextStyle,
    endFooterStyle: TextStyle,
    endFooterText: String,
    spoken: Int,
    highlight: Color,
    maxImageHeight: Dp,
) {
    val images = remember(ch.images) { ch.images.associateBy { it.index } }
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = listPadDp),
        horizontalAlignment = Alignment.Start,
    ) {
        if (page.showHeader) {
            Column(Modifier.padding(top = headerTopDp, bottom = headerBottomDp)) {
                Text(ch.title, style = titleStyle)
                if (ch.notice.isNotEmpty()) {
                    Text(ch.notice, style = noticeStyle, modifier = Modifier.padding(top = noticeTopDp))
                }
            }
        }
        page.slices.forEachIndexed { idx, slice ->
            val topPad = if (idx > 0 && slice.startChar == 0) paraGapDp else 0.dp
            val image = images[slice.paragraphIndex]
            if (image != null) {
                key(slice.paragraphIndex) {
                    ReaderImage(image, Modifier.padding(top = topPad), maxHeight = maxImageHeight)
                }
                return@forEachIndexed
            }
            val isSpoken = spoken >= 0 && slice.paragraphIndex == spoken
            val sliceMod = Modifier
                .fillMaxWidth()
                .then(if (topPad > 0.dp) Modifier.padding(top = topPad) else Modifier)
                .then(
                    if (isSpoken) Modifier.clip(RoundedCornerShape(6.dp)).background(highlight)
                    else Modifier,
                )
            Text(
                text = slice.text,
                style = bodyStyle,
                modifier = sliceMod,
            )
        }
        if (page.showEndFooter) {
            Text(
                text = endFooterText,
                style = endFooterStyle,
                modifier = Modifier.fillMaxWidth().padding(top = endFooterTopDp),
            )
        }
    }
}

/**
 * A chapter picture (#1104) at the reading width and its own shape, held within [maxHeight] on a page;
 * a grey frame while it loads, and a note in its place when it cannot.
 */
@Composable
private fun ReaderImage(image: ReadImage, modifier: Modifier = Modifier, maxHeight: Dp = Dp.Unspecified) {
    val context = LocalContext.current
    val loader = LocalImageLoader.current
    var failed by remember(image.url) { mutableStateOf(false) }
    var retryCount by remember(image.url) { mutableIntStateOf(0) }
    val ratio = normalizedReaderImageRatio(image.ratio)
    val request = remember(context, image.url, ratio, maxHeight, retryCount) {
        ImageRequest.Builder(context)
            .data(image.url)
            .apply {
                // Tall vertical comic strips in scroll mode must stay within Android 6–10's 4096px GPU texture cap.
                if (maxHeight == Dp.Unspecified && ratio > 3f) {
                    size(2048, 4096)
                }
            }
            .build()
    }
    Box(
        modifier
            .fillMaxWidth()
            .then(if (maxHeight != Dp.Unspecified) Modifier.heightIn(max = maxHeight) else Modifier)
            .aspectRatio(1f / ratio, matchHeightConstraintsFirst = maxHeight != Dp.Unspecified)
            .background(TvColors.readerInkDim.copy(alpha = 0.08f))
            .then(
                if (failed && loader != null && image.url.isNotBlank()) {
                    Modifier.clickable {
                        failed = false
                        retryCount++
                    }
                } else {
                    Modifier
                },
            )
            .semantics { contentDescription = "插图" },
        contentAlignment = Alignment.Center,
    ) {
        if (failed || loader == null || image.url.isBlank()) {
            Text("图片加载失败", style = MaterialTheme.typography.bodySmall, color = TvColors.readerInkDim)
        } else {
            AsyncImage(
                model = request,
                contentDescription = null,
                imageLoader = loader,
                contentScale = ContentScale.Fit,
                onError = { failed = true },
                modifier = Modifier.fillMaxSize(),
            )
        }
    }
}

/**
 * Dedicated continuous vertical scroll mode (`ReaderMode.SCROLL`) with optional frame-paced auto-scroll (#481).
 */
@Composable
private fun ScrollChapterBody(
    vm: AppViewModel,
    r: ReaderUi,
    ch: ReadChapter,
    paperTheme: ReaderPaperTheme,
    isTv: Boolean,
    openAtEnd: Boolean,
    onAtEndConsumed: () -> Unit,
    overlayOpen: Boolean,
    spoken: Int,
    highlight: Color,
    autoScrollPaused: Boolean,
    onToggleAutoScrollPause: () -> Unit,
    onPauseAutoScroll: () -> Unit,
) {
    val list = rememberLazyListState()
    val density = LocalDensity.current
    val fontSp = vm.readerFontSp
    val lineHeight = vm.readerLineHeight
    val width = vm.readerWidth
    val autoScrollSpeed = vm.readerAutoScrollSpeed
    val antiMistouch = vm.readerAntiMistouch
    val spokenPara = if (vm.readerAudio.active) vm.readerAudio.spokenParagraph else null
    val effectiveSpoken = spokenPara ?: spoken
    val accent = accentOf(Mode.FANQIE, vm.modeInfo(Mode.FANQIE), darkTheme = paperTheme.isDarkPaper)
    val effectiveHighlight = if (spokenPara != null) {
        accent.copy(alpha = if (paperTheme.isDarkPaper) 0.22f else 0.14f)
    } else {
        highlight
    }

    val readerInk = TvColors.readerInk
    val readerInkDim = TvColors.readerInkDim
    val readerNotice = TvColors.readerNotice
    val linePx = with(density) { (fontSp * lineHeight.multiplier).sp.toPx() }
    val bodyStyle = remember(fontSp, lineHeight, readerInk) {
        TextStyle(
            fontSize = fontSp.sp,
            lineHeight = (fontSp * lineHeight.multiplier).sp,
            color = readerInk,
            lineBreak = LineBreak.Simple,
        )
    }
    var touchHolding by remember { mutableStateOf(false) }
    val images = remember(ch.images) { ch.images.associateBy { it.index } }

    LaunchedEffect(r.gen) {
        val anchorParagraph = vm.readerAnchor.paragraphIndex
        if (openAtEnd) {
            onAtEndConsumed()
            list.scrollToItem(ch.paragraphs.size + 1)
        } else {
            val startP = anchorParagraph.coerceIn(0, ch.paragraphs.lastIndex.coerceAtLeast(0))
            list.scrollToItem(if (startP <= 0) 0 else startP + 1)
        }
        snapshotFlow { list.firstVisibleItemIndex }
            .distinctUntilChanged()
            .collect { firstIdx ->
                val p = (firstIdx - 1).coerceIn(0, ch.paragraphs.lastIndex.coerceAtLeast(0))
                vm.onReaderAt(p, 0)
            }
    }

    // Auto-scroll smoothly when AI reading or local TTS moves to another paragraph.
    LaunchedEffect(r.gen, effectiveSpoken) {
        if (effectiveSpoken < 0) return@LaunchedEffect
        val targetItem = (effectiveSpoken + 1).coerceIn(1, ch.paragraphs.size)
        val layoutInfo = list.layoutInfo
        val isComfortablyVisible = layoutInfo.visibleItemsInfo.any { info ->
            info.index == targetItem && info.offset >= 0 && info.offset + info.size <= layoutInfo.viewportEndOffset
        }
        if (!isComfortablyVisible) {
            list.animateScrollToItem(targetItem)
        }
    }

    // Remote D-pad stepping in scroll mode scrolls by one screen or turns chapter at the ends.
    LaunchedEffect(r.gen, linePx) {
        vm.readerPages.collect { delta ->
            val page = (list.layoutInfo.viewportSize.height - linePx).coerceAtLeast(linePx)
            when {
                delta > 0 && list.canScrollForward -> list.scrollBy(page)
                delta < 0 && list.canScrollBackward -> list.scrollBy(-page)
                delta != 0 -> vm.turnChapter(delta, atEnd = delta < 0)
            }
        }
    }

    // Frame-paced auto-scroll loop when enabled and active.
    LaunchedEffect(r.gen, autoScrollSpeed, autoScrollPaused, overlayOpen, touchHolding) {
        if (autoScrollSpeed == ReaderAutoScrollSpeed.OFF || autoScrollPaused || overlayOpen || touchHolding) return@LaunchedEffect
        val speedPxPerSec = with(density) { autoScrollSpeed.dpPerSec.dp.toPx() }
        var lastNanos = 0L
        while (true) {
            val now = withFrameNanos { it }
            if (lastNanos == 0L) {
                lastNanos = now
                continue
            }
            val dtSec = ((now - lastNanos) / 1_000_000_000f).coerceIn(0f, 0.1f)
            lastNanos = now
            if (list.canScrollForward) {
                list.scrollBy(speedPxPerSec * dtSec)
            } else {
                if (ch.nextId.isNotEmpty()) {
                    delay(1_200)
                    vm.turnChapter(+1, atEnd = false)
                } else {
                    onPauseAutoScroll()
                }
                break
            }
        }
    }

    val scrollGestureMod = if (!isTv && !overlayOpen) {
        Modifier.scrollTouchGestures(
            antiMistouch = antiMistouch,
            autoScrollActive = autoScrollSpeed != ReaderAutoScrollSpeed.OFF,
            onTouchHoldChange = { touchHolding = it },
            onToggleAutoScroll = onToggleAutoScrollPause,
            onOpenMenu = { vm.intent(UiIntent.OpenReaderMenu) },
        )
    } else {
        Modifier
    }

    LazyColumn(
        state = list,
        userScrollEnabled = isTv || !overlayOpen,
        modifier = Modifier.fillMaxSize().then(scrollGestureMod),
        contentPadding = PaddingValues(horizontal = (width.listHorizontalPaddingDp(isTv) + if (isTv) 0 else width.outerHorizontalPaddingDp(false)).dp),
    ) {
        item("title") {
            Column(Modifier.padding(top = 12.dp, bottom = 20.dp)) {
                Text(
                    ch.title,
                    style = TextStyle(fontSize = (fontSp + 6).sp, lineHeight = ((fontSp + 6) * 1.45f).sp, color = readerInk),
                )
                if (ch.notice.isNotEmpty()) {
                    Text(
                        ch.notice,
                        style = MaterialTheme.typography.bodyMedium,
                        color = readerNotice,
                        modifier = Modifier.padding(top = 10.dp),
                    )
                }
            }
        }
        itemsIndexed(ch.paragraphs, key = { idx, _ -> "p:$idx" }) { idx, raw ->
            val normalized = normalizeReaderParagraph(raw)
            val image = images[idx]
            if (image != null) {
                ReaderImage(image, Modifier.padding(bottom = (fontSp * 0.5f).dp))
            } else if (normalized.isNotEmpty()) {
                val isSpoken = effectiveSpoken >= 0 && idx == effectiveSpoken
                Text(
                    normalized,
                    style = bodyStyle,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(bottom = (fontSp * 0.5f).dp)
                        .then(
                            if (isSpoken) Modifier.clip(RoundedCornerShape(6.dp)).background(effectiveHighlight)
                            else Modifier,
                        ),
                )
            }
        }
        item("end") {
            Column(Modifier.fillMaxWidth().padding(vertical = 40.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(
                    readerEndFooterText(ch, isPaged = false),
                    style = MaterialTheme.typography.bodyMedium,
                    color = readerInkDim,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (ch.nextId.isEmpty() && ch.bookStatus != "已完结" && r.book.source == Mode.FANQIE) {
                    Text(
                        "检查新章节",
                        style = MaterialTheme.typography.bodyMedium,
                        color = accent,
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .clickable { vm.checkReaderUpdates(advanceToNext = true) }
                            .padding(vertical = 4.dp),
                    )
                }
            }
        }
    }
}

internal fun readerEndFooterText(ch: ReadChapter, isPaged: Boolean): String = when {
    ch.nextId.isNotEmpty() -> if (isPaged) "本章完 · 再翻一页进入下一章" else "本章完 · 继续翻页进入下一章"
    ch.bookStatus == "已完结" -> "全书完"
    else -> if (isPaged) "已读到最新章节 · 再翻一页检查更新" else "已读到最新章节"
}

internal fun classifyPhoneReaderTap(x: Float, width: Float): ReaderTapZone = when {
    width <= 0 -> ReaderTapZone.MENU
    x < width * 0.3f -> ReaderTapZone.PREV
    x > width * 0.7f -> ReaderTapZone.NEXT
    else -> ReaderTapZone.MENU
}

internal fun readerDragOffset(dx: Float, canTurn: Boolean) = if (canTurn) dx else dx * 0.22f

internal fun commitReaderDrag(dx: Float, vx: Float, width: Float, flingSpeed: Float): Boolean =
    abs(dx) > width * 0.25f || (dx * vx > 0f && abs(vx) > flingSpeed)

internal val ReaderAutoScrollSpeed.charsPerMinute: Int get() = when (this) {
    ReaderAutoScrollSpeed.OFF -> 0
    ReaderAutoScrollSpeed.SLOW -> 300
    ReaderAutoScrollSpeed.MEDIUM -> 500
    ReaderAutoScrollSpeed.FAST -> 800
}

internal fun autoTurnDelayMs(chars: Int, charsPerMinute: Int) = maxOf(4000L, chars * 60000L / charsPerMinute)

@Composable
private fun PhonePageTurn(
    vm: AppViewModel, chapter: ReadChapter, pages: List<ReaderPage>, index: Int,
    overlayOpen: Boolean, speaking: Boolean, turn: (Int) -> Unit, render: @Composable (ReaderPage) -> Unit,
) {
    val paper = TvColors.readerPaper
    val slide = vm.readerPageTransition == ReaderPageTransition.SLIDE
    val protect = vm.readerAntiMistouch
    val speed = vm.readerAutoScrollSpeed.charsPerMinute
    val scope = rememberCoroutineScope()
    var offset by remember(chapter, pages) { mutableFloatStateOf(0f) }
    var dragging by remember(chapter, pages) { mutableStateOf(false) }
    var settling by remember(chapter, pages) { mutableStateOf(false) }
    val currentTurn by rememberUpdatedState(turn)
    fun available(step: Int): Boolean = index + step in pages.indices ||
        (if (step > 0) chapter.nextId else chapter.prevId).isNotEmpty()

    LaunchedEffect(chapter, pages, index, speed, overlayOpen, speaking, dragging) {
        if (speed == 0 || overlayOpen || speaking || dragging) return@LaunchedEffect
        delay(autoTurnDelayMs(pages[index].slices.sumOf { it.text.length }, speed))
        if (available(1)) vm.turnPage(1) else {
            vm.selectReaderAutoScrollSpeed(ReaderAutoScrollSpeed.OFF)
            vm.showToast("已读到最新章节，自动翻页已关闭")
        }
    }
    BoxWithConstraints(Modifier.fillMaxSize().clipToBounds()) {
        val width = constraints.maxWidth.toFloat().coerceAtLeast(1f)
        LaunchedEffect(chapter, pages, index, width, slide) {
            vm.readerPages.collect { step ->
                if (dragging || settling || step == 0) return@collect
                settling = true
                try {
                    if (slide && available(step)) {
                        animate(offset, -width * step, animationSpec = tween(180)) { value, _ -> offset = value }
                    }
                    currentTurn(step)
                } finally {
                    offset = 0f
                    settling = false
                }
            }
        }
        val gestures = if (overlayOpen) Modifier else Modifier
            .pointerInput(index, width, protect) {
                detectTapGestures(
                    onLongPress = { if (classifyPhoneReaderTap(it.x, width) == ReaderTapZone.MENU) vm.intent(UiIntent.OpenReaderMenu) },
                    onTap = {
                        when (classifyPhoneReaderTap(it.x, width)) {
                            ReaderTapZone.NEXT -> vm.turnPage(1)
                            ReaderTapZone.PREV -> vm.turnPage(-1)
                            ReaderTapZone.MENU -> if (!protect) vm.intent(UiIntent.OpenReaderMenu) else vm.showToast("长按中央打开阅读设置")
                        }
                    },
                )
            }
            .pointerInput(chapter, index, width, slide, speaking) {
                var dx = 0f
                var dy = 0f
                val velocity = VelocityTracker()
                val flingSpeed = 350.dp.toPx()
                val verticalThreshold = 48.dp.toPx()
                fun finish(cancelled: Boolean) {
                    if (!dragging) return
                    dragging = false
                    val horizontal = abs(dx) > abs(dy)
                    val travel = if (horizontal) dx else dy
                    val step = if (travel < 0) 1 else -1
                    val commit = if (horizontal) commitReaderDrag(dx, velocity.calculateVelocity().x, width, flingSpeed)
                        else abs(dy) >= verticalThreshold
                    val canCheckUpdate = step > 0 && !available(1) && chapter.bookStatus != "已完结"
                    if (!cancelled && commit && (available(step) || canCheckUpdate)) {
                        vm.turnPage(step)
                    } else if (offset != 0f) {
                        settling = true
                        scope.launch {
                            try {
                                animate(offset, 0f, animationSpec = spring(dampingRatio = 0.82f, stiffness = 500f)) { value, _ -> offset = value }
                            } finally {
                                offset = 0f
                                settling = false
                            }
                        }
                    }
                }
                detectDragGestures(
                    onDragStart = {
                        velocity.resetTracking()
                        dx = 0f
                        dy = 0f
                        dragging = !settling
                    },
                    onDragCancel = { finish(true) }, onDragEnd = { finish(false) },
                ) { touch, delta ->
                    if (dragging) {
                        touch.consume()
                        velocity.addPosition(touch.uptimeMillis, touch.position)
                        dx += delta.x
                        dy += delta.y
                        offset = if (slide && abs(dx) > abs(dy)) {
                            readerDragOffset(dx.coerceIn(-width, width), available(if (dx < 0) 1 else -1))
                        } else 0f
                    }
                }
            }
        Box(Modifier.fillMaxSize().then(gestures)) {
            val step = if (offset < 0) 1 else -1
            val preview = offset != 0f && available(step)
            val previousOnTop = preview && step < 0
            if (preview) {
                Box(Modifier.fillMaxSize().zIndex(if (previousOnTop) 1f else 0f).graphicsLayer {
                    translationX = if (previousOnTop) offset - width else (width + offset) * 0.10f
                    shadowElevation = if (previousOnTop) 7.dp.toPx() else 0f
                }.background(paper), contentAlignment = Alignment.Center) {
                    val adjacent = pages.getOrNull(index + step)
                    if (adjacent != null) render(adjacent)
                    else Text(if (step > 0) "松开进入下一章" else "松开返回上一章", color = TvColors.readerInkDim)
                }
            }
            Box(Modifier.fillMaxSize().graphicsLayer {
                translationX = if (previousOnTop) offset * 0.10f else offset
                shadowElevation = if (preview && step > 0) 7.dp.toPx() else 0f
            }.background(paper)) { render(pages[index]) }
        }
    }
}

internal fun phoneReaderMeta(chapter: Int, total: Int, pages: String, clock: String, level: Int, charging: Boolean) = buildString {
    append("$chapter/${total}章")
    if (pages.isNotEmpty()) append(" · $pages")
    append("   $clock")
    if (level in 0..100) {
        append(" · ")
        if (charging) append("充电 ")
        append("$level%")
    }
}

@Composable
private fun PhoneReaderFooter(ch: ReadChapter, pages: String) {
    val device = rememberDeviceStatus()
    val style = TextStyle(color = TvColors.readerInkDim, fontSize = 11.sp, fontFeatureSettings = "tnum")
    Row(Modifier.fillMaxWidth().height(24.dp).padding(horizontal = 16.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(ch.title, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        Text(phoneReaderMeta(ch.index + 1, ch.total, pages, device.clock, device.level, device.charging), style = style, maxLines = 1)
    }
}

/**
 * Non-interfering touch recognizer for [ReaderMode.SCROLL]:
 * - Never blocks vertical LazyColumn scrolling.
 * - Pauses auto-scroll while finger is down; single tap pauses/resumes auto-scroll.
 * - Long-press (>= 450ms) in the center zone opens [ReaderMenu] (or single tap when anti-mistouch is off).
 */
@Composable
private fun Modifier.scrollTouchGestures(
    antiMistouch: Boolean,
    autoScrollActive: Boolean,
    onTouchHoldChange: (Boolean) -> Unit,
    onToggleAutoScroll: () -> Unit,
    onOpenMenu: () -> Unit,
): Modifier {
    val currentAntiMistouch by rememberUpdatedState(antiMistouch)
    val currentAutoScrollActive by rememberUpdatedState(autoScrollActive)
    val currentHoldChange by rememberUpdatedState(onTouchHoldChange)
    val currentToggleAutoScroll by rememberUpdatedState(onToggleAutoScroll)
    val currentOpenMenu by rememberUpdatedState(onOpenMenu)
    return pointerInput(Unit) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            val startPos = down.position
            val zone = classifyReaderTapZone(startPos.x, startPos.y, size.width.toFloat(), size.height.toFloat())
            val slop = viewConfiguration.touchSlop
            var lastUptimeMs = down.uptimeMillis
            val deadlineMs = down.uptimeMillis + READER_LONG_PRESS_MS
            var movedBeyondSlop = false
            var longPressFired = false
            currentHoldChange(true)
            try {
                while (true) {
                    val event = if (zone == ReaderTapZone.MENU && !movedBeyondSlop && !longPressFired) {
                        val remaining = (deadlineMs - lastUptimeMs).coerceAtLeast(1L)
                        withTimeoutOrNull(remaining) { awaitPointerEvent() }
                    } else {
                        awaitPointerEvent()
                    }
                    if (event == null) {
                        longPressFired = true
                        currentOpenMenu()
                        do {
                            val drain = awaitPointerEvent()
                            drain.changes.forEach { it.consume() }
                        } while (drain.changes.any { it.pressed })
                        return@awaitEachGesture
                    }
                    val change = event.changes.firstOrNull { it.id == down.id }
                    if (change == null || !change.pressed) break
                    lastUptimeMs = change.uptimeMillis
                    if (change.isConsumed || (change.position - startPos).getDistance() > slop) {
                        movedBeyondSlop = true
                    }
                    if (zone == ReaderTapZone.MENU && !movedBeyondSlop && lastUptimeMs >= deadlineMs) {
                        longPressFired = true
                        change.consume()
                        currentOpenMenu()
                        do {
                            val drain = awaitPointerEvent()
                            drain.changes.forEach { it.consume() }
                        } while (drain.changes.any { it.pressed })
                        return@awaitEachGesture
                    }
                }
            } finally {
                currentHoldChange(false)
            }
            if (longPressFired || movedBeyondSlop) return@awaitEachGesture
            when {
                zone == ReaderTapZone.MENU && !currentAntiMistouch -> currentOpenMenu()
                currentAutoScrollActive -> currentToggleAutoScroll()
            }
        }
    }
}

/** Reading settings drawer: mode, font, line height, column width, page transition, anti-mistouch, auto-scroll, TOC, exit. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ReaderMenu(vm: AppViewModel, ch: ReadChapter?) {
    val isTv = LocalIsTv.current
    val first = remember { FocusRequester() }
    val close = { vm.intent(UiIntent.CloseReaderMenu) }
    if (isTv) {
        LaunchedEffect(Unit) {
            withFrameNanos { }
            runCatching { first.requestFocus() }
        }
    }
    OverlayFrame(Color(0x99000000), close, alignment = Alignment.CenterEnd) {
        Column(
            Modifier
                .fillMaxHeight()
                .width(320.dp)
                .background(TvColors.surface)
                .pointerInput(Unit) { detectTapGestures {} }
                .then(if (isTv) Modifier else Modifier.safeDrawingPadding())
                .verticalScroll(rememberScrollState())
                .padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SectionTitle("阅读设置")

            Text("翻页方式", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                ReaderMode.entries.forEachIndexed { idx, preset ->
                    PillButton(
                        text = preset.label,
                        onClick = { vm.selectReaderMode(preset) },
                        modifier = if (isTv && idx == 0) Modifier.focusRequester(first) else Modifier,
                        selected = vm.readerMode == preset,
                    )
                }
            }

            Text("字号 ${vm.readerFontSp}", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PillButton("A−", { vm.setReaderFont(-2) })
                PillButton("A+", { vm.setReaderFont(+2) })
            }

            Text("行距", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ReaderLineHeight.entries.forEach { preset ->
                    PillButton(
                        text = preset.label,
                        onClick = { vm.selectReaderLineHeight(preset) },
                        selected = vm.readerLineHeight == preset,
                    )
                }
            }

            Text("版心宽度", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ReaderWidth.entries.forEach { preset ->
                    PillButton(
                        text = preset.label,
                        onClick = { vm.selectReaderWidth(preset) },
                        selected = vm.readerWidth == preset,
                    )
                }
            }

            if (vm.readerMode == ReaderMode.PAGED && !isTv) {
                Text("翻页动画", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ReaderPageTransition.entries.forEach { preset ->
                        PillButton(
                            text = preset.label,
                            onClick = { vm.selectReaderPageTransition(preset) },
                            selected = vm.readerPageTransition == preset,
                        )
                    }
                }
            }

            if (vm.readerMode == ReaderMode.SCROLL) {
                Text("自动滚动", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    ReaderAutoScrollSpeed.entries.forEach { preset ->
                        PillButton(
                            text = preset.label,
                            onClick = { vm.selectReaderAutoScrollSpeed(preset) },
                            selected = vm.readerAutoScrollSpeed == preset,
                        )
                    }
                }
            }

            if (!isTv) {
                Text("中央菜单防误触", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PillButton(
                        text = "长按呼出",
                        onClick = { vm.selectReaderAntiMistouch(true) },
                        selected = vm.readerAntiMistouch,
                    )
                    PillButton(
                        text = "单击呼出",
                        onClick = { vm.selectReaderAntiMistouch(false) },
                        selected = !vm.readerAntiMistouch,
                    )
                }
            }

            if (ch != null) {
                val audio = vm.readerAudio
                Text("官方智能听书", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (!audio.active) {
                        PillButton("开始听书", { close(); vm.toggleReaderAudio() })
                    } else {
                        PillButton(
                            text = if (audio.paused) "继续听书" else "暂停听书",
                            onClick = { vm.toggleReaderAudioPlayPause() },
                            selected = !audio.paused,
                        )
                        PillButton("停止听书", { vm.stopReaderAudio() })
                    }
                }

                // 定时停止 (#1217): the remote reaches every preset here, the running one marked.
                val sleep = vm.sleepTimer.state
                Text(
                    readerSleepTimerLabel(sleep),
                    style = MaterialTheme.typography.bodyMedium,
                    color = if (sleep.isActive) LocalAccent.current else TvColors.textDim,
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SleepTimerPreset.entries.forEach { preset ->
                        PillButton(
                            text = preset.readerLabel,
                            onClick = { vm.selectReaderSleepTimer(preset) },
                            selected = preset == sleep.activePreset,
                        )
                    }
                }

                Text("朗读倍速", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    READER_AUDIO_SPEEDS.forEach { sp ->
                        PillButton(
                            text = formatReaderAudioSpeed(sp),
                            onClick = { vm.selectReaderAudioSpeed(sp) },
                            selected = abs(vm.readerAudioSpeed - sp) < 0.01f,
                        )
                    }
                }

                Text("朗读音色", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                val displayTones = audio.tones.ifEmpty { DEFAULT_READER_AUDIO_TONES }
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    displayTones.forEach { tone ->
                        PillButton(
                            text = tone.label,
                            onClick = { vm.selectReaderAudioTone(tone.id) },
                            selected = vm.readerAudioToneId == tone.id,
                        )
                    }
                }

                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PillButton(
                        text = "逐句流式（需登录）",
                        onClick = { vm.toggleReaderAudioStreamTts() },
                        selected = vm.readerAudioStreamTts,
                    )
                }

                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (ch.prevId.isNotEmpty()) PillButton("上一章", { close(); vm.turnChapter(-1, atEnd = false) })
                    if (ch.nextId.isNotEmpty()) PillButton("下一章", { close(); vm.turnChapter(+1) })
                }
            }
            PillButton("目录", { vm.openReaderToc() })
            PillButton("切换平台", vm::openModePickerFromContextMenu)
            PillButton("退出阅读", { vm.intent(UiIntent.CloseReader) })
        }
    }
}

/** Compact floating audio controls shown inside [ChapterReader] while Fanqie official AI reading is active. */
@Composable
private fun ReaderAudioBar(
    vm: AppViewModel,
    paperTheme: ReaderPaperTheme,
    isTv: Boolean,
    modifier: Modifier = Modifier,
) {
    val audio = vm.readerAudio
    val isDarkPaper = paperTheme.isDarkPaper
    val surface = if (isDarkPaper) Color(0xEE221F1A) else paperTheme.surface.copy(alpha = 0.96f)
    val controlBg = if (isDarkPaper) Color(0xFF2E2A23) else paperTheme.background.copy(alpha = 0.94f)
    val borderColor = if (isDarkPaper) Color(0x28FFFFFF) else Color(0x2222201B)
    val ink = paperTheme.ink
    val inkDim = paperTheme.inkDim
    val accent = accentOf(Mode.FANQIE, vm.modeInfo(Mode.FANQIE), darkTheme = isDarkPaper)
    val shape = RoundedCornerShape(14.dp)

    val paraLabel = audio.spokenParagraph?.takeIf { audio.totalParagraphs > 0 }?.let {
        "第 ${it + 1}/${audio.totalParagraphs} 段"
    }.orEmpty()
    val timeLabel = "${formatReaderAudioTime(audio.positionMs)} / ${formatReaderAudioTime(audio.durationMs)}"
    val toneLabel = buildString {
        append(audio.toneTitle.ifBlank { "官方朗读" })
        if (audio.loading) append(" · 加载中")
    }

    Column(
        modifier = modifier
            .clip(shape)
            .background(surface, shape)
            .border(1.dp, borderColor, shape)
            .pointerInput(Unit) { detectTapGestures {} }
            .padding(horizontal = if (isTv) 16.dp else 12.dp, vertical = if (isTv) 10.dp else 8.dp),
        verticalArrangement = Arrangement.spacedBy(if (isTv) 8.dp else 6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (audio.streaming) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .background(accent.copy(alpha = 0.2f))
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = "流式",
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontSize = 10.5.sp,
                            fontWeight = FontWeight.SemiBold,
                        ),
                        color = accent,
                        maxLines = 1,
                    )
                }
            }
            Text(
                text = toneLabel,
                style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.Medium),
                color = ink,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (paraLabel.isNotEmpty()) {
                Text(
                    text = paraLabel,
                    style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                    color = inkDim,
                    maxLines = 1,
                )
            }
            Text(
                text = timeLabel,
                style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                color = inkDim,
                maxLines = 1,
            )
            val sleep = vm.sleepTimer.state
            if (sleep.isActive) {
                Text(
                    text = readerSleepTimerLabel(sleep),
                    style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                    color = accent,
                    maxLines = 1,
                )
            }
        }

        if (isTv) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                PillButton("上段", { vm.stepReaderAudioParagraph(-1) })
                PillButton(
                    text = if (audio.paused) "继续" else "暂停",
                    onClick = { vm.toggleReaderAudioPlayPause() },
                    selected = !audio.paused,
                )
                PillButton("下段", { vm.stepReaderAudioParagraph(+1) })
                PillButton(formatReaderAudioSpeed(audio.speed), { vm.cycleReaderAudioSpeed() })
                Spacer(Modifier.weight(1f))
                PillButton("停止", { vm.stopReaderAudio() })
            }
        } else {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                ReaderAudioIconAction(
                    icon = PhoneIcons.SkipBack,
                    contentDescription = "上一段",
                    containerColor = controlBg,
                    borderColor = borderColor,
                    tint = ink,
                    onClick = { vm.stepReaderAudioParagraph(-1) },
                )
                ReaderAudioIconAction(
                    icon = if (audio.paused) PhoneIcons.Play else PhoneIcons.Pause,
                    contentDescription = if (audio.paused) "继续听书" else "暂停听书",
                    containerColor = accent.copy(alpha = 0.2f),
                    borderColor = accent.copy(alpha = 0.5f),
                    tint = accent,
                    onClick = { vm.toggleReaderAudioPlayPause() },
                )
                ReaderAudioIconAction(
                    icon = PhoneIcons.SkipForward,
                    contentDescription = "下一段",
                    containerColor = controlBg,
                    borderColor = borderColor,
                    tint = ink,
                    onClick = { vm.stepReaderAudioParagraph(+1) },
                )
                Box(
                    modifier = Modifier
                        .height(32.dp)
                        .widthIn(min = 48.dp)
                        .clip(CircleShape)
                        .background(controlBg)
                        .border(1.dp, borderColor, CircleShape)
                        .semantics { contentDescription = "切换朗读倍速" }
                        .clickable(role = Role.Button) { vm.cycleReaderAudioSpeed() }
                        .padding(horizontal = 10.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = formatReaderAudioSpeed(audio.speed),
                        style = MaterialTheme.typography.labelMedium.copy(
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            fontFeatureSettings = "tnum",
                        ),
                        color = ink,
                        maxLines = 1,
                    )
                }
                Spacer(Modifier.weight(1f))
                ReaderAudioIconAction(
                    icon = PhoneIcons.Close,
                    contentDescription = "停止听书",
                    containerColor = controlBg,
                    borderColor = borderColor,
                    tint = inkDim,
                    onClick = { vm.stopReaderAudio() },
                )
            }
        }
    }
}

@Composable
private fun ReaderAudioIconAction(
    icon: ImageVector,
    contentDescription: String,
    containerColor: Color,
    borderColor: Color,
    tint: Color,
    onClick: () -> Unit,
) {
    Box(
        modifier = Modifier
            .size(32.dp)
            .clip(CircleShape)
            .background(containerColor)
            .border(1.dp, borderColor, CircleShape)
            .semantics { this.contentDescription = contentDescription }
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PhoneIcon(icon = icon, contentDescription = null, modifier = Modifier.size(16.dp), tint = tint)
    }
}
