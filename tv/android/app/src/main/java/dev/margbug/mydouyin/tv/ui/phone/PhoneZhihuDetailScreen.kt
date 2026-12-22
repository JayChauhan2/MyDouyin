package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadImage
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.DetailUi
import dev.margbug.mydouyin.tv.ui.LocalImageLoader
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics
import dev.margbug.mydouyin.tv.ui.valueOrNull
import java.text.NumberFormat
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull

internal const val ZHIHU_DETAIL_SCREEN_TAG = "zhihuDetailScreen"
internal const val ZHIHU_DETAIL_BODY_TAG = "zhihuDetailBody"
internal const val ZHIHU_DETAIL_META_TAG = "zhihuDetailMeta"
internal const val ZHIHU_DETAIL_QDESC_TAG = "zhihuDetailQuestionDesc"
internal const val ZHIHU_DETAIL_QDESC_TOGGLE_TAG = "zhihuDetailQuestionDescToggle"

private val CollectAmber = Color(0xFFF59E0B)

// ------------------------------------------------------------------ Pure, testable helpers

internal sealed interface ZhihuArticleBlock {
    data class Paragraph(val text: String, val isTimestamp: Boolean) : ZhihuArticleBlock
    /** [heightToWidthRatio] is height / width (0.0 when unknown). */
    data class Image(val url: String, val heightToWidthRatio: Double, val galleryIndex: Int) : ZhihuArticleBlock
}

internal object ZhihuArticleFormatter {
    fun buildBlocks(
        chapter: ReadChapter?,
        detail: Detail?,
        fallbackExcerpt: String,
        resolveImageUrl: (String) -> String = { it },
    ): Pair<List<ZhihuArticleBlock>, List<String>> {
        val blocks = mutableListOf<ZhihuArticleBlock>()
        val galleryUrls = mutableListOf<String>()

        if (chapter != null && (chapter.paragraphs.isNotEmpty() || chapter.images.isNotEmpty())) {
            val imagesByIndex = LinkedHashMap<Int, MutableList<ReadImage>>()
            for (img in chapter.images) {
                imagesByIndex.getOrPut(img.index) { mutableListOf() }.add(img)
            }
            val total = chapter.paragraphs.size
            for (idx in 0 until total) {
                val imgs = imagesByIndex.remove(idx)
                if (imgs != null) {
                    for (img in imgs) {
                        val url = resolveImageUrl(img.url.trim())
                        if (url.isNotEmpty()) {
                            val gIdx = galleryUrls.size
                            galleryUrls += url
                            blocks += ZhihuArticleBlock.Image(url, img.ratio, gIdx)
                        }
                    }
                }
                val text = chapter.paragraphs[idx].trim()
                if (text.isNotEmpty()) {
                    val isTs = idx == total - 1 && (text.startsWith("发布于 ") || text.startsWith("编辑于 "))
                    blocks += ZhihuArticleBlock.Paragraph(text, isTs)
                }
            }
            for (idx in imagesByIndex.keys.sorted()) {
                for (img in imagesByIndex[idx].orEmpty()) {
                    val url = resolveImageUrl(img.url.trim())
                    if (url.isNotEmpty()) {
                        val gIdx = galleryUrls.size
                        galleryUrls += url
                        blocks += ZhihuArticleBlock.Image(url, img.ratio, gIdx)
                    }
                }
            }
            if (blocks.isNotEmpty()) return blocks to galleryUrls
        }

        val postBody = detail?.postBody
        if (postBody != null && postBody.blocks.isNotEmpty()) {
            for (blk in postBody.blocks) {
                if (blk.kind.equals("image", ignoreCase = true)) {
                    val raw = postBody.images.getOrNull(blk.imageIndex)?.trim().orEmpty()
                    val url = resolveImageUrl(raw)
                    if (url.isNotEmpty()) {
                        val gIdx = galleryUrls.size
                        galleryUrls += url
                        val hwRatio = if (blk.ratio > 0f) 1.0 / blk.ratio.toDouble() else 0.0
                        blocks += ZhihuArticleBlock.Image(url, hwRatio, gIdx)
                    }
                } else {
                    val text = blk.runs.joinToString("") { it.text }.trim()
                    if (text.isNotEmpty()) {
                        blocks += ZhihuArticleBlock.Paragraph(text, isTimestamp = false)
                    }
                }
            }
            if (blocks.isNotEmpty()) return blocks to galleryUrls
        }

        val fallback = detail?.description?.trim()?.takeIf { it.isNotEmpty() }
            ?: fallbackExcerpt.trim()
        if (fallback.isNotEmpty()) {
            fallback.split('\n').forEach { line ->
                val trimmed = line.trim()
                if (trimmed.isNotEmpty()) {
                    blocks += ZhihuArticleBlock.Paragraph(trimmed, isTimestamp = false)
                }
            }
        }
        return blocks to galleryUrls
    }

    private fun firstString(extras: List<JsonObject>, key: String): String {
        for (ex in extras) {
            val v = ex[key]?.let { runCatching { it.jsonPrimitive.contentOrNull }.getOrNull() }?.trim().orEmpty()
            if (v.isNotEmpty()) return v
        }
        return ""
    }

    private fun maxLong(extras: List<JsonObject>, vararg keys: String): Long {
        var best = 0L
        for (ex in extras) {
            for (k in keys) {
                val v = ex[k]?.let { runCatching { it.jsonPrimitive.longOrNull }.getOrNull() } ?: 0L
                if (v > best) best = v
            }
        }
        return best
    }

    fun answerCount(
        card: MediaCard,
        rootDetail: Detail?,
        episodes: List<Episode>,
        answerDetail: Detail? = null,
    ): Int {
        val extras = listOfNotNull(answerDetail?.card?.extra, rootDetail?.card?.extra, card.extra)
        val kind = firstString(extras, "contentKind").lowercase(Locale.ROOT)
        if (kind == "article" || kind == "pin" || kind == "gallery") return 0
        val explicit = maxLong(extras, "answerCount").toInt()
        val workId = firstString(extras, "workId").lowercase(Locale.ROOT)
        val isQuestionLinked = kind == "question" || card.id.startsWith("question:") || workId.startsWith("question:")
        val detailEps = maxOf(rootDetail?.card?.totalEpisodes ?: 0, answerDetail?.card?.totalEpisodes ?: 0)
        return if (explicit > 0 || isQuestionLinked || detailEps > 1 || episodes.size > 1) {
            maxOf(explicit, detailEps, episodes.size)
        } else {
            0
        }
    }

    fun questionMetaText(
        card: MediaCard,
        rootDetail: Detail?,
        episodes: List<Episode>,
        answerDetail: Detail? = null,
        brandLabel: String = "知乎",
    ): String {
        val extras = listOfNotNull(answerDetail?.card?.extra, rootDetail?.card?.extra, card.extra)
        val kind = firstString(extras, "contentKind").lowercase(Locale.ROOT)
        val brand = brandLabel.ifBlank { "知乎" }

        if (kind == "article") {
            val pub = firstString(extras, "pubTime")
            return if (pub.isEmpty()) "${brand}专栏" else "${brand}专栏 · $pub"
        }
        if (kind == "pin" || kind == "gallery") {
            val pub = firstString(extras, "pubTime")
            return if (pub.isEmpty()) "${brand}想法" else "${brand}想法 · $pub"
        }

        val count = answerCount(card, rootDetail, episodes, answerDetail)
        val parts = mutableListOf<String>()
        if (count > 0) {
            parts += "全部回答 · ${formatWithCommas(count.toLong())}"
        } else {
            parts += brand
        }

        val progress = firstString(extras, "progressText")
        var addedFollowers = false
        if (progress.isNotEmpty()) {
            val firstSegment = progress.substringBefore('·').trim()
            if (firstSegment.startsWith("关注者 ")) {
                val countPart = firstSegment.removePrefix("关注者 ").trim()
                if (countPart.isNotEmpty()) {
                    parts += "$countPart 个关注"
                    addedFollowers = true
                }
            }
        }
        if (!addedFollowers) {
            val followers = maxLong(extras, "followerCount")
            if (followers > 0L) {
                parts += "${formatWithCommas(followers)} 个关注"
            }
        }
        val joined = parts.joinToString(" · ")
        val interactive = episodes.size > 1 || count > 1 || parentQuestionId(card, rootDetail, answerDetail) != null
        return if (interactive) "$joined ›" else joined
    }

    fun parentQuestionId(
        card: MediaCard,
        rootDetail: Detail?,
        answerDetail: Detail? = null,
    ): String? {
        val candidates = listOfNotNull(
            answerDetail?.card?.extraText("workId"),
            rootDetail?.card?.extraText("workId"),
            card.extraText("workId"),
        )
        for (raw in candidates) {
            val trimmed = raw.trim()
            if (trimmed.startsWith("question:", ignoreCase = true) && trimmed != card.id) {
                return trimmed
            }
        }
        return null
    }

    fun questionDescription(
        card: MediaCard,
        rootDetail: Detail?,
        answerDetail: Detail? = null,
    ): String {
        val extras = listOfNotNull(answerDetail?.card?.extra, rootDetail?.card?.extra, card.extra)
        val explicit = firstString(extras, "questionDesc")
        if (explicit.isNotEmpty()) return explicit
        val kind = firstString(extras, "contentKind").lowercase(Locale.ROOT)
        if (kind == "question" || card.id.startsWith("question:")) {
            val fallback = rootDetail?.description?.trim().orEmpty()
            if (fallback.isNotEmpty()) return fallback
        }
        return ""
    }

    fun questionImageUrls(
        card: MediaCard,
        rootDetail: Detail?,
        answerDetail: Detail? = null,
        resolveImageUrl: (String) -> String = { it },
    ): List<String> {
        val extras = listOfNotNull(answerDetail?.card?.extra, rootDetail?.card?.extra, card.extra)
        val seen = LinkedHashSet<String>()
        val urls = mutableListOf<String>()
        for (ex in extras) {
            val arr = ex["questionImages"] as? JsonArray ?: continue
            for (elem in arr) {
                val raw = runCatching { elem.jsonPrimitive.contentOrNull }.getOrNull()?.trim().orEmpty()
                if (raw.isEmpty()) continue
                val resolved = resolveImageUrl(raw)
                if (resolved.isNotEmpty() && seen.add(resolved)) {
                    urls += resolved
                }
            }
            if (urls.isNotEmpty()) break
        }
        return urls
    }

    fun shouldCollapseQuestionDescription(text: String, images: List<String>): Boolean {
        if (images.isNotEmpty()) return true
        if (text.length > 85) return true
        return text.count { it == '\n' } >= 3
    }

    fun subMetaText(upvoteCount: Long, contentKind: String, pubTime: String): String {
        if (upvoteCount > 0L) {
            val num = formatWithCommas(upvoteCount)
            return when (contentKind.lowercase(Locale.ROOT)) {
                "article" -> "$num 人赞同了该文章"
                "pin", "gallery" -> "$num 人赞了该想法"
                else -> "$num 人赞同了该回答"
            }
        }
        return pubTime.trim()
    }

    fun shareUrl(card: MediaCard): String? {
        for (key in listOf("shareUrl", "url", "webUrl")) {
            val explicit = card.extraText(key).trim()
            if (explicit.startsWith("http://") || explicit.startsWith("https://")) return explicit
        }
        val sep = card.id.indexOf(':')
        if (sep <= 0 || sep >= card.id.lastIndex) return null
        val kind = card.id.substring(0, sep).lowercase(Locale.ROOT)
        val id = card.id.substring(sep + 1)
        return when (kind) {
            "question" -> "https://www.zhihu.com/question/$id"
            "answer" -> "https://www.zhihu.com/answer/$id"
            "article" -> "https://zhuanlan.zhihu.com/p/$id"
            "pin" -> "https://www.zhihu.com/pin/$id"
            "zvideo" -> "https://www.zhihu.com/zvideo/$id"
            else -> null
        }
    }

    fun formatWithCommas(value: Long): String =
        NumberFormat.getIntegerInstance(Locale.US).format(value.coerceAtLeast(0L))
}

// ------------------------------------------------------------------ Composable Screen

private data class ZhihuSocialState(
    val liked: Boolean = false,
    val likeCount: Long = 0L,
    val downvoted: Boolean = false,
    val collected: Boolean = false,
    val collectCount: Long = 0L,
    val followed: Boolean = false,
    val commentCount: Long = 0L,
)

private fun seedSocialFrom(card: MediaCard, detail: Detail?): ZhihuSocialState {
    val detCard = detail?.card ?: card
    fun boolExtra(key: String): Boolean =
        detCard.extra[key]?.let { runCatching { it.jsonPrimitive.booleanOrNull }.getOrNull() }
            ?: card.extra[key]?.let { runCatching { it.jsonPrimitive.booleanOrNull }.getOrNull() }
            ?: false
    val likes = detCard.extraCount("upvoteCount", "likeCount", "likes")
        ?: card.extraCount("upvoteCount", "likeCount", "likes")
        ?: 0L
    val collects = detCard.extraCount("collectCount", "collects")
        ?: card.extraCount("collectCount", "collects")
        ?: 0L
    val comments = detCard.extraCount("commentCount", "comments")
        ?: card.extraCount("commentCount", "comments")
        ?: 0L
    return ZhihuSocialState(
        liked = boolExtra("liked"),
        likeCount = likes.coerceAtLeast(0L),
        collected = detail?.collected == true || boolExtra("collected"),
        collectCount = collects.coerceAtLeast(0L),
        followed = detail?.followed == true || boolExtra("following"),
        commentCount = comments.coerceAtLeast(0L),
    )
}

/**
 * Dedicated Android phone/tablet Zhihu Q&A & Article detail screen (parity with iOS `ZhihuArticleViewController`).
 * Always renders as a clean vertical scrollable Q&A/article page — never the horizontal novel page-turner.
 */
@Composable
internal fun PhoneZhihuDetailScreen(
    vm: AppViewModel,
    ui: DetailUi,
    blocked: Boolean = false,
) {
    val card = ui.card
    val rootDetail = ui.load.valueOrNull
    val episodes = remember(rootDetail) { rootDetail?.routes?.firstOrNull()?.episodes.orEmpty() }
    val core = vm.client
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val haptics = rememberPhoneHaptics()
    val listState = rememberLazyListState()
    val tokens = MyDouyinColors.current
    val dark = tokens.isDark
    val mutedInk = zhihuMutedInk(dark)
    val chipFill = zhihuChipFill(dark)

    var chapter by remember(card.source.id, card.id) { mutableStateOf<ReadChapter?>(null) }
    var activeAnswerDetail by remember(card.source.id, card.id) { mutableStateOf<Detail?>(null) }
    var activeEpisodeIndex by remember(card.source.id, card.id) { mutableIntStateOf(0) }
    var isLoadingBody by remember(card.source.id, card.id) { mutableStateOf(true) }
    var loadError by remember(card.source.id, card.id) { mutableStateOf<String?>(null) }
    var reloadNonce by remember(card.source.id, card.id) { mutableIntStateOf(0) }
    var isQuestionDescExpanded by remember(card.source.id, card.id) { mutableStateOf(false) }

    var social by remember(card.source.id, card.id) { mutableStateOf(seedSocialFrom(card, rootDetail)) }
    var pendingLike by remember(card.source.id, card.id) { mutableStateOf(false) }
    var pendingCollect by remember(card.source.id, card.id) { mutableStateOf(false) }
    var pendingFollow by remember(card.source.id, card.id) { mutableStateOf(false) }

    var answerPickerOpen by remember(card.source.id, card.id) { mutableStateOf(false) }
    var commentsOpen by remember(card.source.id, card.id) { mutableStateOf(false) }
    var galleryState by remember(card.source.id, card.id) { mutableStateOf<Pair<List<String>, Int>?>(null) }

    fun resolveImage(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        if (trimmed.startsWith("/")) {
            val base = core?.endpoint?.apiBaseUrl?.trimEnd('/').orEmpty()
            return if (base.isNotEmpty()) "$base$trimmed" else trimmed
        }
        return vm.imageUrl(trimmed, card.source)
    }

    fun mergeSocial(det: Detail) {
        val fresh = seedSocialFrom(det.card ?: card, det)
        social = social.copy(
            liked = if (pendingLike) social.liked else fresh.liked,
            likeCount = if (pendingLike) social.likeCount else maxOf(fresh.likeCount, if (social.likeCount == 0L) 0L else fresh.likeCount),
            collected = if (pendingCollect) social.collected else fresh.collected,
            collectCount = if (pendingCollect) social.collectCount else fresh.collectCount,
            followed = if (pendingFollow) social.followed else fresh.followed,
            commentCount = maxOf(fresh.commentCount, social.commentCount),
        )
    }

    LaunchedEffect(rootDetail) {
        if (rootDetail != null) mergeSocial(rootDetail)
    }

    suspend fun fetchAnswerDetailIfNeeded(chapterItemId: String) {
        val trimmed = chapterItemId.trim()
        if (core == null || trimmed.isEmpty() || trimmed.startsWith("guest:") || trimmed == card.id) return
        val probe = MediaCard(
            source = card.source,
            id = trimmed,
            title = rootDetail?.card?.title?.ifBlank { card.title } ?: card.title,
        )
        val ansDet = runCatching { core.detail(probe) }.getOrNull() ?: return
        activeAnswerDetail = ansDet
        mergeSocial(ansDet)
    }

    // Load initial chapter (first answer / article body)
    LaunchedEffect(card.source.id, card.id, reloadNonce, core) {
        if (core == null) {
            isLoadingBody = false
            return@LaunchedEffect
        }
        isLoadingBody = true
        loadError = null
        val result = runCatching { core.readChapter(book = card.id, item = "", source = card.source) }
        result.onSuccess { ch ->
            chapter = ch
            activeEpisodeIndex = ch.index.coerceAtLeast(0)
            isLoadingBody = false
            loadError = null
            fetchAnswerDetailIfNeeded(ch.itemId)
        }.onFailure { err ->
            if (err is CancellationException) throw err
            isLoadingBody = false
            loadError = if (rootDetail?.postBody != null || !rootDetail?.description.isNullOrBlank()) {
                null
            } else {
                (err as? CoreException)?.detail?.message?.ifBlank { err.message } ?: err.message ?: "正文加载失败"
            }
        }
    }

    fun selectEpisode(index: Int) {
        val ep = episodes.getOrNull(index) ?: return
        if (core == null) return
        activeEpisodeIndex = index
        activeAnswerDetail = null
        social = social.copy(downvoted = false)
        isLoadingBody = true
        loadError = null
        scope.launch {
            val result = runCatching { core.readChapter(book = card.id, item = ep.id, source = card.source) }
            result.onSuccess { ch ->
                chapter = ch
                isLoadingBody = false
                loadError = null
                listState.scrollToItem(0)
                fetchAnswerDetailIfNeeded(ch.itemId)
            }.onFailure { err ->
                if (err is CancellationException) throw err
                isLoadingBody = false
                loadError = (err as? CoreException)?.detail?.message?.ifBlank { err.message } ?: err.message ?: "回答加载失败"
            }
        }
    }

    val activeTargetCard = remember(activeAnswerDetail, chapter, rootDetail, card, activeEpisodeIndex, episodes.size) {
        val ansCard = activeAnswerDetail?.card
        if (ansCard != null) {
            ansCard
        } else {
            val itemId = chapter?.itemId.orEmpty().trim()
            val base = rootDetail?.card ?: card
            if (itemId.isNotEmpty() && !itemId.startsWith("guest:") && itemId != card.id) {
                base.copy(
                    id = itemId,
                    episode = activeEpisodeIndex + 1,
                    totalEpisodes = maxOf(episodes.size, base.totalEpisodes),
                )
            } else {
                base
            }
        }
    }

    val displayAuthorCard = activeAnswerDetail?.card ?: rootDetail?.card ?: card
    val activeContentKind = remember(activeTargetCard, rootDetail, card) {
        val k = activeTargetCard.extraText("contentKind")
            .ifEmpty { rootDetail?.card?.extraText("contentKind").orEmpty() }
            .ifEmpty { card.extraText("contentKind") }
        when {
            k.isNotEmpty() -> k
            activeTargetCard.id.startsWith("article:") -> "article"
            activeTargetCard.id.startsWith("pin:") -> "pin"
            else -> "answer"
        }
    }

    val displayTitle = rootDetail?.card?.title?.takeIf { it.isNotBlank() } ?: card.title
    val brandLabel = vm.modeInfo(card.source).label
    val questionMeta = remember(card, rootDetail, episodes, activeAnswerDetail, brandLabel) {
        ZhihuArticleFormatter.questionMetaText(card, rootDetail, episodes, activeAnswerDetail, brandLabel)
    }
    val parentQid = remember(card, rootDetail, activeAnswerDetail) {
        ZhihuArticleFormatter.parentQuestionId(card, rootDetail, activeAnswerDetail)
    }
    val questionDesc = remember(card, rootDetail, activeAnswerDetail) {
        ZhihuArticleFormatter.questionDescription(card, rootDetail, activeAnswerDetail)
    }
    val questionImages = remember(card, rootDetail, activeAnswerDetail, core) {
        ZhihuArticleFormatter.questionImageUrls(card, rootDetail, activeAnswerDetail, ::resolveImage)
    }
    val canCollapseDesc = remember(questionDesc, questionImages) {
        ZhihuArticleFormatter.shouldCollapseQuestionDescription(questionDesc, questionImages)
    }

    val authorName = remember(displayAuthorCard, chapter) {
        displayAuthorCard.author.trim().ifEmpty {
            val chTitle = chapter?.title.orEmpty()
            val sep = chTitle.indexOf(" · ")
            if (sep > 0) chTitle.substring(0, sep).trim() else ""
        }
    }
    val authorHeadline = remember(displayAuthorCard, authorName) {
        displayAuthorCard.extraText("authorHeadline").trim().takeIf { it != authorName }.orEmpty()
    }
    val authorAvatar = remember(displayAuthorCard.authorAvatarUrl, card.source, core) {
        displayAuthorCard.authorAvatarUrl.takeIf { it.isNotBlank() }?.let(::resolveImage).orEmpty()
    }
    val canOpenAuthor = displayAuthorCard.creatorAuthorId.isNotBlank() ||
        displayAuthorCard.extraText("authorToken").isNotBlank()

    val subMeta = remember(social.likeCount, activeContentKind, displayAuthorCard) {
        ZhihuArticleFormatter.subMetaText(
            upvoteCount = social.likeCount,
            contentKind = activeContentKind,
            pubTime = displayAuthorCard.extraText("pubTime"),
        )
    }

    val (blocks, galleryUrls) = remember(chapter, activeAnswerDetail, rootDetail, card, core) {
        ZhihuArticleFormatter.buildBlocks(
            chapter = chapter,
            detail = activeAnswerDetail ?: rootDetail,
            fallbackExcerpt = card.extraText("excerpt"),
            resolveImageUrl = ::resolveImage,
        )
    }
    val totalAnswers = maxOf(episodes.size, chapter?.total ?: 0)
    val noticeText = chapter?.notice?.trim().orEmpty()
    val showNotice = noticeText.isNotEmpty() || chapter?.locked == true

    val scrolled by remember {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 24 }
    }

    fun goBack() {
        vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN))
    }

    fun openParentQuestion() {
        val qid = parentQid ?: return
        val base = rootDetail?.card ?: card
        val qCard = MediaCard(
            source = base.source,
            id = qid,
            title = displayTitle,
            totalEpisodes = base.totalEpisodes,
            extra = JsonObject(
                mapOf(
                    "contentKind" to JsonPrimitive("question"),
                    "workId" to JsonPrimitive(qid),
                ),
            ),
        )
        vm.openDetail(qCard)
    }

    fun onQuestionMetaClick() {
        if (episodes.size > 1) {
            haptics.tap()
            answerPickerOpen = true
        } else if (parentQid != null) {
            haptics.tap()
            openParentQuestion()
        }
    }

    fun showInteractError(err: Throwable) {
        val msg = (err as? CoreException)?.detail?.message?.ifBlank { err.message }
            ?: err.message?.ifBlank { null }
            ?: "操作失败"
        vm.showToast(msg, ToastLevel.ERROR)
    }

    fun toggleUpvote() {
        if (pendingLike || core == null) return
        val target = activeTargetCard
        val prev = social
        val wanted = !prev.liked
        pendingLike = true
        haptics.tap()
        social = prev.copy(
            liked = wanted,
            downvoted = if (wanted) false else prev.downvoted,
            likeCount = (prev.likeCount + if (wanted) 1L else -1L).coerceAtLeast(0L),
        )
        scope.launch {
            runCatching {
                core.interact(InteractRequest(target.source, target.id, InteractAction.LIKE, wanted, target.creatorAuthorId))
            }.onSuccess { res ->
                social = social.copy(
                    liked = res.liked,
                    likeCount = if (res.likeCount > 0L) res.likeCount else social.likeCount,
                )
            }.onFailure { err ->
                if (err is CancellationException) throw err
                social = prev
                showInteractError(err)
            }
            pendingLike = false
        }
    }

    fun toggleDownvote() {
        haptics.tap()
        if (social.liked) {
            social = social.copy(downvoted = true)
            toggleUpvote()
        } else {
            social = social.copy(downvoted = !social.downvoted)
        }
    }

    fun toggleCollect() {
        if (pendingCollect || core == null) return
        val target = activeTargetCard
        val prev = social
        val wanted = !prev.collected
        pendingCollect = true
        haptics.tap()
        social = prev.copy(
            collected = wanted,
            collectCount = (prev.collectCount + if (wanted) 1L else -1L).coerceAtLeast(0L),
        )
        scope.launch {
            runCatching {
                core.interact(InteractRequest(target.source, target.id, InteractAction.COLLECT, wanted, target.creatorAuthorId))
            }.onSuccess { res ->
                social = social.copy(
                    collected = res.collected,
                    collectCount = if (res.favoriteCount > 0L) res.favoriteCount else social.collectCount,
                )
                vm.showToast(if (res.collected) "已收藏" else "已取消收藏")
            }.onFailure { err ->
                if (err is CancellationException) throw err
                social = prev
                showInteractError(err)
            }
            pendingCollect = false
        }
    }

    fun toggleFollow() {
        if (pendingFollow || core == null) return
        val authorId = displayAuthorCard.creatorAuthorId.ifBlank { displayAuthorCard.extraText("authorToken") }
        if (authorId.isBlank()) return
        val prev = social
        val wanted = !prev.followed
        pendingFollow = true
        haptics.tap()
        social = prev.copy(followed = wanted)
        scope.launch {
            runCatching {
                core.interact(InteractRequest(displayAuthorCard.source, displayAuthorCard.id, InteractAction.FOLLOW, wanted, authorId))
            }.onSuccess { res ->
                social = social.copy(followed = res.followed)
                vm.showToast(if (res.followed) "已关注 $authorName" else "已取消关注")
            }.onFailure { err ->
                if (err is CancellationException) throw err
                social = prev
                showInteractError(err)
            }
            pendingFollow = false
        }
    }

    BackHandler(enabled = !blocked) {
        when {
            galleryState != null -> galleryState = null
            commentsOpen -> commentsOpen = false
            answerPickerOpen -> answerPickerOpen = false
            else -> goBack()
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(tokens.surface)
            .testTag(ZHIHU_DETAIL_SCREEN_TAG),
    ) {
        Column(Modifier.fillMaxSize()) {
            // 1. Clean Top Bar
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(tokens.surface)
                    .statusBarsPadding(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(52.dp)
                        .padding(horizontal = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PhoneIconButton(
                        icon = PhoneIcons.ArrowLeft,
                        contentDescription = "返回",
                        onClick = ::goBack,
                        containerColor = Color.Transparent,
                        borderColor = Color.Transparent,
                    )
                    PhoneText(
                        text = displayTitle,
                        modifier = Modifier
                            .weight(1f)
                            .alpha(if (scrolled) 1f else 0f),
                        style = PhoneTypography.label.copy(fontSize = 15.sp, fontWeight = FontWeight.SemiBold),
                        color = tokens.textPrimary,
                        maxLines = 1,
                    )
                    PhoneIconButton(
                        icon = PhoneIcons.Search,
                        contentDescription = "搜索",
                        onClick = { vm.openSearchTab() },
                        containerColor = Color.Transparent,
                        borderColor = Color.Transparent,
                    )
                    PhoneIconButton(
                        icon = PhoneIcons.Share,
                        contentDescription = "分享",
                        onClick = {
                            val url = ZhihuArticleFormatter.shareUrl(activeTargetCard)
                                ?: ZhihuArticleFormatter.shareUrl(card)
                            val payload = if (url != null) "$displayTitle\n$url" else displayTitle
                            sharePlainText(context, payload)
                        },
                        containerColor = Color.Transparent,
                        borderColor = Color.Transparent,
                    )
                }
                if (scrolled) PhoneHairlineDivider()
            }

            // 2. Vertical Scrollable Q&A / Article Body
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.TopCenter,
            ) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier
                        .fillMaxSize()
                        .widthIn(max = 720.dp)
                        .testTag(ZHIHU_DETAIL_BODY_TAG),
                    contentPadding = PaddingValues(bottom = 28.dp),
                ) {
                    // Header: Question Title + Answer Count Meta + Collapsible Question Description
                    item(key = "zhihu-header") {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.Top,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                PhoneText(
                                    text = displayTitle,
                                    modifier = Modifier.weight(1f),
                                    style = PhoneTypography.sheetTitle.copy(
                                        fontSize = 20.5.sp,
                                        lineHeight = 28.5.sp,
                                        fontWeight = FontWeight.Bold,
                                    ),
                                    color = tokens.textPrimary,
                                )
                                if (episodes.size > 1) {
                                    Box(
                                        modifier = Modifier
                                            .padding(top = 2.dp)
                                            .size(32.dp)
                                            .clip(CircleShape)
                                            .background(tokens.surface)
                                            .border(1.dp, tokens.hairlineStrong, CircleShape)
                                            .semantics { contentDescription = "切换回答" }
                                            .clickable(role = Role.Button) {
                                                haptics.tap()
                                                answerPickerOpen = true
                                            },
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        PhoneIcon(
                                            icon = PhoneIcons.ChevronDown,
                                            contentDescription = null,
                                            modifier = Modifier.size(14.dp),
                                            tint = tokens.textPrimary,
                                        )
                                    }
                                }
                            }

                            val metaClickable = episodes.size > 1 || parentQid != null
                            PhoneText(
                                text = questionMeta,
                                modifier = Modifier
                                    .testTag(ZHIHU_DETAIL_META_TAG)
                                    .then(
                                        if (metaClickable) {
                                            Modifier.clickable(role = Role.Button, onClick = ::onQuestionMetaClick)
                                        } else {
                                            Modifier
                                        },
                                    )
                                    .padding(vertical = 2.dp),
                                style = PhoneTypography.caption.copy(fontSize = 13.sp),
                                color = if (metaClickable) ZhihuBlue else mutedInk,
                                maxLines = 1,
                            )

                            if (questionDesc.isNotEmpty() || questionImages.isNotEmpty()) {
                                val expanded = isQuestionDescExpanded || !canCollapseDesc
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(chipFill)
                                        .padding(horizontal = 12.dp, vertical = 10.dp)
                                        .testTag(ZHIHU_DETAIL_QDESC_TAG),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    if (questionDesc.isNotEmpty()) {
                                        PhoneText(
                                            text = questionDesc,
                                            style = PhoneTypography.body.copy(fontSize = 14.sp, lineHeight = 21.sp),
                                            color = tokens.textSecondary,
                                            maxLines = if (expanded) Int.MAX_VALUE else 3,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (expanded && questionImages.isNotEmpty()) {
                                        questionImages.forEachIndexed { idx, imgUrl ->
                                            ZhihuInlineImage(
                                                url = imgUrl,
                                                heightToWidthRatio = 0.56,
                                                contentDescription = "问题描述图片 ${idx + 1}/${questionImages.size}",
                                                onClick = { galleryState = questionImages to idx },
                                            )
                                        }
                                    }
                                    if (canCollapseDesc) {
                                        Row(
                                            modifier = Modifier
                                                .testTag(ZHIHU_DETAIL_QDESC_TOGGLE_TAG)
                                                .clickable(role = Role.Button) {
                                                    haptics.tap()
                                                    isQuestionDescExpanded = !isQuestionDescExpanded
                                                }
                                                .padding(vertical = 2.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                                        ) {
                                            PhoneText(
                                                text = if (isQuestionDescExpanded) "收起" else "展开问题描述",
                                                style = PhoneTypography.caption.copy(
                                                    fontSize = 13.sp,
                                                    fontWeight = FontWeight.Medium,
                                                ),
                                                color = ZhihuBlue,
                                            )
                                            PhoneIcon(
                                                icon = if (isQuestionDescExpanded) PhoneIcons.ChevronUp else PhoneIcons.ChevronDown,
                                                contentDescription = null,
                                                modifier = Modifier.size(13.dp),
                                                tint = ZhihuBlue,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                        PhoneHairlineDivider()
                    }

                    // Author Header
                    if (authorName.isNotEmpty()) {
                        item(key = "zhihu-author") {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(start = 16.dp, end = 16.dp, top = 14.dp, bottom = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .weight(1f)
                                        .then(
                                            if (canOpenAuthor) {
                                                Modifier.clickable(role = Role.Button) { vm.openCreator(displayAuthorCard) }
                                            } else {
                                                Modifier
                                            },
                                        ),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    AvatarBadgeView(name = authorName, url = authorAvatar, size = 38.dp)
                                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                        PhoneText(
                                            text = authorName,
                                            style = PhoneTypography.label.copy(fontSize = 15.sp, fontWeight = FontWeight.SemiBold),
                                            color = tokens.textPrimary,
                                            maxLines = 1,
                                        )
                                        if (authorHeadline.isNotEmpty()) {
                                            PhoneText(
                                                text = authorHeadline,
                                                style = PhoneTypography.meta.copy(fontSize = 12.5.sp),
                                                color = mutedInk,
                                                maxLines = 1,
                                            )
                                        }
                                    }
                                }
                                if (canOpenAuthor || social.followed) {
                                    val followBg = if (social.followed) tokens.surfaceElevated else zhihuFollowFill(dark)
                                    val followFg = if (social.followed) tokens.textSecondary else ZhihuBlue
                                    Box(
                                        modifier = Modifier
                                            .height(30.dp)
                                            .clip(CircleShape)
                                            .background(followBg)
                                            .clickable(role = Role.Button, onClick = ::toggleFollow)
                                            .padding(horizontal = 14.dp),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        PhoneText(
                                            text = if (social.followed) "已关注" else "+ 关注",
                                            style = PhoneTypography.caption.copy(
                                                fontSize = 13.sp,
                                                fontWeight = FontWeight.SemiBold,
                                            ),
                                            color = followFg,
                                            maxLines = 1,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    // Sub-meta ("288 人赞同了该回答")
                    if (subMeta.isNotEmpty()) {
                        item(key = "zhihu-submeta") {
                            PhoneText(
                                text = subMeta,
                                modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 2.dp, bottom = 10.dp),
                                style = PhoneTypography.caption.copy(fontSize = 13.sp),
                                color = mutedInk,
                                maxLines = 1,
                            )
                        }
                    }

                    // Guest / Login Notice Banner
                    if (showNotice) {
                        item(key = "zhihu-notice") {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 6.dp)
                                    .clip(RoundedCornerShape(10.dp))
                                    .background(chipFill)
                                    .padding(horizontal = 14.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                PhoneText(
                                    text = noticeText.ifEmpty { "需要登录后查看完整内容" },
                                    modifier = Modifier.weight(1f),
                                    style = PhoneTypography.caption.copy(fontSize = 13.5.sp),
                                    color = tokens.textSecondary,
                                )
                                Box(
                                    modifier = Modifier
                                        .clip(CircleShape)
                                        .background(ZhihuBlue)
                                        .clickable(role = Role.Button) { vm.startLogin(card.source) }
                                        .padding(horizontal = 14.dp, vertical = 6.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    PhoneText(
                                        text = "去登录",
                                        style = PhoneTypography.caption.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                                        color = Color.White,
                                        maxLines = 1,
                                    )
                                }
                            }
                        }
                    }

                    // Rich Body Blocks (Paragraphs + Inline Images)
                    itemsIndexed(
                        blocks,
                        key = { i, blk ->
                            when (blk) {
                                is ZhihuArticleBlock.Paragraph -> "p:$i:${blk.text.hashCode()}"
                                is ZhihuArticleBlock.Image -> "img:$i:${blk.url}"
                            }
                        },
                    ) { _, block ->
                        when (block) {
                            is ZhihuArticleBlock.Paragraph -> {
                                SelectionContainer {
                                    PhoneText(
                                        text = block.text,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 16.dp, vertical = 7.dp),
                                        style = if (block.isTimestamp) {
                                            PhoneTypography.caption.copy(fontSize = 13.sp, lineHeight = 19.sp)
                                        } else {
                                            PhoneTypography.body.copy(fontSize = 16.5.sp, lineHeight = 28.sp)
                                        },
                                        color = if (block.isTimestamp) mutedInk else tokens.textPrimary,
                                    )
                                }
                            }
                            is ZhihuArticleBlock.Image -> {
                                Box(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
                                    ZhihuInlineImage(
                                        url = block.url,
                                        heightToWidthRatio = block.heightToWidthRatio,
                                        contentDescription = "正文图片 ${block.galleryIndex + 1}/${galleryUrls.size}",
                                        onClick = {
                                            if (galleryUrls.isNotEmpty()) {
                                                galleryState = galleryUrls to block.galleryIndex
                                            }
                                        },
                                    )
                                }
                            }
                        }
                    }

                    // Loading or Error Retry
                    if (isLoadingBody) {
                        item(key = "zhihu-loading") {
                            PhoneText(
                                text = "正在加载正文…",
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 20.dp),
                                style = PhoneTypography.caption,
                                color = mutedInk,
                                textAlign = TextAlign.Center,
                            )
                        }
                    } else if (loadError != null && blocks.isEmpty()) {
                        item(key = "zhihu-error") {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 20.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                PhoneText(
                                    text = "正文加载失败（$loadError），点击重试",
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(10.dp))
                                        .clickable(role = Role.Button) { reloadNonce++ }
                                        .padding(horizontal = 14.dp, vertical = 10.dp),
                                    style = PhoneTypography.label,
                                    color = ZhihuBlue,
                                    textAlign = TextAlign.Center,
                                )
                            }
                        }
                    }

                    // Multi-answer Bottom Pager
                    if (totalAnswers > 1 && episodes.size > 1) {
                        item(key = "zhihu-answer-pager") {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 16.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                ZhihuPagerPill(
                                    label = "‹ 上一回答",
                                    enabled = activeEpisodeIndex > 0,
                                    fill = chipFill,
                                    onClick = {
                                        haptics.tap()
                                        selectEpisode(activeEpisodeIndex - 1)
                                    },
                                )
                                PhoneText(
                                    text = "第 ${activeEpisodeIndex + 1} / $totalAnswers 个回答",
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(8.dp))
                                        .clickable(role = Role.Button) {
                                            haptics.tap()
                                            answerPickerOpen = true
                                        }
                                        .padding(horizontal = 8.dp, vertical = 4.dp),
                                    style = PhoneTypography.tabularMeta(size = 13.sp, weight = FontWeight.Medium),
                                    color = mutedInk,
                                )
                                ZhihuPagerPill(
                                    label = "下一回答 ›",
                                    enabled = activeEpisodeIndex + 1 < episodes.size,
                                    fill = chipFill,
                                    onClick = {
                                        haptics.tap()
                                        selectEpisode(activeEpisodeIndex + 1)
                                    },
                                )
                            }
                        }
                    }
                }
            }

            // 3. Fixed Bottom Action Bar
            PhoneHairlineDivider()
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(tokens.surface)
                    .navigationBarsPadding()
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (authorName.isNotEmpty()) {
                    Row(
                        modifier = Modifier
                            .height(34.dp)
                            .clip(CircleShape)
                            .background(chipFill)
                            .padding(start = 5.dp, end = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        Row(
                            modifier = Modifier.then(
                                if (canOpenAuthor) {
                                    Modifier.clickable(role = Role.Button) { vm.openCreator(displayAuthorCard) }
                                } else {
                                    Modifier
                                },
                            ),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                        ) {
                            AvatarBadgeView(name = authorName, url = authorAvatar, size = 24.dp)
                            PhoneText(
                                text = authorName,
                                modifier = Modifier.widthIn(max = 64.dp),
                                style = PhoneTypography.caption.copy(fontSize = 12.5.sp, fontWeight = FontWeight.Medium),
                                color = tokens.textPrimary,
                                maxLines = 1,
                            )
                        }
                        if (canOpenAuthor || social.followed) {
                            PhoneText(
                                text = if (social.followed) "已关注" else "+关注",
                                modifier = Modifier
                                    .clickable(role = Role.Button, onClick = ::toggleFollow)
                                    .padding(horizontal = 6.dp, vertical = 4.dp),
                                style = PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
                                color = if (social.followed) tokens.textTertiary else ZhihuBlue,
                                maxLines = 1,
                            )
                        }
                    }
                }

                Spacer(Modifier.weight(1f))

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    ZhihuBottomAction(
                        icon = if (social.liked) PhoneIcons.ArrowUpTriangleFilled else PhoneIcons.ArrowUpTriangle,
                        tint = if (social.liked) ZhihuBlue else tokens.textPrimary,
                        countText = ZhihuFeedCardModel.formatCount(social.likeCount),
                        description = if (social.liked) "取消赞同" else "赞同",
                        onClick = ::toggleUpvote,
                    )
                    ZhihuBottomAction(
                        icon = if (social.downvoted) PhoneIcons.ArrowDownTriangleFilled else PhoneIcons.ArrowDownTriangle,
                        tint = if (social.downvoted) ZhihuBlue else tokens.textPrimary,
                        countText = "",
                        description = if (social.downvoted) "取消反对" else "反对",
                        onClick = ::toggleDownvote,
                    )
                    ZhihuBottomAction(
                        icon = if (social.collected) PhoneIcons.StarFilled else PhoneIcons.Star,
                        tint = if (social.collected) CollectAmber else tokens.textPrimary,
                        countText = ZhihuFeedCardModel.formatCount(social.collectCount),
                        description = if (social.collected) "取消收藏" else "收藏",
                        onClick = ::toggleCollect,
                    )
                    ZhihuBottomAction(
                        icon = PhoneIcons.Comment,
                        tint = tokens.textPrimary,
                        countText = ZhihuFeedCardModel.formatCount(social.commentCount),
                        description = "评论",
                        onClick = {
                            haptics.tap()
                            commentsOpen = true
                        },
                    )
                }
            }
        }

        // Answer Picker Bottom Sheet
        if (answerPickerOpen && episodes.size > 1) {
            PhoneBottomSheet(onDismiss = { answerPickerOpen = false }) {
                val sheet = this
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .navigationBarsPadding()
                        .padding(bottom = 14.dp),
                ) {
                    PhoneText(
                        text = "切换回答（共 ${episodes.size} 条已加载）",
                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 10.dp),
                        style = PhoneTypography.sheetTitle.copy(fontSize = 17.sp),
                        color = tokens.textPrimary,
                    )
                    PhoneHairlineDivider()
                    LazyColumn(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(max = 420.dp),
                    ) {
                        itemsIndexed(episodes, key = { i, ep -> "${ep.id}:$i" }) { idx, ep ->
                            val selected = idx == activeEpisodeIndex
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable(role = Role.Button) {
                                        haptics.tap()
                                        sheet.dismiss { selectEpisode(idx) }
                                    }
                                    .padding(horizontal = 20.dp, vertical = 14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                PhoneText(
                                    text = "${idx + 1}",
                                    modifier = Modifier.widthIn(min = 22.dp),
                                    style = PhoneTypography.tabularMeta(size = 13.sp, weight = FontWeight.SemiBold),
                                    color = if (selected) ZhihuBlue else mutedInk,
                                    textAlign = TextAlign.Center,
                                )
                                PhoneText(
                                    text = ep.title.ifBlank { "回答 ${idx + 1}" },
                                    modifier = Modifier.weight(1f),
                                    style = PhoneTypography.body.copy(
                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                    ),
                                    color = if (selected) ZhihuBlue else tokens.textPrimary,
                                    maxLines = 2,
                                )
                                if (selected) {
                                    PhoneIcon(
                                        icon = PhoneIcons.Check,
                                        contentDescription = "当前回答",
                                        modifier = Modifier.size(16.dp),
                                        tint = ZhihuBlue,
                                    )
                                }
                            }
                            if (idx < episodes.lastIndex) {
                                PhoneHairlineDivider(Modifier.padding(start = 54.dp))
                            }
                        }
                    }
                }
            }
        }

        // Comments Drawer Sheet
        if (commentsOpen) {
            if (core == null) {
                LaunchedEffect(Unit) {
                    vm.showToast("评论暂不可用", ToastLevel.WARN)
                    commentsOpen = false
                }
            } else {
                val target = remember(activeTargetCard.source, activeTargetCard.id, social.commentCount) {
                    CommentTarget(
                        mode = activeTargetCard.source,
                        itemId = activeTargetCard.id,
                        seedCount = social.commentCount,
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
                PhoneCommentsSheet(
                    controller = controller,
                    core = core,
                    onVerify = vm::startVerification,
                    onDismiss = { commentsOpen = false },
                )
            }
        }

        // Fullscreen Zoomable Image Gallery
        galleryState?.let { (urls, startIdx) ->
            PhoneImageGallery(
                images = urls,
                initialIndex = startIdx,
                core = core,
                onDismiss = { galleryState = null },
            )
        }
    }
}

@Composable
private fun ZhihuInlineImage(
    url: String,
    heightToWidthRatio: Double,
    contentDescription: String,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val loader = LocalImageLoader.current
    val widthToHeight = if (heightToWidthRatio > 0.0) {
        (1.0 / heightToWidthRatio).toFloat().coerceIn(0.45f, 2.4f)
    } else {
        16f / 10f
    }
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .aspectRatio(widthToHeight)
            .clip(RoundedCornerShape(8.dp))
            .background(tokens.surfaceElevated)
            .semantics { this.contentDescription = contentDescription }
            .clickable(role = Role.Image, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        if (loader != null) {
            AsyncImage(
                model = url,
                imageLoader = loader,
                contentDescription = contentDescription,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        }
    }
}

@Composable
private fun ZhihuPagerPill(
    label: String,
    enabled: Boolean,
    fill: Color,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(fill)
            .alpha(if (enabled) 1f else 0.4f)
            .then(if (enabled) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
            .padding(horizontal = 14.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        PhoneText(
            text = label,
            style = PhoneTypography.caption.copy(fontSize = 13.sp, fontWeight = FontWeight.Medium),
            color = tokens.textPrimary,
            maxLines = 1,
        )
    }
}

@Composable
private fun ZhihuBottomAction(
    icon: ImageVector,
    tint: Color,
    countText: String,
    description: String,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(8.dp))
            .semantics { contentDescription = description }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 4.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        PhoneIcon(icon = icon, contentDescription = null, modifier = Modifier.size(18.dp), tint = tint)
        if (countText.isNotEmpty()) {
            PhoneText(
                text = countText,
                style = PhoneTypography.tabularMeta(size = 12.5.sp, weight = FontWeight.Medium),
                color = if (tint != tokens.textPrimary) tint else tokens.textSecondary,
                maxLines = 1,
            )
        }
    }
}
