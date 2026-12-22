package dev.margbug.mydouyin.tv.core

import java.io.File
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Every JSON wire fixture generated from Go's internal/core structs
 * (internal/core/testdata/contract_fixtures.json) must decode cleanly into the shell's models.
 */
class ContractJsonTest {
    private val fixtures: JsonObject by lazy {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "internal/core/testdata/contract_fixtures.json") }
            .first { it.exists() }
        CoreJson.parseToJsonElement(file.readText()).jsonObject
    }

    private fun raw(key: String): String =
        (fixtures[key] ?: error("missing fixture $key")).toString()

    private fun <T> fixture(key: String, s: KSerializer<T>): T =
        CoreJson.decodeFromString(s, raw(key))

    @Test
    fun startCoreConfigAndResult() {
        val cfg = fixture("startCoreConfig", CoreStartConfig.serializer())
        assertEquals("android-tv-uuid", cfg.deviceId)
        assertTrue(cfg.enableRemoteWeb)
        val reencoded = CoreJson.parseToJsonElement(CoreJson.encodeToString(CoreStartConfig.serializer(), cfg)) as JsonObject
        assertEquals(fixtures["startCoreConfig"]!!.jsonObject.keys, reencoded.keys)

        val ready = CoreRuntime.parse(raw("startCoreResult"))
        assertTrue(ready is CoreStart.Ready)
        val endpoint: CoreEndpoint = (ready as CoreStart.Ready).endpoint
        assertEquals("http://127.0.0.1:43210", endpoint.apiBaseUrl)
        assertTrue(CoreRuntime.parse("""{"error":"bind: address in use"}""") is CoreStart.Failed)
    }

    @Test
    fun errorBody() {
        val e: ErrorDetail = fixture("errorBody", ErrorBody.serializer()).error
        assertEquals("need_login", e.code)
        assertEquals(ErrorAction.LOGIN, e.action)
        assertNull(e.verify)
        val v = fixture("errorVerifyBody", ErrorBody.serializer()).error
        assertEquals("need_verify", v.code)
        assertEquals(ErrorAction.COMPANION, v.action)
        val challenge: VerifyChallenge? = v.verify
        assertEquals("https://www.douyin.com/user/self", challenge?.pageUrl)
        assertTrue(challenge?.probeUrl.orEmpty().contains("/aweme/v1/web/comment/list/reply/"))
    }

    @Test
    fun domainModels() {
        val mode = fixture("modeInfo", ModeInfo.serializer())
        assertEquals(Mode.TVBOX, mode.id)
        assertEquals("#0EA5E9", mode.accentColor)
        val modes = fixture("modesResponse", ModesResponse.serializer()).modes
        assertEquals(listOf(Mode.TVBOX, Mode.LIVE), modes.map { it.id })

        val card = fixture("mediaCard", MediaCard.serializer())
        assertEquals(Mode.BILI, card.source)
        assertEquals(Aspect.LANDSCAPE, card.aspect)
        assertEquals(CoverFormat.AUTO, card.coverFormat)
        assertEquals(145, card.progressSec)

        val channelsResponse = fixture("channelsResponse", ChannelsResponse.serializer())
        val channels: List<ChannelTab> = channelsResponse.channels
        assertEquals(listOf(ChannelKind.SHELVES, ChannelKind.LIVE), channels.map { it.kind })
        assertEquals(listOf("discover", "picks", "live"), channelsResponse.all.map { it.id })

        val inbox = fixture("dmInbox", DmInbox.serializer()).conversations
        assertEquals(listOf(2, 0), inbox.map { it.unread })
        assertTrue(inbox[1].group)
        val thread = fixture("dmThread", DmThread.serializer())
        assertEquals(listOf(DmKind.TEXT, DmKind.TEXT, DmKind.SHARE, DmKind.TIP), thread.messages.map { it.kind })
        assertTrue(thread.messages[1].mine)
        assertEquals("v42", thread.messages[2].share?.id)

        val feed = fixture("feedPage", FeedPage.serializer())
        assertNull(feed.hero)
        assertEquals(Aspect.POSTER, feed.shelves.single().aspect)
        assertEquals("全部", feed.filters.single().options.single().label)

        val detail = fixture("detail", Detail.serializer())
        assertEquals("BV1xx411c7mD", detail.card!!.id)
        assertEquals(2700, detail.routes.single().episodes.single().durationSec)
        assertTrue(detail.routes.single().episodes.single().watched)
        assertTrue(detail.canCollect)
        assertNull(detail.postBody)
        val article = fixture("dynamicDetail", Detail.serializer()).postBody!!
        assertEquals(listOf("heading", "image", "quote"), article.blocks.map { it.kind })
        assertEquals("https://example.com/post.jpg", article.images[article.blocks[1].imageIndex])
        assertEquals(1.5f, article.blocks[1].ratio)
        assertEquals("https://example.com/", article.blocks.last().runs.single().url)

        val placeholderDetail = CoreJson.decodeFromString(Detail.serializer(), """{"card":{},"routes":[]}""")
        assertNull("placeholder card {} is read as absent", placeholderDetail.card)
    }

    @Test
    fun playRequestSessionProgressAndSocial() {
        val req = fixture("playRequest", PlayRequest.serializer())
        assertEquals(Mode.BILI, req.source)
        assertEquals("30280", req.audioQuality)
        val session = fixture("playSession", PlaySession.serializer())
        assertEquals("12345", session.authorId)
        assertEquals(req.audioQuality, session.audioQualities.single { it.active }.id)
        assertEquals(req.audioTrack, session.audioTracks.single { it.active }.id)
        assertEquals(listOf("ja.3", "en.4"), session.audioTracks.map { it.id })
        assertTrue(session.authorAvatar.contains("source=bili"))
        assertEquals(StreamType.HLS, session.streamKind)
        assertEquals(DanmakuMode.VOD, session.danmaku.mode)
        assertEquals(listOf("BV1"), session.routes.single { it.id == "season" }.episodes.map { it.id })
        assertEquals(Chapter("正文", 15, 90, "https://example.com/chapter.jpg"), session.chapters.single())
        assertTrue(session.subtitles.single().bilingual)
        assertEquals(SubtitleFormat.VTT, session.subtitles.single().format)
        val actions: PlayActions = session.actions
        assertEquals(1234L, actions.likeCount)
        assertEquals(listOf(321L, 456L, 78L), listOf(actions.coinCount, actions.favoriteCount, actions.shareCount))
        assertFalse(actions.coined)
        assertNull(session.nextCard)
        assertTrue(session.seekPreviewEndpoint.startsWith("/api/v1/seek-preview?"))
        assertEquals(DramaInfo(seasonNumber = 2, seasonCount = 3, score = "9.1"), session.drama)
        val preview = fixture("seekPreview", SeekPreview.serializer())
        assertEquals(listOf(3, 10, 10, 160, 90), listOf(preview.count, preview.cols, preview.rows, preview.width, preview.height))
        assertEquals(listOf(0L, 4000L, 8000L), preview.timesMs)
        assertTrue(preview.sheets.single().contains("source=bili"))
        assertEquals(session, CoreJson.decodeFromString(PlaySession.serializer(), CoreJson.encodeToString(PlaySession.serializer(), session)))

        val progress = fixture("progressReport", ProgressReport.serializer())
        assertEquals("sess-1", progress.sessionId)
        assertEquals(145, progress.positionSec)

        val interact = fixture("interaction", InteractRequest.serializer())
        assertEquals(InteractAction.LIKE, interact.action)
        assertTrue(interact.on)

        val comments = fixture("commentPage", CommentPage.serializer())
        val comment: Comment = comments.items.single()
        assertEquals("c1", comment.id)
        assertEquals("https://example.com/comment.jpg", comment.images.single())
        assertEquals("https://example.com/reply.jpg", comment.replies.single().images.single())
        assertTrue(comments.hasMore)
        assertEquals(26000L, comments.total)
        assertFalse(comments.canPost)
        assertEquals(listOf("广东", "作者"), listOf(comment.location, comment.replyTo))
        assertTrue(comment.liked && comment.pinned && comment.vip && comment.isAuthor)
        assertEquals(6, comment.level)
        assertEquals(CommentSegment("emote", "[doge]", "https://example.com/doge.png", size = 2), comment.segments[1])
        val reply: CommentReply = comment.replies.single()
        assertEquals(listOf("r1", "https://example.com/avatar.jpg", "观众", "刚刚", "浙江"), listOf(reply.id, reply.avatar, reply.replyTo, reply.timeText, reply.location))
        assertEquals(2L, reply.likeCount)
        assertEquals("mention", reply.segments.first().kind)

        val postReq = fixture("commentPostRequest", CommentPostRequest.serializer())
        assertEquals(CommentPostRequest("BV1xx411c7mD", "回复一下", "c1", "r1"), postReq)
        assertEquals(fixtures["commentPostRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(CommentPostRequest.serializer(), postReq)))
        // A top-level comment leaves the reply fields out, as Go's omitempty does.
        val topLevel = CoreJson.parseToJsonElement(CoreJson.encodeToString(CommentPostRequest.serializer(), CommentPostRequest("BV1", "hi"))).jsonObject
        assertEquals(setOf("id", "text"), topLevel.keys)
        val likeReq = fixture("commentLikeRequest", CommentLikeRequest.serializer())
        assertEquals(fixtures["commentLikeRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(CommentLikeRequest.serializer(), likeReq)))
        assertTrue(fixture("commentLikeResult", CommentLikeResult.serializer()).liked)
        val liveCommentReq = fixture("liveCommentRequest", LiveCommentRequest.serializer())
        assertEquals(LiveCommentRequest(Mode.LIVE, "douyin:123456", "主播好"), liveCommentReq)
        assertEquals(fixtures["liveCommentRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(LiveCommentRequest.serializer(), liveCommentReq)))
        val liveItem = fixture("liveCommentResult", LiveCommentResult.serializer()).item
        assertEquals("主播好" to "我", liveItem.text to liveItem.user)

        val panel = fixture("emotePanel", EmotePanel.serializer())
        val emotePkg: EmotePackage = panel.packages.first()
        assertEquals(Emote("[doge]", "https://example.com/doge.png"), emotePkg.emotes.single())
        assertTrue(panel.packages[1].text)
        assertEquals("", panel.packages[1].emotes.single().url)

        val playReq = CoreJson.parseToJsonElement(CoreJson.encodeToString(PlayRequest.serializer(), req)).jsonObject
        assertFalse("keepLive is omitted unless set", "keepLive" in playReq)
        val liveReq = CoreJson.parseToJsonElement(CoreJson.encodeToString(PlayRequest.serializer(), req.copy(keepLive = true))).jsonObject
        assertEquals("true", liveReq["keepLive"]!!.jsonPrimitive.content)

        val search = fixture("searchResponse", SearchResponse.serializer())
        assertEquals(Mode.BILI, search.sections.single().source)
        assertEquals("video", search.sections.single().kind)
        assertEquals("2", search.sections.single().nextCursor)
        assertTrue(search.sections.single().localType3.isEmpty())
        val tvboxSearch = fixture("tvboxSearch", SearchSection.serializer())
        assertEquals(listOf("本机站"), tvboxSearch.localType3)
        assertEquals(listOf("伴侣站"), tvboxSearch.skippedType3)

        val danmaku: DanmakuItem = fixture("danmakuPage", DanmakuPage.serializer()).items.single()
        assertEquals("前方高能", danmaku.text)
        assertEquals("观众A" to "荣誉 8", danmaku.user to danmaku.badge)

        val qrStart = fixture("qrStart", QrStart.serializer())
        assertEquals(5, qrStart.pollIntervalSec)

        val qrPoll = fixture("qrPoll", QrPoll.serializer())
        assertEquals("https://example.com/qr-refreshed", qrPoll.qrUrl)
        assertTrue(qrPoll.slowDown)
    }

    @Test
    fun healthHistorySourcesAuthAndCompanionModels() {
        val health = fixture("health", Health.serializer())
        assertTrue(health.ok)
        assertEquals("http://192.168.1.100:43212/remote", health.remoteWebUrl)

        val update = fixture("tvUpdate", TvUpdate.serializer())
        assertTrue(update.newer)
        assertEquals("0.2.91", update.latest)
        assertEquals("mydouyin-tv-0.2.91-arm64-v8a.apk", update.asset)
        val download = fixture("tvDownload", TvDownload.serializer())
        assertEquals("ready", download.state)
        assertEquals(18145861L, download.total)
        assertTrue(download.path.endsWith("/cache/core/update/1/mydouyin-tv-0.2.91-arm64-v8a.apk"))

        val suggest = fixture("suggestResponse", SuggestResponse.serializer())
        assertEquals(listOf("三体"), suggest.suggestions)

        val history = fixture("historyResponse", HistoryResponse.serializer())
        assertEquals("BV1xx411c7mD", history.items.single().id)
        assertEquals(listOf(Mode.BILI, Mode.DOUYIN), history.modes)
        assertTrue("older cores answer without modes", CoreJson.decodeFromString(HistoryResponse.serializer(), """{"items":[]}""").modes.isEmpty())

        val sources = fixture("tvboxSources", TvboxSources.serializer())
        assertEquals(listOf("本机站"), sources.localType3)
        assertTrue(CoreJson.decodeFromString(TvboxSources.serializer(), "{}").localType3.isEmpty())
        assertEquals("sub-1", sources.activeSubId)
        assertEquals("sub-1", sources.subscriptions.single().id)
        assertEquals("admin" to "/影视", sources.disks.single().let { it.username to it.rootPath })
        val site: TvboxSiteSummary = sources.sites.single()
        assertEquals(TvboxSiteSummary("csp_Douban", "豆瓣", "3", searchable = true, active = true), site)
        assertEquals("http://192.168.1.10:43221", sources.engineUrl)
        assertTrue(sources.filterAds)
        val addDisk = fixture("addSourceRequest", AddSourceRequest.serializer())
        assertEquals(listOf("webdav", "admin", "secret"), listOf(addDisk.type, addDisk.username, addDisk.password))
        val sentDisk = CoreJson.parseToJsonElement(CoreJson.encodeToString(AddSourceRequest.serializer(), addDisk)).jsonObject
        fixtures["addSourceRequest"]!!.jsonObject.forEach { (k, v) -> assertEquals(k, v, sentDisk[k]) }

        val disk = fixture("diskListing", DiskListing.serializer())
        val entry: DiskEntry = disk.entries.single()
        assertEquals("remote:d1:/a.mp4", entry.id)
        assertTrue(entry.isVideo)

        val lives = fixture("liveGroups", LiveGroups.serializer())
        val group: LiveGroup = lives.groups.single()
        assertEquals("CCTV1", group.channels.single().name)

        val auth = fixture("authStatus", AuthStatus.serializer())
        val biliAuth: AuthModeStatus = auth.modes["bili"]!!
        assertTrue(biliAuth.signedIn)
        assertEquals("user1", biliAuth.account)
        assertFalse(biliAuth.multiAccount)
        assertTrue(auth.modes["youtube"]!!.multiAccount)
        assertTrue(biliAuth.canQr && !biliAuth.canImport)
        assertTrue(auth.modes["live"]!!.canImport)
        val accounts: List<SavedAccount> = fixture("authAccounts", AccountsResponse.serializer()).accounts
        assertEquals(listOf("dev-a", "dev-b"), accounts.map { it.id })
        assertEquals("@alice", accounts.single { it.active }.handle)
        assertEquals("", accounts[1].avatar)

        val chapter = fixture("readChapter", ReadChapter.serializer())
        assertEquals(listOf("落雪了。", "天黑了。"), chapter.paragraphs)
        assertEquals(1 to 3, chapter.index to chapter.total)
        assertEquals("7200000000000000103", chapter.nextId)
        assertEquals(1, chapter.paragraph)
        assertFalse(chapter.locked)
        assertEquals(listOf(1 to 1.5), chapter.images.map { it.index to it.ratio })
        assertTrue(chapter.images.single().url.contains("/api/v1/image?"))
        val sent = CoreJson.parseToJsonElement(CoreJson.encodeToString(ReadProgress.serializer(), fixture("readProgress", ReadProgress.serializer())))
        assertEquals(fixtures["readProgress"], sent)

        val proxy = fixture("proxyUpdate", ProxyUpdate.serializer())
        assertEquals("http://127.0.0.1:7890", proxy.proxyUrl)

        val peers = fixture("companionPeers", CompanionPeers.serializer())
        val peer: CompanionPeer = peers.peers.single()
        assertEquals("peer-1", peer.id)

        val pairReq = fixture("pairRequest", PairRequest.serializer())
        assertEquals("123456", pairReq.code)

        val pairRes = fixture("pairResult", PairResult.serializer())
        assertTrue(pairRes.paired)

        val compStatus = fixture("companionStatus", CompanionStatus.serializer())
        assertTrue(compStatus.paired && compStatus.online)
        assertEquals("192.168.1.10", compStatus.host)
        assertEquals(43220, compStatus.port)
        assertEquals(listOf("handoff", "history"), compStatus.capabilities)
        assertEquals(2, compStatus.saved.size)
        val saved0: SavedCompanion = compStatus.saved[0]
        assertTrue(saved0.active && saved0.online && saved0.hasSnapshot)
        assertEquals(3, saved0.snapshotFiles)
        val saved1: SavedCompanion = compStatus.saved[1]
        assertEquals("peer-2", saved1.peerId)
        assertEquals("MyDouyin NAS", saved1.peerName)
        assertFalse(saved1.active)
        assertTrue(saved1.hasSnapshot)
        assertEquals(2, saved1.snapshotFiles)

        val activateReq = fixture("activateCompanionRequest", ActivateCompanionRequest.serializer())
        assertEquals("peer-2", activateReq.peerId)
        val activateRes = fixture("activateCompanionResult", ActivateCompanionResult.serializer())
        assertTrue(activateRes.ok && activateRes.appliedSnapshot && !activateRes.online)
        assertEquals("MyDouyin NAS", activateRes.peerName)
        assertEquals(CompanionSyncResult(3, 42), fixture("companionSyncResult", CompanionSyncResult.serializer()))
    }

    @Test
    fun pluginsAiSearchAndDownloads() {
        val market = fixture("pluginMarketResponse", PluginMarketResponse.serializer()).plugins
        val dongpian: PluginMarketItem = market.first()
        assertEquals("update_available", dongpian.state)
        assertEquals("0.1.0", dongpian.installedVersion)
        assertEquals(listOf("search", "ai_search"), dongpian.capabilities)
        assertTrue(dongpian.official)
        assertEquals("not_installed", market[1].state)

        val ask = fixture("aiSearchRequest", AISearchRequest.serializer())
        assertEquals(fixtures["aiSearchRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(AISearchRequest.serializer(), ask)))
        val ai = fixture("aiSearchResponse", AISearchResponse.serializer())
        assertEquals("推荐《三体》", ai.answer)
        assertEquals("BV1xx411c7mD", ai.items.single().id)

        val dlReq = fixture("downloadRequest", DownloadRequest.serializer())
        assertEquals(Mode.BILI, dlReq.source)
        assertEquals(fixtures["downloadRequest"], CoreJson.parseToJsonElement(CoreJson.encodeToString(DownloadRequest.serializer(), dlReq)))
        val item: DownloadItem = fixture("downloadsResponse", DownloadsResponse.serializer()).items.single()
        assertEquals("dl-1", item.jobId)
        assertEquals("completed" to "progressive", item.status to item.streamType)
        assertEquals(1.0, item.progress, 0.0)
        assertEquals(52428800L, item.bytesTotal)
        assertTrue(item.fileUrl.endsWith("/api/v1/downloads/dl-1/file?token=abc"))

        val event = CoreEvent.parse(raw("eventDownloadUpdated"))
        val updated = (event as CoreEvent.DownloadUpdated).download
        assertEquals(Mode.DOUYIN, updated.source)
        assertEquals("downloading", updated.status)
        assertEquals(0.42, updated.progress, 1e-9)
    }

    @Test
    fun webdavLogins() {
        val view = fixture("webdavView", WebDavView.serializer())
        assertEquals("home", view.dir)
        assertTrue(view.passwordSet && view.passphraseSet)
        val patch = fixture("webdavPatch", WebDavPatch.serializer())
        assertEquals("correct horse", patch.passphrase)
        assertNull(patch.password)
        // A field left null stays off the wire, so PUT leaves it as it is.
        val reencoded = CoreJson.parseToJsonElement(CoreJson.encodeToString(WebDavPatch.serializer(), patch)) as JsonObject
        assertEquals(fixtures["webdavPatch"]!!.jsonObject, reencoded)
        val result = fixture("webdavResult", WebDavResult.serializer())
        assertEquals(3, result.logins)
        assertEquals(2, result.tvboxSubscriptions)
    }

    @Test
    fun eventsAndBridgeFrames() {
        assertEquals(CoreEvent.RemoteSearch("三体", "all"), CoreEvent.parse(raw("eventRemoteSearch")))
        val req = fixture("bridgeRequest", BridgeRequest.serializer())
        assertEquals("webview.eval", req.method)
        val evalParams = CoreJson.decodeFromJsonElement(WebEvalParams.serializer(), req.params)
        assertEquals(15000L, evalParams.timeoutMs)
        assertTrue(evalParams.blank)
        val resp = fixture("bridgeReply", BridgeResponse.serializer())
        assertEquals("req-1", resp.id)
        assertEquals("2", (resp.result as JsonObject)["value"]!!.jsonPrimitive.content)
    }

    @Test
    fun everyEventTypeParses() {
        val frames = mapOf(
            """{"type":"remote.open","payload":{"source":"youtube","id":"abc"}}""" to CoreEvent.RemoteOpen(Mode.YOUTUBE, "abc"),
            """{"type":"remote.open","payload":{"source":"live","id":"huya:660000"}}""" to CoreEvent.RemoteOpen(Mode.LIVE, "huya:660000"),
            """{"type":"remote.open","payload":{"source":"ximalaya","id":"12580785:98765432"}}""" to CoreEvent.RemoteOpen(Mode.XIMALAYA, "12580785:98765432"),
            """{"type":"remote.open","payload":{"source":"dongpian","id":"av_Rc6xUdcbw0rx"}}""" to CoreEvent.RemoteOpen(Mode.DONGPIAN, "av_Rc6xUdcbw0rx"),
            """{"type":"remote.source_added","payload":{"kind":"sub","name":"饭太硬"}}""" to CoreEvent.SourceAdded("sub", "饭太硬"),
            """{"type":"remote.proxy_updated","payload":{"proxyUrl":"http://10.0.0.2:7890"}}""" to CoreEvent.ProxyUpdated("http://10.0.0.2:7890"),
            """{"type":"remote.key","payload":{"key":"play_pause"}}""" to CoreEvent.RemoteKeyPressed("play_pause"),
            """{"type":"companion.status","payload":{"paired":true,"online":true,"peerName":"书房"}}""" to CoreEvent.CompanionChanged(true, true, "书房"),
            """{"type":"auth.updated","payload":{"mode":"bili","signedIn":true,"account":"u"}}""" to CoreEvent.AuthUpdated(Mode.BILI, true, "u"),
            """{"type":"auth.updated","payload":{"mode":"ximalaya","signedIn":true,"account":"客厅听友"}}""" to CoreEvent.AuthUpdated(Mode.XIMALAYA, true, "客厅听友"),
            """{"type":"auth.updated","payload":{"mode":"dongpian","signedIn":true,"account":"懂片影迷"}}""" to CoreEvent.AuthUpdated(Mode.DONGPIAN, true, "懂片影迷"),
            """{"type":"toast","payload":{"message":"已添加","level":"warn"}}""" to CoreEvent.Toast("已添加", ToastLevel.WARN),
            """{"type":"future.thing","payload":{}}""" to CoreEvent.Unknown("future.thing"),
        )
        frames.forEach { (frame, expected) -> assertEquals(frame, expected, CoreEvent.parse(frame)) }

        val handoff = CoreEvent.parse("""{"type":"companion.handoff","payload":{"card":{"source":"tvbox","id":"m1","title":"三体"},"positionSec":600,"episode":3}}""")
        assertEquals(600, (handoff as CoreEvent.Handoff).positionSec)
        assertEquals(Mode.TVBOX, handoff.card.source)
        assertTrue(CoreEvent.parse("""{"type":"remote.open","payload":{"id":1}}""") is CoreEvent.Unknown)
        assertTrue(CoreEvent.parse("not json") is CoreEvent.Unknown)
    }

    @Test
    fun danmakuAcceptsBilibiliNumbersAndStrings() {
        val page = CoreJson.decodeFromString(
            DanmakuPage.serializer(),
            """{"items":[{"timeSec":1.5,"text":"前方高能","color":16711680,"mode":5,"size":25},{"timeSec":2,"text":"hi","color":"#00ff00","mode":"scroll"}]}""",
        )
        assertEquals("16711680", page.items[0].color)
        assertEquals("5", page.items[0].mode)
        assertEquals("#00ff00", page.items[1].color)
    }

    /** Go encodes nil slices, maps and pointers as null, and empty strings for unset enums. */
    @Test
    fun goStyleNullsAndEmptyStrings() {
        val page = CoreJson.decodeFromString(
            FeedPage.serializer(),
            """{"hero":null,"shelves":[{"id":"s","title":"t","aspect":"","items":null,"hasMore":false,"cursor":""}],"items":null,"filters":null,"nextCursor":"","hasMore":false}""",
        )
        assertEquals(Aspect.LANDSCAPE, page.shelves.single().aspect)
        assertTrue(page.items.isEmpty())
        val card = CoreJson.decodeFromString(
            MediaCard.serializer(),
            """{"source":"tvbox","id":"a","coverFormat":"","aspect":"2:3","watchedAt":null,"extra":null,"episode":3}""",
        )
        assertEquals(CoverFormat.AUTO, card.coverFormat)
        assertEquals("1-based episode number → 0-based index", 2, card.episodeIndex)
        assertEquals(0, MediaCard(source = Mode.TVBOX, id = "x").episodeIndex)
    }

    /** PUT /api/v1/settings replaces the whole object: every Go Settings field must survive a round trip. */
    @Test
    fun settingsRoundTripTheCoreFieldNames() {
        val core = fixtures["settings"]!!.jsonObject
        val s = CoreJson.decodeFromString(TvSettings.serializer(), core.toString())
        assertEquals(listOf("剧透"), s.danmakuBlock)
        assertEquals(VideoScaleMode.FIT_CENTER, s.shortVideoScale)
        assertEquals(Mode.TVBOX, s.defaultMode)
        assertFalse(s.tvboxUseProxy)
        assertFalse(s.tvboxLocalT3)
        assertFalse(CoreJson.decodeFromString(TvSettings.serializer(), "{}").tvboxLocalT3)
        // Settings saved before #748 keep filling the danmaku area.
        assertEquals(0, CoreJson.decodeFromString(TvSettings.serializer(), "{}").danmakuLines)
        assertEquals(listOf("picks"), s.hiddenDouyinChannels)
        assertEquals(listOf(0), s.hiddenDouyinPickTabs)
        assertEquals(listOf(0, 100000), s.douyinPickTabs.map { it.pickId })
        assertTrue(s.hideDouyinHot)
        assertTrue(s.hideTvboxDisk)
        assertEquals("1080P", s.preferredQuality)
        assertEquals("flac", s.biliAudioQuality)
        assertEquals(1440, s.youtubeQuality)
        assertEquals(2.5f, s.defaultSpeed)
        assertEquals(listOf(Mode.TIKTOK), s.hiddenModes)
        assertTrue(s.newModesDisabled)
        // The core fixture includes the WeRead plugin between Ximalaya and Dongpian.
        val known = listOf(
            Mode.TVBOX, Mode.BILI, Mode.HONGGUO, Mode.RENREN, Mode.YOUTUBE, Mode.DOUYIN,
            Mode.TIKTOK, Mode.LIVE, Mode.FANQIE, Mode.XIMALAYA, Mode.WEREAD, Mode.DONGPIAN,
        )
        assertEquals(known, s.knownModes)
        assertEquals(known - Mode.WEREAD, Mode.entries)
        assertEquals(TapToPause.SINGLE, s.tapToPause)
        assertFalse(s.doubleTapLike)
        assertFalse(s.doubleTapSeek)
        assertTrue(s.backgroundPlayback)
        assertTrue(s.incognito)
        assertTrue(s.refreshOnEnter)
        assertTrue(s.biliSponsor)
        assertEquals("https://bsb.example.com", s.biliSponsorServer)
        val back = CoreJson.parseToJsonElement(CoreJson.encodeToString(TvSettings.serializer(), s)) as JsonObject
        assertEquals(core.keys, back.keys)
        core.forEach { (k, v) ->
            val a = (v as? kotlinx.serialization.json.JsonPrimitive)?.content?.toDoubleOrNull()
            val b = (back[k] as? kotlinx.serialization.json.JsonPrimitive)?.content?.toDoubleOrNull()
            if (a != null && b != null) assertEquals(k, a, b, 1e-6) else assertEquals(k, v, back[k])
        }

        for (mode in VideoScaleMode.entries) {
            val encoded = CoreJson.encodeToString(TvSettings.serializer(), s.copy(shortVideoScale = mode))
            val obj = CoreJson.parseToJsonElement(encoded).jsonObject
            assertEquals(mode.id, obj["shortVideoScale"]!!.jsonPrimitive.content)
            val decoded = CoreJson.decodeFromString(TvSettings.serializer(), encoded)
            assertEquals(mode, decoded.shortVideoScale)
        }

        // Legacy JSON without #414 visibility, #494 tvboxUseProxy, or #519 shortVideoScale fields decodes cleanly to defaults.
        val legacy = CoreJson.decodeFromString(TvSettings.serializer(), """{"theme":"dark","defaultMode":"bili"}""")
        assertEquals(Mode.BILI, legacy.defaultMode)
        assertEquals(VideoScaleMode.FIT_CENTER, legacy.shortVideoScale)
        assertFalse(legacy.tvboxUseProxy)
        assertTrue(legacy.hiddenDouyinChannels.isEmpty())
        assertTrue(legacy.hiddenDouyinPickTabs.isEmpty())
        assertFalse(legacy.hideDouyinHot)
        assertFalse(legacy.hideTvboxDisk)
        assertTrue(legacy.hiddenModes.isEmpty())
        assertFalse(legacy.newModesDisabled)
        assertTrue(legacy.knownModes.isEmpty())
        assertEquals(TapToPause.DOUBLE, legacy.tapToPause)
        assertTrue("双击点赞 stays on for settings saved before #1095", legacy.doubleTapLike)
        assertTrue("双击快进/后退 stays on for settings saved before #1231", legacy.doubleTapSeek)
        assertFalse(legacy.backgroundPlayback)
        assertFalse("无痕模式 stays off for settings saved before #1151", legacy.incognito)
        assertFalse("进入时刷新 stays off for settings saved before #1154", legacy.refreshOnEnter)
        assertFalse("B站空降助手 stays off for settings saved before #1140", legacy.biliSponsor)
        assertEquals("", legacy.biliSponsorServer)

        // Unknown or blank shortVideoScale values coerce safely to FIT_CENTER.
        val unknownScale = CoreJson.decodeFromString(TvSettings.serializer(), """{"shortVideoScale":"future_mode"}""")
        assertEquals(VideoScaleMode.FIT_CENTER, unknownScale.shortVideoScale)
        val emptyScale = CoreJson.decodeFromString(TvSettings.serializer(), """{"shortVideoScale":""}""")
        assertEquals(VideoScaleMode.FIT_CENTER, emptyScale.shortVideoScale)
    }

    /** The core decodes `card.watchedAt` as Go `*time.Time`: an empty string would fail the whole report. */
    @Test
    fun progressReportNeverSendsAnEmptyTime() {
        val report = ProgressReport(sessionId = "s", source = Mode.BILI, id = "BV1", positionSec = 10, durationSec = 60, flush = true, card = MediaCard(source = Mode.BILI, id = "BV1", title = "t"))
        val json = CoreJson.parseToJsonElement(CoreJson.encodeToString(ProgressReport.serializer(), report)) as JsonObject
        assertFalse((json["card"] as JsonObject).containsKey("watchedAt"))
        assertEquals("t", (json["card"] as JsonObject)["title"]!!.jsonPrimitive.content)
        assertEquals("true", json["flush"]!!.jsonPrimitive.content)

        val resCard = CoreJson.decodeFromString(
            MediaCard.serializer(),
            """{"source":"hongguo","id":"7300010","extra":{"isReservation":true,"reservationOnline":true,"subscribeItemId":"990010"}}""",
        )
        assertTrue(resCard.isHongguoReservation)
        assertTrue(resCard.hongguoReservationOnline)
        assertEquals("990010", resCard.hongguoSubscribeItemId)
    }

    @Test
    fun tvboxSourcesCarrySkippedType3() {
        val s = CoreJson.decodeFromString(TvboxSources.serializer(), """{"subscriptions":[],"disks":null,"lives":[],"activeSubId":"","tmdbKey":"","sites":[],"skippedType3":["csp_XBPQ","csp_Bili"],"engineUrl":"","filterAds":true}""")
        assertEquals(listOf("csp_XBPQ", "csp_Bili"), s.skippedType3)
    }

    /** The core's webview.eval script is an expression; it is inlined (no eval, which CSP may block). */
    @Test
    fun webEvalScriptInlinesTheExpressionAndKeysTheCallback() {
        val js = "(async () => { return 1\n})().then(v => JSON.stringify(v));"
        val script = NativeReverseBridge.awaitScript("e7", js)
        assertTrue(script.contains("return (\n(async () => { return 1\n})().then(v => JSON.stringify(v))\n);"))
        assertTrue(script.contains("__mydouyinBridge.done(\"e7\""))
        assertFalse(script.contains("eval("))
    }

    /** Android 5.1's stock WebView cannot parse those async scripts: it is turned away up front (#221). */
    @Test
    fun aWebViewBeforeChrome66IsTooOldForTheCoreScripts() {
        val stock51 = "Mozilla/5.0 (Linux; Android 5.1.1; MiBOX3 Build/LMY47V; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/39.0.0.0 Safari/537.36"
        val updated = "Mozilla/5.0 (Linux; Android 12; sdk_google_atv64_arm64 Build/STTE.230319.008; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/95.0.4638.74 Mobile Safari/537.36"
        assertTrue(NativeReverseBridge.chromeMajor(stock51)!! < NativeReverseBridge.MIN_WEBVIEW_CHROME)
        assertTrue(NativeReverseBridge.chromeMajor(updated)!! >= NativeReverseBridge.MIN_WEBVIEW_CHROME)
        assertEquals(null, NativeReverseBridge.chromeMajor("Dalvik/2.1.0 (Linux; U; Android 5.1.1)"))
    }

    @Test
    fun unknownFieldsAndMissingOptionalsAreTolerated() {
        val card = CoreJson.decodeFromString(MediaCard.serializer(), """{"source":"hongguo","id":"d1","aspect":"9:16","coverFormat":"heic","newField":42}""")
        assertEquals(Aspect.VERTICAL, card.aspect)
        assertEquals(CoverFormat.HEIC, card.coverFormat)
        assertFalse(card.isLive)
        val detail = CoreJson.decodeFromString(Detail.serializer(), """{"card":{"source":"renren","id":"r1","title":"t"},"routes":[]}""")
        assertEquals("r1", detail.card!!.id)
    }

    @Test
    fun ximalayaModeModelsAndAudioStreamsRoundTrip() {
        assertEquals(Mode.XIMALAYA, Mode.fromId("ximalaya"))
        assertEquals("ximalaya", Mode.XIMALAYA.id)
        assertEquals("MyXimalaya", Mode.XIMALAYA.fallbackName)
        assertEquals("喜马拉雅", Mode.XIMALAYA.fallbackLabel)
        assertFalse(Mode.XIMALAYA.vertical)

        val info = CoreJson.decodeFromString(
            ModeInfo.serializer(),
            """{"id":"ximalaya","name":"MyXimalaya","label":"喜马拉雅","accentColor":"#F86442","ready":true,"signedIn":true}""",
        )
        assertEquals(Mode.XIMALAYA, info.id)
        assertTrue(info.signedIn)

        val detail = CoreJson.decodeFromString(
            Detail.serializer(),
            """{"card":{"source":"ximalaya","id":"12580785","title":"三体（全集）","author":"729声工场","aspect":"3:4","badge":"VIP","totalEpisodes":240},"routes":[{"id":"r1","name":"第 1-200 集","episodes":[{"index":0,"id":"9001","title":"第一集 科学边界","durationSec":1200}]},{"id":"r2","name":"第 201-240 集","episodes":[{"index":200,"id":"9201","title":"第二百零一集","durationSec":1180}]}],"resumeRouteId":"r1","resumeEpisodeIndex":0,"resumePositionSec":420,"canCollect":true,"collected":true}""",
        )
        val detailCard = requireNotNull(detail.card)
        assertEquals(Mode.XIMALAYA, detailCard.source)
        assertEquals(Aspect.PORTRAIT, detailCard.aspect)
        assertEquals("729声工场", detailCard.author)
        assertEquals(2, detail.routes.size)
        assertTrue(detail.canCollect && detail.collected)

        val req = PlayRequest(source = Mode.XIMALAYA, id = "12580785", routeId = "r1", episodeIndex = 1, episodeId = "9002")
        val reqJson = CoreJson.parseToJsonElement(CoreJson.encodeToString(PlayRequest.serializer(), req)).jsonObject
        assertEquals("ximalaya", reqJson["source"]!!.jsonPrimitive.content)

        val m4aSession = CoreJson.decodeFromString(
            PlaySession.serializer(),
            """{"sessionId":"xm-1","source":"ximalaya","id":"12580785","title":"三体（全集）","subtitle":"第二集 台球","author":"729声工场","streamUrl":"http://127.0.0.1:43211/stream/s1.m4a","streamType":"progressive","durationSec":1350,"currentEpisodeIndex":1,"actions":{"canCollect":true,"collected":true}}""",
        )
        assertEquals(Mode.XIMALAYA, m4aSession.source)
        assertEquals(StreamType.PROGRESSIVE, m4aSession.streamKind)
        assertEquals(StreamType.PROGRESSIVE, m4aSession.copy(streamType = "m4a").streamKind)
        assertEquals(StreamType.PROGRESSIVE, m4aSession.copy(streamType = "", streamUrl = "http://127.0.0.1:43211/stream/s1.mp3?token=1").streamKind)

        val qr = CoreJson.decodeFromString(
            QrStart.serializer(),
            """{"sessionId":"qr-tv-1","qrUrl":"data:image/png;base64,iVBORw0KGgo=","expiresInSec":120,"pollIntervalSec":2,"hint":"打开喜马拉雅 App 扫码登录"}""",
        )
        assertTrue(qr.qrUrl.startsWith("data:image/png;base64,"))
    }

    @Test
    fun dongpianModeModelsAndStreamsRoundTrip() {
        assertEquals(Mode.DONGPIAN, Mode.fromId("dongpian"))
        assertEquals("dongpian", Mode.DONGPIAN.id)
        assertEquals("MyDongpian", Mode.DONGPIAN.fallbackName)
        assertEquals("懂片帝", Mode.DONGPIAN.fallbackLabel)
        assertFalse(Mode.DONGPIAN.vertical)

        val info = CoreJson.decodeFromString(
            ModeInfo.serializer(),
            """{"id":"dongpian","name":"MyDongpian","label":"懂片帝","accentColor":"#6366F1","ready":true,"signedIn":false}""",
        )
        assertEquals(Mode.DONGPIAN, info.id)
        assertFalse(info.signedIn)

        val detail = CoreJson.decodeFromString(
            Detail.serializer(),
            """{"card":{"source":"dongpian","id":"av_fanren_s1","title":"凡人修仙传","aspect":"2:3","badge":"更新至203集","score":"9.6","totalEpisodes":2},"routes":[{"id":"auto","name":"智能优选","episodes":[{"index":0,"id":"av_tok_101|av_ep_101","title":"第1集"}]},{"id":"bytevod-lv5","name":"专享4K-Y","episodes":[{"index":0,"id":"av_tok_101|av_ep_101","title":"第1集"}]}],"resumeRouteId":"auto","resumeEpisodeIndex":0,"resumePositionSec":0}""",
        )
        val detailCard = requireNotNull(detail.card)
        assertEquals(Mode.DONGPIAN, detailCard.source)
        assertEquals(Aspect.POSTER, detailCard.aspect)
        assertEquals(2, detail.routes.size)

        val camouflagedMp4 = CoreJson.decodeFromString(
            PlaySession.serializer(),
            """{"sessionId":"dp-1","source":"dongpian","id":"av_fanren_s1","title":"凡人修仙传","subtitle":"第1集","streamUrl":"http://127.0.0.1:43211/stream/camouflaged.jpg","streamType":"mp4","currentEpisodeIndex":0}""",
        )
        assertEquals(Mode.DONGPIAN, camouflagedMp4.source)
        assertEquals(StreamType.PROGRESSIVE, camouflagedMp4.streamKind)
        assertEquals(StreamType.HLS, camouflagedMp4.copy(streamType = "hls").streamKind)
    }

    @Test
    fun dynamicRuntimePluginModeDeserializesAndRoundTripsAcrossWireModels() {
        val modesPayload = CoreJson.decodeFromString(
            ModesResponse.serializer(),
            """{"modes":[{"id":"tvbox","name":"MyTV","label":"影视","group":"vod_drama","accentColor":"#0EA5E9","ready":true},{"id":"novavod","name":"NovaVOD","label":"新影视","group":"vod_drama","accentColor":"#8B5CF6","ready":true,"signedIn":false,"capabilities":["home","detail","search","cookie_auth"],"iconUrl":"/api/v1/modes/novavod/icon","isPlugin":true}]}""",
        )
        assertEquals(2, modesPayload.modes.size)
        val novaInfo = modesPayload.modes[1]
        val nova = Mode.of("novavod")
        assertTrue(nova === novaInfo.id)
        assertEquals(nova, Mode.fromId("novavod"))
        assertEquals("novavod", nova.id)
        assertEquals(0, nova.icon)
        assertEquals("vod_drama", novaInfo.group)
        assertEquals("#8B5CF6", novaInfo.accentColor)
        assertTrue(novaInfo.isPlugin)
        assertEquals("/api/v1/modes/novavod/icon", novaInfo.iconUrl)
        assertEquals(listOf("home", "detail", "search", "cookie_auth"), novaInfo.capabilities)
        // Mode.entries stays fixed at the 11 canonical built-ins.
        assertEquals(11, Mode.entries.size)

        assertEquals(
            CoreEvent.RemoteOpen(nova, "nv_1001"),
            CoreEvent.parse("""{"type":"remote.open","payload":{"source":"novavod","id":"nv_1001"}}"""),
        )
        assertEquals(
            CoreEvent.AuthUpdated(nova, true, "新影视会员"),
            CoreEvent.parse("""{"type":"auth.updated","payload":{"mode":"novavod","signedIn":true,"account":"新影视会员"}}"""),
        )

        val settings = TvSettings(defaultMode = nova, hiddenModes = listOf(Mode.TIKTOK), knownModes = Mode.entries + nova)
        val roundTripped = CoreJson.decodeFromString(
            TvSettings.serializer(),
            CoreJson.encodeToString(TvSettings.serializer(), settings),
        )
        assertEquals(nova, roundTripped.defaultMode)
        assertTrue(nova in roundTripped.knownModes)
    }

    @Test
    fun tvboxAddSourceAndCustomUserAgentRoundTrip() {
        val req = AddSourceRequest(
            kind = "live",
            name = "家用直播",
            url = "https://iptv.example/live.m3u",
            userAgent = "AptvPlayer/1.4.10",
        )
        val encoded = CoreJson.encodeToString(AddSourceRequest.serializer(), req)
        val reqObj = CoreJson.parseToJsonElement(encoded).jsonObject
        assertEquals("live", reqObj["kind"]!!.jsonPrimitive.content)
        assertEquals("AptvPlayer/1.4.10", reqObj["userAgent"]!!.jsonPrimitive.content)
        assertEquals(req, CoreJson.decodeFromString(AddSourceRequest.serializer(), encoded))

        val res = CoreJson.decodeFromString(
            AddSourceResult.serializer(),
            """{"id":"live-1","kind":"live","name":"家用直播"}""",
        )
        assertEquals("live-1", res.id)
        assertEquals("live", res.kind)
        assertEquals("家用直播", res.name)

        val sources = CoreJson.decodeFromString(
            TvboxSources.serializer(),
            """{"subscriptions":[{"id":"sub-1","name":"订阅","url":"https://box.example/tv.json","userAgent":"SubUA/1.0","active":true}],"disks":[],"lives":[{"id":"live-1","name":"家用直播","url":"https://iptv.example/live.m3u","userAgent":"AptvPlayer/1.4.10","fromSub":false}],"activeSubId":"sub-1","tmdbKey":""}""",
        )
        assertEquals("SubUA/1.0", sources.subscriptions.single().userAgent)
        assertEquals("AptvPlayer/1.4.10", sources.lives.single().userAgent)
    }

    @Test
    fun diagnosticsSnapshotRoundTrip() {
        val snap = fixture("diagnosticsSnapshot", DiagnosticsSnapshot.serializer())
        assertEquals("0.3.12", snap.version)
        assertEquals("Android TV", snap.platform)
        assertEquals("红果短剧（MyHongguo）", snap.mode)
        assertTrue(snap.report.contains("SDK=28"))
        assertEquals(snap, CoreJson.decodeFromString(DiagnosticsSnapshot.serializer(), CoreJson.encodeToString(DiagnosticsSnapshot.serializer(), snap)))
    }

    @Test
    fun fanqieOfficialAudioModelsRoundTripAndMatchWireContract() {
        val tones = CoreJson.decodeFromString(
            FanqieAudioTones.serializer(),
            """{"bookId":"720001","defaultToneId":80,"ttsStatus":"ok","tones":[{"id":80,"title":"多角色升级版","displayName":"多角色升级版","description":"AI多角色","badge":"热门","multiTone":true,"gender":0},{"id":51,"title":"经典多角色","displayName":""}]}""",
        )
        assertEquals("720001", tones.bookId)
        assertEquals(80L, tones.defaultToneId)
        assertEquals("ok", tones.ttsStatus)
        assertEquals(2, tones.tones.size)
        assertEquals("多角色升级版", tones.tones[0].label)
        assertTrue(tones.tones[0].multiTone)
        assertEquals("经典多角色", tones.tones[1].label)
        assertEquals("", tones.tones[1].badge)

        val nullTones = CoreJson.decodeFromString(
            FanqieAudioTones.serializer(),
            """{"bookId":"720001","defaultToneId":80,"tones":null}""",
        )
        assertTrue(nullTones.tones.isEmpty())

        val play = CoreJson.decodeFromString(
            FanqieAudioPlay.serializer(),
            """{"sessionId":"aud-1","bookId":"720001","itemId":"9001","toneId":80,"toneTitle":"多角色升级版","streamUrl":"http://127.0.0.1:43210/s/1","durationMs":12345,"codec":"opus","bitrate":64000,"size":98765,"expiresAt":"2026-12-16T04:00:00Z"}""",
        )
        assertEquals("aud-1", play.sessionId)
        assertEquals(12345L, play.durationMs)
        assertEquals("opus", play.codec)
        assertEquals("2026-12-16T04:00:00Z", play.expiresAt)
        val minimalPlay = CoreJson.decodeFromString(
            FanqieAudioPlay.serializer(),
            """{"sessionId":"aud-2","streamUrl":"http://127.0.0.1:43210/s/2"}""",
        )
        assertNull(minimalPlay.expiresAt)
        assertEquals(0L, minimalPlay.durationMs)

        // Optional fields matching Go omitempty are omitted when at their defaults.
        val minimalReq = FanqieAudioStreamRequest(bookId = "720001", itemId = "9001", toneId = 80L)
        val minimalObj = CoreJson.parseToJsonElement(
            CoreJson.encodeToString(FanqieAudioStreamRequest.serializer(), minimalReq),
        ).jsonObject
        assertEquals(setOf("bookId", "itemId", "toneId"), minimalObj.keys)
        assertEquals("720001", minimalObj["bookId"]!!.jsonPrimitive.content)
        assertEquals("9001", minimalObj["itemId"]!!.jsonPrimitive.content)
        assertEquals("80", minimalObj["toneId"]!!.jsonPrimitive.content)

        val fullReq = FanqieAudioStreamRequest(
            sessionId = "st-1",
            bookId = "720001",
            itemId = "9001",
            toneId = 80L,
            taskId = "task-1",
            isLocalBook = true,
            blockReaderSentencePart = true,
        )
        val fullEncoded = CoreJson.encodeToString(FanqieAudioStreamRequest.serializer(), fullReq)
        assertEquals(fullReq, CoreJson.decodeFromString(FanqieAudioStreamRequest.serializer(), fullEncoded))

        val stream = CoreJson.decodeFromString(
            FanqieAudioStream.serializer(),
            """{"sessionId":"st-1","bookId":"720001","itemId":"9001","toneId":80,"toneTitle":"多角色升级版","taskId":"task-1","segments":[{"partNo":1,"sentenceIndex":0,"durationMs":3200,"predictDurationMs":3300,"streamUrl":"http://127.0.0.1:43210/s/p1","paraIndex":2,"hasParaIndex":true,"startOffset":0,"endOffset":18,"text":"落雪了。"}],"isEnd":false,"status":1,"reqGapMs":800,"predictDurationMs":45000,"startSentenceIndex":0,"notSupportAudioSync":false}""",
        )
        assertEquals("st-1", stream.sessionId)
        assertEquals("task-1", stream.taskId)
        assertNull(stream.offAudio)
        assertEquals(1, stream.segments.size)
        val seg: FanqieAudioStreamSegment = stream.segments.single()
        assertEquals(1, seg.partNo)
        assertEquals(3200L, seg.durationMs)
        assertEquals(2, seg.paraIndex)
        assertTrue(seg.hasParaIndex)
        assertEquals("落雪了。", seg.text)

        val offStream = CoreJson.decodeFromString(
            FanqieAudioStream.serializer(),
            """{"sessionId":"st-2","bookId":"720001","itemId":"9001","toneId":80,"toneTitle":"多角色升级版","offAudio":{"sessionId":"st-2","bookId":"720001","itemId":"9001","toneId":80,"toneTitle":"多角色升级版","streamUrl":"http://127.0.0.1:43210/s/off","durationMs":60000},"segments":null,"isEnd":true}""",
        )
        assertEquals("http://127.0.0.1:43210/s/off", offStream.offAudio?.streamUrl)
        assertTrue(offStream.segments.isEmpty())
        assertTrue(offStream.isEnd)
    }

    /** f6c3e3d4: a YouTube search section offers its 筛选 in filters (omitempty), the search's filter parameter picks. */
    @Test
    fun searchSectionFiltersContract() {
        val section = CoreJson.decodeFromString(
            SearchSection.serializer(),
            """{"source":"youtube","label":"YouTube","items":[],"nextCursor":"c2","filters":[
                {"key":"upload","label":"上传时间","options":[{"value":"","label":"不限时间"},{"value":"today","label":"今天"}]},
                {"key":"sort","label":"排序","options":[{"value":"","label":"相关性"},{"value":"views","label":"播放量"}]},
                {"key":"type","label":"类型","options":[{"value":"","label":"全部"},{"value":"shorts","label":"Shorts"},{"value":"live","label":"直播"}]}
            ]}""",
        )
        assertEquals(listOf("upload", "sort", "type"), section.filters.map { it.key })
        assertEquals(FilterOption("shorts", "Shorts"), section.filters[2].options[1])
        val unfiltered = CoreJson.decodeFromString(SearchSection.serializer(), """{"source":"bili","label":"B站","items":[]}""")
        assertTrue("filters are omitted by modes without them", unfiltered.filters.isEmpty())
        assertEquals("type=shorts&sort=views", CoreClient.encodeFilter(mapOf("type" to "shorts", "sort" to "views", "upload" to "")))
    }

    /** 071aafe9: PlaySession.skipSegments (omitempty) carries SponsorBlock's segments, each a SkipSegment. */
    @Test
    fun playSessionSkipSegmentsContract() {
        val session = CoreJson.decodeFromString(
            PlaySession.serializer(),
            """{"sessionId":"p1","source":"youtube","id":"dQw4w9WgXcQ","streamUrl":"http://127.0.0.1/v","skipSegments":[
                {"id":"uuid-1","category":"sponsor","action":"skip","startSec":61.25,"endSec":90.5},
                {"id":"uuid-2","category":"poi_highlight","action":"poi","startSec":120,"endSec":120}
            ]}""",
        )
        assertEquals(SkipSegment("uuid-1", "sponsor", "skip", 61.25, 90.5), session.skipSegments[0])
        assertEquals("poi", session.skipSegments[1].action)
        assertEquals(session, CoreJson.decodeFromString(PlaySession.serializer(), CoreJson.encodeToString(PlaySession.serializer(), session)))
        val none = CoreJson.decodeFromString(PlaySession.serializer(), """{"sessionId":"p2","source":"bili","id":"BV1","streamUrl":"http://127.0.0.1/v"}""")
        assertTrue("omitted for sources without them, and for a live stream", none.skipSegments.isEmpty())
    }

    @Test
    fun collectFoldersContractModels() {
        val list = CoreJson.decodeFromString(
            CollectFoldersResponse.serializer(),
            """{"folders":[{"id":"WL","title":"稍后观看","private":true,"contains":true},{"id":"PL123","title":"技术分享","private":false,"contains":false}]}""",
        )
        assertEquals(2, list.folders.size)
        assertEquals(CollectFolder(id = "WL", title = "稍后观看", private = true, contains = true), list.folders[0])
        assertEquals(CollectFolder(id = "PL123", title = "技术分享", private = false, contains = false), list.folders[1])

        val create = CollectFolderCreate(title = "稍后再学", private = true, id = "dQw4w9WgXcQ")
        val encoded = CoreJson.encodeToString(CollectFolderCreate.serializer(), create)
        assertEquals(create, CoreJson.decodeFromString(CollectFolderCreate.serializer(), encoded))
    }

    @Test
    fun comicChapterAndSourcesFixtures() {
        assertEquals("comic", CAP_COMIC)
        assertEquals("comic_sources", CAP_COMIC_SOURCES)

        val chapter: ComicChapter = fixture("comicChapter", ComicChapter.serializer())
        assertEquals("jm::422866", chapter.bookId)
        assertEquals("示例漫画", chapter.bookTitle)
        assertEquals("ep-2", chapter.chapterId)
        assertEquals("第2话", chapter.title)
        assertEquals(1 to 12, chapter.index to chapter.total)
        assertEquals("ep-1" to "ep-3", chapter.prevId to chapter.nextId)
        assertEquals(3, chapter.pageIndex)
        val page: ComicPage = chapter.pages.single()
        assertEquals(0, page.index)
        assertEquals(800 to 1200, page.width to page.height)
        assertTrue(page.url.contains("/api/v1/modes/comic/comic/image?"))
        assertTrue(page.url.contains("token=abc"))

        val sourcesPayload: ComicSourcesPayload = fixture("comicSources", ComicSourcesPayload.serializer())
        val repo: ComicRepoSubscription = sourcesPayload.repos.single()
        assertEquals("https://example.com/venera-configs/index.json", repo.url)
        assertEquals("example/venera-configs", repo.name)
        assertEquals("2026-12-03T18:00:00Z", repo.updatedAt)
        val repoSource: ComicRepoSource = repo.sources.single()
        assertEquals("jm", repoSource.key)
        assertEquals("jm.js", repoSource.fileName)
        assertEquals("1.0.0", repoSource.version)

        val src: ComicSourceMeta = sourcesPayload.sources.single()
        assertEquals("jm", src.key)
        assertEquals("示例漫源", src.name)
        assertEquals("https://jm.example.com", src.siteUrl)
        assertEquals("custom", src.networkMode)
        assertEquals("http://127.0.0.1:7890", src.proxyUrl)
        assertTrue(src.enabled)
        assertFalse(src.allowLocal)
        assertTrue(src.hasAccount && src.hasAccountLogin && src.hasExplore && src.hasCategory && src.hasSearch)
        val field: ComicSettingField = src.settingsSchema.single()
        assertEquals("quality", field.key)
        assertEquals("select", field.type)
        val opt: ComicSettingOption = field.options.single()
        assertEquals("hd" to "高清", opt.value to opt.text)
        assertEquals("hd", field.default?.jsonPrimitive?.content)
        assertEquals("hd", src.settings["quality"]?.jsonPrimitive?.content)
        assertEquals(listOf("推荐"), src.exploreTabs.map { it.title })

        val promptsPayload: ComicPromptsPayload = fixture("comicPrompts", ComicPromptsPayload.serializer())
        assertEquals(2, promptsPayload.prompts.size)
        val inputPrompt: ComicPromptRequest = promptsPayload.prompts[0]
        assertEquals("prompt-1", inputPrompt.id)
        assertEquals("jm", inputPrompt.sourceKey)
        assertEquals("示例漫源", inputPrompt.sourceName)
        assertEquals("input", inputPrompt.kind)
        assertEquals("请输入验证码", inputPrompt.title)
        assertEquals("验证码错误，请重试", inputPrompt.message)
        assertTrue(inputPrompt.imageDataUrl.startsWith("data:image/png;base64,"))
        assertEquals("2026-12-03T18:00:00Z", inputPrompt.createdAt)
        val selectPrompt: ComicPromptRequest = promptsPayload.prompts[1]
        assertEquals("prompt-2", selectPrompt.id)
        assertEquals("select", selectPrompt.kind)
        assertEquals("选择线路", selectPrompt.title)
        assertEquals(listOf("主线路", "备用线路"), selectPrompt.options)
        assertEquals(1, selectPrompt.initialIndex)
        val notice: ComicPromptNotice = promptsPayload.notices.single()
        assertEquals("notice-1", notice.id)
        assertEquals("jm", notice.sourceKey)
        assertEquals("提示", notice.title)
        assertEquals("登录成功", notice.message)

        val promptReply: ComicPromptReply = fixture("comicPromptReply", ComicPromptReply.serializer())
        assertFalse(promptReply.cancelled)
        assertEquals("ABCD", promptReply.value)
        assertEquals(1, promptReply.index)
        assertEquals(promptReply, CoreJson.decodeFromString(ComicPromptReply.serializer(), CoreJson.encodeToString(ComicPromptReply.serializer(), promptReply)))

        // Verify comic request & shelf wire models referenced by CoreClient.
        val progress = ComicProgress(
            bookId = "jm::422866",
            chapterId = "ep-2",
            chapterTitle = "第2话",
            chapterIndex = 1,
            pageIndex = 5,
            totalPages = 20,
            scrollFraction = 0.25,
        )
        assertEquals(progress, CoreJson.decodeFromString(ComicProgress.serializer(), CoreJson.encodeToString(ComicProgress.serializer(), progress)))

        val repoReq = ComicRepoUrlRequest("https://example.com/index.json")
        assertEquals(repoReq, CoreJson.decodeFromString(ComicRepoUrlRequest.serializer(), CoreJson.encodeToString(ComicRepoUrlRequest.serializer(), repoReq)))

        val installReq = ComicInstallSourceRequest(url = "https://example.com/jm.js", repoUrl = repo.url, allowLocal = true)
        assertEquals(installReq, CoreJson.decodeFromString(ComicInstallSourceRequest.serializer(), CoreJson.encodeToString(ComicInstallSourceRequest.serializer(), installReq)))

        val updateReq = ComicUpdateSourceRequest(
            enabled = false,
            allowLocal = null,
            networkMode = "custom",
            proxyUrl = "http://127.0.0.1:7890",
            settings = mapOf("quality" to JsonPrimitive("sd")),
        )
        val updateJson = CoreJson.parseToJsonElement(CoreJson.encodeToString(ComicUpdateSourceRequest.serializer(), updateReq)).jsonObject
        assertFalse("null allowLocal is omitted", "allowLocal" in updateJson)
        assertEquals("false", updateJson["enabled"]!!.jsonPrimitive.content)
        assertEquals("custom", updateJson["networkMode"]!!.jsonPrimitive.content)
        assertEquals("http://127.0.0.1:7890", updateJson["proxyUrl"]!!.jsonPrimitive.content)

        val authReq = ComicSourceAuthRequest(
            action = "webview",
            cookie = "cf_clearance=abc",
            url = "https://jm.example.com/login",
            userAgent = "Mozilla/5.0 Test",
        )
        assertEquals(authReq, CoreJson.decodeFromString(ComicSourceAuthRequest.serializer(), CoreJson.encodeToString(ComicSourceAuthRequest.serializer(), authReq)))
        val authRes = CoreJson.decodeFromString(ComicSourceAuthResult.serializer(), """{"ok":true,"signedIn":true,"message":"登录成功"}""")
        assertTrue(authRes.ok && authRes.signedIn)
        assertEquals("登录成功", authRes.message)

        val shelf = CoreJson.decodeFromString(
            ComicShelfPayload.serializer(),
            """{"items":[{"sourceKey":"jm","comicId":"422866","title":"示例漫画","lastChapterId":"ep-2","lastChapterIndex":1,"lastPageIndex":4,"totalChapters":12,"hasUpdate":true}]}""",
        )
        val shelfItem: ComicShelfItem = shelf.items.single()
        assertEquals("jm" to "422866", shelfItem.sourceKey to shelfItem.comicId)
        assertTrue(shelfItem.hasUpdate)
    }

    @Test
    fun pluginSettingsContract() {
        assertEquals("settings", CAP_SETTINGS)
        assertEquals("play_progress", CAP_PLAY_PROGRESS)

        val schema: PluginSettingsWire = fixture("pluginSettings", PluginSettingsWire.serializer())
        assertEquals("Emby 服务器设置", schema.title)
        assertEquals("已连接 · Home Emby (alice)", schema.status)
        assertEquals("ok", schema.statusTone)
        val section: PluginSettingsSectionWire = schema.sections.single()
        assertEquals("connection", section.id)
        assertEquals("连接设置", section.title)
        assertEquals(6, section.fields.size)

        val textField: PluginSettingFieldWire = section.fields[0]
        assertEquals("server_url", textField.key)
        assertEquals("text", textField.kind)
        assertEquals("http://192.168.1.50:8096", textField.value)

        val passwordField: PluginSettingFieldWire = section.fields[1]
        assertEquals("password", passwordField.key)
        assertEquals("password", passwordField.kind)
        assertEquals("", passwordField.value)
        assertTrue(passwordField.hasSecret)
        assertEquals("已保存", passwordField.badge)

        val toggleField: PluginSettingFieldWire = section.fields[2]
        assertEquals("toggle", toggleField.kind)
        assertTrue(toggleField.boolValue)
        assertEquals("toggle_direct_play", toggleField.actionId)

        val selectField: PluginSettingFieldWire = section.fields[3]
        assertEquals("select", selectField.kind)
        assertEquals("20m", selectField.value)
        assertEquals(listOf("auto", "20m"), selectField.options.map { it.value })

        val buttonField: PluginSettingFieldWire = section.fields[4]
        assertEquals("button", buttonField.kind)
        assertEquals("save_server", buttonField.actionId)
        assertEquals("连接并保存", buttonField.buttonLabel)

        val listField: PluginSettingFieldWire = section.fields[5]
        assertEquals("list", listField.kind)
        val listItem: PluginSettingListItemWire = listField.items.single()
        assertEquals("srv-1", listItem.id)
        assertEquals("Home Emby", listItem.title)
        assertEquals("当前", listItem.badge)
        assertTrue(listItem.enabled && listItem.hasToggle && listItem.removable)

        val actionReq: PluginSettingActionRequest = fixture("pluginSettingActionRequest", PluginSettingActionRequest.serializer())
        assertEquals("save_server", actionReq.actionId)
        assertEquals("alice", actionReq.payload["username"])
        assertEquals(
            fixtures["pluginSettingActionRequest"],
            CoreJson.parseToJsonElement(CoreJson.encodeToString(PluginSettingActionRequest.serializer(), actionReq)),
        )

        val actionRes: PluginSettingActionResultWire = fixture("pluginSettingActionResult", PluginSettingActionResultWire.serializer())
        assertEquals("已连接并保存服务器", actionRes.message)
        assertTrue(actionRes.reload)
        assertEquals("Emby 服务器设置", actionRes.schema?.title)

        val ev = CoreEvent.parse("""{"type":"plugin.settings_updated","payload":{"mode":"emby","reload":true}}""")
        assertEquals(CoreEvent.PluginSettingsUpdated(Mode.of("emby"), reload = true), ev)
    }

    @Test
    fun douyinShareContract() {
        val friendsResp: DouyinShareFriends = fixture("douyinShareFriends", DouyinShareFriends.serializer())
        assertEquals(2, friendsResp.friends.size)
        val friend: DouyinShareFriend = friendsResp.friends[0]
        assertEquals("sec-alice", friend.id)
        assertEquals("1001", friend.uid)
        assertEquals("阿明", friend.name)
        assertEquals("小明同学", friend.nickname)
        assertFalse(friend.group)
        assertEquals("u|sec-alice", friend.cacheKey)
        val group: DouyinShareFriend = friendsResp.friends[1]
        assertEquals("558899", group.id)
        assertEquals("家人群", group.name)
        assertTrue(group.group)
        assertEquals("g|558899", group.cacheKey)

        val shareReq: DouyinShareRequest = fixture("douyinShareRequest", DouyinShareRequest.serializer())
        assertEquals("7345678901234567890", shareReq.videoId)
        assertEquals("sec-alice", shareReq.targetId)
        assertEquals("阿明", shareReq.name)
        assertEquals("https://p3.douyinpic.com/aweme-avatar/a1.jpg", shareReq.avatar)
        assertEquals("快看这个视频", shareReq.note)
        assertFalse(shareReq.group)

        val shareRes: DouyinShareResult = fixture("douyinShareResult", DouyinShareResult.serializer())
        assertTrue(shareRes.ok)
        assertFalse(shareRes.unconfirmed)
        assertEquals("", shareRes.noteError)
        assertEquals("", shareRes.message)
    }
}
