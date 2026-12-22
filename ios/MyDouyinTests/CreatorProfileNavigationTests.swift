import XCTest
@testable import MyDouyin

/// Returning from a Douyin/TikTok creator profile to `BrowseViewController` keeps the system
/// navigation bar hidden and leaves the embedded short feed and top chrome unshifted (#1244),
/// while navigation-bar screens (Search, Bilibili creator profile, MediaDetail) keep their bar.
@MainActor
final class CreatorProfileNavigationTests: XCTestCase {

    private let phoneSize = CGSize(width: 393, height: 852)

    func testReturningFromDouyinCreatorProfileKeepsImmersiveFeedAligned() throws {
        let (shell, router, window) = makeShell(mode: .douyin)
        let nav = shell.activeNavigationController
        let browseVC = try XCTUnwrap(nav.topViewController as? BrowseViewController)
        let shortFeedVC = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        let feedCollectionView = try XCTUnwrap(firstCollectionView(in: shortFeedVC.view))
        let searchButton = try XCTUnwrap(visibleControl(labeled: "搜索", in: browseVC.view))

        let baselineSafeTop = browseVC.view.safeAreaInsets.top
        let baselineFeedFrame = shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window)
        let baselineOffset = feedCollectionView.contentOffset
        let baselineSearchTop = searchButton.convert(searchButton.bounds, to: window).minY

        XCTAssertTrue(nav.isNavigationBarHidden)

        router.openCreator(authorId: "creator-1244", name: "测试创作者", source: .douyin, from: shortFeedVC)
        settle(shell)

        let creatorVC = try XCTUnwrap(nav.topViewController as? CreatorProfileViewController)
        XCTAssertTrue(nav.isNavigationBarHidden, "Douyin creator profile uses its own floating bar")

        let backButton = try XCTUnwrap(visibleControl(labeled: "返回", in: creatorVC.view))
        backButton.sendActions(for: .touchUpInside)
        settle(shell)

        XCTAssertTrue(nav.topViewController === browseVC)
        XCTAssertTrue(nav.isNavigationBarHidden, "navigation bar must stay hidden after returning to Douyin Recommend")
        XCTAssertEqual(browseVC.view.safeAreaInsets.top, baselineSafeTop, accuracy: 0.5)
        XCTAssertEqual(shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window).minY, baselineFeedFrame.minY, accuracy: 0.5)
        XCTAssertEqual(shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window).height, baselineFeedFrame.height, accuracy: 0.5)
        XCTAssertEqual(feedCollectionView.contentOffset.y, baselineOffset.y, accuracy: 0.5)
        XCTAssertEqual(searchButton.convert(searchButton.bounds, to: window).minY, baselineSearchTop, accuracy: 0.5)
    }

    func testNonDouyinCreatorProfileShowsNavBarAndRestoresBrowseOnReturn() throws {
        let (shell, router, window) = makeShell(mode: .bili)
        let nav = shell.activeNavigationController
        let browseVC = try XCTUnwrap(nav.topViewController as? BrowseViewController)
        let searchButton = try XCTUnwrap(visibleControl(labeled: "搜索", in: browseVC.view))

        let baselineSafeTop = browseVC.view.safeAreaInsets.top
        let baselineSearchTop = searchButton.convert(searchButton.bounds, to: window).minY
        XCTAssertTrue(nav.isNavigationBarHidden)

        router.openCreator(authorId: "up-42", name: "B站UP主", source: .bili, from: browseVC)
        settle(shell)

        XCTAssertTrue(nav.topViewController is CreatorProfileViewController)
        XCTAssertFalse(nav.isNavigationBarHidden, "non-Douyin creator profile needs the system navigation bar")

        nav.popViewController(animated: true)
        settle(shell)

        XCTAssertTrue(nav.topViewController === browseVC)
        XCTAssertTrue(nav.isNavigationBarHidden)
        XCTAssertEqual(browseVC.view.safeAreaInsets.top, baselineSafeTop, accuracy: 0.5)
        XCTAssertEqual(searchButton.convert(searchButton.bounds, to: window).minY, baselineSearchTop, accuracy: 0.5)
    }

    func testDouyinCreatorProfileFromSearchKeepsCompactHiddenNavBarOnReturn() throws {
        let (shell, router, _) = makeShell(mode: .douyin)
        shell.selectTab(.search)
        settle(shell)

        let nav = shell.activeNavigationController
        let searchVC = try XCTUnwrap(nav.topViewController as? SearchViewController)
        XCTAssertTrue(nav.isNavigationBarHidden, "Search hides the redundant top system navigation bar (#1341)")

        router.openCreator(authorId: "creator-search", name: "搜索创作者", source: .douyin, from: searchVC)
        settle(shell)

        let creatorVC = try XCTUnwrap(nav.topViewController as? CreatorProfileViewController)
        XCTAssertTrue(nav.isNavigationBarHidden)

        let backButton = try XCTUnwrap(visibleControl(labeled: "返回", in: creatorVC.view))
        backButton.sendActions(for: .touchUpInside)
        settle(shell)

        XCTAssertTrue(nav.topViewController === searchVC)
        XCTAssertTrue(nav.isNavigationBarHidden, "returning to Search keeps its compact hidden navigation bar")

        // Verify a bar-showing root (Library) still restores its system navigation bar on return.
        shell.selectTab(.library)
        settle(shell)
        let libraryNav = shell.activeNavigationController
        let libraryVC = try XCTUnwrap(libraryNav.topViewController)
        XCTAssertFalse(libraryNav.isNavigationBarHidden, "Library shows the system navigation bar")

        router.openCreator(authorId: "creator-library", name: "片库创作者", source: .douyin, from: libraryVC)
        settle(shell)
        let libraryCreator = try XCTUnwrap(libraryNav.topViewController as? CreatorProfileViewController)
        XCTAssertTrue(libraryNav.isNavigationBarHidden)

        let libBack = try XCTUnwrap(visibleControl(labeled: "返回", in: libraryCreator.view))
        libBack.sendActions(for: .touchUpInside)
        settle(shell)

        XCTAssertTrue(libraryNav.topViewController === libraryVC)
        XCTAssertFalse(libraryNav.isNavigationBarHidden, "returning to Library must restore the system navigation bar")
    }

    func testDeepStackFromDouyinRecommendThroughCreatorAndDetailStaysAligned() throws {
        let (shell, router, window) = makeShell(mode: .douyin)
        let nav = shell.activeNavigationController
        let browseVC = try XCTUnwrap(nav.topViewController as? BrowseViewController)
        let shortFeedVC = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        let feedCollectionView = try XCTUnwrap(firstCollectionView(in: shortFeedVC.view))

        let baselineSafeTop = browseVC.view.safeAreaInsets.top
        let baselineFeedFrame = shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window)
        let baselineOffset = feedCollectionView.contentOffset

        router.openCreator(authorId: "creator-deep", name: "深栈创作者", source: .douyin, from: shortFeedVC)
        settle(shell)
        let creatorVC = try XCTUnwrap(nav.topViewController as? CreatorProfileViewController)
        XCTAssertTrue(nav.isNavigationBarHidden)

        let sampleCard = try XCTUnwrap(MockMediaRepository.shared.feed(mode: .douyin, channelId: "recommend", filterChip: nil).gridItems.first)
        router.openDetail(for: sampleCard, from: creatorVC)
        settle(shell)
        XCTAssertFalse(nav.isNavigationBarHidden, "MediaDetail shows the system navigation bar")

        nav.popViewController(animated: true)
        settle(shell)
        XCTAssertTrue(nav.topViewController === creatorVC)
        XCTAssertTrue(nav.isNavigationBarHidden, "returning from MediaDetail to Douyin creator hides the system bar again")

        nav.popViewController(animated: true)
        settle(shell)
        XCTAssertTrue(nav.topViewController === browseVC)
        XCTAssertTrue(nav.isNavigationBarHidden)
        XCTAssertEqual(browseVC.view.safeAreaInsets.top, baselineSafeTop, accuracy: 0.5)
        XCTAssertEqual(shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window).minY, baselineFeedFrame.minY, accuracy: 0.5)
        XCTAssertEqual(feedCollectionView.contentOffset.y, baselineOffset.y, accuracy: 0.5)
    }

    func testScrolledDouyinRecommendFeedPreservesPageAndOffsetAcrossRepeatedCreatorPops() throws {
        let (shell, router, window) = makeShell(mode: .douyin)
        let nav = shell.activeNavigationController
        let browseVC = try XCTUnwrap(nav.topViewController as? BrowseViewController)
        let shortFeedVC = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        let feedCollectionView = try XCTUnwrap(firstCollectionView(in: shortFeedVC.view))

        shortFeedVC.scrollToPage(1, animated: false)
        settle(shell)

        let baselineSafeTop = browseVC.view.safeAreaInsets.top
        let baselineFeedFrame = shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window)
        let baselineOffset = feedCollectionView.contentOffset
        XCTAssertEqual(shortFeedVC.currentPageIndex, 1)
        XCTAssertGreaterThan(baselineOffset.y, 100)

        // First visit: animated pop via floating back button.
        router.openCreator(authorId: "creator-repeat-1", name: "作者A", source: .douyin, from: shortFeedVC)
        settle(shell)
        let firstCreator = try XCTUnwrap(nav.topViewController as? CreatorProfileViewController)
        try XCTUnwrap(visibleControl(labeled: "返回", in: firstCreator.view)).sendActions(for: .touchUpInside)
        settle(shell)

        // Second visit: non-animated pop (no transitionCoordinator).
        router.openCreator(authorId: "creator-repeat-2", name: "作者B", source: .douyin, from: shortFeedVC)
        settle(shell)
        nav.popViewController(animated: false)
        settle(shell)

        XCTAssertTrue(nav.topViewController === browseVC)
        XCTAssertTrue(nav.isNavigationBarHidden)
        XCTAssertEqual(shortFeedVC.currentPageIndex, 1)
        XCTAssertEqual(browseVC.view.safeAreaInsets.top, baselineSafeTop, accuracy: 0.5)
        XCTAssertEqual(shortFeedVC.view.convert(shortFeedVC.view.bounds, to: window).minY, baselineFeedFrame.minY, accuracy: 0.5)
        XCTAssertEqual(feedCollectionView.contentOffset.y, baselineOffset.y, accuracy: 0.5)
    }

    // MARK: - Helpers

    private func makeShell(mode: ModeID) -> (MainShellController, AppRouter, UIWindow) {
        let suite = "CreatorProfileNavigationTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }

        let store = AppStore(repository: MockMediaRepository.shared)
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

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.75))
        vc.view.layoutIfNeeded()
    }

    private func firstCollectionView(in root: UIView) -> UICollectionView? {
        if let cv = root as? UICollectionView { return cv }
        for subview in root.subviews {
            if let found = firstCollectionView(in: subview) { return found }
        }
        return nil
    }

    private func visibleControl(labeled label: String, in root: UIView) -> UIControl? {
        guard !root.isHidden, root.alpha > 0.01 else { return nil }
        if let control = root as? UIControl, control.accessibilityLabel == label,
           let window = control.window,
           window.bounds.intersects(control.convert(control.bounds, to: window)) {
            return control
        }
        for subview in root.subviews {
            if let found = visibleControl(labeled: label, in: subview) { return found }
        }
        return nil
    }
}

/// Verifies Douyin immersive top channel tab leading alignment, horizontal swipe zones
/// (left/center switches channel tabs, right-side left-swipe opens creator profile), and
/// bottom first-tab re-tap source switcher (#1269).
@MainActor
final class DouyinFeedLayoutAndSwitcher1269Tests: XCTestCase {

    private let phoneSize = CGSize(width: 393, height: 852)

    func testDouyinImmersiveTopTabsAreLeadingAligned() throws {
        let (shell, _, _) = makeCompactShell(mode: .douyin)
        let browseVC = try XCTUnwrap(shell.activeNavigationController.topViewController as? BrowseViewController)
        let tabStrip = browseVC.immersiveChannelBar
        tabStrip.layoutIfNeeded()

        let firstAttrs = try XCTUnwrap(tabStrip.layoutAttributesForItem(at: IndexPath(item: 0, section: 0)))
        XCTAssertLessThanOrEqual(
            firstAttrs.frame.minX,
            8.0,
            "immersive top channel tabs should align to the leading edge instead of centering (got minX=\(firstAttrs.frame.minX))"
        )
    }

    func testDouyinHorizontalSwipeZonesSplitChannelSwitchAndCreatorProfile() throws {
        let (shell, _, _) = makeCompactShell(mode: .douyin)
        let nav = shell.activeNavigationController
        let browseVC = try XCTUnwrap(nav.topViewController as? BrowseViewController)
        let shortFeedVC = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        let width = shortFeedVC.view.bounds.width
        XCTAssertGreaterThan(width, 300)

        let channels = MockMediaRepository.shared.channels(for: .douyin)
        XCTAssertGreaterThan(channels.count, 1)

        // 1. Center/left swipe left switches to the next top channel tab (NOT creator profile).
        let centerStart = width * 0.45
        let zoneLeftCenter = shortFeedVC.performHorizontalSwipe(startX: centerStart, translationX: -90, velocityX: -650)
        settle(shell)
        XCTAssertEqual(zoneLeftCenter, .channelSwitch)
        XCTAssertTrue(nav.topViewController === browseVC, "center swipe left must stay in Browse and switch tabs")

        // 2. Center/left swipe right switches back to the previous channel tab (Recommend).
        browseVC.stepChannel(by: -1)
        settle(shell)
        let currentShortFeed = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)

        // 3. Right-side swipe left enters the author's creator profile.
        let rightStart = width * 0.85
        let zoneRight = currentShortFeed.performHorizontalSwipe(startX: rightStart, translationX: -95, velocityX: -700)
        settle(shell)
        XCTAssertEqual(zoneRight, .creatorProfile)
        XCTAssertTrue(nav.topViewController is CreatorProfileViewController, "right-side left swipe must push creator profile")
    }

    func testHorizontalSwipeZoneClassifierCoversAllRegions() {
        let width: CGFloat = 393
        XCTAssertEqual(
            ShortFeedViewController.horizontalSwipeZone(startX: 120, viewWidth: width, velocityX: -500, canSwitchChannel: true, canOpenCreator: true),
            .channelSwitch
        )
        XCTAssertEqual(
            ShortFeedViewController.horizontalSwipeZone(startX: 200, viewWidth: width, velocityX: 500, canSwitchChannel: true, canOpenCreator: true),
            .channelSwitch
        )
        XCTAssertEqual(
            ShortFeedViewController.horizontalSwipeZone(startX: 340, viewWidth: width, velocityX: -500, canSwitchChannel: true, canOpenCreator: true),
            .creatorProfile
        )
        XCTAssertEqual(
            ShortFeedViewController.horizontalSwipeZone(startX: 340, viewWidth: width, velocityX: 500, canSwitchChannel: true, canOpenCreator: true),
            .channelSwitch
        )
        XCTAssertEqual(
            ShortFeedViewController.horizontalSwipeZone(startX: 120, viewWidth: width, velocityX: -500, canSwitchChannel: false, canOpenCreator: true),
            .creatorProfile
        )
    }

    func testReselectingDiscoverTabAtRootOnPhonePresentsModeDeck() throws {
        let (shell, _, _) = makeCompactShell(mode: .douyin)
        XCTAssertNil(shell.presentedViewController)

        // Tapping the already-selected first bottom tab "发现" at root opens ModeDeckSheetController.
        shell.selectTab(.discover)
        settle(shell)

        XCTAssertTrue(
            shell.presentedViewController is ModeDeckSheetController,
            "re-tapping the first bottom tab at root Discover on iPhone should present ModeDeckSheetController"
        )
    }

    private func makeCompactShell(mode: ModeID) -> (MainShellController, AppRouter, UIWindow) {
        let suite = "DouyinFeedLayoutAndSwitcher1269Tests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }

        let store = AppStore(repository: MockMediaRepository.shared)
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

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.75))
        vc.view.layoutIfNeeded()
    }
}


/// Verifies Douyin short feed preserves the user's watched video index and scroll offset when
/// switching to Hongguo and returning on both compact (iPhone) and regular (iPad) layouts (#1290).
@MainActor
final class DouyinModeSwitchAndResume1290Tests: XCTestCase {

    private let phoneSize = CGSize(width: 393, height: 852)
    private let padSize = CGSize(width: 1024, height: 768)

    func testDouyinFeedPreservesVideoIndexAcrossHongguoModeSwitchOnPhone() throws {
        try assertDouyinIndexPreservedAcrossHongguo(horizontalSizeClass: .compact, windowSize: phoneSize)
    }

    func testDouyinFeedPreservesVideoIndexAcrossHongguoModeSwitchOnRegularLayout() throws {
        try assertDouyinIndexPreservedAcrossHongguo(horizontalSizeClass: .regular, windowSize: padSize)
    }

    private func assertDouyinIndexPreservedAcrossHongguo(
        horizontalSizeClass: UIUserInterfaceSizeClass,
        windowSize: CGSize
    ) throws {
        let suite = "DouyinModeSwitchAndResume1290Tests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }

        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        store.selectMode(.douyin)
        let router = AppRouter(store: store)
        let shell = MainShellController(store: store, router: router, defaults: defaults)
        router.shell = shell
        if #available(iOS 17.0, *) {
            shell.traitOverrides.horizontalSizeClass = horizontalSizeClass
        }

        let window = UIWindow(frame: CGRect(origin: .zero, size: windowSize))
        window.rootViewController = shell
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(shell)

        let browseVC = try XCTUnwrap(shell.activeNavigationController.topViewController as? BrowseViewController)
        let douyinFeed = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        let douyinItems = MockMediaRepository.shared.feed(mode: .douyin, channelId: "recommend", filterChip: nil).gridItems
        let targetIndex = min(4, max(1, douyinItems.count - 1))

        douyinFeed.scrollToPage(targetIndex, animated: false)
        settle(shell)
        XCTAssertEqual(douyinFeed.currentPageIndex, targetIndex)

        // 1. Switch to Hongguo (immersive 刷剧) via the same sequence ModeDeckSheetController uses.
        store.selectMode(.hongguo)
        router.switchToTab(.discover)
        settle(shell)
        XCTAssertEqual(store.activeMode, .hongguo)

        // 2. Also switch inside Hongguo to a non-immersive browse tab so the embedded feed detaches.
        if let gridChannel = MockMediaRepository.shared.channels(for: .hongguo).first(where: { !$0.kind.isImmersiveSwipe }) {
            store.selectChannel(gridChannel.id, for: .hongguo)
            browseVC.syncWithStoreIfNeeded()
            settle(shell)
        }

        // 3. Switch back to Douyin and verify we resume at targetIndex instead of resetting to 0.
        store.selectMode(.douyin)
        router.switchToTab(.discover)
        settle(shell)

        let resumedFeed = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        let feedCollectionView = try XCTUnwrap(firstCollectionView(in: resumedFeed.view))
        XCTAssertEqual(resumedFeed.currentPageIndex, targetIndex, "returning to Douyin must preserve the watched index")
        let expectedOffsetY = CGFloat(targetIndex) * feedCollectionView.bounds.height
        XCTAssertEqual(
            feedCollectionView.contentOffset.y,
            expectedOffsetY,
            accuracy: 1.0,
            "returning to Douyin must align collectionView offset to the watched video instead of index 0"
        )
    }

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.45))
        vc.view.layoutIfNeeded()
    }

    private func firstCollectionView(in root: UIView) -> UICollectionView? {
        if let cv = root as? UICollectionView { return cv }
        for subview in root.subviews {
            if let found = firstCollectionView(in: subview) { return found }
        }
        return nil
    }
}


/// Verifies double-tapping the already-selected top channel tab refreshes the Douyin feed and
/// scrolls back to top, while single-tapping an active tab does not accidentally reload and
/// tapping another tab switches channels cleanly (#1291).
@MainActor
final class DouyinTopChannelDoubleTapRefresh1291Tests: XCTestCase {

    private let phoneSize = CGSize(width: 393, height: 852)

    func testDoubleTappingActiveDouyinImmersiveTabRefreshesAndScrollsToTop() throws {
        let (shell, store, _) = makeCompactShell(mode: .douyin)
        let browseVC = try XCTUnwrap(shell.activeNavigationController.topViewController as? BrowseViewController)
        let shortFeedVC = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)

        shortFeedVC.scrollToPage(2, animated: false)
        settle(shell)
        XCTAssertEqual(shortFeedVC.currentPageIndex, 2)

        let baselineResets = browseVC.feedResetLoadCount

        // 1. Single tap on the already-selected top tab arms double-tap without reloading or resetting index.
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 0, now: 10.0), .armedDoubleTap)
        settle(shell)
        XCTAssertEqual(browseVC.feedResetLoadCount, baselineResets, "single tap on active tab must not reload")
        XCTAssertEqual(shortFeedVC.currentPageIndex, 2, "single tap on active tab must keep current video")

        // 2. A second tap after the double-tap window expires only re-arms without reloading.
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 0, now: 10.65), .armedDoubleTap)
        settle(shell)
        XCTAssertEqual(browseVC.feedResetLoadCount, baselineResets, "slow second tap must not reload")
        XCTAssertEqual(shortFeedVC.currentPageIndex, 2)

        // 3. A second tap within the double-tap interval triggers refresh and resets to top (index 0).
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 0, now: 10.90), .refreshed)
        settle(shell)
        XCTAssertEqual(browseVC.feedResetLoadCount, baselineResets + 1, "double-tap must trigger feed reload")
        let refreshedFeed = try XCTUnwrap(browseVC.children.compactMap { $0 as? ShortFeedViewController }.first)
        XCTAssertEqual(refreshedFeed.currentPageIndex, 0, "double-tap refresh must scroll back to top")

        // 4. An immediate third tap does not double-fire refresh; it re-arms cleanly.
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 0, now: 11.05), .armedDoubleTap)
        XCTAssertEqual(browseVC.feedResetLoadCount, baselineResets + 1)
        XCTAssertEqual(store.activeChannelId(for: .douyin), MockMediaRepository.shared.channels(for: .douyin).first?.id)
    }

    func testSwitchingTopChannelTabAndDoubleTappingBrowseTabRefreshes() throws {
        let (shell, store, _) = makeCompactShell(mode: .douyin)
        let browseVC = try XCTUnwrap(shell.activeNavigationController.topViewController as? BrowseViewController)
        let channels = MockMediaRepository.shared.channels(for: .douyin)
        XCTAssertGreaterThan(channels.count, 1)

        // 1. Single-tapping a different tab switches to it without arming double-tap refresh.
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 1, now: 20.0), .switched)
        settle(shell)
        XCTAssertEqual(store.activeChannelId(for: .douyin), channels[1].id)

        let baselineResets = browseVC.feedResetLoadCount

        // 2. Immediately tapping the newly selected tab once only arms double-tap (no accidental reload).
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 1, now: 20.20), .armedDoubleTap)
        XCTAssertEqual(browseVC.feedResetLoadCount, baselineResets)

        // 3. Second tap within the double-tap window refreshes the active browse tab.
        XCTAssertEqual(browseVC.handleChannelTabTap(at: 1, now: 20.42), .refreshed)
        settle(shell)
        XCTAssertEqual(browseVC.feedResetLoadCount, baselineResets + 1)
    }

    private func makeCompactShell(mode: ModeID) -> (MainShellController, AppStore, UIWindow) {
        let suite = "DouyinTopChannelDoubleTapRefresh1291Tests.\(UUID().uuidString)"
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
        return (shell, store, window)
    }

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.75))
        vc.view.layoutIfNeeded()
    }
}
