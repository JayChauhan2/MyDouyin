import UIKit
import XCTest
@testable import MyDouyin

/// #1319 iOS parity tests for Fanqie novel catalog refresh, `bookStatus` decoding,
/// ongoing vs completed end-of-book status, and picking up newly published chapters.
final class FanqieRefreshParityTests: XCTestCase {

    override func tearDown() {
        FanqieMockURLProtocol.reset()
        super.tearDown()
    }

    // MARK: - Wire decoding & query serialization

    func testCoreReadChapterDecodesBookStatusAndDefaultsEmpty() throws {
        let ongoingJSON = Data("""
        {
          "bookId": "b1",
          "bookTitle": "追更小说",
          "itemId": "c2",
          "title": "第2章",
          "index": 1,
          "total": 2,
          "prevId": "c1",
          "nextId": "",
          "paragraphs": ["正文内容。"],
          "bookStatus": "连载中"
        }
        """.utf8)
        let ongoingWire = try CoreJSON.decoder().decode(CoreReadChapter.self, from: ongoingJSON)
        XCTAssertEqual(ongoingWire.bookStatus, "连载中")
        XCTAssertEqual(CoreMediaRepository.chapter(ongoingWire).bookStatus, "连载中")

        let completedJSON = Data("""
        {
          "bookId": "b2",
          "itemId": "c99",
          "title": "大结局",
          "index": 98,
          "total": 99,
          "nextId": "",
          "paragraphs": ["完结撒花。"],
          "bookStatus": "已完结"
        }
        """.utf8)
        let completedWire = try CoreJSON.decoder().decode(CoreReadChapter.self, from: completedJSON)
        XCTAssertEqual(completedWire.bookStatus, "已完结")
        XCTAssertEqual(CoreMediaRepository.chapter(completedWire).bookStatus, "已完结")

        let omittedJSON = Data("""
        {"bookId": "b3", "itemId": "c1", "title": "第一章", "paragraphs": ["内容"], "bookStatus": null}
        """.utf8)
        let omittedWire = try CoreJSON.decoder().decode(CoreReadChapter.self, from: omittedJSON)
        XCTAssertEqual(omittedWire.bookStatus, "")
        XCTAssertEqual(CoreMediaRepository.chapter(omittedWire).bookStatus, "")
    }

    func testClientSerializesRefreshQueryParameterForDetailAndChapter() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        FanqieMockURLProtocol.setHandler { request in
            let path = request.url?.path ?? ""
            if path.hasSuffix("/detail") {
                return (200, Data(#"{"card":{"source":"fanqie","id":"b1","title":"追更小说"},"routes":[]}"#.utf8))
            }
            return (200, Data(#"{"bookId":"b1","itemId":"c2","title":"第2章","index":1,"total":2,"paragraphs":["正文"],"bookStatus":"连载中"}"#.utf8))
        }

        let wireCard = CoreMediaCard(source: .fanqie, id: "b1", title: "追更小说")
        _ = try await client.detail(card: wireCard)
        XCTAssertNil(try queryItems(FanqieMockURLProtocol.last?.url)["refresh"])

        _ = try await client.detail(card: wireCard, refresh: true)
        XCTAssertEqual(try queryItems(FanqieMockURLProtocol.last?.url)["refresh"], "1")

        _ = try await client.readChapter(mode: .fanqie, book: "b1", item: "c2")
        XCTAssertNil(try queryItems(FanqieMockURLProtocol.last?.url)["refresh"])

        _ = try await client.readChapter(mode: .fanqie, book: "b1", item: "c2", refresh: true)
        let chQuery = try queryItems(FanqieMockURLProtocol.last?.url)
        XCTAssertEqual(chQuery["book"], "b1")
        XCTAssertEqual(chQuery["item"], "c2")
        XCTAssertEqual(chQuery["refresh"], "1")

        let domainCard = makeFanqieCard(id: "b1")
        _ = try await repo.detail(for: domainCard, refresh: true)
        XCTAssertEqual(try queryItems(FanqieMockURLProtocol.last?.url)["refresh"], "1")

        let chapter = try await repo.chapter(mode: .fanqie, bookId: "b1", itemId: "c2", refresh: true)
        XCTAssertEqual(try queryItems(FanqieMockURLProtocol.last?.url)["refresh"], "1")
        XCTAssertEqual(chapter.bookStatus, "连载中")
    }

    // MARK: - Ongoing vs completed status text

    func testEndOfBookStatusDistinguishesOngoingFromCompleted() {
        XCTAssertEqual(
            NovelReaderViewController.endOfChapterText(hasNextChapter: false, bookStatus: "已完结", supportsUpdateCheck: true),
            "全书完"
        )
        XCTAssertEqual(
            NovelReaderViewController.endOfChapterText(hasNextChapter: false, bookStatus: "已完结", supportsUpdateCheck: false),
            "全书完"
        )
        XCTAssertEqual(
            NovelReaderViewController.endOfChapterText(hasNextChapter: false, bookStatus: "连载中", supportsUpdateCheck: true),
            "已读到最新章节 · 再翻一页检查更新"
        )
        XCTAssertEqual(
            NovelReaderViewController.endOfChapterText(hasNextChapter: false, bookStatus: "", supportsUpdateCheck: true),
            "已读到最新章节 · 再翻一页检查更新"
        )
        XCTAssertEqual(
            NovelReaderViewController.endOfChapterText(hasNextChapter: false, bookStatus: "连载中", supportsUpdateCheck: false),
            "已读到最新章节"
        )
        XCTAssertEqual(
            NovelReaderViewController.endOfChapterText(hasNextChapter: true, bookStatus: "连载中", supportsUpdateCheck: true),
            "本章完 · 继续翻页进入下一章"
        )
        XCTAssertEqual(NovelReaderViewController.endOfBookToast(bookStatus: "已完结"), "全书完")
        XCTAssertEqual(NovelReaderViewController.endOfBookToast(bookStatus: "连载中"), "已读到最新章节")
        XCTAssertEqual(NovelReaderViewController.endOfBookToast(bookStatus: ""), "已读到最新章节")
        XCTAssertEqual(NovelReaderViewController.tocRefreshToast(addedCount: 2), "已更新至最新目录（新增 2 章）")
        XCTAssertEqual(NovelReaderViewController.tocRefreshToast(addedCount: 0), "已是最新目录")
    }

    // MARK: - Reader refresh & end-of-book chapter discovery

    @MainActor
    func testOngoingBookRefreshesOnOpenAndAdvancesWhenNewChapterPublished() async throws {
        let state = UnfairLock(initialState: false) // publishedCh3
        let book = makeFanqieCard(id: "book-1319", title: "追更小说")

        FanqieMockURLProtocol.setHandler { request in
            let url = request.url!
            let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
            let query = Dictionary(uniqueKeysWithValues: items.map { ($0.name, $0.value ?? "") })
            let hasCh3 = state.withLock { $0 }
            switch url.path {
            case "/api/v1/modes/fanqie/chapter":
                let ids = hasCh3 ? ["c1", "c2", "c3"] : ["c1", "c2"]
                let target = (query["item"] ?? "").isEmpty ? "c2" : (query["item"] ?? "c2")
                let idx = ids.firstIndex(of: target) ?? 0
                let prevId = idx > 0 ? ids[idx - 1] : ""
                let nextId = idx + 1 < ids.count ? ids[idx + 1] : ""
                let payload = CoreReadChapter(
                    bookId: book.id,
                    bookTitle: book.title,
                    itemId: ids[idx],
                    title: "第\(idx + 1)章",
                    index: idx,
                    total: ids.count,
                    prevId: prevId,
                    nextId: nextId,
                    paragraphs: ["第\(idx + 1)章正文内容。"],
                    bookStatus: "连载中"
                )
                return (200, (try? CoreJSON.encoder().encode(payload)) ?? Data())
            case "/api/v1/modes/fanqie/detail":
                var eps = [
                    CoreEpisode(index: 0, id: "c1", title: "第1章"),
                    CoreEpisode(index: 1, id: "c2", title: "第2章"),
                ]
                if hasCh3 {
                    eps.append(CoreEpisode(index: 2, id: "c3", title: "第3章 新更新"))
                }
                let det = CoreDetail(
                    card: CoreMediaCard(source: .fanqie, id: book.id, title: book.title, totalEpisodes: eps.count),
                    tags: ["玄幻", "连载中"],
                    routes: [CoreRoute(id: "toc", name: "目录", episodes: eps)],
                    canCollect: true,
                    collected: true
                )
                return (200, (try? CoreJSON.encoder().encode(det)) ?? Data())
            case "/api/v1/fanqie/audio/tones":
                return (200, Data(#"{"tones":[]}"#.utf8))
            default:
                return (200, Data(#"{"ok":true}"#.utf8))
            }
        }

        let client = try makeClient()
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .running(client.endpoint), client: client, repository: CoreMediaRepository(client: client))

        let vc = NovelReaderViewController(book: book, chapterIndex: 0, store: store)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        vc.view.layoutIfNeeded()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }

        try await waitUntil {
            vc.currentChapterData.itemId == "c2" && vc.currentTOC.count == 2
        }

        let initialChapterQueries = FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/chapter")
            .compactMap { try? queryItems($0.url) }
        XCTAssertTrue(
            initialChapterQueries.contains(where: { $0["item"] == "" && $0["refresh"] == "1" }),
            "Opening a Fanqie book must request chapter with refresh=1, got \(initialChapterQueries)"
        )
        let initialDetailQueries = FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/detail")
            .compactMap { try? queryItems($0.url) }
        XCTAssertTrue(
            initialDetailQueries.contains(where: { $0["refresh"] == "1" }),
            "Opening a Fanqie book must request TOC detail with refresh=1, got \(initialDetailQueries)"
        )
        XCTAssertEqual(vc.currentChapterData.bookStatus, "连载中")
        XCTAssertEqual(vc.currentChapterData.nextItemId, "")
        XCTAssertTrue(vc.isCheckUpdatesButtonVisible, "Ongoing book at last cached page should show 检查新章节 button")

        // Upstream publishes chapter 3; turning forward triggers refresh=1 and immediately advances to c3.
        state.withLock { $0 = true }
        vc.turnPage(forward: true, vertical: false)

        try await waitUntil {
            vc.currentChapterData.itemId == "c3"
        }

        let chapterQueriesAfter = FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/chapter")
            .compactMap { try? queryItems($0.url) }
        XCTAssertTrue(
            chapterQueriesAfter.contains(where: { $0["item"] == "c2" && $0["refresh"] == "1" }),
            "End-of-book check must request refresh=1 on current chapter c2, got \(chapterQueriesAfter)"
        )
        XCTAssertEqual(vc.currentChapterData.totalChapters, 3)
        XCTAssertEqual(vc.currentChapterData.chapterIndex, 2)
    }

    @MainActor
    func testCompletedBookHidesCheckUpdatesButtonAndDoesNotPollOnNextTurn() async throws {
        let book = makeFanqieCard(id: "book-done", title: "完结小说")

        FanqieMockURLProtocol.setHandler { request in
            let url = request.url!
            switch url.path {
            case "/api/v1/modes/fanqie/chapter":
                let payload = CoreReadChapter(
                    bookId: book.id,
                    bookTitle: book.title,
                    itemId: "c2",
                    title: "第2章 大结局",
                    index: 1,
                    total: 2,
                    prevId: "c1",
                    nextId: "",
                    paragraphs: ["全书完结正文。"],
                    bookStatus: "已完结"
                )
                return (200, (try? CoreJSON.encoder().encode(payload)) ?? Data())
            case "/api/v1/modes/fanqie/detail":
                let eps = [
                    CoreEpisode(index: 0, id: "c1", title: "第1章"),
                    CoreEpisode(index: 1, id: "c2", title: "第2章 大结局"),
                ]
                let det = CoreDetail(
                    card: CoreMediaCard(source: .fanqie, id: book.id, title: book.title, totalEpisodes: 2),
                    tags: ["悬疑", "已完结"],
                    routes: [CoreRoute(id: "toc", name: "目录", episodes: eps)]
                )
                return (200, (try? CoreJSON.encoder().encode(det)) ?? Data())
            case "/api/v1/fanqie/audio/tones":
                return (200, Data(#"{"tones":[]}"#.utf8))
            default:
                return (200, Data(#"{"ok":true}"#.utf8))
            }
        }

        let client = try makeClient()
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .running(client.endpoint), client: client, repository: CoreMediaRepository(client: client))

        let vc = NovelReaderViewController(book: book, chapterIndex: 0, store: store)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        vc.view.layoutIfNeeded()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }

        try await waitUntil {
            vc.currentChapterData.itemId == "c2" && vc.currentTOC.count == 2
        }

        XCTAssertEqual(vc.currentChapterData.bookStatus, "已完结")
        XCTAssertFalse(vc.isCheckUpdatesButtonVisible, "Completed book must not show 检查新章节 button")

        let countBefore = FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/chapter").count
        vc.turnPage(forward: true, vertical: false)
        try await Task.sleep(nanoseconds: 120_000_000)
        let countAfter = FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/chapter").count
        XCTAssertEqual(countAfter, countBefore, "Completed book should not issue a refresh check on forward turn")
    }

    @MainActor
    func testRefreshTOCPicksUpNewlyPublishedChaptersAndSyncsCurrentChapter() async throws {
        let chapterCount = UnfairLock(initialState: 2)
        let book = makeFanqieCard(id: "book-toc", title: "目录刷新测试")

        FanqieMockURLProtocol.setHandler { request in
            let url = request.url!
            let total = chapterCount.withLock { $0 }
            let ids = (1...total).map { "c\($0)" }
            switch url.path {
            case "/api/v1/modes/fanqie/chapter":
                let payload = CoreReadChapter(
                    bookId: book.id,
                    bookTitle: book.title,
                    itemId: "c2",
                    title: "第2章",
                    index: 1,
                    total: ids.count,
                    prevId: "c1",
                    nextId: ids.count > 2 ? "c3" : "",
                    paragraphs: ["第2章正文。"],
                    bookStatus: "连载中"
                )
                return (200, (try? CoreJSON.encoder().encode(payload)) ?? Data())
            case "/api/v1/modes/fanqie/detail":
                let eps = ids.enumerated().map { idx, id in
                    CoreEpisode(index: idx, id: id, title: "第\(idx + 1)章")
                }
                let det = CoreDetail(
                    card: CoreMediaCard(source: .fanqie, id: book.id, title: book.title, totalEpisodes: eps.count),
                    tags: ["都市", "连载中"],
                    routes: [CoreRoute(id: "toc", name: "目录", episodes: eps)]
                )
                return (200, (try? CoreJSON.encoder().encode(det)) ?? Data())
            case "/api/v1/fanqie/audio/tones":
                return (200, Data(#"{"tones":[]}"#.utf8))
            default:
                return (200, Data(#"{"ok":true}"#.utf8))
            }
        }

        let client = try makeClient()
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .running(client.endpoint), client: client, repository: CoreMediaRepository(client: client))

        let vc = NovelReaderViewController(book: book, chapterIndex: 0, store: store)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        vc.view.layoutIfNeeded()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }

        try await waitUntil {
            vc.currentChapterData.itemId == "c2" && vc.currentTOC.count == 2
        }
        XCTAssertEqual(vc.currentChapterData.nextItemId, "")

        // Two new chapters appear upstream.
        chapterCount.withLock { $0 = 4 }
        let refreshed = try await vc.refreshTOC()
        XCTAssertEqual(refreshed.addedCount, 2)
        XCTAssertEqual(refreshed.titles.count, 4)
        XCTAssertEqual(refreshed.currentIndex, 1)
        XCTAssertEqual(vc.currentTOC.count, 4)
        XCTAssertEqual(vc.currentChapterData.nextItemId, "c3")
        XCTAssertEqual(vc.currentChapterData.totalChapters, 4)
        XCTAssertEqual(vc.currentChapterData.bookStatus, "连载中")

        let detailQueries = FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/detail")
            .compactMap { try? queryItems($0.url) }
        XCTAssertTrue(detailQueries.allSatisfy { $0["refresh"] == "1" })

        // Refreshing again with no new chapters reports addedCount == 0.
        let second = try await vc.refreshTOC()
        XCTAssertEqual(second.addedCount, 0)
        XCTAssertEqual(second.titles.count, 4)
    }

    @MainActor
    func testMediaDetailRequestsRefreshForFanqieBooksOnOpen() async throws {
        FanqieMockURLProtocol.setHandler { request in
            let path = request.url?.path ?? ""
            if path == "/api/v1/modes/fanqie/detail" {
                let det = CoreDetail(
                    card: CoreMediaCard(source: .fanqie, id: "fq-detail", title: "番茄新书", totalEpisodes: 3),
                    tags: ["连载中"],
                    routes: [CoreRoute(id: "toc", name: "目录", episodes: [
                        CoreEpisode(index: 0, id: "c1", title: "第1章"),
                        CoreEpisode(index: 1, id: "c2", title: "第2章"),
                        CoreEpisode(index: 2, id: "c3", title: "第3章"),
                    ])]
                )
                return (200, (try? CoreJSON.encoder().encode(det)) ?? Data())
            }
            let det = CoreDetail(
                card: CoreMediaCard(source: .bili, id: "BV1xx", title: "测试视频"),
                routes: []
            )
            return (200, (try? CoreJSON.encoder().encode(det)) ?? Data())
        }

        let client = try makeClient()
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .running(client.endpoint), client: client, repository: CoreMediaRepository(client: client))
        let router = AppRouter(store: store)

        let fanqieVC = MediaDetailViewController(card: makeFanqieCard(id: "fq-detail"), store: store, router: router)
        fanqieVC.loadViewIfNeeded()
        try await waitUntil {
            !FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/detail").isEmpty
        }
        let fqQuery = try queryItems(FanqieMockURLProtocol.captured(path: "/api/v1/modes/fanqie/detail").first?.url)
        XCTAssertEqual(fqQuery["refresh"], "1", "Fanqie detail must request refresh=1 on open")

        let biliCard = MediaCard(
            id: "BV1xx", source: .bili, title: "测试视频", subtitle: "", author: "", authorId: "",
            aspect: .landscape, badge: "", categoryTag: "", score: "", durationSec: 60, progressSec: 0,
            episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "",
            likeCountText: "", commentCountText: "", publishedText: "", artworkMood: .coralRose,
            artworkMonogram: "测", coverURL: nil
        )
        let biliVC = MediaDetailViewController(card: biliCard, store: store, router: router)
        biliVC.loadViewIfNeeded()
        try await waitUntil {
            !FanqieMockURLProtocol.captured(path: "/api/v1/modes/bili/detail").isEmpty
        }
        let biliQuery = try queryItems(FanqieMockURLProtocol.captured(path: "/api/v1/modes/bili/detail").first?.url)
        XCTAssertNil(biliQuery["refresh"], "Non-Fanqie detail should not force refresh=1 on open")
    }

    // MARK: - Helpers

    private func makeClient() throws -> CoreClient {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [FanqieMockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: configuration
        )
    }

    private func makeFanqieCard(id: String, title: String = "追更小说") -> MediaCard {
        MediaCard(
            id: id,
            source: .fanqie,
            title: title,
            subtitle: "",
            author: "作者",
            authorId: "author-1",
            aspect: .poster,
            badge: "连载中",
            categoryTag: "玄幻",
            score: "9.4",
            durationSec: 0,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 2,
            isLive: false,
            isVertical: false,
            viewerCountText: "",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: .crimsonGold,
            artworkMonogram: "追",
            coverURL: nil
        )
    }

    private func queryItems(_ url: URL?) throws -> [String: String] {
        let components = try XCTUnwrap(URLComponents(url: try XCTUnwrap(url), resolvingAgainstBaseURL: false))
        return Dictionary(uniqueKeysWithValues: (components.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    }

    @MainActor
    private func waitUntil(timeout: TimeInterval = 5.0, condition: @escaping @MainActor () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return }
            try await Task.sleep(nanoseconds: 25_000_000)
        }
        XCTFail("Timed out waiting for condition")
    }
}

private final class FanqieMockURLProtocol: URLProtocol, @unchecked Sendable {
    typealias Handler = @Sendable (URLRequest) -> (Int, Data)

    private struct State {
        var handler: Handler?
        var captured: [URLRequest] = []
    }

    private static let state = UnfairLock(initialState: State())

    static func setHandler(_ handler: @escaping Handler) {
        state.withLock { $0.handler = handler }
    }

    static func captured(path: String) -> [URLRequest] {
        state.withLock { $0.captured.filter { $0.url?.path == path } }
    }

    static var last: URLRequest? {
        state.withLock { $0.captured.last }
    }

    static func reset() {
        state.withLock { $0 = State() }
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let (status, data) = Self.state.withLock { state -> (Int, Data) in
            state.captured.append(request)
            return state.handler?(request) ?? (200, Data("{}".utf8))
        }
        let response = HTTPURLResponse(
            url: request.url!,
            statusCode: status,
            httpVersion: "HTTP/1.1",
            headerFields: ["Content-Type": "application/json; charset=utf-8"]
        )!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: data)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}
