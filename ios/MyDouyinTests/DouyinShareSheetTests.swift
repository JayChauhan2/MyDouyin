import UIKit
import XCTest
@testable import MyDouyin

final class DouyinShareSheetTests: XCTestCase {

    override func tearDown() {
        MockURLProtocol.reset()
        super.tearDown()
    }

    // MARK: - Helpers

    private func makeClient() throws -> CoreClient {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: config
        )
    }

    private func makeDouyinCard(id: String = "7345678901234567890", isLive: Bool = false) -> MediaCard {
        MediaCard(
            id: id,
            source: .douyin,
            title: "贵阳夏日漂流vlog",
            subtitle: "山水之间",
            author: "与我同行Yolo",
            authorId: "u-yolo",
            aspect: .portrait,
            badge: "1080P",
            categoryTag: "旅行",
            score: "",
            durationSec: 120,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: isLive,
            isVertical: true,
            viewerCountText: "",
            likeCountText: "1.2万",
            commentCountText: "340",
            publishedText: "今天",
            artworkMood: .forestJade,
            artworkMonogram: "贵阳",
            coverURL: nil
        )
    }

    private func makeSampleFriends(count: Int = 5) -> [DouyinShareFriendItem] {
        let base = [
            DouyinShareFriendItem(id: "sec-alice", uid: "1001", name: "阿明", nickname: "小明同学", avatarURL: nil, rawAvatarURL: "https://p3.douyinpic.com/aweme-avatar/a1.jpg", isGroup: false, artworkMood: .crimsonGold),
            DouyinShareFriendItem(id: "sec-bob", uid: "1002", name: "林知夏", nickname: "知夏", avatarURL: nil, rawAvatarURL: "https://p3.douyinpic.com/aweme-avatar/a2.jpg", isGroup: false, artworkMood: .forestJade),
            DouyinShareFriendItem(id: "558899", uid: "", name: "周末约饭群", nickname: "", avatarURL: nil, rawAvatarURL: "https://p3.douyinpic.com/group/g1.jpg", isGroup: true, artworkMood: .warmOchre),
            DouyinShareFriendItem(id: "sec-carol", uid: "1003", name: "周远山", nickname: "远山摄影", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .slateCobalt),
            DouyinShareFriendItem(id: "sec-dave", uid: "1004", name: "小橘子", nickname: "橘子汽水", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .coralRose),
        ]
        return Array(base.prefix(count))
    }

    @MainActor
    private func hostInWindow(_ vc: UIViewController) -> UIWindow {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        vc.loadViewIfNeeded()
        vc.view.layoutIfNeeded()
        return window
    }

    @MainActor
    private func pumpMainRunLoop(until predicate: () -> Bool, timeout: TimeInterval = 2.0) {
        let deadline = Date().addingTimeInterval(timeout)
        while !predicate(), Date() < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        }
    }

    // MARK: - Core Contract & Client Tests

    func testDouyinShareWireFixturesAndRepositoryRoundTrip() async throws {
        let url = try XCTUnwrap(Bundle(for: CoreContractTests.self).url(forResource: "contract_fixtures", withExtension: "json"))
        let fixtures = try JSONDecoder().decode([String: JSONValue].self, from: try Data(contentsOf: url))
        let encoder = CoreJSON.encoder()
        let decoder = CoreJSON.decoder()

        let friendsData = try encoder.encode(try XCTUnwrap(fixtures["douyinShareFriends"]))
        let decodedFriends = try decoder.decode(CoreDouyinShareFriendsResponse.self, from: friendsData)
        XCTAssertEqual(decodedFriends.friends.count, 2)
        XCTAssertEqual(decodedFriends.friends[0].id, "sec-alice")
        XCTAssertEqual(decodedFriends.friends[0].nickname, "小明同学")
        XCTAssertTrue(decodedFriends.friends[1].group)

        let reqData = try encoder.encode(try XCTUnwrap(fixtures["douyinShareRequest"]))
        let decodedReq = try decoder.decode(CoreDouyinShareRequest.self, from: reqData)
        XCTAssertEqual(decodedReq.videoId, "7345678901234567890")
        XCTAssertEqual(decodedReq.note, "快看这个视频")

        let resData = try encoder.encode(try XCTUnwrap(fixtures["douyinShareResult"]))
        let decodedRes = try decoder.decode(CoreDouyinShareResult.self, from: resData)
        XCTAssertTrue(decodedRes.ok)

        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        MockURLProtocol.route("/api/v1/douyin/share/friends", 200, Data("""
        {"friends":[{"id":"sec-alice","uid":"1001","name":"阿明","nickname":"小明同学","avatar":"http://127.0.0.1:43210/api/v1/image?source=douyin&url=https%3A%2F%2Fp3.douyinpic.com%2Faweme-avatar%2Fa1.jpg"}]}
        """.utf8))
        MockURLProtocol.route("/api/v1/douyin/share", 200, Data(#"{"ok":true}"#.utf8))

        let friends = try await repo.douyinShareFriends()
        XCTAssertEqual(friends.count, 1)
        XCTAssertEqual(friends[0].name, "阿明")
        XCTAssertEqual(friends[0].rawAvatarURL, "https://p3.douyinpic.com/aweme-avatar/a1.jpg")

        let sendResult = try await repo.shareDouyinVideo(videoId: "7345678901234567890", to: friends[0], note: "推荐你看")
        XCTAssertTrue(sendResult.ok)

        let post = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/douyin/share").last)
        XCTAssertEqual(post.request.httpMethod, "POST")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: post.body) as? [String: Any])
        XCTAssertEqual(body["videoId"] as? String, "7345678901234567890")
        XCTAssertEqual(body["targetId"] as? String, "sec-alice")
        XCTAssertEqual(body["name"] as? String, "阿明")
        XCTAssertEqual(body["avatar"] as? String, "https://p3.douyinpic.com/aweme-avatar/a1.jpg")
        XCTAssertEqual(body["note"] as? String, "推荐你看")
    }

    // MARK: - ShortFeedViewController Presentation Routing

    @MainActor
    func testShortFeedPresentsDouyinShareSheetForDouyinAndActionSheetForTikTok() {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let router = AppRouter(store: store)

        let douyinFeed = ShortFeedViewController(
            items: [makeDouyinCard()],
            startIndex: 0,
            kind: .shortVideo,
            embedded: false,
            store: store,
            router: router
        )
        let dyWindow = hostInWindow(douyinFeed)
        _ = dyWindow
        douyinFeed.triggerShareForCurrentPageForTesting()
        XCTAssertTrue(
            douyinFeed.presentedViewController is DouyinShareSheetController,
            "tapping Share on Douyin should open DouyinShareSheetController, got \(String(describing: douyinFeed.presentedViewController))"
        )

        let tiktokCard = MockMediaRepository.shared.feed(mode: .tiktok, channelId: "foryou", filterChip: nil).gridItems[0]
        let tiktokFeed = ShortFeedViewController(
            items: [tiktokCard],
            startIndex: 0,
            kind: .shortVideo,
            embedded: false,
            store: store,
            router: router
        )
        let ttWindow = hostInWindow(tiktokFeed)
        _ = ttWindow
        tiktokFeed.triggerShareForCurrentPageForTesting()
        XCTAssertTrue(
            tiktokFeed.presentedViewController is UIAlertController,
            "non-Douyin modes should preserve the existing action sheet behavior"
        )
    }

    // MARK: - Sheet Rendering, Search, Send, Sign-Out & Utility Fallback

    @MainActor
    func testDouyinShareSheetRendersFriendsFiltersSearchAndSendsPayloadWithNote() {
        let friends = makeSampleFriends(count: 5)
        var capturedSend: (friend: DouyinShareFriendItem, note: String)?

        let sheet = DouyinShareSheetController(
            card: makeDouyinCard(),
            isSignedIn: true,
            loadFriends: { friends },
            sendShare: { friend, note in
                capturedSend = (friend, note)
                return DouyinShareSendResult(ok: true, unconfirmed: false, noteError: "", message: "")
            },
            onSystemShare: {},
            onRequestSignIn: {}
        )
        let window = hostInWindow(sheet)
        _ = window

        pumpMainRunLoop { sheet.visibleFriends.count == 5 }
        XCTAssertEqual(sheet.visibleFriends.count, 5)
        XCTAssertFalse(sheet.isShowingSignInPrompt)
        XCTAssertTrue(sheet.isSearchFieldVisible, "long friend lists (>4) should reveal the search filter")
        XCTAssertTrue(sheet.isNoteFieldVisible)
        XCTAssertTrue(sheet.utilityActionTitles.contains("复制链接"))
        XCTAssertTrue(sheet.utilityActionTitles.contains("系统分享"))

        // Search matches both remark (`name`) and original `nickname`.
        sheet.updateSearchQuery("汽水")
        XCTAssertEqual(sheet.visibleFriends.map(\.id), ["sec-dave"])
        sheet.updateSearchQuery("约饭")
        XCTAssertEqual(sheet.visibleFriends.map(\.id), ["558899"])
        sheet.updateSearchQuery("")
        XCTAssertEqual(sheet.visibleFriends.count, 5)

        // Attach an optional message and tap the first friend.
        sheet.setNoteText("这段漂流太好玩了")
        sheet.triggerFriendTap(at: 0)
        pumpMainRunLoop { sheet.sendState(for: friends[0]) == .sent }

        XCTAssertEqual(capturedSend?.friend.id, "sec-alice")
        XCTAssertEqual(capturedSend?.note, "这段漂流太好玩了")
        XCTAssertEqual(sheet.sendState(for: friends[0]), .sent)
        XCTAssertEqual(sheet.lastStatusMessage, "已分享给 阿明")
    }

    @MainActor
    func testDouyinShareSheetSignedOutKeepsCopyLinkAndSystemShareUsable() {
        var copiedText: String?
        var systemShareTriggered = false
        var loadCalled = false

        let card = makeDouyinCard(id: "7345678901234567890")
        let sheet = DouyinShareSheetController(
            card: card,
            isSignedIn: false,
            loadFriends: {
                loadCalled = true
                return []
            },
            sendShare: { _, _ in
                XCTFail("should not send when signed out")
                return DouyinShareSendResult(ok: false, unconfirmed: false, noteError: "", message: "")
            },
            onSystemShare: { systemShareTriggered = true },
            onRequestSignIn: {},
            copyToPasteboard: { copiedText = $0 }
        )
        let window = hostInWindow(sheet)
        _ = window

        XCTAssertTrue(sheet.isShowingSignInPrompt)
        XCTAssertFalse(sheet.isSearchFieldVisible)
        XCTAssertFalse(sheet.isNoteFieldVisible)
        XCTAssertFalse(loadCalled)

        XCTAssertTrue(sheet.triggerUtilityAction(id: "copy_link"))
        XCTAssertEqual(copiedText, "https://www.douyin.com/video/7345678901234567890")
        XCTAssertEqual(sheet.lastStatusMessage, "已复制链接")

        XCTAssertTrue(sheet.triggerUtilityAction(id: "system_share"))
        XCTAssertTrue(systemShareTriggered)
    }

    @MainActor
    func testDouyinShareSheetRevertsFriendStateOnFailureSoUserCanRetry() {
        let friend = makeSampleFriends(count: 1)[0]
        var attempts = 0
        let sheet = DouyinShareSheetController(
            card: makeDouyinCard(),
            isSignedIn: true,
            loadFriends: { [friend] },
            sendShare: { _, _ in
                attempts += 1
                if attempts == 1 {
                    throw CoreClientError.server(status: 502, detail: CoreErrorDetail(code: "upstream", message: "私信发送受限", action: .retry))
                }
                return DouyinShareSendResult(ok: true, unconfirmed: false, noteError: "", message: "")
            },
            onSystemShare: {},
            onRequestSignIn: {}
        )
        let window = hostInWindow(sheet)
        _ = window

        pumpMainRunLoop { sheet.visibleFriends.count == 1 }
        sheet.triggerFriendTap(at: 0)
        pumpMainRunLoop { sheet.lastStatusMessage?.contains("分享失败") == true }
        XCTAssertEqual(sheet.sendState(for: friend), .idle)

        sheet.triggerFriendTap(at: 0)
        pumpMainRunLoop { sheet.sendState(for: friend) == .sent }
        XCTAssertEqual(attempts, 2)
        XCTAssertEqual(sheet.lastStatusMessage, "已分享给 阿明")
    }

    func testShareURLFormattingForVideoLiveAndReplay() {
        XCTAssertEqual(DouyinShareSheetController.shareURL(for: makeDouyinCard(id: "7345678901234567890")), "https://www.douyin.com/video/7345678901234567890")
        XCTAssertEqual(DouyinShareSheetController.shareURL(for: makeDouyinCard(id: "live:80017709309", isLive: true)), "https://live.douyin.com/80017709309")
        XCTAssertEqual(DouyinShareSheetController.shareURL(for: makeDouyinCard(id: "replay:102")), "https://www.douyin.com/vsdetail/102")
        XCTAssertNil(DouyinShareSheetController.shareURL(for: makeDouyinCard(id: "dy-1")))
    }
}
