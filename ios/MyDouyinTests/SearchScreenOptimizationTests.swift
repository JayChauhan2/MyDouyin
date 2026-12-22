import UIKit
import XCTest
@testable import MyDouyin

/// Verifies #1341 iOS Douyin Search optimizations:
/// 1. Compact top bar with no redundant "搜索" navigation title header.
/// 2. Secondary category tabs (综合 / 视频 / 直播 / 用户) that route directly to videos, live rooms, or users.
/// 3. Compact full-width vertical list layout (`SearchUserRowCell`) for user search results instead of waterfall grid cards.
@MainActor
final class SearchScreenOptimizationTests: XCTestCase {

    private let phoneSize = CGSize(width: 393, height: 852)

    override func tearDown() {
        MockURLProtocol.reset()
        super.tearDown()
    }

    // MARK: - 1. Compact Top Bar (No "搜索" Title Header)

    func testTopSearchTitleHeaderIsRemovedAndSearchBarSitsCompactlyAtTop() throws {
        let (shell, _, window) = makeShell(mode: .douyin)
        shell.selectTab(.search)
        settle(shell)

        let nav = shell.activeNavigationController
        let searchVC = try XCTUnwrap(nav.topViewController as? SearchViewController)

        XCTAssertTrue(searchVC.prefersHiddenNavigationBar, "SearchViewController must opt into SystemNavigationBarHiding")
        XCTAssertTrue(nav.isNavigationBarHidden, "System navigation bar with '搜索' title must be hidden")
        XCTAssertTrue((searchVC.navigationItem.title ?? "").isEmpty, "navigationItem.title must not render a redundant '搜索' title")

        // No visible UILabel in SearchViewController's header area should display "搜索".
        let textField = try XCTUnwrap(firstDescendant(ofType: UITextField.self, in: searchVC.view))
        let searchPillTop = textField.convert(textField.bounds, to: window).minY
        let safeTop = searchVC.view.safeAreaInsets.top
        XCTAssertLessThan(
            searchPillTop - safeTop,
            24,
            "Search input bar should sit directly under safeArea top without a 44pt title bar (offset=\(searchPillTop - safeTop))"
        )

        let headerLabels = allVisibleLabels(in: searchVC.view).filter { label in
            let frame = label.convert(label.bounds, to: window)
            return frame.maxY <= searchPillTop + 4
        }
        XCTAssertFalse(
            headerLabels.contains { $0.text == "搜索" },
            "No '搜索' title label should appear above the search bar: \(headerLabels.compactMap(\.text))"
        )
    }

    // MARK: - 2. Secondary Category Tabs (综合 / 视频 / 直播 / 用户)

    func testSecondaryCategoryTabsSwitchBetweenAllVideosLiveAndUsers() async throws {
        let (store, router, vc, window) = try makeCoreBackedSearch(mode: .douyin)
        _ = (store, router, window)

        MockURLProtocol.route("/api/v1/search/suggest", 200, Data(#"{"suggestions":[],"hot":["美食"],"recent":[]}"#.utf8))
        MockURLProtocol.route("/api/v1/search", 200, Data(Self.douyinMultiSectionSearchJSON.utf8))

        vc.openSearch(query: "美食")
        try await waitUntil("multi-section search results load") {
            !self.isHidden(id: "search.resultTabBar", in: vc.view)
                && self.firstDescendant(ofType: UICollectionView.self, in: vc.view).map { $0.numberOfSections >= 3 } == true
        }
        settle(vc)

        // All 4 secondary tabs exist and default to 综合.
        let allTab = try XCTUnwrap(descendant(withId: "search.resultTab.all", in: vc.view) as? UIButton)
        let videoTab = try XCTUnwrap(descendant(withId: "search.resultTab.video", in: vc.view) as? UIButton)
        let liveTab = try XCTUnwrap(descendant(withId: "search.resultTab.live", in: vc.view) as? UIButton)
        let userTab = try XCTUnwrap(descendant(withId: "search.resultTab.user", in: vc.view) as? UIButton)

        XCTAssertEqual(vc.selectedResultTab, .all)
        XCTAssertTrue(allTab.accessibilityTraits.contains(.selected))
        XCTAssertEqual(allTab.accessibilityLabel, "综合")
        XCTAssertEqual(videoTab.accessibilityLabel, "视频")
        XCTAssertEqual(liveTab.accessibilityLabel, "直播")
        XCTAssertEqual(userTab.accessibilityLabel, "用户")

        let cv = try XCTUnwrap(firstDescendant(ofType: UICollectionView.self, in: vc.view))

        // In 综合: section 0 is capped user preview (3 of 5), section 1 is live rail (2), section 2 is videos (4), section 3 is loadMore.
        XCTAssertEqual(cv.numberOfItems(inSection: 0), 3, "综合 tab previews top 3 users so videos stay reachable")
        XCTAssertEqual(cv.numberOfItems(inSection: 1), 2, "综合 tab includes live rooms")
        XCTAssertEqual(cv.numberOfItems(inSection: 2), 4, "综合 tab includes video grid")

        // Switch to 视频 tab: videos appear immediately at section 0 with ZERO users above them.
        videoTab.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertEqual(vc.selectedResultTab, .video)
        XCTAssertTrue(videoTab.accessibilityTraits.contains(.selected))
        XCTAssertEqual(cv.numberOfSections, 2, "视频 tab shows video section + loadMore")
        XCTAssertEqual(cv.numberOfItems(inSection: 0), 4)
        let firstVideoCell = try XCTUnwrap(cv.cellForItem(at: IndexPath(item: 0, section: 0)))
        XCTAssertTrue(firstVideoCell is ShortVideoCardCell, "视频 tab must render video cards at section 0, got \(type(of: firstVideoCell))")

        // Switch to 直播 tab: live rooms appear directly at section 0 + loadMore.
        liveTab.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertEqual(vc.selectedResultTab, .live)
        XCTAssertTrue(liveTab.accessibilityTraits.contains(.selected))
        XCTAssertEqual(cv.numberOfSections, 2, "直播 tab shows live section + loadMore")
        XCTAssertEqual(cv.numberOfItems(inSection: 0), 2)

        // Switch to 用户 tab: ALL 5 users appear (uncapped), rendered as SearchUserRowCell.
        userTab.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertEqual(vc.selectedResultTab, .user)
        XCTAssertTrue(userTab.accessibilityTraits.contains(.selected))
        XCTAssertEqual(cv.numberOfSections, 1, "用户 tab shows only the users section")
        XCTAssertEqual(cv.numberOfItems(inSection: 0), 5, "用户 tab shows all 5 matching users without preview cap")
        for item in 0..<5 {
            let cell = try XCTUnwrap(cv.cellForItem(at: IndexPath(item: item, section: 0)))
            XCTAssertTrue(cell is SearchUserRowCell, "用户 tab item \(item) must be SearchUserRowCell")
        }

        // Return to 综合 and tap "查看全部 5 位" header action to jump straight into 用户 tab.
        allTab.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertEqual(vc.selectedResultTab, .all)
        let userHeader = try XCTUnwrap(
            cv.supplementaryView(
                forElementKind: UICollectionView.elementKindSectionHeader,
                at: IndexPath(item: 0, section: 0)
            )
        )
        let viewAllUsersButton = try XCTUnwrap(allDescendants(ofType: UIButton.self, in: userHeader).first { !$0.isHidden })
        XCTAssertEqual(viewAllUsersButton.title(for: .normal), "查看全部 5 位")
        viewAllUsersButton.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertEqual(vc.selectedResultTab, .user, "Tapping '查看全部 5 位' must jump directly to the 用户 tab")
        XCTAssertEqual(cv.numberOfItems(inSection: 0), 5)
    }

    // MARK: - 3. Compact Full-Width Vertical User List Layout

    func testUserSearchResultsRenderAsCompactFullWidthListRowsNotWaterfallColumns() async throws {
        let (_, router, vc, window) = try makeCoreBackedSearch(mode: .douyin)
        _ = window

        MockURLProtocol.route("/api/v1/search/suggest", 200, Data(#"{"suggestions":[],"hot":[],"recent":[]}"#.utf8))
        MockURLProtocol.route("/api/v1/search", 200, Data(Self.douyinMultiSectionSearchJSON.utf8))
        MockURLProtocol.route("/api/v1/play/interact", 200, Data(#"{"followed":true,"liked":false,"collected":false,"likeCount":0,"favoriteCount":0,"shareCount":0,"commentCount":0}"#.utf8))

        vc.openSearch(query: "美食")
        try await waitUntil("user/live/video sections load") {
            self.firstDescendant(ofType: UICollectionView.self, in: vc.view).map { $0.numberOfSections >= 3 } == true
        }
        settle(vc)

        let cv = try XCTUnwrap(firstDescendant(ofType: UICollectionView.self, in: vc.view))

        // Verify compact full-width rows in 综合 tab first.
        try assertCompactFullWidthUserRows(in: cv, section: 0, expectedCount: 3)

        // Switch to 用户 tab and verify all 5 rows use full-width compact vertical list geometry.
        let userTab = try XCTUnwrap(descendant(withId: "search.resultTab.user", in: vc.view) as? UIButton)
        userTab.sendActions(for: .touchUpInside)
        settle(vc)

        try assertCompactFullWidthUserRows(in: cv, section: 0, expectedCount: 5)

        // Verify row metadata (nickname, stats, bio, live badge, follow button) & interactive follow toggle.
        let firstRow = try XCTUnwrap(cv.cellForItem(at: IndexPath(item: 0, section: 0)) as? SearchUserRowCell)
        let rowTexts = allVisibleLabels(in: firstRow.contentView).compactMap(\.text)
        XCTAssertTrue(rowTexts.contains("美食博主1号"), "Row must show user nickname: \(rowTexts)")
        XCTAssertTrue(rowTexts.contains("12.3万粉丝 · 48作品"), "Row must show follower/works subtitle: \(rowTexts)")
        XCTAssertTrue(rowTexts.contains("专注川渝街头小吃探店"), "Row must show bio signature: \(rowTexts)")
        XCTAssertTrue(rowTexts.contains { $0.contains("直播中") }, "Live user must show live badge: \(rowTexts)")

        let followButton = try XCTUnwrap(descendant(withId: "search.userRow.followButton", in: firstRow) as? UIButton)
        XCTAssertFalse(followButton.isHidden)
        XCTAssertEqual(followButton.configuration?.attributedTitle.map { String($0.characters) }, "关注")

        followButton.sendActions(for: .touchUpInside)
        try await waitUntil("follow button flips to 已关注") {
            cv.layoutIfNeeded()
            guard let cell = cv.cellForItem(at: IndexPath(item: 0, section: 0)) as? SearchUserRowCell,
                  let btn = self.descendant(withId: "search.userRow.followButton", in: cell) as? UIButton else { return false }
            return btn.configuration?.attributedTitle.map { String($0.characters) } == "已关注"
        }

        // Tapping a user row opens CreatorProfileViewController.
        let nav = try XCTUnwrap(vc.navigationController)
        _ = router
        vc.collectionView(cv, didSelectItemAt: IndexPath(item: 0, section: 0))
        settle(vc)
        XCTAssertTrue(nav.topViewController is CreatorProfileViewController, "Tapping a user row must push CreatorProfileViewController")
    }

    // MARK: - Assertions & Fixtures

    private func assertCompactFullWidthUserRows(
        in collectionView: UICollectionView,
        section: Int,
        expectedCount: Int,
        file: StaticString = #filePath,
        line: UInt = #line
    ) throws {
        XCTAssertEqual(collectionView.numberOfItems(inSection: section), expectedCount, file: file, line: line)
        collectionView.layoutIfNeeded()

        var frames: [CGRect] = []
        for item in 0..<expectedCount {
            let indexPath = IndexPath(item: item, section: section)
            let attrs = try XCTUnwrap(collectionView.layoutAttributesForItem(at: indexPath), file: file, line: line)
            frames.append(attrs.frame)

            // Full-width row (collectionView width minus 16pt leading + 16pt trailing insets = 361pt on 393pt iPhone).
            let expectedFullWidth = collectionView.bounds.width - Theme.Space.lg * 2
            XCTAssertEqual(
                attrs.frame.width,
                expectedFullWidth,
                accuracy: 2.0,
                "User row \(item) must span full content width (not multi-column waterfall)",
                file: file,
                line: line
            )
            XCTAssertLessThan(
                attrs.frame.height,
                110,
                "User row \(item) must stay compact (< 110pt), not an oversized waterfall card",
                file: file,
                line: line
            )
            if let cell = collectionView.cellForItem(at: indexPath) {
                XCTAssertTrue(cell is SearchUserRowCell, "User row \(item) must be SearchUserRowCell", file: file, line: line)
            }
        }

        // Consecutive rows must stack vertically in 1 column (same minX, strictly increasing minY).
        for idx in 1..<frames.count {
            XCTAssertEqual(frames[idx].minX, frames[0].minX, accuracy: 1.0, "Rows must share single-column minX", file: file, line: line)
            XCTAssertGreaterThan(frames[idx].minY, frames[idx - 1].minY + 40, "Row \(idx) must sit vertically below row \(idx - 1)", file: file, line: line)
        }
    }

    private func makeShell(mode: ModeID) -> (MainShellController, AppRouter, UIWindow) {
        let suite = "SearchScreenOptimizationTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }

        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        store.selectMode(mode)
        let router = AppRouter(store: store)
        let shell = MainShellController(store: store, router: router, defaults: defaults)
        router.shell = shell
        if #available(iOS 17.0, *) {
            shell.traitOverrides.horizontalSizeClass = .compact
        }
        let window = UIWindow(frame: CGRect(origin: .zero, size: phoneSize))
        window.rootViewController = shell
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(shell)
        return (shell, router, window)
    }

    private func makeCoreBackedSearch(mode: ModeID) throws -> (AppStore, AppRouter, SearchViewController, UIWindow) {
        let suite = "SearchScreenOptimizationTests.core.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }

        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockURLProtocol.self]
        let client = try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: config
        )
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        store.attachCore(state: .stopped, client: client, repository: repo)
        store.selectMode(mode)

        let router = AppRouter(store: store)
        let vc = SearchViewController(store: store, router: router)
        let nav = UINavigationController(rootViewController: vc)
        let window = UIWindow(frame: CGRect(origin: .zero, size: phoneSize))
        window.rootViewController = nav
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(nav)
        return (store, router, vc, window)
    }

    private func waitUntil(
        _ description: String,
        timeout: TimeInterval = 3.0,
        file: StaticString = #filePath,
        line: UInt = #line,
        condition: @escaping @MainActor () -> Bool
    ) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return }
            try await Task.sleepCompat(milliseconds: 25)
        }
        XCTFail("Timed out waiting for \(description)", file: file, line: line)
    }

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        vc.view.layoutIfNeeded()
    }

    private func isHidden(id: String, in root: UIView) -> Bool {
        guard let view = descendant(withId: id, in: root) else { return true }
        return view.isHidden
    }

    private func descendant(withId id: String, in root: UIView) -> UIView? {
        if root.accessibilityIdentifier == id { return root }
        for sub in root.subviews {
            if let hit = descendant(withId: id, in: sub) { return hit }
        }
        return nil
    }

    private func firstDescendant<T: UIView>(ofType type: T.Type, in root: UIView) -> T? {
        if let match = root as? T { return match }
        for sub in root.subviews {
            if let hit = firstDescendant(ofType: type, in: sub) { return hit }
        }
        return nil
    }

    private func allDescendants<T: UIView>(ofType type: T.Type, in root: UIView) -> [T] {
        var out: [T] = []
        if let match = root as? T { out.append(match) }
        for sub in root.subviews {
            out.append(contentsOf: allDescendants(ofType: type, in: sub))
        }
        return out
    }

    private func allVisibleLabels(in root: UIView) -> [UILabel] {
        guard !root.isHidden, root.alpha > 0.01 else { return [] }
        var out: [UILabel] = []
        if let label = root as? UILabel, let text = label.text, !text.isEmpty {
            out.append(label)
        }
        for sub in root.subviews {
            out.append(contentsOf: allVisibleLabels(in: sub))
        }
        return out
    }

    private static let douyinMultiSectionSearchJSON = """
    {
      "sections": [
        {
          "source": "douyin",
          "kind": "user",
          "label": "用户",
          "items": [
            {
              "source": "douyin",
              "id": "user:sec_u1",
              "title": "美食博主1号",
              "subtitle": "12.3万粉丝 · 48作品",
              "author": "美食博主1号",
              "authorId": "sec_u1",
              "aspect": "3:4",
              "badge": "直播中",
              "extra": {
                "followed": false,
                "canFollow": true,
                "signature": "专注川渝街头小吃探店",
                "followers": 123000,
                "works": 48
              }
            },
            {
              "source": "douyin",
              "id": "user:sec_u2",
              "title": "美食博主2号",
              "subtitle": "8.4万粉丝 · 22作品",
              "author": "美食博主2号",
              "authorId": "sec_u2",
              "aspect": "3:4",
              "extra": {
                "followed": true,
                "canFollow": true,
                "signature": "家庭快手菜教程"
              }
            },
            {
              "source": "douyin",
              "id": "user:sec_u3",
              "title": "美食博主3号",
              "subtitle": "5.1万粉丝 · 19作品",
              "author": "美食博主3号",
              "authorId": "sec_u3",
              "aspect": "3:4",
              "extra": {
                "followed": false,
                "canFollow": false,
                "signature": "深夜食堂记录"
              }
            },
            {
              "source": "douyin",
              "id": "user:sec_u4",
              "title": "美食博主4号",
              "subtitle": "3.2万粉丝 · 15作品",
              "author": "美食博主4号",
              "authorId": "sec_u4",
              "aspect": "3:4",
              "extra": {
                "followed": false,
                "canFollow": true
              }
            },
            {
              "source": "douyin",
              "id": "user:sec_u5",
              "title": "美食博主5号",
              "subtitle": "1.8万粉丝 · 10作品",
              "author": "美食博主5号",
              "authorId": "sec_u5",
              "aspect": "3:4",
              "extra": {
                "followed": false,
                "canFollow": true
              }
            }
          ]
        },
        {
          "source": "douyin",
          "kind": "live",
          "label": "直播",
          "nextCursor": "search-live:2",
          "items": [
            {
              "source": "douyin",
              "id": "live:room1",
              "title": "成都夜市现场直播",
              "subtitle": "2.4万 在看",
              "author": "美食博主1号",
              "authorId": "sec_u1",
              "aspect": "9:16",
              "badge": "直播",
              "isLive": true,
              "isVertical": true
            },
            {
              "source": "douyin",
              "id": "live:room2",
              "title": "潮汕牛肉火锅现切",
              "subtitle": "8900 在看",
              "author": "汕头老店",
              "authorId": "sec_live2",
              "aspect": "9:16",
              "badge": "直播",
              "isLive": true,
              "isVertical": true
            }
          ]
        },
        {
          "source": "douyin",
          "kind": "video",
          "label": "视频",
          "nextCursor": "search:2",
          "items": [
            {
              "source": "douyin",
              "id": "vid_1",
              "title": "乐山跷脚牛肉探店",
              "author": "川味老饕",
              "authorId": "a1",
              "aspect": "9:16",
              "badge": "01:28",
              "isVertical": true
            },
            {
              "source": "douyin",
              "id": "vid_2",
              "title": "十块钱一碗的重庆小面",
              "author": "山城食记",
              "authorId": "a2",
              "aspect": "9:16",
              "badge": "00:56",
              "isVertical": true
            },
            {
              "source": "douyin",
              "id": "vid_3",
              "title": "广州早茶点单攻略",
              "author": "粤菜阿明",
              "authorId": "a3",
              "aspect": "9:16",
              "badge": "02:14",
              "isVertical": true
            },
            {
              "source": "douyin",
              "id": "vid_4",
              "title": "新疆烤包子刚出炉",
              "author": "西域食味",
              "authorId": "a4",
              "aspect": "9:16",
              "badge": "01:05",
              "isVertical": true
            }
          ]
        }
      ]
    }
    """
}
