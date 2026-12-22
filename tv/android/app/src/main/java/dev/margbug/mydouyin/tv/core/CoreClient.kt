package dev.margbug.mydouyin.tv.core

import android.os.Build
import java.io.IOException
import java.net.Proxy
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.channelFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.serializer
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

// Pre-N TV decoders fall behind on 1080p HEVC whatever the SoC (Amlogic #734, HiSilicon #735).
internal val legacyHevcDecoder: Boolean
    get() = Build.VERSION.SDK_INT <= Build.VERSION_CODES.M

internal val legacyAmlogic: Boolean
    get() = legacyHevcDecoder && Build.HARDWARE.equals("amlogic", ignoreCase = true)

/** A non-2xx reply from the core, carrying the contract's error body (§4). */
class CoreException(val status: Int, val detail: ErrorDetail) :
    IOException(detail.message.ifEmpty { "HTTP $status" })

/**
 * One cookie for `POST /auth/{mode}/import`; [expires] is Unix seconds, 0 for a session cookie.
 * Unset attributes are left out, so a name/value cookie goes out exactly as before.
 */
@Serializable
internal class WebAuthCookie(
    val name: String,
    val value: String,
    val localWeb: Boolean? = null,
    val domain: String? = null,
    val path: String? = null,
    val expires: Long? = null,
    val secure: Boolean? = null,
    val httpOnly: Boolean? = null,
)

/**
 * Typed client for the Go core's loopback API (routes verified by internal/core/contract_test.go).
 * Every `/api/v1` request carries `Authorization: Bearer <token>`.
 */
class CoreClient(
    val endpoint: CoreEndpoint,
    http: OkHttpClient = defaultHttp(),
    private val reconnectDelayMs: (attempt: Int) -> Long = { attempt -> (1000L shl attempt.coerceAtMost(4)).coerceAtMost(15_000L) },
) {
    private val api: HttpUrl = endpoint.apiBaseUrl.trimEnd('/').toHttpUrl()

    /** The quality cap [play] asks for when a request names no quality: 0 for none (#875). */
    @Volatile var playMaxHeight: () -> Int = { 0 }

    /**
     * OkHttp client that signs every request to the core's own host:port. It only talks to the core on
     * loopback, so it skips the system proxy (a Wi-Fi or VPN proxy cannot reach this device's 127.0.0.1).
     */
    val http: OkHttpClient = http.newBuilder()
        .proxy(Proxy.NO_PROXY)
        .addInterceptor { chain ->
            val req = chain.request()
            if (isCoreUrl(req.url) && req.header("Authorization") == null) {
                chain.proceed(req.newBuilder().header("Authorization", "Bearer ${endpoint.token}").build())
            } else {
                chain.proceed(req)
            }
        }
        .build()

    private val authImportHttp by lazy {
        this.http.newBuilder().followRedirects(false).build()
    }

    fun isCoreUrl(url: HttpUrl): Boolean = url.host == api.host && url.port == api.port

    /** URL of the core's image proxy for a remote cover (handles Referer, overseas proxy and HEIC). */
    fun imageUrl(url: String, source: Mode): String {
        val parsed = url.toHttpUrlOrNullSafe() ?: return url
        if (isCoreUrl(parsed)) return url
        return v1("image").addQueryParameter("url", url).addQueryParameter("source", source.id).build().toString()
    }

    /**
     * The bridge check and the update check skip the dispatcher's queue and give up on their own (#1062): they
     * answer even while slow calls fill every slot on the core's host, and never stay 检测中… / 检查中….
     * `this.http`: a bare `http` here is the constructor's unsigned client, which the core refuses with 「token 无效」
     * (#1103, #1123).
     */
    private val healthHttp by lazy { this.http.newBuilder().callTimeout(HEALTH_TIMEOUT_S, TimeUnit.SECONDS).build() }
    private val updateHttp by lazy { this.http.newBuilder().callTimeout(UPDATE_TIMEOUT_S, TimeUnit.SECONDS).build() }
    private val comicLongHttp by lazy { this.http.newBuilder().readTimeout(COMIC_INTERACTIVE_TIMEOUT_S, TimeUnit.SECONDS).build() }

    /**
     * 重置内核连接: drops the calls still waiting for a slot and the idle sockets, so the next calls start on fresh
     * connections. Calls under way, a playing stream's among them, run on to their own timeouts.
     */
    fun resetConnections() {
        http.dispatcher.queuedCalls().forEach { it.cancel() }
        http.connectionPool.evictAll()
    }

    // --- modes & browsing ---

    private val clientDiagEvents = ArrayDeque<String>()

    private fun recordClientDiag(method: String, url: HttpUrl, error: Throwable) {
        val action = diagActionFor(method, url.encodedPath) ?: return
        val detail = when (error) {
            is CoreException -> "[${error.status}] ${error.detail.code.ifBlank { "error" }}: ${error.detail.message}"
            else -> "${error.javaClass.simpleName}: ${error.message.orEmpty()}"
        }
        val clean = sanitizeDiag(detail)
        val time = SimpleDateFormat("MM-dd HH:mm:ss", Locale.ROOT).format(Date())
        synchronized(clientDiagEvents) {
            if (clientDiagEvents.size >= CLIENT_DIAG_MAX) clientDiagEvents.removeFirst()
            clientDiagEvents.addLast("$time  $action $clean")
        }
    }

    /** Recent sanitized error/routing events from both the Go core and this client (#864). */
    suspend fun recentDiagnosticEvents(): List<String> {
        val coreLines = runCatching {
            val obj = get<JsonObject>(v1("diagnostics", "events"))
            val arr = obj["events"] as? JsonArray ?: return@runCatching emptyList()
            arr.mapNotNull { elem ->
                val item = runCatching { elem.jsonObject }.getOrNull() ?: return@mapNotNull null
                val time = item["time"]?.jsonPrimitive?.contentOrNull.orEmpty()
                val action = item["action"]?.jsonPrimitive?.contentOrNull.orEmpty()
                if (action.isEmpty()) return@mapNotNull null
                val status = item["status"]?.jsonPrimitive?.intOrNull ?: 0
                val code = item["code"]?.jsonPrimitive?.contentOrNull.orEmpty()
                val summary = item["summary"]?.jsonPrimitive?.contentOrNull.orEmpty()
                buildString {
                    if (time.isNotEmpty()) append("$time  ")
                    append(action)
                    if (status > 0) append(" [$status]")
                    if (code.isNotEmpty()) append(" $code")
                    if (summary.isNotEmpty()) append(": ${sanitizeDiag(summary)}")
                }
            }
        }.getOrDefault(emptyList())
        val clientLines = synchronized(clientDiagEvents) { clientDiagEvents.toList() }
        if (coreLines.isEmpty()) return clientLines
        val seen = LinkedHashSet<String>(coreLines.size + clientLines.size)
        seen.addAll(coreLines)
        for (line in clientLines) {
            // Avoid duplicating a CoreException the core already recorded with the same action and summary.
            val sig = line.substringAfter("  ", line)
            if (coreLines.none { it.substringAfter("  ", it) == sig }) seen.add(line)
        }
        return seen.toList().takeLast(CLIENT_DIAG_MAX)
    }

    suspend fun health(): Health = getNow(v1("health"), healthHttp)

    suspend fun uploadDiagnosticsSnapshot(snapshot: DiagnosticsSnapshot) {
        post<DiagnosticsSnapshot, Unit>(v1("diagnostics", "snapshot"), snapshot)
    }

    // --- app update (#304) ---

    /** Request only the running ABI. The core falls back to universal without switching bitness. */
    suspend fun checkUpdate(abis: List<String>): TvUpdate =
        getNow(v1("update").addQueryParameter("abis", abis.joinToString(",")), updateHttp)
    suspend fun startUpdateDownload(asset: String): TvDownload = post(v1("update", "download"), mapOf("asset" to asset))
    suspend fun updateDownload(): TvDownload = get(v1("update", "download"))
    suspend fun cancelUpdateDownload(): TvDownload = send("DELETE", v1("update", "download"))

    suspend fun modes(): List<ModeInfo> = get<ModesResponse>(v1("modes")).modes
    suspend fun channels(mode: Mode): List<ChannelTab> = get<ChannelsResponse>(v1("modes", mode.id, "channels")).channels

    /** Every tab [mode] has, hidden ones too (#753). */
    suspend fun allChannels(mode: Mode): List<ChannelTab> = get<ChannelsResponse>(v1("modes", mode.id, "channels")).all

    /** 抖音私信 (#703); [refresh] reads the inbox again rather than the last read's. */
    suspend fun dmInbox(refresh: Boolean): DmInbox =
        get(v1("douyin", "dms").apply { if (refresh) addQueryParameter("refresh", "1") })

    /** Conversation [id]'s messages; reading them marks it read. */
    suspend fun dmThread(id: String, refresh: Boolean): DmThread =
        get(v1("douyin", "dms", id).apply { if (refresh) addQueryParameter("refresh", "1") })

    /** Friends and group chats Douyin's share panel offers (#1340). */
    suspend fun douyinShareFriends(): List<DouyinShareFriend> =
        get<DouyinShareFriends>(v1("douyin", "share", "friends")).friends

    /** Sends a Douyin video or live room share card to a friend or group chat (#1340). */
    suspend fun shareDouyinVideo(request: DouyinShareRequest): DouyinShareResult =
        post(v1("douyin", "share"), request)

    suspend fun feed(mode: Mode, channel: String, cursor: String = "", filter: Map<String, String> = emptyMap()): FeedPage =
        get(
            v1("modes", mode.id, "feed")
                .addQueryParameter("channel", channel)
                .addQueryParameter("cursor", cursor)
                .addQueryParameter("filter", encodeFilter(filter)),
        )

    suspend fun detail(card: MediaCard, refresh: Boolean = false): Detail =
        get(
            v1("modes", card.source.id, "detail")
                .addQueryParameter("id", card.id)
                .addQueryParameter("siteKey", card.extra["siteKey"]?.let { (it as? kotlinx.serialization.json.JsonPrimitive)?.content } ?: "")
                .addQueryParameter("extra", if (card.extra.isEmpty()) "" else card.extra.toString())
                .apply { if (refresh) addQueryParameter("refresh", "1") },
        )

    /** With a [replyId], one page of the replies under that comment. */
    suspend fun comments(mode: Mode, id: String, cursor: String = "", replyId: String = ""): CommentPage {
        val url = v1("modes", mode.id, "comments").addQueryParameter("id", id).addQueryParameter("cursor", cursor)
        if (replyId.isNotEmpty()) url.addQueryParameter("replyId", replyId)
        return get(url)
    }

    /** Posts a comment on [id], or a reply under comment [replyId]; returns the comment as the site shows it. */
    suspend fun postComment(mode: Mode, id: String, text: String, replyId: String? = null, replyToReplyId: String? = null): Comment =
        post(v1("modes", mode.id, "comments"), CommentPostRequest(id, text, replyId, replyToReplyId))

    suspend fun likeComment(mode: Mode, id: String, commentId: String, like: Boolean): CommentLikeResult =
        post(v1("modes", mode.id, "comments", "like"), CommentLikeRequest(id, commentId, like))

    suspend fun emotes(mode: Mode): EmotePanel = get(v1("modes", mode.id, "emotes"))

    /** One page of second-level replies under [replyId]; items carry replyTo when they answer a sub-reply. */
    suspend fun commentReplies(mode: Mode, id: String, replyId: String, cursor: String = ""): CommentPage =
        get(
            v1("modes", mode.id, "comments").addQueryParameter("id", id)
                .addQueryParameter("replyId", replyId).addQueryParameter("cursor", cursor),
        )

    // --- search ---

    /** [filter] picks among a single-mode section's [SearchSection.filters]; empty searches unfiltered. */
    suspend fun search(query: String, mode: Mode?, cursor: String = "", filter: Map<String, String> = emptyMap()): SearchResponse =
        get(
            v1("search").addQueryParameter("q", query)
                .addQueryParameter("mode", mode?.id ?: "all")
                .addQueryParameter("cursor", cursor)
                .apply { encodeFilter(filter).takeIf { it.isNotEmpty() }?.let { addQueryParameter("filter", it) } },
        )

    suspend fun suggest(query: String, mode: Mode): SuggestResponse =
        get(v1("search", "suggest").addQueryParameter("q", query).addQueryParameter("mode", mode.id))

    /** Deletes one recent query, or all of them when [query] is empty. */
    suspend fun deleteRecent(query: String = "") {
        send<Unit>("DELETE", v1("search", "recent").addQueryParameter("q", query))
    }

    /** Asks a plugin declaring `ai_search` in plain words; answers once the plugin has finished. */
    suspend fun aiSearch(mode: Mode, prompt: String): AISearchResponse =
        post(v1("modes", mode.id, "ai_search"), AISearchRequest(prompt))

    // --- plugins ---

    suspend fun pluginMarket(): List<PluginMarketItem> = get<PluginMarketResponse>(v1("plugins", "market")).plugins

    /** Installs the market's plugin [id], or updates it when installed. */
    suspend fun installPlugin(id: String) { post<Map<String, String>, Unit>(v1("plugins", "market", id, "install"), emptyMap()) }
    suspend fun uninstallPlugin(id: String) { send<Unit>("DELETE", v1("plugins", id)) }

    suspend fun pluginSettings(mode: Mode): PluginSettingsWire =
        get(v1("modes", mode.id, "settings"))

    suspend fun pluginSettingAction(
        mode: Mode,
        actionId: String,
        payload: Map<String, String> = emptyMap(),
    ): PluginSettingActionResultWire =
        post(v1("modes", mode.id, "settings", "action"), PluginSettingActionRequest(actionId, payload))

    // --- playback ---

    suspend fun play(request: PlayRequest): PlaySession {
        val cap = if (request.quality.isEmpty() && request.maxHeight == null) playMaxHeight() else 0
        val capped = if (cap > 0) request.copy(maxHeight = cap) else request
        val body = if (capped.source == Mode.HONGGUO && legacyHevcDecoder) {
            capped.copy(extra = JsonObject(capped.extra + ("legacyHevc" to JsonPrimitive(true))))
        } else capped
        val call = http.newCall(Request.Builder().url(v1("play").build()).post(json(body)).build())
        // Cancelling stops the core resolving. A session it already answered with is closed here when the
        // caller is gone: dropped, it held one of the core's few session slots open.
        return suspendCancellableCoroutine { cont ->
            call.enqueue(object : Callback {
                override fun onResponse(call: Call, response: Response) {
                    val session = try {
                        decode(PlaySession.serializer(), response.use(::textOrThrow))
                    } catch (e: Exception) {
                        return cont.resumeWithException(e)
                    }
                    cont.resume(session) { _, orphan, _ -> closePlayLater(orphan.sessionId) }
                }
                override fun onFailure(call: Call, e: IOException) { cont.resumeWithException(e) }
            })
            cont.invokeOnCancellation { runCatching { call.cancel() } }
        }
    }

    private fun closePlayLater(sessionId: String) {
        if (sessionId.isBlank()) return
        http.newCall(Request.Builder().url(v1("play", sessionId).build()).delete().build()).enqueue(object : Callback {
            override fun onResponse(call: Call, response: Response) = response.close()
            override fun onFailure(call: Call, e: IOException) {}
        })
    }
    suspend fun closePlay(sessionId: String) {
        if (sessionId.isBlank()) return
        send<Unit>("DELETE", v1("play", sessionId))
    }
    suspend fun reportProgress(report: ProgressReport) { post<ProgressReport, Unit>(v1("play", "progress"), report) }
    suspend fun interact(request: InteractRequest): PlayActions = post(v1("play", "interact"), request)

    /** The folders video [id] can be collected into in [mode], each saying whether it holds it (#758). */
    suspend fun collectFolders(mode: Mode, id: String): List<CollectFolder> =
        get<CollectFoldersResponse>(v1("modes", mode.id, "folders").addQueryParameter("id", id)).folders

    /** Makes a folder in [mode], holding [request]'s video when it names one (#758). */
    suspend fun createCollectFolder(mode: Mode, request: CollectFolderCreate): CollectFolder =
        post(v1("modes", mode.id, "folders"), request)

    /** Fetches one danmaku segment; [endpoint] is the session's relative or absolute endpoint. */
    suspend fun danmaku(endpoint: String, segment: Int): List<DanmakuItem> {
        val url = resolve(endpoint).newBuilder().setQueryParameter("seg", segment.toString())
        return get<DanmakuPage>(url).items
    }

    /** Fetches a session's seek preview frames from its [PlaySession.seekPreviewEndpoint] (#861). */
    suspend fun seekPreview(endpoint: String): SeekPreview = get(resolve(endpoint).newBuilder())

    suspend fun subtitleText(url: String): String = text(resolve(url))

    /** Sends [text] to the Douyin live room [id]; returns the line Douyin took, for the room's chat (#864). */
    suspend fun sendLiveComment(source: Mode, id: String, text: String): DanmakuItem {
        val result: LiveCommentResult = post(v1("live", "comment"), LiveCommentRequest(source, id, text))
        return result.item
    }

    /** Opens a live danmaku stream; the caller closes the returned socket. */
    fun danmakuSocket(wsEndpoint: String, listener: WebSocketListener): WebSocket =
        http.newWebSocket(Request.Builder().url(resolve(wsEndpoint)).build(), listener)

    // --- offline downloads ---

    suspend fun downloads(): List<DownloadItem> = get<DownloadsResponse>(v1("downloads")).items
    suspend fun enqueueDownload(req: DownloadRequest): DownloadItem = post(v1("downloads"), req)
    suspend fun cancelDownload(id: String): DownloadItem = post(v1("downloads", id, "cancel"), emptyMap<String, String>())
    suspend fun retryDownload(id: String): DownloadItem = post(v1("downloads", id, "retry"), emptyMap<String, String>())

    /** Removes the job and its files. */
    suspend fun deleteDownload(id: String) { send<Unit>("DELETE", v1("downloads", id)) }

    /** A completed progressive download's file, with the token in the query for players that send no header. */
    fun downloadFileUrl(id: String): String =
        v1("downloads", id, "file").addQueryParameter("token", endpoint.token).build().toString()

    // --- hub history ---

    /** The newest [limit] records, as many as the core's own default (#1116), of [mode] alone when given (#1117). */
    suspend fun history(limit: Int = 500, mode: Mode? = null): HistoryResponse =
        get<HistoryResponse>(
            v1("hub", "history").addQueryParameter("limit", limit.toString())
                .apply { if (mode != null) addQueryParameter("mode", mode.id) },
        )

    suspend fun deleteHistory(source: Mode, id: String) {
        send<Unit>("DELETE", v1("hub", "history").addQueryParameter("source", source.id).addQueryParameter("id", id))
    }

    /** Forgets every record of [source] on this device (YouTube's account history stays, #758). */
    suspend fun clearHistory(source: Mode) {
        send<Unit>("DELETE", v1("hub", "history").addQueryParameter("source", source.id))
    }

    // --- MyTV sources, disks, live ---

    suspend fun tvboxSources(): TvboxSources = get(v1("tvbox", "sources"))
    suspend fun addSource(request: AddSourceRequest): AddSourceResult = post(v1("tvbox", "sources"), request)
    suspend fun deleteSource(id: String, kind: String) {
        send<Unit>("DELETE", v1("tvbox", "sources", id).addQueryParameter("kind", kind))
    }
    suspend fun activateSource(id: String) { post<Map<String, String>, Unit>(v1("tvbox", "sources", id, "activate"), emptyMap()) }
    suspend fun diskList(sourceId: String, path: String): List<DiskEntry> =
        get<DiskListing>(v1("tvbox", "disk", "list").addQueryParameter("sourceId", sourceId).addQueryParameter("path", path)).entries
    suspend fun liveGroups(): List<LiveGroup> = get<LiveGroups>(v1("tvbox", "live", "groups")).groups

    /** An empty [item] is where the book was left, else its first chapter. Literal
     * segments keep TestCoreRoutesCoverKotlinClientPaths able to see both families. */
    suspend fun readChapter(book: String, item: String = "", source: Mode = Mode.FANQIE, refresh: Boolean = false): ReadChapter =
        get(
            v1("modes", source.id, "chapter")
                .addQueryParameter("book", book)
                .addQueryParameter("item", item)
                .apply { if (refresh) addQueryParameter("refresh", "1") },
        )

    suspend fun saveReadProgress(p: ReadProgress, source: Mode = Mode.FANQIE) {
        post<ReadProgress, Map<String, Boolean>>(v1("modes", source.id, "progress"), p)
    }
    suspend fun fanqieAudioTones(book: String): FanqieAudioTones =
        get(v1("fanqie", "audio", "tones").addQueryParameter("book", book))
    suspend fun fanqieAudioPlay(book: String, item: String, tone: Long = 0L): FanqieAudioPlay =
        get(
            v1("fanqie", "audio", "play")
                .addQueryParameter("book", book)
                .addQueryParameter("item", item)
                .apply { if (tone > 0L) addQueryParameter("tone", tone.toString()) },
        )
    suspend fun fanqieAudioStream(request: FanqieAudioStreamRequest): FanqieAudioStream =
        post(v1("fanqie", "audio", "stream"), request)

    // --- Comic (Plan C / Venera) ---

    suspend fun comicChapter(mode: Mode, bookId: String, chapterId: String = ""): ComicChapter =
        get(v1("modes", mode.id, "comic", "chapter").addQueryParameter("id", bookId).addQueryParameter("ep", chapterId))

    suspend fun saveComicProgress(mode: Mode, progress: ComicProgress) {
        post<ComicProgress, Map<String, Boolean>>(v1("modes", mode.id, "comic", "progress"), progress)
    }

    suspend fun comicSources(mode: Mode): ComicSourcesPayload =
        get(v1("modes", mode.id, "comic", "sources"))

    suspend fun addComicRepo(mode: Mode, url: String): ComicRepoSubscription =
        post(v1("modes", mode.id, "comic", "repos"), ComicRepoUrlRequest(url))

    suspend fun refreshComicRepo(mode: Mode, url: String): ComicRepoSubscription =
        post(v1("modes", mode.id, "comic", "repos", "refresh"), ComicRepoUrlRequest(url))

    suspend fun removeComicRepo(mode: Mode, url: String) {
        send<Unit>("DELETE", v1("modes", mode.id, "comic", "repos").addQueryParameter("url", url))
    }

    suspend fun installComicSource(
        mode: Mode,
        url: String = "",
        script: String = "",
        repoUrl: String = "",
        allowLocal: Boolean = false,
    ): ComicSourceMeta =
        post(v1("modes", mode.id, "comic", "sources"), ComicInstallSourceRequest(url, script, repoUrl, allowLocal))

    suspend fun updateComicSource(
        mode: Mode,
        key: String,
        enabled: Boolean? = null,
        allowLocal: Boolean? = null,
        networkMode: String? = null,
        proxyUrl: String? = null,
        settings: Map<String, JsonElement>? = null,
        callbackKey: String? = null,
    ): ComicSourceMeta =
        send(
            "PUT",
            v1("modes", mode.id, "comic", "sources", key),
            json(ComicUpdateSourceRequest(enabled, allowLocal, networkMode, proxyUrl, settings, callbackKey)),
            if (!callbackKey.isNullOrBlank()) comicLongHttp else http,
        )

    suspend fun removeComicSource(mode: Mode, key: String) {
        send<Unit>("DELETE", v1("modes", mode.id, "comic", "sources", key))
    }

    suspend fun authComicSource(
        mode: Mode,
        key: String,
        action: String,
        username: String = "",
        password: String = "",
        cookie: String = "",
        url: String = "",
        userAgent: String = "",
    ): ComicSourceAuthResult =
        post(
            v1("modes", mode.id, "comic", "sources", key, "auth"),
            ComicSourceAuthRequest(action, username, password, cookie, url, userAgent),
            if (action.equals("login", ignoreCase = true)) comicLongHttp else http,
        )

    suspend fun comicPrompts(mode: Mode, drain: Boolean = false): ComicPromptsPayload =
        get(v1("modes", mode.id, "comic", "prompts").apply { if (drain) addQueryParameter("drain", "1") })

    suspend fun respondComicPrompt(mode: Mode, id: String, reply: ComicPromptReply) {
        post<ComicPromptReply, Map<String, Boolean>>(v1("modes", mode.id, "comic", "prompts", id), reply)
    }

    suspend fun comicShelf(mode: Mode): List<ComicShelfItem> =
        get<ComicShelfPayload>(v1("modes", mode.id, "comic", "shelf")).items

    suspend fun checkComicShelfUpdates(mode: Mode): List<ComicShelfItem> =
        post<Map<String, String>, ComicShelfPayload>(v1("modes", mode.id, "comic", "shelf", "check-updates"), emptyMap()).items

    // --- Hongguo ---

    suspend fun deleteHongguoReservation(itemId: String, seriesId: String, online: Boolean) {
        send<Unit>(
            "DELETE",
            v1("hongguo", "reservations")
                .addQueryParameter("itemId", itemId)
                .addQueryParameter("seriesId", seriesId)
                .addQueryParameter("online", online.toString()),
        )
    }

    suspend fun syncHongguo() { post<Map<String, String>, Unit>(v1("hongguo", "sync"), emptyMap()) }

    // --- accounts ---

    suspend fun authStatus(): AuthStatus = get(v1("auth", "status"))
    suspend fun qrStart(mode: Mode): QrStart = post(v1("auth", mode.id, "qr", "start"), emptyMap<String, String>())
    suspend fun qrPoll(mode: Mode, sessionId: String): QrPoll =
        get(v1("auth", mode.id, "qr", "poll").addQueryParameter("sessionId", sessionId))

    internal suspend fun importAuth(mode: Mode, cookies: List<WebAuthCookie>): AuthModeStatus {
        val url = v1("auth", mode.id, "import").build()
        return decode(AuthModeStatus.serializer(), execute("POST", url, json(cookies), authImportHttp))
    }

    /** Imports pasted cookie text (a `Cookie:` header or exported JSON) for modes that parse it themselves. */
    suspend fun importAuthText(mode: Mode, text: String): AuthModeStatus {
        val url = v1("auth", mode.id, "import").build()
        return decode(AuthModeStatus.serializer(), execute("POST", url, text.toRequestBody(TEXT), authImportHttp))
    }

    suspend fun logout(mode: Mode) { post<Map<String, String>, Unit>(v1("auth", mode.id, "logout"), emptyMap()) }

    /** Tells the core the user passed the [VerifyChallenge] of a `need_verify` error. */
    suspend fun verified(mode: Mode) { post<Map<String, String>, Unit>(v1("auth", mode.id, "verified"), emptyMap()) }

    suspend fun accounts(mode: Mode): List<SavedAccount> = get<AccountsResponse>(v1("auth", mode.id, "accounts")).accounts
    suspend fun switchAccount(mode: Mode, id: String): List<SavedAccount> =
        post<Map<String, String>, AccountsResponse>(v1("auth", mode.id, "accounts", id, "switch"), emptyMap()).accounts
    suspend fun removeAccount(mode: Mode, id: String): List<SavedAccount> =
        send<AccountsResponse>("DELETE", v1("auth", mode.id, "accounts", id)).accounts

    // --- settings & native ---

    suspend fun settings(): TvSettings = get(v1("settings"))
    suspend fun saveSettings(settings: TvSettings): TvSettings = send("PUT", v1("settings"), json(settings))
    suspend fun reportProxy(proxyUrl: String) { post<ProxyUpdate, Unit>(v1("native", "proxy"), ProxyUpdate(proxyUrl)) }

    // --- companion ---

    suspend fun discoverCompanions(): List<CompanionPeer> = get<CompanionPeers>(v1("companion", "discover")).peers
    suspend fun pair(request: PairRequest): PairResult = post(v1("companion", "pair"), request)
    suspend fun companionStatus(): CompanionStatus = get(v1("companion", "status"))
    suspend fun companionSync(): CompanionSyncResult = post(v1("companion", "sync"), emptyMap<String, String>())
    suspend fun unpair() { send<Unit>("DELETE", v1("companion", "pair")) }
    suspend fun activateCompanion(peerId: String): ActivateCompanionResult =
        post(v1("companion", "activate"), ActivateCompanionRequest(peerId))
    suspend fun removeSavedCompanion(peerId: String) {
        send<Unit>("DELETE", v1("companion", "saved", peerId))
    }

    // --- WebDAV logins (#779) ---

    suspend fun webdav(): WebDavView = get(v1("webdav"))
    suspend fun saveWebDav(patch: WebDavPatch): WebDavView = send("PUT", v1("webdav"), json(patch))
    suspend fun webdavTest() { post<Map<String, String>, Unit>(v1("webdav", "test"), emptyMap()) }
    suspend fun webdavUpload(): WebDavResult = post(v1("webdav", "upload"), emptyMap<String, String>())
    suspend fun webdavRestore(): WebDavResult = post(v1("webdav", "restore"), emptyMap<String, String>())

    // --- events ---

    /**
     * `WS /api/v1/events` as a cold flow that reconnects with backoff until collection stops.
     * [onConnected] fires on every (re)connect so callers can refetch state they may have missed.
     */
    fun events(onConnected: () -> Unit = {}): Flow<CoreEvent> = channelFlow {
        var attempt = 0
        while (isActive) {
            val closed = CompletableDeferred<Unit>()
            val socket = http.newWebSocket(
                Request.Builder().url(v1("events").build()).build(),
                object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        attempt = 0
                        onConnected()
                    }
                    override fun onMessage(webSocket: WebSocket, text: String) {
                        trySend(CoreEvent.parse(text))
                    }
                    override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                        webSocket.close(1000, null)
                        closed.complete(Unit)
                    }
                    override fun onClosed(webSocket: WebSocket, code: Int, reason: String) { closed.complete(Unit) }
                    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) { closed.complete(Unit) }
                },
            )
            try {
                closed.await()
            } finally {
                socket.cancel()
            }
            delay(reconnectDelayMs(attempt++))
        }
    }

    /** Opens `WS /api/v1/native/bridge`. */
    fun bridgeSocket(listener: WebSocketListener): WebSocket =
        http.newWebSocket(Request.Builder().url(v1("native", "bridge").build()).build(), listener)

    // --- plumbing ---

    private fun v1(vararg segments: String): HttpUrl.Builder =
        api.newBuilder().addPathSegments("api/v1").apply { segments.forEach { addPathSegment(it) } }

    private fun resolve(pathOrUrl: String): HttpUrl =
        api.resolve(pathOrUrl) ?: throw IOException("bad core url: $pathOrUrl")

    private suspend inline fun <reified T> get(url: HttpUrl.Builder): T = send("GET", url)

    /** A GET run on its own thread, outside the dispatcher's per-host limit. */
    private suspend inline fun <reified T> getNow(url: HttpUrl.Builder, transport: OkHttpClient): T =
        decode(serializer(), execute("GET", url.build(), null, transport, queued = false))

    private suspend inline fun <reified B, reified T> post(
        url: HttpUrl.Builder,
        body: B,
        transport: OkHttpClient = http,
    ): T = send("POST", url, json(body), transport)

    private suspend inline fun <reified T> send(
        method: String,
        url: HttpUrl.Builder,
        body: RequestBody? = null,
        transport: OkHttpClient = http,
    ): T = decode(serializer(), execute(method, url.build(), body, transport))

    private inline fun <reified B> json(body: B): RequestBody =
        CoreJson.encodeToString(serializer<B>(), body).toRequestBody(JSON)

    private fun <T> decode(serializer: KSerializer<T>, body: String): T {
        @Suppress("UNCHECKED_CAST")
        if (serializer.descriptor.serialName == "kotlin.Unit") return Unit as T
        return CoreJson.decodeFromString(serializer, body.ifBlank { "{}" })
    }

    private suspend fun text(url: HttpUrl): String = execute("GET", url, null)

    private suspend fun execute(
        method: String,
        url: HttpUrl,
        body: RequestBody?,
        transport: OkHttpClient = http,
        queued: Boolean = true,
    ): String {
        val request = Request.Builder().url(url).method(method, body ?: if (method == "GET") null else EMPTY).build()
        return withContext(Dispatchers.IO) {
            val call = transport.newCall(request)
            try {
                (if (queued) call.await() else call.executeCancellable()).use(::textOrThrow)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                recordClientDiag(method, url, e)
                throw e
            }
        }
    }

    private fun textOrThrow(response: Response): String {
        val text = response.body?.string().orEmpty()
        if (!response.isSuccessful) {
            val detail = runCatching { CoreJson.decodeFromString(ErrorBody.serializer(), text).error }
                .getOrDefault(ErrorDetail())
            throw CoreException(response.code, detail.takeIf { it.message.isNotEmpty() } ?: detail.copy(message = "HTTP ${response.code}"))
        }
        return text
    }

    companion object {
        private val JSON = "application/json; charset=utf-8".toMediaType()
        private val TEXT = "text/plain; charset=utf-8".toMediaType()
        private val EMPTY = ByteArray(0).toRequestBody(null)

        private const val HEALTH_TIMEOUT_S = 6L
        private const val UPDATE_TIMEOUT_S = 40L
        private const val COMIC_INTERACTIVE_TIMEOUT_S = 125L
        private const val CLIENT_DIAG_MAX = 25

        private fun diagActionFor(method: String, path: String): String? = when {
            path == "/api/v1/live/comment" -> "live_comment"
            path.endsWith("/comments") && method == "POST" -> "video_comment"
            "/qr/" in path -> "qr_fetch"
            path.startsWith("/api/v1/companion/") && method != "GET" -> "companion_route"
            path.startsWith("/api/v1/auth/") && method != "GET" -> "auth"
            path == "/api/v1/play/interact" -> "interact"
            else -> null
        }

        private fun sanitizeDiag(value: String): String = value
            .replace(Regex("""[\s\r\n\t]+"""), " ")
            .replace(Regex("""(?i)\b(?:https?|wss?)://\S+"""), "[链接已隐藏]")
            .replace(Regex("""(?i)\b(authorization|cookie|token|sessionid|sessionid_ss|sid_tt|password|secret|bearer)\b.*"""), "[已隐藏]")
            .trim()
            .take(200)

        /**
         * Every call goes to the core's one loopback host:port, so OkHttp's default of 5 calls per host let five slow
         * ones (covers the core is still fetching, a resolve, an update check) queue the whole app behind them (#1062).
         */
        internal const val LOOPBACK_MAX_REQUESTS = 64

        fun defaultHttp(): OkHttpClient = OkHttpClient.Builder()
            .dispatcher(okhttp3.Dispatcher().apply { maxRequests = LOOPBACK_MAX_REQUESTS; maxRequestsPerHost = LOOPBACK_MAX_REQUESTS })
            .connectTimeout(5, TimeUnit.SECONDS)
            .readTimeout(45, TimeUnit.SECONDS)
            .pingInterval(20, TimeUnit.SECONDS)
            .build()

        /** `filter` is one URL-encoded `k=v&...` string (contract §6). */
        fun encodeFilter(filter: Map<String, String>): String =
            filter.filterValues { it.isNotEmpty() }.entries.joinToString("&") { (k, v) ->
                "${java.net.URLEncoder.encode(k, "UTF-8")}=${java.net.URLEncoder.encode(v, "UTF-8")}"
            }
    }
}

private fun String.toHttpUrlOrNullSafe(): HttpUrl? = runCatching { toHttpUrl() }.getOrNull()

/** Runs the call on an IO thread rather than the dispatcher's, and cancels it with the coroutine. */
private suspend fun Call.executeCancellable(): Response = coroutineScope {
    val running = async(Dispatchers.IO) { execute() }
    try {
        running.await()
    } catch (e: CancellationException) {
        this@executeCancellable.cancel()
        throw e
    }
}

private suspend fun Call.await(): Response = suspendCancellableCoroutine { cont ->
    enqueue(object : Callback {
        override fun onResponse(call: Call, response: Response) { cont.resume(response) { _, _, _ -> response.close() } }
        override fun onFailure(call: Call, e: IOException) { cont.resumeWithException(e) }
    })
    cont.invokeOnCancellation { runCatching { cancel() } }
}
