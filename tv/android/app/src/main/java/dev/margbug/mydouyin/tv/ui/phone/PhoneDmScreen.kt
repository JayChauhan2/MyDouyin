package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.DmConversation
import dev.margbug.mydouyin.tv.core.DmKind
import dev.margbug.mydouyin.tv.core.DmMessage
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.DmThreadUi
import dev.margbug.mydouyin.tv.ui.DmUi
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** How a 私信 time reads: the hour today, the day this year, else the date (#703). */
internal fun dmTimeLabel(atMs: Long, nowMs: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    if (atMs <= 0) return ""
    val at = Instant.ofEpochMilli(atMs).atZone(zone)
    val now = Instant.ofEpochMilli(nowMs).atZone(zone)
    val pattern = when {
        at.toLocalDate() == now.toLocalDate() -> "HH:mm"
        at.year == now.year -> "M月d日"
        else -> "yyyy年M月d日"
    }
    return at.format(DateTimeFormatter.ofPattern(pattern))
}

/** A thread shows the time again once five minutes pass between two messages. */
private const val DM_TIME_GAP_MS = 5 * 60 * 1000L

/** 抖音私信, read only (#703): the inbox, or the conversation opened from it. */
@Composable
internal fun PhoneDmScreen(vm: AppViewModel, ui: DmUi) {
    val tokens = MyDouyinColors.current
    val thread = ui.thread
    BackHandler { if (thread != null) vm.closeDmThread() else vm.closeDms() }
    val signedIn = vm.isSignedIn(Mode.DOUYIN)
    LaunchedEffect(signedIn) {
        if (signedIn && ui.inbox is Load.Failed) vm.refreshDms()
    }
    Column(
        Modifier
            .fillMaxSize()
            .background(tokens.canvas)
            .statusBarsPadding(),
    ) {
        Row(
            Modifier.fillMaxWidth().height(52.dp).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            PhoneIconButton(
                icon = PhoneIcons.ArrowLeft,
                contentDescription = "返回",
                onClick = { if (thread != null) vm.closeDmThread() else vm.closeDms() },
                size = 34.dp,
                iconSize = 16.dp,
            )
            Text(
                thread?.conversation?.name ?: "私信",
                style = MaterialTheme.typography.titleMedium.copy(fontSize = 17.sp, fontWeight = FontWeight.SemiBold),
                color = tokens.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            if (thread == null) DmInbox(vm, ui) else DmThreadView(vm, thread)
        }
        Text(
            "手机端只能查看私信，回复请到抖音 App 或电脑端",
            style = MaterialTheme.typography.labelSmall,
            color = tokens.textTertiary,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(vertical = 8.dp),
        )
    }
}

@Composable
private fun DmInbox(vm: AppViewModel, ui: DmUi) {
    PhoneFeedGestures(enabled = true, refreshing = ui.refreshing, onRefresh = vm::refreshDms, onSwipeTab = {}) {
        when (val inbox = ui.inbox) {
            Load.Loading -> StatusMessage("正在读取私信…")
            is Load.Failed -> Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                ErrorPane(vm, inbox.error) { vm.refreshDms() }
            }
            is Load.Ready -> if (inbox.value.isEmpty()) {
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                    StatusMessage("还没有私信", actionLabel = "刷新", onAction = vm::refreshDms)
                }
            } else {
                val now = System.currentTimeMillis()
                LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(vertical = 4.dp)) {
                    items(inbox.value, key = { it.id }) { c ->
                        DmConversationRow(c, now) { vm.openDmThread(c) }
                    }
                }
            }
        }
    }
}

@Composable
private fun DmConversationRow(c: DmConversation, nowMs: Long, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    Row(
        Modifier
            .fillMaxWidth()
            .semantics { contentDescription = if (c.unread > 0) "${c.name}，${c.unread} 条未读" else c.name }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Cover(c.avatar, Modifier.size(48.dp).clip(CircleShape))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    c.name,
                    style = MaterialTheme.typography.bodyLarge.copy(fontSize = 15.sp, fontWeight = FontWeight.SemiBold),
                    color = tokens.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Text(dmTimeLabel(c.lastAt, nowMs), style = MaterialTheme.typography.labelSmall, color = tokens.textTertiary)
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    c.lastText,
                    style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp),
                    color = tokens.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (c.unread > 0) {
                    Text(
                        if (c.unread > 99) "99+" else "${c.unread}",
                        style = MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Bold),
                        color = Color.White,
                        modifier = Modifier
                            .background(accent, RoundedCornerShape(50))
                            .padding(horizontal = 6.dp, vertical = 1.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun DmThreadView(vm: AppViewModel, t: DmThreadUi) {
    PhoneFeedGestures(enabled = true, refreshing = t.refreshing, onRefresh = vm::refreshDmThread, onSwipeTab = {}) {
        when (val load = t.load) {
            Load.Loading -> StatusMessage("正在读取消息…")
            is Load.Failed -> Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                ErrorPane(vm, load.error) { vm.refreshDmThread() }
            }
            is Load.Ready -> {
                val messages = load.value.messages
                if (messages.isEmpty()) {
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                        StatusMessage("收件箱里没有这段对话的消息")
                    }
                    return@PhoneFeedGestures
                }
                val list = rememberLazyListState(initialFirstVisibleItemIndex = messages.lastIndex)
                LaunchedEffect(messages.size) { list.scrollToItem(messages.lastIndex) }
                val shareCards = remember(messages) {
                    val seen = HashSet<String>()
                    messages.mapNotNull { msg -> msg.share?.takeIf { it.id.isNotBlank() && seen.add(it.id) } }
                }
                val now = System.currentTimeMillis()
                LazyColumn(
                    Modifier.fillMaxSize(),
                    state = list,
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    itemsIndexed(messages) { i, m ->
                        val prev = messages.getOrNull(i - 1)
                        if (prev == null || m.at - prev.at >= DM_TIME_GAP_MS) {
                            Text(
                                dmTimeLabel(m.at, now),
                                style = MaterialTheme.typography.labelSmall,
                                color = MyDouyinColors.current.textTertiary,
                                textAlign = TextAlign.Center,
                                modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                            )
                        }
                        DmBubble(m) {
                            m.share?.let { card -> vm.openDmVideo(card, shareCards.ifEmpty { listOf(card) }) }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun DmBubble(m: DmMessage, onOpenShare: () -> Unit) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    if (m.kind == DmKind.TIP) {
        Text(
            m.text,
            style = MaterialTheme.typography.labelSmall,
            color = tokens.textTertiary,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp),
        )
        return
    }
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = if (m.mine) Arrangement.End else Arrangement.Start,
        verticalAlignment = Alignment.Top,
    ) {
        if (!m.mine && m.senderAvatar.isNotEmpty()) {
            Cover(m.senderAvatar, Modifier.size(32.dp).clip(CircleShape))
            Spacer(Modifier.size(8.dp))
        }
        Column(horizontalAlignment = if (m.mine) Alignment.End else Alignment.Start) {
            if (!m.mine && m.sender.isNotEmpty()) {
                Text(m.sender, style = MaterialTheme.typography.labelSmall, color = tokens.textTertiary)
                Spacer(Modifier.height(2.dp))
            }
            val share = m.share
            when {
                m.kind == DmKind.STICKER && m.image.isNotEmpty() ->
                    Cover(m.image, Modifier.size(96.dp).clip(RoundedCornerShape(12.dp)))
                m.kind == DmKind.SHARE && share != null -> Row(
                    Modifier
                        .widthIn(max = 260.dp)
                        .clip(RoundedCornerShape(14.dp))
                        .background(tokens.surfaceElevated)
                        .clickable(role = Role.Button, onClick = onOpenShare)
                        .padding(8.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Cover(share.cover, Modifier.size(width = 60.dp, height = 80.dp).clip(RoundedCornerShape(8.dp)))
                    Column(Modifier.weight(1f, fill = false)) {
                        Text(
                            share.title.ifEmpty { "抖音作品" },
                            style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp),
                            color = tokens.textPrimary,
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text("点按播放", style = MaterialTheme.typography.labelSmall, color = accent)
                    }
                }
                else -> Text(
                    m.text,
                    style = MaterialTheme.typography.bodyMedium.copy(fontSize = 14.sp),
                    color = if (m.mine) Color.White else tokens.textPrimary,
                    modifier = Modifier
                        .widthIn(max = 280.dp)
                        .background(if (m.mine) accent else tokens.surfaceElevated, RoundedCornerShape(14.dp))
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                )
            }
        }
    }
}
