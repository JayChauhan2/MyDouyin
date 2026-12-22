import Foundation
import os

/// A failed call to the core.
enum CoreClientError: Error, Sendable, Equatable, LocalizedError {
    /// A non-2xx reply, with the contract's error body (internal/core/errors.go).
    case server(status: Int, detail: CoreErrorDetail)
    case invalidURL(String)
    case invalidResponse

    var errorDescription: String? {
        switch self {
        case .server(let status, let detail):
            return detail.message.isEmpty ? "HTTP \(status)" : detail.message
        case .invalidURL(let url):
            return "无效的内核地址：\(url)"
        case .invalidResponse:
            return "内核没有返回 HTTP 响应"
        }
    }
}

/// The files the desktop and the phones carry MyLive's follows and 红果's 追剧 in (#1110): the core
/// writes and reads the desktop's own format, so a file from one opens on the other.
enum BackupFile: CaseIterable, Sendable {
    case liveFollows
    case hongguoTrack

    var title: String {
        switch self {
        case .liveFollows: return "直播订阅"
        case .hongguoTrack: return "红果追剧"
        }
    }

    /// The name the desktop gives the file, before its date.
    var fileStem: String {
        switch self {
        case .liveFollows: return "MyLive-follows"
        case .hongguoTrack: return "MyHongguo-track"
        }
    }

    fileprivate var path: [String] {
        switch self {
        case .liveFollows: return ["live", "follows", "backup"]
        case .hongguoTrack: return ["hongguo", "backup"]
        }
    }
}

/// Typed client for the Go core's loopback API (routes in internal/core/server.go).
/// Every request to the core carries `Authorization: Bearer <token>`.
final class CoreClient: Sendable {
    let endpoint: CoreEndpoint
    let apiBaseURL: URL
    private let sessionLock: UnfairLock<URLSession>
    let onLoopbackTransportError: (@Sendable () async -> CoreClient?)?

    var session: URLSession {
        sessionLock.withLock { $0 }
    }

    /// `configuration` is for tests (a mocked URLProtocol); the proxy settings are always cleared.
    init(
        endpoint: CoreEndpoint,
        configuration: URLSessionConfiguration = .ephemeral,
        onLoopbackTransportError: (@Sendable () async -> CoreClient?)? = nil
    ) throws {
        let trimmed = endpoint.apiBaseUrl.hasSuffix("/") ? String(endpoint.apiBaseUrl.dropLast()) : endpoint.apiBaseUrl
        guard let base = URL(string: trimmed), base.host != nil else {
            throw CoreClientError.invalidURL(endpoint.apiBaseUrl)
        }
        self.endpoint = endpoint
        self.apiBaseURL = base
        self.sessionLock = UnfairLock(initialState: URLSession(configuration: Self.loopbackConfiguration(configuration)))
        self.onLoopbackTransportError = onLoopbackTransportError
    }

    /// Replaces the underlying loopback `URLSession` so future requests do not reuse stale sockets
    /// left behind after iOS background suspension.
    func resetSession() {
        let old = sessionLock.withLock { current -> URLSession in
            let previous = current
            let copied = (previous.configuration.copy() as? URLSessionConfiguration) ?? .ephemeral
            current = URLSession(configuration: Self.loopbackConfiguration(copied))
            return previous
        }
        old.finishTasksAndInvalidate()
    }

    /// The core listens on 127.0.0.1: a Wi-Fi proxy or a VPN app's system proxy
    /// (Clash, Shadowrocket) cannot reach this device's loopback, so skip it.
    static func loopbackConfiguration(_ base: URLSessionConfiguration = .ephemeral) -> URLSessionConfiguration {
        let configuration = base
        configuration.connectionProxyDictionary = [:]
        configuration.timeoutIntervalForRequest = 45
        configuration.waitsForConnectivity = false
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        configuration.urlCache = nil
        return configuration
    }

    /// Whether `url` points at this core (same host and port).
    func isCoreURL(_ url: URL) -> Bool {
        url.host == apiBaseURL.host && url.port == apiBaseURL.port
    }

    /// The core's image proxy for a remote cover: it adds the site's Referer, the
    /// overseas proxy and HEIC transcoding. Carries the token so a plain loader can fetch it.
    func imageURL(for rawURL: String, source: String) -> URL? {
        guard !rawURL.isEmpty, let parsed = URL(string: rawURL) else { return nil }
        if isCoreURL(parsed) { return parsed }
        guard let scheme = parsed.scheme?.lowercased(), scheme == "http" || scheme == "https" else { return parsed }
        return try? url(["image"], query: ["url": rawURL, "source": source, "token": endpoint.token])
    }

    /// Undoes `imageURL(for:source:)`: the site's own address, without the core's token.
    func rawImageURL(_ url: URL?) -> String {
        guard let url else { return "" }
        guard isCoreURL(url), url.path.hasSuffix("/image"),
              let raw = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "url" })?.value
        else { return url.absoluteString }
        return raw
    }

    /// `pathOrURL` resolved against the API base with the token in its query, for
    /// players and sockets that cannot set a header.
    func tokenizedURL(_ pathOrURL: String) -> URL? {
        guard let resolved = try? resolve(pathOrURL) else { return nil }
        return Self.setting("token", to: endpoint.token, in: resolved)
    }

    /// A mode or plugin icon: the core's own icon path with the token, a market's remote icon as
    /// it is (the token never leaves the core's host).
    func iconURL(_ raw: String) -> URL? {
        guard !raw.isEmpty, let parsed = URL(string: raw) else { return nil }
        if parsed.scheme == nil || isCoreURL(parsed) { return tokenizedURL(raw) }
        return parsed
    }

    /// `url` with query item `name` set to `value`, leaving the other items' encoding as the core wrote it.
    private static func setting(_ name: String, to value: String, in url: URL) -> URL? {
        guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return nil }
        var items = components.percentEncodedQueryItems ?? []
        items.removeAll { $0.name == name }
        items.append(URLQueryItem(name: name, value: escape(value)))
        components.percentEncodedQueryItems = items
        return components.url
    }

    // MARK: - Modes & browsing

    func health() async throws -> CoreHealth {
        try await get(["health"])
    }

    func modes() async throws -> [CoreModeInfo] {
        try await (get(["modes"]) as CoreModesResponse).modes
    }

    func channels(mode: ModeID) async throws -> [CoreChannelTab] {
        try await (get(["modes", mode.rawValue, "channels"]) as CoreChannelsResponse).channels
    }

    func feed(mode: ModeID, channel: String, cursor: String = "", filter: [String: String] = [:]) async throws -> CoreFeedPage {
        try await get(["modes", mode.rawValue, "feed"], query: [
            "channel": channel, "cursor": cursor, "filter": Self.encodeFilter(filter),
        ])
    }

    /// `episodesOnly` asks for what a player needs, the episodes and where to resume (#1148).
    /// `refresh` asks the core to bypass cached catalog/metadata where supported (#1319).
    func detail(card: CoreMediaCard, episodesOnly: Bool = false, refresh: Bool = false) async throws -> CoreDetail {
        var extraJSON = ""
        if !card.extra.isEmpty {
            extraJSON = String(decoding: try CoreJSON.encoder().encode(card.extra), as: UTF8.self)
        }
        var query = [
            "id": card.id,
            "siteKey": card.extra["siteKey"]?.stringValue ?? "",
            "extra": extraJSON,
        ]
        if episodesOnly { query["episodesOnly"] = "1" }
        if refresh { query["refresh"] = "1" }
        return try await get(["modes", card.source.rawValue, "detail"], query: query)
    }

    func comments(mode: ModeID, id: String, cursor: String = "", replyId: String = "") async throws -> CoreCommentPage {
        var query = ["id": id, "cursor": cursor]
        if !replyId.isEmpty {
            query["replyId"] = replyId
        }
        return try await get(["modes", mode.rawValue, "comments"], query: query)
    }

    /// Posts a comment on `id`, or a reply under comment `replyId`; returns the comment as the site shows it.
    func postComment(mode: ModeID, id: String, text: String, replyId: String? = nil, replyToReplyId: String? = nil) async throws -> CoreComment {
        try await send("POST", ["modes", mode.rawValue, "comments"], body: CoreCommentPostRequest(
            id: id, text: text, replyId: replyId, replyToReplyId: replyToReplyId
        ))
    }

    /// Likes or unlikes comment `commentId` under `id`.
    func likeComment(mode: ModeID, id: String, commentId: String, like: Bool) async throws -> CoreCommentLikeResult {
        try await send("POST", ["modes", mode.rawValue, "comments", "like"], body: CoreCommentLikeRequest(
            id: id, commentId: commentId, like: like
        ))
    }

    func emotePanel(mode: ModeID) async throws -> CoreEmotePanel {
        try await get(["modes", mode.rawValue, "emotes"], query: [:])
    }

    // MARK: - Search

    /// `mode` nil searches every mode.
    func search(query: String, mode: ModeID?, cursor: String = "") async throws -> CoreSearchResponse {
        try await get(["search"], query: ["q": query, "mode": mode?.rawValue ?? "all", "cursor": cursor])
    }

    func suggest(query: String, mode: ModeID) async throws -> CoreSuggestResponse {
        try await get(["search", "suggest"], query: ["q": query, "mode": mode.rawValue])
    }

    /// Deletes one recent query, or all of them when `query` is empty.
    func deleteRecent(query: String = "") async throws {
        try await send("DELETE", ["search", "recent"], query: ["q": query])
    }

    /// Asks a plugin declaring `ai_search` in plain words; answers once the plugin has finished.
    func aiSearch(mode: ModeID, prompt: String) async throws -> CoreAISearchResponse {
        try await send("POST", ["modes", mode.rawValue, "ai_search"], body: CoreAISearchRequest(prompt: prompt))
    }

    // MARK: - Plugins

    func pluginMarket() async throws -> [CorePluginMarketItem] {
        try await (get(["plugins", "market"]) as CorePluginMarketResponse).plugins
    }

    /// Installs the market's plugin, or updates it when installed.
    func installMarketPlugin(id: String) async throws {
        try await send("POST", ["plugins", "market", id, "install"], body: [String: String]())
    }

    func removePlugin(id: String) async throws {
        try await send("DELETE", ["plugins", id])
    }

    func pluginSettings(mode: ModeID) async throws -> CorePluginSettings {
        try await get(["modes", mode.rawValue, "settings"])
    }

    func pluginSettingAction(
        mode: ModeID,
        actionId: String,
        payload: [String: String] = [:]
    ) async throws -> CorePluginSettingActionResult {
        try await send(
            "POST",
            ["modes", mode.rawValue, "settings", "action"],
            body: CorePluginSettingActionRequest(actionId: actionId, payload: payload)
        )
    }

    // MARK: - Playback

    func play(request: CorePlayRequest) async throws -> CorePlaySession {
        try await send("POST", ["play"], body: request)
    }

    func closePlay(sessionId: String) async throws {
        try await send("DELETE", ["play", sessionId])
    }

    func reportProgress(_ report: CoreProgressReport) async throws {
        try await send("POST", ["play", "progress"], body: report)
    }

    func interact(_ interaction: CoreInteraction) async throws -> CorePlayActions {
        try await send("POST", ["play", "interact"], body: interaction)
    }

    func interactRaw(source: ModeID, id: String, authorId: String, action: String, on: Bool) async throws -> CorePlayActions {
        struct RawInteraction: Encodable {
            let source: ModeID
            let id: String
            let authorId: String
            let action: String
            let on: Bool
        }
        return try await send("POST", ["play", "interact"], body: RawInteraction(
            source: source, id: id, authorId: authorId, action: action, on: on
        ))
    }

    /// One danmaku segment; `endpoint` is the session's relative or absolute endpoint.
    func danmaku(endpoint: String, segment: Int) async throws -> [CoreDanmakuItem] {
        guard let url = Self.setting("seg", to: String(segment), in: try resolve(endpoint)) else {
            throw CoreClientError.invalidURL(endpoint)
        }
        let page: CoreDanmakuPage = try decode(try await execute(request(url, method: "GET")))
        return page.items
    }

    func subtitleText(url: String) async throws -> String {
        let data = try await execute(request(try resolve(url), method: "GET"))
        return String(decoding: data, as: UTF8.self)
    }

    /// A live danmaku stream, already resumed: each message is one `CoreDanmakuItem`. The caller cancels it.
    func danmakuWebSocket(wsEndpoint: String) throws -> URLSessionWebSocketTask {
        try webSocket(try resolve(wsEndpoint))
    }

    // MARK: - History

    func history(limit: Int = 60) async throws -> [CoreMediaCard] {
        try await (get(["hub", "history"], query: ["limit": String(limit)]) as CoreHistoryResponse).items
    }

    func deleteHistory(source: ModeID, id: String) async throws {
        try await send("DELETE", ["hub", "history"], query: ["source": source.rawValue, "id": id])
    }

    // MARK: - Offline downloads

    func downloads() async throws -> [CoreDownloadItem] {
        try await (get(["downloads"]) as CoreDownloadsResponse).items
    }

    func enqueueDownload(_ request: CoreDownloadRequest) async throws -> CoreDownloadItem {
        try await send("POST", ["downloads"], body: request)
    }

    func cancelDownload(jobId: String) async throws {
        try await send("POST", ["downloads", jobId, "cancel"], body: [String: String]())
    }

    func retryDownload(jobId: String) async throws {
        try await send("POST", ["downloads", jobId, "retry"], body: [String: String]())
    }

    /// Removes the job and its files.
    func deleteDownload(jobId: String) async throws {
        try await send("DELETE", ["downloads", jobId])
    }

    // MARK: - MyTV sources, disks, live

    func tvboxSources() async throws -> CoreTvboxSources {
        try await get(["tvbox", "sources"])
    }

    func addTvboxSource(_ input: CoreTvboxSourceInput) async throws -> CoreTvboxSourceAdded {
        try await send("POST", ["tvbox", "sources"], body: input)
    }

    func deleteTvboxSource(id: String, kind: String) async throws {
        try await send("DELETE", ["tvbox", "sources", id], query: ["kind": kind])
    }

    func activateTvboxSource(id: String) async throws {
        try await send("POST", ["tvbox", "sources", id, "activate"], body: [String: String]())
    }

    func diskList(sourceId: String, path: String) async throws -> [CoreDiskEntry] {
        try await (get(["tvbox", "disk", "list"], query: ["sourceId": sourceId, "path": path]) as CoreDiskListing).entries
    }

    func liveGroups() async throws -> [CoreLiveGroup] {
        try await (get(["tvbox", "live", "groups"]) as CoreLiveGroups).groups
    }

    // MARK: - Fanqie & Hongguo

    /// A reader mode's chapter (番茄, or a plugin declaring `reader`). An empty `item` is where
    /// the book was left, else its first chapter. Pass `refresh: true` to force a live catalog check (#1319).
    func readChapter(mode: ModeID, book: String, item: String = "", refresh: Bool = false) async throws -> CoreReadChapter {
        var query = ["book": book, "item": item]
        if refresh { query["refresh"] = "1" }
        return try await get(["modes", mode.rawValue, "chapter"], query: query)
    }

    func saveReadProgress(mode: ModeID, _ progress: CoreReadProgress) async throws {
        try await send("POST", ["modes", mode.rawValue, "progress"], body: progress)
    }

    // MARK: - Comic (internal/core/mode_comic.go)

    func comicChapter(mode: ModeID, bookId: String, chapterId: String = "") async throws -> ComicChapterData {
        try await get(["modes", mode.rawValue, "comic", "chapter"], query: ["id": bookId, "ep": chapterId])
    }

    func saveComicProgress(mode: ModeID, _ progress: ComicProgressRequest) async throws {
        try await send("POST", ["modes", mode.rawValue, "comic", "progress"], body: progress)
    }

    func comicSources(mode: ModeID) async throws -> ComicSourcesData {
        try await get(["modes", mode.rawValue, "comic", "sources"])
    }

    func addComicRepo(mode: ModeID, url: String) async throws -> ComicRepoSubscriptionData {
        try await send("POST", ["modes", mode.rawValue, "comic", "repos"], body: CoreComicRepoRequest(url: url))
    }

    func refreshComicRepo(mode: ModeID, url: String) async throws -> ComicRepoSubscriptionData {
        try await send("POST", ["modes", mode.rawValue, "comic", "repos", "refresh"], body: CoreComicRepoRequest(url: url))
    }

    func removeComicRepo(mode: ModeID, url: String) async throws {
        try await send("DELETE", ["modes", mode.rawValue, "comic", "repos"], query: ["url": url])
    }

    func installComicSource(
        mode: ModeID,
        url: String = "",
        script: String = "",
        repoUrl: String = "",
        allowLocal: Bool = false
    ) async throws -> ComicSourceMetaData {
        try await send(
            "POST",
            ["modes", mode.rawValue, "comic", "sources"],
            body: CoreComicInstallSourceRequest(url: url, script: script, repoUrl: repoUrl, allowLocal: allowLocal)
        )
    }

    func updateComicSource(
        mode: ModeID,
        key: String,
        enabled: Bool? = nil,
        allowLocal: Bool? = nil,
        networkMode: String? = nil,
        proxyUrl: String? = nil,
        settings: [String: JSONValue]? = nil,
        callbackKey: String? = nil
    ) async throws -> ComicSourceMetaData {
        try await send(
            "PUT",
            ["modes", mode.rawValue, "comic", "sources", key],
            body: CoreComicUpdateSourceRequest(
                enabled: enabled,
                allowLocal: allowLocal,
                networkMode: networkMode,
                proxyUrl: proxyUrl,
                settings: settings,
                callbackKey: callbackKey
            ),
            timeout: callbackKey != nil ? 125 : nil
        )
    }

    func removeComicSource(mode: ModeID, key: String) async throws {
        try await send("DELETE", ["modes", mode.rawValue, "comic", "sources", key])
    }

    func authComicSource(
        mode: ModeID,
        key: String,
        action: String,
        username: String = "",
        password: String = "",
        cookie: String = "",
        url: String = "",
        userAgent: String = ""
    ) async throws -> CoreComicSourceAuthResponse {
        try await send(
            "POST",
            ["modes", mode.rawValue, "comic", "sources", key, "auth"],
            body: CoreComicSourceAuthRequest(
                action: action,
                username: username,
                password: password,
                cookie: cookie,
                url: url,
                userAgent: userAgent
            ),
            timeout: action.lowercased() == "login" ? 125 : nil
        )
    }

    func comicPrompts(mode: ModeID, drain: Bool = false, source: String = "") async throws -> ComicPromptsResponse {
        var query: [String: String] = [:]
        if drain {
            query["drain"] = "1"
        }
        if !source.isEmpty {
            query["source"] = source
        }
        return try await get(["modes", mode.rawValue, "comic", "prompts"], query: query)
    }

    func respondComicPrompt(mode: ModeID, id: String, reply: CoreComicPromptReplyRequest) async throws {
        try await send("POST", ["modes", mode.rawValue, "comic", "prompts", id], body: reply)
    }

    func comicShelf(mode: ModeID) async throws -> [ComicShelfEntryData] {
        try await (get(["modes", mode.rawValue, "comic", "shelf"]) as CoreComicShelfResponse).items
    }

    func checkComicShelfUpdates(mode: ModeID) async throws -> [ComicShelfEntryData] {
        try await (send("POST", ["modes", mode.rawValue, "comic", "shelf", "check-updates"], body: [String: String]()) as CoreComicShelfResponse).items
    }

    func fanqieAudioTones(book: String) async throws -> CoreFanqieAudioTones {
        try await get(["fanqie", "audio", "tones"], query: ["book": book])
    }

    func fanqieAudioPlay(book: String, item: String, tone: Int64 = 0) async throws -> CoreFanqieAudioPlay {
        var query = ["book": book, "item": item]
        if tone > 0 {
            query["tone"] = String(tone)
        }
        return try await get(["fanqie", "audio", "play"], query: query)
    }

    func fanqieAudioStream(_ request: CoreFanqieAudioStreamRequest) async throws -> CoreFanqieAudioStream {
        try await send("POST", ["fanqie", "audio", "stream"], body: request)
    }

    func exportBackup(_ file: BackupFile) async throws -> Data {
        try await execute(request(try url(file.path), method: "GET"))
    }

    func importBackup(_ file: BackupFile, data: Data) async throws -> CoreBackupImportResult {
        try decode(try await execute(request(try url(file.path), method: "POST", body: data)))
    }

    func followLive(input: String) async throws -> CoreLiveFollowResult {
        try await send("POST", ["live", "follows"], body: CoreLiveFollowRequest(input: input))
    }

    func deleteHongguoReservation(itemId: String, seriesId: String, online: Bool) async throws {
        try await send("DELETE", ["hongguo", "reservations"], query: [
            "itemId": itemId, "seriesId": seriesId, "online": online ? "true" : "false",
        ])
    }

    func syncHongguo() async throws {
        try await send("POST", ["hongguo", "sync"], body: [String: String]())
    }

    // MARK: - Douyin share to friends

    func douyinShareFriends() async throws -> [CoreDouyinShareFriend] {
        try await (get(["douyin", "share", "friends"]) as CoreDouyinShareFriendsResponse).friends
    }

    /// Sends a Douyin video or live room card to a friend or group chat; uses an extended timeout
    /// because Go's `ShareTo` drives the site's share panel via the native WebView bridge.
    func shareDouyinVideo(_ request: CoreDouyinShareRequest) async throws -> CoreDouyinShareResult {
        try await send("POST", ["douyin", "share"], body: request, timeout: 110)
    }

    // MARK: - Accounts

    func authStatus() async throws -> CoreAuthStatus {
        try await get(["auth", "status"])
    }

    func qrStart(mode: ModeID) async throws -> CoreQRStart {
        try await send("POST", ["auth", mode.rawValue, "qr", "start"], body: [String: String]())
    }

    func qrPoll(mode: ModeID, sessionId: String) async throws -> CoreQRPoll {
        try await get(["auth", mode.rawValue, "qr", "poll"], query: ["sessionId": sessionId])
    }

    /// Hands a web login's cookies to the mode.
    func importAuth(mode: ModeID, payload: [CoreCookie]) async throws -> CoreAuthState {
        try await send("POST", ["auth", mode.rawValue, "import"], body: payload)
    }

    func logout(mode: ModeID) async throws {
        try await send("POST", ["auth", mode.rawValue, "logout"], body: [String: String]())
    }

    /// Tells the core the user passed a local verification challenge (`POST /api/v1/auth/{mode}/verified`).
    func verified(mode: ModeID) async throws {
        try await send("POST", ["auth", mode.rawValue, "verified"], body: [String: String]())
    }

    // MARK: - Settings & native

    func settings() async throws -> CoreSettings {
        try await get(["settings"])
    }

    func saveSettings(_ settings: CoreSettings) async throws -> CoreSettings {
        try await send("PUT", ["settings"], body: settings)
    }

    /// Tells the core the device's system HTTP proxy ("" for none).
    func reportProxy(_ proxyURL: String) async throws {
        try await send("POST", ["native", "proxy"], body: CoreProxyUpdate(proxyUrl: proxyURL))
    }

    // MARK: - Companion

    func discoverCompanions() async throws -> [CoreCompanionPeer] {
        try await (get(["companion", "discover"]) as CoreCompanionPeers).peers
    }

    func pairCompanion(_ request: CorePairRequest) async throws -> CorePairResult {
        try await send("POST", ["companion", "pair"], body: request)
    }

    func unpairCompanion() async throws {
        try await send("DELETE", ["companion", "pair"])
    }

    func companionStatus() async throws -> CoreCompanionStatus {
        try await get(["companion", "status"])
    }

    func companionSync() async throws -> CoreCompanionSyncResult {
        try await send("POST", ["companion", "sync"], body: [String: String]())
    }

    func activateCompanion(peerId: String) async throws -> CoreActivateCompanionResult {
        try await send("POST", ["companion", "activate"], body: CoreActivateCompanionRequest(peerId: peerId))
    }

    func removeSavedCompanion(peerId: String) async throws {
        try await send("DELETE", ["companion", "saved", peerId])
    }

    // MARK: - Sockets

    /// WS /api/v1/events, resumed.
    func eventsWebSocket() throws -> URLSessionWebSocketTask {
        try webSocket(try url(["events"]))
    }

    /// WS /api/v1/native/bridge, resumed.
    func bridgeWebSocket() throws -> URLSessionWebSocketTask {
        try webSocket(try url(["native", "bridge"]))
    }

    // MARK: - Plumbing

    /// `filter` travels as one URL-encoded `k=v&...` string (contract §6).
    static func encodeFilter(_ filter: [String: String]) -> String {
        formEncode(filter.filter { !$0.value.isEmpty })
    }

    /// `k=v&...` with every byte but RFC 3986's unreserved ones escaped, so
    /// `&`, `=` and `+` inside a value survive Go's url.ParseQuery.
    static func formEncode(_ pairs: [String: String]) -> String {
        pairs.sorted { $0.key < $1.key }
            .map { "\(escape($0.key))=\(escape($0.value))" }
            .joined(separator: "&")
    }

    private static let unreserved = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")

    private static func escape(_ text: String) -> String {
        text.addingPercentEncoding(withAllowedCharacters: unreserved) ?? text
    }

    private func webSocket(_ url: URL) throws -> URLSessionWebSocketTask {
        guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            throw CoreClientError.invalidURL(url.absoluteString)
        }
        switch components.scheme?.lowercased() {
        case "http": components.scheme = "ws"
        case "https": components.scheme = "wss"
        default: break
        }
        guard let wsURL = components.url else { throw CoreClientError.invalidURL(url.absoluteString) }
        let task = session.webSocketTask(with: request(wsURL, method: "GET"))
        task.maximumMessageSize = 16 << 20
        task.resume()
        return task
    }

    private func url(_ segments: [String], query: [String: String] = [:]) throws -> URL {
        var url = apiBaseURL.appendingPathComponent("api/v1")
        for segment in segments {
            if #available(iOS 16.0, *) {
                url = url.appending(component: segment)
            } else {
                let allowed = CharacterSet.urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))
                let encoded = segment.addingPercentEncoding(withAllowedCharacters: allowed) ?? segment
                if var comps = URLComponents(url: url, resolvingAgainstBaseURL: false) {
                    let prefix = comps.percentEncodedPath.hasSuffix("/") ? comps.percentEncodedPath : comps.percentEncodedPath + "/"
                    comps.percentEncodedPath = prefix + encoded
                    url = comps.url ?? url.appendingPathComponent(segment)
                } else {
                    url = url.appendingPathComponent(segment)
                }
            }
        }
        guard !query.isEmpty else { return url }
        guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            throw CoreClientError.invalidURL(url.absoluteString)
        }
        components.percentEncodedQuery = Self.formEncode(query)
        guard let built = components.url else { throw CoreClientError.invalidURL(url.absoluteString) }
        return built
    }

    private func resolve(_ pathOrURL: String) throws -> URL {
        guard let url = URL(string: pathOrURL, relativeTo: apiBaseURL)?.absoluteURL else {
            throw CoreClientError.invalidURL(pathOrURL)
        }
        return url
    }

    private func request(_ url: URL, method: String, body: Data? = nil, timeout: TimeInterval? = nil) -> URLRequest {
        var request = URLRequest(url: url)
        request.httpMethod = method
        if let timeout {
            request.timeoutInterval = timeout
        }
        if isCoreURL(url) {
            request.setValue("Bearer \(endpoint.token)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            request.httpBody = body
            request.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
        }
        return request
    }

    private func get<T: Decodable>(_ segments: [String], query: [String: String] = [:]) async throws -> T {
        try decode(try await execute(request(try url(segments, query: query), method: "GET")))
    }

    private func send<T: Decodable>(_ method: String, _ segments: [String], query: [String: String] = [:], body: some Encodable, timeout: TimeInterval? = nil) async throws -> T {
        let data = try CoreJSON.encoder().encode(body)
        return try decode(try await execute(request(try url(segments, query: query), method: method, body: data, timeout: timeout)))
    }

    private func send(_ method: String, _ segments: [String], query: [String: String] = [:], body: some Encodable, timeout: TimeInterval? = nil) async throws {
        let data = try CoreJSON.encoder().encode(body)
        _ = try await execute(request(try url(segments, query: query), method: method, body: data, timeout: timeout))
    }

    private func send(_ method: String, _ segments: [String], query: [String: String] = [:]) async throws {
        _ = try await execute(request(try url(segments, query: query), method: method))
    }

    private func decode<T: Decodable>(_ data: Data) throws -> T {
        try CoreJSON.decoder().decode(T.self, from: data.isEmpty ? Data("{}".utf8) : data)
    }

    private func execute(_ request: URLRequest, allowRecovery: Bool = true) async throws -> Data {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            if allowRecovery,
               let recover = onLoopbackTransportError,
               shouldRecoverLoopback(request: request, error: error),
               let recovered = await recover() {
                let retried = retargetedRequest(request, for: recovered)
                return try await recovered.execute(retried, allowRecovery: false)
            }
            throw error
        }
        guard let http = response as? HTTPURLResponse else { throw CoreClientError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            var detail = (try? CoreJSON.decoder().decode(CoreErrorEnvelope.self, from: data))?.error ?? CoreErrorDetail()
            if detail.message.isEmpty {
                detail.message = "HTTP \(http.statusCode)"
            }
            throw CoreClientError.server(status: http.statusCode, detail: detail)
        }
        return data
    }

    private func shouldRecoverLoopback(request: URLRequest, error: any Error) -> Bool {
        guard !(error is CancellationError), let url = request.url, isCoreURL(url) else { return false }
        let method = (request.httpMethod ?? "GET").uppercased()
        let path = url.path
        let isRetryable = (method == "GET" && path != "/api/v1/health") || (method == "POST" && path == "/api/v1/play")
        guard isRetryable else { return false }
        let ns = error as NSError
        guard ns.domain == NSURLErrorDomain else { return false }
        switch ns.code {
        case NSURLErrorCannotConnectToHost, NSURLErrorNetworkConnectionLost, NSURLErrorTimedOut:
            return true
        default:
            return false
        }
    }

    private func retargetedRequest(_ original: URLRequest, for target: CoreClient) -> URLRequest {
        var updated = original
        if let oldURL = original.url,
           isCoreURL(oldURL),
           var components = URLComponents(url: oldURL, resolvingAgainstBaseURL: false),
           let newBase = URLComponents(url: target.apiBaseURL, resolvingAgainstBaseURL: false) {
            components.scheme = newBase.scheme
            components.host = newBase.host
            components.port = newBase.port
            if var queryItems = components.percentEncodedQueryItems,
               queryItems.contains(where: { $0.name == "token" }) {
                queryItems.removeAll { $0.name == "token" }
                queryItems.append(URLQueryItem(name: "token", value: Self.escape(target.endpoint.token)))
                components.percentEncodedQueryItems = queryItems
            }
            if let rebuilt = components.url {
                updated.url = rebuilt
            }
            updated.setValue("Bearer \(target.endpoint.token)", forHTTPHeaderField: "Authorization")
        }
        return updated
    }
}
