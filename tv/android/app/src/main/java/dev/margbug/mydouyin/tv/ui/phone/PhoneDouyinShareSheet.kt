package dev.margbug.mydouyin.tv.ui.phone

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.DouyinShareFriend
import dev.margbug.mydouyin.tv.core.DouyinShareRequest
import dev.margbug.mydouyin.tv.core.DouyinShareResult
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.overVideoSheetColor
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/** Reveal the friend search filter once there are more than this many Douyin share targets (iOS #1340). */
internal const val DOUYIN_SHARE_SEARCH_THRESHOLD = 4

internal const val DOUYIN_SHARE_SHEET_TAG = "douyin_share_sheet"
internal const val DOUYIN_SHARE_SEARCH_TAG = "douyin_share_search"
internal const val DOUYIN_SHARE_NOTE_TAG = "douyin_share_note"
internal const val DOUYIN_SHARE_SIGN_IN_TAG = "douyin_share_sign_in"
internal const val DOUYIN_SHARE_COPY_LINK_TAG = "douyin_share_copy_link"
internal const val DOUYIN_SHARE_SYSTEM_TAG = "douyin_share_system"
internal const val DOUYIN_SHARE_STATUS_TAG = "douyin_share_status"

internal fun douyinShareFriendTag(friend: DouyinShareFriend): String = "douyin_share_friend_${friend.cacheKey}"

/** Per-friend delivery state in [PhoneDouyinShareSheet]. */
internal enum class DouyinFriendSendState {
    IDLE,
    SENDING,
    SENT,
    UNCONFIRMED,
    FAILED,
}

/** Resolves the shareable Douyin video/live/replay ID for a playing session (unwrapping a mix to its active video). */
internal fun douyinShareVideoId(session: PlaySession, card: MediaCard?): String {
    if (session.id.startsWith("mix:")) {
        val epId = session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }?.id?.trim()
            ?: session.episodes.getOrNull(session.currentEpisodeIndex)?.id?.trim()
        if (!epId.isNullOrEmpty()) return epId
    }
    return card?.id?.trim()?.ifEmpty { null } ?: session.id.trim()
}

/** Public Douyin web URL for a video, replay, or live room when the ID is valid (matches iOS #1340). */
internal fun douyinShareUrl(videoId: String): String? {
    val rawId = videoId.trim()
    if (rawId.isEmpty()) return null
    if (rawId.startsWith("live:")) {
        val rid = rawId.removePrefix("live:").trim()
        return if (rid.isEmpty()) null else "https://live.douyin.com/$rid"
    }
    if (rawId.startsWith("replay:")) {
        val rid = rawId.removePrefix("replay:").trim()
        return if (rid.isEmpty()) null else "https://www.douyin.com/vsdetail/$rid"
    }
    if (rawId.all { it in '0'..'9' }) {
        return "https://www.douyin.com/video/$rawId"
    }
    return null
}

/** Plain-text payload used for clipboard fallback and system share (`Intent.ACTION_SEND`). */
internal fun douyinSystemShareText(title: String, author: String, videoId: String): String {
    val cleanTitle = title.trim()
    val cleanAuthor = author.trim()
    val base = when {
        cleanTitle.isNotEmpty() && cleanAuthor.isNotEmpty() -> "$cleanTitle — @$cleanAuthor (抖音)"
        cleanTitle.isNotEmpty() -> "$cleanTitle (抖音)"
        cleanAuthor.isNotEmpty() -> "@$cleanAuthor (抖音)"
        else -> ""
    }
    val url = douyinShareUrl(videoId)
    return listOfNotNull(base.ifEmpty { null }, url).joinToString("\n")
}

/** Case-insensitive match against friend remark (`name`) or original `nickname`. */
internal fun matchesDouyinShareQuery(query: String, friend: DouyinShareFriend): Boolean {
    val trimmed = query.trim().lowercase()
    if (trimmed.isEmpty()) return true
    return friend.name.lowercase().contains(trimmed) || friend.nickname.lowercase().contains(trimmed)
}

internal fun isDouyinLoginRequiredError(error: Throwable): Boolean =
    error is CoreException && (error.detail.action == ErrorAction.LOGIN || error.detail.code == "need_login")

/**
 * In-app Douyin friend & group share bottom sheet (Android phone parity with iOS #1340):
 * recent Douyin friends and group chats at the top with search (>4 friends) + optional short
 * message ("附言"), plus a bottom utility row keeping「复制链接」and「系统分享」always active.
 * Compatible with Android 5.1 (API 22)+.
 */
@Composable
internal fun PhoneDouyinShareSheet(
    videoId: String,
    title: String,
    author: String,
    isSignedIn: Boolean,
    loadFriends: suspend () -> List<DouyinShareFriend>,
    sendShare: suspend (DouyinShareRequest) -> DouyinShareResult,
    onSystemShare: () -> Unit,
    onRequestSignIn: () -> Unit,
    onDismiss: () -> Unit,
    onFeedback: (String) -> Unit = {},
    onCopyLink: ((String) -> Unit)? = null,
) {
    val tokens = MyDouyinColors.current
    val context = LocalContext.current
    val focusManager = LocalFocusManager.current
    val haptics = LocalHapticFeedback.current
    val scope = rememberCoroutineScope()

    var signedIn by remember(isSignedIn) { mutableStateOf(isSignedIn) }
    var allFriends by remember { mutableStateOf<List<DouyinShareFriend>>(emptyList()) }
    var isLoadingFriends by remember(isSignedIn) { mutableStateOf(isSignedIn) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var loadAttempt by remember { mutableIntStateOf(0) }
    var searchQuery by remember { mutableStateOf("") }
    var noteText by remember { mutableStateOf("") }
    var statusMessage by remember { mutableStateOf<String?>(null) }
    val sendStates = remember { mutableStateMapOf<String, DouyinFriendSendState>() }

    fun publishFeedback(message: String) {
        statusMessage = message
        onFeedback(message)
    }

    LaunchedEffect(signedIn, loadAttempt) {
        if (!signedIn) {
            isLoadingFriends = false
            loadError = null
            return@LaunchedEffect
        }
        isLoadingFriends = true
        loadError = null
        try {
            allFriends = loadFriends()
            isLoadingFriends = false
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            isLoadingFriends = false
            if (isDouyinLoginRequiredError(e)) {
                signedIn = false
                allFriends = emptyList()
                loadError = null
            } else {
                loadError = "好友列表加载失败：${e.message.orEmpty().ifBlank { "请稍后重试" }}"
            }
        }
    }

    val visibleFriends = remember(allFriends, searchQuery) {
        allFriends.filter { matchesDouyinShareQuery(searchQuery, it) }
    }
    val showSearch = signedIn && !isLoadingFriends && allFriends.size > DOUYIN_SHARE_SEARCH_THRESHOLD
    val showNote = signedIn && !isLoadingFriends && allFriends.isNotEmpty()

    fun copyLink() {
        focusManager.clearFocus()
        val payload = douyinShareUrl(videoId) ?: douyinSystemShareText(title, author, videoId)
        if (onCopyLink != null) {
            onCopyLink(payload)
        } else {
            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
            cm?.setPrimaryClip(ClipData.newPlainText("抖音链接", payload))
        }
        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
        publishFeedback("已复制链接")
    }

    fun sendToFriend(friend: DouyinShareFriend) {
        val key = friend.cacheKey
        val current = sendStates[key] ?: DouyinFriendSendState.IDLE
        if (current != DouyinFriendSendState.IDLE && current != DouyinFriendSendState.FAILED) return
        focusManager.clearFocus()
        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
        val note = noteText.trim()
        sendStates[key] = DouyinFriendSendState.SENDING
        scope.launch {
            try {
                val result = sendShare(
                    DouyinShareRequest(
                        videoId = videoId,
                        targetId = friend.id,
                        name = friend.name,
                        avatar = friend.avatar,
                        group = friend.group,
                        note = note,
                    ),
                )
                if (result.unconfirmed) {
                    sendStates[key] = DouyinFriendSendState.UNCONFIRMED
                    val detail = result.message.ifBlank { "分享结果待确认，请到私信查看" }
                    publishFeedback("分享给 ${friend.name}：$detail")
                } else {
                    sendStates[key] = DouyinFriendSendState.SENT
                    if (note.isNotEmpty()) noteText = ""
                    if (result.noteError.isNotBlank()) {
                        publishFeedback("已分享给 ${friend.name}，但附言未发出")
                    } else {
                        publishFeedback("已分享给 ${friend.name}")
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                if (isDouyinLoginRequiredError(e)) {
                    sendStates.remove(key)
                    signedIn = false
                    allFriends = emptyList()
                    publishFeedback("请先登录抖音账号后再分享")
                } else {
                    sendStates[key] = DouyinFriendSendState.FAILED
                    val reason = e.message.orEmpty().ifBlank { "请稍后重试" }
                    publishFeedback("分享失败：$reason")
                }
            }
        }
    }

    PhoneBottomSheet(
        onDismiss = onDismiss,
        containerColor = overVideoSheetColor(),
    ) {
        val sheet = this
        Column(
            Modifier
                .fillMaxWidth()
                .testTag(DOUYIN_SHARE_SHEET_TAG)
                .navigationBarsPadding()
                .padding(bottom = 12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            // Header
            Row(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    PhoneText(
                        "分享给朋友",
                        style = PhoneTypography.sheetTitle.copy(fontSize = 16.sp),
                        maxLines = 1,
                    )
                    val cleanTitle = title.trim()
                    if (cleanTitle.isNotEmpty()) {
                        PhoneText(
                            cleanTitle,
                            style = PhoneTypography.meta,
                            color = tokens.textSecondary,
                            maxLines = 1,
                        )
                    }
                }
                PhoneIconButton(
                    icon = PhoneIcons.Close,
                    contentDescription = "关闭分享弹窗",
                    onClick = { sheet.dismiss() },
                    size = 30.dp,
                    iconSize = 14.dp,
                    containerColor = tokens.surfaceElevated,
                    borderColor = Color.Transparent,
                    tint = tokens.textSecondary,
                )
            }

            // Search filter (only when >4 friends)
            if (showSearch) {
                ShareInputPill(
                    value = searchQuery,
                    onValueChange = { searchQuery = it },
                    placeholder = "搜索好友或群聊",
                    leadingIcon = PhoneIcons.Search,
                    imeAction = ImeAction.Search,
                    onDone = { focusManager.clearFocus() },
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp)
                        .testTag(DOUYIN_SHARE_SEARCH_TAG),
                )
            }

            // Friends area (horizontal avatars, loading, sign-in prompt, or empty/error)
            Box(
                Modifier
                    .fillMaxWidth()
                    .heightIn(min = 104.dp),
                contentAlignment = Alignment.Center,
            ) {
                when {
                    !signedIn -> SignInPromptCard(
                        onSignIn = { sheet.dismiss(onRequestSignIn) },
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp)
                            .testTag(DOUYIN_SHARE_SIGN_IN_TAG),
                    )
                    isLoadingFriends -> Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        DouyinShareSpinner(color = tokens.textSecondary, size = 18.dp)
                        PhoneText("正在加载抖音好友…", style = PhoneTypography.caption, color = tokens.textSecondary)
                    }
                    loadError != null -> Column(
                        Modifier.padding(horizontal = 24.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        PhoneText(
                            loadError!!,
                            style = PhoneTypography.caption,
                            color = tokens.textSecondary,
                            textAlign = TextAlign.Center,
                            maxLines = 2,
                        )
                        PhoneText(
                            "重试",
                            Modifier
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button) { loadAttempt++ }
                                .padding(horizontal = 12.dp, vertical = 4.dp),
                            style = PhoneTypography.label.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                            color = ShortLikeRed,
                        )
                    }
                    visibleFriends.isEmpty() -> Column(
                        Modifier.padding(horizontal = 24.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        PhoneText(
                            if (allFriends.isEmpty()) "抖音分享列表里还没有好友" else "没有找到匹配的好友",
                            style = PhoneTypography.caption,
                            color = tokens.textSecondary,
                            textAlign = TextAlign.Center,
                        )
                        if (allFriends.isEmpty()) {
                            PhoneText(
                                "重试",
                                Modifier
                                    .clip(RoundedCornerShape(8.dp))
                                    .clickable(role = Role.Button) { loadAttempt++ }
                                    .padding(horizontal = 12.dp, vertical = 4.dp),
                                style = PhoneTypography.label.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                                color = ShortLikeRed,
                            )
                        }
                    }
                    else -> LazyRow(
                        Modifier.fillMaxWidth(),
                        contentPadding = PaddingValues(horizontal = 16.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        items(visibleFriends, key = { it.cacheKey }) { friend ->
                            val state = sendStates[friend.cacheKey] ?: DouyinFriendSendState.IDLE
                            DouyinShareFriendItemView(
                                friend = friend,
                                state = state,
                                onClick = { sendToFriend(friend) },
                            )
                        }
                    }
                }
            }

            // Optional short message ("附言") input
            if (showNote) {
                ShareInputPill(
                    value = noteText,
                    onValueChange = { noteText = it },
                    placeholder = "附言（可选）：点击上方好友头像即可直接分享",
                    leadingIcon = null,
                    imeAction = ImeAction.Done,
                    onDone = { focusManager.clearFocus() },
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp)
                        .testTag(DOUYIN_SHARE_NOTE_TAG),
                )
            }

            // Inline status feedback (mirrors toast so state is immediately clear inside the sheet)
            statusMessage?.let { msg ->
                PhoneText(
                    msg,
                    Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp)
                        .testTag(DOUYIN_SHARE_STATUS_TAG),
                    style = PhoneTypography.meta,
                    color = tokens.textSecondary,
                    maxLines = 2,
                )
            }

            Box(
                Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairline),
            )

            // Bottom utility row: always active even when signed out
            Row(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                horizontalArrangement = Arrangement.spacedBy(16.dp),
                verticalAlignment = Alignment.Top,
            ) {
                ShareUtilityButton(
                    icon = ShareLinkIcon,
                    label = "复制链接",
                    modifier = Modifier.testTag(DOUYIN_SHARE_COPY_LINK_TAG),
                    onClick = ::copyLink,
                )
                ShareUtilityButton(
                    icon = PhoneIcons.Share,
                    label = "系统分享",
                    modifier = Modifier.testTag(DOUYIN_SHARE_SYSTEM_TAG),
                    onClick = {
                        focusManager.clearFocus()
                        sheet.dismiss(onSystemShare)
                    },
                )
            }
        }
    }
}

@Composable
private fun SignInPromptCard(onSignIn: () -> Unit, modifier: Modifier = Modifier) {
    val tokens = MyDouyinColors.current
    Row(
        modifier
            .clip(RoundedCornerShape(14.dp))
            .background(tokens.surfaceElevated)
            .border(1.dp, tokens.hairline, RoundedCornerShape(14.dp))
            .padding(horizontal = 14.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        PhoneIcon(PhoneIcons.User, null, Modifier.size(22.dp), tint = ShortLikeRed)
        PhoneText(
            "登录抖音后可直接分享给好友和群聊",
            Modifier.weight(1f),
            style = PhoneTypography.body.copy(fontSize = 13.5.sp, fontWeight = FontWeight.Medium),
            color = tokens.textPrimary,
            maxLines = 2,
        )
        PhonePrimaryButton(
            label = "去登录",
            onClick = onSignIn,
            height = 32.dp,
            accent = ShortLikeRed,
        )
    }
}

@Composable
private fun DouyinShareFriendItemView(
    friend: DouyinShareFriend,
    state: DouyinFriendSendState,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val clickable = state == DouyinFriendSendState.IDLE || state == DouyinFriendSendState.FAILED
    val stateLabel = when (state) {
        DouyinFriendSendState.IDLE -> null
        DouyinFriendSendState.SENDING -> "发送中…"
        DouyinFriendSendState.SENT -> "已分享"
        DouyinFriendSendState.UNCONFIRMED -> "待确认"
        DouyinFriendSendState.FAILED -> "重试"
    }
    val stateColor = when (state) {
        DouyinFriendSendState.IDLE -> tokens.textSecondary
        DouyinFriendSendState.SENDING -> tokens.textSecondary
        DouyinFriendSendState.SENT -> tokens.positive
        DouyinFriendSendState.UNCONFIRMED -> tokens.warning
        DouyinFriendSendState.FAILED -> tokens.danger
    }
    val accessibility = buildString {
        append(if (friend.group) "群聊 " else "好友 ")
        append(friend.name)
        if (stateLabel != null) append("，$stateLabel")
    }

    Column(
        Modifier
            .width(74.dp)
            .clip(RoundedCornerShape(12.dp))
            .testTag(douyinShareFriendTag(friend))
            .semantics { contentDescription = accessibility }
            .clickable(enabled = clickable, role = Role.Button, onClick = onClick)
            .padding(vertical = 4.dp, horizontal = 2.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Box(Modifier.size(54.dp), contentAlignment = Alignment.Center) {
            AvatarBadgeView(
                name = friend.name.ifBlank { "抖" },
                url = friend.avatar,
                size = 52.dp,
            )
            if (state == DouyinFriendSendState.SENDING) {
                Box(
                    Modifier
                        .size(52.dp)
                        .clip(CircleShape)
                        .background(Color(0x6B000000)),
                    contentAlignment = Alignment.Center,
                ) {
                    DouyinShareSpinner(color = Color.White, size = 20.dp)
                }
            }
            when (state) {
                DouyinFriendSendState.SENT -> {
                    Box(
                        Modifier
                            .align(Alignment.BottomEnd)
                            .size(20.dp)
                            .clip(CircleShape)
                            .background(tokens.positive)
                            .border(1.5.dp, tokens.surfacePopover, CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(PhoneIcons.Check, null, Modifier.size(11.dp), tint = Color.White)
                    }
                }
                DouyinFriendSendState.UNCONFIRMED -> {
                    Box(
                        Modifier
                            .align(Alignment.BottomEnd)
                            .size(20.dp)
                            .clip(CircleShape)
                            .background(tokens.warning)
                            .border(1.5.dp, tokens.surfacePopover, CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(PhoneIcons.Timer, null, Modifier.size(11.dp), tint = Color.White)
                    }
                }
                DouyinFriendSendState.FAILED -> {
                    Box(
                        Modifier
                            .align(Alignment.BottomEnd)
                            .size(20.dp)
                            .clip(CircleShape)
                            .background(tokens.danger)
                            .border(1.5.dp, tokens.surfacePopover, CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(PhoneIcons.Refresh, null, Modifier.size(11.dp), tint = Color.White)
                    }
                }
                DouyinFriendSendState.IDLE -> {
                    if (friend.group) {
                        Box(
                            Modifier
                                .align(Alignment.BottomEnd)
                                .size(18.dp)
                                .clip(CircleShape)
                                .background(ShortLikeRed)
                                .border(1.dp, tokens.surfacePopover, CircleShape),
                            contentAlignment = Alignment.Center,
                        ) {
                            PhoneText(
                                "群",
                                style = PhoneTypography.meta.copy(fontSize = 9.5.sp, fontWeight = FontWeight.Bold),
                                color = Color.White,
                                maxLines = 1,
                            )
                        }
                    }
                }
                DouyinFriendSendState.SENDING -> Unit
            }
        }

        PhoneText(
            friend.name,
            style = PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = FontWeight.Medium),
            color = tokens.textPrimary,
            maxLines = 1,
            textAlign = TextAlign.Center,
            overflow = TextOverflow.Ellipsis,
        )

        if (stateLabel != null) {
            PhoneText(
                stateLabel,
                style = PhoneTypography.meta.copy(fontSize = 10.5.sp, fontWeight = FontWeight.Medium),
                color = stateColor,
                maxLines = 1,
                textAlign = TextAlign.Center,
            )
        } else {
            Spacer(Modifier.height(14.dp))
        }
    }
}

@Composable
private fun ShareInputPill(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    leadingIcon: ImageVector?,
    imeAction: ImeAction,
    onDone: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier
            .height(38.dp)
            .clip(RoundedCornerShape(10.dp))
            .background(tokens.surfaceElevated)
            .border(1.dp, tokens.hairline, RoundedCornerShape(10.dp))
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (leadingIcon != null) {
            PhoneIcon(leadingIcon, null, Modifier.size(15.dp), tint = tokens.textTertiary)
        }
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (value.isEmpty()) {
                PhoneText(
                    placeholder,
                    style = PhoneTypography.body.copy(fontSize = 13.5.sp),
                    color = tokens.textTertiary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = true,
                textStyle = TextStyle(color = tokens.textPrimary, fontSize = 13.5.sp),
                cursorBrush = SolidColor(ShortLikeRed),
                keyboardOptions = KeyboardOptions(imeAction = imeAction),
                keyboardActions = KeyboardActions(onSearch = { onDone() }, onDone = { onDone() }),
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { contentDescription = placeholder },
            )
        }
        if (value.isNotEmpty()) {
            Box(
                Modifier
                    .size(22.dp)
                    .clip(CircleShape)
                    .semantics { contentDescription = "清空" }
                    .clickable(role = Role.Button) { onValueChange("") },
                contentAlignment = Alignment.Center,
            ) {
                PhoneIcon(PhoneIcons.Close, null, Modifier.size(12.dp), tint = tokens.textTertiary)
            }
        }
    }
}

@Composable
private fun ShareUtilityButton(
    icon: ImageVector,
    label: String,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Column(
        modifier
            .width(64.dp)
            .clip(RoundedCornerShape(12.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Box(
            Modifier
                .size(50.dp)
                .clip(CircleShape)
                .background(tokens.well),
            contentAlignment = Alignment.Center,
        ) {
            PhoneIcon(icon, null, Modifier.size(21.dp), tint = tokens.textPrimary)
        }
        PhoneText(
            label,
            style = PhoneTypography.meta.copy(fontSize = 11.5.sp),
            color = tokens.textSecondary,
            maxLines = 1,
            textAlign = TextAlign.Center,
        )
    }
}

@Composable
private fun DouyinShareSpinner(color: Color, size: Dp) {
    val spin = rememberInfiniteTransition(label = "douyinShareSpinner")
    val angle by spin.animateFloat(
        initialValue = 0f,
        targetValue = 360f,
        animationSpec = infiniteRepeatable(tween(900, easing = LinearEasing)),
        label = "douyinShareSpinnerAngle",
    )
    Canvas(
        Modifier
            .size(size)
            .graphicsLayer { rotationZ = angle }
            .semantics { contentDescription = "加载中" },
    ) {
        drawArc(
            color = color,
            startAngle = -90f,
            sweepAngle = 270f,
            useCenter = false,
            style = Stroke(width = 2.2.dp.toPx(), cap = StrokeCap.Round),
        )
    }
}

private val ShareLinkIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "ShareLink",
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).path(
        fill = null,
        stroke = SolidColor(Color.Black),
        strokeLineWidth = 1.9f,
        strokeLineCap = StrokeCap.Round,
        strokeLineJoin = StrokeJoin.Round,
    ) {
        moveTo(10f, 13f)
        arcTo(5f, 5f, 0f, false, false, 17.54f, 13.54f)
        lineTo(20.54f, 10.54f)
        arcTo(5f, 5f, 0f, false, false, 13.47f, 3.47f)
        lineTo(11.75f, 5.18f)
        moveTo(14f, 11f)
        arcTo(5f, 5f, 0f, false, false, 6.46f, 10.46f)
        lineTo(3.46f, 13.46f)
        arcTo(5f, 5f, 0f, false, false, 10.53f, 20.53f)
        lineTo(12.24f, 18.82f)
    }.build()
}
