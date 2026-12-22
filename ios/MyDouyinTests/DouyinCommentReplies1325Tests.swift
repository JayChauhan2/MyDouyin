import UIKit
import XCTest
@testable import MyDouyin

private final class Replies1325URLProtocol: URLProtocol {
    static let lock = NSLock()
    nonisolated(unsafe) static var handler: (@Sendable (URLRequest) throws -> (Int, Data))?
    nonisolated(unsafe) static var recorded: [URLRequest] = []

    static func reset(handler: @escaping @Sendable (URLRequest) throws -> (Int, Data)) {
        lock.lock()
        defer { lock.unlock() }
        self.recorded = []
        self.handler = handler
    }

    static func recordedRequests() -> [URLRequest] {
        lock.lock()
        defer { lock.unlock() }
        return recorded
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let currentHandler: (@Sendable (URLRequest) throws -> (Int, Data))?
        Self.lock.lock()
        Self.recorded.append(request)
        currentHandler = Self.handler
        Self.lock.unlock()

        do {
            let (status, body) = try currentHandler?(request) ?? (200, Data("{}".utf8))
            let response = HTTPURLResponse(
                url: request.url ?? URL(string: "http://127.0.0.1:41325/")!,
                statusCode: status,
                httpVersion: "HTTP/1.1",
                headerFields: ["Content-Type": "application/json"]
            )!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: body)
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }

    override func stopLoading() {}
}

final class DouyinCommentReplies1325Tests: XCTestCase {
    private let endpoint = CoreEndpoint(
        apiBaseUrl: "http://127.0.0.1:41325",
        mediaBaseUrl: "http://127.0.0.1:41326",
        token: "test-token-1325"
    )

    private func makeClient() throws -> CoreClient {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [Replies1325URLProtocol.self]
        return try CoreClient(endpoint: endpoint, configuration: config)
    }

    // MARK: - Wire contract & CoreClient

    func testErrorVerifyFixtureDecodesVerifyChallenge() throws {
        let bundle = Bundle(for: Self.self)
        let fixtureURL = try XCTUnwrap(bundle.url(forResource: "contract_fixtures", withExtension: "json"))
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: fixtureURL)) as? [String: Any])
        let verifyRaw = try XCTUnwrap(root["errorVerifyBody"])
        let verifyData = try JSONSerialization.data(withJSONObject: verifyRaw)

        let envelope = try CoreJSON.decoder().decode(CoreErrorEnvelope.self, from: verifyData)
        XCTAssertEqual(envelope.error.code, "need_verify")
        XCTAssertEqual(envelope.error.action, .companion)
        let challenge = try XCTUnwrap(envelope.error.verify)
        XCTAssertEqual(challenge.pageUrl, "https://www.douyin.com/user/self")
        XCTAssertTrue(challenge.probeUrl.contains("/aweme/v1/web/comment/list/reply/"))
        XCTAssertTrue(challenge.probeUrl.contains("item_id=1&comment_id=2"))
    }

    func testCoreClientVerifiedPostsToAuthVerifiedEndpoint() async throws {
        Replies1325URLProtocol.reset { _ in
            (200, Data(#"{"ok":true}"#.utf8))
        }
        let client = try makeClient()
        try await client.verified(mode: .douyin)

        let req = try XCTUnwrap(Replies1325URLProtocol.recordedRequests().last)
        XCTAssertEqual(req.httpMethod, "POST")
        XCTAssertEqual(req.url?.path, "/api/v1/auth/douyin/verified")
        XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer test-token-1325")
    }

    // MARK: - Probe evaluation

    func testDouyinVerifyProbeJudgesResponsesLikeDesktopAndAndroid() {
        let validReply = #"{"status_code":0,"comments":[{"cid":"r1"}]}"#
        XCTAssertTrue(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: validReply))
        XCTAssertTrue(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: #"{"status_code":0,"verify_data":{}}"#))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "eyJ0eXBlIjoidmVyaWZ5In0=", body: validReply))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: ""))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 403, verifyHeader: "", body: validReply))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: #"{"status_code":2154}"#))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: #"{"status_code":0,"verify_data":{"type":"verify"}}"#))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: #"{"status_code":0,"verify_data":"{\"fp\":\"abc\"}"}"#))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: #"{"status_code":0,"search_nil_info":{"search_nil_type":"verify_check"}}"#))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: #"{"status_code":0,"filter_detail":{"filter_type":"verify"}}"#))
        XCTAssertFalse(DouyinVerifyProbe.passed(status: 200, verifyHeader: "", body: "{}"))

        XCTAssertNil(DouyinVerifyProbe.parseState(nil))
        XCTAssertNil(DouyinVerifyProbe.parseState("null"))
        XCTAssertEqual(DouyinVerifyProbe.parseState(#"{"pending":true}"#), .pending)
        XCTAssertEqual(
            DouyinVerifyProbe.parseState(#"{"status":200,"verifyHeader":"","text":"{}"}"#),
            .done(status: 200, verifyHeader: "", text: "{}")
        )
        let probeURL = "https://www.douyin.com/aweme/v1/web/comment/list/reply/?item_id=v1&comment_id=c1"
        XCTAssertTrue(DouyinVerifyProbe.startProbeScript(probeURL: probeURL).contains("fetch("))
        XCTAssertTrue(DouyinVerifyProbe.startProbeScript(probeURL: probeURL).contains("item_id=v1&comment_id=c1"))
    }

    // MARK: - CommentsSheetController end-to-end reply verification & cursor recovery

    @MainActor
    func testCommentsSheetOffersLocalVerificationOnNeedVerifyAndRetriesOncePassed() throws {
        let probeURL = "https://www.douyin.com/aweme/v1/web/comment/list/reply/?device_platform=webapp&item_id=v1&comment_id=c1"
        let stateLock = NSLock()
        nonisolated(unsafe) var verified = false
        nonisolated(unsafe) var replyAttempts = 0
        nonisolated(unsafe) var verifiedPostCount = 0

        Replies1325URLProtocol.reset { request in
            let url = try XCTUnwrap(request.url)
            let path = url.path
            let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
            let query = Dictionary(uniqueKeysWithValues: items.map { ($0.name, $0.value ?? "") })

            if request.httpMethod == "POST", path == "/api/v1/auth/douyin/verified" {
                stateLock.lock()
                verified = true
                verifiedPostCount += 1
                stateLock.unlock()
                return (200, Data(#"{"ok":true}"#.utf8))
            }
            if path == "/api/v1/modes/douyin/emotes" {
                return (200, Data(#"{"packages":[]}"#.utf8))
            }
            if path == "/api/v1/modes/douyin/comments", let replyId = query["replyId"], !replyId.isEmpty {
                stateLock.lock()
                replyAttempts += 1
                let isVerified = verified
                stateLock.unlock()
                if isVerified {
                    return (200, Data(#"{"items":[{"id":"r1","author":"二楼","text":"楼中楼回复","timeText":"2026-12-22 10:00","likeCount":3}],"nextCursor":"","hasMore":false}"#.utf8))
                }
                let body = """
                {"error":{"code":"need_verify","message":"抖音要求先完成验证","action":"companion","verify":{"pageUrl":"https://www.douyin.com/user/self","probeUrl":"\(probeURL)"}}}
                """
                return (503, Data(body.utf8))
            }
            if path == "/api/v1/modes/douyin/comments" {
                return (200, Data(#"{"items":[{"id":"c1","author":"一楼","text":"一级评论","timeText":"2026-12-22 09:00","likeCount":12,"replyCount":3}],"nextCursor":"","hasMore":false,"canPost":true,"total":1}"#.utf8))
            }
            return (200, Data("{}".utf8))
        }

        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .running(endpoint), client: client, repository: repo)

        let card = repo.card(CoreMediaCard(
            source: .douyin,
            id: "v1",
            title: "测试视频",
            author: "作者",
            authorId: "u1",
            aspect: "9:16",
            durationSec: 15,
            isVertical: true,
            extra: ["comments": .int(1)]
        ))

        let vc = CommentsSheetController(card: card, store: store)
        var presentedChallenge: CoreVerifyChallenge?
        var pendingOnPassed: (@MainActor () -> Void)?
        vc.presentVerification = { mode, challenge, onPassed in
            XCTAssertEqual(mode, .douyin)
            presentedChallenge = challenge
            pendingOnPassed = onPassed
        }

        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        vc.view.layoutIfNeeded()

        waitUntil(timeout: 3.0, layout: vc.view) {
            self.findButton(in: vc.view, titleContains: "展开 3 条回复") != nil
        }

        let expandBtn = try XCTUnwrap(findButton(in: vc.view, titleContains: "展开 3 条回复"))
        expandBtn.sendActions(for: .touchUpInside)

        waitUntil(timeout: 3.0, layout: vc.view) {
            self.findButton(in: vc.view, titleContains: "去验证") != nil
        }
        let verifyBtn = try XCTUnwrap(findButton(in: vc.view, titleContains: "去验证"))
        XCTAssertFalse(verifyBtn.isHidden)
        verifyBtn.sendActions(for: .touchUpInside)

        XCTAssertEqual(presentedChallenge?.pageUrl, "https://www.douyin.com/user/self")
        XCTAssertEqual(presentedChallenge?.probeUrl, probeURL)
        let complete = try XCTUnwrap(pendingOnPassed)

        // Simulate user passing verification: notify Core & retry replies.
        let exp = expectation(description: "markVerified")
        Task { @MainActor in
            try? await store.markVerified(.douyin)
            complete()
            exp.fulfill()
        }
        wait(for: [exp], timeout: 3.0)

        waitUntil(timeout: 3.0, layout: vc.view) {
            self.findLabel(in: vc.view, textContains: "楼中楼回复") != nil
        }
        XCTAssertEqual(verifiedPostCount, 1)
        XCTAssertEqual(replyAttempts, 2)
        XCTAssertNil(findButton(in: vc.view, titleContains: "去验证"))
        XCTAssertNotNil(findLabel(in: vc.view, textContains: "楼中楼回复"))
    }

    @MainActor
    func testCommentsSheetRecoversFromExpiredReplyCursorAndDeduplicates() throws {
        let stateLock = NSLock()
        nonisolated(unsafe) var cursorsSeen: [String] = []
        nonisolated(unsafe) var sentExpiredOnce = false

        Replies1325URLProtocol.reset { request in
            let url = try XCTUnwrap(request.url)
            let path = url.path
            let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
            let query = Dictionary(uniqueKeysWithValues: items.map { ($0.name, $0.value ?? "") })

            if path == "/api/v1/modes/douyin/emotes" {
                return (200, Data(#"{"packages":[]}"#.utf8))
            }
            if path == "/api/v1/modes/douyin/comments", query["replyId"] == "c1" {
                let cursor = query["cursor"] ?? ""
                stateLock.lock()
                cursorsSeen.append(cursor)
                let expired = !sentExpiredOnce && cursor == "replies:v1:c1#page2"
                if expired { sentExpiredOnce = true }
                stateLock.unlock()

                if expired {
                    return (410, Data(#"{"error":{"code":"cursor_expired","message":"列表已过期，请刷新","action":"retry"}}"#.utf8))
                }
                if cursor.isEmpty, sentExpiredOnce {
                    // Retry after cursor_expired returns r1 (already shown) + r2 (new).
                    return (200, Data(#"{"items":[{"id":"r1","author":"二楼","text":"第一条回复","timeText":"2026-12-22 10:00"},{"id":"r2","author":"三楼","text":"第二条回复","timeText":"2026-12-22 10:01"}],"nextCursor":"","hasMore":false}"#.utf8))
                }
                return (200, Data(#"{"items":[{"id":"r1","author":"二楼","text":"第一条回复","timeText":"2026-12-22 10:00"}],"nextCursor":"replies:v1:c1#page2","hasMore":true}"#.utf8))
            }
            if path == "/api/v1/modes/douyin/comments" {
                return (200, Data(#"{"items":[{"id":"c1","author":"一楼","text":"一级评论","timeText":"2026-12-22 09:00","likeCount":5,"replyCount":2}],"nextCursor":"","hasMore":false,"canPost":true,"total":1}"#.utf8))
            }
            return (200, Data("{}".utf8))
        }

        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .running(endpoint), client: client, repository: repo)

        let card = repo.card(CoreMediaCard(
            source: .douyin,
            id: "v1",
            title: "测试视频",
            author: "作者",
            authorId: "u1",
            aspect: "9:16",
            durationSec: 15,
            isVertical: true,
            extra: ["comments": .int(1)]
        ))

        let vc = CommentsSheetController(card: card, store: store)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        vc.view.layoutIfNeeded()

        waitUntil(timeout: 3.0, layout: vc.view) {
            self.findButton(in: vc.view, titleContains: "展开 2 条回复") != nil
        }
        let expandFirst = try XCTUnwrap(findButton(in: vc.view, titleContains: "展开 2 条回复"))
        expandFirst.sendActions(for: .touchUpInside)

        waitUntil(timeout: 3.0, layout: vc.view) {
            self.findLabel(in: vc.view, textContains: "第一条回复") != nil
                && self.findButton(in: vc.view, titleContains: "展开更多") != nil
        }
        let expandMore = try XCTUnwrap(findButton(in: vc.view, titleContains: "展开更多"))
        expandMore.sendActions(for: .touchUpInside)

        waitUntil(timeout: 3.0, layout: vc.view) {
            self.findLabel(in: vc.view, textContains: "第二条回复") != nil
        }

        XCTAssertEqual(cursorsSeen, ["", "replies:v1:c1#page2", ""])
        XCTAssertEqual(countLabels(in: vc.view, textContains: "第一条回复"), 1, "duplicate r1 must be deduplicated")
        XCTAssertEqual(countLabels(in: vc.view, textContains: "第二条回复"), 1)
    }

    // MARK: - Helpers

    @MainActor
    private func waitUntil(timeout: TimeInterval, layout view: UIView? = nil, condition: () -> Bool) {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            view?.setNeedsLayout()
            view?.layoutIfNeeded()
            if condition() { return }
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        }
    }

    @MainActor
    private func findButton(in root: UIView, titleContains substring: String) -> UIButton? {
        if let button = root as? UIButton, !button.isHidden {
            let plain = button.title(for: .normal) ?? ""
            let attr = button.attributedTitle(for: .normal)?.string ?? ""
            let cfg = button.configuration?.title ?? ""
            if plain.contains(substring) || attr.contains(substring) || cfg.contains(substring) {
                return button
            }
        }
        for sub in root.subviews {
            if sub.isHidden { continue }
            if let hit = findButton(in: sub, titleContains: substring) {
                return hit
            }
        }
        return nil
    }

    @MainActor
    private func findLabel(in root: UIView, textContains substring: String) -> UILabel? {
        if let label = root as? UILabel, !label.isHidden {
            let text = label.text ?? label.attributedText?.string ?? ""
            if text.contains(substring) { return label }
        }
        for sub in root.subviews {
            if sub.isHidden { continue }
            if let hit = findLabel(in: sub, textContains: substring) {
                return hit
            }
        }
        return nil
    }

    @MainActor
    private func countLabels(in root: UIView, textContains substring: String) -> Int {
        var total = 0
        if let label = root as? UILabel, !label.isHidden {
            let text = label.text ?? label.attributedText?.string ?? ""
            if text.contains(substring) { total += 1 }
        }
        for sub in root.subviews where !sub.isHidden {
            total += countLabels(in: sub, textContains: substring)
        }
        return total
    }
}
