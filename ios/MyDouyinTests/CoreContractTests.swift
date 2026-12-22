import os
import XCTest
@testable import MyDouyin

/// The iOS side of the core's wire contract: internal/core/testdata/contract_fixtures.json
/// (written from the Go types by `go test ./internal/core -update-contract`) decodes into
/// the Swift DTOs, the client speaks the routes the Go server serves, and the repository
/// maps both into the domain models the screens use.
final class CoreContractTests: XCTestCase {

    // MARK: - Fixtures decode

    func testModesAndChannelsDecode() throws {
        let modes = try decode(CoreModesResponse.self, "modesResponse").modes
        XCTAssertEqual(modes.map(\.id.rawValue), ["tvbox", "live"])
        XCTAssertEqual(modes[0].accentColor, "#0EA5E9")
        XCTAssertTrue(modes[0].ready)
        XCTAssertEqual(modes[0].capabilities, [], "omitted capabilities read as empty")
        XCTAssertEqual(modes[0].layout, "", "a built-in mode has no layout")
        let plugin = try decode(CoreModeInfo.self, "pluginModeInfo")
        XCTAssertEqual(plugin.id.rawValue, "notes")
        XCTAssertTrue(plugin.isPlugin)
        XCTAssertEqual(plugin.layout, "waterfall")

        let channels = try decode(CoreChannelsResponse.self, "channelsResponse").channels
        XCTAssertEqual(channels.map(\.kind), ["shelves", "live"])
    }

    func testFeedDecodesShelvesFiltersAndCursor() throws {
        let feed = try decode(CoreFeedPage.self, "feedPage")
        XCTAssertNil(feed.hero)
        XCTAssertEqual(feed.shelves.first?.aspect, "2:3")
        XCTAssertEqual(feed.filters.first?.options.first?.label, "全部")

        let paged = try CoreJSON.decoder().decode(CoreFeedPage.self, from: Data("""
        {"hero":{"source":"hongguo","id":"s1","title":"短剧","cover":"https://x/c.heic","coverFormat":"heic",
          "aspect":"3:4","ref":42,"extra":{"siteKey":"hg","seriesId":7,"tags":["a"],"nested":{"ok":true},"none":null}},
         "shelves":null,"items":null,"filters":null,"nextCursor":"c2","hasMore":true}
        """.utf8))
        XCTAssertEqual(paged.shelves, [], "Go's null slices read as empty")
        XCTAssertEqual(paged.items, [])
        XCTAssertEqual(paged.nextCursor, "c2")
        XCTAssertTrue(paged.hasMore)
        let extra = try XCTUnwrap(paged.hero?.extra)
        XCTAssertEqual(extra["siteKey"], .string("hg"))
        XCTAssertEqual(extra["seriesId"], .int(7))
        XCTAssertEqual(extra["tags"], .array([.string("a")]))
        XCTAssertEqual(extra["nested"]?["ok"], .bool(true))
        XCTAssertEqual(extra["none"], .null)
        XCTAssertEqual(paged.hero?.ref, 42)
        XCTAssertEqual(paged.hero?.title, "短剧")
        XCTAssertEqual(paged.hero?.badge, "", "missing scalars read as empty")
    }

    func testDetailDecodesRoutesEpisodesAndRelated() throws {
        let detail = try decode(CoreDetail.self, "detail")
        XCTAssertEqual(detail.card.id, "BV1xx411c7mD")
        XCTAssertEqual(detail.card.watchedAt, "2026-12-03T18:00:00Z")
        XCTAssertEqual(detail.routes.first?.episodes.first?.ref, 1001)
        XCTAssertEqual(detail.resumeRouteId, "route-0")
        XCTAssertEqual(detail.tags, ["剧情", "科幻"])
        XCTAssertEqual(detail.related, [])
        XCTAssertTrue(detail.canCollect)
        XCTAssertNil(detail.postBody, "a video has no post body")

        let post = try XCTUnwrap(try decode(CoreDetail.self, "dynamicDetail").postBody)
        XCTAssertEqual(post.title, "图文标题")
        XCTAssertEqual(post.blocks.map(\.kind), ["heading", "image", "quote"])
        XCTAssertEqual(post.images[post.blocks[1].imageIndex], "https://example.com/post.jpg")
        XCTAssertEqual(post.blocks[1].ratio, 1.5)
        XCTAssertEqual(post.blocks[2].runs.first?.url, "https://example.com/")
    }

    func testCommentsDecode() throws {
        let page = try decode(CoreCommentPage.self, "commentPage")
        XCTAssertEqual(page.items.first?.images, ["https://example.com/comment.jpg"])
        XCTAssertEqual(page.items.first?.replies.first?.images, ["https://example.com/reply.jpg"])
        XCTAssertEqual(page.items.first?.location, "广东")
        XCTAssertEqual(page.items.first?.pinned, true)
        XCTAssertEqual(page.items.first?.level, 6)
        XCTAssertEqual(page.items.first?.vip, true)
        XCTAssertEqual(page.items.first?.isAuthor, true)
        XCTAssertEqual(page.items.first?.liked, true)
        XCTAssertEqual(page.items.first?.segments.map(\.kind), ["text", "emote"])
        XCTAssertEqual(page.items.first?.replies.first?.segments.first?.text, "@观众")
        XCTAssertEqual(page.total, 26000)

        let panel = try decode(CoreEmotePanel.self, "emotePanel")
        XCTAssertEqual(panel.packages.map(\.title), ["小黄脸", "颜文字"])
        XCTAssertEqual(panel.packages.first?.emotes.first?.text, "[doge]")
        XCTAssertEqual(panel.packages.last?.text, true)
        XCTAssertEqual(page.nextCursor, "p2")
        XCTAssertTrue(page.hasMore)
    }

    func testPlaySessionDecodes() throws {
        let session = try decode(CorePlaySession.self, "playSession")
        XCTAssertEqual(session.sessionId, "sess-1")
        XCTAssertEqual(session.streamType, "hls")
        XCTAssertEqual(session.volumeGain, 0.75)
        XCTAssertEqual(session.qualities, [CoreQuality(id: "80", label: "1080P 高清", active: true)])
        XCTAssertEqual(session.audioQualities.map(\.id), ["30251", "30280"])
        XCTAssertEqual(session.subtitles.first?.format, "vtt")
        XCTAssertTrue(session.subtitles.first?.bilingual ?? false)
        XCTAssertEqual(session.danmaku.endpoint, "/api/v1/danmaku?source=bili&id=BV1xx411c7mD&ep=0")
        XCTAssertEqual(session.actions.likeCount, 1234)
        XCTAssertEqual(session.actions.coinCount, 321)
        XCTAssertEqual(session.actions.favoriteCount, 456)
        XCTAssertEqual(session.actions.shareCount, 78)
        XCTAssertEqual(session.chapters.first?.startSec, 15)
        XCTAssertNil(session.nextCard)
    }

    func testSearchDecodesSectionsAndErrors() throws {
        let response = try decode(CoreSearchResponse.self, "searchResponse")
        XCTAssertEqual(response.sections.first?.kind, "video")
        XCTAssertEqual(response.sections.first?.nextCursor, "2")
        XCTAssertEqual(response.sections.first?.items.count, 1)

        let tvbox = try decode(CoreSearchSection.self, "tvboxSearch")
        XCTAssertEqual(tvbox.localType3, ["本机站"])
        XCTAssertEqual(tvbox.skippedType3, ["伴侣站"])

        let failed = try CoreJSON.decoder().decode(CoreSearchResponse.self, from: Data("""
        {"sections":[{"source":"douyin","label":"抖音","items":[],"error":"需要登录","errorCode":"need_login"}]}
        """.utf8))
        XCTAssertEqual(failed.sections.first?.errorCode, "need_login")
        XCTAssertEqual(failed.sections.first?.error, "需要登录")
    }

    func testSettingsChapterAuthCompanionAndErrorDecode() throws {
        let settings = try decode(CoreSettings.self, "settings")
        XCTAssertEqual(settings.biliAudioQuality, "flac")
        XCTAssertTrue(settings.biliSponsor)
        XCTAssertEqual(settings.biliSponsorServer, "https://bsb.example.com")
        XCTAssertEqual(settings.hiddenModes, ["tiktok"])
        XCTAssertEqual(settings.danmakuBlock, ["剧透"])
        XCTAssertEqual(settings.knownModes.count, 12)
        XCTAssertTrue(settings.knownModes.contains(ModeID(rawValue: "weread")), "微信读书 is a known mode since it merged")

        let chapter = try decode(CoreReadChapter.self, "readChapter")
        XCTAssertEqual(chapter.paragraphs, ["落雪了。", "天黑了。"])
        XCTAssertEqual(chapter.nextId, "7200000000000000103")
        XCTAssertEqual(chapter.paragraph, 1)

        let auth = try decode(CoreAuthStatus.self, "authStatus")
        XCTAssertEqual(auth.modes["bili"], CoreAuthState(signedIn: true, account: "user1", canQr: true, canImport: false))
        XCTAssertTrue(auth.modes["live"]?.canImport ?? false)

        let companion = try decode(CoreCompanionStatus.self, "companionStatus")
        XCTAssertEqual(companion.saved.map(\.peerId), ["peer-1", "peer-2"])
        XCTAssertEqual(companion.saved[1].capabilities, ["export", "tvbox-engine"])

        let peers = try decode(CoreCompanionPeers.self, "companionPeers")
        XCTAssertEqual(peers.peers.first?.version, "1", "the peer's version travels as \"ver\"")

        let error = try decode(CoreErrorEnvelope.self, "errorBody").error
        XCTAssertEqual(error.code, "need_login")
        XCTAssertEqual(error.action, .login)
        XCTAssertNil(error.verify)

        let held = try decode(CoreErrorEnvelope.self, "errorVerifyBody").error
        XCTAssertEqual(held.code, "need_verify")
        XCTAssertEqual(held.verify?.pageUrl, "https://www.douyin.com/user/self")
        XCTAssertTrue(held.verify?.probeUrl.contains("/aweme/v1/web/comment/list/reply/") == true)
    }

    @MainActor
    func testDouyinVerificationPassesOnlyOnARealAnswer() {
        let passed = { (status: Int, header: String, body: String) in
            DouyinVerifyProbe.passed(status: status, verifyHeader: header, body: body)
        }
        XCTAssertTrue(passed(200, "", #"{"status_code":0,"comments":[]}"#))
        XCTAssertTrue(passed(200, "", #"{"status_code":0,"verify_data":{},"nil_info":{"search_nil_type":"no_result"}}"#))
        XCTAssertFalse(passed(403, "", #"{"status_code":0}"#))
        XCTAssertFalse(passed(200, "{\"code\":1}", #"{"status_code":0}"#))
        XCTAssertFalse(passed(200, "", ""))
        XCTAssertFalse(passed(200, "", #"{"comments":[]}"#))
        XCTAssertFalse(passed(200, "", #"{"status_code":8}"#))
        XCTAssertFalse(passed(200, "", #"{"status_code":0,"verify_data":{"code":"10000"}}"#))
        XCTAssertFalse(passed(200, "", #"{"status_code":0,"search_nil_info":{"search_nil_type":"verify_check"}}"#))
    }

    func testLifecycleEventsAndBridgeFramesDecode() throws {
        let endpoint = try decode(CoreEndpoint.self, "startCoreResult")
        XCTAssertEqual(endpoint.apiBaseUrl, "http://127.0.0.1:43210")
        XCTAssertEqual(endpoint.token.count, 64)

        let config = try decode(CoreStartConfig.self, "startCoreConfig")
        XCTAssertEqual(config.deviceName, "客厅电视")

        let event = try decode(CoreEvent.self, "eventRemoteSearch")
        XCTAssertEqual(event.type, CoreEvent.remoteSearch)
        XCTAssertEqual(event.payload["query"], .string("三体"))

        let request = try decode(CoreBridgeRequest.self, "bridgeRequest")
        let params = try CoreJSON.decoder().decode(CoreWebEvalParams.self, from: CoreJSON.encoder().encode(request.params))
        XCTAssertEqual(params.js, "1+1")
        XCTAssertTrue(params.blank)
        XCTAssertEqual(params.timeoutMs, 15000)
        XCTAssertEqual(params.seedCookies, [])

        let reply = try decode(CoreBridgeReply.self, "bridgeReply")
        XCTAssertEqual(reply.result?["value"], .string("2"))
    }

    func testRemainingClientFixturesDecode() throws {
        _ = try decode(CoreHealth.self, "health")
        _ = try decode(CoreSuggestResponse.self, "suggestResponse")
        _ = try decode(CoreHistoryResponse.self, "historyResponse")
        _ = try decode(CoreDanmakuPage.self, "danmakuPage")
        _ = try decode(CoreTvboxSources.self, "tvboxSources")
        _ = try decode(CoreDiskListing.self, "diskListing")
        _ = try decode(CoreLiveGroups.self, "liveGroups")
        _ = try decode(CoreQRStart.self, "qrStart")
        _ = try decode(CoreQRPoll.self, "qrPoll")
        _ = try decode(CorePairResult.self, "pairResult")
        _ = try decode(CoreActivateCompanionResult.self, "activateCompanionResult")
        XCTAssertTrue(try decode(CoreLiveFollowResult.self, "liveFollowResult").added)
        XCTAssertEqual(try decode(CoreBackupImportResult.self, "backupImportResult"), CoreBackupImportResult(added: 1, updated: 2, skipped: 3))
        // What the app sends must read back as the Go fixture does.
        XCTAssertEqual(try decode(CorePlayRequest.self, "playRequest").audioQuality, "30280")
        XCTAssertEqual(try decode(CoreProgressReport.self, "progressReport").ref, 1001)
        XCTAssertEqual(try decode(CoreInteraction.self, "interaction").action, .like)
        XCTAssertEqual(try decode(CoreReadProgress.self, "readProgress").paragraph, 1)
        XCTAssertEqual(try decode(CorePairRequest.self, "pairRequest").port, 43220)
        XCTAssertEqual(try decode(CoreProxyUpdate.self, "proxyUpdate").proxyUrl, "http://127.0.0.1:7890")
        XCTAssertEqual(try decode(CoreLiveFollowRequest.self, "liveFollowRequest").input, "https://www.huya.com/660000")
    }

    // MARK: - Client

    func testClientSkipsSystemProxyAndSignsRequests() async throws {
        let client = try makeClient()
        XCTAssertEqual(client.session.configuration.connectionProxyDictionary?.isEmpty, true)

        MockURLProtocol.respond(200, try fixtureData("feedPage"))
        _ = try await client.feed(mode: "bili", channel: "hot 榜", cursor: "a+b", filter: ["type": "电影", "year": "2024&up", "empty": ""])
        let request = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual(request.request.value(forHTTPHeaderField: "Authorization"), "Bearer test-token")
        XCTAssertEqual(request.request.url?.path, "/api/v1/modes/bili/feed")
        let query = try queryItems(request.request.url)
        XCTAssertEqual(query["channel"], "hot 榜")
        XCTAssertEqual(query["cursor"], "a+b", "a literal + must not read as a space on the Go side")
        var inner = URLComponents()
        inner.percentEncodedQuery = try XCTUnwrap(query["filter"])
        let filter = Dictionary(uniqueKeysWithValues: (inner.queryItems ?? []).map { ($0.name, $0.value ?? "") })
        XCTAssertEqual(filter, ["type": "电影", "year": "2024&up"])
    }

    func testDetailAndSearchQueries() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, try fixtureData("detail"))
        var card = try decode(CoreMediaCard.self, "mediaCard")
        card.extra = ["siteKey": .string("csp_x"), "flag": .int(1)]
        _ = try await client.detail(card: card)
        var query = try queryItems(MockURLProtocol.last?.request.url)
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/bili/detail")
        XCTAssertEqual(query["id"], "BV1xx411c7mD")
        XCTAssertEqual(query["siteKey"], "csp_x")
        XCTAssertEqual(query["extra"], #"{"flag":1,"siteKey":"csp_x"}"#)

        MockURLProtocol.respond(200, try fixtureData("searchResponse"))
        _ = try await client.search(query: "C++ 教程", mode: nil)
        query = try queryItems(MockURLProtocol.last?.request.url)
        XCTAssertEqual(query["q"], "C++ 教程")
        XCTAssertEqual(query["mode"], "all")
        XCTAssertEqual(query["cursor"], "")
    }

    func testPlayPostsRequestBody() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, try fixtureData("playSession"))
        let session = try await client.play(request: CorePlayRequest(source: "live", id: "room1", quality: "原画", keepLive: true))
        XCTAssertEqual(session.sessionId, "sess-1")
        let captured = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertEqual(captured.request.url?.path, "/api/v1/play")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: captured.body) as? [String: Any])
        XCTAssertEqual(body["source"] as? String, "live")
        XCTAssertEqual(body["quality"] as? String, "原画")
        XCTAssertEqual(body["keepLive"] as? Bool, true)

        _ = try await client.play(request: CorePlayRequest(source: "bili", id: "x"))
        let plain = try XCTUnwrap(JSONSerialization.jsonObject(with: try XCTUnwrap(MockURLProtocol.last).body) as? [String: Any])
        XCTAssertNil(plain["keepLive"], "keepLive is left out unless asked for")
    }

    func testInteractionsPostTheCoreActionAndItsOn() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, Data(#"{"canLike":true,"liked":true,"canCollect":true,"collected":true}"#.utf8))
        let state = PlayActionState(
            canLike: true, liked: true, canCollect: true, collected: false, canFollow: true, followed: false,
            likeCount: 0, commentCount: 0
        )
        let video = MediaCard(
            id: "BV1xx", source: .bili, title: "", subtitle: "", author: "", authorId: "42", aspect: .landscape,
            badge: "", categoryTag: "", score: "", durationSec: 0, progressSec: 0, episode: 0, totalEpisodes: 0,
            isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "",
            publishedText: "", artworkMood: .inkPorcelain, artworkMonogram: "", coverURL: nil
        )
        let expected: [PlayAction: Bool] = [.like: false, .collect: true, .follow: true, .coin: true, .triple: true, .dislike: true]
        for action in PlayAction.allCases {
            let updated = try await PlaybackEngine.interact(action, on: action.on(from: state), card: video, client: client)
            XCTAssertTrue(updated.collected)
            let captured = try XCTUnwrap(MockURLProtocol.last)
            XCTAssertEqual(captured.request.httpMethod, "POST")
            XCTAssertEqual(captured.request.url?.path, "/api/v1/play/interact")
            let body = try XCTUnwrap(JSONSerialization.jsonObject(with: captured.body) as? [String: Any])
            XCTAssertEqual(body["action"] as? String, action.rawValue)
            XCTAssertEqual(body["on"] as? Bool, expected[action], "\(action)")
            XCTAssertEqual(body["source"] as? String, "bili")
            XCTAssertEqual(body["id"] as? String, "BV1xx")
        }
        XCTAssertEqual(PlayAction.allCases.map(\.rawValue), ["like", "collect", "follow", "coin", "triple", "dislike"])
    }

    func testCoinAndTripleOnlyWhereBiliOffersLikes() {
        var video = PlayActionState(
            canLike: true, liked: false, canCollect: true, collected: false, canFollow: true, followed: false,
            likeCount: 0, commentCount: 0
        )
        XCTAssertTrue(PlayAction.coin.isOffered(by: video, source: .bili))
        XCTAssertTrue(PlayAction.triple.isOffered(by: video, source: .bili))
        XCTAssertFalse(PlayAction.coin.isOffered(by: video, source: .douyin), "coins are B 站's")
        XCTAssertFalse(PlayAction.dislike.isOffered(by: video, source: .bili))
        XCTAssertTrue(PlayAction.dislike.isOffered(by: video, source: .douyin))
        video.canLike = false
        XCTAssertFalse(PlayAction.coin.isOffered(by: video, source: .bili), "a season the core gives no likes has no coins")
        XCTAssertFalse(PlayAction.triple.isOffered(by: video, source: .bili))
    }

    @MainActor
    func testHongguoSyncsOnSignInAndThrottlesModeEntry() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, Data("{}".utf8))
        MockURLProtocol.route("/api/v1/modes", 200, Data(#"{"modes":[{"id":"hongguo"}]}"#.utf8))
        func signIn(_ on: Bool) {
            MockURLProtocol.route("/api/v1/auth/status", 200, Data(#"{"modes":{"hongguo":{"signedIn":\#(on)}}}"#.utf8))
        }
        func syncs() -> Int { MockURLProtocol.captured(path: "/api/v1/hongguo/sync").count }
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .stopped, client: client, repository: CoreMediaRepository(client: client))
        func syncDone() -> XCTestExpectation {
            XCTNSNotificationExpectation(name: .myDouyinHongguoDidSync, object: store)
        }

        signIn(false)
        await store.refreshModeStatuses()
        store.selectMode(.hongguo)
        XCTAssertEqual(syncs(), 0, "signed out: nothing to pull")

        signIn(true)
        let first = syncDone()
        await store.refreshModeStatuses()
        await fulfillment(of: [first], timeout: 5)
        XCTAssertEqual(syncs(), 1, "signing in syncs at once")
        XCTAssertEqual(MockURLProtocol.captured(path: "/api/v1/hongguo/sync").first?.request.httpMethod, "POST")

        store.selectMode(.douyin)
        store.selectMode(.hongguo)
        await store.refreshModeStatuses()
        XCTAssertEqual(syncs(), 1, "entering 红果 right after a sync waits; staying signed in is no new login")

        signIn(false)
        await store.refreshModeStatuses()
        signIn(true)
        let second = syncDone()
        await store.refreshModeStatuses()
        await fulfillment(of: [second], timeout: 5)
        XCTAssertEqual(syncs(), 2, "a new login syncs even inside the wait")
    }

    func testErrorEnvelopeBecomesServerError() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(401, try fixtureData("errorBody"))
        do {
            _ = try await client.authStatus()
            XCTFail("expected an error")
        } catch let CoreClientError.server(status, detail) {
            XCTAssertEqual(status, 401)
            XCTAssertEqual(detail.code, "need_login")
            XCTAssertEqual(detail.message, "需要登录哔哩哔哩后查看动态")
            XCTAssertEqual(detail.action, .login)
        }

        MockURLProtocol.respond(500, Data())
        do {
            try await client.closePlay(sessionId: "s")
            XCTFail("expected an error")
        } catch let CoreClientError.server(status, detail) {
            XCTAssertEqual(status, 500)
            XCTAssertEqual(detail.message, "HTTP 500")
            XCTAssertEqual(detail.action, .none)
        }
    }

    func testImageAndTokenizedURLs() throws {
        let client = try makeClient()
        let image = try XCTUnwrap(client.imageURL(for: "https://p3.douyinpic.com/a.heic?x=1&y=2", source: "hongguo"))
        XCTAssertEqual(image.host, "127.0.0.1")
        XCTAssertEqual(image.port, 43210)
        XCTAssertEqual(image.path, "/api/v1/image")
        let query = try queryItems(image)
        XCTAssertEqual(query["url"], "https://p3.douyinpic.com/a.heic?x=1&y=2")
        XCTAssertEqual(query["source"], "hongguo")
        XCTAssertEqual(query["token"], "test-token")

        let already = "http://127.0.0.1:43210/api/v1/image?url=https%3A%2F%2Fexample.com%2Fa.jpg&source=bili"
        XCTAssertEqual(client.imageURL(for: already, source: "bili")?.absoluteString, already)
        XCTAssertNil(client.imageURL(for: "", source: "bili"))

        let subtitle = try XCTUnwrap(client.tokenizedURL("/api/v1/subtitle?id=a%26b"))
        XCTAssertEqual(subtitle.absoluteString, "http://127.0.0.1:43210/api/v1/subtitle?id=a%26b&token=test-token")
    }

    // MARK: - Repository mapping

    func testCardMappingKeepsAspectExtraAndCover() throws {
        let repository = CoreMediaRepository(client: try makeClient())
        var wire = try decode(CoreMediaCard.self, "mediaCard")
        wire.ref = 1001
        wire.extra = ["siteKey": .string("csp_x")]
        let card = repository.card(wire)
        XCTAssertEqual(card.source, .bili)
        XCTAssertEqual(card.source.rawValue, "bili")
        XCTAssertEqual(card.aspect, .landscape)
        XCTAssertEqual(card.ref, 1001)
        XCTAssertEqual(card.extra, ["siteKey": .string("csp_x")])
        XCTAssertEqual(try queryItems(card.coverURL)["url"], "https://example.com/cover.jpg")
        // FNV-1a of "bili/BV1xx411c7mD" mod 10 is 4: the same art on every launch.
        XCTAssertEqual(card.artworkMood, .forestJade)
        XCTAssertEqual(card.artworkMonogram, "标")

        let back = repository.wireCard(card)
        XCTAssertEqual(back.source, "bili")
        XCTAssertEqual(back.ref, 1001)
        XCTAssertEqual(back.extra, wire.extra)
        XCTAssertEqual(back.aspect, "16:9")

        var plugin = wire
        plugin.source = "community.plugin"
        plugin.aspect = "weird"
        plugin.isVertical = true
        let pluginCard = repository.card(plugin)
        XCTAssertEqual(pluginCard.source, ModeID(rawValue: "community.plugin"), "a plugin keeps its own mode id")
        XCTAssertEqual(pluginCard.aspect, .vertical)
        XCTAssertEqual(repository.wireCard(pluginCard).source, "community.plugin")
    }

    func testFeedDetailAndChannelMapping() throws {
        let repository = CoreMediaRepository(client: try makeClient())
        XCTAssertEqual(CoreMediaRepository.channelKind("short_feed", mode: .hongguo), .dramaFeed)
        XCTAssertEqual(CoreMediaRepository.channelKind("short_feed", mode: .douyin), .shortFeed)
        XCTAssertEqual(CoreMediaRepository.channelKind("disk", mode: .tvbox), .sources)

        let feed = repository.feedResult(try decode(CoreFeedPage.self, "feedPage"), mode: .renren, channelId: "hot")
        XCTAssertEqual(feed.snapshot.shelves.first?.aspect, .poster)
        XCTAssertEqual(feed.snapshot.filterChips, ["全部"])
        XCTAssertEqual(feed.filters.first?.key, "type")

        let detail = repository.detail(try decode(CoreDetail.self, "detail"))
        XCTAssertEqual(detail.routes.first?.episodes.first?.isCurrent, true)
        XCTAssertEqual(detail.seriesMeta, "2026 · 中国大陆 · 剧情 · 科幻")
        XCTAssertEqual(detail.castMembers.map(\.name), ["演员A"])
        XCTAssertNil(detail.postBody)

        // A post reads as pictures (through the image proxy) and text, in order.
        let post = try XCTUnwrap(repository.detail(try decode(CoreDetail.self, "dynamicDetail")).postBody)
        XCTAssertEqual(post.blocks, [.text(kind: "heading", text: "第一节"), .image(index: 0, ratio: 1.5), .text(kind: "quote", text: "来源")])
        XCTAssertEqual(try queryItems(post.images.first)["url"], "https://example.com/post.jpg")

        XCTAssertEqual(CoreMediaRepository.authorChannel(authorId: "u1", token: ""), "author:u1")
        XCTAssertEqual(CoreMediaRepository.authorChannel(authorId: "u1", token: "tk"), "author:u1:tk")

        let chapter = CoreMediaRepository.chapter(try decode(CoreReadChapter.self, "readChapter"))
        XCTAssertEqual(chapter.chapterIndex, 1)
        XCTAssertEqual(chapter.nextItemId, "7200000000000000103")
        XCTAssertEqual(chapter.resumeParagraph, 1)
        XCTAssertFalse(chapter.notice.isEmpty)
    }

    func testPlayCommentsAndCompanionMapping() throws {
        let repository = CoreMediaRepository(client: try makeClient())
        let play = repository.playSession(try decode(CorePlaySession.self, "playSession"))
        XCTAssertEqual(play.streamKind, .hls)
        XCTAssertEqual(play.volumeGain, 0.75)
        XCTAssertEqual(play.qualities.first?.label, "1080P 高清")
        XCTAssertEqual(play.chapters.first?.title, "正文")
        XCTAssertEqual(try queryItems(play.subtitles.first?.url)["token"], "test-token")
        XCTAssertEqual(play.card.authorAvatarURL?.absoluteString, "http://127.0.0.1:43210/api/v1/image?url=https%3A%2F%2Fexample.com%2Fa.jpg&source=bili")

        let comments = repository.commentResult(try decode(CoreCommentPage.self, "commentPage"), source: "bili")
        XCTAssertEqual(comments.items.first?.replyCount, 1)
        XCTAssertEqual(comments.items.first?.location, "广东")
        XCTAssertEqual(comments.items.first?.isPinned, true)
        XCTAssertEqual(comments.items.first?.level, 6)
        XCTAssertEqual(comments.items.first?.isVIP, true)
        XCTAssertEqual(comments.items.first?.isAuthor, true)
        // An emote's picture goes through the core's image proxy, so the row can draw it inline.
        let emote = comments.items.first?.segments.last
        XCTAssertEqual(emote?.kind, .emote)
        XCTAssertEqual(emote?.text, "[doge]")
        XCTAssertEqual(emote?.url?.host, "127.0.0.1")
        XCTAssertEqual(comments.items.first?.replies.first?.segments.first?.kind, .mention)
        XCTAssertEqual(comments.totalCount, 26000)
        XCTAssertEqual(try queryItems(comments.items.first?.imageURLs.first)["url"], "https://example.com/comment.jpg")
        XCTAssertNil(comments.items.first?.avatarURL)

        let companion = CoreMediaRepository.companionSnapshot(try decode(CoreCompanionStatus.self, "companionStatus"))
        XCTAssertEqual(companion.devices.map(\.id), ["peer-1", "peer-2"])
        XCTAssertEqual(companion.devices.first?.active, true)
        XCTAssertEqual(companion.devices.last?.capabilities, ["export", "tvbox-engine"])
        XCTAssertEqual(CoreMediaRepository.syncText("2026-12-03T18:00:00Z", timeZone: TimeZone(identifier: "UTC")!), "12-03 18:00 同步")
        XCTAssertEqual(CoreMediaRepository.syncText(""), "尚未同步")

        let statuses = repository.mapModeStatuses(
            try decode(CoreModesResponse.self, "modesResponse").modes,
            auth: try decode(CoreAuthStatus.self, "authStatus")
        )
        XCTAssertEqual(Set(statuses.keys), [.tvbox, .live])
        XCTAssertEqual(CoreMediaRepository.tvboxSources(try decode(CoreTvboxSources.self, "tvboxSources")).first?.active, true)
    }

    func testSettingsRoundTrip() throws {
        let core = try decode(CoreSettings.self, "settings")
        let app = CoreMediaRepository.appSettings(from: core, local: AppSettings())
        XCTAssertEqual(app.defaultMode, .tvbox)
        XCTAssertEqual(app.hiddenModes, [.tiktok])
        XCTAssertEqual(app.preferredQuality, "1080P")
        XCTAssertEqual(app.biliAudioTier, "Hi-Res 无损")
        XCTAssertEqual(app.shortVideoScale, .fitCenter)
        XCTAssertTrue(app.hideTVBoxDisk)
        XCTAssertEqual(CoreMediaRepository.coreSettings(from: app, base: core), core, "core → app → core keeps every field")

        var edited = AppSettings()
        edited.appearance = .dark
        edited.danmakuDensity = 0.6
        edited.preferredQuality = "智能"
        edited.biliAudioTier = "高音质 192K"
        edited.hiddenModes = [.renren, .youtube]
        edited.shortVideoScale = .cropZoom
        edited.overseasProxyURL = "socks5://127.0.0.1:1080"
        let written = CoreMediaRepository.coreSettings(from: edited, base: core)
        XCTAssertEqual(written.preferredQuality, "")
        XCTAssertEqual(written.biliAudioQuality, "192k")
        XCTAssertEqual(written.hiddenModes, ["youtube", "renren"])
        XCTAssertEqual(written.shortVideoScale, "crop_zoom")
        XCTAssertFalse(written.hideTvboxDisk, "网盘 shows again (#1152)")
        XCTAssertEqual(written.danmakuBlock, ["剧透"], "fields the app does not show survive")
        XCTAssertEqual(CoreMediaRepository.appSettings(from: written, local: edited), edited, "app → core → app keeps every field")
    }

    // MARK: - Runtime and bridge

    func testRuntimeWithoutCoreReportsUnavailableAndTakesExternalEndpoint() async throws {
        let runtime = CoreRuntime()
        let standalone = await runtime.start()
        #if canImport(MyDouyinCore)
        guard case .running(let liveEndpoint) = standalone else {
            XCTFail("Expected embedded Go core to start, got: \(standalone)")
            return
        }
        let liveClient = try CoreClient(endpoint: liveEndpoint)
        let health = try await liveClient.health()
        XCTAssertTrue(health.ok)
        let modes = try await liveClient.modes()
        XCTAssertGreaterThanOrEqual(modes.count, 10)
        await runtime.trim(level: 15)
        await runtime.stop()
        let afterStop = await runtime.state
        XCTAssertEqual(afterStop, .stopped)
        #else
        XCTAssertEqual(standalone, .unavailable)
        #endif

        let endpoint = CoreEndpoint(apiBaseUrl: "http://127.0.0.1:9", token: "t")
        let external = CoreRuntime(externalEndpoint: endpoint)
        let state = await external.start()
        XCTAssertEqual(state, .running(endpoint))
        await external.stop()
        let stopped = await external.state
        XCTAssertEqual(stopped, .stopped)

        XCTAssertEqual(CoreRuntime.proxyURL(fromSystemSettings: ["HTTPEnable": 1, "HTTPProxy": "10.0.0.2", "HTTPPort": 7890]), "http://10.0.0.2:7890")
        XCTAssertEqual(CoreRuntime.proxyURL(fromSystemSettings: ["HTTPEnable": 0, "HTTPProxy": "10.0.0.2", "HTTPPort": 7890]), "")
        XCTAssertEqual(CoreRuntime.proxyURL(fromSystemSettings: [:]), "")
    }

    @MainActor
    func testBridgeEvaluatesFixtureRequestInWebView() async throws {
        let bridge = NativeReverseBridge(client: try makeClient())
        defer { bridge.stop() }

        // The exact frame the Go core sends (bridgeRequest fixture): a blank page at
        // YouTube's origin, so no network is touched, and the reply's value is "2".
        let frame = String(decoding: try fixtureData("bridgeRequest"), as: UTF8.self)
        let reply = try CoreJSON.decoder().decode(CoreBridgeReply.self, from: Data(await bridge.handle(frame).utf8))
        XCTAssertEqual(reply.id, "req-1")
        XCTAssertEqual(reply.error, "")
        XCTAssertEqual(reply.result?["value"], .string("2"))
        XCTAssertEqual(reply.result?["cookies"], .array([]))

        // The wrapper web.go's bridgeEval sends: an async body whose JSON comes back as text.
        let wrapped = "(async () => { return {n: await Promise.resolve(41) + 1, s: location.origin}; \n})().then(v => JSON.stringify(v === undefined ? null : v))"
        let request = CoreBridgeRequest(id: "req-2", method: "webview.eval", params: .object([
            "url": .string("https://www.youtube.com/robots.txt"), "js": .string(wrapped),
            "timeoutMs": .int(15_000), "blank": .bool(true),
        ]))
        let second = try CoreJSON.decoder().decode(
            CoreBridgeReply.self,
            from: Data(await bridge.handle(String(decoding: CoreJSON.encoder().encode(request), as: UTF8.self)).utf8)
        )
        XCTAssertEqual(second.error, "")
        XCTAssertEqual(second.result?["value"], .string(#"{"n":42,"s":"https://www.youtube.com"}"#))

        let thrown = CoreBridgeRequest(id: "req-3", method: "webview.eval", params: .object([
            "url": .string("https://www.youtube.com/robots.txt"), "js": .string("Promise.reject(new Error('boom'))"),
            "timeoutMs": .int(15_000), "blank": .bool(true),
        ]))
        let failed = try CoreJSON.decoder().decode(
            CoreBridgeReply.self,
            from: Data(await bridge.handle(String(decoding: CoreJSON.encoder().encode(thrown), as: UTF8.self)).utf8)
        )
        XCTAssertEqual(failed.id, "req-3")
        XCTAssertNil(failed.result)
        XCTAssertFalse(failed.error.isEmpty)

        let unknown = try CoreJSON.decoder().decode(
            CoreBridgeReply.self,
            from: Data(await bridge.handle(#"{"id":"req-4","method":"/spider/call","params":{}}"#).utf8)
        )
        XCTAssertEqual(unknown.error, "unsupported method: /spider/call")
    }

    // MARK: - Helpers

    override func tearDown() {
        MockURLProtocol.reset()
        super.tearDown()
    }

    func testDouyinCardCountsCommentRepliesAndDanmakuMetadata() throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        let cardWire = CoreMediaCard(
            source: "douyin", id: "v1", title: "测试", author: "行者",
            extra: ["likes": .int(69000), "comments": .int(2072), "collects": .int(41000), "shares": .int(19000), "pinned": .bool(true)]
        )
        let card = repo.card(cardWire)
        XCTAssertEqual(card.likeCountText, "6.9万")
        XCTAssertEqual(card.commentCountText, "2072")

        let commentPage = try decode(CoreCommentPage.self, "commentPage")
        let mapped = repo.commentResult(commentPage, source: "douyin")
        XCTAssertEqual(mapped.items.first?.replyTo, "作者")
        XCTAssertEqual(mapped.items.first?.replies.first?.replyTo, "观众")
        XCTAssertEqual(mapped.items.first?.replies.first?.location, "浙江")
        XCTAssertEqual(mapped.items.first?.replies.first?.likeCount, 2)

        let danmaku = try decode(CoreDanmakuPage.self, "danmakuPage")
        XCTAssertEqual(danmaku.items.first?.user, "观众A")
        XCTAssertEqual(danmaku.items.first?.badge, "荣誉 8")

        let cal = Calendar(identifier: .gregorian)
        let now = try XCTUnwrap(cal.date(from: DateComponents(year: 2026, month: 12, day: 14, hour: 21, minute: 0)))
        XCTAssertEqual(MediaFormat.douyinCommentTime("2026-12-14 10:52", now: now), "今天 10:52")
        XCTAssertEqual(MediaFormat.douyinCommentTime("2026-12-13 10:52", now: now), "昨天 10:52")
        XCTAssertEqual(MediaFormat.douyinCommentTime("2026-12-09 10:52", now: now), "12-09")
        XCTAssertEqual(MediaFormat.douyinCommentTime("2025-12-09 10:52", now: now), "2025-12-09")
    }

    @MainActor
    func testDouyinCreatorProfileLaysOutThreeColumnEdgeToEdgeWorksGrid() {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let router = AppRouter(store: store)
        let vc = CreatorProfileViewController(authorId: "u-yolo", initialName: "与我同行Yolo", source: .douyin, store: store, router: router)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 402, height: 874))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        vc.view.layoutIfNeeded()

        guard let cv = vc.view.subviews.compactMap({ $0 as? UICollectionView }).first else {
            return XCTFail("expected UICollectionView")
        }
        let count = cv.numberOfItems(inSection: 1)
        let attrs = (0..<count).compactMap { cv.layoutAttributesForItem(at: IndexPath(item: $0, section: 1)) }
        let sec0 = cv.layoutAttributesForItem(at: IndexPath(item: 0, section: 0))?.frame ?? .zero
        XCTAssertEqual(count, 6, "expected 6 mock Douyin works")
        XCTAssertEqual(attrs.count, 6, "sec0=\(sec0) frames: \(attrs.map(\.frame))")
        if attrs.count >= 6 {
            // Row 1: 3 columns across 402pt width with ~1.5pt gap
            XCTAssertEqual(attrs[0].frame.minY, attrs[1].frame.minY, accuracy: 1, "sec0=\(sec0) attrs: \(attrs.map(\.frame))")
            XCTAssertEqual(attrs[1].frame.minY, attrs[2].frame.minY, accuracy: 1, "sec0=\(sec0) attrs: \(attrs.map(\.frame))")
            XCTAssertGreaterThan(attrs[2].frame.maxX, 396, "3rd column should reach right edge, attrs: \(attrs.map(\.frame))")
            // Row 2 immediately below row 1 (~1.5pt vertical gap)
            XCTAssertEqual(attrs[3].frame.minY, attrs[0].frame.maxY + 1.5, accuracy: 2, "sec0=\(sec0) attrs: \(attrs.map(\.frame))")
            XCTAssertEqual(attrs[3].frame.minY, attrs[5].frame.minY, accuracy: 1, "sec0=\(sec0) attrs: \(attrs.map(\.frame))")
            let visibleSec1 = cv.indexPathsForVisibleItems.filter { $0.section == 1 }.sorted()
            XCTAssertEqual(visibleSec1.count, 6, "visibleSec1=\(visibleSec1) bounds=\(cv.bounds) contentSize=\(cv.contentSize) sec0=\(sec0) attrs=\(attrs.map(\.frame))")
        }
    }

    func testHongguoCardCommentScopeAndRepliesMapping() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        let wireCard = CoreMediaCard(
            source: .hongguo,
            id: "71001",
            title: "荒岛我为王",
            subtitle: "全106集",
            badge: "都市",
            score: "4512.8万热度",
            totalEpisodes: 106,
            isVertical: true,
            extra: [
                "contentTypeLabel": .string("真人剧"),
                "abstract": .string("流落荒岛的逆袭故事。"),
                "followCount": .int(135000),
                "tags": .array([.string("都市"), .string("逆袭")]),
            ]
        )
        let mapped = repo.card(wireCard)
        XCTAssertEqual(mapped.categoryTag, "真人剧")
        XCTAssertEqual(mapped.extra["abstract"]?.stringValue, "流落荒岛的逆袭故事。")
        XCTAssertEqual(mapped.extra["followCount"]?.intValue, 135000)

        XCTAssertEqual(CoreMediaRepository.commentTargetId(for: mapped, episodeId: nil), "71001")
        XCTAssertEqual(CoreMediaRepository.commentTargetId(for: mapped, episodeId: "ep-12"), "71001:ep-12")

        MockURLProtocol.reset()
        MockURLProtocol.respond(200, Data("""
        {"items":[{"id":"c1","author":"剧迷","text":"节奏很好","timeText":"2026-12-13 10:52","score":"9.5","replyTo":"楼上","likeCount":88,"replyCount":3}],"nextCursor":"c2","hasMore":true,"total":1080}
        """.utf8))
        let page = try await repo.comments(for: mapped, episodeId: "ep-12", cursor: "")
        XCTAssertEqual(page.totalCount, 1080)
        XCTAssertEqual(page.items.first?.score, "9.5")
        XCTAssertEqual(page.items.first?.replyTo, "楼上")
        let q = try queryItems(MockURLProtocol.last?.request.url)
        XCTAssertEqual(q["id"], "71001:ep-12")

        _ = try await repo.commentReplies(for: mapped, episodeId: "ep-12", parentId: "c1", cursor: "0")
        let rq = try queryItems(MockURLProtocol.last?.request.url)
        XCTAssertEqual(rq["id"], "71001:ep-12")
        XCTAssertEqual(rq["replyId"], "c1")
    }

    func testYouTubeAndRenrenUnifiedDetailSeasonsAndRepliesMapping() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        let ytCard = repo.card(CoreMediaCard(
            source: .youtube,
            id: "yt-abc",
            title: "Media Engine Deep Dive",
            author: "Silicon Lab",
            authorId: "UC123",
            durationSec: 1620,
            extra: [
                "authorFans": .string("42.6万订阅"),
                "viewCount": .string("94万观看"),
                "pubTime": .string("2天前"),
                "likeCount": .int(68000),
            ]
        ))
        XCTAssertEqual(ytCard.extra["authorFans"]?.stringValue, "42.6万订阅")
        XCTAssertEqual(ytCard.extra["likeCount"]?.intValue, 68000)

        MockURLProtocol.reset()
        MockURLProtocol.respond(200, Data("""
        {"items":[{"id":"yt-c1","author":"Silicon Lab","text":"Pinned note","timeText":"2天前","pinned":true,"likeCount":1840,"replyCount":14,"replies":[{"id":"yt-r1","author":"dev","text":"great!","timeText":"1天前","likeCount":21}]}],"nextCursor":"tok2","hasMore":true,"total":2410}
        """.utf8))
        let ytComments = try await repo.comments(for: ytCard, cursor: "")
        XCTAssertEqual(ytComments.totalCount, 2410)
        XCTAssertTrue(ytComments.items.first?.isPinned ?? false)
        XCTAssertEqual(ytComments.items.first?.replies.first?.author, "dev")

        _ = try await repo.commentReplies(for: ytCard, parentId: "yt-c1", cursor: "")
        let ytReplyURL = try XCTUnwrap(MockURLProtocol.last?.request.url)
        XCTAssertEqual(ytReplyURL.path, "/api/v1/modes/youtube/comments")
        let ytReplyQ = try queryItems(ytReplyURL)
        XCTAssertEqual(ytReplyQ["replyId"], "yt-c1")

        let rrCard = repo.card(CoreMediaCard(
            source: .renren,
            id: "rr-202",
            title: "人生切割术 第二季",
            score: "9.2",
            totalEpisodes: 10
        ))
        MockURLProtocol.reset()
        MockURLProtocol.respond(200, Data("""
        {"card":{"source":"renren","id":"rr-202","title":"人生切割术 第二季","score":"9.2","totalEpisodes":10,"extra":{"commentCount":4312,"seasons":[{"id":"rr-101","seasonNumber":1,"label":"第1季","title":"第一季","episodeCount":9,"current":false},{"id":"rr-202","seasonNumber":2,"label":"第2季","title":"第二季","episodeCount":10,"current":true}]}},"routes":[{"id":"route-0","name":"默认","episodes":[{"index":0,"id":"e1","title":"第1集"}]}],"related":[{"source":"renren","id":"rr-101","title":"第一季","extra":{"adaptationKind":"season"}},{"source":"renren","id":"rr-999","title":"熊家餐馆"}]}
        """.utf8))
        let rrDetail = try await repo.detail(for: rrCard)
        XCTAssertEqual(rrDetail.seasons.count, 2)
        XCTAssertEqual(rrDetail.activeSeasonIndex, 1)
        XCTAssertEqual(rrDetail.related.map(\.id), ["rr-999"], "season cards are promoted to seasons and deduplicated from related")
    }

    @MainActor
    func testLongPlayerScrubberSpansPortraitHUDWidth() {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let router = AppRouter(store: store)
        let card = MockMediaRepository.shared.feed(mode: .youtube, channelId: "all", filterChip: nil).gridItems[0]
        let vc = LongPlayerViewController(card: card, episodeIndex: 0, multiLive: false, store: store, router: router)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 402, height: 874))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        vc.view.layoutIfNeeded()

        func findScrubber(in root: UIView) -> LongPlayerScrubberView? {
            if let s = root as? LongPlayerScrubberView { return s }
            for sub in root.subviews {
                if let found = findScrubber(in: sub) { return found }
            }
            return nil
        }

        let scrubber = findScrubber(in: vc.view)
        XCTAssertNotNil(scrubber)
        XCTAssertGreaterThan(scrubber?.bounds.width ?? 0, 140, "portrait scrubber track must span between play button and clock")
        XCTAssertFalse(scrubber?.isHidden ?? true)
    }

    private func makeClient() throws -> CoreClient {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: configuration
        )
    }

    private func fixtureData(_ key: String) throws -> Data {
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "contract_fixtures", withExtension: "json"))
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        return try JSONSerialization.data(withJSONObject: try XCTUnwrap(root[key], "fixture \(key)"))
    }

    private func decode<T: Decodable>(_ type: T.Type, _ key: String) throws -> T {
        try CoreJSON.decoder().decode(type, from: fixtureData(key))
    }

    private func queryItems(_ url: URL?) throws -> [String: String] {
        let components = try XCTUnwrap(URLComponents(url: try XCTUnwrap(url), resolvingAgainstBaseURL: false))
        return Dictionary(uniqueKeysWithValues: (components.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    }

    private func hgTestCard(_ id: String, _ title: String, ep: Int = 1, album: String = "") -> MediaCard {
        MediaCard(
            id: id, source: .hongguo, title: title, subtitle: "看到第\(ep)集", author: "", authorId: "",
            aspect: .portrait, badge: "", categoryTag: "真人剧", score: "", durationSec: 90, progressSec: 0,
            episode: ep, totalEpisodes: 20, isLive: false, isVertical: true, viewerCountText: "",
            likeCountText: "", commentCountText: "", publishedText: "", artworkMood: .crimsonGold,
            artworkMonogram: "万", coverURL: nil, extra: album.isEmpty ? [:] : ["albumId": .string(album)]
        )
    }

    func testHongguoSeasonGrouperFoldsMultiSeasonTrackCards() {
        let grouped = HongguoSeasonGrouper.group([
            hgTestCard("s2", "万妖图录传 第二季", ep: 5, album: "alb-1"),
            hgTestCard("s1", "万妖图录传 第一季", ep: 20, album: "alb-1"),
            hgTestCard("x1", "独立短剧", ep: 3, album: "alb-2"),
        ])
        XCTAssertEqual(grouped.map(\.id), ["s2", "x1"])
        XCTAssertEqual(grouped[0].title, "万妖图录传")
        XCTAssertEqual(grouped[0].badge, "共2季")
        XCTAssertEqual(grouped[0].publishedText, "共2季 · 第2季 第5集")
        XCTAssertEqual(HongguoSeasonGrouper.trackedSeasons(from: grouped[0]).map(\.id), ["s1", "s2"])
        XCTAssertTrue(HongguoSeasonGrouper.trackedSeasons(from: grouped[1]).isEmpty)
    }

    @MainActor
    func testDramaEpisodeSheetSwitchesSeasonsAndPicksEpisode() {
        let ep1 = EpisodeItem(index: 0, id: "s1-e1", title: "第1集", durationSec: 90, isCurrent: true, badge: "")
        let ep2 = EpisodeItem(index: 1, id: "s2-e2", title: "第2集", durationSec: 90, isCurrent: false, badge: "")
        let card1 = hgTestCard("s1", "风起 第一季")
        let detail = MediaDetailData(
            card: card1, seriesTitle: "风起", seriesMeta: "", studioName: "", description: "", year: "", area: "",
            tags: [], actors: [], castMembers: [], seasons: [
                SeasonItem(seasonNumber: 1, label: "第1季", title: "风起 第一季", episodeCount: 1, score: "", ratingCountText: "", heatValueText: "", heatLabel: "", collectCountText: "", description: "", mood: .crimsonGold, monogram: "风", episodes: [ep1], seriesId: "s1"),
                SeasonItem(seasonNumber: 2, label: "第2季", title: "风起 第二季", episodeCount: 2, score: "", ratingCountText: "", heatValueText: "", heatLabel: "", collectCountText: "", description: "", mood: .slateCobalt, monogram: "风", episodes: [ep1, ep2], seriesId: "s2"),
            ], activeSeasonIndex: 0, originalNovelCard: nil,
            routes: [MediaRoute(id: "r0", name: "选集", qualityHint: "", episodes: [ep1])],
            resumeRouteId: "r0", resumeEpisodeIndex: 0, resumePositionSec: 0,
            collected: true, followed: false, related: [], comments: []
        )
        var picked: (String, Int)?
        let sheet = DramaEpisodeSheetController(card: card1, detail: detail, currentEpisodeIndex: 0, accent: .systemRed) { card, _, idx in picked = (card.id, idx) }
        sheet.loadViewIfNeeded()
        XCTAssertEqual(sheet.seasons.count, 2)
        sheet.selectSeason(at: 1)
        XCTAssertEqual(sheet.selectedSeasonIndex, 1)
        let grid = sheet.view.subviews.compactMap { $0 as? UICollectionView }.last!
        sheet.collectionView(grid, didSelectItemAt: IndexPath(item: 1, section: 0))
        XCTAssertEqual(picked?.0, "s2")
        XCTAssertEqual(picked?.1, 1)
    }

    @MainActor
    func testHongguoUncollectPostsTrackSyncNotification() async throws {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let exp = expectation(forNotification: .myDouyinHongguoDidSync, object: store)
        _ = try await store.setCollectedRemotely(false, card: hgTestCard("s1", "风起 第一季"))
        await fulfillment(of: [exp], timeout: 1.0)
    }

    func testPluginSettingsAndAudioTracksContractDecode() throws {
        let settings = try decode(CorePluginSettings.self, "pluginSettings")
        XCTAssertEqual(settings.title, "Emby 服务器设置")
        XCTAssertEqual(settings.status, "已连接 · Home Emby (alice)")
        XCTAssertEqual(settings.statusTone, "ok")
        XCTAssertEqual(settings.sections.count, 1)
        let fields = settings.sections[0].fields
        XCTAssertEqual(fields.map(\.kind), ["text", "password", "toggle", "select", "button", "list"])
        let password = try XCTUnwrap(fields.first(where: { $0.kind == "password" }))
        XCTAssertEqual(password.value, "", "password field must never expose saved secret")
        XCTAssertTrue(password.hasSecret)
        XCTAssertEqual(password.badge, "已保存")
        let select = try XCTUnwrap(fields.first(where: { $0.kind == "select" }))
        XCTAssertEqual(select.options.map(\.value), ["auto", "20m"])
        let list = try XCTUnwrap(fields.first(where: { $0.kind == "list" }))
        XCTAssertEqual(list.items.first?.id, "srv-1")
        XCTAssertEqual(list.items.first?.hasToggle, true)
        XCTAssertEqual(list.items.first?.removable, true)

        let actionReq = try decode(CorePluginSettingActionRequest.self, "pluginSettingActionRequest")
        XCTAssertEqual(actionReq.actionId, "save_server")
        XCTAssertEqual(actionReq.payload["server_url"], "http://192.168.1.50:8096")
        XCTAssertEqual(actionReq.payload["username"], "alice")

        let actionRes = try decode(CorePluginSettingActionResult.self, "pluginSettingActionResult")
        XCTAssertEqual(actionRes.message, "已连接并保存服务器")
        XCTAssertTrue(actionRes.reload)
        XCTAssertEqual(actionRes.schema?.statusTone, "ok")

        let playReq = try decode(CorePlayRequest.self, "playRequest")
        XCTAssertEqual(playReq.audioTrack, "ja.3")

        let playWire = try decode(CorePlaySession.self, "playSession")
        XCTAssertEqual(playWire.audioTracks.map(\.id), ["ja.3", "en.4"])
        XCTAssertEqual(playWire.audioTracks.map(\.active), [true, false])
        let repository = CoreMediaRepository(client: try makeClient())
        let mapped = repository.playSession(playWire)
        XCTAssertEqual(mapped.audioTracks.map(\.id), ["ja.3", "en.4"])
        XCTAssertEqual(mapped.audioTracks.map(\.label), ["日本語（原声）", "English"])
    }

    func testClientPluginSettingsActionAndAudioTrackRoutes() async throws {
        let client = try makeClient()
        let emby = ModeID(rawValue: "emby")

        MockURLProtocol.respond(200, try fixtureData("pluginSettings"))
        let schema = try await client.pluginSettings(mode: emby)
        XCTAssertEqual(schema.title, "Emby 服务器设置")
        let getReq = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual(getReq.request.httpMethod, "GET")
        XCTAssertEqual(getReq.request.url?.path, "/api/v1/modes/emby/settings")

        MockURLProtocol.respond(200, try fixtureData("pluginSettingActionResult"))
        let result = try await client.pluginSettingAction(
            mode: emby,
            actionId: "save_server",
            payload: ["server_url": "http://192.168.1.50:8096", "username": "alice"]
        )
        XCTAssertTrue(result.reload)
        XCTAssertEqual(result.message, "已连接并保存服务器")
        let postReq = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual(postReq.request.httpMethod, "POST")
        XCTAssertEqual(postReq.request.url?.path, "/api/v1/modes/emby/settings/action")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: postReq.body) as? [String: Any])
        XCTAssertEqual(body["actionId"] as? String, "save_server")
        let payload = try XCTUnwrap(body["payload"] as? [String: String])
        XCTAssertEqual(payload["server_url"], "http://192.168.1.50:8096")
        XCTAssertEqual(payload["username"], "alice")

        MockURLProtocol.respond(200, try fixtureData("playSession"))
        let repo = CoreMediaRepository(client: client)
        let card = repo.card(try decode(CoreMediaCard.self, "mediaCard"))
        let session = try await repo.play(card, audioTrack: "en.4")
        XCTAssertEqual(session.audioTracks.count, 2)
        let playCaptured = try XCTUnwrap(MockURLProtocol.last)
        let playBody = try XCTUnwrap(JSONSerialization.jsonObject(with: playCaptured.body) as? [String: Any])
        XCTAssertEqual(playBody["audioTrack"] as? String, "en.4")
    }
}

/// Answers every request with the canned reply and records what was sent.
final class MockURLProtocol: URLProtocol, @unchecked Sendable {
    struct Captured: Sendable {
        let request: URLRequest
        let body: Data
    }

    private struct State {
        var status = 200
        var body = Data()
        var routes: [String: (Int, Data)] = [:]
        var delays: [String: TimeInterval] = [:]
        var captured: [Captured] = []
    }

    private static let state = UnfairLock(initialState: State())

    static func respond(_ status: Int, _ body: Data) {
        state.withLock {
            $0.status = status
            $0.body = body
        }
    }

    /// Answers requests to `path` with this reply instead of the default one.
    static func route(_ path: String, _ status: Int, _ body: Data) {
        state.withLock { $0.routes[path] = (status, body) }
    }

    /// Answers requests to `path` only after `seconds`, as a slow site does.
    static func delay(_ path: String, _ seconds: TimeInterval) {
        state.withLock { $0.delays[path] = seconds }
    }

    static func captured(path: String) -> [Captured] {
        state.withLock { $0.captured.filter { $0.request.url?.path == path } }
    }

    static var last: Captured? {
        state.withLock { $0.captured.last }
    }

    static func reset() {
        state.withLock { $0 = State() }
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let body = request.httpBody ?? Self.read(request.httpBodyStream)
        let path = request.url?.path ?? ""
        let (status, data, delay) = Self.state.withLock { state -> (Int, Data, TimeInterval) in
            state.captured.append(Captured(request: request, body: body))
            let (status, data) = state.routes[path] ?? (state.status, state.body)
            return (status, data, state.delays[path] ?? 0)
        }
        let response = HTTPURLResponse(
            url: request.url!, statusCode: status, httpVersion: "HTTP/1.1",
            headerFields: ["Content-Type": "application/json; charset=utf-8"]
        )!
        let answer = { [self] in
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: data)
            client?.urlProtocolDidFinishLoading(self)
        }
        if delay > 0 {
            DispatchQueue.global().asyncAfter(deadline: .now() + delay, execute: answer)
        } else {
            answer()
        }
    }

    override func stopLoading() {}

    private static func read(_ stream: InputStream?) -> Data {
        guard let stream else { return Data() }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let count = stream.read(&buffer, maxLength: buffer.count)
            if count <= 0 { break }
            data.append(buffer, count: count)
        }
        return data
    }
}
