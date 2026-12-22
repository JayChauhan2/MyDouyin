import AVFoundation
import UIKit

@MainActor
final class ShortFeedViewController: UIViewController {

    // MARK: - Internal Page Model

    private enum PageItem {
        case shortVideo(MediaCard)
        case dramaRecommend(MediaCard)
        case dramaBingeEpisode(card: MediaCard, detail: MediaDetailData, episode: EpisodeItem, totalEpisodes: Int, routeQuality: String)

        var card: MediaCard {
            switch self {
            case .shortVideo(let card), .dramaRecommend(let card):
                return card
            case .dramaBingeEpisode(let card, _, _, _, _):
                return card
            }
        }

        var durationSec: Int {
            switch self {
            case .shortVideo(let card), .dramaRecommend(let card):
                return max(card.durationSec, 60)
            case .dramaBingeEpisode(_, _, let episode, _, _):
                return max(episode.durationSec, 60)
            }
        }

        var initialElapsedSec: Int {
            switch self {
            case .shortVideo(let card):
                return min(max(0, card.progressSec), durationSec)
            case .dramaRecommend:
                return 0
            case .dramaBingeEpisode(let card, let detail, let episode, _, _):
                if episode.index == detail.resumeEpisodeIndex {
                    return min(max(0, detail.resumePositionSec), durationSec)
                }
                return episode.index == max(0, card.episode - 1) ? min(max(0, card.progressSec), durationSec) : 0
            }
        }
    }

    // MARK: - Public Properties

    /// Extra bottom clearance (e.g. above iPhone Tab Bar / Mini Audio Bar when embedded).
    var bottomOverlayInset: CGFloat = 0 {
        didSet {
            guard abs(oldValue - bottomOverlayInset) > 0.5 else { return }
            applyLayoutInsetsToVisibleCells()
        }
    }

    private(set) var isCleanScreen: Bool = false
    /// Toggled by single-tapping the video surface in Hongguo drama mode (#1304): hides/shows chrome without pausing playback.
    private(set) var isDramaControlsHidden: Bool = false
    var currentPageIndex: Int { currentIndex }
    var isCurrentPagePaused: Bool { pausedByIndex[currentIndex] ?? false }
    var isCurrentPageDrama: Bool {
        guard pages.indices.contains(currentIndex) else { return false }
        switch pages[currentIndex] {
        case .dramaRecommend, .dramaBingeEpisode:
            return true
        case .shortVideo(let card):
            return card.source == .hongguo
        }
    }

    /// Called when the user is within five pages of the end of a short-video or drama feed;
    /// the owner fetches the next page and hands it to `appendItems`.
    var onNeedMoreItems: (() -> Void)?

    /// Called after a card leaves the feed (不感兴趣), so the owner's copy of the feed drops it too.
    var onDropItem: ((MediaCard) -> Void)?

    /// Called whenever the active page index changes (swipe, episode jump, or drop).
    var onPageChanged: ((Int) -> Void)?

    /// Called when the user pulls down past threshold at index 0 in embedded mode.
    var onRefreshRequested: (() -> Void)?

    enum HorizontalSwipeZone: Equatable {
        /// Left and center region: horizontal swipe switches top channel tabs (#1269).
        case channelSwitch
        /// Right region: left swipe opens the current video's creator profile (#1269).
        case creatorProfile
    }

    /// Leading boundary (fraction of view width) for the right-side creator-profile swipe zone.
    static let creatorSwipeZoneLeadingRatio: CGFloat = 0.72

    /// Classifies a horizontal swipe by touch start X and direction.
    static func horizontalSwipeZone(
        startX: CGFloat,
        viewWidth: CGFloat,
        velocityX: CGFloat,
        canSwitchChannel: Bool,
        canOpenCreator: Bool
    ) -> HorizontalSwipeZone? {
        let width = max(viewWidth, 1)
        let isLeftSwipe = velocityX < 0
        let inRightCreatorZone = startX >= width * creatorSwipeZoneLeadingRatio
        if canSwitchChannel {
            if isLeftSwipe && inRightCreatorZone && canOpenCreator {
                return .creatorProfile
            }
            return .channelSwitch
        }
        if isLeftSwipe && canOpenCreator {
            return .creatorProfile
        }
        return nil
    }

    /// Called whenever clean screen toggles so the parent shell can hide/restore chrome.
    var onCleanScreenChanged: ((Bool) -> Void)?

    /// Called when a horizontal swipe in the left/center region switches top channel tabs (+1 next, -1 prev).
    var onChannelSwipe: ((Int) -> Void)?

    // MARK: - Dependencies & State

    private struct OverlayInsets: Equatable {
        let top: CGFloat
        let bottom: CGFloat
        let leading: CGFloat
        let trailing: CGFloat
    }

    private let embedded: Bool
    private let store: AppStore
    private let router: AppRouting

    private var kind: SwipeFeedKind
    private var pages: [PageItem] = []
    private var poolEntries: [FeedPoolEntry] = []
    private var currentIndex: Int = 0
    private var needsScrollToCurrentPage = true
    private var lastAppliedOverlayInsets: OverlayInsets?

    private var collectionView: UICollectionView!
    private let selectionFeedback = UISelectionFeedbackGenerator()
    private var dragStartPage: Int = 0
    private var isScrubbingActive = false

    // Pull-to-refresh at index 0 (embedded mode)
    private let pullRefreshThreshold: CGFloat = 68
    private var isPullRefreshing = false
    private var pullRefreshThresholdCrossed = false
    private var pullRefreshTimeoutTask: Task<Void, Never>?
    private let pullRefreshPill = UIView()
    private let pullRefreshSpinner = UIActivityIndicatorView(style: .medium)
    private let pullRefreshIcon = UIImageView()
    private let pullRefreshLabel = UILabel()

    // Floating 2.0x speed boost indicator pill
    private let speedBoostPill = UIView()
    private let speedBoostLabel = UILabel()
    private var isSpeedBoostActive = false

    // Floating clean-screen exit capsule (works in both embedded and modal modes)
    private let exitCleanScreenButton = UIButton(type: .system)
    private var exitCleanScreenBottomConstraint: NSLayoutConstraint!

    // Gestures
    private var pinchGesture: UIPinchGestureRecognizer!
    private var pinchDidTrigger = false
    private var creatorSwipePanGesture: UIPanGestureRecognizer!
    private var activeHorizontalSwipeZone: HorizontalSwipeZone?
    private var modalDismissPanGesture: UIPanGestureRecognizer?

    // Top floating HUD (modal only; hidden when embedded == true)
    private let topScrimView = ShortFeedTopScrimView()
    private let topBar = ShortFeedPassThroughView()
    private let backButton = ShortFeedGlassCircleButton(systemName: "chevron.backward")
    private let centerModePill = ShortFeedGlassCapsuleControl(interactive: false)
    private let centerModeIconView = UIImageView()
    private let centerModeTitleLabel = UILabel()
    private let centerBingePill = ShortFeedGlassCapsuleControl(interactive: true)
    private let centerDramaTitleLabel = UILabel()
    private let centerBingeDivider = UIView()
    private let centerEpisodeLabel = UILabel()
    private let centerEpisodeChevron = UIImageView()
    private let cleanScreenButton = ShortFeedGlassCircleButton(systemName: "eye")

    // Per-item ephemeral interaction state
    private var likedStateById: [String: Bool] = [:]
    private var likeDeltaById: [String: Int] = [:]
    private var followedAuthors: Set<String> = []
    private var pausedByIndex: [Int: Bool] = [:]
    private var elapsedByIndex: [Int: Int] = [:]

    // Playback: 3-slot warm ring pool keeping [index - 1, index, index + 1] resident.
    private lazy var pool: FeedPlayerPool = {
        let pool = FeedPlayerPool(store: store)
        pool.onActiveStateChange = { [weak self] index, state in
            self?.playbackStateChanged(index: index, state: state)
        }
        pool.onWarmStateChange = { [weak self] index, state in
            self?.warmPlaybackStateChanged(index: index, state: state)
        }
        pool.onWarmSlotAssigned = { [weak self] index, engine in
            self?.mountEngineIfCellExists(index: index, engine: engine)
        }
        pool.onActiveEnded = { [weak self] index in
            self?.playbackEnded(at: index)
        }
        return pool
    }()
    private var playingIndex: Int?
    private var isVisible = false
    /// The core's like / collect / follow state per card, from its play session or an interaction.
    private var actionsById: [String: PlayActionState] = [:]
    private var subtitleTrack: SubtitleTrack?
    private var subtitleTask: Task<Void, Never>?
    private var loadedSubtitleSession = ""
    private lazy var danmakuEngine = DanmakuEngine(store: store)
    private var loadedDanmakuSession = ""
    private var liveChatMessagesById: [String: [CoreDanmakuItem]] = [:]
    /// A binge opened without its episodes shows the card and waits for them before playing, so it
    /// never plays a stand-in episode id.
    private var isAwaitingBingeDetail = false
    private var bingeDetailTask: Task<Void, Never>?
    private var requestedMoreAtCount = -1
    /// 听抖音: the cover instead of the picture, the sound on through the lock screen, the next video
    /// after each. For the feed's life, as on the desktop.
    private var isListening = false
    private var listenSession: FeedListenSession?
    private var nowPlayingKey = ""

    // MARK: - Init

    init(
        items: [MediaCard],
        startIndex: Int = 0,
        kind: SwipeFeedKind = .shortVideo,
        embedded: Bool = false,
        store: AppStore,
        router: AppRouting
    ) {
        self.kind = kind
        self.embedded = embedded
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
        configureData(items: items, kind: kind, startIndex: startIndex)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

    // MARK: - Public API

    func reload(items: [MediaCard], kind: SwipeFeedKind, startIndex: Int = 0) {
        self.kind = kind
        pausedByIndex.removeAll()
        elapsedByIndex.removeAll()
        requestedMoreAtCount = -1
        endSpeedBoost()
        endPullToRefresh()
        configureData(items: items, kind: kind, startIndex: startIndex)
        if isViewLoaded {
            pool.closeAll()
            playingIndex = nil
            loadBingeDetailIfNeeded()
        }

        guard isViewLoaded else { return }
        collectionView.reloadData()
        needsScrollToCurrentPage = true

        if view.window != nil {
            alignCollectionViewToCurrentPage()
        }
        updateTopHUDForCurrentPage()
        applyLayoutInsetsToVisibleCells(force: true)

        if view.window != nil, pages.indices.contains(currentIndex) {
            store.recordHistory(pages[currentIndex].card)
        }
        onPageChanged?(currentIndex)
        startPlaybackIfVisible()
    }

    /// Re-synchronizes `collectionView`'s contentOffset with `currentIndex` after re-attaching or reloading.
    func ensureCurrentPageAligned() {
        needsScrollToCurrentPage = true
        guard isViewLoaded else { return }
        if view.window != nil {
            alignCollectionViewToCurrentPage()
        } else {
            view.setNeedsLayout()
        }
    }

    private func alignCollectionViewToCurrentPage() {
        guard let layout = collectionView.collectionViewLayout as? UICollectionViewFlowLayout else { return }
        let targetSize = collectionView.bounds.size
        guard targetSize.width > 0 && targetSize.height > 0 else { return }
        if layout.itemSize != targetSize {
            layout.itemSize = targetSize
            layout.invalidateLayout()
            updatePoolViewportOrientation()
        }
        collectionView.layoutIfNeeded()
        let targetOffset = CGPoint(x: 0, y: CGFloat(currentIndex) * targetSize.height)
        if abs(collectionView.contentOffset.y - targetOffset.y) > 0.5 || abs(collectionView.contentOffset.x - targetOffset.x) > 0.5 {
            collectionView.setContentOffset(targetOffset, animated: false)
            collectionView.layoutIfNeeded()
        }
        if view.window != nil {
            needsScrollToCurrentPage = false
        }
    }

    /// Adds the next page of a short-video or drama feed below the current pages.
    func appendItems(_ newItems: [MediaCard]) {
        let known = Set(pages.map { $0.card.source.rawValue + "/" + $0.card.id })
        let fresh = newItems.filter { !known.contains($0.source.rawValue + "/" + $0.id) }
        let added: [PageItem]
        switch kind {
        case .shortVideo: added = fresh.map { .shortVideo($0) }
        case .dramaRecommend: added = fresh.map { .dramaRecommend($0) }
        case .dramaBinge: return
        }
        guard !added.isEmpty else { return }
        let start = pages.count
        pages.append(contentsOf: added)
        poolEntries.append(contentsOf: added.map(makePoolEntry))
        for (offset, page) in added.enumerated() {
            elapsedByIndex[start + offset] = page.initialElapsedSec
        }
        guard isViewLoaded else { return }
        collectionView.insertItems(at: (start..<pages.count).map { IndexPath(item: $0, section: 0) })
        if isVisible, playingIndex == currentIndex {
            pool.warmNextIfNeeded(activeIndex: currentIndex, pages: poolEntries)
        }
    }

    func toggleCleanScreen() {
        setCleanScreen(!isCleanScreen, showToast: true)
    }

    func setCleanScreen(_ clean: Bool, showToast: Bool) {
        guard isCleanScreen != clean else { return }
        isCleanScreen = clean
        if clean {
            isDramaControlsHidden = false
        }
        updateCleanScreenChrome(animated: true)
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            cell.setCleanScreen(isCleanScreen, animated: true)
        }
        onCleanScreenChanged?(isCleanScreen)
        if showToast {
            ToastPresenter.show(isCleanScreen ? "已开启清屏模式" : "已恢复界面覆盖层", in: self)
        }
    }

    func toggleDramaControlsVisibility(animated: Bool = true) {
        if isCleanScreen {
            setCleanScreen(false, showToast: false)
            return
        }
        isDramaControlsHidden.toggle()
        updateDramaControlsChrome(animated: animated)
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            cell.setDramaControlsHidden(isDramaControlsHidden, animated: animated)
        }
    }

    /// Invokes the active page's single-tap surface action directly (for unit tests without waiting on debounce timers).
    func handleStageSingleTapForTesting() {
        guard pages.indices.contains(currentIndex) else { return }
        if isCurrentPageDrama {
            toggleDramaControlsVisibility(animated: false)
            return
        }
        if case .shortVideo(let card) = pages[currentIndex], card.isLive {
            return
        }
        let nextPaused = !(pausedByIndex[currentIndex] ?? false)
        pausedByIndex[currentIndex] = nextPaused
        activeCell?.setPaused(nextPaused)
        if currentIndex == playingIndex {
            nextPaused ? pool.activeEngine?.pause() : pool.activeEngine?.play()
        }
    }

    /// Invokes the active page's Share trigger directly (for unit tests verifying mode-specific share presentation).
    func triggerShareForCurrentPageForTesting() {
        guard pages.indices.contains(currentIndex) else { return }
        presentShareActions(pages[currentIndex], from: view)
    }

    /// Shows the top refreshing capsule (e.g. when tapping the already-selected Discover tab at page 0).
    func beginPullToRefreshVisual() {
        guard embedded, isViewLoaded, !isPullRefreshing else { return }
        isPullRefreshing = true
        pullRefreshThresholdCrossed = false
        pullRefreshIcon.isHidden = true
        pullRefreshSpinner.isHidden = false
        pullRefreshSpinner.startAnimating()
        pullRefreshLabel.text = "正在刷新…"
        pullRefreshPill.isHidden = false
        UIView.animate(withDuration: 0.2) {
            self.pullRefreshPill.alpha = 1
            self.pullRefreshPill.transform = .identity
        }
        schedulePullRefreshSafetyTimeout()
    }

    /// Dismisses the top pull-to-refresh capsule once refreshed items arrive or an error occurs.
    func endPullToRefresh() {
        pullRefreshTimeoutTask?.cancel()
        pullRefreshTimeoutTask = nil
        guard isPullRefreshing || !pullRefreshPill.isHidden else { return }
        isPullRefreshing = false
        pullRefreshThresholdCrossed = false
        pullRefreshSpinner.stopAnimating()
        UIView.animate(withDuration: 0.2, animations: {
            self.pullRefreshPill.alpha = 0
            self.pullRefreshPill.transform = CGAffineTransform(translationX: 0, y: -8).scaledBy(x: 0.92, y: 0.92)
        }, completion: { _ in
            if !self.isPullRefreshing {
                self.pullRefreshPill.isHidden = true
            }
        })
    }

    private func schedulePullRefreshSafetyTimeout() {
        pullRefreshTimeoutTask?.cancel()
        pullRefreshTimeoutTask = Task { [weak self] in
            try? await Task.sleepCompat(seconds: 8)
            guard !Task.isCancelled, let self, self.isPullRefreshing else { return }
            self.endPullToRefresh()
        }
    }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = .dark
        view.backgroundColor = .black

        setupCollectionView()
        setupTopHUD()
        setupFloatingOverlays()
        setupFeedGestures()
        updateTopHUDForCurrentPage()
        updateCleanScreenChrome(animated: false)

        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleLibraryDidChange),
            name: .myDouyinLibraryDidChange,
            object: store
        )
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleAudioDidChange),
            name: .myDouyinAudioDidChange,
            object: store
        )
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleSettingsDidChange),
            name: .myDouyinSettingsDidChange,
            object: store
        )
        updatePoolViewportOrientation()
        pool.applySettings()
        loadBingeDetailIfNeeded()
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        isVisible = true
        applyLayoutInsetsToVisibleCells()
        if pages.indices.contains(currentIndex) {
            store.recordHistory(pages[currentIndex].card)
        }
        if playingIndex == currentIndex {
            if pausedByIndex[currentIndex] != true { pool.resumeActive() }
        } else {
            startPlaybackIfVisible()
        }
        syncListenSession()
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        isVisible = false
        endSpeedBoost()
        pool.pauseAll()
        syncListenSession()
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        // Leaving for good (dismissed, or an embedded feed removed from its page): release the core sessions.
        if isBeingDismissed || isMovingFromParent || parent == nil && presentingViewController == nil {
            closePlayback()
            isListening = false
            pool.setContinuesInBackground(false)
        }
    }

    override func viewSafeAreaInsetsDidChange() {
        super.viewSafeAreaInsetsDidChange()
        applyLayoutInsetsToVisibleCells()
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        guard let layout = collectionView.collectionViewLayout as? UICollectionViewFlowLayout else { return }
        let targetSize = collectionView.bounds.size
        if targetSize.width > 0 && targetSize.height > 0 {
            let sizeChanged = layout.itemSize != targetSize
            if sizeChanged || needsScrollToCurrentPage {
                alignCollectionViewToCurrentPage()
            }
        }
        applyLayoutInsetsToVisibleCells()
    }

    override func viewWillTransition(to size: CGSize, with coordinator: UIViewControllerTransitionCoordinator) {
        super.viewWillTransition(to: size, with: coordinator)
        let savedIndex = currentIndex
        coordinator.animate { _ in
            self.view.layoutIfNeeded()
            let targetSize = self.collectionView.bounds.size
            guard targetSize.width > 0 && targetSize.height > 0 else { return }
            if let layout = self.collectionView.collectionViewLayout as? UICollectionViewFlowLayout {
                layout.itemSize = targetSize
                layout.invalidateLayout()
            }
            self.updatePoolViewportOrientation()
            self.collectionView.setContentOffset(CGPoint(x: 0, y: CGFloat(savedIndex) * targetSize.height), animated: false)
            self.applyLayoutInsetsToVisibleCells(force: true)
        }
    }

    // MARK: - Data Preparation

    private func configureData(items: [MediaCard], kind: SwipeFeedKind, startIndex: Int) {
        switch kind {
        case .shortVideo:
            let sourceItems = items.isEmpty
                ? store.repository.feed(mode: .douyin, channelId: "recommend", filterChip: nil).gridItems
                : items
            pages = sourceItems.map { .shortVideo($0) }
            currentIndex = min(max(0, startIndex), max(0, pages.count - 1))

        case .dramaRecommend:
            let sourceItems = items.isEmpty
                ? store.repository.feed(mode: .hongguo, channelId: "recommend", filterChip: nil).gridItems
                : items
            pages = sourceItems.map { .dramaRecommend($0) }
            currentIndex = min(max(0, startIndex), max(0, pages.count - 1))

        case .dramaBinge(let card, let detail, let startEpisode):
            let shown = detail ?? Self.pendingBingeDetail(for: card)
            let primaryRoute = shown.routes.first(where: { $0.id == shown.resumeRouteId }) ?? shown.routes.first
            let rawEpisodes = primaryRoute?.episodes ?? []
            let episodes: [EpisodeItem]
            if !rawEpisodes.isEmpty {
                episodes = rawEpisodes
            } else if detail == nil {
                // The card's own page, titled with the episode it opens on, until the episodes come.
                let start = startEpisode ?? shown.resumeEpisodeIndex
                episodes = [EpisodeItem(index: start, id: "", title: "第\(start + 1)集", durationSec: max(card.durationSec, 120), isCurrent: true, badge: "")]
            } else {
                episodes = [EpisodeItem(index: 0, id: "ep-0", title: "第1集", durationSec: max(card.durationSec, 120), isCurrent: true, badge: "")]
            }
            let total = max(card.totalEpisodes, episodes.count)
            let quality = primaryRoute?.qualityHint ?? "1080P"
            pages = episodes.map {
                .dramaBingeEpisode(card: card, detail: shown, episode: $0, totalEpisodes: total, routeQuality: quality)
            }
            let start = detail == nil ? 0 : startEpisode ?? shown.resumeEpisodeIndex
            currentIndex = min(max(0, start), max(0, pages.count - 1))
        }

        for (idx, page) in pages.enumerated() {
            elapsedByIndex[idx] = page.initialElapsedSec
        }
        poolEntries = pages.map(makePoolEntry)
    }

    private func makePoolEntry(for page: PageItem) -> FeedPoolEntry {
        let card = page.card
        let episodeId: String
        if case .dramaBingeEpisode(_, _, let episode, _, _) = page {
            episodeId = episode.id
        } else {
            episodeId = ""
        }
        let resume = page.initialElapsedSec > 0 ? page.initialElapsedSec : nil
        let isVertical = card.isVertical || card.source == .hongguo || card.aspect == .vertical
        return FeedPoolEntry(
            key: FeedPageKey(source: card.source, id: card.id, episodeId: episodeId),
            request: playbackRequest(for: page),
            startAt: resume,
            isLive: card.isLive,
            isVertical: isVertical,
            coverURL: card.coverURL,
            avatarURL: card.authorAvatarURL
        )
    }

    private var effectiveSafeBottom: CGFloat {
        if #unavailable(iOS 18.0), embedded, bottomOverlayInset == 0,
           traitCollection.horizontalSizeClass == .compact,
           let windowBottom = view.window?.safeAreaInsets.bottom {
            return windowBottom
        }
        return view.safeAreaInsets.bottom
    }

    private var resolvedBottomInset: CGFloat {
        let safeBottom = effectiveSafeBottom
        let audioFloor: CGFloat = (embedded && traitCollection.horizontalSizeClass == .regular && store.activeAudio != nil) ? (safeBottom + 68) : safeBottom
        return max(audioFloor, bottomOverlayInset)
    }

    private func isPointInBottomScrubberZone(_ point: CGPoint) -> Bool {
        let bottomFloor = max(resolvedBottomInset + 4, 12)
        return point.y >= view.bounds.height - bottomFloor - 40
    }

    private func applyLayoutInsetsToVisibleCells(force: Bool = false) {
        guard isViewLoaded else { return }
        let next = OverlayInsets(
            top: view.safeAreaInsets.top,
            bottom: resolvedBottomInset,
            leading: view.safeAreaInsets.left,
            trailing: view.safeAreaInsets.right
        )
        guard force || next != lastAppliedOverlayInsets else { return }
        lastAppliedOverlayInsets = next
        exitCleanScreenBottomConstraint?.constant = -(next.bottom + 18)
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            cell.updateOverlayInsets(
                top: next.top,
                bottom: next.bottom,
                leading: next.leading,
                trailing: next.trailing,
                embedded: embedded
            )
        }
    }

    // MARK: - Setup UI

    private func setupCollectionView() {
        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .vertical
        layout.minimumLineSpacing = 0
        layout.minimumInteritemSpacing = 0

        collectionView = ShortFeedCollectionView(frame: .zero, collectionViewLayout: layout)
        collectionView.backgroundColor = .black
        collectionView.isPagingEnabled = false
        collectionView.decelerationRate = .fast
        collectionView.delaysContentTouches = false
        collectionView.canCancelContentTouches = true
        collectionView.contentInsetAdjustmentBehavior = .never
        collectionView.showsVerticalScrollIndicator = false
        collectionView.showsHorizontalScrollIndicator = false
        collectionView.translatesAutoresizingMaskIntoConstraints = false
        collectionView.dataSource = self
        collectionView.delegate = self
        collectionView.register(ShortFeedCell.self, forCellWithReuseIdentifier: ShortFeedCell.reuseId)

        view.addSubview(collectionView)
        NSLayoutConstraint.activate([
            collectionView.topAnchor.constraint(equalTo: view.topAnchor),
            collectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            collectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            collectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private func setupTopHUD() {
        topScrimView.isUserInteractionEnabled = false
        topScrimView.isHidden = embedded
        topScrimView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(topScrimView)

        topBar.translatesAutoresizingMaskIntoConstraints = false
        topBar.isHidden = embedded
        view.addSubview(topBar)

        backButton.accessibilityLabel = "返回"
        backButton.addTarget(self, action: #selector(didTapBack), for: .touchUpInside)

        cleanScreenButton.accessibilityLabel = "切换清屏模式"
        cleanScreenButton.addTarget(self, action: #selector(didTapCleanScreen), for: .touchUpInside)

        // Mode pill (shortVideo / dramaRecommend modal presentation)
        centerModePill.translatesAutoresizingMaskIntoConstraints = false
        centerModePill.isUserInteractionEnabled = false

        centerModeIconView.contentMode = .scaleAspectFit
        centerModeIconView.applyContinuousCorners(4.5)
        centerModeIconView.clipsToBounds = true
        centerModeIconView.translatesAutoresizingMaskIntoConstraints = false

        centerModeTitleLabel.font = .systemFont(ofSize: 13, weight: .semibold)
        centerModeTitleLabel.textColor = .white
        centerModeTitleLabel.translatesAutoresizingMaskIntoConstraints = false

        centerModePill.contentContainer.addSubview(centerModeIconView)
        centerModePill.contentContainer.addSubview(centerModeTitleLabel)

        // Unified frosted glass binge capsule: title | 第 X / Y 集 ⌄ (tappable to pick episode)
        centerBingePill.translatesAutoresizingMaskIntoConstraints = false
        centerBingePill.accessibilityLabel = "选集"
        centerBingePill.addTarget(self, action: #selector(didTapTopBingePill), for: .touchUpInside)

        centerDramaTitleLabel.font = .systemFont(ofSize: 13.5, weight: .semibold)
        centerDramaTitleLabel.textColor = .white
        centerDramaTitleLabel.lineBreakMode = .byTruncatingTail
        centerDramaTitleLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        centerDramaTitleLabel.translatesAutoresizingMaskIntoConstraints = false

        centerBingeDivider.backgroundColor = UIColor(white: 1.0, alpha: 0.32)
        centerBingeDivider.isUserInteractionEnabled = false
        centerBingeDivider.translatesAutoresizingMaskIntoConstraints = false

        centerEpisodeLabel.font = Theme.Font.tabularMeta(size: 12.5, weight: .medium)
        centerEpisodeLabel.textColor = UIColor(white: 1.0, alpha: 0.86)
        centerEpisodeLabel.setContentCompressionResistancePriority(.required, for: .horizontal)
        centerEpisodeLabel.setContentHuggingPriority(.required, for: .horizontal)
        centerEpisodeLabel.translatesAutoresizingMaskIntoConstraints = false

        centerEpisodeChevron.image = UIImage(
            systemName: "chevron.down",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 9.5, weight: .semibold)
        )
        centerEpisodeChevron.tintColor = UIColor(white: 1.0, alpha: 0.62)
        centerEpisodeChevron.contentMode = .scaleAspectFit
        centerEpisodeChevron.setContentCompressionResistancePriority(.required, for: .horizontal)
        centerEpisodeChevron.setContentHuggingPriority(.required, for: .horizontal)
        centerEpisodeChevron.translatesAutoresizingMaskIntoConstraints = false

        let bingeContent = centerBingePill.contentContainer
        bingeContent.addSubview(centerDramaTitleLabel)
        bingeContent.addSubview(centerBingeDivider)
        bingeContent.addSubview(centerEpisodeLabel)
        bingeContent.addSubview(centerEpisodeChevron)

        topBar.addSubview(backButton)
        topBar.addSubview(centerModePill)
        topBar.addSubview(centerBingePill)
        topBar.addSubview(cleanScreenButton)

        let hairline = 1.0 / max(traitCollection.displayScale, 1)
        NSLayoutConstraint.activate([
            topScrimView.topAnchor.constraint(equalTo: view.topAnchor),
            topScrimView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            topScrimView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            topScrimView.bottomAnchor.constraint(equalTo: topBar.bottomAnchor, constant: 38),

            topBar.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 6),
            topBar.leadingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.leadingAnchor, constant: Theme.Space.lg),
            topBar.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor, constant: -Theme.Space.lg),
            topBar.heightAnchor.constraint(equalToConstant: 44),

            backButton.leadingAnchor.constraint(equalTo: topBar.leadingAnchor),
            backButton.centerYAnchor.constraint(equalTo: topBar.centerYAnchor),
            backButton.widthAnchor.constraint(equalToConstant: 38),
            backButton.heightAnchor.constraint(equalToConstant: 38),

            cleanScreenButton.trailingAnchor.constraint(equalTo: topBar.trailingAnchor),
            cleanScreenButton.centerYAnchor.constraint(equalTo: topBar.centerYAnchor),
            cleanScreenButton.widthAnchor.constraint(equalToConstant: 38),
            cleanScreenButton.heightAnchor.constraint(equalToConstant: 38),

            centerModePill.centerXAnchor.constraint(equalTo: topBar.centerXAnchor),
            centerModePill.centerYAnchor.constraint(equalTo: topBar.centerYAnchor),
            centerModePill.heightAnchor.constraint(equalToConstant: 36),
            centerModePill.leadingAnchor.constraint(greaterThanOrEqualTo: backButton.trailingAnchor, constant: 10),
            centerModePill.trailingAnchor.constraint(lessThanOrEqualTo: cleanScreenButton.leadingAnchor, constant: -10),

            centerModeIconView.leadingAnchor.constraint(equalTo: centerModePill.contentContainer.leadingAnchor, constant: 8),
            centerModeIconView.centerYAnchor.constraint(equalTo: centerModePill.contentContainer.centerYAnchor),
            centerModeIconView.widthAnchor.constraint(equalToConstant: 18),
            centerModeIconView.heightAnchor.constraint(equalToConstant: 18),

            centerModeTitleLabel.leadingAnchor.constraint(equalTo: centerModeIconView.trailingAnchor, constant: 7),
            centerModeTitleLabel.trailingAnchor.constraint(equalTo: centerModePill.contentContainer.trailingAnchor, constant: -13),
            centerModeTitleLabel.centerYAnchor.constraint(equalTo: centerModePill.contentContainer.centerYAnchor),

            centerBingePill.centerXAnchor.constraint(equalTo: topBar.centerXAnchor),
            centerBingePill.centerYAnchor.constraint(equalTo: topBar.centerYAnchor),
            centerBingePill.heightAnchor.constraint(equalToConstant: 36),
            centerBingePill.leadingAnchor.constraint(greaterThanOrEqualTo: backButton.trailingAnchor, constant: 10),
            centerBingePill.trailingAnchor.constraint(lessThanOrEqualTo: cleanScreenButton.leadingAnchor, constant: -10),

            centerDramaTitleLabel.leadingAnchor.constraint(equalTo: bingeContent.leadingAnchor, constant: 14),
            centerDramaTitleLabel.centerYAnchor.constraint(equalTo: bingeContent.centerYAnchor),

            centerBingeDivider.leadingAnchor.constraint(equalTo: centerDramaTitleLabel.trailingAnchor, constant: 8),
            centerBingeDivider.centerYAnchor.constraint(equalTo: bingeContent.centerYAnchor),
            centerBingeDivider.widthAnchor.constraint(equalToConstant: hairline),
            centerBingeDivider.heightAnchor.constraint(equalToConstant: 12),

            centerEpisodeLabel.leadingAnchor.constraint(equalTo: centerBingeDivider.trailingAnchor, constant: 8),
            centerEpisodeLabel.centerYAnchor.constraint(equalTo: bingeContent.centerYAnchor),

            centerEpisodeChevron.leadingAnchor.constraint(equalTo: centerEpisodeLabel.trailingAnchor, constant: 4),
            centerEpisodeChevron.trailingAnchor.constraint(equalTo: bingeContent.trailingAnchor, constant: -12),
            centerEpisodeChevron.centerYAnchor.constraint(equalTo: bingeContent.centerYAnchor),
        ])
    }

    private func updateTopHUDForCurrentPage() {
        guard !embedded, pages.indices.contains(currentIndex) else { return }
        let isVerticalLive: Bool
        if case .shortVideo(let card) = pages[currentIndex], card.isLive, (card.source == .douyin || card.source == .tiktok) {
            isVerticalLive = true
        } else {
            isVerticalLive = false
        }
        topBar.isHidden = isVerticalLive
        topScrimView.isHidden = isVerticalLive
        guard !isVerticalLive else { return }

        switch pages[currentIndex] {
        case .shortVideo(let card):
            centerModePill.isHidden = false
            centerBingePill.isHidden = true
            ModeIcon.apply(card.source, to: centerModeIconView)
            let suffix = card.source == .tiktok ? "For You" : "推荐"
            centerModeTitleLabel.text = "\(card.source.label) · \(suffix)"

        case .dramaRecommend(let card):
            centerModePill.isHidden = false
            centerBingePill.isHidden = true
            ModeIcon.apply(card.source, to: centerModeIconView)
            centerModeTitleLabel.text = "\(card.source.label) · 刷剧"

        case .dramaBingeEpisode(let card, _, let episode, let totalEpisodes, _):
            centerModePill.isHidden = true
            centerBingePill.isHidden = false
            centerDramaTitleLabel.text = card.title
            centerEpisodeLabel.text = "第 \(episode.index + 1) / \(totalEpisodes) 集"
        }
    }

    private func setupFloatingOverlays() {
        let hairline = 1.0 / max(traitCollection.displayScale, 2.0)

        // 1. Embedded pull-to-refresh capsule pill
        pullRefreshPill.backgroundColor = UIColor(white: 0.08, alpha: 0.74)
        pullRefreshPill.applyContinuousCorners(17)
        pullRefreshPill.layer.borderWidth = hairline
        pullRefreshPill.layer.borderColor = UIColor(white: 1.0, alpha: 0.16).cgColor
        pullRefreshPill.alpha = 0
        pullRefreshPill.isHidden = true
        pullRefreshPill.isUserInteractionEnabled = false
        pullRefreshPill.translatesAutoresizingMaskIntoConstraints = false

        pullRefreshSpinner.color = .white
        pullRefreshSpinner.transform = CGAffineTransform(scaleX: 0.78, y: 0.78)
        pullRefreshSpinner.isHidden = true

        pullRefreshIcon.image = UIImage(
            systemName: "arrow.down",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 12, weight: .semibold)
        )
        pullRefreshIcon.tintColor = .white
        pullRefreshIcon.contentMode = .scaleAspectFit

        pullRefreshLabel.font = .systemFont(ofSize: 12.5, weight: .semibold)
        pullRefreshLabel.textColor = .white
        pullRefreshLabel.text = "下拉刷新推荐"

        let pullStack = UIStackView(arrangedSubviews: [pullRefreshSpinner, pullRefreshIcon, pullRefreshLabel])
        pullStack.axis = .horizontal
        pullStack.alignment = .center
        pullStack.spacing = 6
        pullStack.translatesAutoresizingMaskIntoConstraints = false
        pullRefreshPill.addSubview(pullStack)
        view.addSubview(pullRefreshPill)

        // 2. Floating 2.0x speed boost capsule pill
        speedBoostPill.backgroundColor = UIColor(white: 0.06, alpha: 0.74)
        speedBoostPill.applyContinuousCorners(16)
        speedBoostPill.layer.borderWidth = hairline
        speedBoostPill.layer.borderColor = UIColor(white: 1.0, alpha: 0.18).cgColor
        speedBoostPill.alpha = 0
        speedBoostPill.isHidden = true
        speedBoostPill.isUserInteractionEnabled = false
        speedBoostPill.translatesAutoresizingMaskIntoConstraints = false

        speedBoostLabel.font = Theme.Font.tabularMeta(size: 13, weight: .semibold)
        speedBoostLabel.textColor = .white
        speedBoostLabel.text = "2.0x 倍速播放中 ▶▶"
        speedBoostLabel.translatesAutoresizingMaskIntoConstraints = false
        speedBoostPill.addSubview(speedBoostLabel)
        view.addSubview(speedBoostPill)

        // 3. Floating bottom-right "退出清屏" capsule button (both embedded & modal)
        var exitConfig = UIButton.Configuration.plain()
        exitConfig.baseForegroundColor = UIColor(white: 1.0, alpha: 0.94)
        exitConfig.image = UIImage(
            systemName: "eye.slash",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 12.5, weight: .semibold)
        )
        exitConfig.imagePadding = 6
        exitConfig.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 13, bottom: 0, trailing: 14)
        exitConfig.attributedTitle = AttributedString(
            "退出清屏",
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 12.5, weight: .semibold)])
        )
        exitCleanScreenButton.configuration = exitConfig
        exitCleanScreenButton.backgroundColor = UIColor.black.withAlphaComponent(0.56)
        exitCleanScreenButton.applyContinuousCorners(17)
        exitCleanScreenButton.layer.borderWidth = hairline
        exitCleanScreenButton.layer.borderColor = UIColor.white.withAlphaComponent(0.22).cgColor
        exitCleanScreenButton.clipsToBounds = true
        exitCleanScreenButton.alpha = 0
        exitCleanScreenButton.isHidden = true
        exitCleanScreenButton.accessibilityLabel = "退出清屏"
        exitCleanScreenButton.translatesAutoresizingMaskIntoConstraints = false
        exitCleanScreenButton.addTarget(self, action: #selector(didTapExitCleanScreen), for: .touchUpInside)
        view.addSubview(exitCleanScreenButton)

        exitCleanScreenBottomConstraint = exitCleanScreenButton.bottomAnchor.constraint(
            equalTo: view.bottomAnchor,
            constant: -(resolvedBottomInset + 18)
        )

        let topPillOffset: CGFloat = embedded ? 52 : 58
        NSLayoutConstraint.activate([
            pullRefreshPill.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            pullRefreshPill.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 52),
            pullRefreshPill.heightAnchor.constraint(equalToConstant: 34),
            pullStack.leadingAnchor.constraint(equalTo: pullRefreshPill.leadingAnchor, constant: 14),
            pullStack.trailingAnchor.constraint(equalTo: pullRefreshPill.trailingAnchor, constant: -14),
            pullStack.centerYAnchor.constraint(equalTo: pullRefreshPill.centerYAnchor),

            speedBoostPill.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            speedBoostPill.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: topPillOffset),
            speedBoostPill.heightAnchor.constraint(equalToConstant: 32),
            speedBoostLabel.leadingAnchor.constraint(equalTo: speedBoostPill.leadingAnchor, constant: 14),
            speedBoostLabel.trailingAnchor.constraint(equalTo: speedBoostPill.trailingAnchor, constant: -14),
            speedBoostLabel.centerYAnchor.constraint(equalTo: speedBoostPill.centerYAnchor),

            exitCleanScreenButton.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor, constant: -16),
            exitCleanScreenBottomConstraint,
            exitCleanScreenButton.heightAnchor.constraint(equalToConstant: 34),
        ])
    }

    private func setupFeedGestures() {
        pinchGesture = UIPinchGestureRecognizer(target: self, action: #selector(handlePinch(_:)))
        pinchGesture.delegate = self
        view.addGestureRecognizer(pinchGesture)

        creatorSwipePanGesture = UIPanGestureRecognizer(target: self, action: #selector(handleCreatorSwipePan(_:)))
        creatorSwipePanGesture.maximumNumberOfTouches = 1
        creatorSwipePanGesture.delegate = self
        view.addGestureRecognizer(creatorSwipePanGesture)
        collectionView.panGestureRecognizer.require(toFail: creatorSwipePanGesture)

        if !embedded {
            if let slideBack = slideBackTransition {
                let pan = slideBack.attachPan(
                    to: self,
                    edgeWidth: 44,
                    allowFullWidth: { [weak self] gesture in
                        guard let self, !self.embedded, !self.isCleanScreen, !self.isScrubbingActive else { return false }
                        return !self.isPointInBottomScrubberZone(gesture.location(in: self.view))
                    },
                    shouldBegin: { [weak self] gesture in
                        guard let self, !self.embedded, !self.isCleanScreen, !self.isScrubbingActive else { return false }
                        return !self.isPointInBottomScrubberZone(gesture.location(in: self.view))
                    },
                    onWillDismiss: { [weak self] in
                        self?.endSpeedBoost()
                        self?.activeCell?.cancelPendingTap()
                    }
                )
                collectionView.panGestureRecognizer.require(toFail: pan)
            } else {
                let dismissPan = UIPanGestureRecognizer(target: self, action: #selector(handleModalDismissPan(_:)))
                dismissPan.maximumNumberOfTouches = 1
                dismissPan.delegate = self
                view.addGestureRecognizer(dismissPan)
                collectionView.panGestureRecognizer.require(toFail: dismissPan)
                modalDismissPanGesture = dismissPan
            }
        }
    }

    private func updateDramaControlsChrome(animated: Bool) {
        let hidden = isDramaControlsHidden
        let apply = {
            if !self.embedded {
                self.topScrimView.alpha = hidden ? 0 : 1
                self.topBar.alpha = hidden ? 0 : 1
            }
        }
        if animated {
            UIView.animate(withDuration: 0.2, animations: apply)
        } else {
            apply()
        }
    }

    private func updateCleanScreenChrome(animated: Bool) {
        if !embedded {
            cleanScreenButton.setSymbol(isCleanScreen ? "eye.slash" : "eye", active: isCleanScreen)
            topBar.alpha = 1
        }
        if isCleanScreen {
            exitCleanScreenButton.isHidden = false
        }

        let apply = {
            if !self.embedded {
                self.topScrimView.alpha = self.isCleanScreen ? 0 : 1
                self.centerModePill.alpha = self.isCleanScreen ? 0 : 1
                self.centerBingePill.alpha = self.isCleanScreen ? 0 : 1
                self.backButton.alpha = self.isCleanScreen ? 0.55 : 1
            }
            self.exitCleanScreenButton.alpha = self.isCleanScreen ? 1 : 0
        }
        let finish: (Bool) -> Void = { _ in
            if !self.isCleanScreen {
                self.exitCleanScreenButton.isHidden = true
            }
        }
        if animated {
            UIView.animate(withDuration: 0.22, animations: apply, completion: finish)
        } else {
            apply()
            finish(true)
        }
    }

    // MARK: - Playback

    private var activeCell: ShortFeedCell? {
        collectionView.cellForItem(at: IndexPath(item: currentIndex, section: 0)) as? ShortFeedCell
    }

    private func playbackRequest(for page: PageItem) -> PlaybackRequest {
        switch page {
        case .shortVideo(let card), .dramaRecommend(let card):
            return PlaybackRequest(card: card)
        case .dramaBingeEpisode(let card, let detail, let episode, _, _):
            let activeRouteId = detail.routes.first(where: { $0.id == detail.resumeRouteId })?.id ?? detail.routes.first?.id ?? ""
            return PlaybackRequest(card: card, routeId: activeRouteId, episodeIndex: episode.index, episodeId: episode.id)
        }
    }

    private func updatePoolViewportOrientation() {
        let isPortrait = view.bounds.height == 0 || view.bounds.height >= view.bounds.width
        pool.viewportIsPortrait = isPortrait
    }

    /// Plays the current page via the 3-slot warm pool when the feed is on screen.
    private func startPlaybackIfVisible() {
        guard isViewLoaded, isVisible, !isAwaitingBingeDetail, pages.indices.contains(currentIndex) else { return }
        guard playingIndex != currentIndex else { return }
        playingIndex = currentIndex
        subtitleTask?.cancel()
        subtitleTrack = nil
        loadedSubtitleSession = ""
        danmakuEngine.stop()
        loadedDanmakuSession = ""
        pausedByIndex[currentIndex] = false
        updatePoolViewportOrientation()
        pool.activate(index: currentIndex, pages: poolEntries, autoplay: true)
        mountPlayerInActiveCell()
        mountNeighborEnginesIfVisible()
        requestMoreIfNeeded()
    }

    private func mountPlayerInActiveCell() {
        guard playingIndex == currentIndex,
              let cell = activeCell,
              let engine = pool.activeEngine else { return }
        cell.mountPlayer(engine.videoView)
        if engine.state.isReadyForDisplay {
            cell.setVideoReady(true, animated: false)
        }
        if pages.indices.contains(currentIndex), !pages[currentIndex].card.isLive {
            cell.mountDanmaku(danmakuEngine.overlay)
        }
        playbackStateChanged(index: currentIndex, state: engine.state)
    }

    private func mountNeighborEnginesIfVisible() {
        for neighbor in [currentIndex - 1, currentIndex + 1] where pages.indices.contains(neighbor) {
            if let slotEngine = pool.engine(for: neighbor) {
                mountEngineIfCellExists(index: neighbor, engine: slotEngine)
            }
        }
    }

    private func mountEngineIfCellExists(index: Int, engine: PlaybackEngine) {
        guard isViewLoaded,
              let cell = collectionView.cellForItem(at: IndexPath(item: index, section: 0)) as? ShortFeedCell else {
            return
        }
        cell.mountPlayer(engine.videoView)
        if engine.state.isReadyForDisplay {
            cell.setVideoReady(true, animated: false)
        }
    }

    private func warmPlaybackStateChanged(index: Int, state: PlaybackState) {
        guard index != currentIndex, state.isReadyForDisplay, isViewLoaded else { return }
        guard let cell = collectionView.cellForItem(at: IndexPath(item: index, section: 0)) as? ShortFeedCell else { return }
        if let slotEngine = pool.engine(for: index) {
            cell.mountPlayer(slotEngine.videoView)
        }
        cell.setVideoReady(true, animated: false)
    }

    private func closePlayback() {
        endSpeedBoost()
        danmakuEngine.stop()
        loadedDanmakuSession = ""
        pool.closeAll()
        playingIndex = nil
        subtitleTask?.cancel()
    }

    private func playbackStateChanged(index: Int, state: PlaybackState) {
        guard index == playingIndex else { return }
        if let session = state.session {
            let card = pages.indices.contains(index) ? pages[index].card : session.card
            if actionsById[card.id] == nil {
                actionsById[card.id] = session.actions
                if index == currentIndex, pages.indices.contains(index) {
                    switch pages[index] {
                    case .shortVideo:
                        activeCell?.updateCounts(from: session.actions)
                    case .dramaRecommend, .dramaBingeEpisode:
                        activeCell?.updateDramaActions(session.actions)
                    }
                }
            }
            if index == currentIndex, card.isLive {
                let activeQuality = session.qualities.first(where: \.active)?.label ?? session.qualities.first?.label ?? ""
                activeCell?.updateLiveSession(
                    viewersText: session.card.subtitle,
                    qualityLabel: session.qualities.count > 1 ? activeQuality : nil
                )
            } else if index == currentIndex, pages.indices.contains(index) {
                switch pages[index] {
                case .dramaRecommend, .dramaBingeEpisode:
                    let activeQuality = session.qualities.first(where: \.active)?.label ?? session.qualities.first?.label ?? ""
                    if !activeQuality.isEmpty {
                        activeCell?.setDramaQualityLabel(activeQuality)
                    }
                case .shortVideo:
                    break
                }
            }
            loadSubtitlesIfNeeded(session)
            startDanmakuIfNeeded(session, card: card)
        }
        if state.currentSec > 0 {
            elapsedByIndex[index] = Int(state.currentSec)
            danmakuEngine.positionDidChange(state.currentSec)
        }
        guard index == currentIndex, let cell = activeCell else { return }
        let duration = state.durationSec > 0 ? Int(state.durationSec) : pages[index].durationSec
        cell.updatePlaybackTime(elapsed: Int(state.currentSec), duration: duration)
        cell.setVideoReady(state.isReadyForDisplay, animated: !state.isReadyForDisplay)
        cell.setBuffering(state.isLoading || state.isBuffering)
        cell.showError(state.errorMessage)
        cell.setPaused(!state.isPlaying && state.errorMessage == nil && !state.isLoading)
        let cue = store.settings.subtitlesEnabled ? subtitleTrack?.cue(at: state.currentSec) : nil
        cell.showSubtitle(primary: cue?.primaryText, secondary: store.settings.subtitlesBilingual ? cue?.secondaryText : nil)
        updateNowPlaying(state, duration: duration)
    }

    private func startDanmakuIfNeeded(_ session: PlaySessionData, card: MediaCard) {
        guard loadedDanmakuSession != session.sessionId else { return }
        loadedDanmakuSession = session.sessionId
        guard session.danmaku.supported else {
            danmakuEngine.stop()
            return
        }
        danmakuEngine.applySettings()
        if session.danmaku.isLive && card.isLive {
            let cardId = card.id
            danmakuEngine.onReceiveLiveItem = { [weak self] item in
                self?.appendLiveChat(item, for: cardId)
            }
            danmakuEngine.start(session: session, mediaClock: { CACurrentMediaTime() })
        } else if !card.isLive {
            danmakuEngine.onReceiveLiveItem = nil
            activeCell?.mountDanmaku(danmakuEngine.overlay)
            danmakuEngine.start(
                session: session,
                mediaClock: { [weak self] in self?.pool.activeEngine?.currentSeconds ?? 0 },
                playbackRate: { [weak self] in
                    guard let engine = self?.pool.activeEngine, engine.state.phase == .playing else { return 0 }
                    return engine.activeRate
                }
            )
        }
    }

    private func appendLiveChat(_ item: CoreDanmakuItem, for cardId: String) {
        var list = liveChatMessagesById[cardId] ?? []
        list.append(item)
        if list.count > 40 { list.removeFirst(list.count - 40) }
        liveChatMessagesById[cardId] = list
        if pages.indices.contains(currentIndex), pages[currentIndex].card.id == cardId {
            activeCell?.appendLiveChatMessage(item)
        }
    }

    private func toggleDanmaku() {
        store.settings.danmakuEnabled.toggle()
        let enabled = store.settings.danmakuEnabled
        danmakuEngine.applySettings()
        if enabled, let session = pool.activeEngine?.state.session, pages.indices.contains(currentIndex) {
            loadedDanmakuSession = ""
            startDanmakuIfNeeded(session, card: pages[currentIndex].card)
        } else if !enabled {
            danmakuEngine.stop()
        }
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            cell.setDanmakuEnabled(enabled)
        }
        ToastPresenter.show(enabled ? "已开启弹幕" : "已关闭弹幕", in: self)
    }

    private func presentDanmakuSettings() {
        let settingsVC = DanmakuSubtitleSettingsViewController(store: store)
        settingsVC.navigationItem.rightBarButtonItem = UIBarButtonItem(
            title: "完成",
            style: .done,
            target: self,
            action: #selector(didDismissPresentedSheet)
        )
        let nav = UINavigationController(rootViewController: settingsVC)
        nav.overrideUserInterfaceStyle = store.settings.appearance.resolvedInterfaceStyle
        nav.modalPresentationStyle = .pageSheet
        if let sheet = nav.sheetPresentationController {
            sheet.detents = [.medium(), .large()]
            sheet.selectedDetentIdentifier = .medium
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = 16
        }
        present(nav, animated: true)
    }

    @objc private func didDismissPresentedSheet() {
        dismiss(animated: true)
    }

    private func presentQualityPicker(keepPosition: Bool, from anchor: UIView) {
        let qualities = pool.activeEngine?.state.session?.qualities ?? []
        guard qualities.count > 1 else {
            let currentLabel = qualities.first(where: \.active)?.label ?? qualities.first?.label ?? "自动"
            ToastPresenter.show("当前清晰度：\(currentLabel)", in: self)
            return
        }
        let sheet = UIAlertController(title: "清晰度", message: nil, preferredStyle: .actionSheet)
        for q in qualities {
            let title = q.active ? "\(q.label)（当前）" : q.label
            sheet.addAction(UIAlertAction(title: title, style: .default) { [weak self] _ in
                guard let self, !q.active else { return }
                self.pool.activeEngine?.reopen({ $0.quality = q.id }, keepPosition: keepPosition)
                self.activeCell?.setDramaQualityLabel(q.label)
                ToastPresenter.show("已切换至 \(q.label)", in: self)
            })
        }
        sheet.addAction(UIAlertAction(title: "取消", style: .cancel))
        sheet.popoverPresentationController?.sourceView = anchor
        sheet.popoverPresentationController?.sourceRect = anchor.bounds
        present(sheet, animated: true)
    }

    private func presentSpeedPicker(from anchor: UIView) {
        let speeds: [Float] = [0.75, 1.0, 1.25, 1.5, 2.0]
        let current = pool.playbackRate
        let sheet = UIAlertController(title: "倍速播放", message: nil, preferredStyle: .actionSheet)
        for speed in speeds {
            let label = Self.formatSpeed(speed)
            let isCurrent = abs(speed - current) < 0.02
            sheet.addAction(UIAlertAction(title: isCurrent ? "\(label)（当前）" : label, style: .default) { [weak self] _ in
                guard let self else { return }
                self.pool.setPlaybackRate(speed)
                for case let cell as ShortFeedCell in self.collectionView.visibleCells {
                    cell.setDramaPlaybackSpeed(speed)
                }
                ToastPresenter.show("已切换至 \(label)", in: self)
            })
        }
        sheet.addAction(UIAlertAction(title: "取消", style: .cancel))
        sheet.popoverPresentationController?.sourceView = anchor
        sheet.popoverPresentationController?.sourceRect = anchor.bounds
        present(sheet, animated: true)
    }

    private static func formatSpeed(_ speed: Float) -> String {
        if abs(speed - round(speed)) < 0.01 {
            return String(format: "%.1fx", speed)
        }
        if abs(speed * 10 - round(speed * 10)) < 0.01 {
            return String(format: "%.1fx", speed)
        }
        return String(format: "%.2fx", speed)
    }

    // MARK: - Temporary 2.0x Hold Speed Boost

    private func setSpeedBoost(_ active: Bool) {
        guard active != isSpeedBoostActive else { return }
        if active {
            guard pages.indices.contains(currentIndex), !pages[currentIndex].card.isLive else { return }
            isSpeedBoostActive = true
            pool.activeEngine?.setTemporaryBoostRate(2.0)
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            speedBoostPill.isHidden = false
            speedBoostPill.transform = CGAffineTransform(scaleX: 0.92, y: 0.92)
            UIView.animate(withDuration: 0.16) {
                self.speedBoostPill.alpha = 1
                self.speedBoostPill.transform = .identity
            }
        } else {
            endSpeedBoost()
        }
    }

    private func endSpeedBoost() {
        guard isSpeedBoostActive else { return }
        isSpeedBoostActive = false
        pool.activeEngine?.setTemporaryBoostRate(nil)
        UIView.animate(withDuration: 0.16, animations: {
            self.speedBoostPill.alpha = 0
            self.speedBoostPill.transform = CGAffineTransform(scaleX: 0.92, y: 0.92)
        }, completion: { _ in
            if !self.isSpeedBoostActive {
                self.speedBoostPill.isHidden = true
            }
        })
    }

    // MARK: - 听抖音

    private static func listenTitle(for card: MediaCard) -> String? {
        guard !card.isLive else { return nil }
        switch card.source {
        case .douyin: return "听抖音"
        case .tiktok: return "听音频"
        default: return nil
        }
    }

    private func toggleListening(title: String) {
        isListening.toggle()
        pool.setContinuesInBackground(isListening)
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            guard let index = collectionView.indexPath(for: cell)?.item, pages.indices.contains(index),
                  case .shortVideo(let card) = pages[index], let cardTitle = Self.listenTitle(for: card) else { continue }
            cell.setListening(isListening, title: cardTitle)
        }
        syncListenSession()
        ToastPresenter.show(isListening ? "\(title)：锁屏或切到后台也会继续播放，播完接着下一条" : "已关闭\(title)", in: self)
    }

    /// The lock screen speaks for the feed while it listens and is on screen.
    private func syncListenSession() {
        let wanted = isListening && isVisible
        if wanted, listenSession == nil {
            listenSession = FeedListenSession(commands: .init(
                play: { [weak self] in self?.setPausedFromRemote(false) },
                pause: { [weak self] in self?.setPausedFromRemote(true) },
                next: { [weak self] in self?.stepFromRemote(1) ?? false },
                previous: { [weak self] in self?.stepFromRemote(-1) ?? false }
            ))
            nowPlayingKey = ""
            listenSession?.claim()
            if isViewLoaded, let state = pool.activeEngine?.state {
                playbackStateChanged(index: currentIndex, state: state)
            }
        } else if !wanted, let listenSession {
            listenSession.end()
            self.listenSession = nil
        }
    }

    private func updateNowPlaying(_ state: PlaybackState, duration: Int) {
        guard let listenSession, let session = state.session, pages.indices.contains(currentIndex) else { return }
        let key = "\(session.sessionId)|\(state.isPlaying)|\(duration)"
        guard key != nowPlayingKey else { return }
        if state.isPlaying, !nowPlayingKey.hasPrefix(session.sessionId + "|") {
            listenSession.claim()
        }
        nowPlayingKey = key
        listenSession.update(card: pages[currentIndex].card, durationSec: Double(duration), elapsedSec: state.currentSec, isPlaying: state.isPlaying)
    }

    private func setPausedFromRemote(_ paused: Bool) {
        pausedByIndex[currentIndex] = paused
        paused ? pool.activeEngine?.pause() : pool.activeEngine?.play()
        activeCell?.setPaused(paused)
    }

    private func stepFromRemote(_ delta: Int) -> Bool {
        let target = currentIndex + delta
        guard pages.indices.contains(target) else { return false }
        scrollToPage(target, animated: false)
        return true
    }

    private func loadSubtitlesIfNeeded(_ session: PlaySessionData) {
        guard loadedSubtitleSession != session.sessionId else { return }
        loadedSubtitleSession = session.sessionId
        guard store.settings.subtitlesEnabled, let client = store.coreClient,
              let item = SubtitleLoader.preferredTrack(in: session.subtitles, bilingual: store.settings.subtitlesBilingual) else { return }
        subtitleTask = Task { [weak self] in
            let track = try? await SubtitleLoader.load(item, client: client)
            guard let self, self.loadedSubtitleSession == session.sessionId else { return }
            self.subtitleTrack = track
        }
    }

    private func playbackEnded(at index: Int) {
        guard index == currentIndex else { return }
        if case .dramaBinge(let currentCard, _, _) = kind, store.settings.autoplayNext {
            if currentIndex + 1 < pages.count {
                scrollToPage(currentIndex + 1, animated: true)
                return
            }
            if let next = pool.activeEngine?.state.session?.nextCard, next.source == .hongguo, next.id != currentCard.id {
                switchBingeSeason(card: next, detail: nil, episodeIndex: max(0, next.episode - 1))
                return
            }
        }
        if isListening, pages.indices.contains(currentIndex), case .shortVideo = pages[currentIndex], currentIndex + 1 < pages.count {
            scrollToPage(currentIndex + 1, animated: UIApplication.shared.applicationState == .active)
            return
        }
        // Short videos and the drama recommend feed loop like the apps they come from.
        pool.activeEngine?.seek(to: 0, exact: true)
        pool.activeEngine?.play()
    }

    private func switchBingeSeason(card: MediaCard, detail: MediaDetailData?, episodeIndex: Int) {
        let loaded = detail.flatMap { $0.routes.first?.episodes.isEmpty == false ? $0 : nil }
        reload(items: [card], kind: .dramaBinge(card: card, detail: loaded, startEpisode: episodeIndex), startIndex: loaded == nil ? 0 : episodeIndex)
    }

    private func updateBingeSeasons(_ seasons: [SeasonItem]) {
        guard seasons.count > 1, case .dramaBinge(let card, let detail?, let startEpisode) = kind, detail.seasons.count < seasons.count else { return }
        let idx = seasons.firstIndex { !$0.seriesId.isEmpty && $0.seriesId == card.id } ?? detail.activeSeasonIndex
        let merged = detail.withSeasons(seasons, activeSeasonIndex: idx)
        kind = .dramaBinge(card: card, detail: merged, startEpisode: startEpisode)
        pages = pages.map {
            guard case .dramaBingeEpisode(let c, _, let ep, let t, let q) = $0 else { return $0 }
            return .dramaBingeEpisode(card: c, detail: merged, episode: ep, totalEpisodes: t, routeQuality: q)
        }
    }

    /// Asks the owner for more once the user is within five pages of the end.
    private func requestMoreIfNeeded() {
        if case .dramaBinge = kind { return }
        guard currentIndex >= max(0, pages.count - 5), requestedMoreAtCount != pages.count else { return }
        requestedMoreAtCount = pages.count
        onNeedMoreItems?()
    }

    /// What the card alone tells, shown while a binge opened from it loads its episodes.
    private static func pendingBingeDetail(for card: MediaCard) -> MediaDetailData {
        MediaDetailData(
            card: card, seriesTitle: card.title, seriesMeta: card.subtitle, studioName: card.author,
            description: "", year: "", area: "", tags: [], actors: [], castMembers: [], seasons: [],
            activeSeasonIndex: 0, originalNovelCard: nil, routes: [], resumeRouteId: "",
            resumeEpisodeIndex: max(0, card.episode - 1), resumePositionSec: card.progressSec,
            collected: false, followed: false, related: [], comments: []
        )
    }

    /// A binge opened from a card (#1148): it is on screen already, showing the card, while the core
    /// answers with the episodes alone; then it plays. Another drama or leaving drops the answer.
    private func loadBingeDetailIfNeeded() {
        bingeDetailTask?.cancel()
        guard case .dramaBinge(let card, .none, let startEpisode) = kind else {
            isAwaitingBingeDetail = false
            return
        }
        isAwaitingBingeDetail = true
        bingeDetailTask = Task { [weak self, store] in
            let loaded: MediaDetailData
            do {
                loaded = try await store.media().playerDetail(for: card)
            } catch {
                guard !Task.isCancelled, let self, self.isAwaitingBinge(card) else { return }
                ToastPresenter.show("打不开「\(card.title)」：\(PlaybackEngine.message(for: error))", in: self)
                return
            }
            guard !Task.isCancelled, let self, self.isAwaitingBinge(card) else { return }
            self.isAwaitingBingeDetail = false
            let episode = startEpisode ?? loaded.resumeEpisodeIndex
            self.kind = .dramaBinge(card: card, detail: loaded, startEpisode: episode)
            self.configureData(items: [card], kind: self.kind, startIndex: episode)
            self.collectionView.reloadData()
            self.needsScrollToCurrentPage = true
            self.view.setNeedsLayout()
            self.updateTopHUDForCurrentPage()
            self.startPlaybackIfVisible()
        }
    }

    /// Whether the player still shows `card` waiting for its episodes.
    private func isAwaitingBinge(_ card: MediaCard) -> Bool {
        guard case .dramaBinge(let current, .none, _) = kind else { return false }
        return current == card
    }

    func scrollToPage(_ targetIndex: Int, animated: Bool) {
        let clamped = min(max(0, targetIndex), max(0, pages.count - 1))
        let h = collectionView.bounds.height
        guard h > 0 else {
            currentIndex = clamped
            needsScrollToCurrentPage = true
            updateTopHUDForCurrentPage()
            onPageChanged?(clamped)
            return
        }
        collectionView.setContentOffset(CGPoint(x: 0, y: CGFloat(clamped) * h), animated: animated)
        activatePage(clamped)
    }

    /// Makes `index` the watched page: its card goes into history and its stream activates immediately.
    private func activatePage(_ index: Int) {
        guard index != currentIndex || playingIndex != index else { return }
        endSpeedBoost()
        currentIndex = index
        pausedByIndex[index] = false
        updateTopHUDForCurrentPage()
        if pages.indices.contains(index) {
            store.recordHistory(pages[index].card)
        }
        onPageChanged?(index)
        startPlaybackIfVisible()
    }

    // MARK: - Interactions

    /// Sends `action` to the core; without a session for this card the local fallback runs instead.
    private func interact(_ action: PlayAction, card: MediaCard, fallback: () -> Void, apply: @escaping (PlayActionState) -> Void) {
        guard let client = store.coreClient, let actions = actionsById[card.id] else {
            fallback()
            return
        }
        let on = action.on(from: actions)
        Task { [weak self] in
            do {
                let updated = try await PlaybackEngine.interact(action, on: on, card: card, client: client)
                guard let self else { return }
                self.actionsById[card.id] = updated
                if action == .collect {
                    self.store.setCollected(updated.collected, card: card)
                    if card.source == .hongguo { self.store.notifyHongguoTrackChanged() }
                }
                apply(updated)
            } catch {
                guard let self else { return }
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: card.source), in: self)
            }
        }
    }

    // MARK: - Actions & Gestures

    @objc private func didTapBack() {
        closePlayback()
        if let nav = navigationController, nav.viewControllers.first !== self {
            nav.popViewController(animated: true)
        } else {
            dismiss(animated: true)
        }
    }

    @objc private func didTapCleanScreen() {
        toggleCleanScreen()
    }

    @objc private func didTapExitCleanScreen() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        setCleanScreen(false, showToast: true)
    }

    @objc private func didTapTopBingePill() {
        guard pages.indices.contains(currentIndex),
              case .dramaBingeEpisode(let card, let detail, let episode, _, _) = pages[currentIndex] else { return }
        presentEpisodeSheet(for: card, detail: detail, activeEpisodeIndex: episode.index) { [weak self] pickedCard, pickedDetail, pickedIndex in
            pickedCard.id == card.id ? self?.scrollToPage(pickedIndex, animated: true) : self?.switchBingeSeason(card: pickedCard, detail: pickedDetail, episodeIndex: pickedIndex)
        }
    }

    @objc private func handlePinch(_ gesture: UIPinchGestureRecognizer) {
        switch gesture.state {
        case .began:
            pinchDidTrigger = false
        case .changed:
            guard !pinchDidTrigger else { return }
            if !isCleanScreen && gesture.scale > 1.15 {
                pinchDidTrigger = true
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                setCleanScreen(true, showToast: true)
            } else if isCleanScreen && gesture.scale < 0.88 {
                pinchDidTrigger = true
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                setCleanScreen(false, showToast: true)
            }
        case .ended, .cancelled, .failed:
            pinchDidTrigger = false
        default:
            break
        }
    }

    private var currentCreatorCard: MediaCard? {
        guard pages.indices.contains(currentIndex),
              case .shortVideo(let card) = pages[currentIndex],
              (card.source == .douyin || card.source == .tiktok),
              !card.authorId.isEmpty else {
            return nil
        }
        return card
    }

    private var canHandleChannelSwipe: Bool {
        embedded && onChannelSwipe != nil && !isCleanScreen
    }

    @discardableResult
    func performHorizontalSwipe(startX: CGFloat, translationX: CGFloat, velocityX: CGFloat) -> HorizontalSwipeZone? {
        guard let zone = Self.horizontalSwipeZone(
            startX: startX,
            viewWidth: view.bounds.width,
            velocityX: velocityX != 0 ? velocityX : translationX,
            canSwitchChannel: canHandleChannelSwipe,
            canOpenCreator: currentCreatorCard != nil
        ) else {
            return nil
        }
        switch zone {
        case .creatorProfile:
            if let card = currentCreatorCard, (translationX < -72 || velocityX < -550) {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                router.openCreator(of: card, from: self)
            }
        case .channelSwitch:
            if abs(translationX) > 56 || abs(velocityX) > 450 {
                let dir = translationX != 0 ? translationX : velocityX
                onChannelSwipe?(dir < 0 ? 1 : -1)
            }
        }
        return zone
    }

    @objc private func handleCreatorSwipePan(_ gesture: UIPanGestureRecognizer) {
        let translation = gesture.translation(in: view)
        let velocity = gesture.velocity(in: view)
        let zone = activeHorizontalSwipeZone ?? Self.horizontalSwipeZone(
            startX: gesture.location(in: view).x - translation.x,
            viewWidth: view.bounds.width,
            velocityX: velocity.x != 0 ? velocity.x : translation.x,
            canSwitchChannel: canHandleChannelSwipe,
            canOpenCreator: currentCreatorCard != nil
        )
        guard let zone else {
            collectionView.transform = .identity
            return
        }
        switch gesture.state {
        case .began:
            activeHorizontalSwipeZone = zone
        case .changed:
            switch zone {
            case .creatorProfile:
                let dx = min(0, translation.x)
                let damped = -min(28, abs(dx) * 0.16)
                collectionView.transform = CGAffineTransform(translationX: damped, y: 0)
            case .channelSwitch:
                let damped = max(-24, min(24, translation.x * 0.14))
                collectionView.transform = CGAffineTransform(translationX: damped, y: 0)
            }
        case .ended:
            activeHorizontalSwipeZone = nil
            UIView.animate(withDuration: 0.22, delay: 0, usingSpringWithDamping: 0.84, initialSpringVelocity: 0.4) {
                self.collectionView.transform = .identity
            }
            switch zone {
            case .creatorProfile:
                if let card = currentCreatorCard, (translation.x < -72 || velocity.x < -550) {
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    router.openCreator(of: card, from: self)
                }
            case .channelSwitch:
                if abs(translation.x) > 56 || abs(velocity.x) > 450 {
                    let dir = translation.x != 0 ? translation.x : velocity.x
                    onChannelSwipe?(dir < 0 ? 1 : -1)
                }
            }
        case .cancelled, .failed:
            activeHorizontalSwipeZone = nil
            UIView.animate(withDuration: 0.2) {
                self.collectionView.transform = .identity
            }
        default:
            break
        }
    }

    @objc private func handleModalDismissPan(_ gesture: UIPanGestureRecognizer) {
        guard !embedded else { return }
        let translation = gesture.translation(in: view)
        let velocity = gesture.velocity(in: view)
        let width = max(view.bounds.width, 1)

        switch gesture.state {
        case .changed:
            let dx = max(0, translation.x)
            let progress = min(dx / width, 1.0)
            let scale = 1.0 - progress * 0.14
            view.layer.cornerRadius = progress * 28
            view.clipsToBounds = true
            view.transform = CGAffineTransform(translationX: dx * 0.65, y: translation.y * 0.14)
                .scaledBy(x: scale, y: scale)
        case .ended:
            if translation.x > width * 0.28 || velocity.x > 650 {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                UIView.animate(withDuration: 0.2, delay: 0, options: [.curveEaseOut], animations: {
                    self.view.transform = CGAffineTransform(translationX: width, y: 0).scaledBy(x: 0.86, y: 0.86)
                    self.view.alpha = 0
                }, completion: { _ in
                    self.closePlayback()
                    if let nav = self.navigationController, nav.viewControllers.first !== self {
                        nav.popViewController(animated: false)
                    } else {
                        self.dismiss(animated: false)
                    }
                })
            } else {
                UIView.animate(withDuration: 0.28, delay: 0, usingSpringWithDamping: 0.84, initialSpringVelocity: 0.5) {
                    self.view.transform = .identity
                    self.view.layer.cornerRadius = 0
                } completion: { _ in
                    self.view.clipsToBounds = false
                }
            }
        case .cancelled, .failed:
            UIView.animate(withDuration: 0.22) {
                self.view.transform = .identity
                self.view.layer.cornerRadius = 0
            } completion: { _ in
                self.view.clipsToBounds = false
            }
        default:
            break
        }
    }

    @objc private func handleLibraryDidChange() {
        for indexPath in collectionView.indexPathsForVisibleItems {
            guard pages.indices.contains(indexPath.item),
                  let cell = collectionView.cellForItem(at: indexPath) as? ShortFeedCell else { continue }
            let page = pages[indexPath.item]
            let collected = store.isCollected(page.card)
            switch page {
            case .shortVideo:
                cell.updateCollected(collected)
            case .dramaRecommend, .dramaBingeEpisode:
                cell.updateDramaTracked(collected)
            }
        }
    }

    @objc private func handleAudioDidChange() {
        applyLayoutInsetsToVisibleCells()
    }

    @objc private func handleSettingsDidChange() {
        updatePoolViewportOrientation()
        pool.applySettings()
        danmakuEngine.applySettings()
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            cell.setDanmakuEnabled(store.settings.danmakuEnabled)
        }
    }

    /// The share / more rail sheet: Douyin opens the in-app friend share sheet (#1340);
    /// other modes keep the action sheet (quality, playback speed, clean screen, offline download, share, dislike).
    private func presentShareActions(_ page: PageItem, from sourceView: UIView) {
        let card = page.card
        if card.source == .douyin {
            presentDouyinShareSheet(page, from: sourceView)
            return
        }
        let sheet = UIAlertController(title: nil, message: nil, preferredStyle: .actionSheet)

        if let session = pool.activeEngine?.state.session, session.qualities.count > 1 {
            let activeLabel = session.qualities.first(where: \.active)?.label ?? session.qualities.first?.label ?? "默认"
            sheet.addAction(UIAlertAction(title: "清晰度（\(activeLabel)）", style: .default) { [weak self] _ in
                self?.presentQualityPicker(keepPosition: !card.isLive, from: sourceView)
            })
        }

        if !card.isLive {
            let speedText = Self.formatSpeed(pool.playbackRate)
            sheet.addAction(UIAlertAction(title: "倍速播放（\(speedText)）", style: .default) { [weak self] _ in
                self?.presentSpeedPicker(from: sourceView)
            })
        }

        if case .dramaRecommend = page {
            sheet.addAction(UIAlertAction(title: "剧集详情", style: .default) { [weak self] _ in
                guard let self else { return }
                self.router.openDetail(for: card, from: self)
            })
        } else if case .dramaBingeEpisode = page {
            sheet.addAction(UIAlertAction(title: "剧集详情", style: .default) { [weak self] _ in
                guard let self else { return }
                self.router.openDetail(for: card, from: self)
            })
        }

        sheet.addAction(UIAlertAction(title: isCleanScreen ? "退出清屏" : "清屏模式", style: .default) { [weak self] _ in
            self?.toggleCleanScreen()
        })

        if !card.isLive && !store.usesMockData {
            sheet.addAction(UIAlertAction(title: "离线下载", style: .default) { [weak self] _ in
                self?.download(page)
            })
        }

        sheet.addAction(UIAlertAction(title: "分享", style: .default) { [weak self] _ in
            self?.sharePage(page, from: sourceView)
        })

        if !card.isLive, !store.usesMockData,
           case .shortVideo = page,
           let actions = actionsById[card.id],
           PlayAction.dislike.isOffered(by: actions, source: card.source) {
            sheet.addAction(UIAlertAction(title: "不感兴趣", style: .destructive) { [weak self] _ in
                self?.interact(.dislike, card: card, fallback: {}) { [weak self] _ in
                    guard let self else { return }
                    self.dropPage(of: card)
                    ToastPresenter.show(PlayAction.dislike.toast(on: true), in: self)
                }
            })
        }

        sheet.addAction(UIAlertAction(title: "取消", style: .cancel))
        sheet.popoverPresentationController?.sourceView = sourceView
        sheet.popoverPresentationController?.sourceRect = sourceView.bounds
        present(sheet, animated: true)
    }

    /// Takes the card's page out of the feed with an animated incremental deletion.
    private func dropPage(of card: MediaCard) {
        guard let index = pages.firstIndex(where: { $0.card.id == card.id }) else { return }
        func shifted<V>(_ byIndex: [Int: V]) -> [Int: V] {
            Dictionary(uniqueKeysWithValues: byIndex.compactMap { key, value in
                key == index ? nil : (key > index ? key - 1 : key, value)
            })
        }
        pages.remove(at: index)
        if poolEntries.indices.contains(index) {
            poolEntries.remove(at: index)
        }
        pausedByIndex = shifted(pausedByIndex)
        elapsedByIndex = shifted(elapsedByIndex)
        actionsById[card.id] = nil
        pool.shiftAfterDrop(at: index)
        if playingIndex == index {
            endSpeedBoost()
            danmakuEngine.stop()
            loadedDanmakuSession = ""
            subtitleTask?.cancel()
            playingIndex = nil
        } else if let playing = playingIndex, playing > index {
            playingIndex = playing - 1
        }
        if currentIndex > index { currentIndex -= 1 }
        currentIndex = min(currentIndex, max(0, pages.count - 1))
        onDropItem?(card)
        collectionView.deleteItems(at: [IndexPath(item: index, section: 0)])
        let h = collectionView.bounds.height
        if h > 0, !pages.isEmpty {
            collectionView.setContentOffset(CGPoint(x: 0, y: CGFloat(currentIndex) * h), animated: false)
        }
        updateTopHUDForCurrentPage()
        onPageChanged?(currentIndex)
        if pages.isEmpty {
            closePlayback()
        } else {
            startPlaybackIfVisible()
            requestMoreIfNeeded()
        }
    }

    private func download(_ page: PageItem) {
        var episodeIndex = 0
        var episodeId = ""
        if case .dramaBingeEpisode(_, _, let episode, _, _) = page {
            episodeIndex = episode.index
            episodeId = episode.id
        }
        let card = page.card
        Task { [weak self] in
            do {
                try await self?.store.enqueueDownload(for: card, episodeIndex: episodeIndex, episodeId: episodeId)
                guard let self else { return }
                ToastPresenter.show("已加入离线下载", in: self)
            } catch {
                guard let self else { return }
                ToastPresenter.show("下载失败：\(PlaybackEngine.message(for: error))", in: self)
            }
        }
    }

    private func presentDouyinShareSheet(_ page: PageItem, from sourceView: UIView) {
        let card = page.card
        var extraActions: [DouyinShareUtilityAction] = []

        if let session = pool.activeEngine?.state.session, session.qualities.count > 1 {
            let activeLabel = session.qualities.first(where: \.active)?.label ?? session.qualities.first?.label ?? "默认"
            extraActions.append(DouyinShareUtilityAction(
                id: "quality",
                title: activeLabel,
                systemImage: "sparkles.tv"
            ) { [weak self] in
                self?.presentQualityPicker(keepPosition: !card.isLive, from: sourceView)
            })
        }

        if !card.isLive {
            let speedText = Self.formatSpeed(pool.playbackRate)
            extraActions.append(DouyinShareUtilityAction(
                id: "speed",
                title: "倍速 \(speedText)",
                systemImage: "gauge.medium"
            ) { [weak self] in
                self?.presentSpeedPicker(from: sourceView)
            })
        }

        extraActions.append(DouyinShareUtilityAction(
            id: "clean_screen",
            title: isCleanScreen ? "退出清屏" : "清屏模式",
            systemImage: isCleanScreen ? "eye" : "eye.slash"
        ) { [weak self] in
            self?.toggleCleanScreen()
        })

        if !card.isLive && !store.usesMockData {
            extraActions.append(DouyinShareUtilityAction(
                id: "download",
                title: "离线下载",
                systemImage: "arrow.down.circle"
            ) { [weak self] in
                self?.download(page)
            })
        }

        if !card.isLive, !store.usesMockData,
           case .shortVideo = page,
           let actions = actionsById[card.id],
           PlayAction.dislike.isOffered(by: actions, source: card.source) {
            extraActions.append(DouyinShareUtilityAction(
                id: "dislike",
                title: "不感兴趣",
                systemImage: "hand.thumbsdown",
                isDestructive: true
            ) { [weak self] in
                self?.interact(.dislike, card: card, fallback: {}) { [weak self] _ in
                    guard let self else { return }
                    self.dropPage(of: card)
                    ToastPresenter.show(PlayAction.dislike.toast(on: true), in: self)
                }
            })
        }

        let mediaStore = store
        let signedIn = store.usesMockData || (store.modeStatuses[.douyin]?.signedIn == true)
        let shareSheet = DouyinShareSheetController(
            card: card,
            isSignedIn: signedIn,
            interfaceStyle: store.settings.appearance.resolvedInterfaceStyle,
            extraActions: extraActions,
            loadFriends: {
                try await mediaStore.media().douyinShareFriends()
            },
            sendShare: { friend, note in
                try await mediaStore.media().shareDouyinVideo(videoId: card.id, to: friend, note: note)
            },
            onSystemShare: { [weak self] in
                self?.sharePage(page, from: sourceView)
            },
            onRequestSignIn: { [weak self] in
                guard let self else { return }
                self.router.openAccounts(highlighting: .douyin, from: self)
            }
        )
        if let sheet = shareSheet.sheetPresentationController {
            sheet.applyCompatCustomDetent(identifier: "douyinShareSheet", fraction: 0.50, maxHeight: 430)
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = Theme.Radius.sheet
            sheet.prefersScrollingExpandsWhenScrolledToEdge = false
        }
        present(shareSheet, animated: true)
    }

    private func sharePage(_ page: PageItem, from sourceView: UIView) {
        let card = page.card
        let text: String
        switch page {
        case .shortVideo:
            if card.source == .douyin {
                text = DouyinShareSheetController.systemShareText(for: card)
            } else {
                text = "\(card.title) — @\(card.author) (\(card.source.label))"
            }
        case .dramaRecommend:
            text = "《\(card.title)》全 \(max(card.totalEpisodes, 1)) 集 · \(card.source.label)"
        case .dramaBingeEpisode(_, _, let episode, let totalEpisodes, _):
            text = "《\(card.title)》\(episode.title) / 全 \(totalEpisodes) 集 · \(card.source.label)"
        }
        let activity = UIActivityViewController(activityItems: [text], applicationActivities: nil)
        activity.popoverPresentationController?.sourceView = sourceView
        activity.popoverPresentationController?.sourceRect = sourceView.bounds
        present(activity, animated: true)
    }

    private func presentEpisodeSheet(for card: MediaCard, detail: MediaDetailData, activeEpisodeIndex: Int, onPick: @escaping (MediaCard, MediaDetailData?, Int) -> Void) {
        let mediaStore = store
        let sheetVC = DramaEpisodeSheetController(
            card: card,
            detail: detail,
            currentEpisodeIndex: activeEpisodeIndex,
            accent: Theme.accent(for: card.source),
            interfaceStyle: store.settings.appearance.resolvedInterfaceStyle,
            loadFullDetail: card.source == .hongguo ? { try await mediaStore.media().detail(for: $0) } : nil,
            loadSeasonEpisodes: { try await mediaStore.media().playerDetail(for: $0) },
            onSeasonsLoaded: { [weak self] in self?.updateBingeSeasons($0) },
            onSelectSeasonEpisode: onPick
        )
        if let sheet = sheetVC.sheetPresentationController {
            sheet.applyCompatCustomDetent(identifier: "dramaEpisodeSheet", fraction: 0.68)
            sheet.prefersGrabberVisible = false
            sheet.preferredCornerRadius = 16
            sheet.prefersScrollingExpandsWhenScrolledToEdge = false
        }
        present(sheetVC, animated: true)
    }
}

// MARK: - UICollectionViewDataSource & Delegate

extension ShortFeedViewController: UICollectionViewDataSource, UICollectionViewDelegate {

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        pages.count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        let cell = collectionView.dequeueReusableCell(
            withReuseIdentifier: ShortFeedCell.reuseId,
            for: indexPath
        ) as! ShortFeedCell

        let index = indexPath.item
        let page = pages[index]
        let card = page.card
        let paused = pausedByIndex[index] ?? false
        let elapsed = elapsedByIndex[index] ?? page.initialElapsedSec

        cell.updateOverlayInsets(
            top: view.safeAreaInsets.top,
            bottom: resolvedBottomInset,
            leading: view.safeAreaInsets.left,
            trailing: view.safeAreaInsets.right,
            embedded: embedded
        )

        let actions = actionsById[card.id]
        switch page {
        case .shortVideo:
            let liked = actions?.liked ?? likedStateById[card.id] ?? false
            let likeDelta = actions == nil ? likeDeltaById[card.id] ?? 0 : 0
            let likeText = actions.map { MediaFormat.compactCount($0.likeCount) } ?? card.likeCountText
            let commentText = actions.map(ShortFeedCell.commentText) ?? card.commentCountText
            let collectText = actions.flatMap { $0.favoriteCount > 0 ? MediaFormat.compactCount($0.favoriteCount) : nil }
                ?? card.extra["collects"]?.intValue.map(MediaFormat.compactCount) ?? ""
            let shareText = actions.flatMap { $0.shareCount > 0 ? MediaFormat.compactCount($0.shareCount) : nil }
                ?? card.extra["shares"]?.intValue.map(MediaFormat.compactCount) ?? ""
            let listenTitle = Self.listenTitle(for: card)
            let collected = actions?.canCollect == true ? actions!.collected : store.isCollected(card)
            let followed = actions?.canFollow == true ? actions!.followed : followedAuthors.contains(card.authorId)
            let showBilingual = card.source == .tiktok && store.settings.subtitlesEnabled

            if card.isLive && (card.source == .douyin || card.source == .tiktok) {
                let sampleMessages: [CoreDanmakuItem] = store.usesMockData ? Self.mockLiveChatMessages : []
                let messages = liveChatMessagesById[card.id] ?? sampleMessages
                cell.configureLiveRoom(
                    card: card,
                    followed: followed,
                    isCleanScreen: isCleanScreen,
                    danmakuEnabled: store.settings.danmakuEnabled,
                    embedded: embedded,
                    messages: messages,
                    qualityLabel: store.usesMockData ? "蓝光" : nil
                )
            } else {
                cell.configureShortVideo(
                    card: card,
                    liked: liked,
                    likeDelta: likeDelta,
                    likeText: likeText,
                    commentText: commentText,
                    collectText: collectText,
                    shareText: shareText,
                    listenTitle: listenTitle,
                    isListening: isListening,
                    collected: collected,
                    followed: followed,
                    isPaused: paused,
                    elapsedSec: elapsed,
                    isCleanScreen: isCleanScreen,
                    showBilingualCaption: showBilingual,
                    showDanmakuToggle: card.source == .douyin,
                    danmakuEnabled: store.settings.danmakuEnabled
                )
            }

            cell.onToggleLike = { [weak self, weak cell] forcedLike in
                guard let self else { return }
                if let actions = self.actionsById[card.id], forcedLike == true, actions.liked { return }
                self.interact(.like, card: card, fallback: {
                    let current = self.likedStateById[card.id] ?? false
                    let next = forcedLike ?? !current
                    if next != current {
                        self.likedStateById[card.id] = next
                        self.likeDeltaById[card.id] = (self.likeDeltaById[card.id] ?? 0) + (next ? 1 : -1)
                    }
                    cell?.updateLike(liked: next, baseText: card.likeCountText, delta: self.likeDeltaById[card.id] ?? 0)
                }, apply: { state in
                    cell?.updateLike(liked: state.liked, baseText: MediaFormat.compactCount(state.likeCount), delta: 0)
                })
            }
            cell.onOpenCreator = { [weak self] in
                guard let self else { return }
                self.router.openCreator(of: card, from: self)
            }
            cell.onToggleFollow = { [weak self, weak cell] in
                guard let self else { return }
                let localFollow = {
                    if self.followedAuthors.contains(card.authorId) {
                        self.followedAuthors.remove(card.authorId)
                        cell?.updateFollowed(false)
                        ToastPresenter.show("已取消关注 \(card.author)", in: self)
                    } else {
                        self.followedAuthors.insert(card.authorId)
                        cell?.updateFollowed(true)
                        ToastPresenter.show("已关注 \(card.author)", in: self)
                    }
                }
                guard self.actionsById[card.id]?.canFollow != false else {
                    localFollow()
                    return
                }
                self.interact(.follow, card: card, fallback: localFollow) { [weak self] state in
                    cell?.updateFollowed(state.followed)
                    ToastPresenter.show(state.followed ? "已关注 \(card.author)" : "已取消关注 \(card.author)", in: self)
                }
            }
            cell.onToggleCollect = { [weak self, weak cell] in
                guard let self else { return }
                self.toggleCollect(card: card, tracking: false) { cell?.updateCollected($0) }
            }
            cell.onOpenEpisodes = nil
            cell.onTapDramaBarPrimary = nil
            cell.onOpenDetail = nil

        case .dramaRecommend:
            let tracked = actions?.canCollect == true ? actions!.collected : store.isCollected(card)
            let followText = actions.flatMap { $0.favoriteCount > 0 ? MediaFormat.compactCount($0.favoriteCount) : nil }
                ?? card.extra["followCount"]?.intValue.flatMap { $0 > 0 ? MediaFormat.compactCount($0) : nil }
                ?? ""
            let commentText = actions.map(ShortFeedCell.commentText).flatMap { $0.isEmpty ? nil : $0 } ?? card.commentCountText
            let activeQuality = (index == playingIndex ? pool.activeEngine?.state.session?.qualities.first(where: \.active)?.label : nil) ?? ""
            cell.configureDramaRecommend(
                card: card,
                tracked: tracked,
                followCountText: followText,
                commentText: commentText,
                isPaused: paused,
                elapsedSec: elapsed,
                isCleanScreen: isCleanScreen,
                isControlsHidden: isDramaControlsHidden,
                danmakuEnabled: store.settings.danmakuEnabled,
                qualityLabel: activeQuality,
                playbackSpeed: pool.playbackRate
            )

            cell.onToggleLike = { [weak self, weak cell] forcedLike in
                guard let self else { return }
                if forcedLike == true, self.isTracked(card) {
                    cell?.updateDramaTracked(true)
                    return
                }
                self.toggleCollect(card: card, tracking: true) { cell?.updateDramaTracked($0) }
            }
            cell.onOpenCreator = nil
            cell.onToggleFollow = nil
            cell.onToggleCollect = nil
            cell.onOpenEpisodes = { [weak self] in
                guard let self else { return }
                self.withDetail(for: card) { [weak self] detail in
                    guard let self else { return }
                    self.presentEpisodeSheet(for: card, detail: detail, activeEpisodeIndex: 0) { [weak self] pickedCard, pickedDetail, pickedEpisode in
                        guard let self else { return }
                        self.router.openDramaBinge(card: pickedCard, detail: pickedDetail ?? detail, episodeIndex: pickedEpisode, from: self)
                    }
                }
            }
            cell.onTapDramaBarPrimary = cell.onOpenEpisodes
            cell.onOpenDetail = { [weak self] in
                guard let self else { return }
                self.router.openDetail(for: card, from: self)
            }

        case .dramaBingeEpisode(_, let detail, let episode, let totalEpisodes, let routeQuality):
            let tracked = actions?.canCollect == true ? actions!.collected : store.isCollected(card)
            let followText = actions.flatMap { $0.favoriteCount > 0 ? MediaFormat.compactCount($0.favoriteCount) : nil }
                ?? card.extra["followCount"]?.intValue.flatMap { $0 > 0 ? MediaFormat.compactCount($0) : nil }
                ?? ""
            let commentText = actions.map(ShortFeedCell.commentText).flatMap { $0.isEmpty ? nil : $0 } ?? card.commentCountText
            let activeQuality = (index == playingIndex ? pool.activeEngine?.state.session?.qualities.first(where: \.active)?.label : nil) ?? routeQuality
            cell.configureDramaBinge(
                card: card,
                episode: episode,
                totalEpisodes: totalEpisodes,
                routeQuality: activeQuality,
                tracked: tracked,
                followCountText: followText,
                commentText: commentText,
                isPaused: paused,
                elapsedSec: elapsed,
                isCleanScreen: isCleanScreen,
                isControlsHidden: isDramaControlsHidden,
                danmakuEnabled: store.settings.danmakuEnabled,
                playbackSpeed: pool.playbackRate
            )

            cell.onToggleLike = { [weak self, weak cell] forcedLike in
                guard let self else { return }
                if forcedLike == true, self.isTracked(card) {
                    cell?.updateDramaTracked(true)
                    return
                }
                self.toggleCollect(card: card, tracking: true) { cell?.updateDramaTracked($0) }
            }
            cell.onOpenCreator = nil
            cell.onToggleFollow = nil
            cell.onToggleCollect = nil
            let openSheetAction: () -> Void = { [weak self] in
                guard let self else { return }
                self.presentEpisodeSheet(for: card, detail: detail, activeEpisodeIndex: episode.index) { [weak self] pickedCard, pickedDetail, pickedEpisode in
                    pickedCard.id == card.id ? self?.scrollToPage(pickedEpisode, animated: true) : self?.switchBingeSeason(card: pickedCard, detail: pickedDetail, episodeIndex: pickedEpisode)
                }
            }
            cell.onOpenEpisodes = openSheetAction
            cell.onTapDramaBarPrimary = openSheetAction
            cell.onOpenDetail = { [weak self] in
                guard let self else { return }
                self.router.openDetail(for: card, from: self)
            }
        }

        cell.onTogglePause = { [weak self, weak cell] nowPaused in
            guard let self, let cell,
                  let liveIndex = self.collectionView.indexPath(for: cell)?.item else { return }
            self.pausedByIndex[liveIndex] = nowPaused
            guard liveIndex == self.playingIndex else { return }
            nowPaused ? self.pool.activeEngine?.pause() : self.pool.activeEngine?.play()
        }
        cell.onToggleDramaControls = { [weak self] in
            self?.toggleDramaControlsVisibility(animated: true)
        }
        cell.onTapDramaDanmakuSettings = { [weak self] in
            self?.presentDanmakuSettings()
        }
        cell.onTapDramaQuality = { [weak self] anchor in
            self?.presentQualityPicker(keepPosition: true, from: anchor)
        }
        cell.onTapDramaSpeed = { [weak self] anchor in
            self?.presentSpeedPicker(from: anchor)
        }
        cell.onRetry = { [weak self, weak cell] in
            guard let self, let cell,
                  let liveIndex = self.collectionView.indexPath(for: cell)?.item,
                  liveIndex == self.playingIndex else { return }
            self.pool.activeEngine?.retry()
        }
        cell.onOpenComments = { [weak self] in
            guard let self else { return }
            switch page {
            case .dramaBingeEpisode(_, _, let episode, _, _):
                self.router.openComments(for: card, episode: episode, defaultToEpisode: true, from: self)
            case .dramaRecommend:
                let activeEp: EpisodeItem?
                if let session = self.pool.activeEngine?.state.session, session.card.id == card.id,
                   session.episodes.indices.contains(session.currentEpisodeIndex) {
                    activeEp = session.episodes[session.currentEpisodeIndex]
                } else if self.store.usesMockData {
                    activeEp = EpisodeItem(index: 0, id: "ep-0", title: "第1集", durationSec: max(card.durationSec, 60), isCurrent: true, badge: "")
                } else {
                    activeEp = nil
                }
                self.router.openComments(for: card, episode: activeEp, defaultToEpisode: false, from: self)
            case .shortVideo:
                self.router.openComments(for: card, from: self)
            }
        }
        cell.onShare = { [weak self] anchorView in
            self?.presentShareActions(page, from: anchorView)
        }
        cell.onToggleListen = { [weak self] in
            guard let title = Self.listenTitle(for: card) else { return }
            self?.toggleListening(title: title)
        }
        cell.onToggleDanmaku = { [weak self] in
            self?.toggleDanmaku()
        }
        cell.onLiveClose = { [weak self] in
            guard let self else { return }
            if self.embedded {
                self.toggleCleanScreen()
            } else {
                self.didTapBack()
            }
        }
        cell.onTapLiveQuality = { [weak self] anchor in
            self?.presentQualityPicker(keepPosition: false, from: anchor)
        }
        cell.onScrubStateChanged = { [weak self] scrubbing in
            guard let self else { return }
            self.isScrubbingActive = scrubbing
            self.collectionView.isScrollEnabled = !scrubbing
        }
        cell.onScrubSeek = { [weak self, weak cell] newSeconds, exact in
            guard let self, let cell,
                  let liveIndex = self.collectionView.indexPath(for: cell)?.item else { return }
            self.elapsedByIndex[liveIndex] = newSeconds
            if liveIndex == self.playingIndex {
                self.pool.activeEngine?.seek(to: Double(newSeconds), exact: exact)
            }
        }
        cell.onSpeedBoostChanged = { [weak self] active in
            self?.setSpeedBoost(active)
        }

        if let slotEngine = pool.engine(for: index) {
            cell.mountPlayer(slotEngine.videoView)
            if slotEngine.state.isReadyForDisplay {
                cell.setVideoReady(true, animated: false)
            }
            if index == playingIndex, !card.isLive {
                cell.mountDanmaku(danmakuEngine.overlay)
            }
        }
        return cell
    }

    func collectionView(_ collectionView: UICollectionView, willDisplay cell: UICollectionViewCell, forItemAt indexPath: IndexPath) {
        guard let feedCell = cell as? ShortFeedCell, pages.indices.contains(indexPath.item) else { return }
        let index = indexPath.item
        if let slotEngine = pool.engine(for: index) {
            feedCell.mountPlayer(slotEngine.videoView)
            if slotEngine.state.isReadyForDisplay {
                feedCell.setVideoReady(true, animated: false)
            }
            if index == playingIndex, !pages[index].card.isLive {
                feedCell.mountDanmaku(danmakuEngine.overlay)
            }
        }
    }

    private static let mockLiveChatMessages: [CoreDanmakuItem] = [
        CoreDanmakuItem(timeSec: 0, text: "刚进直播间，今天这背景墙换得真清爽", color: "#FFFFFF", mode: 1, size: 25, user: "治愈番茄酱", badge: "荣誉 8"),
        CoreDanmakuItem(timeSec: 0, text: "能不能说一句甘肃话，感觉好好玩", color: "#FFFFFF", mode: 1, size: 25, user: "2M", badge: "荣誉 7"),
        CoreDanmakuItem(timeSec: 0, text: "旁边这两杯现泡看着好有食欲", color: "#FFFFFF", mode: 1, size: 25, user: "伴江鸟", badge: ""),
        CoreDanmakuItem(timeSec: 0, text: "今天画质真清晰，原生硬解丝滑", color: "#FFFFFF", mode: 1, size: 25, user: "就是大星", badge: "粉丝团 16"),
        CoreDanmakuItem(timeSec: 0, text: "来了来了", color: "#FFFFFF", mode: 1, size: 25, user: "L", badge: "荣誉 7"),
    ]

    private func isTracked(_ card: MediaCard) -> Bool {
        if let actions = actionsById[card.id], actions.canCollect { return actions.collected }
        return store.isCollected(card)
    }

    /// Collect (or 追剧 when `tracking`) through the core when the session allows it, else the local library.
    private func toggleCollect(card: MediaCard, tracking: Bool, update: @escaping (Bool) -> Void) {
        let onText = tracking ? "已加入追剧" : "已加入收藏"
        let offText = tracking ? "已取消追剧" : "已取消收藏"
        let local = {
            let now = self.store.toggleCollection(card)
            update(now)
            ToastPresenter.show(now ? onText : offText, in: self)
        }
        guard actionsById[card.id]?.canCollect == true else {
            local()
            return
        }
        interact(.collect, card: card, fallback: local) { [weak self] state in
            update(state.collected)
            ToastPresenter.show(state.collected ? onText : offText, in: self)
        }
    }

    /// The card's episodes: the core's (episodes alone, #1148) when it is running, else the catalogue's.
    private func withDetail(for card: MediaCard, then present: @escaping (MediaDetailData) -> Void) {
        guard let repository = store.coreRepository else {
            present(store.repository.detail(for: card))
            return
        }
        Task { [weak self] in
            do {
                present(try await repository.playerDetail(for: card))
            } catch {
                guard let self else { return }
                ToastPresenter.show("选集加载失败：\(PlaybackEngine.message(for: error))", in: self)
            }
        }
    }

    func scrollViewWillBeginDragging(_ scrollView: UIScrollView) {
        guard scrollView === collectionView else { return }
        let h = collectionView.bounds.height
        if h > 0, !pages.isEmpty {
            dragStartPage = min(max(0, Int(round(scrollView.contentOffset.y / h))), pages.count - 1)
        } else {
            dragStartPage = currentIndex
        }
        selectionFeedback.prepare()
        for case let cell as ShortFeedCell in collectionView.visibleCells {
            cell.cancelPendingTap()
        }
    }

    func scrollViewDidScroll(_ scrollView: UIScrollView) {
        guard scrollView === collectionView, embedded, onRefreshRequested != nil, !isPullRefreshing else { return }
        guard currentIndex == 0 else {
            if !pullRefreshPill.isHidden {
                pullRefreshPill.alpha = 0
                pullRefreshPill.isHidden = true
            }
            return
        }
        let pullDistance = -scrollView.contentOffset.y
        if pullDistance > 8 {
            let progress = min(max((pullDistance - 8) / (pullRefreshThreshold - 8), 0), 1)
            pullRefreshPill.isHidden = false
            pullRefreshSpinner.isHidden = true
            pullRefreshIcon.isHidden = false
            pullRefreshPill.alpha = progress
            let ready = pullDistance >= pullRefreshThreshold
            pullRefreshLabel.text = ready ? "松开刷新推荐" : "下拉刷新推荐"
            pullRefreshIcon.transform = ready ? CGAffineTransform(rotationAngle: .pi) : .identity
            pullRefreshPill.transform = CGAffineTransform(translationX: 0, y: min(pullDistance * 0.25, 18))
            if ready && !pullRefreshThresholdCrossed {
                pullRefreshThresholdCrossed = true
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
            } else if !ready && pullRefreshThresholdCrossed {
                pullRefreshThresholdCrossed = false
            }
        } else if !pullRefreshPill.isHidden {
            pullRefreshThresholdCrossed = false
            pullRefreshPill.alpha = 0
            pullRefreshPill.isHidden = true
        }
    }

    func scrollViewWillEndDragging(
        _ scrollView: UIScrollView,
        withVelocity velocity: CGPoint,
        targetContentOffset: UnsafeMutablePointer<CGPoint>
    ) {
        guard scrollView === collectionView else { return }

        if embedded, onRefreshRequested != nil, currentIndex == 0, !isPullRefreshing,
           -scrollView.contentOffset.y >= pullRefreshThreshold {
            targetContentOffset.pointee = .zero
            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            beginPullToRefreshVisual()
            onRefreshRequested?()
            return
        }

        let pageHeight = collectionView.bounds.height
        guard pageHeight > 0, !pages.isEmpty else { return }

        let startOffset = CGFloat(dragStartPage) * pageHeight
        let delta = scrollView.contentOffset.y - startOffset
        let threshold = pageHeight * 0.28

        let targetPage: Int
        if velocity.y > 0.35 || delta > threshold {
            targetPage = min(dragStartPage + 1, pages.count - 1)
        } else if velocity.y < -0.35 || delta < -threshold {
            targetPage = max(dragStartPage - 1, 0)
        } else {
            targetPage = min(max(0, dragStartPage), pages.count - 1)
        }

        targetContentOffset.pointee = CGPoint(x: 0, y: CGFloat(targetPage) * pageHeight)

        // Activate 300ms early while deceleration animates for 0ms warm-pool handoff.
        if targetPage != currentIndex {
            selectionFeedback.selectionChanged()
            activatePage(targetPage)
        }
    }

    func scrollViewDidEndDecelerating(_ scrollView: UIScrollView) {
        guard scrollView === collectionView else { return }
        syncActivePage()
    }

    func scrollViewDidEndDragging(_ scrollView: UIScrollView, willDecelerate decelerate: Bool) {
        guard scrollView === collectionView else { return }
        if !decelerate {
            let h = collectionView.bounds.height
            if h > 0, !pages.isEmpty {
                let targetY = CGFloat(currentIndex) * h
                if abs(scrollView.contentOffset.y - targetY) > 1 {
                    collectionView.setContentOffset(CGPoint(x: 0, y: targetY), animated: true)
                }
            }
            syncActivePage()
        }
    }

    func scrollViewDidEndScrollingAnimation(_ scrollView: UIScrollView) {
        guard scrollView === collectionView else { return }
        syncActivePage()
    }

    private func syncActivePage() {
        let h = collectionView.bounds.height
        guard h > 0 else { return }
        let page = Int(round(collectionView.contentOffset.y / h))
        let clamped = min(max(0, page), max(0, pages.count - 1))
        if clamped != currentIndex {
            activatePage(clamped)
        }
    }
}

// MARK: - UIGestureRecognizerDelegate

extension ShortFeedViewController: UIGestureRecognizerDelegate {
    func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
        if isScrubbingActive { return false }

        if gestureRecognizer === pinchGesture {
            return true
        }

        if let dismissPan = modalDismissPanGesture, gestureRecognizer === dismissPan {
            guard !embedded, !isCleanScreen else { return false }
            let loc = dismissPan.location(in: view)
            guard !isPointInBottomScrubberZone(loc) else { return false }
            let v = dismissPan.velocity(in: view)
            return v.x > 0 && abs(v.x) > abs(v.y) * 1.2
        }

        if gestureRecognizer === creatorSwipePanGesture {
            let loc = creatorSwipePanGesture.location(in: view)
            guard !isPointInBottomScrubberZone(loc) else { return false }
            let v = creatorSwipePanGesture.velocity(in: view)
            guard abs(v.x) > 80 && abs(v.x) > abs(v.y) * 1.4 else { return false }
            guard let zone = Self.horizontalSwipeZone(
                startX: loc.x,
                viewWidth: view.bounds.width,
                velocityX: v.x,
                canSwitchChannel: canHandleChannelSwipe,
                canOpenCreator: currentCreatorCard != nil
            ) else {
                return false
            }
            activeHorizontalSwipeZone = zone
            return true
        }

        return true
    }

    func gestureRecognizer(
        _ gestureRecognizer: UIGestureRecognizer,
        shouldRecognizeSimultaneouslyWith otherGestureRecognizer: UIGestureRecognizer
    ) -> Bool {
        false
    }
}

// MARK: - Full-Screen Vertical Swipe Cell

@MainActor
private final class ShortFeedCell: UICollectionViewCell {
    static let reuseId = "ShortFeedCell"

    var onTogglePause: ((Bool) -> Void)?
    var onToggleDramaControls: (() -> Void)?
    var onTapDramaDanmakuSettings: (() -> Void)?
    var onTapDramaQuality: ((UIView) -> Void)?
    var onTapDramaSpeed: ((UIView) -> Void)?
    var onToggleLike: ((Bool?) -> Void)?
    var onOpenCreator: (() -> Void)?
    var onToggleFollow: (() -> Void)?
    var onOpenComments: (() -> Void)?
    var onToggleCollect: (() -> Void)?
    var onOpenEpisodes: (() -> Void)?
    var onTapDramaBarPrimary: (() -> Void)?
    var onOpenDetail: (() -> Void)?
    var onShare: ((UIView) -> Void)?
    var onToggleListen: (() -> Void)?
    var onToggleDanmaku: (() -> Void)?
    var onLiveClose: (() -> Void)?
    var onTapLiveQuality: ((UIView) -> Void)?
    var onScrubStateChanged: ((Bool) -> Void)?
    var onScrubSeek: ((Int, Bool) -> Void)?
    var onSpeedBoostChanged: ((Bool) -> Void)?
    var onRetry: (() -> Void)?

    // Stage
    private let stageArtwork = MediaArtworkView()
    /// Holds the feed's `PlayerVideoView` while this cell is the page being watched.
    private let playerHost = UIView()
    private let danmakuHost = UIView()
    private let bufferingSpinner = UIActivityIndicatorView(style: .large)
    private let errorStack = UIStackView()
    private let errorLabel = UILabel()
    private let ambientPulseView = UIView()
    private let topVignette = CAGradientLayer()
    private let bottomVignette = CAGradientLayer()
    private let pauseIndicator = UIImageView()

    // Bilingual subtitle overlay (TikTok)
    private let subtitleContainer = UIView()
    private let subtitleZhLabel = UILabel()
    private let subtitleEnLabel = UILabel()

    // Overlay container (faded in Clean-Screen mode)
    private let overlayContainer = ShortFeedPassThroughView()

    // Right vertical borderless action rail
    private let rightRail = UIStackView()
    private let avatarContainer = UIView()
    private let avatarButton = UIControl()
    private let avatarView = AvatarBadgeView()
    private let followDotButton = UIButton(type: .system)

    private let likeItemStack = UIStackView()
    private let likeButton = ShortRailActionButton(type: .system)
    private let likeCountLabel = UILabel()

    private let commentItemStack = UIStackView()
    private let commentButton = ShortRailActionButton(type: .system)
    private let commentCountLabel = UILabel()

    private let collectItemStack = UIStackView()
    private let collectButton = ShortRailActionButton(type: .system)
    private let collectCountLabel = UILabel()

    private let episodesItemStack = UIStackView()
    private let episodesButton = ShortRailActionButton(type: .system)
    private let episodesLabel = UILabel()

    private let shareItemStack = UIStackView()
    private let shareButton = ShortRailActionButton(type: .system)
    private let shareCountLabel = UILabel()

    private let listenItemStack = UIStackView()
    private let listenButton = ShortRailActionButton(type: .system)
    private let listenLabel = UILabel()
    /// Over the cover while the feed listens: the picture gives way, the sound goes on.
    private let listeningBadge = UIVisualEffectView(effect: UIBlurEffect(style: .systemUltraThinMaterialDark))
    private let listeningBadgeLabel = UILabel()
    private var isListening = false
    private var isVideoReady = false

    // Bottom-left metadata
    private let metaStack = UIStackView()
    private let danmakuToggleButton = UIButton(type: .custom)
    private let authorButton = UIButton(type: .system)
    private let dramaBadgePill = UIView()
    private let dramaBadgeDot = UIView()
    private let dramaBadgeLabel = UILabel()
    private let dramaTitleLabel = UILabel()
    private let captionLabel = UILabel()
    private let captionExpandButton = UIButton(type: .custom)
    private let audioMetaLabel = UILabel()

    // Bottom compact quick-action drama control bar (#1304: play/pause, danmaku, settings, quality, speed, episodes)
    private let dramaBar = UIView()
    private let dramaControlsStack = UIStackView()
    private let dramaPlayPauseButton = UIButton(type: .system)
    private let dramaDanmakuToggleButton = UIButton(type: .system)
    private let dramaDanmakuSettingsButton = UIButton(type: .system)
    private let dramaQualityButton = UIButton(type: .system)
    private let dramaSpeedButton = UIButton(type: .system)
    private let dramaBarPrimaryButton = UIButton(type: .system)

    // Bottom hairline scrubber + drag-only centered clock pill
    private let scrubberContainer = ShortFeedScrubberContainerView()
    private let hairlineScrubber = HairlineScrubberView()
    private let scrubClockPill = UIView()
    private let timeLabel = UILabel()

    // Dedicated Douyin Vertical Live Room Overlay
    private let liveOverlayContainer = ShortFeedPassThroughView()
    private let liveTopBar = ShortFeedPassThroughView()
    private let liveStreamerPill = UIView()
    private let liveAvatarButton = UIControl()
    private let liveAvatarView = AvatarBadgeView()
    private let liveNameLabel = UILabel()
    private let liveSubLabel = UILabel()
    private let liveFollowButton = UIButton(type: .custom)
    private let liveViewerPill = UIView()
    private let liveViewerLabel = UILabel()
    private let liveCloseButton = UIButton(type: .system)
    private let liveChatStreamView = LiveChatStreamView()
    private let liveBottomBar = ShortFeedPassThroughView()
    private let liveTitleQualityButton = UIButton(type: .custom)
    private let liveDanmakuCircleButton = UIButton(type: .custom)
    private let liveShareCircleButton = UIButton(type: .system)

    // Dynamic layout constraints
    private var danmakuTopConstraint: NSLayoutConstraint!
    private var scrubberBottomConstraint: NSLayoutConstraint!
    private var scrubberLeadingConstraint: NSLayoutConstraint!
    private var scrubberTrailingConstraint: NSLayoutConstraint!
    private var dramaBarLeadingConstraint: NSLayoutConstraint!
    private var dramaBarTrailingConstraint: NSLayoutConstraint!
    private var metaLeadingConstraint: NSLayoutConstraint!
    private var railTrailingConstraint: NSLayoutConstraint!
    private var metaBottomToScrubber: NSLayoutConstraint!
    private var metaBottomToDramaBar: NSLayoutConstraint!
    private var railBottomToScrubber: NSLayoutConstraint!
    private var railBottomToDramaBar: NSLayoutConstraint!
    private var liveTopBarTopConstraint: NSLayoutConstraint!
    private var liveBottomBarBottomConstraint: NSLayoutConstraint!

    private var isPaused = false
    private var isLiveRoomMode = false
    private var isDramaMode = false
    private var isControlsHidden = false
    private var isDanmakuOn = true
    private var collectCountBaseText = ""
    private var shareCountBaseText = ""
    private var dramaFollowCountText = ""
    private var isCaptionExpanded = false
    private var canExpandCaption = false
    private var collapsedCaptionLines = 2
    private var isScrubbing = false
    private var currentElapsedSec: Int = 0
    private var scrubStartSec: Int = 0
    private var lastLiveScrubSec: Int = -1
    private var totalDurationSec: Int = 60
    private var currentAccent: UIColor = Theme.accent(for: .douyin)
    private var lastBurstTapTime: CFTimeInterval = 0
    private var pendingSingleTapTask: Task<Void, Never>?

    private static let textShadow: NSShadow = {
        let shadow = NSShadow()
        shadow.shadowColor = UIColor.black.withAlphaComponent(0.55)
        shadow.shadowBlurRadius = 3
        shadow.shadowOffset = CGSize(width: 0, height: 1)
        return shadow
    }()

    override init(frame: CGRect) {
        super.init(frame: frame)
        setup()
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let w = contentView.bounds.width
        let h = contentView.bounds.height
        topVignette.frame = CGRect(x: 0, y: 0, width: w, height: h * 0.22)
        bottomVignette.frame = CGRect(x: 0, y: h * 0.48, width: w, height: h * 0.52)
    }

    override func prepareForReuse() {
        super.prepareForReuse()
        cancelPendingTap()
        lastBurstTapTime = 0
        if isScrubbing {
            isScrubbing = false
            onScrubStateChanged?(false)
        }
        isCaptionExpanded = false
        canExpandCaption = false
        isLiveRoomMode = false
        isDramaMode = false
        isControlsHidden = false
        isListening = false
        currentElapsedSec = 0
        captionLabel.numberOfLines = 2
        captionExpandButton.isHidden = true
        ambientPulseView.layer.removeAllAnimations()
        ambientPulseView.isHidden = true
        playerHost.subviews.forEach { $0.removeFromSuperview() }
        danmakuHost.subviews.forEach { $0.removeFromSuperview() }
        liveChatStreamView.clear()
        setVideoReady(false, animated: false)
        setBuffering(false)
        showError(nil)
        showSubtitle(primary: nil, secondary: nil)
    }

    func cancelPendingTap() {
        pendingSingleTapTask?.cancel()
        pendingSingleTapTask = nil
    }

    // MARK: - Player

    func mountPlayer(_ videoView: UIView) {
        guard videoView.superview !== playerHost else { return }
        playerHost.subviews.forEach { $0.removeFromSuperview() }
        videoView.removeFromSuperview()
        videoView.frame = playerHost.bounds
        videoView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        playerHost.addSubview(videoView)
    }

    func mountDanmaku(_ overlayView: UIView) {
        guard overlayView.superview !== danmakuHost else { return }
        overlayView.removeFromSuperview()
        overlayView.frame = danmakuHost.bounds
        overlayView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        danmakuHost.addSubview(overlayView)
    }

    /// The cover stays up until the first video frame is on screen, and while the feed listens.
    func setVideoReady(_ ready: Bool, animated: Bool = true) {
        isVideoReady = ready
        let coverAlpha: CGFloat = ready && !playerHost.subviews.isEmpty && !isListening ? 0 : 1
        guard stageArtwork.alpha != coverAlpha else { return }
        if animated {
            UIView.animate(withDuration: 0.2) {
                self.stageArtwork.alpha = coverAlpha
                self.ambientPulseView.alpha = coverAlpha
            }
        } else {
            stageArtwork.alpha = coverAlpha
            ambientPulseView.alpha = coverAlpha
        }
    }

    func setBuffering(_ buffering: Bool) {
        buffering ? bufferingSpinner.startAnimating() : bufferingSpinner.stopAnimating()
    }

    func showError(_ message: String?) {
        errorStack.isHidden = message == nil
        errorLabel.text = message
    }

    /// Mirrors the player's state when it pauses or resumes on its own.
    func setPaused(_ paused: Bool) {
        guard paused != isPaused else { return }
        isPaused = paused
        updatePauseVisual(animated: true)
    }

    func showSubtitle(primary: String?, secondary: String?) {
        subtitleContainer.isHidden = primary == nil
        subtitleZhLabel.text = primary
        subtitleEnLabel.text = secondary
        subtitleEnLabel.isHidden = secondary == nil
    }

    @objc private func didTapRetry() {
        onRetry?()
    }

    // MARK: - Setup

    private func setup() {
        contentView.backgroundColor = .black

        stageArtwork.applyContinuousCorners(0)
        stageArtwork.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(stageArtwork)

        playerHost.isUserInteractionEnabled = false
        playerHost.frame = contentView.bounds
        playerHost.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        contentView.insertSubview(playerHost, belowSubview: stageArtwork)

        let badgeIcon = UIImageView(image: UIImage(systemName: "headphones", withConfiguration: UIImage.SymbolConfiguration(pointSize: 15, weight: .semibold)))
        badgeIcon.tintColor = .white
        listeningBadgeLabel.font = .systemFont(ofSize: 14, weight: .semibold)
        listeningBadgeLabel.textColor = .white
        let badgeStack = UIStackView(arrangedSubviews: [badgeIcon, listeningBadgeLabel])
        badgeStack.spacing = 6
        badgeStack.alignment = .center
        badgeStack.translatesAutoresizingMaskIntoConstraints = false
        listeningBadge.contentView.addSubview(badgeStack)
        listeningBadge.layer.cornerRadius = 18
        listeningBadge.clipsToBounds = true
        listeningBadge.isHidden = true
        listeningBadge.isUserInteractionEnabled = false
        listeningBadge.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(listeningBadge)
        NSLayoutConstraint.activate([
            badgeStack.leadingAnchor.constraint(equalTo: listeningBadge.contentView.leadingAnchor, constant: 14),
            badgeStack.trailingAnchor.constraint(equalTo: listeningBadge.contentView.trailingAnchor, constant: -14),
            badgeStack.centerYAnchor.constraint(equalTo: listeningBadge.contentView.centerYAnchor),
            listeningBadge.heightAnchor.constraint(equalToConstant: 36),
            listeningBadge.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            listeningBadge.centerYAnchor.constraint(equalTo: contentView.centerYAnchor, constant: 64),
        ])

        bufferingSpinner.color = UIColor(white: 1, alpha: 0.85)
        bufferingSpinner.hidesWhenStopped = true
        bufferingSpinner.translatesAutoresizingMaskIntoConstraints = false

        errorLabel.font = .systemFont(ofSize: 14, weight: .medium)
        errorLabel.textColor = .white
        errorLabel.textAlignment = .center
        errorLabel.numberOfLines = 3
        var retryConfig = UIButton.Configuration.filled()
        retryConfig.baseBackgroundColor = UIColor(white: 1, alpha: 0.18)
        retryConfig.baseForegroundColor = .white
        retryConfig.cornerStyle = .capsule
        retryConfig.title = "重试"
        let retryButton = UIButton(configuration: retryConfig)
        retryButton.addTarget(self, action: #selector(didTapRetry), for: .touchUpInside)
        errorStack.axis = .vertical
        errorStack.alignment = .center
        errorStack.spacing = 12
        errorStack.isHidden = true
        errorStack.addArrangedSubview(errorLabel)
        errorStack.addArrangedSubview(retryButton)
        errorStack.translatesAutoresizingMaskIntoConstraints = false

        ambientPulseView.isUserInteractionEnabled = false
        ambientPulseView.backgroundColor = UIColor(white: 1.0, alpha: 0.035)
        ambientPulseView.layer.cornerRadius = 150
        ambientPulseView.isHidden = true
        ambientPulseView.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(ambientPulseView)

        topVignette.colors = [
            UIColor(white: 0, alpha: 0.44).cgColor,
            UIColor.clear.cgColor,
        ]
        topVignette.locations = [0.0, 1.0]
        contentView.layer.addSublayer(topVignette)

        bottomVignette.colors = [
            UIColor.clear.cgColor,
            UIColor(white: 0, alpha: 0.28).cgColor,
            UIColor(white: 0, alpha: 0.84).cgColor,
        ]
        bottomVignette.locations = [0.0, 0.50, 1.0]
        contentView.layer.addSublayer(bottomVignette)

        let tapSurface = UIView()
        tapSurface.backgroundColor = .clear
        tapSurface.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(tapSurface)

        let stageTap = UITapGestureRecognizer(target: self, action: #selector(handleStageTap(_:)))
        let stageLongPress = UILongPressGestureRecognizer(target: self, action: #selector(handleStageLongPress(_:)))
        stageLongPress.minimumPressDuration = 0.3
        tapSurface.addGestureRecognizer(stageTap)
        tapSurface.addGestureRecognizer(stageLongPress)

        pauseIndicator.image = ShortFeedRailGlyphs.playIndicator
        pauseIndicator.alpha = 0
        pauseIndicator.isUserInteractionEnabled = false
        pauseIndicator.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(pauseIndicator)
        contentView.addSubview(bufferingSpinner)

        // Bilingual subtitle overlay (TikTok)
        subtitleContainer.backgroundColor = UIColor(white: 0.0, alpha: 0.48)
        subtitleContainer.applyContinuousCorners(9)
        subtitleContainer.isUserInteractionEnabled = false
        subtitleContainer.isHidden = true
        subtitleContainer.translatesAutoresizingMaskIntoConstraints = false

        subtitleZhLabel.font = .systemFont(ofSize: 13.5, weight: .semibold)
        subtitleZhLabel.textColor = .white
        subtitleZhLabel.textAlignment = .center
        subtitleZhLabel.numberOfLines = 1

        subtitleEnLabel.font = .systemFont(ofSize: 11.5, weight: .medium)
        subtitleEnLabel.textColor = UIColor(white: 1.0, alpha: 0.78)
        subtitleEnLabel.textAlignment = .center
        subtitleEnLabel.numberOfLines = 1

        let subStack = UIStackView(arrangedSubviews: [subtitleZhLabel, subtitleEnLabel])
        subStack.axis = .vertical
        subStack.spacing = 2
        subStack.translatesAutoresizingMaskIntoConstraints = false
        subtitleContainer.addSubview(subStack)
        contentView.addSubview(subtitleContainer)

        overlayContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(overlayContainer)

        danmakuHost.isUserInteractionEnabled = false
        danmakuHost.clipsToBounds = true
        danmakuHost.translatesAutoresizingMaskIntoConstraints = false
        contentView.insertSubview(danmakuHost, belowSubview: overlayContainer)

        liveOverlayContainer.isHidden = true
        liveOverlayContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(liveOverlayContainer)
        contentView.addSubview(errorStack)

        setupScrubber()
        setupDramaBar()
        setupRightRail()
        setupBottomMeta()
        setupLiveOverlay()

        danmakuTopConstraint = danmakuHost.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 102)

        NSLayoutConstraint.activate([
            stageArtwork.topAnchor.constraint(equalTo: contentView.topAnchor),
            stageArtwork.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            stageArtwork.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            stageArtwork.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            danmakuTopConstraint,
            danmakuHost.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            danmakuHost.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            danmakuHost.heightAnchor.constraint(equalToConstant: 148),

            ambientPulseView.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            ambientPulseView.centerYAnchor.constraint(equalTo: contentView.centerYAnchor, constant: -36),
            ambientPulseView.widthAnchor.constraint(equalToConstant: 300),
            ambientPulseView.heightAnchor.constraint(equalToConstant: 300),

            tapSurface.topAnchor.constraint(equalTo: contentView.topAnchor),
            tapSurface.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            tapSurface.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            tapSurface.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            pauseIndicator.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            pauseIndicator.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),

            bufferingSpinner.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            bufferingSpinner.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),

            errorStack.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            errorStack.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),
            errorStack.leadingAnchor.constraint(greaterThanOrEqualTo: contentView.leadingAnchor, constant: 40),
            errorStack.trailingAnchor.constraint(lessThanOrEqualTo: contentView.trailingAnchor, constant: -40),

            subStack.topAnchor.constraint(equalTo: subtitleContainer.topAnchor, constant: 6),
            subStack.bottomAnchor.constraint(equalTo: subtitleContainer.bottomAnchor, constant: -6),
            subStack.leadingAnchor.constraint(equalTo: subtitleContainer.leadingAnchor, constant: 12),
            subStack.trailingAnchor.constraint(equalTo: subtitleContainer.trailingAnchor, constant: -12),

            subtitleContainer.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            subtitleContainer.leadingAnchor.constraint(greaterThanOrEqualTo: contentView.leadingAnchor, constant: 24),
            subtitleContainer.trailingAnchor.constraint(lessThanOrEqualTo: contentView.trailingAnchor, constant: -24),
            subtitleContainer.bottomAnchor.constraint(equalTo: metaStack.topAnchor, constant: -20),

            overlayContainer.topAnchor.constraint(equalTo: contentView.topAnchor),
            overlayContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            overlayContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            overlayContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            liveOverlayContainer.topAnchor.constraint(equalTo: contentView.topAnchor),
            liveOverlayContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            liveOverlayContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            liveOverlayContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),
        ])
    }

    private func setupScrubber() {
        scrubberContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(scrubberContainer)

        hairlineScrubber.translatesAutoresizingMaskIntoConstraints = false
        hairlineScrubber.onBeginScrub = { [weak self] in
            guard let self else { return }
            self.cancelPendingTap()
            self.isScrubbing = true
            self.scrubStartSec = self.currentElapsedSec
            self.lastLiveScrubSec = self.currentElapsedSec
            self.onScrubStateChanged?(true)
            UISelectionFeedbackGenerator().selectionChanged()
            self.updateScrubClockLabel(targetSec: self.currentElapsedSec, deltaSec: 0)
            UIView.animate(withDuration: 0.16) { self.scrubClockPill.alpha = 1 }
        }
        hairlineScrubber.onValueChanged = { [weak self] fraction in
            guard let self else { return }
            let sec = Int(round(CGFloat(self.totalDurationSec) * fraction))
            self.updateScrubClockLabel(targetSec: sec, deltaSec: sec - self.scrubStartSec)
            if sec != self.lastLiveScrubSec {
                self.lastLiveScrubSec = sec
                self.onScrubSeek?(sec, false)
            }
        }
        hairlineScrubber.onEndScrub = { [weak self] fraction in
            guard let self else { return }
            self.isScrubbing = false
            self.onScrubStateChanged?(false)
            UIView.animate(withDuration: 0.18) { self.scrubClockPill.alpha = 0 }
            let sec = Int(round(CGFloat(self.totalDurationSec) * fraction))
            self.currentElapsedSec = sec
            self.lastLiveScrubSec = -1
            self.onScrubSeek?(sec, true)
        }

        scrubClockPill.backgroundColor = UIColor.black.withAlphaComponent(0.66)
        scrubClockPill.layer.cornerRadius = 16
        scrubClockPill.layer.cornerCurve = .continuous
        scrubClockPill.alpha = 0
        scrubClockPill.isUserInteractionEnabled = false
        scrubClockPill.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(scrubClockPill)

        timeLabel.font = Theme.Font.tabularMeta(size: 16, weight: .semibold)
        timeLabel.textColor = .white
        timeLabel.translatesAutoresizingMaskIntoConstraints = false
        scrubClockPill.addSubview(timeLabel)

        scrubberContainer.addSubview(hairlineScrubber)

        scrubberLeadingConstraint = scrubberContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 14)
        scrubberTrailingConstraint = scrubberContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -14)
        scrubberBottomConstraint = scrubberContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -2)

        NSLayoutConstraint.activate([
            scrubberLeadingConstraint,
            scrubberTrailingConstraint,
            scrubberBottomConstraint,
            scrubberContainer.heightAnchor.constraint(equalToConstant: 18),

            hairlineScrubber.leadingAnchor.constraint(equalTo: scrubberContainer.leadingAnchor),
            hairlineScrubber.trailingAnchor.constraint(equalTo: scrubberContainer.trailingAnchor),
            hairlineScrubber.topAnchor.constraint(equalTo: scrubberContainer.topAnchor),
            hairlineScrubber.bottomAnchor.constraint(equalTo: scrubberContainer.bottomAnchor),

            timeLabel.topAnchor.constraint(equalTo: scrubClockPill.topAnchor, constant: 7),
            timeLabel.bottomAnchor.constraint(equalTo: scrubClockPill.bottomAnchor, constant: -7),
            timeLabel.leadingAnchor.constraint(equalTo: scrubClockPill.leadingAnchor, constant: 14),
            timeLabel.trailingAnchor.constraint(equalTo: scrubClockPill.trailingAnchor, constant: -14),
            scrubClockPill.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            scrubClockPill.bottomAnchor.constraint(equalTo: scrubberContainer.topAnchor, constant: -16),
        ])
    }

    private func setupDramaBar() {
        dramaBar.backgroundColor = UIColor(white: 0.06, alpha: 0.58)
        dramaBar.applyContinuousCorners(12)
        dramaBar.layer.borderWidth = 1.0 / max(traitCollection.displayScale, 1)
        dramaBar.layer.borderColor = UIColor(white: 1.0, alpha: 0.14).cgColor
        dramaBar.isHidden = true
        dramaBar.accessibilityIdentifier = "shortFeed.dramaControlBar"
        dramaBar.translatesAutoresizingMaskIntoConstraints = false
        overlayContainer.addSubview(dramaBar)

        func configureCompactTextButton(_ button: UIButton, title: String, accessibilityId: String, accessibilityLabel: String) {
            var config = UIButton.Configuration.plain()
            config.baseForegroundColor = .white
            config.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 6, bottom: 0, trailing: 6)
            config.attributedTitle = AttributedString(
                title,
                attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 12, weight: .semibold)])
            )
            button.configuration = config
            button.titleLabel?.lineBreakMode = .byTruncatingTail
            button.setContentHuggingPriority(.required, for: .horizontal)
            button.setContentCompressionResistancePriority(.required, for: .horizontal)
            button.accessibilityIdentifier = accessibilityId
            button.accessibilityLabel = accessibilityLabel
            button.translatesAutoresizingMaskIntoConstraints = false
        }

        func configureCompactIconButton(_ button: UIButton, systemName: String, size: CGFloat, accessibilityId: String, accessibilityLabel: String) {
            var config = UIButton.Configuration.plain()
            config.baseForegroundColor = .white
            config.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 5, bottom: 0, trailing: 5)
            config.image = UIImage(
                systemName: systemName,
                withConfiguration: UIImage.SymbolConfiguration(pointSize: size, weight: .semibold)
            )
            button.configuration = config
            button.setContentHuggingPriority(.required, for: .horizontal)
            button.setContentCompressionResistancePriority(.required, for: .horizontal)
            button.accessibilityIdentifier = accessibilityId
            button.accessibilityLabel = accessibilityLabel
            button.translatesAutoresizingMaskIntoConstraints = false
        }

        configureCompactIconButton(
            dramaPlayPauseButton,
            systemName: "pause.fill",
            size: 14,
            accessibilityId: "shortFeed.dramaPlayPause",
            accessibilityLabel: "暂停"
        )
        dramaPlayPauseButton.addTarget(self, action: #selector(didTapDramaPlayPause), for: .touchUpInside)

        configureCompactTextButton(
            dramaDanmakuToggleButton,
            title: "弹",
            accessibilityId: "shortFeed.dramaDanmakuToggle",
            accessibilityLabel: "关闭弹幕"
        )
        dramaDanmakuToggleButton.addTarget(self, action: #selector(didTapDanmakuToggle), for: .touchUpInside)

        configureCompactIconButton(
            dramaDanmakuSettingsButton,
            systemName: "slider.horizontal.3",
            size: 13.5,
            accessibilityId: "shortFeed.dramaDanmakuSettings",
            accessibilityLabel: "弹幕设置"
        )
        dramaDanmakuSettingsButton.addTarget(self, action: #selector(didTapDramaDanmakuSettings), for: .touchUpInside)

        configureCompactTextButton(
            dramaQualityButton,
            title: "清晰度",
            accessibilityId: "shortFeed.dramaQuality",
            accessibilityLabel: "清晰度"
        )
        dramaQualityButton.setContentCompressionResistancePriority(.defaultHigh, for: .horizontal)
        dramaQualityButton.addTarget(self, action: #selector(didTapDramaQuality), for: .touchUpInside)

        configureCompactTextButton(
            dramaSpeedButton,
            title: "倍速",
            accessibilityId: "shortFeed.dramaSpeed",
            accessibilityLabel: "倍速"
        )
        dramaSpeedButton.addTarget(self, action: #selector(didTapDramaSpeed), for: .touchUpInside)

        configureCompactTextButton(
            dramaBarPrimaryButton,
            title: "选集",
            accessibilityId: "shortFeed.dramaEpisodes",
            accessibilityLabel: "选集"
        )
        dramaBarPrimaryButton.addTarget(self, action: #selector(didTapDramaBarPrimary), for: .touchUpInside)

        let spacer = UIView()
        spacer.isUserInteractionEnabled = false
        spacer.setContentHuggingPriority(.defaultLow, for: .horizontal)
        spacer.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)

        dramaControlsStack.axis = .horizontal
        dramaControlsStack.alignment = .center
        dramaControlsStack.distribution = .fill
        dramaControlsStack.spacing = 2
        dramaControlsStack.translatesAutoresizingMaskIntoConstraints = false
        dramaControlsStack.addArrangedSubview(dramaPlayPauseButton)
        dramaControlsStack.addArrangedSubview(spacer)
        dramaControlsStack.addArrangedSubview(dramaDanmakuToggleButton)
        dramaControlsStack.addArrangedSubview(dramaDanmakuSettingsButton)
        dramaControlsStack.addArrangedSubview(dramaQualityButton)
        dramaControlsStack.addArrangedSubview(dramaSpeedButton)
        dramaControlsStack.addArrangedSubview(dramaBarPrimaryButton)
        dramaBar.addSubview(dramaControlsStack)

        dramaBarLeadingConstraint = dramaBar.leadingAnchor.constraint(equalTo: overlayContainer.leadingAnchor, constant: 14)
        dramaBarTrailingConstraint = dramaBar.trailingAnchor.constraint(equalTo: overlayContainer.trailingAnchor, constant: -14)

        NSLayoutConstraint.activate([
            dramaBarLeadingConstraint,
            dramaBarTrailingConstraint,
            dramaBar.bottomAnchor.constraint(equalTo: scrubberContainer.topAnchor, constant: -6),
            dramaBar.heightAnchor.constraint(equalToConstant: 40),

            dramaControlsStack.leadingAnchor.constraint(equalTo: dramaBar.leadingAnchor, constant: 6),
            dramaControlsStack.trailingAnchor.constraint(equalTo: dramaBar.trailingAnchor, constant: -6),
            dramaControlsStack.topAnchor.constraint(equalTo: dramaBar.topAnchor),
            dramaControlsStack.bottomAnchor.constraint(equalTo: dramaBar.bottomAnchor),

            dramaPlayPauseButton.widthAnchor.constraint(greaterThanOrEqualToConstant: 32),
            dramaPlayPauseButton.heightAnchor.constraint(equalToConstant: 36),
            dramaDanmakuToggleButton.widthAnchor.constraint(greaterThanOrEqualToConstant: 30),
            dramaDanmakuToggleButton.heightAnchor.constraint(equalToConstant: 36),
            dramaDanmakuSettingsButton.widthAnchor.constraint(greaterThanOrEqualToConstant: 30),
            dramaDanmakuSettingsButton.heightAnchor.constraint(equalToConstant: 36),
            dramaQualityButton.heightAnchor.constraint(equalToConstant: 36),
            dramaSpeedButton.heightAnchor.constraint(equalToConstant: 36),
            dramaBarPrimaryButton.heightAnchor.constraint(equalToConstant: 36),
        ])
    }

    private func setupRightRail() {
        rightRail.axis = .vertical
        rightRail.alignment = .center
        rightRail.spacing = 14
        rightRail.translatesAutoresizingMaskIntoConstraints = false
        overlayContainer.addSubview(rightRail)

        // Avatar 48x48 + crimson follow dot (shortVideo only), matching Douyin's 3:2 ratio against 32pt rail glyphs
        avatarContainer.translatesAutoresizingMaskIntoConstraints = false
        avatarButton.translatesAutoresizingMaskIntoConstraints = false
        avatarButton.addTarget(self, action: #selector(didTapAvatar), for: .touchUpInside)

        avatarView.isUserInteractionEnabled = false
        avatarView.layer.borderWidth = 2.0
        avatarView.layer.borderColor = UIColor.white.cgColor
        avatarView.translatesAutoresizingMaskIntoConstraints = false
        avatarButton.addSubview(avatarView)
        avatarButton.layer.shadowColor = UIColor.black.cgColor
        avatarButton.layer.shadowOpacity = 0.34
        avatarButton.layer.shadowRadius = 4
        avatarButton.layer.shadowOffset = CGSize(width: 0, height: 1.5)
        avatarButton.layer.shadowPath = UIBezierPath(ovalIn: CGRect(x: 0, y: 0, width: 48, height: 48)).cgPath

        followDotButton.translatesAutoresizingMaskIntoConstraints = false
        followDotButton.layer.cornerRadius = 10.5
        followDotButton.layer.borderWidth = 1.5
        followDotButton.layer.borderColor = UIColor.white.cgColor
        followDotButton.clipsToBounds = true
        followDotButton.tintColor = .white
        followDotButton.addTarget(self, action: #selector(didTapFollowDot), for: .touchUpInside)

        avatarContainer.addSubview(avatarButton)
        avatarContainer.addSubview(followDotButton)

        NSLayoutConstraint.activate([
            avatarContainer.widthAnchor.constraint(equalToConstant: 52),
            avatarContainer.heightAnchor.constraint(equalToConstant: 58),

            avatarButton.topAnchor.constraint(equalTo: avatarContainer.topAnchor),
            avatarButton.centerXAnchor.constraint(equalTo: avatarContainer.centerXAnchor),
            avatarButton.widthAnchor.constraint(equalToConstant: 48),
            avatarButton.heightAnchor.constraint(equalToConstant: 48),

            avatarView.topAnchor.constraint(equalTo: avatarButton.topAnchor),
            avatarView.leadingAnchor.constraint(equalTo: avatarButton.leadingAnchor),
            avatarView.trailingAnchor.constraint(equalTo: avatarButton.trailingAnchor),
            avatarView.bottomAnchor.constraint(equalTo: avatarButton.bottomAnchor),

            followDotButton.centerXAnchor.constraint(equalTo: avatarContainer.centerXAnchor),
            followDotButton.bottomAnchor.constraint(equalTo: avatarContainer.bottomAnchor),
            followDotButton.widthAnchor.constraint(equalToConstant: 21),
            followDotButton.heightAnchor.constraint(equalToConstant: 21),
        ])

        configureBorderlessRailItem(stack: likeItemStack, button: likeButton, image: ShortFeedRailGlyphs.heartNormal, countLabel: likeCountLabel, action: #selector(didTapLike))
        configureBorderlessRailItem(stack: commentItemStack, button: commentButton, image: ShortFeedRailGlyphs.comment, countLabel: commentCountLabel, action: #selector(didTapComment))
        configureBorderlessRailItem(stack: collectItemStack, button: collectButton, image: ShortFeedRailGlyphs.starNormal, countLabel: collectCountLabel, action: #selector(didTapCollect))
        configureBorderlessRailItem(stack: episodesItemStack, button: episodesButton, image: ShortFeedRailGlyphs.episodes, countLabel: episodesLabel, action: #selector(didTapEpisodes))
        configureBorderlessRailItem(stack: shareItemStack, button: shareButton, image: ShortFeedRailGlyphs.share, countLabel: shareCountLabel, action: #selector(didTapShare))

        // Official Douyin circular translucent dark "听抖音" badge
        var listenConfig = UIButton.Configuration.plain()
        listenConfig.baseForegroundColor = UIColor(white: 1.0, alpha: 0.96)
        listenConfig.contentInsets = .zero
        listenConfig.image = UIImage(systemName: "headphones", withConfiguration: UIImage.SymbolConfiguration(pointSize: 17, weight: .semibold))
        listenButton.configuration = listenConfig
        listenButton.backgroundColor = UIColor.black.withAlphaComponent(0.38)
        listenButton.layer.cornerRadius = 18
        listenButton.layer.borderWidth = 1.5
        listenButton.layer.borderColor = UIColor.white.withAlphaComponent(0.28).cgColor
        listenButton.clipsToBounds = true
        listenButton.translatesAutoresizingMaskIntoConstraints = false
        listenButton.addTarget(self, action: #selector(didTapListen), for: .touchUpInside)
        NSLayoutConstraint.activate([
            listenButton.widthAnchor.constraint(equalToConstant: 36),
            listenButton.heightAnchor.constraint(equalToConstant: 36),
        ])
        listenLabel.font = Theme.Font.tabularMeta(size: 11.5, weight: .medium)
        listenLabel.textColor = UIColor(white: 1.0, alpha: 0.95)
        listenLabel.textAlignment = .center
        listenLabel.shadowColor = UIColor.black.withAlphaComponent(0.48)
        listenLabel.shadowOffset = CGSize(width: 0, height: 1)
        listenItemStack.axis = .vertical
        listenItemStack.alignment = .center
        listenItemStack.spacing = 4
        listenItemStack.addArrangedSubview(listenButton)
        listenItemStack.addArrangedSubview(listenLabel)

        rightRail.addArrangedSubview(avatarContainer)
        rightRail.addArrangedSubview(likeItemStack)
        rightRail.addArrangedSubview(commentItemStack)
        rightRail.addArrangedSubview(collectItemStack)
        rightRail.addArrangedSubview(episodesItemStack)
        rightRail.addArrangedSubview(shareItemStack)
        rightRail.addArrangedSubview(listenItemStack)
        rightRail.setCustomSpacing(18, after: avatarContainer)

        railTrailingConstraint = rightRail.trailingAnchor.constraint(equalTo: overlayContainer.trailingAnchor, constant: -8)
        railBottomToScrubber = rightRail.bottomAnchor.constraint(equalTo: scrubberContainer.topAnchor, constant: -16)
        railBottomToDramaBar = rightRail.bottomAnchor.constraint(equalTo: dramaBar.topAnchor, constant: -16)

        NSLayoutConstraint.activate([
            railTrailingConstraint,
            railBottomToScrubber,
        ])
    }

    private func configureBorderlessRailItem(
        stack: UIStackView,
        button: UIButton,
        image: UIImage?,
        countLabel: UILabel,
        action: Selector
    ) {
        var config = UIButton.Configuration.plain()
        config.contentInsets = .zero
        config.image = image
        button.configuration = config
        button.translatesAutoresizingMaskIntoConstraints = false
        button.addTarget(self, action: action, for: .touchUpInside)

        NSLayoutConstraint.activate([
            button.widthAnchor.constraint(equalToConstant: 52),
            button.heightAnchor.constraint(equalToConstant: 38),
        ])

        countLabel.font = Theme.Font.tabularMeta(size: 12.5, weight: .medium)
        countLabel.textColor = UIColor(white: 1.0, alpha: 0.95)
        countLabel.textAlignment = .center
        countLabel.shadowColor = UIColor.black.withAlphaComponent(0.48)
        countLabel.shadowOffset = CGSize(width: 0, height: 1)

        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 1
        stack.addArrangedSubview(button)
        stack.addArrangedSubview(countLabel)
    }

    private func setupBottomMeta() {
        metaStack.axis = .vertical
        metaStack.alignment = .leading
        metaStack.spacing = 6
        metaStack.translatesAutoresizingMaskIntoConstraints = false
        overlayContainer.addSubview(metaStack)

        // Bottom-left circular "弹" toggle (official Douyin VOD danmaku control)
        danmakuToggleButton.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        danmakuToggleButton.layer.cornerRadius = 16
        danmakuToggleButton.clipsToBounds = true
        danmakuToggleButton.titleLabel?.font = .systemFont(ofSize: 13.5, weight: .semibold)
        danmakuToggleButton.accessibilityLabel = "切换弹幕"
        danmakuToggleButton.isHidden = true
        danmakuToggleButton.translatesAutoresizingMaskIntoConstraints = false
        danmakuToggleButton.addTarget(self, action: #selector(didTapDanmakuToggle), for: .touchUpInside)
        NSLayoutConstraint.activate([
            danmakuToggleButton.widthAnchor.constraint(equalToConstant: 32),
            danmakuToggleButton.heightAnchor.constraint(equalToConstant: 32),
        ])

        // Short-video author button (shadow baked into attributed title via NSShadow)
        authorButton.contentHorizontalAlignment = .leading
        authorButton.addTarget(self, action: #selector(didTapAvatar), for: .touchUpInside)

        // Drama subtle category pill
        dramaBadgePill.backgroundColor = UIColor(white: 1.0, alpha: 0.14)
        dramaBadgePill.applyContinuousCorners(10)
        dramaBadgePill.translatesAutoresizingMaskIntoConstraints = false

        dramaBadgeDot.layer.cornerRadius = 3
        dramaBadgeDot.translatesAutoresizingMaskIntoConstraints = false

        dramaBadgeLabel.font = Theme.Font.tabularMeta(size: 11.5, weight: .semibold)
        dramaBadgeLabel.textColor = UIColor(white: 1.0, alpha: 0.95)
        dramaBadgeLabel.translatesAutoresizingMaskIntoConstraints = false

        dramaBadgePill.addSubview(dramaBadgeDot)
        dramaBadgePill.addSubview(dramaBadgeLabel)
        NSLayoutConstraint.activate([
            dramaBadgeDot.leadingAnchor.constraint(equalTo: dramaBadgePill.leadingAnchor, constant: 8),
            dramaBadgeDot.centerYAnchor.constraint(equalTo: dramaBadgePill.centerYAnchor),
            dramaBadgeDot.widthAnchor.constraint(equalToConstant: 6),
            dramaBadgeDot.heightAnchor.constraint(equalToConstant: 6),

            dramaBadgeLabel.leadingAnchor.constraint(equalTo: dramaBadgeDot.trailingAnchor, constant: 6),
            dramaBadgeLabel.trailingAnchor.constraint(equalTo: dramaBadgePill.trailingAnchor, constant: -9),
            dramaBadgeLabel.topAnchor.constraint(equalTo: dramaBadgePill.topAnchor, constant: 4),
            dramaBadgeLabel.bottomAnchor.constraint(equalTo: dramaBadgePill.bottomAnchor, constant: -4),
        ])

        // Drama bold title (tappable to open drama detail)
        dramaTitleLabel.font = .systemFont(ofSize: 17.5, weight: .bold)
        dramaTitleLabel.textColor = .white
        dramaTitleLabel.numberOfLines = 2
        dramaTitleLabel.shadowColor = UIColor.black.withAlphaComponent(0.52)
        dramaTitleLabel.shadowOffset = CGSize(width: 0, height: 1)
        dramaTitleLabel.isUserInteractionEnabled = true
        dramaTitleLabel.addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(didTapDramaBarDetail)))

        // Caption / synopsis hook
        captionLabel.font = .systemFont(ofSize: 14.5, weight: .regular)
        captionLabel.textColor = UIColor(white: 1.0, alpha: 0.94)
        captionLabel.numberOfLines = 2
        captionLabel.shadowColor = UIColor.black.withAlphaComponent(0.50)
        captionLabel.shadowOffset = CGSize(width: 0, height: 1)
        captionLabel.isUserInteractionEnabled = true
        captionLabel.addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(didTapCaption)))

        captionExpandButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .semibold)
        captionExpandButton.titleLabel?.shadowColor = UIColor.black.withAlphaComponent(0.50)
        captionExpandButton.titleLabel?.shadowOffset = CGSize(width: 0, height: 1)
        captionExpandButton.setTitleColor(UIColor(white: 1.0, alpha: 0.92), for: .normal)
        captionExpandButton.contentHorizontalAlignment = .leading
        captionExpandButton.isHidden = true
        captionExpandButton.addTarget(self, action: #selector(didTapCaption), for: .touchUpInside)

        // Quiet 1-line audio/subtitle meta (borderless)
        audioMetaLabel.font = Theme.Font.tabularMeta(size: 12, weight: .medium)
        audioMetaLabel.textColor = UIColor(white: 1.0, alpha: 0.76)
        audioMetaLabel.numberOfLines = 1
        audioMetaLabel.shadowColor = UIColor.black.withAlphaComponent(0.48)
        audioMetaLabel.shadowOffset = CGSize(width: 0, height: 1)

        metaStack.addArrangedSubview(danmakuToggleButton)
        metaStack.addArrangedSubview(authorButton)
        metaStack.addArrangedSubview(dramaBadgePill)
        metaStack.addArrangedSubview(dramaTitleLabel)
        metaStack.addArrangedSubview(captionLabel)
        metaStack.addArrangedSubview(captionExpandButton)
        metaStack.addArrangedSubview(audioMetaLabel)
        metaStack.setCustomSpacing(10, after: danmakuToggleButton)
        metaStack.setCustomSpacing(3, after: captionLabel)

        metaLeadingConstraint = metaStack.leadingAnchor.constraint(equalTo: overlayContainer.leadingAnchor, constant: 14)
        metaBottomToScrubber = metaStack.bottomAnchor.constraint(equalTo: scrubberContainer.topAnchor, constant: -10)
        metaBottomToDramaBar = metaStack.bottomAnchor.constraint(equalTo: dramaBar.topAnchor, constant: -12)

        NSLayoutConstraint.activate([
            metaLeadingConstraint,
            metaStack.trailingAnchor.constraint(equalTo: rightRail.leadingAnchor, constant: -14),
            metaBottomToScrubber,
        ])
    }

    private func setupLiveOverlay() {
        // Top live bar: left streamer pill + right viewer count pill & close circle
        liveTopBar.translatesAutoresizingMaskIntoConstraints = false
        liveOverlayContainer.addSubview(liveTopBar)

        liveStreamerPill.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        liveStreamerPill.layer.cornerRadius = 19
        liveStreamerPill.layer.cornerCurve = .continuous
        liveStreamerPill.clipsToBounds = true
        liveStreamerPill.translatesAutoresizingMaskIntoConstraints = false
        liveTopBar.addSubview(liveStreamerPill)

        liveAvatarButton.translatesAutoresizingMaskIntoConstraints = false
        liveAvatarButton.addTarget(self, action: #selector(didTapAvatar), for: .touchUpInside)
        liveAvatarView.isUserInteractionEnabled = false
        liveAvatarView.translatesAutoresizingMaskIntoConstraints = false
        liveAvatarButton.addSubview(liveAvatarView)

        liveNameLabel.font = .systemFont(ofSize: 13, weight: .semibold)
        liveNameLabel.textColor = .white
        liveNameLabel.lineBreakMode = .byTruncatingTail

        liveSubLabel.font = Theme.Font.tabularMeta(size: 10.5, weight: .regular)
        liveSubLabel.textColor = UIColor(white: 1.0, alpha: 0.82)
        liveSubLabel.lineBreakMode = .byTruncatingTail

        let streamerTextStack = UIStackView(arrangedSubviews: [liveNameLabel, liveSubLabel])
        streamerTextStack.axis = .vertical
        streamerTextStack.spacing = 1
        streamerTextStack.isUserInteractionEnabled = true
        streamerTextStack.addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(didTapAvatar)))
        streamerTextStack.translatesAutoresizingMaskIntoConstraints = false

        liveFollowButton.backgroundColor = UIColor(hex: 0xFE2C55)
        liveFollowButton.setTitleColor(.white, for: .normal)
        liveFollowButton.titleLabel?.font = .systemFont(ofSize: 12, weight: .semibold)
        liveFollowButton.layer.cornerRadius = 13
        liveFollowButton.clipsToBounds = true
        liveFollowButton.contentEdgeInsets = UIEdgeInsets(top: 0, left: 11, bottom: 0, right: 11)
        liveFollowButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        liveFollowButton.setContentHuggingPriority(.required, for: .horizontal)
        liveFollowButton.translatesAutoresizingMaskIntoConstraints = false
        liveFollowButton.addTarget(self, action: #selector(didTapFollowDot), for: .touchUpInside)

        liveStreamerPill.addSubview(liveAvatarButton)
        liveStreamerPill.addSubview(streamerTextStack)
        liveStreamerPill.addSubview(liveFollowButton)

        liveViewerPill.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        liveViewerPill.layer.cornerRadius = 15
        liveViewerPill.clipsToBounds = true
        liveViewerPill.translatesAutoresizingMaskIntoConstraints = false
        liveTopBar.addSubview(liveViewerPill)

        liveViewerLabel.font = Theme.Font.tabularMeta(size: 12, weight: .semibold)
        liveViewerLabel.textColor = .white
        liveViewerLabel.translatesAutoresizingMaskIntoConstraints = false
        liveViewerPill.addSubview(liveViewerLabel)

        liveCloseButton.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        liveCloseButton.tintColor = .white
        liveCloseButton.layer.cornerRadius = 15
        liveCloseButton.clipsToBounds = true
        liveCloseButton.translatesAutoresizingMaskIntoConstraints = false
        liveCloseButton.addTarget(self, action: #selector(didTapLiveClose), for: .touchUpInside)
        liveTopBar.addSubview(liveCloseButton)

        // Bottom-left translucent floating chat stream
        liveChatStreamView.translatesAutoresizingMaskIntoConstraints = false
        liveOverlayContainer.addSubview(liveChatStreamView)

        // Bottom live controls: room title / quality pill + chat toggle + share
        liveBottomBar.translatesAutoresizingMaskIntoConstraints = false
        liveOverlayContainer.addSubview(liveBottomBar)

        liveTitleQualityButton.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        liveTitleQualityButton.layer.cornerRadius = 18
        liveTitleQualityButton.layer.cornerCurve = .continuous
        liveTitleQualityButton.clipsToBounds = true
        liveTitleQualityButton.contentHorizontalAlignment = .leading
        liveTitleQualityButton.contentEdgeInsets = UIEdgeInsets(top: 0, left: 14, bottom: 0, right: 14)
        liveTitleQualityButton.translatesAutoresizingMaskIntoConstraints = false
        liveTitleQualityButton.addTarget(self, action: #selector(didTapLiveQuality), for: .touchUpInside)
        liveBottomBar.addSubview(liveTitleQualityButton)

        liveDanmakuCircleButton.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        liveDanmakuCircleButton.layer.cornerRadius = 18
        liveDanmakuCircleButton.clipsToBounds = true
        liveDanmakuCircleButton.titleLabel?.font = .systemFont(ofSize: 13.5, weight: .semibold)
        liveDanmakuCircleButton.accessibilityLabel = "切换直播公屏"
        liveDanmakuCircleButton.translatesAutoresizingMaskIntoConstraints = false
        liveDanmakuCircleButton.addTarget(self, action: #selector(didTapDanmakuToggle), for: .touchUpInside)
        liveBottomBar.addSubview(liveDanmakuCircleButton)

        liveShareCircleButton.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        liveShareCircleButton.tintColor = .white
        liveShareCircleButton.layer.cornerRadius = 18
        liveShareCircleButton.clipsToBounds = true
        liveShareCircleButton.setImage(
            UIImage(systemName: "arrowshape.turn.up.right.fill", withConfiguration: UIImage.SymbolConfiguration(pointSize: 15, weight: .semibold)),
            for: .normal
        )
        liveShareCircleButton.accessibilityLabel = "分享直播间"
        liveShareCircleButton.translatesAutoresizingMaskIntoConstraints = false
        liveShareCircleButton.addTarget(self, action: #selector(didTapLiveShare), for: .touchUpInside)
        liveBottomBar.addSubview(liveShareCircleButton)

        liveTopBarTopConstraint = liveTopBar.topAnchor.constraint(equalTo: liveOverlayContainer.topAnchor, constant: 54)
        liveBottomBarBottomConstraint = liveBottomBar.bottomAnchor.constraint(equalTo: liveOverlayContainer.bottomAnchor, constant: -24)

        NSLayoutConstraint.activate([
            liveTopBarTopConstraint,
            liveTopBar.leadingAnchor.constraint(equalTo: liveOverlayContainer.leadingAnchor, constant: 12),
            liveTopBar.trailingAnchor.constraint(equalTo: liveOverlayContainer.trailingAnchor, constant: -12),
            liveTopBar.heightAnchor.constraint(equalToConstant: 40),

            liveStreamerPill.leadingAnchor.constraint(equalTo: liveTopBar.leadingAnchor),
            liveStreamerPill.centerYAnchor.constraint(equalTo: liveTopBar.centerYAnchor),
            liveStreamerPill.heightAnchor.constraint(equalToConstant: 38),
            liveStreamerPill.trailingAnchor.constraint(lessThanOrEqualTo: liveViewerPill.leadingAnchor, constant: -10),

            liveAvatarButton.leadingAnchor.constraint(equalTo: liveStreamerPill.leadingAnchor, constant: 3),
            liveAvatarButton.centerYAnchor.constraint(equalTo: liveStreamerPill.centerYAnchor),
            liveAvatarButton.widthAnchor.constraint(equalToConstant: 32),
            liveAvatarButton.heightAnchor.constraint(equalToConstant: 32),
            liveAvatarView.topAnchor.constraint(equalTo: liveAvatarButton.topAnchor),
            liveAvatarView.leadingAnchor.constraint(equalTo: liveAvatarButton.leadingAnchor),
            liveAvatarView.trailingAnchor.constraint(equalTo: liveAvatarButton.trailingAnchor),
            liveAvatarView.bottomAnchor.constraint(equalTo: liveAvatarButton.bottomAnchor),

            streamerTextStack.leadingAnchor.constraint(equalTo: liveAvatarButton.trailingAnchor, constant: 7),
            streamerTextStack.centerYAnchor.constraint(equalTo: liveStreamerPill.centerYAnchor),
            streamerTextStack.widthAnchor.constraint(lessThanOrEqualToConstant: 126),

            liveFollowButton.leadingAnchor.constraint(equalTo: streamerTextStack.trailingAnchor, constant: 8),
            liveFollowButton.trailingAnchor.constraint(equalTo: liveStreamerPill.trailingAnchor, constant: -6),
            liveFollowButton.centerYAnchor.constraint(equalTo: liveStreamerPill.centerYAnchor),
            liveFollowButton.heightAnchor.constraint(equalToConstant: 26),

            liveCloseButton.trailingAnchor.constraint(equalTo: liveTopBar.trailingAnchor),
            liveCloseButton.centerYAnchor.constraint(equalTo: liveTopBar.centerYAnchor),
            liveCloseButton.widthAnchor.constraint(equalToConstant: 30),
            liveCloseButton.heightAnchor.constraint(equalToConstant: 30),

            liveViewerPill.trailingAnchor.constraint(equalTo: liveCloseButton.leadingAnchor, constant: -8),
            liveViewerPill.centerYAnchor.constraint(equalTo: liveTopBar.centerYAnchor),
            liveViewerPill.heightAnchor.constraint(equalToConstant: 30),
            liveViewerLabel.leadingAnchor.constraint(equalTo: liveViewerPill.leadingAnchor, constant: 11),
            liveViewerLabel.trailingAnchor.constraint(equalTo: liveViewerPill.trailingAnchor, constant: -11),
            liveViewerLabel.centerYAnchor.constraint(equalTo: liveViewerPill.centerYAnchor),

            liveBottomBar.leadingAnchor.constraint(equalTo: liveOverlayContainer.leadingAnchor, constant: 12),
            liveBottomBar.trailingAnchor.constraint(equalTo: liveOverlayContainer.trailingAnchor, constant: -12),
            liveBottomBarBottomConstraint,
            liveBottomBar.heightAnchor.constraint(equalToConstant: 36),

            liveShareCircleButton.trailingAnchor.constraint(equalTo: liveBottomBar.trailingAnchor),
            liveShareCircleButton.centerYAnchor.constraint(equalTo: liveBottomBar.centerYAnchor),
            liveShareCircleButton.widthAnchor.constraint(equalToConstant: 36),
            liveShareCircleButton.heightAnchor.constraint(equalToConstant: 36),

            liveDanmakuCircleButton.trailingAnchor.constraint(equalTo: liveShareCircleButton.leadingAnchor, constant: -10),
            liveDanmakuCircleButton.centerYAnchor.constraint(equalTo: liveBottomBar.centerYAnchor),
            liveDanmakuCircleButton.widthAnchor.constraint(equalToConstant: 36),
            liveDanmakuCircleButton.heightAnchor.constraint(equalToConstant: 36),

            liveTitleQualityButton.leadingAnchor.constraint(equalTo: liveBottomBar.leadingAnchor),
            liveTitleQualityButton.trailingAnchor.constraint(equalTo: liveDanmakuCircleButton.leadingAnchor, constant: -10),
            liveTitleQualityButton.centerYAnchor.constraint(equalTo: liveBottomBar.centerYAnchor),
            liveTitleQualityButton.heightAnchor.constraint(equalToConstant: 36),

            liveChatStreamView.leadingAnchor.constraint(equalTo: liveOverlayContainer.leadingAnchor, constant: 12),
            liveChatStreamView.widthAnchor.constraint(equalTo: liveOverlayContainer.widthAnchor, multiplier: 0.74),
            liveChatStreamView.bottomAnchor.constraint(equalTo: liveBottomBar.topAnchor, constant: -12),
            liveChatStreamView.heightAnchor.constraint(equalToConstant: 210),
        ])
    }

    // MARK: - Dynamic Insets

    func updateOverlayInsets(top: CGFloat, bottom: CGFloat, leading: CGFloat, trailing: CGFloat, embedded: Bool) {
        let safeTop = top > 0 ? top : 44
        danmakuTopConstraint.constant = safeTop + 56
        scrubberBottomConstraint.constant = -max(bottom + 4, 12)
        scrubberLeadingConstraint.constant = leading + 14
        scrubberTrailingConstraint.constant = -(trailing + 14)
        dramaBarLeadingConstraint.constant = leading + Theme.Space.lg
        dramaBarTrailingConstraint.constant = -(trailing + Theme.Space.lg)
        metaLeadingConstraint.constant = leading + 14
        railTrailingConstraint.constant = -(trailing + 8)
        liveTopBarTopConstraint.constant = safeTop + (embedded ? 50 : 6)
        liveBottomBarBottomConstraint.constant = -max(bottom + 10, 16)
    }

    // MARK: - Mode Configurations

    func configureLiveRoom(
        card: MediaCard,
        followed: Bool,
        isCleanScreen: Bool,
        danmakuEnabled: Bool,
        embedded: Bool,
        messages: [CoreDanmakuItem],
        qualityLabel: String?
    ) {
        isLiveRoomMode = true
        isPaused = false
        isDanmakuOn = danmakuEnabled

        stageArtwork.configure(mood: card.artworkMood, monogram: card.artworkMonogram, showBottomScrim: false, coverURL: card.coverURL)

        overlayContainer.isHidden = true
        scrubberContainer.isHidden = true
        danmakuHost.isHidden = true
        liveOverlayContainer.isHidden = false

        liveAvatarView.configure(name: card.author, mood: card.artworkMood, fontSize: 13, avatarURL: card.authorAvatarURL)
        liveNameLabel.text = card.author.isEmpty ? card.title : card.author
        let likeSub = card.likeCountText.isEmpty ? "" : "\(card.likeCountText)本场点赞"
        let viewerSub = !card.viewerCountText.isEmpty ? "\(card.viewerCountText) 在看" : card.subtitle
        liveSubLabel.text = likeSub.isEmpty ? (viewerSub.isEmpty ? "正在直播" : viewerSub) : likeSub

        updateFollowed(followed)

        let viewerBadge = !card.viewerCountText.isEmpty
            ? card.viewerCountText
            : card.subtitle.replacingOccurrences(of: " 在看", with: "").trimmingCharacters(in: .whitespaces)
        liveViewerLabel.text = viewerBadge.isEmpty ? "直播中" : viewerBadge

        let closeSymbol = embedded ? (isCleanScreen ? "eye.slash" : "eye") : "xmark"
        liveCloseButton.setImage(
            UIImage(systemName: closeSymbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 12.5, weight: .semibold)),
            for: .normal
        )
        liveCloseButton.accessibilityLabel = embedded ? "清屏" : "退出直播间"

        applyLiveBottomTitle(title: card.title, qualityLabel: qualityLabel)
        liveChatStreamView.setMessages(messages)
        setDanmakuEnabled(danmakuEnabled)
        updatePauseVisual(animated: false)
        setCleanScreen(isCleanScreen, animated: false)
        startAmbientMotionIfPlaying()
    }

    func updateLiveSession(viewersText: String, qualityLabel: String?) {
        guard isLiveRoomMode else { return }
        let cleaned = viewersText.replacingOccurrences(of: " 在看", with: "").trimmingCharacters(in: .whitespaces)
        if !cleaned.isEmpty {
            liveViewerLabel.text = cleaned
        }
        if let currentTitle = liveTitleQualityButton.accessibilityHint ?? liveNameLabel.text {
            applyLiveBottomTitle(title: currentTitle, qualityLabel: qualityLabel)
        }
    }

    func appendLiveChatMessage(_ item: CoreDanmakuItem) {
        liveChatStreamView.append(item)
    }

    private func applyLiveBottomTitle(title: String, qualityLabel: String?) {
        liveTitleQualityButton.accessibilityHint = title
        let attr = NSMutableAttributedString(
            string: title.isEmpty ? "正在直播" : title,
            attributes: [
                .font: UIFont.systemFont(ofSize: 13, weight: .regular),
                .foregroundColor: UIColor(white: 1.0, alpha: 0.88),
            ]
        )
        if let qualityLabel, !qualityLabel.isEmpty {
            attr.append(NSAttributedString(
                string: "  ·  \(qualityLabel) ▾",
                attributes: [
                    .font: UIFont.systemFont(ofSize: 12, weight: .semibold),
                    .foregroundColor: UIColor.white,
                ]
            ))
            liveTitleQualityButton.isEnabled = true
        } else {
            liveTitleQualityButton.isEnabled = false
        }
        liveTitleQualityButton.setAttributedTitle(attr, for: .normal)
    }

    func configureShortVideo(
        card: MediaCard,
        liked: Bool,
        likeDelta: Int,
        likeText: String,
        commentText: String,
        collectText: String,
        shareText: String,
        listenTitle: String?,
        isListening: Bool,
        collected: Bool,
        followed: Bool,
        isPaused: Bool,
        elapsedSec: Int,
        isCleanScreen: Bool,
        showBilingualCaption: Bool,
        showDanmakuToggle: Bool,
        danmakuEnabled: Bool
    ) {
        self.isLiveRoomMode = false
        self.isDramaMode = card.source == .hongguo
        self.isControlsHidden = false
        self.isPaused = isPaused
        self.totalDurationSec = max(card.durationSec, 60)
        self.currentAccent = Theme.accent(for: card.source)
        self.collapsedCaptionLines = 2
        self.isCaptionExpanded = false
        self.collectCountBaseText = collectText
        self.shareCountBaseText = shareText

        overlayContainer.isHidden = false
        scrubberContainer.isHidden = false
        danmakuHost.isHidden = false
        liveOverlayContainer.isHidden = true

        stageArtwork.configure(mood: card.artworkMood, monogram: card.artworkMonogram, showBottomScrim: false, coverURL: card.coverURL)

        // Rail visibility
        avatarContainer.isHidden = false
        collectItemStack.isHidden = false
        episodesItemStack.isHidden = true
        dramaBar.isHidden = true
        setBottomAnchors(usesDramaBar: false)

        avatarView.configure(name: card.author, mood: card.artworkMood, fontSize: 18, avatarURL: card.authorAvatarURL)
        updateFollowed(followed)
        updateLike(liked: liked, baseText: likeText, delta: likeDelta)
        commentCountLabel.text = commentText.isEmpty ? "评论" : commentText
        updateCollected(collected, countText: collectText)
        shareCountLabel.text = shareText.isEmpty ? "分享" : shareText
        listenItemStack.isHidden = listenTitle == nil
        setListening(isListening && listenTitle != nil, title: listenTitle ?? "")

        // Meta visibility
        danmakuToggleButton.isHidden = !showDanmakuToggle
        setDanmakuEnabled(danmakuEnabled)
        authorButton.isHidden = false
        dramaBadgePill.isHidden = true
        dramaTitleLabel.isHidden = true
        captionLabel.isHidden = false

        let authorAttr = NSMutableAttributedString(
            string: "@\(card.author)",
            attributes: [
                .font: UIFont.systemFont(ofSize: 17, weight: .bold),
                .foregroundColor: UIColor.white,
                .shadow: Self.textShadow,
            ]
        )
        if !card.publishedText.isEmpty {
            authorAttr.append(NSAttributedString(
                string: " · \(card.publishedText)",
                attributes: [
                    .font: UIFont.systemFont(ofSize: 13, weight: .regular),
                    .foregroundColor: UIColor(white: 1.0, alpha: 0.72),
                    .shadow: Self.textShadow,
                ]
            ))
        }
        authorButton.setAttributedTitle(authorAttr, for: .normal)

        let fullCaption = card.subtitle.isEmpty ? card.title : "\(card.title)  \(card.subtitle)"
        let para = NSMutableParagraphStyle()
        para.lineSpacing = 2.5
        captionLabel.attributedText = NSAttributedString(
            string: fullCaption,
            attributes: [
                .font: UIFont.systemFont(ofSize: 14.5, weight: .regular),
                .foregroundColor: UIColor(white: 1.0, alpha: 0.94),
                .paragraphStyle: para,
                .shadow: Self.textShadow,
            ]
        )
        captionLabel.numberOfLines = 2
        canExpandCaption = fullCaption.count > 34
        refreshCaptionExpandButton()

        var metaTags: [String] = []
        if card.source == .tiktok && showBilingualCaption {
            metaTags.append("CC 双语字幕")
        }
        if card.totalEpisodes > 1 {
            metaTags.append("合集 · 共 \(card.totalEpisodes) 集")
        }
        if metaTags.isEmpty {
            audioMetaLabel.text = nil
            audioMetaLabel.isHidden = true
        } else {
            audioMetaLabel.text = metaTags.joined(separator: " · ")
            audioMetaLabel.isHidden = false
        }

        updatePlaybackTime(elapsed: elapsedSec, duration: totalDurationSec)
        updatePauseVisual(animated: false)
        setCleanScreen(isCleanScreen, animated: false)
        startAmbientMotionIfPlaying()
    }

    func configureDramaRecommend(
        card: MediaCard,
        tracked: Bool,
        followCountText: String,
        commentText: String,
        isPaused: Bool,
        elapsedSec: Int,
        isCleanScreen: Bool,
        isControlsHidden: Bool,
        danmakuEnabled: Bool,
        qualityLabel: String,
        playbackSpeed: Float
    ) {
        self.isLiveRoomMode = false
        self.isDramaMode = true
        self.isControlsHidden = isControlsHidden
        self.isPaused = isPaused
        self.totalDurationSec = max(card.durationSec, 60)
        self.currentAccent = Theme.accent(for: .hongguo)
        self.collapsedCaptionLines = 2
        self.isCaptionExpanded = false
        self.canExpandCaption = false
        self.dramaFollowCountText = followCountText
        overlayContainer.isHidden = false
        scrubberContainer.isHidden = false
        liveOverlayContainer.isHidden = true
        danmakuToggleButton.isHidden = true
        setDanmakuEnabled(danmakuEnabled)
        setDramaQualityLabel(qualityLabel)
        setDramaPlaybackSpeed(playbackSpeed)

        stageArtwork.configure(mood: card.artworkMood, monogram: card.artworkMonogram, showBottomScrim: false, coverURL: card.coverURL)

        // Rail visibility (Heart 追剧, Comment, Episodes, Share)
        avatarContainer.isHidden = true
        collectItemStack.isHidden = true
        episodesItemStack.isHidden = false
        dramaBar.isHidden = false
        setBottomAnchors(usesDramaBar: true)

        updateDramaTracked(tracked, countText: followCountText)
        commentCountLabel.text = commentText.isEmpty ? "评论" : commentText
        episodesLabel.text = "选集"
        shareCountLabel.text = "分享"
        listenItemStack.isHidden = true
        setListening(false, title: "")

        // Eyebrow pill: category + score/heat (matching Douyin density without redundancy)
        authorButton.isHidden = true
        dramaTitleLabel.isHidden = false
        let cleanCategory = Self.nonRedundantDramaSubtitle(card.categoryTag, source: card.source, title: card.title)
        let badgeParts = Self.dramaBadgeParts(category: cleanCategory, score: card.score)
        dramaBadgePill.isHidden = badgeParts.isEmpty
        dramaBadgeDot.backgroundColor = currentAccent
        dramaBadgeLabel.text = badgeParts.joined(separator: " · ")

        let total = max(card.totalEpisodes, 1)
        dramaTitleLabel.font = .systemFont(ofSize: 17.5, weight: .bold)
        dramaTitleLabel.text = card.title

        applyDramaSynopsisAndMeta(card: card, leadingMeta: [])

        configureDramaBarPrimaryTitle(
            primary: total > 1 ? "选集(\(total))" : "选集",
            secondary: nil
        )

        updatePlaybackTime(elapsed: elapsedSec, duration: totalDurationSec)
        updatePauseVisual(animated: false)
        setCleanScreen(isCleanScreen || isControlsHidden, animated: false)
        startAmbientMotionIfPlaying()
    }

    func configureDramaBinge(
        card: MediaCard,
        episode: EpisodeItem,
        totalEpisodes: Int,
        routeQuality: String,
        tracked: Bool,
        followCountText: String,
        commentText: String,
        isPaused: Bool,
        elapsedSec: Int,
        isCleanScreen: Bool,
        isControlsHidden: Bool,
        danmakuEnabled: Bool,
        playbackSpeed: Float
    ) {
        self.isLiveRoomMode = false
        self.isDramaMode = true
        self.isControlsHidden = isControlsHidden
        self.isPaused = isPaused
        self.totalDurationSec = max(episode.durationSec, 60)
        self.currentAccent = Theme.accent(for: card.source)
        self.collapsedCaptionLines = 2
        self.isCaptionExpanded = false
        self.canExpandCaption = false
        self.dramaFollowCountText = followCountText
        overlayContainer.isHidden = false
        scrubberContainer.isHidden = false
        liveOverlayContainer.isHidden = true
        danmakuToggleButton.isHidden = true
        setDanmakuEnabled(danmakuEnabled)
        setDramaQualityLabel(routeQuality)
        setDramaPlaybackSpeed(playbackSpeed)

        let epNum = episode.index + 1
        stageArtwork.configure(mood: card.artworkMood, monogram: "第\(epNum)集", showBottomScrim: false, coverURL: card.coverURL)

        // Rail visibility
        avatarContainer.isHidden = true
        collectItemStack.isHidden = true
        episodesItemStack.isHidden = false
        dramaBar.isHidden = false
        setBottomAnchors(usesDramaBar: true)

        updateDramaTracked(tracked, countText: followCountText)
        commentCountLabel.text = commentText.isEmpty ? "评论" : commentText
        episodesLabel.text = "选集"
        shareCountLabel.text = "分享"
        listenItemStack.isHidden = true
        setListening(false, title: "")

        // Meta visibility: top bar carries "第 X / Y 集", keep bottom HUD aligned with Douyin caption rhythm.
        authorButton.isHidden = true
        dramaBadgePill.isHidden = true
        dramaTitleLabel.isHidden = false

        dramaTitleLabel.font = .systemFont(ofSize: 17, weight: .bold)
        let epTitle = episode.title.trimmingCharacters(in: .whitespacesAndNewlines)
        let isGenericEp = epTitle.isEmpty || epTitle == "第\(epNum)集" || epTitle == "第 \(epNum) 集" || epTitle == "\(epNum)"
        dramaTitleLabel.text = isGenericEp ? card.title : "\(card.title) · \(epTitle)"

        var leadingMeta: [String] = []
        let cleanQuality = routeQuality.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanQuality.isEmpty {
            leadingMeta.append(cleanQuality)
        }
        applyDramaSynopsisAndMeta(card: card, leadingMeta: leadingMeta)

        configureDramaBarPrimaryTitle(
            primary: totalEpisodes > 1 ? "选集(\(epNum)/\(totalEpisodes))" : "选集",
            secondary: nil
        )

        updatePlaybackTime(elapsed: elapsedSec, duration: totalDurationSec)
        updatePauseVisual(animated: false)
        setCleanScreen(isCleanScreen || isControlsHidden, animated: false)
        startAmbientMotionIfPlaying()
    }

    private static func dramaBadgeParts(category: String, score: String) -> [String] {
        var parts: [String] = []
        if !category.isEmpty {
            parts.append(category)
        }
        let trimmedScore = score.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedScore.isEmpty {
            if trimmedScore.contains("热度") || trimmedScore.contains("分") {
                parts.append(trimmedScore)
            } else {
                parts.append("\(trimmedScore)分")
            }
        }
        return parts
    }

    private func applyDramaSynopsisAndMeta(card: MediaCard, leadingMeta: [String]) {
        let abstract = (card.extra["abstract"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanSub = Self.nonRedundantDramaSubtitle(card.subtitle, source: card.source, title: card.title)
        let extraTags = (card.extra["tags"]?.arrayValue ?? [])
            .compactMap(\.stringValue)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }

        var metaParts: [String] = leadingMeta
        if !cleanSub.isEmpty {
            metaParts.append(cleanSub)
        } else {
            metaParts.append(contentsOf: extraTags.prefix(3))
            let trimmedScore = card.score.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmedScore.isEmpty, dramaBadgePill.isHidden {
                metaParts.append(trimmedScore.contains("热度") || trimmedScore.contains("分") ? trimmedScore : "\(trimmedScore)分")
            }
        }
        var seenMeta = Set<String>()
        let uniqueMeta = metaParts.filter { !$0.isEmpty && seenMeta.insert($0).inserted }.joined(separator: " · ")

        if !abstract.isEmpty {
            let para = NSMutableParagraphStyle()
            para.lineSpacing = 2.5
            captionLabel.attributedText = NSAttributedString(
                string: abstract,
                attributes: [
                    .font: UIFont.systemFont(ofSize: 14, weight: .regular),
                    .foregroundColor: UIColor(white: 1.0, alpha: 0.92),
                    .paragraphStyle: para,
                    .shadow: Self.textShadow,
                ]
            )
            captionLabel.numberOfLines = 2
            captionLabel.isHidden = false
            canExpandCaption = abstract.count > 34
            refreshCaptionExpandButton()

            audioMetaLabel.text = uniqueMeta
            audioMetaLabel.isHidden = uniqueMeta.isEmpty
        } else {
            captionLabel.attributedText = nil
            captionLabel.font = .systemFont(ofSize: 13.5, weight: .regular)
            captionLabel.textColor = UIColor(white: 1.0, alpha: 0.84)
            captionLabel.numberOfLines = 2
            captionLabel.text = uniqueMeta
            captionLabel.isHidden = uniqueMeta.isEmpty
            canExpandCaption = false
            refreshCaptionExpandButton()
            audioMetaLabel.text = nil
            audioMetaLabel.isHidden = true
        }
    }

    private static func nonRedundantDramaSubtitle(_ raw: String, source: ModeID, title: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let genericTokens: Set<String> = [
            source.label,
            source.shortLabel,
            "红果短剧",
            "红果剧场",
            "红果",
            "短剧",
            title.trimmingCharacters(in: .whitespacesAndNewlines),
        ]
        let episodePattern = #"^(全\s*\d+\s*集|共\s*\d+\s*集|更新至\s*\d+\s*集|已完结|看到第\s*\d+\s*集|已看至第\s*\d+\s*集)$"#
        let kept = trimmed
            .components(separatedBy: CharacterSet(charactersIn: "·|/"))
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { token in
                guard !token.isEmpty else { return false }
                if genericTokens.contains(token) { return false }
                if token.range(of: episodePattern, options: .regularExpression) != nil { return false }
                return true
            }
        return kept.joined(separator: " · ")
    }

    private func setBottomAnchors(usesDramaBar: Bool) {
        if usesDramaBar {
            metaBottomToScrubber.isActive = false
            railBottomToScrubber.isActive = false
            metaBottomToDramaBar.isActive = true
            railBottomToDramaBar.isActive = true
        } else {
            metaBottomToDramaBar.isActive = false
            railBottomToDramaBar.isActive = false
            metaBottomToScrubber.isActive = true
            railBottomToScrubber.isActive = true
        }
    }

    private func configureDramaBarPrimaryTitle(primary: String, secondary: String?) {
        var config = dramaBarPrimaryButton.configuration
        let attributed = NSMutableAttributedString(
            string: primary,
            attributes: [
                .font: Theme.Font.tabularMeta(size: 12, weight: .semibold),
                .foregroundColor: UIColor.white,
            ]
        )
        if let secondary, !secondary.isEmpty {
            attributed.append(NSAttributedString(
                string: " · \(secondary)",
                attributes: [
                    .font: UIFont.systemFont(ofSize: 11.5, weight: .regular),
                    .foregroundColor: UIColor(white: 1.0, alpha: 0.68),
                ]
            ))
        }
        config?.attributedTitle = AttributedString(attributed)
        dramaBarPrimaryButton.configuration = config
    }

    func setDramaQualityLabel(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let compact: String
        if trimmed.isEmpty {
            compact = "清晰度"
        } else if trimmed.hasPrefix("智能 · ") {
            compact = String(trimmed.dropFirst("智能 · ".count))
        } else {
            compact = trimmed
        }
        var config = dramaQualityButton.configuration
        config?.attributedTitle = AttributedString(
            compact,
            attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 12, weight: .semibold)])
        )
        dramaQualityButton.configuration = config
    }

    func setDramaPlaybackSpeed(_ speed: Float) {
        let isDefault = abs(speed - 1.0) < 0.02
        let text: String
        if isDefault {
            text = "倍速"
        } else if abs(speed * 10 - round(speed * 10)) < 0.01 {
            text = String(format: "%.1fx", speed)
        } else {
            text = String(format: "%.2fx", speed)
        }
        var config = dramaSpeedButton.configuration
        config?.baseForegroundColor = isDefault ? .white : currentAccent
        config?.attributedTitle = AttributedString(
            text,
            attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 12, weight: .semibold)])
        )
        dramaSpeedButton.configuration = config
    }

    func setDramaControlsHidden(_ hidden: Bool, animated: Bool) {
        isControlsHidden = hidden
        setCleanScreen(hidden, animated: animated)
    }

    // MARK: - Live State Updates

    func updatePlaybackTime(elapsed: Int, duration: Int) {
        guard !isScrubbing else { return }
        totalDurationSec = max(duration, 1)
        currentElapsedSec = min(max(0, elapsed), totalDurationSec)
        let fraction = CGFloat(currentElapsedSec) / CGFloat(totalDurationSec)
        hairlineScrubber.setProgress(fraction)
        timeLabel.attributedText = nil
        timeLabel.text = "\(MediaFormat.clock(currentElapsedSec)) / \(MediaFormat.clock(totalDurationSec))"
    }

    private func updateScrubClockLabel(targetSec: Int, deltaSec: Int) {
        let attr = NSMutableAttributedString(
            string: MediaFormat.clock(targetSec),
            attributes: [
                .font: Theme.Font.tabularMeta(size: 18, weight: .bold),
                .foregroundColor: UIColor.white,
            ]
        )
        attr.append(NSAttributedString(
            string: " / \(MediaFormat.clock(totalDurationSec))",
            attributes: [
                .font: Theme.Font.tabularMeta(size: 14.5, weight: .medium),
                .foregroundColor: UIColor(white: 1.0, alpha: 0.68),
            ]
        ))
        if deltaSec != 0 {
            let sign = deltaSec > 0 ? "+" : "-"
            let formattedDelta = Self.formatDelta(abs(deltaSec))
            attr.append(NSAttributedString(
                string: "  \(sign)\(formattedDelta)",
                attributes: [
                    .font: Theme.Font.tabularMeta(size: 14.5, weight: .semibold),
                    .foregroundColor: UIColor(hex: 0xFFE27A),
                ]
            ))
        }
        timeLabel.attributedText = attr
    }

    private static func formatDelta(_ seconds: Int) -> String {
        let mins = seconds / 60
        let secs = seconds % 60
        return String(format: "%d:%02d", mins, secs)
    }

    /// 听抖音: circular translucent badge lit with Douyin red ring when active.
    func setListening(_ on: Bool, title: String) {
        isListening = on
        listenLabel.text = title
        var config = listenButton.configuration
        config?.baseForegroundColor = on ? UIColor(hex: 0xFE2C55) : UIColor(white: 1.0, alpha: 0.96)
        listenButton.configuration = config
        listenButton.layer.borderColor = (on ? UIColor(hex: 0xFE2C55) : UIColor.white.withAlphaComponent(0.28)).cgColor
        listenButton.accessibilityLabel = title
        listenButton.accessibilityValue = on ? "已开启" : "未开启"
        listeningBadgeLabel.text = "\(title)中"
        listeningBadge.isHidden = !on
        setVideoReady(isVideoReady, animated: false)
        startAmbientMotionIfPlaying()
    }

    func setDanmakuEnabled(_ enabled: Bool) {
        isDanmakuOn = enabled
        let title = enabled ? "弹" : "弹"
        let ink = enabled ? UIColor.white : UIColor(white: 1.0, alpha: 0.45)
        danmakuToggleButton.setTitle(title, for: .normal)
        danmakuToggleButton.setTitleColor(ink, for: .normal)
        danmakuToggleButton.layer.borderWidth = enabled ? 1.0 : 0
        danmakuToggleButton.layer.borderColor = UIColor.white.withAlphaComponent(0.32).cgColor
        danmakuHost.isHidden = isLiveRoomMode || !enabled

        liveDanmakuCircleButton.setTitle(title, for: .normal)
        liveDanmakuCircleButton.setTitleColor(ink, for: .normal)
        liveDanmakuCircleButton.layer.borderWidth = enabled ? 1.0 : 0
        liveDanmakuCircleButton.layer.borderColor = UIColor.white.withAlphaComponent(0.32).cgColor
        liveChatStreamView.isHidden = !enabled

        var dramaDmCfg = dramaDanmakuToggleButton.configuration
        dramaDmCfg?.baseForegroundColor = enabled ? .white : UIColor(white: 1.0, alpha: 0.45)
        dramaDmCfg?.attributedTitle = AttributedString(
            "弹",
            attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 12.5, weight: .semibold)])
        )
        dramaDanmakuToggleButton.configuration = dramaDmCfg
        dramaDanmakuToggleButton.accessibilityLabel = enabled ? "关闭弹幕" : "开启弹幕"

        var dramaDmSettingsCfg = dramaDanmakuSettingsButton.configuration
        dramaDmSettingsCfg?.baseForegroundColor = enabled ? .white : UIColor(white: 1.0, alpha: 0.50)
        dramaDanmakuSettingsButton.configuration = dramaDmSettingsCfg
    }

    static func commentText(_ actions: PlayActionState) -> String {
        actions.commentCount > 0 ? MediaFormat.compactCount(actions.commentCount) : ""
    }

    /// The like, comment, collect and share counts of the core's play session, which arrive after the cell is configured.
    func updateCounts(from actions: PlayActionState) {
        updateLike(liked: actions.liked, baseText: MediaFormat.compactCount(actions.likeCount), delta: 0)
        let comments = Self.commentText(actions)
        commentCountLabel.text = comments.isEmpty ? "评论" : comments
        if actions.favoriteCount > 0 {
            collectCountBaseText = MediaFormat.compactCount(actions.favoriteCount)
        }
        updateCollected(actions.collected, countText: collectCountBaseText)
        if actions.shareCount > 0 {
            shareCountBaseText = MediaFormat.compactCount(actions.shareCount)
            shareCountLabel.text = shareCountBaseText
        }
        if actions.canFollow {
            updateFollowed(actions.followed)
        }
    }

    func updateLike(liked: Bool, baseText: String, delta: Int) {
        var config = likeButton.configuration
        config?.image = liked ? ShortFeedRailGlyphs.heartLiked : ShortFeedRailGlyphs.heartNormal
        likeButton.configuration = config

        if delta == 0 {
            likeCountLabel.text = baseText.isEmpty ? "赞" : baseText
        } else if let numeric = Int(baseText) {
            likeCountLabel.text = MediaFormat.compactCount(max(0, numeric + delta))
        } else {
            likeCountLabel.text = liked ? "\(baseText)+" : baseText
        }
    }

    func updateDramaActions(_ actions: PlayActionState) {
        let countText = actions.favoriteCount > 0 ? MediaFormat.compactCount(actions.favoriteCount) : dramaFollowCountText
        updateDramaTracked(actions.collected, countText: countText)
        let comments = Self.commentText(actions)
        if !comments.isEmpty {
            commentCountLabel.text = comments
        }
    }

    func updateDramaTracked(_ tracked: Bool, countText: String? = nil) {
        if let countText {
            dramaFollowCountText = countText
        }
        var config = likeButton.configuration
        config?.image = tracked ? ShortFeedRailGlyphs.heartTracked : ShortFeedRailGlyphs.heartNormal
        likeButton.configuration = config
        if !dramaFollowCountText.isEmpty {
            likeCountLabel.text = dramaFollowCountText
        } else {
            likeCountLabel.text = tracked ? "已追" : "追剧"
        }
    }

    func updateCollected(_ collected: Bool, countText: String? = nil) {
        if let countText {
            collectCountBaseText = countText
        }
        var config = collectButton.configuration
        config?.image = collected ? ShortFeedRailGlyphs.starCollected : ShortFeedRailGlyphs.starNormal
        collectButton.configuration = config
        if !collectCountBaseText.isEmpty {
            collectCountLabel.text = collectCountBaseText
        } else {
            collectCountLabel.text = collected ? "已藏" : "收藏"
        }
    }

    func updateFollowed(_ followed: Bool) {
        followDotButton.backgroundColor = followed ? Theme.positive : UIColor(hex: 0xFE2C55)
        let symbol = followed ? "checkmark" : "plus"
        followDotButton.setImage(
            UIImage(systemName: symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 9.5, weight: .bold)),
            for: .normal
        )

        liveFollowButton.backgroundColor = followed ? UIColor.white.withAlphaComponent(0.20) : UIColor(hex: 0xFE2C55)
        liveFollowButton.setTitle(followed ? "已关注" : "关注", for: .normal)
    }

    func setCleanScreen(_ clean: Bool, animated: Bool) {
        let updates = {
            self.overlayContainer.alpha = clean ? 0 : 1
            self.subtitleContainer.alpha = clean ? 0 : 1
            self.scrubberContainer.alpha = clean ? 0.28 : 1
            self.liveChatStreamView.alpha = clean ? 0 : 1
            self.liveBottomBar.alpha = clean ? 0 : 1
            self.liveStreamerPill.alpha = clean ? 0 : 1
            self.liveViewerPill.alpha = clean ? 0 : 1
        }
        if animated {
            UIView.animate(withDuration: 0.22, animations: updates)
        } else {
            updates()
        }
    }

    private func refreshCaptionExpandButton() {
        captionExpandButton.isHidden = !canExpandCaption
        guard canExpandCaption else { return }
        let text = isCaptionExpanded ? "收起 ⌃" : "展开 ⌄"
        captionExpandButton.setTitle(text, for: .normal)
    }

    private func updatePauseVisual(animated: Bool) {
        var playPauseCfg = dramaPlayPauseButton.configuration
        playPauseCfg?.image = UIImage(
            systemName: isPaused ? "play.fill" : "pause.fill",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 14, weight: .semibold)
        )
        dramaPlayPauseButton.configuration = playPauseCfg
        dramaPlayPauseButton.accessibilityLabel = isPaused ? "播放" : "暂停"

        let apply = {
            self.pauseIndicator.alpha = self.isPaused ? 1 : 0
            self.pauseIndicator.transform = self.isPaused ? .identity : CGAffineTransform(scaleX: 1.22, y: 1.22)
        }
        if animated {
            UIView.animate(withDuration: 0.2, animations: apply)
        } else {
            apply()
        }
        if isPaused {
            ambientPulseView.layer.removeAllAnimations()
        } else {
            startAmbientMotionIfPlaying()
        }
    }

    private func startAmbientMotionIfPlaying() {
        ambientPulseView.layer.removeAllAnimations()
        guard isListening, !isPaused else {
            ambientPulseView.isHidden = !isListening
            return
        }
        ambientPulseView.isHidden = false
        let anim = CABasicAnimation(keyPath: "transform.scale")
        anim.fromValue = 0.92
        anim.toValue = 1.20
        anim.duration = 4.4
        anim.autoreverses = true
        anim.repeatCount = .infinity
        anim.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        ambientPulseView.layer.add(anim, forKey: "ambientPulse")
    }

    private func spawnHeartBurst(at point: CGPoint) {
        let heart = UIImageView(
            image: UIImage(
                systemName: "heart.fill",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 78, weight: .bold)
            )
        )
        heart.tintColor = UIColor(hex: 0xFE2C55)
        heart.center = point
        heart.transform = CGAffineTransform(scaleX: 0.35, y: 0.35).rotated(by: CGFloat.random(in: -0.26...0.26))
        heart.alpha = 0
        contentView.addSubview(heart)

        UIView.animate(withDuration: 0.22, delay: 0, usingSpringWithDamping: 0.55, initialSpringVelocity: 0.8) {
            heart.alpha = 1
            heart.transform = CGAffineTransform(scaleX: 1.08, y: 1.08).rotated(by: CGFloat.random(in: -0.16...0.16))
        } completion: { _ in
            UIView.animate(withDuration: 0.34, delay: 0.14, options: [.curveEaseIn]) {
                heart.alpha = 0
                heart.transform = heart.transform.translatedBy(x: 0, y: -44).scaledBy(x: 1.32, y: 1.32)
            } completion: { _ in
                heart.removeFromSuperview()
            }
        }
    }

    // MARK: - Actions

    @objc private func didTapListen() {
        onToggleListen?()
    }

    @objc private func handleStageTap(_ gesture: UITapGestureRecognizer) {
        let now = CACurrentMediaTime()
        let pt = gesture.location(in: contentView)

        // Rapid follow-up taps within 350ms of a heart burst keep spawning hearts without toggling pause.
        if now - lastBurstTapTime <= 0.35 {
            cancelPendingTap()
            lastBurstTapTime = now
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            spawnHeartBurst(at: pt)
            return
        }

        // Second tap within single-tap debounce window -> trigger heart burst + like.
        if pendingSingleTapTask != nil {
            cancelPendingTap()
            lastBurstTapTime = now
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            spawnHeartBurst(at: pt)
            if !isLiveRoomMode {
                onToggleLike?(true)
            }
            return
        }

        guard !isLiveRoomMode else {
            // In live rooms, only track double-tap burst window (never pause live stream on single tap).
            pendingSingleTapTask = Task { @MainActor [weak self] in
                try? await Task.sleepCompat(milliseconds: 280)
                guard !Task.isCancelled, let self else { return }
                self.pendingSingleTapTask = nil
            }
            return
        }

        pendingSingleTapTask = Task { @MainActor [weak self] in
            try? await Task.sleepCompat(milliseconds: 280)
            guard !Task.isCancelled, let self else { return }
            self.pendingSingleTapTask = nil
            if self.isDramaMode {
                self.onToggleDramaControls?()
                return
            }
            self.isPaused.toggle()
            self.updatePauseVisual(animated: true)
            self.onTogglePause?(self.isPaused)
        }
    }

    @objc private func didTapDramaPlayPause() {
        isPaused.toggle()
        updatePauseVisual(animated: true)
        onTogglePause?(isPaused)
    }

    @objc private func didTapDramaDanmakuSettings() {
        onTapDramaDanmakuSettings?()
    }

    @objc private func didTapDramaQuality() {
        onTapDramaQuality?(dramaQualityButton)
    }

    @objc private func didTapDramaSpeed() {
        onTapDramaSpeed?(dramaSpeedButton)
    }

    @objc private func handleStageLongPress(_ gesture: UILongPressGestureRecognizer) {
        guard !isLiveRoomMode else { return }
        switch gesture.state {
        case .began:
            cancelPendingTap()
            onSpeedBoostChanged?(true)
        case .ended, .cancelled, .failed:
            onSpeedBoostChanged?(false)
        default:
            break
        }
    }

    @objc private func didTapDanmakuToggle() {
        onToggleDanmaku?()
    }

    @objc private func didTapLiveClose() {
        onLiveClose?()
    }

    @objc private func didTapLiveQuality() {
        onTapLiveQuality?(liveTitleQualityButton)
    }

    @objc private func didTapLiveShare() {
        onShare?(liveShareCircleButton)
    }

    @objc private func didTapAvatar() {
        onOpenCreator?()
    }

    @objc private func didTapFollowDot() {
        onToggleFollow?()
    }

    @objc private func didTapLike() {
        UIView.animate(withDuration: 0.13, animations: {
            self.likeButton.transform = CGAffineTransform(scaleX: 1.24, y: 1.24)
        }, completion: { _ in
            UIView.animate(withDuration: 0.18) {
                self.likeButton.transform = .identity
            }
        })
        onToggleLike?(nil)
    }

    @objc private func didTapComment() {
        onOpenComments?()
    }

    @objc private func didTapCollect() {
        onToggleCollect?()
    }

    @objc private func didTapEpisodes() {
        onOpenEpisodes?()
    }

    @objc private func didTapDramaBarPrimary() {
        onTapDramaBarPrimary?()
    }

    @objc private func didTapDramaBarDetail() {
        onOpenDetail?()
    }

    @objc private func didTapShare() {
        onShare?(shareButton)
    }

    @objc private func didTapCaption() {
        guard canExpandCaption || isCaptionExpanded else { return }
        isCaptionExpanded.toggle()
        captionLabel.numberOfLines = isCaptionExpanded ? 6 : collapsedCaptionLines
        refreshCaptionExpandButton()
        UIView.animate(withDuration: 0.2) {
            self.overlayContainer.layoutIfNeeded()
        }
    }
}

// MARK: - Douyin Live Floating Chat Stream

@MainActor
private final class LiveChatStreamView: UIView {
    private let stack = UIStackView()
    private let fadeMask = CAGradientLayer()
    private var rows: [UIView] = []
    private let maxVisibleRows = 6

    override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        clipsToBounds = true

        stack.axis = .vertical
        stack.alignment = .leading
        stack.spacing = 6
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)

        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor),
            stack.trailingAnchor.constraint(lessThanOrEqualTo: trailingAnchor),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])

        fadeMask.colors = [
            UIColor.clear.cgColor,
            UIColor.black.cgColor,
            UIColor.black.cgColor,
        ]
        fadeMask.locations = [0.0, 0.24, 1.0]
        layer.mask = fadeMask
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        fadeMask.frame = bounds
        CATransaction.commit()
    }

    func clear() {
        rows.forEach { $0.removeFromSuperview() }
        rows.removeAll()
    }

    func setMessages(_ items: [CoreDanmakuItem]) {
        clear()
        for item in items.suffix(maxVisibleRows) {
            append(item)
        }
    }

    func append(_ item: CoreDanmakuItem) {
        let bubble = makeBubble(for: item)
        stack.addArrangedSubview(bubble)
        rows.append(bubble)
        while rows.count > maxVisibleRows {
            let old = rows.removeFirst()
            old.removeFromSuperview()
        }
    }

    private func makeBubble(for item: CoreDanmakuItem) -> UIView {
        let pill = UIView()
        pill.backgroundColor = UIColor.black.withAlphaComponent(0.36)
        pill.layer.cornerRadius = 13
        pill.layer.cornerCurve = .continuous

        let label = UILabel()
        label.numberOfLines = 2
        label.translatesAutoresizingMaskIntoConstraints = false

        let attr = NSMutableAttributedString()
        if !item.badge.isEmpty {
            let badgeAttachment = Self.makeBadgeAttachment(text: item.badge)
            attr.append(NSAttributedString(attachment: badgeAttachment))
            attr.append(NSAttributedString(string: " "))
        }
        if !item.user.isEmpty {
            attr.append(NSAttributedString(
                string: "\(item.user)：",
                attributes: [
                    .font: UIFont.systemFont(ofSize: 13.5, weight: .semibold),
                    .foregroundColor: UIColor(hex: 0x8CE0FF),
                ]
            ))
        }
        attr.append(NSAttributedString(
            string: item.text,
            attributes: [
                .font: UIFont.systemFont(ofSize: 13.5, weight: .medium),
                .foregroundColor: UIColor.white,
            ]
        ))
        let para = NSMutableParagraphStyle()
        para.lineSpacing = 2
        attr.addAttribute(.paragraphStyle, value: para, range: NSRange(location: 0, length: attr.length))
        label.attributedText = attr

        pill.addSubview(label)
        NSLayoutConstraint.activate([
            label.topAnchor.constraint(equalTo: pill.topAnchor, constant: 5),
            label.bottomAnchor.constraint(equalTo: pill.bottomAnchor, constant: -5),
            label.leadingAnchor.constraint(equalTo: pill.leadingAnchor, constant: 9),
            label.trailingAnchor.constraint(equalTo: pill.trailingAnchor, constant: -10),
        ])
        return pill
    }

    private static func makeBadgeAttachment(text: String) -> NSTextAttachment {
        let compact = text
            .replacingOccurrences(of: "荣誉 ", with: "◆ ")
            .replacingOccurrences(of: "粉丝团 ", with: "★ ")
        let font = UIFont.systemFont(ofSize: 10.5, weight: .bold)
        let textSize = (compact as NSString).size(withAttributes: [.font: font])
        let size = CGSize(width: ceil(textSize.width) + 10, height: 17)
        let img = UIGraphicsImageRenderer(size: size).image { ctx in
            let rect = CGRect(origin: .zero, size: size)
            let bg = text.contains("粉丝") ? UIColor(hex: 0x7A5AF8) : UIColor(hex: 0x5B7CFA)
            bg.withAlphaComponent(0.92).setFill()
            UIBezierPath(roundedRect: rect, cornerRadius: 8.5).fill()
            let drawOrigin = CGPoint(x: 5, y: (size.height - textSize.height) / 2)
            (compact as NSString).draw(at: drawOrigin, withAttributes: [
                .font: font,
                .foregroundColor: UIColor.white,
            ])
        }
        let attach = NSTextAttachment()
        attach.image = img
        attach.bounds = CGRect(x: 0, y: -3, width: size.width, height: size.height)
        return attach
    }
}

// MARK: - Douyin-Proportioned Right Rail Icons & Expanded Hit Target

@MainActor
private final class ShortFeedCollectionView: UICollectionView {
    override func touchesShouldCancel(in view: UIView) -> Bool {
        if view is UIControl {
            return true
        }
        return super.touchesShouldCancel(in: view)
    }

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        let hit = super.hitTest(point, with: event)
        if isDecelerating, let hit, Self.isControlOrInsideControl(hit, boundary: self) {
            let pageHeight = bounds.height
            if pageHeight > 0 {
                let targetY = round(contentOffset.y / pageHeight) * pageHeight
                let clampedY = min(max(0, targetY), max(0, contentSize.height - pageHeight))
                if abs(contentOffset.y - clampedY) < 48 {
                    setContentOffset(CGPoint(x: contentOffset.x, y: clampedY), animated: false)
                }
            }
        }
        return hit
    }

    private static func isControlOrInsideControl(_ view: UIView, boundary: UIView) -> Bool {
        var current: UIView? = view
        while let node = current, node !== boundary {
            if node is UIControl { return true }
            current = node.superview
        }
        return false
    }
}

@MainActor
private final class ShortRailActionButton: UIButton {
    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        // Cover both the icon and the count label directly below it, plus generous side padding,
        // so tapping anywhere on a rail item fires reliably on the very first tap.
        CGRect(
            x: bounds.minX - 10,
            y: bounds.minY - 8,
            width: bounds.width + 20,
            height: bounds.height + 28
        ).contains(point)
    }
}

/// Optically harmonized 32x32 rail glyphs tuned to a 2:3 ratio against the 48pt creator avatar,
/// cached once as `static let` images with baked soft drop shadows for zero offscreen rendering at 120fps.
@MainActor
private enum ShortFeedRailGlyphs {
    private static let glyphSize = CGSize(width: 32, height: 32)
    private static let shadowCanvasSize = CGSize(width: 40, height: 40)
    private static let normalInk = UIColor(white: 1.0, alpha: 0.94)
    private static let likedInk = UIColor(hex: 0xFE2C55)
    private static let trackedInk = UIColor(hex: 0xFF4D3D)
    private static let collectedInk = UIColor(hex: 0xFFB020)

    static let heartNormal: UIImage = renderWithBakedShadow(fillColor: normalInk, drawHeart)
    static let heartLiked: UIImage = renderWithBakedShadow(fillColor: likedInk, drawHeart)
    static let heartTracked: UIImage = renderWithBakedShadow(fillColor: trackedInk, drawHeart)
    static let comment: UIImage = renderWithBakedShadow(fillColor: normalInk, drawComment)
    static let starNormal: UIImage = renderWithBakedShadow(fillColor: normalInk, drawStar)
    static let starCollected: UIImage = renderWithBakedShadow(fillColor: collectedInk, drawStar)
    static let share: UIImage = renderWithBakedShadow(fillColor: normalInk, drawShare)
    static let episodes: UIImage = renderWithBakedShadow(fillColor: normalInk, drawEpisodes)

    static let playIndicator: UIImage = {
        let symbol = UIImage(
            systemName: "play.fill",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 56, weight: .semibold)
        )?.withTintColor(UIColor(white: 1.0, alpha: 0.48), renderingMode: .alwaysOriginal)
        let baseSize = symbol?.size ?? CGSize(width: 56, height: 56)
        let pad: CGFloat = 14
        let canvas = CGSize(width: ceil(baseSize.width) + pad * 2, height: ceil(baseSize.height) + pad * 2)
        let format = UIGraphicsImageRendererFormat()
        format.opaque = false
        return UIGraphicsImageRenderer(size: canvas, format: format).image { rendererCtx in
            let ctx = rendererCtx.cgContext
            ctx.setShadow(
                offset: .zero,
                blur: 10,
                color: UIColor.black.withAlphaComponent(0.28).cgColor
            )
            symbol?.draw(in: CGRect(x: pad, y: pad, width: baseSize.width, height: baseSize.height))
        }.withRenderingMode(.alwaysOriginal)
    }()

    private static func drawHeart(_ ctx: CGContext, color: UIColor) {
        let p = UIBezierPath()
        p.move(to: CGPoint(x: 16, y: 28.4))
        p.addCurve(
            to: CGPoint(x: 1.8, y: 12.2),
            controlPoint1: CGPoint(x: 11.4, y: 25.0),
            controlPoint2: CGPoint(x: 1.8, y: 18.8)
        )
        p.addCurve(
            to: CGPoint(x: 9.6, y: 4.4),
            controlPoint1: CGPoint(x: 1.8, y: 7.4),
            controlPoint2: CGPoint(x: 5.2, y: 4.4)
        )
        p.addCurve(
            to: CGPoint(x: 16, y: 8.6),
            controlPoint1: CGPoint(x: 12.7, y: 4.4),
            controlPoint2: CGPoint(x: 14.9, y: 6.1)
        )
        p.addCurve(
            to: CGPoint(x: 22.4, y: 4.4),
            controlPoint1: CGPoint(x: 17.1, y: 6.1),
            controlPoint2: CGPoint(x: 19.3, y: 4.4)
        )
        p.addCurve(
            to: CGPoint(x: 30.2, y: 12.2),
            controlPoint1: CGPoint(x: 26.8, y: 4.4),
            controlPoint2: CGPoint(x: 30.2, y: 7.4)
        )
        p.addCurve(
            to: CGPoint(x: 16, y: 28.4),
            controlPoint1: CGPoint(x: 30.2, y: 18.8),
            controlPoint2: CGPoint(x: 20.6, y: 25.0)
        )
        p.close()
        ctx.setFillColor(color.cgColor)
        p.fill()
    }

    private static func drawComment(_ ctx: CGContext, color: UIColor) {
        // Smooth circular-oval Douyin comment bubble with soft bottom-left tail
        let bubble = UIBezierPath(ovalIn: CGRect(x: 2.0, y: 3.0, width: 28.0, height: 24.4))
        let tail = UIBezierPath()
        tail.move(to: CGPoint(x: 7.0, y: 21.8))
        tail.addQuadCurve(to: CGPoint(x: 3.4, y: 28.2), controlPoint: CGPoint(x: 5.8, y: 26.4))
        tail.addQuadCurve(to: CGPoint(x: 13.8, y: 26.2), controlPoint: CGPoint(x: 9.0, y: 28.4))
        tail.close()

        ctx.setFillColor(color.cgColor)
        bubble.fill()
        tail.fill()

        // Three evenly spaced punched-out center dots
        ctx.setBlendMode(.clear)
        let dotR: CGFloat = 1.9
        let cy: CGFloat = 15.2
        for cx in [10.4, 16.0, 21.6] as [CGFloat] {
            ctx.fillEllipse(in: CGRect(x: cx - dotR, y: cy - dotR, width: dotR * 2, height: dotR * 2))
        }
        ctx.setBlendMode(.normal)
    }

    private static func drawStar(_ ctx: CGContext, color: UIColor) {
        // Soft-tipped rounded 5-point star matching Douyin's plump silhouette
        let center = CGPoint(x: 16, y: 16.4)
        let outerR: CGFloat = 14.2
        let innerR: CGFloat = 6.9
        var vertices: [CGPoint] = []
        for i in 0..<10 {
            let angle = -CGFloat.pi / 2 + CGFloat(i) * (.pi / 5)
            let r = (i % 2 == 0) ? outerR : innerR
            vertices.append(CGPoint(x: center.x + cos(angle) * r, y: center.y + sin(angle) * r))
        }

        let path = UIBezierPath()
        let count = vertices.count
        for i in 0..<count {
            let prev = vertices[(i - 1 + count) % count]
            let curr = vertices[i]
            let next = vertices[(i + 1) % count]
            let cornerRadius: CGFloat = (i % 2 == 0) ? 2.6 : 1.8
            let v1 = CGPoint(x: prev.x - curr.x, y: prev.y - curr.y)
            let v2 = CGPoint(x: next.x - curr.x, y: next.y - curr.y)
            let l1 = hypot(v1.x, v1.y)
            let l2 = hypot(v2.x, v2.y)
            let p1 = CGPoint(x: curr.x + v1.x / l1 * cornerRadius, y: curr.y + v1.y / l1 * cornerRadius)
            let p2 = CGPoint(x: curr.x + v2.x / l2 * cornerRadius, y: curr.y + v2.y / l2 * cornerRadius)
            if i == 0 {
                path.move(to: p1)
            } else {
                path.addLine(to: p1)
            }
            path.addQuadCurve(to: p2, controlPoint: curr)
        }
        path.close()
        ctx.setFillColor(color.cgColor)
        path.fill()
    }

    private static func drawShare(_ ctx: CGContext, color: UIColor) {
        // Sweeping curved forward share arrow matching Douyin's forward icon
        let p = UIBezierPath()
        p.move(to: CGPoint(x: 17.6, y: 4.8))
        p.addLine(to: CGPoint(x: 29.6, y: 14.3))
        p.addQuadCurve(to: CGPoint(x: 29.6, y: 15.9), controlPoint: CGPoint(x: 30.6, y: 15.1))
        p.addLine(to: CGPoint(x: 17.6, y: 25.4))
        p.addQuadCurve(to: CGPoint(x: 16.0, y: 24.4), controlPoint: CGPoint(x: 16.0, y: 26.2))
        p.addLine(to: CGPoint(x: 16.0, y: 19.6))
        p.addCurve(
            to: CGPoint(x: 2.6, y: 26.8),
            controlPoint1: CGPoint(x: 9.8, y: 19.6),
            controlPoint2: CGPoint(x: 5.5, y: 21.8)
        )
        p.addQuadCurve(to: CGPoint(x: 1.8, y: 25.8), controlPoint: CGPoint(x: 1.6, y: 27.3))
        p.addCurve(
            to: CGPoint(x: 16.0, y: 10.6),
            controlPoint1: CGPoint(x: 2.8, y: 15.2),
            controlPoint2: CGPoint(x: 8.6, y: 10.6)
        )
        p.addLine(to: CGPoint(x: 16.0, y: 5.8))
        p.addQuadCurve(to: CGPoint(x: 17.6, y: 4.8), controlPoint: CGPoint(x: 16.0, y: 4.0))
        p.close()
        ctx.setFillColor(color.cgColor)
        p.fill()
    }

    private static func drawEpisodes(_ ctx: CGContext, color: UIColor) {
        // Plump rounded drama stack matching Douyin rail icon weight & softness
        ctx.setFillColor(color.cgColor)
        let topCap = UIBezierPath(roundedRect: CGRect(x: 7.2, y: 3.4, width: 17.6, height: 2.6), cornerRadius: 1.3)
        topCap.fill()
        let card = UIBezierPath(roundedRect: CGRect(x: 3.6, y: 7.6, width: 24.8, height: 20.6), cornerRadius: 5.2)
        card.fill()

        ctx.setBlendMode(.clear)
        let dotX: CGFloat = 8.4
        let barX: CGFloat = 13.0
        let barW: CGFloat = 11.2
        for cy in [13.2, 17.9, 22.6] as [CGFloat] {
            ctx.fillEllipse(in: CGRect(x: dotX - 1.35, y: cy - 1.35, width: 2.7, height: 2.7))
            let bar = UIBezierPath(roundedRect: CGRect(x: barX, y: cy - 1.25, width: barW, height: 2.5), cornerRadius: 1.25)
            bar.fill()
        }
        ctx.setBlendMode(.normal)
    }

    private static func renderWithBakedShadow(fillColor: UIColor, _ draw: @MainActor (CGContext, UIColor) -> Void) -> UIImage {
        let format = UIGraphicsImageRendererFormat()
        format.opaque = false
        let flatGlyph = UIGraphicsImageRenderer(size: glyphSize, format: format).image { rendererCtx in
            draw(rendererCtx.cgContext, fillColor)
        }
        let shadowed = UIGraphicsImageRenderer(size: shadowCanvasSize, format: format).image { rendererCtx in
            let ctx = rendererCtx.cgContext
            ctx.setShadow(
                offset: CGSize(width: 0, height: 1.5),
                blur: 3.5,
                color: UIColor.black.withAlphaComponent(0.34).cgColor
            )
            flatGlyph.draw(at: CGPoint(x: 4, y: 3))
        }
        return shadowed.withRenderingMode(.alwaysOriginal)
    }
}

// MARK: - Ultra-Thin 2pt Hairline Scrubber

@MainActor
private final class ShortFeedScrubberContainerView: UIView {
    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        bounds.insetBy(dx: -8, dy: -16).contains(point)
    }
}

@MainActor
private final class HairlineScrubberView: UIControl {
    var onBeginScrub: (() -> Void)?
    var onValueChanged: ((CGFloat) -> Void)?
    var onEndScrub: ((CGFloat) -> Void)?

    private let trackBackground = UIView()
    private let trackFill = UIView()
    private let thumbDot = UIView()

    private var progress: CGFloat = 0
    private var isDragging = false

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .clear

        trackBackground.backgroundColor = UIColor(white: 1.0, alpha: 0.22)
        trackBackground.isUserInteractionEnabled = false
        addSubview(trackBackground)

        trackFill.backgroundColor = UIColor(white: 1.0, alpha: 0.92)
        trackFill.isUserInteractionEnabled = false
        addSubview(trackFill)

        thumbDot.backgroundColor = .white
        thumbDot.isUserInteractionEnabled = false
        addSubview(thumbDot)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        bounds.insetBy(dx: -8, dy: -16).contains(point)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        layoutTrack()
    }

    func setProgress(_ value: CGFloat) {
        progress = min(max(value, 0), 1)
        layoutTrack()
    }

    private func layoutTrack() {
        let w = bounds.width
        let midY = bounds.midY
        guard w > 0 else { return }

        let trackH: CGFloat = isDragging ? 4 : 2
        let fillW = w * progress
        let dotSize: CGFloat = isDragging ? 11 : 5

        trackBackground.frame = CGRect(x: 0, y: midY - trackH / 2, width: w, height: trackH)
        trackBackground.layer.cornerRadius = trackH / 2

        trackFill.frame = CGRect(x: 0, y: midY - trackH / 2, width: fillW, height: trackH)
        trackFill.layer.cornerRadius = trackH / 2

        let clampedX = min(max(fillW, dotSize / 2), w - dotSize / 2)
        thumbDot.frame = CGRect(x: clampedX - dotSize / 2, y: midY - dotSize / 2, width: dotSize, height: dotSize)
        thumbDot.layer.cornerRadius = dotSize / 2
    }

    override func beginTracking(_ touch: UITouch, with event: UIEvent?) -> Bool {
        isDragging = true
        onBeginScrub?()
        updateProgress(for: touch)
        UIView.animate(withDuration: 0.14) {
            self.layoutTrack()
        }
        return true
    }

    override func continueTracking(_ touch: UITouch, with event: UIEvent?) -> Bool {
        updateProgress(for: touch)
        return true
    }

    override func endTracking(_ touch: UITouch?, with event: UIEvent?) {
        if let touch {
            updateProgress(for: touch)
        }
        finishDragging()
    }

    override func cancelTracking(with event: UIEvent?) {
        finishDragging()
    }

    private func updateProgress(for touch: UITouch) {
        let w = max(bounds.width, 1)
        let x = touch.location(in: self).x
        progress = min(max(x / w, 0), 1)
        layoutTrack()
        onValueChanged?(progress)
    }

    private func finishDragging() {
        isDragging = false
        UIView.animate(withDuration: 0.16) {
            self.layoutTrack()
        }
        onEndScrub?(progress)
    }
}

// MARK: - Native Hongguo Episode Picker Half-Sheet

@MainActor
final class DramaEpisodeSheetController: UIViewController {

    private struct EpisodeRange {
        let title: String
        let episodes: [EpisodeItem]
    }

    private let card: MediaCard
    private let initialDetail: MediaDetailData
    private var displayedCard: MediaCard
    private var allEpisodes: [EpisodeItem]
    private let currentEpisodeIndex: Int
    private let accent: UIColor
    private let interfaceStyle: UIUserInterfaceStyle
    private let loadFullDetail: ((MediaCard) async throws -> MediaDetailData)?
    private let loadSeasonEpisodes: ((MediaCard) async throws -> MediaDetailData)?
    private let onSeasonsLoaded: (([SeasonItem]) -> Void)?
    private let onSelectSeasonEpisode: (MediaCard, MediaDetailData?, Int) -> Void

    private(set) var seasons: [SeasonItem] = []
    private(set) var selectedSeasonIndex = 0
    private var loadedSeasonDetails: [String: MediaDetailData] = [:]
    private var seasonLoadTask: Task<Void, Never>?
    private var fullDetailTask: Task<Void, Never>?

    private var isReversed = false
    private var ranges: [EpisodeRange] = []
    private var selectedRangeIndex = 0

    private let titleLabel = UILabel()
    private let countLabel = UILabel()
    private let sortButton = UIButton(type: .custom)
    private let closeButton = UIButton(type: .system)
    private var seasonCollectionView: UICollectionView!
    private var seasonBarHeightConstraint: NSLayoutConstraint!
    private var rangeCollectionView: UICollectionView!
    private let dividerView = UIView()
    private var gridCollectionView: UICollectionView!
    private let loadingIndicator = UIActivityIndicatorView(style: .medium)

    private let chunkSize = 30

    convenience init(
        card: MediaCard, detail: MediaDetailData, currentEpisodeIndex: Int, accent: UIColor,
        interfaceStyle: UIUserInterfaceStyle = .unspecified, onSelectEpisode: @escaping (Int) -> Void
    ) {
        self.init(card: card, detail: detail, currentEpisodeIndex: currentEpisodeIndex, accent: accent, interfaceStyle: interfaceStyle) { _, _, idx in
            onSelectEpisode(idx)
        }
    }

    init(
        card: MediaCard,
        detail: MediaDetailData,
        currentEpisodeIndex: Int,
        accent: UIColor,
        interfaceStyle: UIUserInterfaceStyle = .unspecified,
        loadFullDetail: ((MediaCard) async throws -> MediaDetailData)? = nil,
        loadSeasonEpisodes: ((MediaCard) async throws -> MediaDetailData)? = nil,
        onSeasonsLoaded: (([SeasonItem]) -> Void)? = nil,
        onSelectSeasonEpisode: @escaping (MediaCard, MediaDetailData?, Int) -> Void
    ) {
        self.card = card
        self.initialDetail = detail
        self.displayedCard = card
        self.loadFullDetail = loadFullDetail
        self.loadSeasonEpisodes = loadSeasonEpisodes
        self.onSeasonsLoaded = onSeasonsLoaded
        self.onSelectSeasonEpisode = onSelectSeasonEpisode
        self.loadedSeasonDetails[card.id] = detail
        let seed: [SeasonItem]
        if detail.seasons.count > 1 {
            seed = detail.seasons
        } else if card.source == .hongguo && detail.routes.count > 1 {
            seed = detail.routes.enumerated().map { idx, route in
                let sid = route.id.hasPrefix("season:") ? String(route.id.dropFirst("season:".count)) : route.id
                let label = route.name.isEmpty ? "第\(idx + 1)季" : route.name
                return SeasonItem(
                    seasonNumber: idx + 1,
                    label: label,
                    title: card.title,
                    episodeCount: route.episodes.count,
                    score: "",
                    ratingCountText: "",
                    heatValueText: "",
                    heatLabel: "",
                    collectCountText: "",
                    description: "",
                    mood: card.artworkMood,
                    monogram: card.artworkMonogram,
                    episodes: route.episodes,
                    seriesId: sid,
                    coverURL: card.coverURL,
                    isUpcoming: false,
                    statusText: ""
                )
            }
        } else {
            seed = HongguoSeasonGrouper.seasonItems(from: card)
        }
        if seed.count > 1 {
            self.seasons = seed
            self.selectedSeasonIndex = detail.seasons.count > 1 && seed.indices.contains(detail.activeSeasonIndex)
                ? detail.activeSeasonIndex
                : (seed.firstIndex { $0.seriesId == card.id || "season:\($0.seriesId)" == detail.resumeRouteId } ?? 0)
        }
        let activeRoute = detail.routes.first(where: { $0.id == detail.resumeRouteId }) ?? detail.routes.first
        let raw = activeRoute?.episodes ?? []
        if raw.isEmpty {
            let count = max(card.totalEpisodes, 1)
            self.allEpisodes = (0..<count).map {
                EpisodeItem(index: $0, id: "ep-\($0)", title: "第\($0 + 1)集", durationSec: max(card.durationSec, 120), isCurrent: $0 == currentEpisodeIndex, badge: "")
            }
        } else {
            self.allEpisodes = raw
        }
        self.currentEpisodeIndex = min(max(0, currentEpisodeIndex), max(0, self.allEpisodes.count - 1))
        self.accent = accent
        self.interfaceStyle = interfaceStyle
        super.init(nibName: nil, bundle: nil)
        rebuildRanges(focusActiveEpisode: true)
    }

    deinit { seasonLoadTask?.cancel(); fullDetailTask?.cancel() }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = interfaceStyle
        view.backgroundColor = Theme.canvas

        setupHeader()
        setupSeasonTabs()
        setupRangeTabs()
        setupEpisodeGrid()
        updateSortButtonTitle()
        loadRemoteSeasonsIfNeeded()

        observeUserInterfaceStyleChange { vc in
            vc.dividerView.backgroundColor = Theme.hairline
            vc.closeButton.backgroundColor = Theme.surfaceElevated
            vc.updateSortButtonTitle()
            vc.seasonCollectionView.reloadData()
            vc.rangeCollectionView.reloadData()
            vc.gridCollectionView.reloadData()
        }
    }

    private func loadRemoteSeasonsIfNeeded() {
        guard initialDetail.seasons.count <= 1, let loadFullDetail else { return }
        fullDetailTask = Task { [weak self, card] in
            guard let full = try? await loadFullDetail(card), !Task.isCancelled, let self, full.seasons.count > 1 else { return }
            self.loadedSeasonDetails[card.id] = full
            self.seasons = full.seasons
            self.selectedSeasonIndex = full.seasons.firstIndex { $0.seriesId == self.displayedCard.id }
                ?? (full.seasons.indices.contains(full.activeSeasonIndex) ? full.activeSeasonIndex : 0)
            self.onSeasonsLoaded?(full.seasons)
            self.seasonCollectionView.isHidden = false
            self.seasonBarHeightConstraint.constant = 34
            self.view.layoutIfNeeded()
            self.seasonCollectionView.reloadData()
        }
    }

    func selectSeason(at index: Int) {
        guard seasons.indices.contains(index), index != selectedSeasonIndex else { return }
        let season = seasons[index]
        guard !season.isUpcoming else { ToastPresenter.show("「\(season.label)」暂未上线", in: self); return }
        selectedSeasonIndex = index
        seasonCollectionView?.reloadData()
        let target = initialDetail.card(for: season)
        displayedCard = target; titleLabel.text = target.title
        if let eps = loadedSeasonDetails[target.id]?.routes.first?.episodes, !eps.isEmpty { applySeasonEpisodes(target, eps); return }
        if !season.episodes.isEmpty { applySeasonEpisodes(target, season.episodes); return }
        guard let loadSeasonEpisodes else { return }
        seasonLoadTask?.cancel()
        allEpisodes = []; ranges = []; countLabel.text = "加载中…"
        rangeCollectionView?.reloadData(); gridCollectionView?.reloadData(); loadingIndicator.startAnimating()
        seasonLoadTask = Task { [weak self] in
            do {
                let fetched = try await loadSeasonEpisodes(target)
                guard !Task.isCancelled, let self, self.displayedCard.id == target.id else { return }
                self.loadedSeasonDetails[target.id] = fetched
                self.loadingIndicator.stopAnimating()
                self.applySeasonEpisodes(target, fetched.routes.first?.episodes ?? [])
            } catch {
                guard !Task.isCancelled, let self, self.displayedCard.id == target.id else { return }
                self.loadingIndicator.stopAnimating(); self.countLabel.text = "加载失败"
                ToastPresenter.show("加载「\(season.label)」失败：\(error.localizedDescription)", in: self)
            }
        }
    }

    private func applySeasonEpisodes(_ target: MediaCard, _ episodes: [EpisodeItem]) {
        allEpisodes = episodes; countLabel.text = "共 \(episodes.count) 集"; isReversed = false
        updateSortButtonTitle(); rebuildRanges(focusActiveEpisode: target.id == card.id)
        rangeCollectionView?.reloadData(); gridCollectionView?.reloadData(); gridCollectionView?.setContentOffset(.zero, animated: false)
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        if ranges.indices.contains(selectedRangeIndex) {
            rangeCollectionView.scrollToItem(
                at: IndexPath(item: selectedRangeIndex, section: 0),
                at: .centeredHorizontally,
                animated: false
            )
        }
    }

    private func rebuildRanges(focusActiveEpisode: Bool) {
        let ordered = isReversed ? Array(allEpisodes.reversed()) : allEpisodes
        var built: [EpisodeRange] = []
        var offset = 0
        while offset < ordered.count {
            let end = min(offset + chunkSize, ordered.count)
            let slice = Array(ordered[offset..<end])
            if let first = slice.first, let last = slice.last {
                let title = first.index == last.index
                    ? "\(first.index + 1)"
                    : "\(first.index + 1)-\(last.index + 1)"
                built.append(EpisodeRange(title: title, episodes: slice))
            }
            offset = end
        }
        ranges = built

        if focusActiveEpisode, let activeRange = built.firstIndex(where: { range in
            range.episodes.contains { $0.index == currentEpisodeIndex }
        }) {
            selectedRangeIndex = activeRange
        } else {
            selectedRangeIndex = 0
        }
    }

    private func setupHeader() {
        titleLabel.text = card.title
        titleLabel.font = .systemFont(ofSize: 16, weight: .semibold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.lineBreakMode = .byTruncatingTail
        titleLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        countLabel.text = "共 \(allEpisodes.count) 集"
        countLabel.font = Theme.Font.tabularMeta(size: 13, weight: .regular)
        countLabel.textColor = Theme.textSecondary
        countLabel.setContentCompressionResistancePriority(.required, for: .horizontal)
        countLabel.setContentHuggingPriority(.required, for: .horizontal)
        countLabel.translatesAutoresizingMaskIntoConstraints = false

        sortButton.contentEdgeInsets = UIEdgeInsets(top: 6, left: 6, bottom: 6, right: 6)
        sortButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        sortButton.setContentHuggingPriority(.required, for: .horizontal)
        sortButton.translatesAutoresizingMaskIntoConstraints = false
        sortButton.addTarget(self, action: #selector(didTapSort), for: .touchUpInside)

        closeButton.setImage(
            UIImage(systemName: "xmark", withConfiguration: UIImage.SymbolConfiguration(pointSize: 12, weight: .semibold)),
            for: .normal
        )
        closeButton.tintColor = Theme.textSecondary
        closeButton.backgroundColor = Theme.surfaceElevated
        closeButton.layer.cornerRadius = 14
        closeButton.clipsToBounds = true
        closeButton.accessibilityLabel = "关闭选集"
        closeButton.translatesAutoresizingMaskIntoConstraints = false
        closeButton.addTarget(self, action: #selector(didTapClose), for: .touchUpInside)

        view.addSubview(titleLabel)
        view.addSubview(countLabel)
        view.addSubview(sortButton)
        view.addSubview(closeButton)

        NSLayoutConstraint.activate([
            titleLabel.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 16),
            titleLabel.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 16),

            countLabel.leadingAnchor.constraint(equalTo: titleLabel.trailingAnchor, constant: 8),
            countLabel.firstBaselineAnchor.constraint(equalTo: titleLabel.firstBaselineAnchor),
            countLabel.trailingAnchor.constraint(lessThanOrEqualTo: sortButton.leadingAnchor, constant: -8),

            closeButton.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -14),
            closeButton.centerYAnchor.constraint(equalTo: titleLabel.centerYAnchor),
            closeButton.widthAnchor.constraint(equalToConstant: 28),
            closeButton.heightAnchor.constraint(equalToConstant: 28),

            sortButton.trailingAnchor.constraint(equalTo: closeButton.leadingAnchor, constant: -8),
            sortButton.centerYAnchor.constraint(equalTo: titleLabel.centerYAnchor),
        ])
    }

    private func setupSeasonTabs() {
        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .horizontal; layout.estimatedItemSize = UICollectionViewFlowLayout.automaticSize
        layout.minimumInteritemSpacing = 14; layout.sectionInset = UIEdgeInsets(top: 0, left: Theme.Space.lg, bottom: 0, right: Theme.Space.lg)
        seasonCollectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        seasonCollectionView.backgroundColor = .clear; seasonCollectionView.showsHorizontalScrollIndicator = false
        seasonCollectionView.accessibilityIdentifier = "dramaEpisodeSheet.seasonBar"
        seasonCollectionView.translatesAutoresizingMaskIntoConstraints = false
        seasonCollectionView.dataSource = self; seasonCollectionView.delegate = self
        seasonCollectionView.register(EpisodeRangeTabCell.self, forCellWithReuseIdentifier: EpisodeRangeTabCell.reuseId)
        seasonCollectionView.isHidden = seasons.count <= 1
        view.addSubview(seasonCollectionView)
        seasonBarHeightConstraint = seasonCollectionView.heightAnchor.constraint(equalToConstant: seasons.count > 1 ? 34 : 0)
        NSLayoutConstraint.activate([
            seasonCollectionView.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 8),
            seasonCollectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            seasonCollectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            seasonBarHeightConstraint,
        ])
    }

    private func setupRangeTabs() {
        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .horizontal
        layout.estimatedItemSize = UICollectionViewFlowLayout.automaticSize
        layout.minimumInteritemSpacing = 18
        layout.minimumLineSpacing = 18
        layout.sectionInset = UIEdgeInsets(top: 0, left: Theme.Space.lg, bottom: 0, right: Theme.Space.lg)

        rangeCollectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        rangeCollectionView.backgroundColor = .clear
        rangeCollectionView.showsHorizontalScrollIndicator = false
        rangeCollectionView.translatesAutoresizingMaskIntoConstraints = false
        rangeCollectionView.dataSource = self
        rangeCollectionView.delegate = self
        rangeCollectionView.register(EpisodeRangeTabCell.self, forCellWithReuseIdentifier: EpisodeRangeTabCell.reuseId)
        view.addSubview(rangeCollectionView)

        dividerView.backgroundColor = Theme.hairline
        dividerView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(dividerView)

        NSLayoutConstraint.activate([
            rangeCollectionView.topAnchor.constraint(equalTo: seasonCollectionView.bottomAnchor, constant: 4),
            rangeCollectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            rangeCollectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            rangeCollectionView.heightAnchor.constraint(equalToConstant: 36),

            dividerView.topAnchor.constraint(equalTo: rangeCollectionView.bottomAnchor),
            dividerView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            dividerView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            dividerView.heightAnchor.constraint(equalToConstant: 1.0 / max(traitCollection.displayScale, 1)),
        ])
    }

    private func setupEpisodeGrid() {
        let itemSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(0.2),
            heightDimension: .absolute(44)
        )
        let item = NSCollectionLayoutItem(layoutSize: itemSize)
        let groupSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(1.0),
            heightDimension: .absolute(44)
        )
        let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: groupSize, repeatingSubitem: item, count: 5)
        group.interItemSpacing = .fixed(8)

        let section = NSCollectionLayoutSection(group: group)
        section.interGroupSpacing = 8
        section.contentInsets = NSDirectionalEdgeInsets(
            top: 14,
            leading: Theme.Space.lg,
            bottom: 24,
            trailing: Theme.Space.lg
        )

        let layout = UICollectionViewCompositionalLayout(section: section)
        gridCollectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        gridCollectionView.backgroundColor = .clear
        gridCollectionView.alwaysBounceVertical = true
        gridCollectionView.translatesAutoresizingMaskIntoConstraints = false
        gridCollectionView.dataSource = self
        gridCollectionView.delegate = self
        gridCollectionView.register(DramaEpisodeGridCell.self, forCellWithReuseIdentifier: DramaEpisodeGridCell.reuseId)
        view.addSubview(gridCollectionView)
        loadingIndicator.hidesWhenStopped = true; loadingIndicator.color = Theme.textSecondary; loadingIndicator.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(loadingIndicator)

        NSLayoutConstraint.activate([
            gridCollectionView.topAnchor.constraint(equalTo: dividerView.bottomAnchor),
            gridCollectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            gridCollectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            gridCollectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            loadingIndicator.centerXAnchor.constraint(equalTo: gridCollectionView.centerXAnchor),
            loadingIndicator.centerYAnchor.constraint(equalTo: gridCollectionView.centerYAnchor),
        ])
    }

    private func updateSortButtonTitle() {
        let ink = Theme.textTertiary.resolvedColor(with: traitCollection)
        let attr = NSMutableAttributedString()
        if let icon = UIImage(
            systemName: "arrow.up.arrow.down",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 10.5, weight: .semibold)
        )?.withTintColor(ink, renderingMode: .alwaysOriginal) {
            let attach = NSTextAttachment()
            attach.image = icon
            attach.bounds = CGRect(x: 0, y: -1, width: 11, height: 10.5)
            attr.append(NSAttributedString(attachment: attach))
            attr.append(NSAttributedString(string: " "))
        }
        attr.append(NSAttributedString(
            string: isReversed ? "倒序" : "正序",
            attributes: [
                .font: UIFont.systemFont(ofSize: 12.5, weight: .medium),
                .foregroundColor: ink,
            ]
        ))
        sortButton.setAttributedTitle(attr, for: .normal)
    }

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func didTapSort() {
        isReversed.toggle()
        updateSortButtonTitle()
        rebuildRanges(focusActiveEpisode: false)
        rangeCollectionView.reloadData()
        gridCollectionView.reloadData()
        if !ranges.isEmpty {
            rangeCollectionView.scrollToItem(at: IndexPath(item: 0, section: 0), at: .left, animated: true)
        }
        gridCollectionView.setContentOffset(.zero, animated: false)
    }

    private var displayedEpisodes: [EpisodeItem] {
        guard ranges.indices.contains(selectedRangeIndex) else { return [] }
        return ranges[selectedRangeIndex].episodes
    }
}

extension DramaEpisodeSheetController: UICollectionViewDataSource, UICollectionViewDelegate {

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        if collectionView === seasonCollectionView { return seasons.count }
        if collectionView === rangeCollectionView {
            return ranges.count
        }
        return displayedEpisodes.count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        if collectionView === seasonCollectionView {
            let cell = collectionView.dequeueReusableCell(withReuseIdentifier: EpisodeRangeTabCell.reuseId, for: indexPath) as! EpisodeRangeTabCell
            let s = seasons[indexPath.item]
            cell.configure(title: s.isUpcoming ? "\(s.label)·待上线" : s.label, selected: indexPath.item == selectedSeasonIndex, accent: accent)
            return cell
        } else if collectionView === rangeCollectionView {
            let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: EpisodeRangeTabCell.reuseId,
                for: indexPath
            ) as! EpisodeRangeTabCell
            let range = ranges[indexPath.item]
            cell.configure(title: range.title, selected: indexPath.item == selectedRangeIndex, accent: accent)
            return cell
        } else {
            let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: DramaEpisodeGridCell.reuseId,
                for: indexPath
            ) as! DramaEpisodeGridCell
            let ep = displayedEpisodes[indexPath.item]
            cell.configure(
                number: ep.index + 1,
                badge: ep.badge,
                isActive: displayedCard.id == card.id && ep.index == currentEpisodeIndex,
                accent: accent,
                onAccentInk: Theme.accentOnFillInk(for: card.source)
            )
            return cell
        }
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        if collectionView === seasonCollectionView {
            selectSeason(at: indexPath.item)
        } else if collectionView === rangeCollectionView {
            guard selectedRangeIndex != indexPath.item else { return }
            selectedRangeIndex = indexPath.item
            rangeCollectionView.reloadData()
            rangeCollectionView.scrollToItem(at: indexPath, at: .centeredHorizontally, animated: true)
            gridCollectionView.reloadData()
            gridCollectionView.setContentOffset(.zero, animated: false)
        } else {
            guard displayedEpisodes.indices.contains(indexPath.item) else { return }
            let episode = displayedEpisodes[indexPath.item]
            let feedback = UISelectionFeedbackGenerator()
            feedback.selectionChanged()
            let pickedCard = displayedCard
            let baseDetail = loadedSeasonDetails[pickedCard.id]
            let pickedDetail = baseDetail.map { seasons.count > 1 && $0.seasons.count < seasons.count ? $0.withSeasons(seasons, activeSeasonIndex: selectedSeasonIndex) : $0 }
            let callback = onSelectSeasonEpisode
            if presentingViewController != nil {
                dismiss(animated: true) { callback(pickedCard, pickedDetail, episode.index) }
            } else {
                callback(pickedCard, pickedDetail, episode.index)
            }
        }
    }
}

private extension MediaDetailData {
    func withSeasons(_ seasons: [SeasonItem], activeSeasonIndex: Int) -> MediaDetailData {
        MediaDetailData(
            card: card, seriesTitle: seriesTitle, seriesMeta: seriesMeta, studioName: studioName,
            description: description, year: year, area: area, tags: tags, actors: actors,
            castMembers: castMembers, seasons: seasons, activeSeasonIndex: activeSeasonIndex,
            originalNovelCard: originalNovelCard, routes: routes, resumeRouteId: resumeRouteId,
            resumeEpisodeIndex: resumeEpisodeIndex, resumePositionSec: resumePositionSec,
            collected: collected, followed: followed, related: related, comments: comments, postBody: postBody
        )
    }
}

// MARK: - Episode Sheet Cells

@MainActor
private final class EpisodeRangeTabCell: UICollectionViewCell {
    static let reuseId = "EpisodeRangeTabCell"

    private let titleLabel = UILabel()
    private let indicator = UIView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        titleLabel.font = Theme.Font.tabularMeta(size: 13.5, weight: .medium)
        titleLabel.textAlignment = .center
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        indicator.layer.cornerRadius = 1.25
        indicator.translatesAutoresizingMaskIntoConstraints = false

        contentView.addSubview(titleLabel)
        contentView.addSubview(indicator)

        NSLayoutConstraint.activate([
            titleLabel.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 6),
            titleLabel.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            titleLabel.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            titleLabel.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -8),

            indicator.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            indicator.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -1),
            indicator.widthAnchor.constraint(equalToConstant: 20),
            indicator.heightAnchor.constraint(equalToConstant: 2.5),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(title: String, selected: Bool, accent: UIColor) {
        titleLabel.text = title
        titleLabel.textColor = selected ? Theme.textPrimary : Theme.textSecondary
        titleLabel.font = Theme.Font.tabularMeta(size: 13.5, weight: selected ? .semibold : .medium)
        indicator.backgroundColor = accent
        indicator.isHidden = !selected
    }
}

@MainActor
private final class DramaEpisodeGridCell: UICollectionViewCell {
    static let reuseId = "DramaEpisodeGridCell"

    private let stack = UIStackView()
    private let playingIcon = UIImageView()
    private let numberLabel = UILabel()
    private let badgeLabel = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        contentView.applyContinuousCorners(10)

        playingIcon.image = UIImage(
            systemName: "play.fill",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 9, weight: .bold)
        )
        playingIcon.isHidden = true

        numberLabel.font = Theme.Font.tabularMeta(size: 15, weight: .medium)
        numberLabel.textAlignment = .center

        stack.axis = .horizontal
        stack.alignment = .center
        stack.spacing = 3
        stack.translatesAutoresizingMaskIntoConstraints = false
        stack.addArrangedSubview(playingIcon)
        stack.addArrangedSubview(numberLabel)
        contentView.addSubview(stack)

        badgeLabel.font = .systemFont(ofSize: 9, weight: .bold)
        badgeLabel.textAlignment = .center
        badgeLabel.isHidden = true
        badgeLabel.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(badgeLabel)

        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),

            badgeLabel.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 3),
            badgeLabel.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -5),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(number: Int, badge: String, isActive: Bool, accent: UIColor, onAccentInk: UIColor) {
        numberLabel.text = "\(number)"
        if isActive {
            contentView.backgroundColor = accent
            numberLabel.textColor = onAccentInk
            numberLabel.font = Theme.Font.tabularMeta(size: 15, weight: .bold)
            playingIcon.tintColor = onAccentInk
            playingIcon.isHidden = false
            badgeLabel.textColor = onAccentInk.withAlphaComponent(0.9)
        } else {
            contentView.backgroundColor = Theme.surfaceElevated
            numberLabel.textColor = Theme.textPrimary
            numberLabel.font = Theme.Font.tabularMeta(size: 15, weight: .medium)
            playingIcon.isHidden = true
            badgeLabel.textColor = accent
        }

        if badge.isEmpty {
            badgeLabel.isHidden = true
        } else {
            badgeLabel.isHidden = false
            badgeLabel.text = badge
        }
    }
}

// MARK: - Helpers

@MainActor
private final class ShortFeedPassThroughView: UIView {
    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        let hit = super.hitTest(point, with: event)
        return hit === self ? nil : hit
    }
}

/// Multi-stop top readability gradient behind the modal player's status bar and floating glass HUD.
@MainActor
private final class ShortFeedTopScrimView: UIView {
    override class var layerClass: AnyClass { CAGradientLayer.self }

    private var gradientLayer: CAGradientLayer { layer as! CAGradientLayer }

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .clear
        gradientLayer.colors = [
            UIColor(white: 0, alpha: 0.54).cgColor,
            UIColor(white: 0, alpha: 0.30).cgColor,
            UIColor(white: 0, alpha: 0.10).cgColor,
            UIColor.clear.cgColor,
        ]
        gradientLayer.locations = [0.0, 0.44, 0.78, 1.0]
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }
}

/// Circular glass control for standalone player top bar actions (Back / Clean Screen).
/// Uses native Liquid Glass on iOS 26+ and falls back to frosted dark glass on iOS 17–25.
@MainActor
private final class ShortFeedGlassCircleButton: UIControl {
    private let effectView = UIVisualEffectView()
    private let fallbackTint = UIView()
    private let iconView = UIImageView()
    private var isActiveState = false

    init(systemName: String) {
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false
        overrideUserInterfaceStyle = .dark

        effectView.isUserInteractionEnabled = false
        effectView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(effectView)

        fallbackTint.isUserInteractionEnabled = false
        fallbackTint.translatesAutoresizingMaskIntoConstraints = false
        effectView.contentView.addSubview(fallbackTint)

        iconView.contentMode = .scaleAspectFit
        iconView.tintColor = .white
        iconView.isUserInteractionEnabled = false
        iconView.translatesAutoresizingMaskIntoConstraints = false
        effectView.contentView.addSubview(iconView)

        NSLayoutConstraint.activate([
            effectView.topAnchor.constraint(equalTo: topAnchor),
            effectView.leadingAnchor.constraint(equalTo: leadingAnchor),
            effectView.trailingAnchor.constraint(equalTo: trailingAnchor),
            effectView.bottomAnchor.constraint(equalTo: bottomAnchor),

            fallbackTint.topAnchor.constraint(equalTo: effectView.contentView.topAnchor),
            fallbackTint.leadingAnchor.constraint(equalTo: effectView.contentView.leadingAnchor),
            fallbackTint.trailingAnchor.constraint(equalTo: effectView.contentView.trailingAnchor),
            fallbackTint.bottomAnchor.constraint(equalTo: effectView.contentView.bottomAnchor),

            iconView.centerXAnchor.constraint(equalTo: effectView.contentView.centerXAnchor),
            iconView.centerYAnchor.constraint(equalTo: effectView.contentView.centerYAnchor),
        ])

        applyGlassStyle(active: false)
        setSymbol(systemName, active: false)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if #unavailable(iOS 26.0) {
            let radius = min(bounds.width, bounds.height) * 0.5
            effectView.layer.cornerRadius = radius
            effectView.clipsToBounds = true
        }
    }

    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        let dx = max(0, (44 - bounds.width) * 0.5)
        let dy = max(0, (44 - bounds.height) * 0.5)
        return bounds.insetBy(dx: -dx, dy: -dy).contains(point)
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14, delay: 0, options: [.allowUserInteraction, .beginFromCurrentState]) {
                self.transform = self.isHighlighted ? CGAffineTransform(scaleX: 0.91, y: 0.91) : .identity
                self.iconView.alpha = self.isHighlighted ? 0.72 : 1.0
            }
        }
    }

    func setSymbol(_ systemName: String, active: Bool) {
        iconView.image = UIImage(
            systemName: systemName,
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 15, weight: .semibold)
        )
        if active != isActiveState {
            isActiveState = active
            applyGlassStyle(active: active)
        }
    }

    private func applyGlassStyle(active: Bool) {
        if #available(iOS 26.0, *) {
            let glass = UIGlassEffect(style: .clear)
            glass.isInteractive = true
            glass.tintColor = active
                ? UIColor(white: 1.0, alpha: 0.24)
                : UIColor(white: 0.06, alpha: 0.24)
            effectView.effect = glass
            effectView.cornerConfiguration = .capsule()
            fallbackTint.isHidden = true
        } else {
            effectView.effect = UIBlurEffect(style: .systemUltraThinMaterialDark)
            effectView.layer.borderWidth = 1.0 / max(traitCollection.displayScale, 1)
            effectView.layer.borderColor = UIColor(white: 1.0, alpha: active ? 0.30 : 0.20).cgColor
            fallbackTint.isHidden = false
            fallbackTint.backgroundColor = active
                ? UIColor(white: 1.0, alpha: 0.16)
                : UIColor(white: 0.06, alpha: 0.22)
        }
    }
}

/// Unified capsule glass container for the modal player's center title / episode or mode badge.
@MainActor
private final class ShortFeedGlassCapsuleControl: UIControl {
    private let effectView = UIVisualEffectView()
    private let fallbackTint = UIView()
    private let interactive: Bool

    var contentContainer: UIView { effectView.contentView }

    init(interactive: Bool) {
        self.interactive = interactive
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false
        overrideUserInterfaceStyle = .dark

        effectView.isUserInteractionEnabled = false
        effectView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(effectView)

        fallbackTint.isUserInteractionEnabled = false
        fallbackTint.translatesAutoresizingMaskIntoConstraints = false
        effectView.contentView.addSubview(fallbackTint)

        NSLayoutConstraint.activate([
            effectView.topAnchor.constraint(equalTo: topAnchor),
            effectView.leadingAnchor.constraint(equalTo: leadingAnchor),
            effectView.trailingAnchor.constraint(equalTo: trailingAnchor),
            effectView.bottomAnchor.constraint(equalTo: bottomAnchor),

            fallbackTint.topAnchor.constraint(equalTo: effectView.contentView.topAnchor),
            fallbackTint.leadingAnchor.constraint(equalTo: effectView.contentView.leadingAnchor),
            fallbackTint.trailingAnchor.constraint(equalTo: effectView.contentView.trailingAnchor),
            fallbackTint.bottomAnchor.constraint(equalTo: effectView.contentView.bottomAnchor),
        ])

        if #available(iOS 26.0, *) {
            let glass = UIGlassEffect(style: .clear)
            glass.isInteractive = interactive
            glass.tintColor = UIColor(white: 0.06, alpha: 0.28)
            effectView.effect = glass
            effectView.cornerConfiguration = .capsule()
            fallbackTint.isHidden = true
        } else {
            effectView.effect = UIBlurEffect(style: .systemUltraThinMaterialDark)
            effectView.layer.borderWidth = 1.0 / max(traitCollection.displayScale, 1)
            effectView.layer.borderColor = UIColor(white: 1.0, alpha: 0.20).cgColor
            fallbackTint.isHidden = false
            fallbackTint.backgroundColor = UIColor(white: 0.06, alpha: 0.24)
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if #unavailable(iOS 26.0) {
            effectView.layer.cornerRadius = min(bounds.width, bounds.height) * 0.5
            effectView.clipsToBounds = true
        }
    }

    override var isHighlighted: Bool {
        didSet {
            guard interactive else { return }
            UIView.animate(withDuration: 0.14, delay: 0, options: [.allowUserInteraction, .beginFromCurrentState]) {
                self.transform = self.isHighlighted ? CGAffineTransform(scaleX: 0.96, y: 0.96) : .identity
                self.contentContainer.alpha = self.isHighlighted ? 0.78 : 1.0
            }
        }
    }
}
