import Foundation
import UIKit

/// A Douyin friend or group chat offered by Douyin's in-app share panel.
struct DouyinShareFriendItem: Identifiable, Hashable, Sendable {
    let id: String
    let uid: String
    let name: String
    let nickname: String
    let avatarURL: URL?
    let rawAvatarURL: String
    let isGroup: Bool
    let artworkMood: ArtworkMood

    var cacheKey: String {
        (isGroup ? "g:" : "u:") + id
    }
}

/// Outcome of sending a Douyin video share card to a friend or group chat.
struct DouyinShareSendResult: Hashable, Sendable {
    let ok: Bool
    let unconfirmed: Bool
    let noteError: String
    let message: String
}

/// The app's data, fetched from the Go core: the async counterpart of `MediaRepository`.
protocol AsyncMediaRepository: Sendable {
    func modeStatuses() async throws -> [ModeID: ModeStatusInfo]
    func channels(for mode: ModeID) async throws -> [ChannelTab]
    func feed(mode: ModeID, channelId: String, cursor: String, filter: [String: String]) async throws -> PagedFeedResult
    func detail(for card: MediaCard) async throws -> MediaDetailData
    func detail(for card: MediaCard, refresh: Bool) async throws -> MediaDetailData
    /// The episodes and where to resume, as a player needs them: no wait on what only the detail
    /// page shows (#1148).
    func playerDetail(for card: MediaCard) async throws -> MediaDetailData
    func comments(for card: MediaCard, cursor: String) async throws -> PagedCommentResult
    func comments(for card: MediaCard, episodeId: String?, cursor: String) async throws -> PagedCommentResult
    func commentReplies(for card: MediaCard, parentId: String, cursor: String) async throws -> PagedCommentResult
    func commentReplies(for card: MediaCard, episodeId: String?, parentId: String, cursor: String) async throws -> PagedCommentResult
    /// Posts on the card, or replies under root comment `replyId` (answering its reply `replyToReplyId`).
    func postComment(on card: MediaCard, episodeId: String?, text: String, replyId: String?, replyToReplyId: String?) async throws -> CommentItem
    func likeComment(on card: MediaCard, episodeId: String?, commentId: String, like: Bool) async throws
    /// The comment emote panel of `card`'s site; empty when it has none.
    func emotePanel(for card: MediaCard) async throws -> [EmotePackageItem]
    /// An empty `itemId` opens where the book was left.
    func chapter(mode: ModeID, bookId: String, itemId: String) async throws -> ReadChapterData
    func chapter(mode: ModeID, bookId: String, itemId: String, refresh: Bool) async throws -> ReadChapterData
    func search(query: String, mode: ModeID?, cursor: String) async throws -> [SearchSectionData]
    func hotKeywords(for mode: ModeID) async throws -> [String]
    func history(limit: Int) async throws -> [MediaCard]
    func play(_ card: MediaCard, routeId: String, episodeIndex: Int, episodeId: String, quality: String, audioQuality: String, audioTrack: String, keepLive: Bool) async throws -> PlaySessionData
    func tvboxSources() async throws -> [TvboxSourceItem]
    func liveGroups() async throws -> [LiveGroupItem]
    func diskList(sourceId: String, path: String) async throws -> [DiskEntryItem]
    func companionStatus() async throws -> CompanionStatusSnapshot
    /// The core's settings over `local`, which keeps what only the iOS app has (appearance, reader).
    func settings(local: AppSettings) async throws -> AppSettings
    func saveSettings(_ settings: AppSettings) async throws -> AppSettings
    func douyinShareFriends() async throws -> [DouyinShareFriendItem]
    func shareDouyinVideo(videoId: String, to friend: DouyinShareFriendItem, note: String) async throws -> DouyinShareSendResult
}

extension AsyncMediaRepository {
    func detail(for card: MediaCard, refresh: Bool) async throws -> MediaDetailData {
        try await detail(for: card)
    }

    func chapter(mode: ModeID, bookId: String, itemId: String, refresh: Bool) async throws -> ReadChapterData {
        try await chapter(mode: mode, bookId: bookId, itemId: itemId)
    }

    func douyinShareFriends() async throws -> [DouyinShareFriendItem] {
        await MainActor.run { MockMediaRepository.shared.douyinShareFriends() }
    }

    func shareDouyinVideo(videoId: String, to friend: DouyinShareFriendItem, note: String) async throws -> DouyinShareSendResult {
        DouyinShareSendResult(ok: true, unconfirmed: false, noteError: "", message: "")
    }
}

/// `AsyncMediaRepository` over `CoreClient`: wire DTOs in, domain models out.
final class CoreMediaRepository: AsyncMediaRepository {
    let client: CoreClient

    init(client: CoreClient) {
        self.client = client
    }

    // MARK: - Fetching

    func modeStatuses() async throws -> [ModeID: ModeStatusInfo] {
        async let modes = client.modes()
        async let auth = client.authStatus()
        return mapModeStatuses(try await modes, auth: try await auth)
    }

    func channels(for mode: ModeID) async throws -> [ChannelTab] {
        try await client.channels(mode: mode).map { Self.channelTab($0, mode: mode) }
    }

    func feed(mode: ModeID, channelId: String, cursor: String, filter: [String: String]) async throws -> PagedFeedResult {
        var effectiveFilter = filter
        if mode == .hongguo && channelId == "track" && effectiveFilter["fold"] == nil {
            effectiveFilter["fold"] = "1"
        }
        let page = try await client.feed(mode: mode, channel: channelId, cursor: cursor, filter: effectiveFilter)
        return feedResult(page, mode: mode, channelId: channelId)
    }

    /// A creator's feed channel: `author:<id>`, or `author:<id>:<token>` for a plugin whose author page needs its token.
    static func authorChannel(authorId: String, token: String) -> String {
        token.isEmpty ? "author:\(authorId)" : "author:\(authorId):\(token)"
    }

    func detail(for card: MediaCard) async throws -> MediaDetailData {
        try await detail(for: card, refresh: false)
    }

    func detail(for card: MediaCard, refresh: Bool) async throws -> MediaDetailData {
        detail(try await client.detail(card: wireCard(card), refresh: refresh))
    }

    func playerDetail(for card: MediaCard) async throws -> MediaDetailData {
        detail(try await client.detail(card: wireCard(card), episodesOnly: true))
    }

    func comments(for card: MediaCard, cursor: String) async throws -> PagedCommentResult {
        try await comments(for: card, episodeId: nil, cursor: cursor)
    }

    func comments(for card: MediaCard, episodeId: String?, cursor: String) async throws -> PagedCommentResult {
        let source = card.source
        let targetId = Self.commentTargetId(for: card, episodeId: episodeId)
        return commentResult(try await client.comments(mode: source, id: targetId, cursor: cursor), source: source)
    }

    func commentReplies(for card: MediaCard, parentId: String, cursor: String) async throws -> PagedCommentResult {
        try await commentReplies(for: card, episodeId: nil, parentId: parentId, cursor: cursor)
    }

    func commentReplies(for card: MediaCard, episodeId: String?, parentId: String, cursor: String) async throws -> PagedCommentResult {
        let source = card.source
        let targetId = Self.commentTargetId(for: card, episodeId: episodeId)
        return commentResult(try await client.comments(mode: source, id: targetId, cursor: cursor, replyId: parentId), source: source)
    }

    static func commentTargetId(for card: MediaCard, episodeId: String?) -> String {
        let ep = (episodeId ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if card.source == .hongguo, !ep.isEmpty {
            return "\(card.id):\(ep)"
        }
        return card.id
    }

    func postComment(on card: MediaCard, episodeId: String?, text: String, replyId: String?, replyToReplyId: String?) async throws -> CommentItem {
        let source = card.source
        let posted = try await client.postComment(
            mode: source, id: Self.commentTargetId(for: card, episodeId: episodeId), text: text,
            replyId: replyId, replyToReplyId: replyToReplyId
        )
        return commentItem(posted, source: source)
    }

    func likeComment(on card: MediaCard, episodeId: String?, commentId: String, like: Bool) async throws {
        let source = card.source
        _ = try await client.likeComment(
            mode: source, id: Self.commentTargetId(for: card, episodeId: episodeId), commentId: commentId, like: like
        )
    }

    func emotePanel(for card: MediaCard) async throws -> [EmotePackageItem] {
        let source = card.source
        return try await client.emotePanel(mode: source).packages.map { pkg in
            EmotePackageItem(
                id: pkg.id, title: pkg.title,
                iconURL: client.imageURL(for: pkg.icon, source: source.rawValue),
                isText: pkg.text,
                emotes: pkg.emotes.map { EmoteItem(text: $0.text, url: client.imageURL(for: $0.url, source: source.rawValue)) }
            )
        }
    }

    func chapter(mode: ModeID, bookId: String, itemId: String) async throws -> ReadChapterData {
        try await chapter(mode: mode, bookId: bookId, itemId: itemId, refresh: false)
    }

    func chapter(mode: ModeID, bookId: String, itemId: String, refresh: Bool) async throws -> ReadChapterData {
        chapter(try await client.readChapter(mode: mode, book: bookId, item: itemId, refresh: refresh), source: mode)
    }

    // MARK: - Comic

    func comicChapter(mode: ModeID, bookId: String, chapterId: String = "") async throws -> ComicChapterData {
        var chapter = try await client.comicChapter(mode: mode, bookId: bookId, chapterId: chapterId)
        chapter.pages = chapter.pages.map { page in
            var copy = page
            if let resolved = client.iconURL(page.url) {
                copy.url = resolved.absoluteString
            }
            return copy
        }
        return chapter
    }

    func saveComicProgress(mode: ModeID, _ progress: ComicProgressRequest) async throws {
        try await client.saveComicProgress(mode: mode, progress)
    }

    func comicSources(mode: ModeID) async throws -> ComicSourcesData {
        try await client.comicSources(mode: mode)
    }

    func addComicRepo(mode: ModeID, url: String) async throws -> ComicRepoSubscriptionData {
        try await client.addComicRepo(mode: mode, url: url)
    }

    func refreshComicRepo(mode: ModeID, url: String) async throws -> ComicRepoSubscriptionData {
        try await client.refreshComicRepo(mode: mode, url: url)
    }

    func removeComicRepo(mode: ModeID, url: String) async throws {
        try await client.removeComicRepo(mode: mode, url: url)
    }

    func installComicSource(
        mode: ModeID,
        url: String = "",
        script: String = "",
        repoUrl: String = "",
        allowLocal: Bool = false
    ) async throws -> ComicSourceMetaData {
        try await client.installComicSource(mode: mode, url: url, script: script, repoUrl: repoUrl, allowLocal: allowLocal)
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
        try await client.updateComicSource(
            mode: mode,
            key: key,
            enabled: enabled,
            allowLocal: allowLocal,
            networkMode: networkMode,
            proxyUrl: proxyUrl,
            settings: settings,
            callbackKey: callbackKey
        )
    }

    func removeComicSource(mode: ModeID, key: String) async throws {
        try await client.removeComicSource(mode: mode, key: key)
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
        try await client.authComicSource(
            mode: mode,
            key: key,
            action: action,
            username: username,
            password: password,
            cookie: cookie,
            url: url,
            userAgent: userAgent
        )
    }

    func comicPrompts(mode: ModeID, drain: Bool = false, source: String = "") async throws -> ComicPromptsResponse {
        try await client.comicPrompts(mode: mode, drain: drain, source: source)
    }

    func respondComicPrompt(mode: ModeID, id: String, reply: CoreComicPromptReplyRequest) async throws {
        try await client.respondComicPrompt(mode: mode, id: id, reply: reply)
    }

    func comicShelf(mode: ModeID) async throws -> [ComicShelfEntryData] {
        try await client.comicShelf(mode: mode)
    }

    func checkComicShelfUpdates(mode: ModeID) async throws -> [ComicShelfEntryData] {
        try await client.checkComicShelfUpdates(mode: mode)
    }

    func search(query: String, mode: ModeID?, cursor: String) async throws -> [SearchSectionData] {
        let response = try await client.search(query: query, mode: mode, cursor: cursor)
        return searchSections(response)
    }

    func hotKeywords(for mode: ModeID) async throws -> [String] {
        try await client.suggest(query: "", mode: mode).hot
    }

    func history(limit: Int) async throws -> [MediaCard] {
        try await client.history(limit: limit).map(card)
    }

    func play(
        _ card: MediaCard,
        routeId: String = "",
        episodeIndex: Int = 0,
        episodeId: String = "",
        quality: String = "",
        audioQuality: String = "",
        audioTrack: String = "",
        keepLive: Bool = false
    ) async throws -> PlaySessionData {
        let wire = wireCard(card)
        let request = CorePlayRequest(
            source: wire.source, id: card.id, routeId: routeId, episodeIndex: episodeIndex,
            episodeId: episodeId, quality: quality, audioQuality: audioQuality, audioTrack: audioTrack, extra: card.extra,
            keepLive: keepLive ? true : nil
        )
        return playSession(try await client.play(request: request))
    }

    func tvboxSources() async throws -> [TvboxSourceItem] {
        Self.tvboxSources(try await client.tvboxSources())
    }

    func liveGroups() async throws -> [LiveGroupItem] {
        try await client.liveGroups().map { group in
            LiveGroupItem(name: group.name, channels: group.channels.map { channel in
                LiveChannelItem(
                    id: channel.id, name: channel.name,
                    logoURL: client.imageURL(for: channel.logo, source: ModeID.tvbox.rawValue),
                    streamURLs: channel.urls
                )
            })
        }
    }

    func diskList(sourceId: String, path: String) async throws -> [DiskEntryItem] {
        try await client.diskList(sourceId: sourceId, path: path).map { entry in
            DiskEntryItem(
                id: entry.id, name: entry.name, path: entry.path, isDirectory: entry.isDir, isVideo: entry.isVideo,
                sizeBytes: entry.size, coverURL: client.imageURL(for: entry.cover, source: ModeID.tvbox.rawValue)
            )
        }
    }

    func companionStatus() async throws -> CompanionStatusSnapshot {
        Self.companionSnapshot(try await client.companionStatus())
    }

    func settings(local: AppSettings) async throws -> AppSettings {
        Self.appSettings(from: try await client.settings(), local: local)
    }

    func saveSettings(_ settings: AppSettings) async throws -> AppSettings {
        let base = try await client.settings()
        let saved = try await client.saveSettings(Self.coreSettings(from: settings, base: base))
        return Self.appSettings(from: saved, local: settings)
    }

    func douyinShareFriends() async throws -> [DouyinShareFriendItem] {
        try await client.douyinShareFriends().map(douyinShareFriend)
    }

    func shareDouyinVideo(videoId: String, to friend: DouyinShareFriendItem, note: String) async throws -> DouyinShareSendResult {
        let avatar = friend.rawAvatarURL.isEmpty ? client.rawImageURL(friend.avatarURL) : friend.rawAvatarURL
        let result = try await client.shareDouyinVideo(CoreDouyinShareRequest(
            videoId: videoId,
            targetId: friend.id,
            name: friend.name,
            avatar: avatar,
            group: friend.isGroup,
            note: note
        ))
        return DouyinShareSendResult(
            ok: result.ok,
            unconfirmed: result.unconfirmed,
            noteError: result.noteError,
            message: result.message
        )
    }

    func douyinShareFriend(_ wire: CoreDouyinShareFriend) -> DouyinShareFriendItem {
        let avatarURL = resolveCardImageURL(wire.avatar, source: ModeID.douyin.rawValue)
        let rawAvatar = client.rawImageURL(avatarURL)
        return DouyinShareFriendItem(
            id: wire.id,
            uid: wire.uid,
            name: wire.name.isEmpty ? (wire.nickname.isEmpty ? "抖音用户" : wire.nickname) : wire.name,
            nickname: wire.nickname,
            avatarURL: avatarURL,
            rawAvatarURL: rawAvatar,
            isGroup: wire.group,
            artworkMood: Self.mood(seed: "douyin-friend/\(wire.group ? "g" : "u")/\(wire.id)")
        )
    }

    // MARK: - Cards

    func card(_ wire: CoreMediaCard) -> MediaCard {
        let mode = wire.source
        let categoryTag: String
        if mode == .hongguo {
            let ctLabel = wire.extra["contentTypeLabel"]?.stringValue ?? ""
            let isTrackBadge = wire.badge == "待上线"
                || (wire.badge.contains("共") && wire.badge.contains("季"))
                || ["已看完", "继续观看", "查看剧集", "已追剧", "红果", "番茄", "两端"].contains(wire.badge)
            if !ctLabel.isEmpty {
                categoryTag = ctLabel
            } else if !isTrackBadge && !wire.badge.isEmpty {
                categoryTag = wire.badge
            } else {
                categoryTag = ""
            }
        } else {
            categoryTag = ""
        }
        let resolvedIsLive: Bool
        if mode == .live {
            let rawState = (wire.extra["liveStatus"]?.stringValue ?? wire.extra["state"]?.stringValue ?? "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
                .lowercased()
            if !rawState.isEmpty {
                resolvedIsLive = rawState == "live"
            } else if wire.badge.contains("轮播") || wire.badge.contains("未开播") || wire.badge.contains("离线") || wire.badge.contains("下播") {
                resolvedIsLive = false
            } else {
                resolvedIsLive = wire.isLive
            }
        } else {
            resolvedIsLive = wire.isLive
        }
        return MediaCard(
            id: wire.id,
            source: mode,
            title: wire.title,
            subtitle: wire.subtitle,
            author: wire.author,
            authorId: wire.authorId,
            aspect: MediaAspect(rawValue: wire.aspect) ?? (wire.isVertical ? .vertical : .landscape),
            badge: wire.badge,
            categoryTag: categoryTag,
            score: wire.score,
            durationSec: wire.durationSec,
            progressSec: wire.progressSec,
            episode: wire.episode,
            totalEpisodes: wire.totalEpisodes,
            isLive: resolvedIsLive,
            isVertical: wire.isVertical,
            viewerCountText: wire.extra["viewCount"]?.stringValue
                ?? wire.extra["viewCount"]?.intValue.map(MediaFormat.compactCount)
                ?? "",
            likeCountText: (wire.extra["likeCount"]?.intValue ?? wire.extra["likes"]?.intValue).map(MediaFormat.compactCount) ?? "",
            commentCountText: (wire.extra["commentCount"]?.intValue ?? wire.extra["comments"]?.intValue).map(MediaFormat.compactCount) ?? "",
            publishedText: wire.extra["pubTime"]?.stringValue ?? "",
            artworkMood: Self.mood(seed: wire.source.rawValue + "/" + wire.id),
            artworkMonogram: Self.monogram(wire.title),
            coverURL: resolveCardImageURL(wire.cover, source: wire.source.rawValue),
            ref: wire.ref,
            extra: resolveExtraImages(wire.extra, source: wire.source.rawValue),
            authorAvatarURL: resolveCardImageURL(wire.extra["authorAvatar"]?.stringValue ?? "", source: wire.source.rawValue)
        )
    }

    private func resolveCardImageURL(_ raw: String, source: String) -> URL? {
        guard !raw.isEmpty else { return nil }
        if raw.hasPrefix("/") {
            return client.tokenizedURL(raw)
        }
        return client.imageURL(for: raw, source: source)
    }

    /// Resolves nested image URLs (`media`, `linkCard.thumbUrl`, `quoted.authorAvatar`,
    /// `quoted.posterUrl`, `questionImages`) against the core endpoint so relative `/api/v1/image` paths load live.
    private func resolveExtraImages(_ extra: [String: JSONValue], source: String) -> [String: JSONValue] {
        guard extra["media"] != nil || extra["linkCard"] != nil || extra["quoted"] != nil || extra["questionImages"] != nil else {
            return extra
        }
        var out = extra
        func resolveString(_ raw: String?) -> String? {
            guard let raw, !raw.isEmpty else { return nil }
            return resolveCardImageURL(raw, source: source)?.absoluteString ?? raw
        }
        if case .array(let items) = out["media"] {
            out["media"] = .array(items.map { item in
                guard case .object(var dict) = item else { return item }
                if let resolved = resolveString(dict["url"]?.stringValue) {
                    dict["url"] = .string(resolved)
                }
                return .object(dict)
            })
        }
        if case .array(let qImgs) = out["questionImages"] {
            out["questionImages"] = .array(qImgs.map { item in
                guard let resolved = resolveString(item.stringValue) else { return item }
                return .string(resolved)
            })
        }
        if case .object(var lc) = out["linkCard"] {
            if let resolved = resolveString(lc["thumbUrl"]?.stringValue) {
                lc["thumbUrl"] = .string(resolved)
            }
            out["linkCard"] = .object(lc)
        }
        if case .object(var q) = out["quoted"] {
            if let resolved = resolveString(q["authorAvatar"]?.stringValue) {
                q["authorAvatar"] = .string(resolved)
            }
            if let resolved = resolveString(q["posterUrl"]?.stringValue) {
                q["posterUrl"] = .string(resolved)
            }
            out["quoted"] = .object(q)
        }
        return out
    }

    /// The card as the core reads it back in a detail, play or progress request.
    func wireCard(_ card: MediaCard) -> CoreMediaCard {
        CoreMediaCard(
            source: card.source,
            id: card.id,
            title: card.title,
            subtitle: card.subtitle,
            author: card.author,
            authorId: card.authorId,
            cover: card.coverURL?.absoluteString ?? "",
            aspect: card.aspect.rawValue,
            badge: card.badge,
            score: card.score,
            durationSec: card.durationSec,
            progressSec: card.progressSec,
            episode: card.episode,
            totalEpisodes: card.totalEpisodes,
            ref: card.ref,
            isLive: card.isLive,
            isVertical: card.isVertical,
            extra: card.extra
        )
    }

    /// The same mood for the same card on every launch (FNV-1a, not the per-process `hashValue`),
    /// so placeholder art never changes under a card.
    static func mood(seed: String) -> ArtworkMood {
        var hash: UInt64 = 0xcbf2_9ce4_8422_2325
        for byte in seed.utf8 {
            hash ^= UInt64(byte)
            hash = hash &* 0x0000_0100_0000_01b3
        }
        let all = ArtworkMood.allCases
        return all[Int(hash % UInt64(all.count))]
    }

    static func monogram(_ title: String) -> String {
        title.trimmingCharacters(in: .whitespacesAndNewlines).first.map(String.init) ?? "M"
    }

    // MARK: - Browsing

    static func channelTab(_ wire: CoreChannelTab, mode: ModeID) -> ChannelTab {
        // Hongguo's "recommend" (刷剧) swipes drama after drama, as Douyin's 推荐 does. The core lists it
        // as short_feed now and 推荐's posters as "discover" (#935); older cores listed it as a grid.
        let kind = mode == .hongguo && wire.id == "recommend" ? .dramaFeed : channelKind(wire.kind, mode: mode)
        return ChannelTab(id: wire.id, title: wire.title, kind: kind)
    }

    static func channelKind(_ kind: String, mode: ModeID) -> ChannelKind {
        switch kind {
        case "short_feed": return mode == .hongguo ? .dramaFeed : .shortFeed
        case "live": return .live
        case "sources", "disk": return .sources
        default:
            switch mode.content {
            case .reader: return .books
            case .audio: return .audio
            case .feed: return kind == "shelves" ? .shelves : .grid
            case .comic, .shortVideo, .drama, .video: return kind == "grid" || kind == "mine" ? .grid : .shelves
            }
        }
    }

    func feedResult(_ page: CoreFeedPage, mode: ModeID, channelId: String) -> PagedFeedResult {
        let filters = page.filters.map { group in
            FilterGroupItem(key: group.key, label: group.label, options: group.options.map {
                FilterOptionItem(value: $0.value, label: $0.label)
            })
        }
        let shelves = page.shelves.map { shelf in
            let items = shelf.items.map(card)
            return MediaShelf(
                id: shelf.id, title: shelf.title, subtitle: "",
                aspect: MediaAspect(rawValue: shelf.aspect) ?? items.first?.aspect ?? .landscape,
                items: items
            )
        }
        let rawItems = page.items.map(card)
        let gridItems = (mode == .hongguo && channelId == "track")
            ? HongguoSeasonGrouper.group(rawItems)
            : rawItems
        let snapshot = FeedSnapshot(
            mode: mode,
            channelId: channelId,
            hero: page.hero.map(card),
            filterChips: filters.first?.options.map(\.label) ?? [],
            shelves: shelves,
            gridItems: gridItems
        )
        return PagedFeedResult(snapshot: snapshot, filters: filters, nextCursor: page.nextCursor, hasMore: page.hasMore)
    }

    func detail(_ wire: CoreDetail) -> MediaDetailData {
        let main = card(wire.card)
        let routes = wire.routes.map { route in
            MediaRoute(id: route.id, name: route.name, qualityHint: "", episodes: route.episodes.map { episode in
                EpisodeItem(
                    index: episode.index, id: episode.id, title: episode.title, durationSec: episode.durationSec,
                    isCurrent: route.id == wire.resumeRouteId && episode.index == wire.resumeEpisodeIndex, badge: ""
                )
            })
        }
        let activeRouteEpisodes = routes.first(where: { $0.id == wire.resumeRouteId })?.episodes ?? routes.first?.episodes ?? []
        let (seasons, activeSeasonIndex) = parseSeasons(wire: wire, main: main, routes: routes, activeEpisodes: activeRouteEpisodes)
        var metaParts: [String] = []
        if seasons.count > 1 {
            metaParts.append("更新至 \(seasons.count) 季")
        }
        metaParts.append(contentsOf: ([wire.year, wire.area] + wire.tags.prefix(2)).filter { !$0.isEmpty })
        let meta = metaParts.joined(separator: " · ")

        let relatedCards: [MediaCard]
        if seasons.count > 1 {
            let seasonIds = Set(seasons.map(\.seriesId).filter { !$0.isEmpty })
            relatedCards = wire.related
                .filter { rel in
                    rel.extra["adaptationKind"]?.stringValue != "season" && !seasonIds.contains(rel.id)
                }
                .map(card)
        } else {
            relatedCards = wire.related.map(card)
        }

        return MediaDetailData(
            card: main,
            seriesTitle: main.title,
            seriesMeta: meta,
            studioName: main.author,
            description: wire.description,
            year: wire.year,
            area: wire.area,
            tags: wire.tags,
            actors: wire.actors,
            castMembers: wire.actors.enumerated().map { index, name in
                CastMember(id: "\(main.id)-cast-\(index)", name: name, role: "演员", mood: Self.mood(seed: name), followed: false)
            },
            seasons: seasons,
            activeSeasonIndex: activeSeasonIndex,
            originalNovelCard: nil,
            routes: routes,
            resumeRouteId: wire.resumeRouteId,
            resumeEpisodeIndex: wire.resumeEpisodeIndex,
            resumePositionSec: wire.resumePositionSec,
            collected: wire.collected,
            followed: wire.followed,
            related: relatedCards,
            comments: [],
            postBody: wire.postBody.map { postBody($0, source: wire.card.source.rawValue) }
        )
    }

    /// The post's pictures through the image proxy; an image block whose picture has no URL is dropped.
    func postBody(_ wire: CorePostBody, source: String) -> MediaPostBody {
        var images: [URL] = []
        var position: [Int: Int] = [:]
        for (i, raw) in wire.images.enumerated() {
            if let url = client.imageURL(for: raw, source: source) {
                position[i] = images.count
                images.append(url)
            }
        }
        let blocks: [MediaPostBody.Block] = wire.blocks.compactMap { block in
            if block.kind == "image" {
                return position[block.imageIndex].map { .image(index: $0, ratio: block.ratio) }
            }
            let text = block.runs.map(\.text).joined()
            return text.isEmpty ? nil : .text(kind: block.kind, text: text)
        }
        return MediaPostBody(title: wire.title, images: images, blocks: blocks)
    }

    private func parseSeasons(wire: CoreDetail, main: MediaCard, routes: [MediaRoute], activeEpisodes: [EpisodeItem]) -> ([SeasonItem], Int) {
        let followText = wire.card.extra["followCount"]?.intValue.flatMap { $0 > 0 ? MediaFormat.compactCount($0) : nil } ?? ""
        let routeEpisodesBySeasonId: [String: [EpisodeItem]] = Dictionary(
            routes.compactMap { route -> (String, [EpisodeItem])? in
                guard route.id.hasPrefix("season:") else { return nil }
                let sid = String(route.id.dropFirst("season:".count))
                guard !sid.isEmpty, !route.episodes.isEmpty else { return nil }
                return (sid, route.episodes)
            },
            uniquingKeysWith: { first, _ in first }
        )
        if let rawSeasons = wire.card.extra["seasons"]?.arrayValue, rawSeasons.count >= 2 {
            var activeIdx = 0
            let items: [SeasonItem] = rawSeasons.enumerated().compactMap { idx, entry in
                let sid = entry["id"]?.stringValue ?? ""
                let title = entry["title"]?.stringValue ?? ""
                let number = entry["seasonNumber"]?.intValue ?? (idx + 1)
                let label = entry["label"]?.stringValue ?? "第 \(number) 季"
                let isCurrent = (entry["current"]?.boolValue ?? false) || (!sid.isEmpty && sid == main.id)
                if isCurrent { activeIdx = idx }
                let seasonEpisodes = routeEpisodesBySeasonId[sid] ?? (isCurrent ? activeEpisodes : [])
                let epCount = entry["episodeCount"]?.intValue ?? (seasonEpisodes.isEmpty ? (isCurrent ? main.totalEpisodes : 0) : seasonEpisodes.count)
                let rawCover = entry["cover"]?.stringValue ?? ""
                let coverURL = rawCover.isEmpty ? (isCurrent ? main.coverURL : nil) : client.imageURL(for: rawCover, source: main.source.rawValue)
                let upcoming = entry["upcoming"]?.boolValue ?? false
                let statusText = entry["statusText"]?.stringValue ?? ""
                return SeasonItem(
                    seasonNumber: number,
                    label: label,
                    title: title.isEmpty ? main.title : title,
                    episodeCount: max(epCount, seasonEpisodes.count),
                    score: isCurrent ? main.score : "",
                    ratingCountText: "",
                    heatValueText: "",
                    heatLabel: "",
                    collectCountText: isCurrent ? followText : "",
                    description: isCurrent ? wire.description : statusText,
                    mood: isCurrent ? main.artworkMood : Self.mood(seed: "\(main.source.rawValue)/\(sid)"),
                    monogram: Self.monogram(title.isEmpty ? label : title),
                    episodes: seasonEpisodes,
                    seriesId: sid,
                    coverURL: coverURL,
                    isUpcoming: upcoming,
                    statusText: statusText
                )
            }
            if items.count >= 2 {
                return (items, activeIdx)
            }
        }

        // Synthesize seasons from multi-season routes on Hongguo when extra["seasons"] is absent.
        if main.source == .hongguo, routes.count > 1 {
            var activeIdx = 0
            let items: [SeasonItem] = routes.enumerated().map { idx, route in
                let sid = route.id.hasPrefix("season:") ? String(route.id.dropFirst("season:".count)) : route.id
                let isCurrent = route.id == wire.resumeRouteId || (!sid.isEmpty && sid == main.id)
                if isCurrent { activeIdx = idx }
                let num = Self.seasonNumber(from: route.name) ?? (idx + 1)
                let label = route.name.isEmpty ? "第 \(num) 季" : route.name
                return SeasonItem(
                    seasonNumber: num,
                    label: label,
                    title: main.title,
                    episodeCount: route.episodes.count,
                    score: isCurrent ? main.score : "",
                    ratingCountText: "",
                    heatValueText: "",
                    heatLabel: "",
                    collectCountText: isCurrent ? followText : "",
                    description: isCurrent ? wire.description : "",
                    mood: isCurrent ? main.artworkMood : Self.mood(seed: "\(main.source.rawValue)/\(sid)"),
                    monogram: Self.monogram(label),
                    episodes: route.episodes,
                    seriesId: sid,
                    coverURL: isCurrent ? main.coverURL : nil,
                    isUpcoming: false,
                    statusText: ""
                )
            }
            return (items, activeIdx)
        }

        // Fallback when core returns season adaptations only in `related`.
        let seasonRelated = wire.related.filter { rel in
            rel.extra["adaptationKind"]?.stringValue == "season"
                || rel.badge.contains("季") && rel.subtitle.contains("同系列")
        }
        guard !seasonRelated.isEmpty else { return ([], 0) }

        var allCards: [(card: CoreMediaCard, label: String, number: Int, current: Bool)] = [
            (wire.card, Self.seasonNumber(from: wire.card.title).map { "第 \($0) 季" } ?? "第 1 季",
             Self.seasonNumber(from: wire.card.title) ?? 1, true)
        ]
        for rel in seasonRelated {
            let lbl = rel.extra["seasonLabel"]?.stringValue ?? rel.badge
            let num = Self.seasonNumber(from: lbl) ?? Self.seasonNumber(from: rel.title) ?? (allCards.count + 1)
            allCards.append((rel, lbl.isEmpty ? "第 \(num) 季" : lbl, num, false))
        }
        allCards.sort { $0.number < $1.number }
        var activeIdx = 0
        let items: [SeasonItem] = allCards.enumerated().map { idx, entry in
            if entry.current { activeIdx = idx }
            let mapped = card(entry.card)
            let upcoming = entry.card.extra["reservationOnly"]?.boolValue ?? (entry.card.badge == "待上线")
            return SeasonItem(
                seasonNumber: entry.number,
                label: entry.label,
                title: mapped.title,
                episodeCount: entry.current ? max(activeEpisodes.count, mapped.totalEpisodes) : mapped.totalEpisodes,
                score: mapped.score,
                ratingCountText: "",
                heatValueText: "",
                heatLabel: "",
                collectCountText: "",
                description: entry.current ? wire.description : mapped.subtitle,
                mood: mapped.artworkMood,
                monogram: mapped.artworkMonogram,
                episodes: entry.current ? activeEpisodes : [],
                seriesId: mapped.id,
                coverURL: mapped.coverURL,
                isUpcoming: upcoming,
                statusText: mapped.subtitle
            )
        }
        return (items, activeIdx)
    }

    private static func seasonNumber(from text: String) -> Int? {
        guard let range = text.range(of: #"第\s*([0-9一二三四五六七八九十]+)\s*季"#, options: .regularExpression) else {
            return nil
        }
        let token = text[range]
            .replacingOccurrences(of: "第", with: "")
            .replacingOccurrences(of: "季", with: "")
            .trimmingCharacters(in: .whitespaces)
        if let n = Int(token) { return n }
        let cn: [String: Int] = ["一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10]
        return cn[token]
    }

    func commentResult(_ page: CoreCommentPage, source: ModeID) -> PagedCommentResult {
        PagedCommentResult(
            items: page.items.map { commentItem($0, source: source) },
            nextCursor: page.nextCursor, hasMore: page.hasMore, canPost: page.canPost,
            totalCount: Int(clamping: page.total)
        )
    }

    func commentItem(_ comment: CoreComment, source: ModeID) -> CommentItem {
        CommentItem(
            id: comment.id,
            author: comment.author,
            location: comment.location,
            text: comment.text,
            timeText: comment.timeText,
            likeCount: Int(clamping: comment.likeCount),
            liked: comment.liked,
            isPinned: comment.pinned,
            replies: comment.replies.enumerated().map { index, reply in
                CommentReplyItem(
                    id: reply.id.isEmpty ? "\(comment.id)-\(index)" : reply.id,
                    author: reply.author,
                    text: reply.text,
                    timeText: reply.timeText,
                    avatarURL: client.imageURL(for: reply.avatar, source: source.rawValue),
                    avatarMood: Self.mood(seed: reply.author),
                    replyTo: reply.replyTo,
                    location: reply.location,
                    likeCount: Int(clamping: reply.likeCount),
                    liked: reply.liked,
                    imageURLs: reply.images.compactMap { client.imageURL(for: $0, source: source.rawValue) },
                    segments: commentSegments(reply.segments, source: source)
                )
            },
            avatarMood: Self.mood(seed: comment.author),
            avatarURL: client.imageURL(for: comment.avatar, source: source.rawValue),
            imageURLs: comment.images.compactMap { client.imageURL(for: $0, source: source.rawValue) },
            replyCount: Int(clamping: comment.replyCount),
            level: comment.level,
            isVIP: comment.vip,
            isAuthor: comment.isAuthor,
            replyTo: comment.replyTo,
            score: comment.score,
            segments: commentSegments(comment.segments, source: source)
        )
    }

    /// An emote's picture loads like any image; a link keeps its own address.
    func commentSegments(_ wire: [CoreCommentSegment], source: ModeID) -> [CommentSegment] {
        wire.map { seg in
            let kind = CommentSegment.Kind(rawValue: seg.kind) ?? .text
            let url: URL? = switch kind {
            case .emote: client.imageURL(for: seg.url, source: source.rawValue)
            case .url: URL(string: seg.url)
            case .text, .mention, .search: nil
            }
            return CommentSegment(kind: kind, text: seg.text, url: url, size: seg.size)
        }
    }

    func chapter(_ wire: CoreReadChapter, source: ModeID) -> ReadChapterData {
        var data = Self.chapter(wire)
        data.images = wire.images.compactMap { img in
            let resolved = img.url.hasPrefix("/")
                ? client.tokenizedURL(img.url)
                : client.imageURL(for: img.url, source: source.rawValue)
            guard let resolved else { return nil }
            return ReadChapterImage(index: img.index, url: resolved, ratio: img.ratio)
        }
        return data
    }

    static func chapter(_ wire: CoreReadChapter) -> ReadChapterData {
        ReadChapterData(
            bookId: wire.bookId,
            bookTitle: wire.bookTitle,
            author: "",
            chapterIndex: wire.index,
            totalChapters: wire.total,
            title: wire.title,
            wordCount: wire.paragraphs.reduce(0) { $0 + $1.count },
            paragraphs: wire.paragraphs,
            tocTitles: [],
            itemId: wire.itemId,
            prevItemId: wire.prevId,
            nextItemId: wire.nextId,
            resumeParagraph: wire.paragraph,
            locked: wire.locked,
            notice: wire.notice,
            images: wire.images.compactMap { img in
                guard let url = URL(string: img.url) else { return nil }
                return ReadChapterImage(index: img.index, url: url, ratio: img.ratio)
            },
            bookStatus: wire.bookStatus
        )
    }

    func searchSections(_ response: CoreSearchResponse) -> [SearchSectionData] {
        response.sections.enumerated().map { index, section in
            SearchSectionData(
                id: "\(section.source.rawValue)#\(section.kind)#\(index)",
                source: section.source,
                title: section.label,
                items: section.items.map(card),
                errorMessage: section.error,
                errorCode: section.errorCode,
                nextCursor: section.nextCursor
            )
        }
    }

    func mapModeStatuses(_ modes: [CoreModeInfo], auth: CoreAuthStatus) -> [ModeID: ModeStatusInfo] {
        var out: [ModeID: ModeStatusInfo] = [:]
        for info in modes {
            let mode = info.id
            let state = auth.modes[info.id.rawValue]
            out[mode] = ModeStatusInfo(
                mode: mode,
                signedIn: state?.signedIn ?? info.signedIn,
                accountName: state?.account ?? "",
                proxyReady: !info.needsProxy || info.ready
            )
        }
        return out
    }

    // MARK: - Playback

    func playSession(_ wire: CorePlaySession) -> PlaySessionData {
        let source = wire.source.rawValue
        let main = MediaCard(
            id: wire.id, source: wire.source, title: wire.title, subtitle: wire.subtitle,
            author: wire.author, authorId: wire.authorId,
            aspect: wire.isVertical ? .vertical : .landscape, badge: "", categoryTag: "", score: "",
            durationSec: wire.durationSec, progressSec: wire.resumePositionSec, episode: wire.currentEpisodeIndex + 1,
            totalEpisodes: wire.episodes.count, isLive: wire.isLive, isVertical: wire.isVertical,
            viewerCountText: "", likeCountText: MediaFormat.compactCount(Int(clamping: wire.actions.likeCount)),
            commentCountText: MediaFormat.compactCount(Int(clamping: wire.actions.commentCount)), publishedText: "",
            artworkMood: Self.mood(seed: source + "/" + wire.id), artworkMonogram: Self.monogram(wire.title),
            coverURL: client.imageURL(for: wire.cover, source: source),
            authorAvatarURL: client.imageURL(for: wire.authorAvatar, source: source)
        )
        let options = { (list: [CoreQuality]) in list.map { PlayOptionItem(id: $0.id, label: $0.label, active: $0.active) } }
        return PlaySessionData(
            sessionId: wire.sessionId,
            card: main,
            authorAvatarURL: main.authorAvatarURL,
            streamURL: URL(string: wire.streamUrl),
            streamKind: PlayStreamKind(rawValue: wire.streamType) ?? .progressive,
            headers: wire.headers,
            audioURL: wire.audioUrl.isEmpty ? nil : URL(string: wire.audioUrl),
            volumeGain: wire.volumeGain > 0 ? Float(wire.volumeGain) : 1,
            aspectRatio: wire.aspectRatio > 0 ? CGFloat(wire.aspectRatio) : (wire.isVertical ? 9.0 / 16.0 : 16.0 / 9.0),
            durationSec: wire.durationSec,
            resumePositionSec: wire.resumePositionSec,
            skipIntroSec: wire.skipIntroSec,
            skipOutroSec: wire.skipOutroSec,
            qualities: options(wire.qualities),
            audioQualities: options(wire.audioQualities),
            audioTracks: options(wire.audioTracks),
            routes: wire.routes.map { PlayOptionItem(id: $0.id, label: $0.name, active: $0.active) },
            episodes: wire.episodes.map { episode in
                EpisodeItem(
                    index: episode.index, id: episode.id, title: episode.title, durationSec: episode.durationSec,
                    isCurrent: episode.index == wire.currentEpisodeIndex, badge: ""
                )
            },
            currentEpisodeIndex: wire.currentEpisodeIndex,
            chapters: wire.chapters.map { ChapterMarkerItem(title: $0.title, startSec: $0.startSec, endSec: $0.endSec) },
            subtitles: wire.subtitles.map { subtitle in
                SubtitleTrackItem(
                    id: subtitle.id, label: subtitle.label, language: subtitle.lang,
                    url: client.tokenizedURL(subtitle.url), isSRT: subtitle.format == "srt", bilingual: subtitle.bilingual
                )
            },
            danmaku: DanmakuSourceInfo(
                supported: wire.danmaku.supported, isLive: wire.danmaku.mode == "live",
                endpoint: wire.danmaku.endpoint, wsEndpoint: wire.danmaku.wsEndpoint
            ),
            actions: PlayActionState(
                canLike: wire.actions.canLike, liked: wire.actions.liked,
                canCollect: wire.actions.canCollect, collected: wire.actions.collected,
                canFollow: wire.actions.canFollow, followed: wire.actions.followed,
                coined: wire.actions.coined,
                likeCount: Int(clamping: wire.actions.likeCount),
                coinCount: Int(clamping: wire.actions.coinCount),
                favoriteCount: Int(clamping: wire.actions.favoriteCount),
                shareCount: Int(clamping: wire.actions.shareCount),
                commentCount: Int(clamping: wire.actions.commentCount)
            ),
            nextCard: wire.nextCard.map(card)
        )
    }

    // MARK: - Offline downloads

    /// The download as a card, tagged with `offlineJobId` so players hide their own download button.
    func offlineCard(_ item: CoreDownloadItem) -> MediaCard {
        card(CoreMediaCard(
            source: item.source, id: item.id, title: item.title, subtitle: item.subtitle, author: item.author,
            cover: item.cover, aspect: item.aspect, episode: item.episodeIndex + 1,
            isVertical: item.aspect == MediaAspect.vertical.rawValue, extra: ["offlineJobId": .string(item.jobId)]
        ))
    }

    /// A local session for a finished download: no core play session, nothing fetched from the site.
    func offlineSession(_ item: CoreDownloadItem) -> PlaySessionData? {
        guard let url = item.offlinePlaybackURL(resolve: client.tokenizedURL) else { return nil }
        let main = offlineCard(item)
        return PlaySessionData(
            sessionId: "", card: main, authorAvatarURL: nil, streamURL: url,
            streamKind: url.isFileURL ? .progressive : (PlayStreamKind(rawValue: item.streamType) ?? .hls),
            headers: [:], audioURL: nil, volumeGain: 1,
            aspectRatio: main.isVertical ? 9.0 / 16.0 : 16.0 / 9.0,
            durationSec: 0, resumePositionSec: 0, skipIntroSec: 0, skipOutroSec: 0,
            qualities: [], audioQualities: [], routes: [], episodes: [], currentEpisodeIndex: 0,
            chapters: [], subtitles: [],
            danmaku: DanmakuSourceInfo(supported: false, isLive: false, endpoint: "", wsEndpoint: ""),
            actions: PlayActionState(
                canLike: false, liked: false, canCollect: false, collected: false,
                canFollow: false, followed: false, likeCount: 0, commentCount: 0
            ),
            nextCard: nil
        )
    }

    // MARK: - MyTV & companion

    static func tvboxSources(_ wire: CoreTvboxSources) -> [TvboxSourceItem] {
        let subscriptions = wire.subscriptions.map { entry in
            TvboxSourceItem(
                id: entry.id, name: entry.name, kindLabel: "订阅源", url: entry.url,
                active: entry.active || (!wire.activeSubId.isEmpty && entry.id == wire.activeSubId)
            )
        }
        let disks = wire.disks.map { entry in
            TvboxSourceItem(
                id: entry.id, name: entry.name, kindLabel: entry.kind.isEmpty ? "网盘" : "网盘 · \(entry.kind)",
                url: entry.url, active: false
            )
        }
        let lives = wire.lives.map { entry in
            TvboxSourceItem(
                id: entry.id, name: entry.name, kindLabel: entry.fromSub ? "直播 · 随订阅" : "直播源",
                url: entry.url, active: false
            )
        }
        return subscriptions + disks + lives
    }

    static func companionSnapshot(_ wire: CoreCompanionStatus) -> CompanionStatusSnapshot {
        var devices = wire.saved.map { saved in
            CompanionDevice(
                id: saved.peerId, name: saved.peerName, host: saved.host, port: saved.port, version: saved.version,
                online: saved.online, active: saved.active, capabilities: saved.capabilities,
                lastSyncText: syncText(saved.lastSyncAt)
            )
        }
        if devices.isEmpty, wire.paired {
            devices = [CompanionDevice(
                id: wire.peerId, name: wire.peerName, host: wire.host, port: wire.port, version: "",
                online: wire.online, active: true, capabilities: wire.capabilities, lastSyncText: syncText(wire.lastSyncAt)
            )]
        }
        return CompanionStatusSnapshot(
            paired: wire.paired, online: wire.online, activePeerId: wire.peerId, activePeerName: wire.peerName,
            capabilities: wire.capabilities, devices: devices
        )
    }

    /// "12-03 18:00 同步" in the device's time zone, or "尚未同步".
    static func syncText(_ rfc3339: String, timeZone: TimeZone = .current) -> String {
        guard !rfc3339.isEmpty, let date = ISO8601DateFormatter().date(from: rfc3339) else { return "尚未同步" }
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "zh_CN")
        formatter.timeZone = timeZone
        formatter.dateFormat = "MM-dd HH:mm"
        return formatter.string(from: date) + " 同步"
    }

    // MARK: - Settings

    private static let scaleIDs: [(VideoScaleOption, String)] = [
        (.fitCenter, "fit_center"), (.fitTop, "fit_top"), (.cropZoom, "crop_zoom"), (.stretchFill, "stretch_fill"),
    ]

    /// The core's five Bilibili audio tiers (internal/bili audioTiers) with their settings-page labels.
    static let biliAudioTiers: [(label: String, wire: String)] = [
        ("杜比全景声", ""),
        ("Hi-Res 无损", "flac"),
        ("高音质 192K", "192k"),
        ("标准 132K", "132k"),
        ("流畅 64K", "64k"),
    ]

    private static let automaticQuality = "智能"

    static func appSettings(from core: CoreSettings, local: AppSettings) -> AppSettings {
        var app = local
        app.oledAmbientGlow = !core.oledBlack
        app.shortVideoScale = scaleIDs.first { $0.1 == core.shortVideoScale }?.0 ?? .fitCenter
        app.defaultMode = core.defaultMode.rawValue.isEmpty ? local.defaultMode : core.defaultMode
        app.autoplayNext = core.autoNext
        app.skipIntroOutro = core.skipIntroOutro
        app.loudnessNorm = core.loudnessNorm
        app.defaultSpeed = Float(core.defaultSpeed)
        app.danmakuEnabled = core.danmaku
        app.danmakuDensity = Float(core.danmakuDensity)
        app.danmakuFontScale = Float(core.danmakuSize)
        app.danmakuOpacity = Float(core.danmakuOpacity)
        app.danmakuArea = Float(core.danmakuArea)
        app.subtitlesEnabled = core.subtitles
        app.subtitlesBilingual = core.subtitleBilingual
        app.subtitleFontScale = Float(core.subtitleSize)
        app.preferredQuality = core.preferredQuality.isEmpty ? automaticQuality : core.preferredQuality
        app.biliAudioTier = biliAudioTiers.first { $0.wire == core.biliAudioQuality }?.label ?? biliAudioTiers[0].label
        app.skipLiveInShortFeed = core.skipLive
        app.hideDouyinPicks = core.hiddenDouyinChannels.contains("picks")
        app.tiktokRegion = core.tiktokRegion
        app.overseasProxyURL = core.proxyUrl
        app.tvboxUseProxy = core.tvboxUseProxy
        app.hideTVBoxDisk = core.hideTvboxDisk
        app.hiddenModes = Set(core.hiddenModes.filter { !$0.rawValue.isEmpty })
        app.newModesDisabled = core.newModesDisabled
        return app
    }

    /// `app` written over `base`, keeping what the app does not show (theme, danmaku
    /// block list) and the core's exact value where the app's
    /// Float matches it.
    static func coreSettings(from app: AppSettings, base: CoreSettings) -> CoreSettings {
        func keep(_ old: Double, _ new: Float) -> Double {
            Float(old) == new ? old : Double(new)
        }
        var core = base
        core.oledBlack = !app.oledAmbientGlow
        core.shortVideoScale = scaleIDs.first { $0.0 == app.shortVideoScale }?.1 ?? "fit_center"
        core.defaultMode = app.defaultMode
        core.autoNext = app.autoplayNext
        core.skipIntroOutro = app.skipIntroOutro
        core.loudnessNorm = app.loudnessNorm
        core.defaultSpeed = keep(base.defaultSpeed, app.defaultSpeed)
        core.danmaku = app.danmakuEnabled
        core.danmakuDensity = keep(base.danmakuDensity, app.danmakuDensity)
        core.danmakuSize = keep(base.danmakuSize, app.danmakuFontScale)
        core.danmakuOpacity = keep(base.danmakuOpacity, app.danmakuOpacity)
        core.danmakuArea = keep(base.danmakuArea, app.danmakuArea)
        core.subtitles = app.subtitlesEnabled
        core.subtitleBilingual = app.subtitlesBilingual
        core.subtitleSize = keep(base.subtitleSize, app.subtitleFontScale)
        core.preferredQuality = app.preferredQuality == automaticQuality ? "" : app.preferredQuality
        if let tier = biliAudioTiers.first(where: { $0.label == app.biliAudioTier }) {
            core.biliAudioQuality = tier.wire
        }
        core.skipLive = app.skipLiveInShortFeed
        core.hiddenDouyinChannels.removeAll { $0 == "picks" }
        if app.hideDouyinPicks { core.hiddenDouyinChannels.append("picks") }
        core.tiktokRegion = app.tiktokRegion
        core.proxyUrl = app.overseasProxyURL
        core.tvboxUseProxy = app.tvboxUseProxy
        core.hideTvboxDisk = app.hideTVBoxDisk
        // The core's order for modes still hidden, then newly hidden ones in the app's mode order.
        let kept = base.hiddenModes.filter(app.hiddenModes.contains)
        let added = app.hiddenModes.subtracting(kept)
        let known = ModeRegistry.shared.allModes.filter(added.contains)
        core.hiddenModes = kept + known + added.subtracting(known).sorted { $0.rawValue < $1.rawValue }
        core.newModesDisabled = app.newModesDisabled
        return core
    }
}

// MARK: - Hongguo Multi-Season Track Grouping (#1267)

/// Folds sibling seasons of one Hongguo drama in 追剧 into a single card, mirroring desktop `hgGroupBySeason`.
enum HongguoSeasonGrouper {
    struct TrackedSeason: Equatable, Sendable {
        let id, title, label, subtitle: String
        let seasonNumber, episode, totalEpisodes: Int
        let coverURL: URL?
        let isResume: Bool
    }

    private struct Parsed { var albumId, base, norm, unit: String; var num: Int; var explicit: Bool }
    private static let bracketRe = try! NSRegularExpression(pattern: #"[\(（\[【]\s*(?:第\s*([0-9一二三四五六七八九十百零两]+)\s*([季部期辑])|(?i:season|s)\s*([0-9]{1,2}))\s*[\)）\]】]"#)
    private static let tailRe = try! NSRegularExpression(pattern: #"(?i)[\s·:：\-—_/]*(?:第\s*([0-9一二三四五六七八九十百零两]+)\s*([季部期辑])|(?:season\s*|(?<=[^\x00-\x7F\s])s|\bs)([0-9]{1,2}))\s*$"#)

    static func group(_ cards: [MediaCard]) -> [MediaCard] {
        guard cards.count > 1 else { return cards }
        let parsed = cards.map(parse)
        let explicitBases = Set(cards.indices.filter { !isExcluded(cards[$0]) && parsed[$0].explicit }.map { parsed[$0].norm }.filter { !$0.isEmpty })
        var parent = Array(cards.indices), albumOwner: [String: Int] = [:], titleOwner: [String: Int] = [:]
        func find(_ x: Int) -> Int { var c = x; while parent[c] != c { parent[c] = parent[parent[c]]; c = parent[c] }; return c }
        func union(_ a: Int, _ b: Int) {
            var ra = find(a), rb = find(b)
            guard ra != rb else { return }
            if !parsed[ra].albumId.isEmpty && !parsed[rb].albumId.isEmpty && parsed[ra].albumId != parsed[rb].albumId { return }
            if ra > rb { swap(&ra, &rb) }
            parent[rb] = ra
        }
        for i in cards.indices where !isExcluded(cards[i]) {
            let p = parsed[i]
            if !p.albumId.isEmpty { if let prev = albumOwner[p.albumId] { union(prev, i) } else { albumOwner[p.albumId] = i } }
            if !p.norm.isEmpty && explicitBases.contains(p.norm) {
                if let prev = titleOwner[p.norm] { union(prev, i) } else { titleOwner[p.norm] = i }
            }
        }
        var compIdx: [Int: Int] = [:], comps: [[Int]] = []
        for i in cards.indices {
            let r = find(i)
            if let idx = compIdx[r] { comps[idx].append(i) } else { compIdx[r] = comps.count; comps.append([i]) }
        }
        return comps.map { $0.count > 1 ? fold($0, cards: cards, parsed: parsed) : cards[$0[0]] }
    }

    static func trackedSeasons(from card: MediaCard) -> [TrackedSeason] {
        (card.extra["trackedSeasons"]?.arrayValue ?? []).compactMap { e in
            guard let id = e["id"]?.stringValue, !id.isEmpty else { return nil }
            let num = e["seasonNumber"]?.intValue ?? 0
            return TrackedSeason(
                id: id, title: e["title"]?.stringValue ?? card.title, label: e["label"]?.stringValue ?? (num > 0 ? "第\(num)季" : ""),
                subtitle: e["subtitle"]?.stringValue ?? "", seasonNumber: num, episode: e["episode"]?.intValue ?? 0,
                totalEpisodes: e["totalEpisodes"]?.intValue ?? 0, coverURL: (e["cover"]?.stringValue).flatMap { $0.isEmpty ? nil : URL(string: $0) },
                isResume: e["resume"]?.boolValue ?? false
            )
        }
    }

    static func seasonItems(from card: MediaCard) -> [SeasonItem] {
        trackedSeasons(from: card).enumerated().map { idx, s in
            let num = s.seasonNumber > 0 ? s.seasonNumber : idx + 1
            return SeasonItem(
                seasonNumber: num, label: s.label.isEmpty ? "第\(num)季" : s.label, title: s.title, episodeCount: s.totalEpisodes,
                score: "", ratingCountText: "", heatValueText: "", heatLabel: "", collectCountText: "", description: s.subtitle,
                mood: CoreMediaRepository.mood(seed: "\(card.source.rawValue)/\(s.id)"), monogram: CoreMediaRepository.monogram(s.title),
                episodes: [], seriesId: s.id, coverURL: s.coverURL ?? card.coverURL, isUpcoming: false, statusText: s.subtitle
            )
        }
    }

    static func card(from parent: MediaCard, season: TrackedSeason) -> MediaCard {
        MediaCard(
            id: season.id, source: parent.source, title: season.title, subtitle: season.subtitle, author: parent.author, authorId: parent.authorId,
            aspect: parent.aspect, badge: season.label, categoryTag: parent.categoryTag, score: parent.score, durationSec: parent.durationSec,
            progressSec: 0, episode: season.episode, totalEpisodes: max(season.totalEpisodes, 1), isLive: false, isVertical: parent.isVertical,
            viewerCountText: "", likeCountText: "", commentCountText: "", publishedText: "",
            artworkMood: CoreMediaRepository.mood(seed: "\(parent.source.rawValue)/\(season.id)"),
            artworkMonogram: CoreMediaRepository.monogram(season.title), coverURL: season.coverURL ?? parent.coverURL
        )
    }

    private static func isExcluded(_ card: MediaCard) -> Bool {
        card.source != .hongguo
            || card.extra["isReservation"]?.boolValue == true
            || (card.extra["trackedSeasons"]?.arrayValue?.count ?? 0) > 1
    }

    private static func isCardFinished(_ card: MediaCard) -> Bool {
        guard card.totalEpisodes > 0, card.episode >= card.totalEpisodes else { return false }
        return card.totalEpisodes > 1 || (card.durationSec > 0 && card.progressSec >= card.durationSec - 5)
    }

    private static func fold(_ idxs: [Int], cards: [MediaCard], parsed: [Parsed]) -> MediaCard {
        let primaryOrig = idxs[0], hasS1 = idxs.contains { parsed[$0].num == 1 }
        let unit = idxs.compactMap { parsed[$0].unit.isEmpty ? nil : parsed[$0].unit }.first ?? "季"
        let baseTitle = idxs.map { parsed[$0] }.filter { !$0.base.isEmpty }.min { ($0.explicit ? 0 : 1, $0.base.count) < ($1.explicit ? 0 : 1, $1.base.count) }?.base ?? cards[primaryOrig].title
        var assignedImplicit = false
        var members = idxs.map { i -> (orig: Int, card: MediaCard, num: Int, label: String) in
            var num = parsed[i].num
            if num == 0 && !hasS1 && !assignedImplicit { num = 1; assignedImplicit = true }
            return (i, cards[i], num, num > 0 ? "第\(num)\(unit)" : "")
        }.sorted { ($0.num > 0 && $1.num > 0) ? ($0.num < $1.num) : ($0.num > 0 ? true : ($1.num > 0 ? false : $0.orig < $1.orig)) }
        for k in members.indices where members[k].label.isEmpty { members[k].label = "第\(k + 1)\(unit)" }
        let primary = members.first { $0.card.episode > 0 && !isCardFinished($0.card) }
            ?? members.first { $0.orig == primaryOrig }
            ?? members[0]
        let c = primary.card, count = members.count
        let allDone = members.allSatisfy { isCardFinished($0.card) }
        let anyStarted = members.contains { $0.card.episode > 0 }
        let watchStatus: String
        let watchStatusCode: String
        let subtitle: String
        if allDone {
            watchStatus = "已看完"
            watchStatusCode = "done"
            subtitle = "共\(count)季 · 已看完"
        } else if anyStarted {
            watchStatus = "继续观看"
            watchStatusCode = "watching"
            subtitle = c.episode > 0 ? "\(primary.label) · 继续观看 · 第\(c.episode)集" : "\(primary.label) · 继续观看"
        } else {
            watchStatus = "查看剧集"
            watchStatusCode = "new"
            subtitle = "共\(count)季 · 查看剧集"
        }
        var extra = c.extra
        extra["trackedSeasons"] = .array(members.map { m in
            .object([
                "id": .string(m.card.id), "title": .string(m.card.title), "label": .string(m.label), "seasonNumber": .int(m.num),
                "episode": .int(m.card.episode), "totalEpisodes": .int(m.card.totalEpisodes),
                "cover": .string(m.card.coverURL?.absoluteString ?? ""), "subtitle": .string(m.card.subtitle),
                "resume": .bool(m.card.extra["resumeSeason"]?.boolValue == true || m.card.id == c.id),
            ])
        })
        extra["trackedPrimarySeasonLabel"] = .string(primary.label)
        extra["seasonCount"] = .int(count)
        extra["watchStatus"] = .string(watchStatus)
        extra["watchStatusCode"] = .string(watchStatusCode)
        let badge: String
        if c.badge.hasPrefix("共\(count)季") {
            badge = c.badge
        } else if c.badge.isEmpty || c.badge == watchStatus || c.badge == "已看完" || c.badge == "继续观看" || c.badge == "查看剧集" || c.badge == "已追剧" {
            badge = "共\(count)季"
        } else {
            badge = "共\(count)季 · \(c.badge)"
        }
            let publishedText = (!allDone && anyStarted && c.episode > 0)
                ? "共\(count)季 · \(primary.label) 第\(c.episode)集"
                : subtitle
            return MediaCard(
                id: c.id, source: c.source, title: baseTitle, subtitle: subtitle,
                author: c.author, authorId: c.authorId, aspect: c.aspect, badge: badge,
                categoryTag: c.categoryTag, score: c.score, durationSec: c.durationSec, progressSec: c.progressSec, episode: c.episode,
                totalEpisodes: c.totalEpisodes, isLive: c.isLive, isVertical: c.isVertical, viewerCountText: c.viewerCountText,
                likeCountText: c.likeCountText, commentCountText: c.commentCountText, publishedText: publishedText, artworkMood: c.artworkMood,
            artworkMonogram: c.artworkMonogram, coverURL: c.coverURL, ref: c.ref, extra: extra, authorAvatarURL: c.authorAvatarURL
        )
    }

    private static func parse(_ card: MediaCard) -> Parsed {
        let rawAlb = (card.extra["albumId"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let alb = rawAlb == "0" ? "" : rawAlb
        let unquoted = clean(card.title), ns = unquoted as NSString, full = NSRange(location: 0, length: ns.length)
        for re in [bracketRe, tailRe] {
            guard let m = re.matches(in: unquoted, range: full).last else { continue }
            let unit = m.range(at: 2).location != NSNotFound ? ns.substring(with: m.range(at: 2)) : "季"
            let rawNum = [1, 3].first { m.range(at: $0).location != NSNotFound }.map { ns.substring(with: m.range(at: $0)) } ?? ""
            let num = parseInt(rawNum)
            let stripped = clean("\(ns.substring(to: m.range.location)) \(ns.substring(from: NSMaxRange(m.range)))")
            if num > 0, !stripped.isEmpty { return Parsed(albumId: alb, base: stripped, norm: norm(stripped), unit: unit, num: num, explicit: true) }
        }
        return Parsed(albumId: alb, base: unquoted, norm: norm(unquoted), unit: "季", num: 0, explicit: false)
    }

    private static func clean(_ s: String) -> String { s.trimmingCharacters(in: CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "《》\"'“”‘’·:：-—_/"))) }
    private static func norm(_ s: String) -> String { String(s.unicodeScalars.filter { CharacterSet.alphanumerics.contains($0) }).lowercased() }
    private static func parseInt(_ raw: String) -> Int {
        if let n = Int(raw), n > 0 { return n }
        let d: [Character: Int] = ["零": 0, "〇": 0, "一": 1, "二": 2, "两": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9]
        var total = 0, cur = 0
        for ch in raw {
            if ch == "十" { total += max(cur, 1) * 10; cur = 0 }
            else if ch == "百" { total += max(cur, 1) * 100; cur = 0 }
            else if let v = d[ch] { cur = v } else { return 0 }
        }
        return total + cur > 0 ? total + cur : 0
    }
}
