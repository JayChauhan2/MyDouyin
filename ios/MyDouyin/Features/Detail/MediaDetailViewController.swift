import UIKit

@MainActor
final class MediaDetailViewController: UIViewController {

    // MARK: - Mood Canvas Palette

    private struct MoodSurfaceTheme {
        let canvasTint: UIColor
        let actionAccent: UIColor
        let glowTint: UIColor

        static func resolve(for mood: ArtworkMood) -> MoodSurfaceTheme {
            switch mood {
            case .crimsonGold:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x120A0E),
                    actionAccent: UIColor(hex: 0xD9453B),
                    glowTint: UIColor(hex: 0xE6A15C)
                )
            case .indigoMist, .violetNoir:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x0E0E1C),
                    actionAccent: UIColor(hex: 0x5E60EC),
                    glowTint: UIColor(hex: 0x818CF8)
                )
            case .slateCobalt, .midnightCyan:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x0B111C),
                    actionAccent: UIColor(hex: 0x2A74EA),
                    glowTint: UIColor(hex: 0x4DA3FF)
                )
            case .obsidianEmber, .warmOchre:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x120D0B),
                    actionAccent: UIColor(hex: 0xD65B2B),
                    glowTint: UIColor(hex: 0xFF7B4A)
                )
            case .forestJade:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x0A1411),
                    actionAccent: UIColor(hex: 0x1B8E64),
                    glowTint: UIColor(hex: 0x34D399)
                )
            case .coralRose:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x140B11),
                    actionAccent: UIColor(hex: 0xD64272),
                    glowTint: UIColor(hex: 0xFB7299)
                )
            case .inkPorcelain:
                return MoodSurfaceTheme(
                    canvasTint: UIColor(hex: 0x101218),
                    actionAccent: UIColor(hex: 0x5462E6),
                    glowTint: UIColor(hex: 0x93A3C2)
                )
            }
        }
    }

    private enum RelatedShelfItem {
        case originalNovel(MediaCard)
        case season(index: Int, season: SeasonItem)
        case relatedCard(MediaCard)
    }

    // MARK: - State

    private let card: MediaCard
    private let store: AppStore
    private let router: AppRouting
    private var detail: MediaDetailData

    private var selectedSeasonIndex: Int = 0
    private var selectedRouteIndex: Int = 0
    private var selectedRangeIndex: Int = 0
    private var isReversedOrder: Bool = false
    private var isSynopsisExpanded: Bool = false
    private var isStudioFollowed: Bool = false
    private var relatedShelfItems: [RelatedShelfItem] = []
    /// False until the core's detail replaces the hero built from the card.
    private var isDetailLoaded = false
    private var detailTask: Task<Void, Never>?
    /// Cached details for sibling seasons fetched when the user taps another season tab.
    private var loadedSeasonDetails: [String: MediaDetailData] = [:]
    private var seasonLoadTask: Task<Void, Never>?

    private weak var previousPopGestureDelegate: UIGestureRecognizerDelegate?
    private var shareBarButtonItem: UIBarButtonItem?
    private var moreBarButtonItem: UIBarButtonItem?

    private var heroStageHeightConstraint: NSLayoutConstraint?
    private var heroStageMinHeightConstraint: NSLayoutConstraint?
    private var heroArtworkTopConstraint: NSLayoutConstraint?

    // MARK: - Derived Active State

    private var activeSeason: SeasonItem? {
        guard detail.seasons.indices.contains(selectedSeasonIndex) else { return nil }
        return detail.seasons[selectedSeasonIndex]
    }

    private var activeSeasonDetail: MediaDetailData {
        if let sid = activeSeason?.seriesId, !sid.isEmpty, let cached = loadedSeasonDetails[sid] {
            return cached
        }
        return detail
    }

    private var activeSeasonCard: MediaCard {
        guard let season = activeSeason else { return detail.card }
        return loadedSeasonDetails[season.seriesId]?.card ?? detail.card(for: season)
    }

    private var activeMood: ArtworkMood {
        activeSeason?.mood ?? card.artworkMood
    }

    private var moodTheme: MoodSurfaceTheme {
        MoodSurfaceTheme.resolve(for: activeMood)
    }

    private var currentRoute: MediaRoute? {
        let src = activeSeasonDetail
        guard src.routes.indices.contains(selectedRouteIndex) else { return src.routes.first }
        return src.routes[selectedRouteIndex]
    }

    private var activeSeasonEpisodes: [EpisodeItem] {
        if let season = activeSeason {
            if !season.seriesId.isEmpty, let cached = loadedSeasonDetails[season.seriesId] {
                if let routeEps = cached.routes.first(where: { $0.id == "season:\(season.seriesId)" })?.episodes, !routeEps.isEmpty {
                    return routeEps
                }
                return cached.routes.first?.episodes ?? season.episodes
            }
            if !season.seriesId.isEmpty,
               let matchingRoute = detail.routes.first(where: { $0.id == "season:\(season.seriesId)" }),
               !matchingRoute.episodes.isEmpty {
                return matchingRoute.episodes
            }
            if !season.episodes.isEmpty {
                return season.episodes
            }
            if detail.routes.count > 1 && selectedSeasonIndex == detail.activeSeasonIndex {
                return currentRoute?.episodes ?? season.episodes
            }
            return season.episodes
        }
        return currentRoute?.episodes ?? []
    }

    private var orderedEpisodes: [EpisodeItem] {
        let base = activeSeasonEpisodes
        return isReversedOrder ? Array(base.reversed()) : base
    }

    private var isBookshelfMode: Bool {
        card.source.isReaderMode || card.source.isComicMode
    }

    private var effectiveCastMembers: [CastMember] {
        if !detail.castMembers.isEmpty {
            return detail.castMembers
        }
        let moods: [ArtworkMood] = [.slateCobalt, .crimsonGold, .forestJade, .warmOchre, .violetNoir]
        let defaultRole: String
        switch card.source.content {
        case .reader, .comic, .feed: defaultRole = "作者"
        case .audio: defaultRole = "主播"
        case .shortVideo, .drama, .video: defaultRole = card.source.isCreatorCommunity ? "创作者" : "主演"
        }
        return detail.actors.enumerated().map { idx, actor in
            CastMember(
                id: "actor-\(idx)-\(card.id)",
                name: actor,
                role: defaultRole,
                mood: moods[idx % moods.count],
                followed: false
            )
        }
    }

    private var episodeUnit: String {
        switch card.source.content {
        case .reader: return "章"
        case .comic: return "话"
        case .feed: return "篇"
        case .audio: return "期"
        case .shortVideo, .drama, .video: return "集"
        }
    }

    private var resolvedSeriesTitle: String {
        detail.seriesTitle.isEmpty ? card.title : detail.seriesTitle
    }

    private var resolvedStudioName: String {
        detail.studioName.isEmpty ? card.source.label : detail.studioName
    }

    private var targetHeroStageHeight: CGFloat {
        traitCollection.horizontalSizeClass == .regular ? 460 : 420
    }

    // MARK: - Views

    private let scrollView = UIScrollView()
    private let mainStack = UIStackView()

    // Scroll-activated frosted nav bar & title (completely transparent at rest)
    private let navTopScrimView = UIView()
    private let navBlurView = UIVisualEffectView(effect: UIBlurEffect(style: .systemChromeMaterialDark))
    private let navTintOverlayView = UIView()
    private let navHairlineView = UIView()
    private let navTitleContainer = UIView()
    private let navTitleLabel = UILabel()

    // Full-Bleed Cinema Hero Stage
    private let heroStageView = UIView()
    private let heroArtworkContainer = UIView()
    private let heroArtworkView = MediaArtworkView()
    private let heroTopScrimView = GradientOverlayView()
    private let heroBottomDissolveView = GradientOverlayView()

    // Lower-Stage Hero Typography & Primary Action Row
    private let heroOverlayStack = UIStackView()
    private let eyebrowMetaLabel = UILabel()
    private let eyebrowDotLabel = UILabel()
    private let studioFollowButton = QuietTapButton(type: .system)
    private let seriesTitleLabel = UILabel()
    private let metadataControl = DetailPressControl()
    private let metadataStarView = UIImageView()
    private let metadataLabel = UILabel()
    private let primaryActionButton = UIButton(type: .system)
    private let collectButton = FrostedCircleActionButton()
    private let novelButton = FrostedCircleActionButton()
    private let downloadButton = FrostedCircleActionButton()

    // Unified Mood-Tinted Content Surface
    private let contentContainer = UIView()
    private let contentStack = UIStackView()
    /// A post's pictures and text (`MediaDetailData.postBody`), above the synopsis.
    private let postSection = UIStackView()
    /// A post (a Bilibili dynamic, an article) has nothing to play or download.
    private var isPost: Bool { card.destination == .post }
    /// A plugin post is liked from its page when the plugin declares `interact`.
    private var offersLike: Bool { isPost && card.source.capabilities.contains(.interact) }
    private let likeButton = FrostedCircleActionButton()
    private var isLiked = false
    private var likeCountText: String = ""

    // Minimal Season Selector Strip
    private let seasonSection = UIStackView()
    private let seasonTabScrollView = UIScrollView()
    private let seasonTabStack = UIStackView()
    private var seasonTabViews: [SeasonUnderlineTabControl] = []
    private let seasonCaptionLabel = UILabel()

    // Synopsis + Quiet Middle-Dot Tags
    private let infoSection = UIStackView()
    private let synopsisLabel = UILabel()
    private let synopsisToggleButton = QuietTapButton(type: .system)
    private let tagsLabel = UILabel()

    // Routes Section
    private let routesSection = UIStackView()
    private let routesScrollView = UIScrollView()
    private let routesStack = UIStackView()

    // Episodes / Chapters Section
    private let episodesSection = UIStackView()
    private let episodesTitleLabel = UILabel()
    private let episodesCountLabel = UILabel()
    private let refreshCatalogButton = UIButton(type: .system)
    private let orderToggleButton = UIButton(type: .system)
    private var catalogRefreshControl: UIRefreshControl?
    private let rangeScrollView = UIScrollView()
    private let rangeStack = UIStackView()
    private let episodeGridContainer = UIStackView()

    // Cast Section
    private let castSection = UIStackView()
    private let castScrollView = UIScrollView()
    private let castStack = UIStackView()

    // Related Works Shelf
    private let relatedSection = UIStackView()
    private let relatedScrollView = UIScrollView()
    private let relatedStack = UIStackView()

    // Subtle Bottom Comments Row
    private let bottomCommentsContainer = UIView()
    private let bottomCommentsControl = DetailPressControl()
    private let bottomCommentsLabel = UILabel()
    private let detailStatusView = DetailLoadStatusView()
    private let bottomCommentsCountLabel = UILabel()

    // MARK: - Init

    init(card: MediaCard, store: AppStore, router: AppRouting) {
        self.card = card
        self.store = store
        self.router = router
        self.detail = Self.placeholderDetail(for: card)
        super.init(nibName: nil, bundle: nil)

        overrideUserInterfaceStyle = .dark
    }

    /// What the card alone tells: the hero shows at once while the core's detail loads.
    private static func placeholderDetail(for card: MediaCard) -> MediaDetailData {
        MediaDetailData(
            card: card, seriesTitle: card.title, seriesMeta: card.subtitle, studioName: card.author,
            description: "", year: "", area: "", tags: [], actors: [], castMembers: [], seasons: [],
            activeSeasonIndex: 0, originalNovelCard: nil, routes: [], resumeRouteId: "",
            resumeEpisodeIndex: max(0, card.episode - 1), resumePositionSec: card.progressSec,
            collected: false, followed: false, related: [], comments: []
        )
    }

    /// GET /api/v1/modes/{mode}/detail; a failure leaves the hero and offers a retry.
    /// For Fanqie novels, requests `refresh=1` on open and on manual refresh so newly published
    /// chapters appear immediately (#1319).
    private func loadDetail(refresh: Bool? = nil, userInitiated: Bool = false) {
        detailTask?.cancel()
        let shouldRefresh = refresh ?? (card.source == .fanqie)
        let previousEpisodeCount = activeSeasonEpisodes.count
        if !userInitiated {
            detailStatusView.configure(loading: true, message: nil)
        }
        refreshCatalogButton.isEnabled = false
        detailTask = Task { [weak self] in
            guard let self else { return }
            do {
                let loaded = try await self.store.media().detail(for: self.card, refresh: shouldRefresh)
                guard !Task.isCancelled else { return }
                self.catalogRefreshControl?.endRefreshing()
                self.refreshCatalogButton.isEnabled = true
                self.apply(loaded)
                if userInitiated {
                    let newCount = self.activeSeasonEpisodes.count
                    let added = max(0, newCount - previousEpisodeCount)
                    ToastPresenter.show(NovelReaderViewController.tocRefreshToast(addedCount: added), in: self)
                }
            } catch {
                guard !Task.isCancelled else { return }
                self.catalogRefreshControl?.endRefreshing()
                self.refreshCatalogButton.isEnabled = true
                if userInitiated {
                    ToastPresenter.show("刷新目录失败：\(error.localizedDescription)", in: self)
                } else {
                    self.detailStatusView.configure(loading: false, message: "详情加载失败：\(error.localizedDescription)")
                }
            }
        }
    }

    private func apply(_ loaded: MediaDetailData) {
        if handOverToPhotoNote(loaded) { return }
        detail = loaded
        loadedSeasonDetails[loaded.card.id] = loaded
        isDetailLoaded = true
        detailStatusView.configure(loading: false, message: nil)
        selectedSeasonIndex = loaded.seasons.indices.contains(loaded.activeSeasonIndex) ? loaded.activeSeasonIndex : 0
        selectedRouteIndex = loaded.routes.firstIndex(where: { $0.id == loaded.resumeRouteId }) ?? 0
        selectedRangeIndex = loaded.resumeEpisodeIndex >= 30 ? loaded.resumeEpisodeIndex / 30 : 0
        isStudioFollowed = loaded.followed
        if !store.usesMockData {
            store.setCollected(loaded.collected, card: card)
        }
        novelButton.isHidden = loaded.originalNovelCard == nil
        rebuildPost()

        configureStaticHeroContent()
        rebuildSeasonTabs()
        applyActiveSeason(animated: false)
        rebuildCast()
        updateTagsContent()
        refreshStudioFollowState()
        refreshCollectState()
    }

    /// A card whose detail turns out to be a photo note gets the note page in this page's place,
    /// never the series sections.
    private func handOverToPhotoNote(_ loaded: MediaDetailData) -> Bool {
        guard loaded.postBody?.isPhotoNote == true, let nav = navigationController else { return false }
        let note = PhotoNoteViewController(card: card, detail: loaded, store: store, router: router)
        let swap = { [weak self, weak nav] in
            guard let self, let nav, let index = nav.viewControllers.firstIndex(of: self) else { return }
            var stack = nav.viewControllers
            stack[index] = note
            nav.setViewControllers(stack, animated: false)
        }
        // A detail that lands while this page is still sliding in waits for the slide to end.
        if let coordinator = nav.transitionCoordinator {
            coordinator.animate(alongsideTransition: nil) { _ in swap() }
        } else {
            swap()
        }
        return true
    }

    private func loadSeasonDetailIfNeeded(for season: SeasonItem, at index: Int) {
        guard !store.usesMockData,
              !season.seriesId.isEmpty,
              !season.isUpcoming,
              loadedSeasonDetails[season.seriesId] == nil,
              let repository = store.coreRepository else { return }

        seasonLoadTask?.cancel()
        detailStatusView.configure(loading: true, message: "正在加载「\(season.label)」选集…")
        let targetCard = activeSeasonCard
        let expectedId = season.seriesId
        seasonLoadTask = Task { [weak self] in
            do {
                let fetched = try await repository.detail(for: targetCard)
                guard !Task.isCancelled, let self else { return }
                self.loadedSeasonDetails[expectedId] = fetched
                if !self.store.usesMockData {
                    self.store.setCollected(fetched.collected, card: fetched.card)
                }
                self.detailStatusView.configure(loading: false, message: nil)
                if self.selectedSeasonIndex == index {
                    self.selectedRouteIndex = 0
                    self.selectedRangeIndex = fetched.resumeEpisodeIndex >= 30 ? fetched.resumeEpisodeIndex / 30 : 0
                    self.applyActiveSeason(animated: false)
                }
            } catch {
                guard !Task.isCancelled, let self else { return }
                self.detailStatusView.configure(loading: false, message: nil)
                if self.selectedSeasonIndex == index {
                    ToastPresenter.show("加载 \(season.label) 失败：\(error.localizedDescription)", in: self)
                }
            }
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var preferredStatusBarStyle: UIStatusBarStyle {
        .lightContent
    }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = .dark
        view.backgroundColor = moodTheme.canvasTint

        configureNavigationChrome()
        setupLayout()
        configureStaticHeroContent()
        rebuildSeasonTabs()
        applyActiveSeason(animated: false)
        rebuildCast()
        updateTagsContent()
        refreshStudioFollowState()
        refreshCollectState()
        refreshMoreMenu()
        loadDetail()

        observeHorizontalSizeClassChange { vc in
            vc.updateHeroStageHeightForTraits()
        }

        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleLibraryDidChange),
            name: .myDouyinLibraryDidChange,
            object: store
        )
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        navigationController?.setNavigationBarHidden(false, animated: animated)
        applyDarkNavBarTint()
        setNeedsStatusBarAppearanceUpdate()
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        if let nav = navigationController, nav.viewControllers.count > 1,
           let pop = nav.interactivePopGestureRecognizer {
            pop.isEnabled = true
            if pop.delegate !== self {
                previousPopGestureDelegate = pop.delegate
                pop.delegate = self
            }
        }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)

        if let nav = navigationController {
            let pop = nav.interactivePopGestureRecognizer
            let shouldRestorePop = pop?.delegate === self
            let savedDelegate = previousPopGestureDelegate
            let fallbackTint = Theme.accent(for: store.activeMode)

            let restoreIfLeavingDetail: () -> Void = { [weak self, weak nav, weak pop] in
                guard let nav else { return }
                let stillInDetail = nav.topViewController is MediaDetailViewController
                if !stillInDetail {
                    nav.navigationBar.overrideUserInterfaceStyle = .unspecified
                    nav.navigationBar.tintColor = fallbackTint
                    nav.navigationBar.barStyle = .default
                }
                if shouldRestorePop, pop?.delegate === self {
                    pop?.delegate = savedDelegate
                    self?.previousPopGestureDelegate = nil
                }
            }

            if let coordinator = transitionCoordinator {
                coordinator.animate(alongsideTransition: { _ in
                    if !(nav.topViewController is MediaDetailViewController) {
                        nav.navigationBar.tintColor = fallbackTint
                        nav.navigationBar.overrideUserInterfaceStyle = .unspecified
                    }
                }, completion: { [weak self] context in
                    if context.isCancelled {
                        self?.applyDarkNavBarTint()
                    } else {
                        restoreIfLeavingDetail()
                    }
                })
            } else {
                restoreIfLeavingDetail()
            }
        }
    }

    override func viewSafeAreaInsetsDidChange() {
        super.viewSafeAreaInsetsDidChange()
        scrollView.contentInset.bottom = max(28, view.safeAreaInsets.bottom + 24)
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        updateScrollChrome(for: scrollView.contentOffset.y)
    }

    // MARK: - Navigation Chrome

    private func configureNavigationChrome() {
        navigationItem.largeTitleDisplayMode = .never
        navigationItem.title = ""
        navigationItem.backButtonDisplayMode = .minimal

        navTitleContainer.clipsToBounds = false

        navTitleLabel.text = resolvedSeriesTitle
        navTitleLabel.font = .systemFont(ofSize: 16, weight: .semibold)
        navTitleLabel.textColor = .white
        navTitleLabel.textAlignment = .center
        navTitleLabel.lineBreakMode = .byTruncatingTail
        navTitleLabel.alpha = 0
        navTitleLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        navTitleLabel.translatesAutoresizingMaskIntoConstraints = false
        navTitleContainer.addSubview(navTitleLabel)

        NSLayoutConstraint.activate([
            navTitleLabel.topAnchor.constraint(equalTo: navTitleContainer.topAnchor),
            navTitleLabel.bottomAnchor.constraint(equalTo: navTitleContainer.bottomAnchor),
            navTitleLabel.leadingAnchor.constraint(equalTo: navTitleContainer.leadingAnchor),
            navTitleLabel.trailingAnchor.constraint(equalTo: navTitleContainer.trailingAnchor),
        ])
        navigationItem.titleView = navTitleContainer

        let transparent = UINavigationBarAppearance()
        transparent.configureWithTransparentBackground()
        transparent.backgroundColor = .clear
        transparent.backgroundEffect = nil
        transparent.shadowColor = .clear
        transparent.titleTextAttributes = [.foregroundColor: UIColor.white]
        transparent.buttonAppearance.normal.titleTextAttributes = [.foregroundColor: UIColor.white]
        transparent.doneButtonAppearance.normal.titleTextAttributes = [.foregroundColor: UIColor.white]
        transparent.backButtonAppearance.normal.titleTextAttributes = [.foregroundColor: UIColor.clear]

        navigationItem.standardAppearance = transparent
        navigationItem.compactAppearance = transparent
        navigationItem.scrollEdgeAppearance = transparent
        if #available(iOS 15.0, *) {
            navigationItem.compactScrollEdgeAppearance = transparent
        }

        let isModalRoot = navigationController?.viewControllers.first === self && presentingViewController != nil
        if isModalRoot {
            let closeItem = UIBarButtonItem(
                image: UIImage(
                    systemName: "xmark",
                    withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .semibold)
                ),
                style: .plain,
                target: self,
                action: #selector(didTapClose)
            )
            closeItem.tintColor = .white
            closeItem.accessibilityLabel = "关闭"
            navigationItem.leftBarButtonItem = closeItem
        } else {
            let backItem = UIBarButtonItem(
                image: UIImage(
                    systemName: "chevron.left",
                    withConfiguration: UIImage.SymbolConfiguration(pointSize: 17, weight: .semibold)
                ),
                style: .plain,
                target: self,
                action: #selector(didTapBack)
            )
            backItem.tintColor = .white
            backItem.accessibilityLabel = "返回"
            navigationItem.leftBarButtonItem = backItem
        }

        let commentItem = UIBarButtonItem(
            image: UIImage(
                systemName: "bubble.right",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .medium)
            ),
            style: .plain,
            target: self,
            action: #selector(didTapComments)
        )
        commentItem.tintColor = .white
        commentItem.accessibilityLabel = isBookshelfMode ? "书评" : "剧评"

        let shareItem = UIBarButtonItem(
            image: UIImage(
                systemName: "square.and.arrow.up",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .medium)
            ),
            style: .plain,
            target: self,
            action: #selector(didTapShare)
        )
        shareItem.tintColor = .white
        shareItem.accessibilityLabel = "分享"
        shareBarButtonItem = shareItem

        let moreItem = UIBarButtonItem(
            image: UIImage(
                systemName: "ellipsis",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .semibold)
            ),
            menu: makeMoreMenu()
        )
        moreItem.tintColor = .white
        moreItem.accessibilityLabel = "更多选项"
        moreBarButtonItem = moreItem

        // UIKit lays out rightBarButtonItems right-to-left: [Comment] [Share] [Ellipsis]
        navigationItem.rightBarButtonItems = [moreItem, shareItem, commentItem]
    }

    private func applyDarkNavBarTint() {
        guard let navBar = navigationController?.navigationBar else { return }
        navBar.overrideUserInterfaceStyle = .dark
        navBar.tintColor = .white
        navBar.barStyle = .black
    }

    private func makeMoreMenu() -> UIMenu {
        let collected = store.isCollected(activeSeasonCard)
        let collectLabel = collected
            ? (isBookshelfMode ? "移出书架" : "取消追剧 / 收藏")
            : (isBookshelfMode ? "加入书架" : "追剧 / 收藏")

        var actions: [UIAction] = [
            UIAction(
                title: collectLabel,
                image: UIImage(systemName: collected ? "star.slash" : "star")
            ) { [weak self] _ in
                self?.didTapCollect()
            },
            UIAction(
                title: isStudioFollowed ? "取消关注 \(resolvedStudioName)" : "关注 \(resolvedStudioName)",
                image: UIImage(systemName: isStudioFollowed ? "person.badge.minus" : "person.badge.plus")
            ) { [weak self] _ in
                self?.didTapStudioFollow()
            },
            UIAction(
                title: isBookshelfMode ? "查看书评" : "查看剧评",
                image: UIImage(systemName: "bubble.right")
            ) { [weak self] _ in
                self?.didTapComments()
            },
        ]

        if canDownload {
            actions.append(UIAction(title: "离线下载", image: UIImage(systemName: "arrow.down.to.line")) { [weak self] _ in
                self?.didTapDownload()
            })
        }

        if detail.originalNovelCard != nil {
            actions.append(
                UIAction(
                    title: "阅读原著小说",
                    image: UIImage(systemName: "book")
                ) { [weak self] _ in
                    self?.didTapOriginalNovel()
                }
            )
        }

        actions.append(
            UIAction(
                title: "分享给好友",
                image: UIImage(systemName: "square.and.arrow.up")
            ) { [weak self] _ in
                self?.didTapShare()
            }
        )

        return UIMenu(children: actions)
    }

    private func refreshMoreMenu() {
        moreBarButtonItem?.menu = makeMoreMenu()
    }

    // MARK: - Layout Setup

    private func setupLayout() {
        scrollView.translatesAutoresizingMaskIntoConstraints = false
        scrollView.backgroundColor = .clear
        scrollView.alwaysBounceVertical = true
        scrollView.showsVerticalScrollIndicator = false
        scrollView.contentInsetAdjustmentBehavior = .never
        scrollView.contentInset = UIEdgeInsets(top: 0, left: 0, bottom: 32, right: 0)
        scrollView.delegate = self
        if card.source == .fanqie {
            let refreshControl = UIRefreshControl()
            refreshControl.tintColor = .white
            refreshControl.addTarget(self, action: #selector(didPullToRefreshCatalog), for: .valueChanged)
            scrollView.refreshControl = refreshControl
            catalogRefreshControl = refreshControl
        }
        view.addSubview(scrollView)

        let contentGuide = scrollView.contentLayoutGuide
        let frameGuide = scrollView.frameLayoutGuide

        mainStack.axis = .vertical
        mainStack.alignment = .fill
        mainStack.spacing = 0
        mainStack.translatesAutoresizingMaskIntoConstraints = false
        scrollView.addSubview(mainStack)

        let heroStage = buildHeroCinemaStage()
        let contentBody = buildContentContainer()

        mainStack.addArrangedSubview(heroStage)
        mainStack.addArrangedSubview(contentBody)

        // Scroll-activated subtle frosted nav bar (completely invisible at rest)
        navTopScrimView.translatesAutoresizingMaskIntoConstraints = false
        navTopScrimView.isUserInteractionEnabled = false
        navTopScrimView.alpha = 0
        view.addSubview(navTopScrimView)

        navBlurView.alpha = 0.88
        navBlurView.translatesAutoresizingMaskIntoConstraints = false
        navTopScrimView.addSubview(navBlurView)

        navTintOverlayView.translatesAutoresizingMaskIntoConstraints = false
        navTopScrimView.addSubview(navTintOverlayView)

        navHairlineView.backgroundColor = UIColor(white: 1.0, alpha: 0.10)
        navHairlineView.translatesAutoresizingMaskIntoConstraints = false
        navTopScrimView.addSubview(navHairlineView)

        NSLayoutConstraint.activate([
            scrollView.topAnchor.constraint(equalTo: view.topAnchor),
            scrollView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            scrollView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            scrollView.bottomAnchor.constraint(equalTo: view.bottomAnchor),

            mainStack.topAnchor.constraint(equalTo: contentGuide.topAnchor),
            mainStack.leadingAnchor.constraint(equalTo: frameGuide.leadingAnchor),
            mainStack.trailingAnchor.constraint(equalTo: frameGuide.trailingAnchor),
            mainStack.bottomAnchor.constraint(equalTo: contentGuide.bottomAnchor),

            navTopScrimView.topAnchor.constraint(equalTo: view.topAnchor),
            navTopScrimView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            navTopScrimView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            navTopScrimView.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),

            navBlurView.topAnchor.constraint(equalTo: navTopScrimView.topAnchor),
            navBlurView.leadingAnchor.constraint(equalTo: navTopScrimView.leadingAnchor),
            navBlurView.trailingAnchor.constraint(equalTo: navTopScrimView.trailingAnchor),
            navBlurView.bottomAnchor.constraint(equalTo: navTopScrimView.bottomAnchor),

            navTintOverlayView.topAnchor.constraint(equalTo: navTopScrimView.topAnchor),
            navTintOverlayView.leadingAnchor.constraint(equalTo: navTopScrimView.leadingAnchor),
            navTintOverlayView.trailingAnchor.constraint(equalTo: navTopScrimView.trailingAnchor),
            navTintOverlayView.bottomAnchor.constraint(equalTo: navTopScrimView.bottomAnchor),

            navHairlineView.leadingAnchor.constraint(equalTo: navTopScrimView.leadingAnchor),
            navHairlineView.trailingAnchor.constraint(equalTo: navTopScrimView.trailingAnchor),
            navHairlineView.bottomAnchor.constraint(equalTo: navTopScrimView.bottomAnchor),
            navHairlineView.heightAnchor.constraint(equalToConstant: 0.5),
        ])
    }

    private func updateHeroStageHeightForTraits() {
        let height = targetHeroStageHeight
        heroStageHeightConstraint?.constant = height
        heroStageMinHeightConstraint?.constant = height
    }

    // MARK: - Section Builders

    private func buildHeroCinemaStage() -> UIView {
        heroStageView.translatesAutoresizingMaskIntoConstraints = false
        heroStageView.backgroundColor = .clear
        heroStageView.clipsToBounds = false

        // Stretchy edge-to-edge unblurred cinema backdrop
        heroArtworkContainer.translatesAutoresizingMaskIntoConstraints = false
        heroArtworkContainer.clipsToBounds = true
        heroArtworkContainer.isUserInteractionEnabled = false
        heroStageView.addSubview(heroArtworkContainer)

        heroArtworkView.translatesAutoresizingMaskIntoConstraints = false
        heroArtworkView.applyContinuousCorners(0)
        heroArtworkView.isUserInteractionEnabled = false
        heroArtworkContainer.addSubview(heroArtworkView)

        // Top subtle scrim (110pt, black@0.48 -> clear) behind status bar & floating glass nav buttons
        heroTopScrimView.translatesAutoresizingMaskIntoConstraints = false
        heroTopScrimView.isUserInteractionEnabled = false
        heroTopScrimView.configure(
            colors: [
                UIColor(white: 0.0, alpha: 0.48),
                UIColor(white: 0.0, alpha: 0.20),
                UIColor.clear,
            ],
            locations: [0.0, 0.52, 1.0],
            animated: false
        )
        heroArtworkContainer.addSubview(heroTopScrimView)

        // Silky 240pt multi-stop atmospheric dissolve into deep mood canvas (zero cutoff seam)
        heroBottomDissolveView.translatesAutoresizingMaskIntoConstraints = false
        heroBottomDissolveView.isUserInteractionEnabled = false
        heroArtworkContainer.addSubview(heroBottomDissolveView)

        // Lower-stage editorial typography & single primary action row
        heroOverlayStack.axis = .vertical
        heroOverlayStack.alignment = .fill
        heroOverlayStack.spacing = 0
        heroOverlayStack.translatesAutoresizingMaskIntoConstraints = false
        heroStageView.addSubview(heroOverlayStack)

        // 1. Quiet eyebrow row: "红果剧场 · 更新至 4 季 · 关注"
        let eyebrowRow = UIStackView()
        eyebrowRow.axis = .horizontal
        eyebrowRow.alignment = .center
        eyebrowRow.spacing = 5

        eyebrowMetaLabel.font = .systemFont(ofSize: 12.5, weight: .medium)
        eyebrowMetaLabel.textColor = UIColor(white: 1.0, alpha: 0.72)
        eyebrowMetaLabel.numberOfLines = 1
        eyebrowMetaLabel.lineBreakMode = .byTruncatingTail
        eyebrowMetaLabel.layer.shadowColor = UIColor.black.cgColor
        eyebrowMetaLabel.layer.shadowOpacity = 0.45
        eyebrowMetaLabel.layer.shadowRadius = 4
        eyebrowMetaLabel.layer.shadowOffset = CGSize(width: 0, height: 1)
        eyebrowMetaLabel.setContentHuggingPriority(.defaultHigh, for: .horizontal)
        eyebrowMetaLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)

        eyebrowDotLabel.text = "·"
        eyebrowDotLabel.font = .systemFont(ofSize: 12.5, weight: .medium)
        eyebrowDotLabel.textColor = UIColor(white: 1.0, alpha: 0.42)
        eyebrowDotLabel.setContentHuggingPriority(.required, for: .horizontal)
        eyebrowDotLabel.setContentCompressionResistancePriority(.required, for: .horizontal)

        var followConfig = UIButton.Configuration.plain()
        followConfig.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 2, bottom: 2, trailing: 4)
        studioFollowButton.configuration = followConfig
        studioFollowButton.layer.shadowColor = UIColor.black.cgColor
        studioFollowButton.layer.shadowOpacity = 0.45
        studioFollowButton.layer.shadowRadius = 4
        studioFollowButton.layer.shadowOffset = CGSize(width: 0, height: 1)
        studioFollowButton.setContentHuggingPriority(.required, for: .horizontal)
        studioFollowButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        studioFollowButton.addTarget(self, action: #selector(didTapStudioFollow), for: .touchUpInside)

        eyebrowRow.addArrangedSubview(eyebrowMetaLabel)
        eyebrowRow.addArrangedSubview(eyebrowDotLabel)
        eyebrowRow.addArrangedSubview(studioFollowButton)
        eyebrowRow.addArrangedSubview(UIView())

        // 2. Series Title (appears ONCE on the entire page)
        seriesTitleLabel.font = .systemFont(ofSize: 25, weight: .bold)
        seriesTitleLabel.textColor = .white
        seriesTitleLabel.numberOfLines = 2
        seriesTitleLabel.lineBreakMode = .byTruncatingTail
        seriesTitleLabel.layer.shadowColor = UIColor.black.cgColor
        seriesTitleLabel.layer.shadowOpacity = 0.36
        seriesTitleLabel.layer.shadowRadius = 6
        seriesTitleLabel.layer.shadowOffset = CGSize(width: 0, height: 2)

        // 3. Compact Single-Line Cinema Metadata (tappable rating opens comments)
        metadataControl.translatesAutoresizingMaskIntoConstraints = false
        metadataControl.addTarget(self, action: #selector(didTapComments), for: .touchUpInside)
        metadataControl.accessibilityHint = isBookshelfMode ? "双击查看全部书评" : "双击查看全部剧评"

        let metadataRow = UIStackView()
        metadataRow.axis = .horizontal
        metadataRow.alignment = .center
        metadataRow.spacing = 4.5
        metadataRow.isUserInteractionEnabled = false
        metadataRow.translatesAutoresizingMaskIntoConstraints = false

        metadataStarView.image = UIImage(
            systemName: "star.fill",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 11.5, weight: .semibold)
        )
        metadataStarView.tintColor = UIColor(hex: 0xFFCA4B)
        metadataStarView.setContentHuggingPriority(.required, for: .horizontal)
        metadataStarView.setContentCompressionResistancePriority(.required, for: .horizontal)

        metadataLabel.font = Theme.Font.tabularMeta(size: 13, weight: .medium)
        metadataLabel.textColor = UIColor(white: 1.0, alpha: 0.78)
        metadataLabel.numberOfLines = 1
        metadataLabel.adjustsFontSizeToFitWidth = true
        metadataLabel.minimumScaleFactor = 0.82
        metadataLabel.lineBreakMode = .byTruncatingTail
        metadataLabel.setContentHuggingPriority(.defaultLow, for: .horizontal)
        metadataLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)

        metadataRow.addArrangedSubview(metadataStarView)
        metadataRow.addArrangedSubview(metadataLabel)
        metadataControl.addSubview(metadataRow)

        NSLayoutConstraint.activate([
            metadataRow.topAnchor.constraint(equalTo: metadataControl.topAnchor, constant: 2),
            metadataRow.bottomAnchor.constraint(equalTo: metadataControl.bottomAnchor, constant: -2),
            metadataRow.leadingAnchor.constraint(equalTo: metadataControl.leadingAnchor),
            metadataRow.trailingAnchor.constraint(lessThanOrEqualTo: metadataControl.trailingAnchor),
        ])

        // 4. Primary Action Row (12pt below metadata)
        let actionRow = UIStackView()
        actionRow.axis = .horizontal
        actionRow.alignment = .center
        actionRow.spacing = 10

        var primaryConfig = UIButton.Configuration.filled()
        primaryConfig.baseForegroundColor = .white
        primaryConfig.cornerStyle = .capsule
        primaryConfig.imagePadding = 7
        primaryConfig.titleLineBreakMode = .byClipping
        primaryConfig.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 18, bottom: 0, trailing: 20)
        primaryActionButton.configuration = primaryConfig
        primaryActionButton.titleLabel?.numberOfLines = 1
        primaryActionButton.titleLabel?.adjustsFontSizeToFitWidth = true
        primaryActionButton.titleLabel?.minimumScaleFactor = 0.84
        primaryActionButton.layer.shadowColor = UIColor.black.cgColor
        primaryActionButton.layer.shadowOpacity = 0.30
        primaryActionButton.layer.shadowRadius = 10
        primaryActionButton.layer.shadowOffset = CGSize(width: 0, height: 4)
        primaryActionButton.setContentHuggingPriority(.defaultLow, for: .horizontal)
        primaryActionButton.setContentCompressionResistancePriority(.defaultHigh, for: .horizontal)
        primaryActionButton.addTarget(self, action: #selector(didTapPrimaryAction), for: .touchUpInside)
        primaryActionButton.translatesAutoresizingMaskIntoConstraints = false
        primaryActionButton.isHidden = isPost

        collectButton.addTarget(self, action: #selector(didTapCollect), for: .touchUpInside)

        likeButton.isHidden = !offersLike
        likeButton.addTarget(self, action: #selector(didTapLike), for: .touchUpInside)
        likeCountText = card.likeCountText
        refreshLikeState()

        novelButton.configure(
            symbolName: "book",
            tint: .white,
            highlightedBorder: false
        )
        novelButton.accessibilityLabel = "阅读原著小说"
        novelButton.isHidden = (detail.originalNovelCard == nil)
        novelButton.addTarget(self, action: #selector(didTapOriginalNovel), for: .touchUpInside)

        downloadButton.configure(symbolName: "arrow.down.to.line", tint: .white, highlightedBorder: false)
        downloadButton.accessibilityLabel = "下载"
        downloadButton.isHidden = !canDownload || isPost
        downloadButton.addTarget(self, action: #selector(didTapDownload), for: .touchUpInside)

        actionRow.addArrangedSubview(primaryActionButton)
        actionRow.addArrangedSubview(likeButton)
        actionRow.addArrangedSubview(collectButton)
        actionRow.addArrangedSubview(downloadButton)
        actionRow.addArrangedSubview(novelButton)

        heroOverlayStack.addArrangedSubview(eyebrowRow)
        heroOverlayStack.setCustomSpacing(6, after: eyebrowRow)
        heroOverlayStack.addArrangedSubview(seriesTitleLabel)
        heroOverlayStack.setCustomSpacing(8, after: seriesTitleLabel)
        heroOverlayStack.addArrangedSubview(metadataControl)
        heroOverlayStack.setCustomSpacing(12, after: metadataControl)
        heroOverlayStack.addArrangedSubview(actionRow)

        let stageHeight = targetHeroStageHeight
        let exactHeight = heroStageView.heightAnchor.constraint(equalToConstant: stageHeight)
        exactHeight.priority = .defaultHigh
        let minHeight = heroStageView.heightAnchor.constraint(greaterThanOrEqualToConstant: stageHeight)
        let artworkTop = heroArtworkContainer.topAnchor.constraint(equalTo: heroStageView.topAnchor)

        heroStageHeightConstraint = exactHeight
        heroStageMinHeightConstraint = minHeight
        heroArtworkTopConstraint = artworkTop

        NSLayoutConstraint.activate([
            exactHeight,
            minHeight,

            artworkTop,
            heroArtworkContainer.leadingAnchor.constraint(equalTo: heroStageView.leadingAnchor),
            heroArtworkContainer.trailingAnchor.constraint(equalTo: heroStageView.trailingAnchor),
            heroArtworkContainer.bottomAnchor.constraint(equalTo: heroStageView.bottomAnchor),

            heroArtworkView.topAnchor.constraint(equalTo: heroArtworkContainer.topAnchor),
            heroArtworkView.leadingAnchor.constraint(equalTo: heroArtworkContainer.leadingAnchor),
            heroArtworkView.trailingAnchor.constraint(equalTo: heroArtworkContainer.trailingAnchor),
            heroArtworkView.bottomAnchor.constraint(equalTo: heroArtworkContainer.bottomAnchor),

            heroTopScrimView.topAnchor.constraint(equalTo: heroArtworkContainer.topAnchor),
            heroTopScrimView.leadingAnchor.constraint(equalTo: heroArtworkContainer.leadingAnchor),
            heroTopScrimView.trailingAnchor.constraint(equalTo: heroArtworkContainer.trailingAnchor),
            heroTopScrimView.heightAnchor.constraint(equalToConstant: 110),

            heroBottomDissolveView.leadingAnchor.constraint(equalTo: heroArtworkContainer.leadingAnchor),
            heroBottomDissolveView.trailingAnchor.constraint(equalTo: heroArtworkContainer.trailingAnchor),
            // 1pt overlap prevents any sub-pixel seam between the dissolve and the mood canvas below
            heroBottomDissolveView.bottomAnchor.constraint(equalTo: heroArtworkContainer.bottomAnchor, constant: 1),
            heroBottomDissolveView.heightAnchor.constraint(equalToConstant: 240),

            heroOverlayStack.topAnchor.constraint(greaterThanOrEqualTo: heroStageView.topAnchor, constant: 120),
            heroOverlayStack.leadingAnchor.constraint(equalTo: heroStageView.leadingAnchor, constant: 20),
            heroOverlayStack.trailingAnchor.constraint(equalTo: heroStageView.trailingAnchor, constant: -20),
            heroOverlayStack.bottomAnchor.constraint(equalTo: heroStageView.bottomAnchor, constant: -16),

            primaryActionButton.heightAnchor.constraint(equalToConstant: 46),
        ])

        return heroStageView
    }

    private func buildContentContainer() -> UIView {
        contentContainer.translatesAutoresizingMaskIntoConstraints = false
        contentContainer.clipsToBounds = true

        contentStack.axis = .vertical
        contentStack.alignment = .fill
        contentStack.spacing = 24
        contentStack.translatesAutoresizingMaskIntoConstraints = false
        contentContainer.addSubview(contentStack)

        let seasonBlock = buildSeasonSelectorSection()
        let infoBlock = buildInfoSection()
        let routesBlock = buildRoutesSection()
        let episodesBlock = buildEpisodesSection()
        let castBlock = buildCastSection()
        let relatedBlock = buildRelatedSection()
        let bottomCommentsRow = buildBottomCommentsRow()

        detailStatusView.onRetry = { [weak self] in self?.loadDetail() }
        postSection.axis = .vertical
        postSection.alignment = .fill
        postSection.spacing = 12
        postSection.isHidden = true
        contentStack.addArrangedSubview(detailStatusView)
        contentStack.addArrangedSubview(postSection)
        contentStack.addArrangedSubview(seasonBlock)
        contentStack.setCustomSpacing(16, after: seasonBlock)
        contentStack.addArrangedSubview(infoBlock)
        contentStack.setCustomSpacing(24, after: infoBlock)
        contentStack.addArrangedSubview(routesBlock)
        contentStack.setCustomSpacing(20, after: routesBlock)
        contentStack.addArrangedSubview(episodesBlock)
        contentStack.setCustomSpacing(28, after: episodesBlock)
        contentStack.addArrangedSubview(castBlock)
        contentStack.setCustomSpacing(28, after: castBlock)
        contentStack.addArrangedSubview(relatedBlock)
        contentStack.setCustomSpacing(22, after: relatedBlock)
        contentStack.addArrangedSubview(bottomCommentsRow)

        NSLayoutConstraint.activate([
            contentStack.topAnchor.constraint(equalTo: contentContainer.topAnchor, constant: 4),
            contentStack.leadingAnchor.constraint(equalTo: contentContainer.leadingAnchor, constant: 20),
            contentStack.trailingAnchor.constraint(equalTo: contentContainer.trailingAnchor, constant: -20),
            contentStack.bottomAnchor.constraint(equalTo: contentContainer.bottomAnchor, constant: -12),
        ])

        return contentContainer
    }

    private func buildSeasonSelectorSection() -> UIView {
        seasonSection.axis = .vertical
        seasonSection.alignment = .fill
        seasonSection.spacing = 10

        let tabsWrapper = UIView()
        tabsWrapper.translatesAutoresizingMaskIntoConstraints = false

        seasonTabScrollView.showsHorizontalScrollIndicator = false
        seasonTabScrollView.clipsToBounds = false
        seasonTabScrollView.translatesAutoresizingMaskIntoConstraints = false
        tabsWrapper.addSubview(seasonTabScrollView)

        seasonTabStack.axis = .horizontal
        seasonTabStack.alignment = .fill
        seasonTabStack.spacing = 24
        seasonTabStack.translatesAutoresizingMaskIntoConstraints = false
        seasonTabScrollView.addSubview(seasonTabStack)

        let baseline = makeHorizontalHairline()
        tabsWrapper.addSubview(baseline)

        NSLayoutConstraint.activate([
            tabsWrapper.heightAnchor.constraint(equalToConstant: 38),

            seasonTabScrollView.topAnchor.constraint(equalTo: tabsWrapper.topAnchor),
            seasonTabScrollView.leadingAnchor.constraint(equalTo: tabsWrapper.leadingAnchor),
            seasonTabScrollView.trailingAnchor.constraint(equalTo: tabsWrapper.trailingAnchor),
            seasonTabScrollView.bottomAnchor.constraint(equalTo: tabsWrapper.bottomAnchor),

            seasonTabStack.topAnchor.constraint(equalTo: seasonTabScrollView.contentLayoutGuide.topAnchor),
            seasonTabStack.leadingAnchor.constraint(equalTo: seasonTabScrollView.contentLayoutGuide.leadingAnchor),
            seasonTabStack.trailingAnchor.constraint(equalTo: seasonTabScrollView.contentLayoutGuide.trailingAnchor),
            seasonTabStack.bottomAnchor.constraint(equalTo: seasonTabScrollView.contentLayoutGuide.bottomAnchor),
            seasonTabStack.heightAnchor.constraint(equalTo: seasonTabScrollView.frameLayoutGuide.heightAnchor),

            baseline.leadingAnchor.constraint(equalTo: tabsWrapper.leadingAnchor),
            baseline.trailingAnchor.constraint(equalTo: tabsWrapper.trailingAnchor),
            baseline.bottomAnchor.constraint(equalTo: tabsWrapper.bottomAnchor),
        ])

        seasonCaptionLabel.font = Theme.Font.tabularMeta(size: 13, weight: .regular)
        seasonCaptionLabel.textColor = UIColor(white: 1.0, alpha: 0.65)
        seasonCaptionLabel.numberOfLines = 1
        seasonCaptionLabel.lineBreakMode = .byTruncatingTail

        seasonSection.addArrangedSubview(tabsWrapper)
        seasonSection.addArrangedSubview(seasonCaptionLabel)
        return seasonSection
    }

    private func buildInfoSection() -> UIView {
        infoSection.axis = .vertical
        infoSection.alignment = .fill
        infoSection.spacing = 10

        let synopsisRow = UIStackView()
        synopsisRow.axis = .horizontal
        synopsisRow.alignment = .bottom
        synopsisRow.spacing = 8

        synopsisLabel.font = .systemFont(ofSize: 14, weight: .regular)
        synopsisLabel.textColor = UIColor(white: 1.0, alpha: 0.76)
        synopsisLabel.numberOfLines = 3
        synopsisLabel.lineBreakMode = .byTruncatingTail
        synopsisLabel.isUserInteractionEnabled = true
        synopsisLabel.setContentHuggingPriority(.defaultLow, for: .horizontal)
        synopsisLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        synopsisLabel.addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(didTapSynopsis)))

        var toggleConfig = UIButton.Configuration.plain()
        toggleConfig.baseForegroundColor = UIColor(white: 1.0, alpha: 0.56)
        toggleConfig.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 2, bottom: 0, trailing: 0)
        toggleConfig.attributedTitle = AttributedString(
            "展开",
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .medium)])
        )
        synopsisToggleButton.configuration = toggleConfig
        synopsisToggleButton.setContentHuggingPriority(.required, for: .horizontal)
        synopsisToggleButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        synopsisToggleButton.addTarget(self, action: #selector(didTapSynopsis), for: .touchUpInside)

        synopsisRow.addArrangedSubview(synopsisLabel)
        synopsisRow.addArrangedSubview(synopsisToggleButton)

        tagsLabel.font = .systemFont(ofSize: 12.5, weight: .regular)
        tagsLabel.textColor = UIColor(white: 1.0, alpha: 0.46)
        tagsLabel.numberOfLines = 1
        tagsLabel.lineBreakMode = .byTruncatingTail

        infoSection.addArrangedSubview(synopsisRow)
        infoSection.addArrangedSubview(tagsLabel)
        return infoSection
    }

    private func buildRoutesSection() -> UIView {
        routesSection.axis = .vertical
        routesSection.alignment = .fill
        routesSection.spacing = 10

        routesSection.addArrangedSubview(makeSectionTitleLabel("播放线路"))

        routesScrollView.showsHorizontalScrollIndicator = false
        routesScrollView.clipsToBounds = false
        routesScrollView.translatesAutoresizingMaskIntoConstraints = false
        routesScrollView.heightAnchor.constraint(equalToConstant: 34).isActive = true

        routesStack.axis = .horizontal
        routesStack.alignment = .center
        routesStack.spacing = 8
        routesStack.translatesAutoresizingMaskIntoConstraints = false
        routesScrollView.addSubview(routesStack)

        NSLayoutConstraint.activate([
            routesStack.topAnchor.constraint(equalTo: routesScrollView.contentLayoutGuide.topAnchor),
            routesStack.bottomAnchor.constraint(equalTo: routesScrollView.contentLayoutGuide.bottomAnchor),
            routesStack.leadingAnchor.constraint(equalTo: routesScrollView.contentLayoutGuide.leadingAnchor),
            routesStack.trailingAnchor.constraint(equalTo: routesScrollView.contentLayoutGuide.trailingAnchor),
            routesStack.heightAnchor.constraint(equalTo: routesScrollView.frameLayoutGuide.heightAnchor),
        ])

        routesSection.addArrangedSubview(routesScrollView)
        return routesSection
    }

    private func buildEpisodesSection() -> UIView {
        episodesSection.axis = .vertical
        episodesSection.alignment = .fill
        episodesSection.spacing = 12

        let headerRow = UIStackView()
        headerRow.axis = .horizontal
        headerRow.alignment = .center
        headerRow.spacing = 8

        episodesTitleLabel.font = .systemFont(ofSize: 17, weight: .semibold)
        episodesTitleLabel.textColor = .white
        episodesTitleLabel.setContentHuggingPriority(.required, for: .horizontal)

        episodesCountLabel.font = Theme.Font.tabularMeta(size: 13, weight: .regular)
        episodesCountLabel.textColor = UIColor(white: 1.0, alpha: 0.50)

        var refreshConfig = UIButton.Configuration.plain()
        refreshConfig.image = UIImage(
            systemName: "arrow.clockwise",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 11, weight: .medium)
        )
        refreshConfig.imagePadding = 4
        refreshConfig.baseForegroundColor = UIColor(white: 1.0, alpha: 0.68)
        refreshConfig.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 8, bottom: 6, trailing: 4)
        refreshConfig.attributedTitle = AttributedString(
            "刷新目录",
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .regular)])
        )
        refreshCatalogButton.configuration = refreshConfig
        refreshCatalogButton.addTarget(self, action: #selector(didTapRefreshCatalog), for: .touchUpInside)

        var orderConfig = UIButton.Configuration.plain()
        orderConfig.image = UIImage(
            systemName: "arrow.up.arrow.down",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 11, weight: .medium)
        )
        orderConfig.imagePadding = 4
        orderConfig.baseForegroundColor = UIColor(white: 1.0, alpha: 0.60)
        orderConfig.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 8, bottom: 6, trailing: 0)
        orderToggleButton.configuration = orderConfig
        orderToggleButton.addTarget(self, action: #selector(didTapOrderToggle), for: .touchUpInside)

        headerRow.addArrangedSubview(episodesTitleLabel)
        headerRow.addArrangedSubview(episodesCountLabel)
        headerRow.addArrangedSubview(UIView())
        if card.source == .fanqie {
            headerRow.addArrangedSubview(refreshCatalogButton)
        }
        headerRow.addArrangedSubview(orderToggleButton)

        rangeScrollView.showsHorizontalScrollIndicator = false
        rangeScrollView.clipsToBounds = false
        rangeScrollView.translatesAutoresizingMaskIntoConstraints = false
        rangeScrollView.heightAnchor.constraint(equalToConstant: 30).isActive = true

        rangeStack.axis = .horizontal
        rangeStack.alignment = .center
        rangeStack.spacing = 4
        rangeStack.translatesAutoresizingMaskIntoConstraints = false
        rangeScrollView.addSubview(rangeStack)

        NSLayoutConstraint.activate([
            rangeStack.topAnchor.constraint(equalTo: rangeScrollView.contentLayoutGuide.topAnchor),
            rangeStack.bottomAnchor.constraint(equalTo: rangeScrollView.contentLayoutGuide.bottomAnchor),
            rangeStack.leadingAnchor.constraint(equalTo: rangeScrollView.contentLayoutGuide.leadingAnchor),
            rangeStack.trailingAnchor.constraint(equalTo: rangeScrollView.contentLayoutGuide.trailingAnchor),
            rangeStack.heightAnchor.constraint(equalTo: rangeScrollView.frameLayoutGuide.heightAnchor),
        ])

        episodeGridContainer.axis = .vertical
        episodeGridContainer.alignment = .fill
        episodeGridContainer.spacing = 8

        episodesSection.addArrangedSubview(headerRow)
        episodesSection.addArrangedSubview(rangeScrollView)
        episodesSection.addArrangedSubview(episodeGridContainer)
        return episodesSection
    }

    private func buildCastSection() -> UIView {
        castSection.axis = .vertical
        castSection.alignment = .fill
        castSection.spacing = 14

        let sectionName: String
        switch card.source.content {
        case .audio: sectionName = "主播"
        case .reader, .comic, .feed: sectionName = "作者"
        case .shortVideo, .drama, .video: sectionName = card.source.isCreatorCommunity ? "创作者" : "演职员"
        }
        castSection.addArrangedSubview(makeSectionTitleLabel(sectionName))

        castScrollView.showsHorizontalScrollIndicator = false
        castScrollView.clipsToBounds = false
        castScrollView.translatesAutoresizingMaskIntoConstraints = false
        castScrollView.heightAnchor.constraint(equalToConstant: 98).isActive = true

        castStack.axis = .horizontal
        castStack.alignment = .top
        castStack.spacing = 16
        castStack.translatesAutoresizingMaskIntoConstraints = false
        castScrollView.addSubview(castStack)

        NSLayoutConstraint.activate([
            castStack.topAnchor.constraint(equalTo: castScrollView.contentLayoutGuide.topAnchor),
            castStack.bottomAnchor.constraint(equalTo: castScrollView.contentLayoutGuide.bottomAnchor),
            castStack.leadingAnchor.constraint(equalTo: castScrollView.contentLayoutGuide.leadingAnchor),
            castStack.trailingAnchor.constraint(equalTo: castScrollView.contentLayoutGuide.trailingAnchor),
            castStack.heightAnchor.constraint(equalTo: castScrollView.frameLayoutGuide.heightAnchor),
        ])

        castSection.addArrangedSubview(castScrollView)
        return castSection
    }

    private func buildRelatedSection() -> UIView {
        relatedSection.axis = .vertical
        relatedSection.alignment = .fill
        relatedSection.spacing = 14

        relatedSection.addArrangedSubview(makeSectionTitleLabel("相关作品"))

        relatedScrollView.showsHorizontalScrollIndicator = false
        relatedScrollView.clipsToBounds = false
        relatedScrollView.translatesAutoresizingMaskIntoConstraints = false
        relatedScrollView.heightAnchor.constraint(equalToConstant: 198).isActive = true

        relatedStack.axis = .horizontal
        relatedStack.alignment = .top
        relatedStack.spacing = 12
        relatedStack.translatesAutoresizingMaskIntoConstraints = false
        relatedScrollView.addSubview(relatedStack)

        NSLayoutConstraint.activate([
            relatedStack.topAnchor.constraint(equalTo: relatedScrollView.contentLayoutGuide.topAnchor),
            relatedStack.bottomAnchor.constraint(equalTo: relatedScrollView.contentLayoutGuide.bottomAnchor),
            relatedStack.leadingAnchor.constraint(equalTo: relatedScrollView.contentLayoutGuide.leadingAnchor),
            relatedStack.trailingAnchor.constraint(equalTo: relatedScrollView.contentLayoutGuide.trailingAnchor),
            relatedStack.heightAnchor.constraint(equalTo: relatedScrollView.frameLayoutGuide.heightAnchor),
        ])

        relatedSection.addArrangedSubview(relatedScrollView)
        return relatedSection
    }

    private func buildBottomCommentsRow() -> UIView {
        bottomCommentsContainer.translatesAutoresizingMaskIntoConstraints = false

        let topHairline = makeHorizontalHairline()
        bottomCommentsContainer.addSubview(topHairline)

        bottomCommentsControl.translatesAutoresizingMaskIntoConstraints = false
        bottomCommentsControl.addTarget(self, action: #selector(didTapComments), for: .touchUpInside)
        bottomCommentsContainer.addSubview(bottomCommentsControl)

        let iconView = UIImageView(
            image: UIImage(
                systemName: "bubble.right",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 14, weight: .medium)
            )
        )
        iconView.tintColor = UIColor(white: 1.0, alpha: 0.56)
        iconView.isUserInteractionEnabled = false
        iconView.setContentHuggingPriority(.required, for: .horizontal)
        iconView.translatesAutoresizingMaskIntoConstraints = false

        bottomCommentsLabel.font = .systemFont(ofSize: 14.5, weight: .medium)
        bottomCommentsLabel.textColor = UIColor(white: 1.0, alpha: 0.86)
        bottomCommentsLabel.isUserInteractionEnabled = false
        bottomCommentsLabel.translatesAutoresizingMaskIntoConstraints = false

        bottomCommentsCountLabel.font = Theme.Font.tabularMeta(size: 13, weight: .regular)
        bottomCommentsCountLabel.textColor = UIColor(white: 1.0, alpha: 0.45)
        bottomCommentsCountLabel.isUserInteractionEnabled = false
        bottomCommentsCountLabel.setContentHuggingPriority(.required, for: .horizontal)
        bottomCommentsCountLabel.translatesAutoresizingMaskIntoConstraints = false

        let chevronView = UIImageView(
            image: UIImage(
                systemName: "chevron.right",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 12, weight: .medium)
            )
        )
        chevronView.tintColor = UIColor(white: 1.0, alpha: 0.36)
        chevronView.isUserInteractionEnabled = false
        chevronView.setContentHuggingPriority(.required, for: .horizontal)
        chevronView.translatesAutoresizingMaskIntoConstraints = false

        bottomCommentsControl.addSubview(iconView)
        bottomCommentsControl.addSubview(bottomCommentsLabel)
        bottomCommentsControl.addSubview(bottomCommentsCountLabel)
        bottomCommentsControl.addSubview(chevronView)

        NSLayoutConstraint.activate([
            topHairline.topAnchor.constraint(equalTo: bottomCommentsContainer.topAnchor),
            topHairline.leadingAnchor.constraint(equalTo: bottomCommentsContainer.leadingAnchor),
            topHairline.trailingAnchor.constraint(equalTo: bottomCommentsContainer.trailingAnchor),

            bottomCommentsControl.topAnchor.constraint(equalTo: topHairline.bottomAnchor),
            bottomCommentsControl.leadingAnchor.constraint(equalTo: bottomCommentsContainer.leadingAnchor),
            bottomCommentsControl.trailingAnchor.constraint(equalTo: bottomCommentsContainer.trailingAnchor),
            bottomCommentsControl.bottomAnchor.constraint(equalTo: bottomCommentsContainer.bottomAnchor),
            bottomCommentsControl.heightAnchor.constraint(equalToConstant: 54),

            iconView.leadingAnchor.constraint(equalTo: bottomCommentsControl.leadingAnchor),
            iconView.centerYAnchor.constraint(equalTo: bottomCommentsControl.centerYAnchor),

            bottomCommentsLabel.leadingAnchor.constraint(equalTo: iconView.trailingAnchor, constant: 8),
            bottomCommentsLabel.centerYAnchor.constraint(equalTo: bottomCommentsControl.centerYAnchor),
            bottomCommentsLabel.trailingAnchor.constraint(lessThanOrEqualTo: bottomCommentsCountLabel.leadingAnchor, constant: -8),

            bottomCommentsCountLabel.trailingAnchor.constraint(equalTo: chevronView.leadingAnchor, constant: -6),
            bottomCommentsCountLabel.centerYAnchor.constraint(equalTo: bottomCommentsControl.centerYAnchor),

            chevronView.trailingAnchor.constraint(equalTo: bottomCommentsControl.trailingAnchor),
            chevronView.centerYAnchor.constraint(equalTo: bottomCommentsControl.centerYAnchor),
        ])

        return bottomCommentsContainer
    }

    private func makeHorizontalHairline() -> UIView {
        let line = UIView()
        line.backgroundColor = UIColor(white: 1.0, alpha: 0.08)
        line.translatesAutoresizingMaskIntoConstraints = false
        line.heightAnchor.constraint(equalToConstant: 0.5).isActive = true
        return line
    }

    private func makeSectionTitleLabel(_ text: String) -> UILabel {
        let label = UILabel()
        label.text = text
        label.font = .systemFont(ofSize: 17, weight: .semibold)
        label.textColor = .white
        return label
    }

    // MARK: - Data Binding & Season Switching

    private func configureStaticHeroContent() {
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineSpacing = 2.5
        paragraph.lineBreakMode = .byTruncatingTail
        seriesTitleLabel.attributedText = NSAttributedString(
            string: resolvedSeriesTitle,
            attributes: [
                .font: UIFont.systemFont(ofSize: 25, weight: .bold),
                .foregroundColor: UIColor.white,
                .kern: -0.35,
                .paragraphStyle: paragraph,
            ]
        )

        var eyebrowParts: [String] = []
        let studio = resolvedStudioName
        if !studio.isEmpty {
            eyebrowParts.append(studio)
        }
        if !detail.seriesMeta.isEmpty && !eyebrowParts.contains(detail.seriesMeta) {
            eyebrowParts.append(detail.seriesMeta)
        }

        let joinedEyebrow = eyebrowParts.joined(separator: " · ")
        eyebrowMetaLabel.text = joinedEyebrow
        eyebrowMetaLabel.isHidden = joinedEyebrow.isEmpty
        eyebrowDotLabel.isHidden = joinedEyebrow.isEmpty
    }

    private func rebuildSeasonTabs() {
        seasonTabStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        seasonTabViews.removeAll()

        let hasSeasons = !detail.seasons.isEmpty
        seasonSection.isHidden = !hasSeasons
        guard hasSeasons else { return }

        for (idx, season) in detail.seasons.enumerated() {
            let tabTitle = season.seasonNumber > 0 ? "第 \(season.seasonNumber) 季" : season.label
            let tab = SeasonUnderlineTabControl(title: tabTitle)
            tab.tag = idx
            tab.addTarget(self, action: #selector(didTapSeasonTab(_:)), for: .touchUpInside)
            seasonTabStack.addArrangedSubview(tab)
            seasonTabViews.append(tab)
        }
    }

    private func applyActiveSeason(animated: Bool) {
        let theme = moodTheme
        let dissolveColors: [UIColor] = [
            theme.canvasTint.withAlphaComponent(0.0),
            theme.canvasTint.withAlphaComponent(0.18),
            theme.canvasTint.withAlphaComponent(0.52),
            theme.canvasTint.withAlphaComponent(0.82),
            theme.canvasTint.withAlphaComponent(0.96),
            theme.canvasTint,
        ]
        let dissolveLocations: [NSNumber] = [0.0, 0.22, 0.46, 0.70, 0.88, 1.0]

        let configureHeroArt = {
            self.heroArtworkView.configure(
                mood: self.activeMood,
                monogram: "",
                showBottomScrim: false,
                coverURL: self.activeSeason?.coverURL ?? self.activeSeasonDetail.card.coverURL ?? self.card.coverURL
            )
        }

        let updateThemeSurfaces = {
            self.view.backgroundColor = theme.canvasTint
            self.contentContainer.backgroundColor = theme.canvasTint
            self.navTintOverlayView.backgroundColor = theme.canvasTint.withAlphaComponent(0.72)

            var primaryConfig = self.primaryActionButton.configuration
            primaryConfig?.baseBackgroundColor = theme.actionAccent
            self.primaryActionButton.configuration = primaryConfig

            for (idx, tabView) in self.seasonTabViews.enumerated() {
                tabView.setSelected(
                    idx == self.selectedSeasonIndex,
                    glowColor: theme.glowTint,
                    animated: animated
                )
            }
        }

        heroBottomDissolveView.configure(
            colors: dissolveColors,
            locations: dissolveLocations,
            animated: animated
        )

        if animated {
            UIView.transition(
                with: heroArtworkView,
                duration: 0.36,
                options: [.transitionCrossDissolve, .allowUserInteraction],
                animations: configureHeroArt
            )
            UIView.animate(
                withDuration: 0.34,
                delay: 0,
                options: [.curveEaseInOut, .allowUserInteraction],
                animations: updateThemeSurfaces
            )
        } else {
            configureHeroArt()
            updateThemeSurfaces()
        }

        updateHeroMetadataAndActions()
        updateSeasonCaptionContent()
        updateSynopsisContent()
        rebuildRoutes()
        rebuildEpisodes()
        rebuildRelatedShelf()
        updateBottomCommentsRow()
        refreshCollectState()
    }

    private func seasonArcHeadline(for season: SeasonItem) -> String {
        var cleaned = season.title.trimmingCharacters(in: .whitespacesAndNewlines)
        for prefix in [resolvedSeriesTitle, card.title] where !prefix.isEmpty && cleaned.hasPrefix(prefix) {
            cleaned = String(cleaned.dropFirst(prefix.count))
            break
        }
        let trimSet = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "·•-—:："))
        cleaned = cleaned.trimmingCharacters(in: trimSet)

        if cleaned.isEmpty {
            return singleSeasonMetadataHeadline()
        }
        if cleaned == season.label {
            var parts = [cleaned]
            if !detail.year.isEmpty { parts.append(detail.year) }
            if !detail.area.isEmpty { parts.append(detail.area) }
            return parts.joined(separator: " · ")
        }
        return cleaned
    }

    private func singleSeasonMetadataHeadline() -> String {
        var parts: [String] = []
        switch card.source.content {
        case .reader, .comic, .audio:
            if !card.author.isEmpty { parts.append(card.author) }
            if !card.categoryTag.isEmpty { parts.append(card.categoryTag) }
            if !detail.year.isEmpty { parts.append(detail.year) }
        default:
            if !detail.year.isEmpty { parts.append(detail.year) }
            if !detail.area.isEmpty { parts.append(detail.area) }
            if !card.categoryTag.isEmpty { parts.append(card.categoryTag) }
        }
        var seen = Set<String>()
        let unique = parts.filter { !$0.isEmpty && $0 != resolvedSeriesTitle && seen.insert($0).inserted }
        return unique.isEmpty ? resolvedStudioName : unique.joined(separator: " · ")
    }

    private func updateHeroMetadataAndActions() {
        let episodesCount = activeSeason?.episodeCount ?? activeSeasonEpisodes.count
        var scoreLead: String?
        var trailingParts: [String] = []

        if let season = activeSeason {
            if !season.score.isEmpty {
                scoreLead = season.score
            }
            if !season.heatValueText.isEmpty {
                let heat = season.heatValueText.contains("热度")
                    ? season.heatValueText
                    : "\(season.heatValueText)热度"
                trailingParts.append(heat)
            }
            if !season.collectCountText.isEmpty {
                let collect = season.collectCountText.contains("追剧")
                    ? season.collectCountText
                    : "\(season.collectCountText)追剧"
                trailingParts.append(collect)
            }
            trailingParts.append("全 \(season.episodeCount) \(episodeUnit)")
        } else {
            if !card.score.isEmpty {
                scoreLead = card.score
            }
            switch card.source.content {
            case .reader:
                if !card.author.isEmpty { trailingParts.append(card.author) }
                if episodesCount > 0 { trailingParts.append("全 \(episodesCount) 章") }
                if card.episode > 1 {
                    trailingParts.append("已读至第 \(card.episode) 章")
                } else {
                    trailingParts.append(card.source == .fanqie ? "免费直读" : "开始阅读")
                }
            case .comic:
                if !card.author.isEmpty { trailingParts.append(card.author) }
                if episodesCount > 0 { trailingParts.append("全 \(episodesCount) 话") }
                if card.episode > 1 {
                    trailingParts.append("已读至第 \(card.episode) 话")
                } else if !card.subtitle.isEmpty {
                    trailingParts.append(card.subtitle)
                } else {
                    trailingParts.append("开始阅读")
                }
            case .audio:
                if !card.author.isEmpty { trailingParts.append(card.author) }
                if episodesCount > 0 { trailingParts.append("全 \(episodesCount) 期") }
                if card.episode > 1 {
                    trailingParts.append("已听至第 \(card.episode) 期")
                } else {
                    trailingParts.append("高品音质")
                }
            default:
                if !card.viewerCountText.isEmpty {
                    trailingParts.append(card.viewerCountText)
                } else if !card.likeCountText.isEmpty {
                    trailingParts.append(card.likeCountText)
                }
                if card.source == .hongguo,
                   let followCount = card.extra["followCount"]?.intValue,
                   followCount > 0 {
                    trailingParts.append("\(MediaFormat.compactCount(followCount))追剧")
                }
                if !detail.year.isEmpty {
                    trailingParts.append(detail.year)
                }
                if card.totalEpisodes > 1 {
                    let count = max(episodesCount, card.totalEpisodes)
                    trailingParts.append("全 \(count) \(episodeUnit)")
                } else if !card.formattedDuration.isEmpty {
                    trailingParts.append(card.formattedDuration)
                } else if !detail.area.isEmpty {
                    trailingParts.append(detail.area)
                }
            }
        }

        metadataStarView.isHidden = (scoreLead == nil || scoreLead?.contains("热度") == true)

        let attr = NSMutableAttributedString()
        let baseFont = Theme.Font.tabularMeta(size: 13, weight: .medium)
        let separatorAttrs: [NSAttributedString.Key: Any] = [
            .font: baseFont,
            .foregroundColor: UIColor(white: 1.0, alpha: 0.36),
        ]
        let metaAttrs: [NSAttributedString.Key: Any] = [
            .font: baseFont,
            .foregroundColor: UIColor(white: 1.0, alpha: 0.78),
        ]

        if let scoreLead {
            attr.append(NSAttributedString(
                string: scoreLead,
                attributes: [
                    .font: Theme.Font.tabularMeta(size: 13, weight: .semibold),
                    .foregroundColor: UIColor(white: 1.0, alpha: 0.94),
                ]
            ))
            if !trailingParts.isEmpty {
                attr.append(NSAttributedString(string: "  ·  ", attributes: separatorAttrs))
            }
        }

        for (idx, part) in trailingParts.enumerated() {
            if idx > 0 {
                attr.append(NSAttributedString(string: "  ·  ", attributes: separatorAttrs))
            }
            attr.append(NSAttributedString(string: part, attributes: metaAttrs))
        }

        metadataLabel.attributedText = attr
        let spokenPrefix = scoreLead.map { "评分 \($0) 分，" } ?? ""
        metadataControl.accessibilityLabel = "\(spokenPrefix)\(trailingParts.joined(separator: "，"))"

        updatePrimaryActionTitle()
    }

    private func updateSeasonCaptionContent() {
        guard let season = activeSeason else {
            seasonCaptionLabel.text = nil
            seasonCaptionLabel.isHidden = true
            return
        }

        let arc = seasonArcHeadline(for: season)
        let progressText: String
        if selectedSeasonIndex == detail.activeSeasonIndex && detail.resumeEpisodeIndex > 0 {
            progressText = "已看至第 \(detail.resumeEpisodeIndex + 1) \(episodeUnit)"
        } else {
            progressText = "全 \(season.episodeCount) \(episodeUnit)"
        }

        let parts = [arc, progressText].filter { !$0.isEmpty }
        seasonCaptionLabel.text = parts.joined(separator: " · ")
        seasonCaptionLabel.isHidden = parts.isEmpty
    }

    private func updatePrimaryActionTitle() {
        let symbolName: String
        let titleText: String
        let isUpcoming = activeSeason?.isUpcoming == true
        let currentDetail = activeSeasonDetail
        let currentCard = activeSeasonCard

        if isUpcoming {
            symbolName = "clock"
            titleText = "暂未上线"
        } else {
            switch card.source.content {
            case .reader:
                symbolName = "book.fill"
                let ch = max(1, currentCard.episode)
                titleText = ch > 1 ? "续读 第 \(ch) 章" : "立即阅读"
            case .comic:
                symbolName = "book.fill"
                let ch = max(currentCard.episode, currentDetail.resumeEpisodeIndex + 1)
                titleText = ch > 1 ? "继续阅读 第 \(ch) 话" : "开始阅读"
            case .audio:
                symbolName = "headphones"
                let ep = max(1, currentCard.episode)
                titleText = (currentCard.progressSec > 0 || ep > 1) ? "续听 第 \(ep) 期" : "立即收听"
            default:
                symbolName = "play.fill"
                let isResumeSeason = detail.seasons.isEmpty || selectedSeasonIndex == detail.activeSeasonIndex || loadedSeasonDetails[currentCard.id] != nil
                let ep = currentDetail.resumeEpisodeIndex + 1
                if isResumeSeason && ((currentDetail.resumePositionSec > 0 && currentCard.totalEpisodes > 1) || ep > 1) {
                    titleText = "续播 第 \(ep) 集"
                } else if isResumeSeason && currentDetail.resumePositionSec > 0 {
                    titleText = "续播 \(MediaFormat.clock(currentDetail.resumePositionSec))"
                } else {
                    titleText = "开始观看"
                }
            }
        }

        var config = primaryActionButton.configuration
        config?.baseBackgroundColor = isUpcoming ? UIColor(white: 1.0, alpha: 0.18) : moodTheme.actionAccent
        config?.image = UIImage(
            systemName: symbolName,
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 13.5, weight: .semibold)
        )
        config?.attributedTitle = AttributedString(
            titleText,
            attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 15.5, weight: .semibold)])
        )
        primaryActionButton.configuration = config
    }

    /// The post's blocks in reading order: pictures open full screen, text reads in full. A photo
    /// note never gets here: it has its own page (`PhotoNoteViewController`).
    private func rebuildPost() {
        postSection.arrangedSubviews.forEach { $0.removeFromSuperview() }
        guard let body = detail.postBody, !body.blocks.isEmpty else {
            postSection.isHidden = true
            return
        }
        postSection.isHidden = false
        let title = body.title.trimmingCharacters(in: .whitespacesAndNewlines)
        if !title.isEmpty, title != detail.seriesTitle {
            postSection.addArrangedSubview(makePostLabel(title, font: .systemFont(ofSize: 19, weight: .semibold), alpha: 0.96))
        }
        for block in body.blocks {
            switch block {
            case .image(let index, let ratio):
                let picture = PostPictureView(url: body.images[index], ratio: ratio)
                picture.accessibilityLabel = "正文图片 \(index + 1)/\(body.images.count)"
                picture.addAction(UIAction { [weak self] _ in
                    self?.present(ImageGalleryViewController(urls: body.images, startIndex: index), animated: true)
                }, for: .touchUpInside)
                postSection.addArrangedSubview(picture)
            case .text(let kind, let text):
                let font: UIFont = kind == "heading" ? .systemFont(ofSize: 17, weight: .semibold) : .systemFont(ofSize: 15.5, weight: .regular)
                postSection.addArrangedSubview(makePostLabel(text, font: font, alpha: kind == "quote" ? 0.6 : 0.86))
            }
        }
    }

    private func makePostLabel(_ text: String, font: UIFont, alpha: CGFloat) -> UILabel {
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineSpacing = 5
        let label = UILabel()
        label.numberOfLines = 0
        label.attributedText = NSAttributedString(string: text, attributes: [
            .font: font, .foregroundColor: UIColor(white: 1.0, alpha: alpha), .paragraphStyle: paragraph,
        ])
        return label
    }

    private func updateSynopsisContent() {
        let loadedDesc = activeSeasonDetail.description
        let text: String
        if detail.postBody != nil {
            text = "" // the post section already reads the full text
        } else if !loadedDesc.isEmpty {
            text = loadedDesc
        } else {
            text = activeSeason?.description ?? detail.description
        }
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineSpacing = 5.0
        synopsisLabel.numberOfLines = isSynopsisExpanded ? 0 : 3
        synopsisLabel.attributedText = NSAttributedString(
            string: text,
            attributes: [
                .font: UIFont.systemFont(ofSize: 14, weight: .regular),
                .foregroundColor: UIColor(white: 1.0, alpha: 0.76),
                .paragraphStyle: paragraph,
            ]
        )

        synopsisToggleButton.isHidden = text.count < 58
        var toggleConfig = synopsisToggleButton.configuration
        toggleConfig?.attributedTitle = AttributedString(
            isSynopsisExpanded ? "收起" : "展开",
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .medium)])
        )
        synopsisToggleButton.configuration = toggleConfig
    }

    private func updateTagsContent() {
        let cleanTags = detail.tags
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        tagsLabel.isHidden = cleanTags.isEmpty
        // A note's tags are its topics.
        tagsLabel.text = isPost
            ? cleanTags.map { $0.hasPrefix("#") ? $0 : "#\($0)" }.joined(separator: "  ")
            : cleanTags.joined(separator: " · ")
    }

    private func rebuildCast() {
        castStack.arrangedSubviews.forEach { $0.removeFromSuperview() }

        let members = effectiveCastMembers
        castSection.isHidden = members.isEmpty
        guard !members.isEmpty else { return }

        for member in members {
            let (displayName, displayRole, creatorName) = parsedCastDisplay(for: member)
            let cardView = CastMemberCardView()
            cardView.configure(
                name: displayName,
                role: displayRole,
                mood: member.mood,
                onTapProfile: { [weak self] in
                    guard let self else { return }
                    self.router.openCreator(
                        authorId: member.id,
                        name: creatorName,
                        source: self.card.source,
                        from: self
                    )
                }
            )
            castStack.addArrangedSubview(cardView)
        }
    }

    private func parsedCastDisplay(for member: CastMember) -> (displayName: String, displayRole: String, creatorName: String) {
        let parts = member.name.components(separatedBy: " · ")
        if parts.count == 2 {
            let actor = parts[1].trimmingCharacters(in: .whitespaces)
            if !actor.isEmpty {
                return (actor, member.role, actor)
            }
        }
        return (member.name, member.role, member.name)
    }

    private func refreshLikeState() {
        likeButton.configure(
            symbolName: isLiked ? "heart.fill" : "heart",
            tint: isLiked ? UIColor(hex: 0xFF2E63) : .white,
            highlightedBorder: isLiked
        )
        let count = likeCountText.isEmpty ? "" : " \(likeCountText)"
        likeButton.accessibilityLabel = isLiked ? "取消点赞\(count)" : "点赞\(count)"
    }

    /// Likes at once, then shows what the site says the note's like state and count are.
    @objc private func didTapLike() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        let wanted = !isLiked
        isLiked = wanted
        refreshLikeState()
        Task { [weak self] in
            guard let self else { return }
            do {
                let state = try await self.store.setLiked(wanted, card: self.card)
                self.isLiked = state.liked
                if state.likeCount > 0 { self.likeCountText = MediaFormat.compactCount(Int(clamping: state.likeCount)) }
                ToastPresenter.show(state.liked ? "已点赞" : "已取消点赞", in: self)
            } catch {
                self.isLiked = !wanted
                ToastPresenter.show("操作失败：\(error.localizedDescription)", in: self)
            }
            self.refreshLikeState()
        }
    }

    private func refreshStudioFollowState() {
        var config = studioFollowButton.configuration
        if isStudioFollowed {
            config?.baseForegroundColor = UIColor(white: 1.0, alpha: 0.46)
            config?.attributedTitle = AttributedString(
                "已关注",
                attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 12.5, weight: .regular)])
            )
        } else {
            config?.baseForegroundColor = UIColor(white: 1.0, alpha: 0.92)
            config?.attributedTitle = AttributedString(
                "关注",
                attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 12.5, weight: .medium)])
            )
        }
        studioFollowButton.configuration = config
        studioFollowButton.accessibilityLabel = isStudioFollowed ? "取消关注 \(resolvedStudioName)" : "关注 \(resolvedStudioName)"
    }

    private func refreshCollectState() {
        let collected = store.isCollected(activeSeasonCard)
        collectButton.configure(
            symbolName: collected ? "star.fill" : "star",
            tint: collected ? UIColor(hex: 0xFFCA4B) : .white,
            highlightedBorder: collected
        )
        collectButton.accessibilityLabel = collected
            ? (isBookshelfMode ? "移出书架" : "取消追剧收藏")
            : (isBookshelfMode ? "加入书架" : "追剧收藏")
        refreshMoreMenu()
    }

    private func rebuildRoutes() {
        routesStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        let isHongguoMultiSeasonRoutes = card.source == .hongguo && detail.seasons.count > 1
        let showRoutes = !isHongguoMultiSeasonRoutes
            && detail.routes.count > 1
            && (detail.seasons.isEmpty || selectedSeasonIndex == detail.activeSeasonIndex)
        routesSection.isHidden = !showRoutes
        guard showRoutes else { return }

        let accent = moodTheme.actionAccent
        let glow = moodTheme.glowTint
        for (idx, route) in detail.routes.enumerated() {
            let selected = idx == selectedRouteIndex
            let button = UIButton(type: .system)
            var config = UIButton.Configuration.filled()
            config.baseBackgroundColor = selected
                ? accent.withAlphaComponent(0.24)
                : UIColor(white: 1.0, alpha: 0.06)
            config.baseForegroundColor = selected ? .white : UIColor(white: 1.0, alpha: 0.68)
            config.cornerStyle = .capsule
            config.background.strokeColor = selected
                ? glow.withAlphaComponent(0.70)
                : UIColor(white: 1.0, alpha: 0.10)
            config.background.strokeWidth = selected ? 1.0 : 0.5
            config.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 13, bottom: 6, trailing: 13)
            let labelText = route.qualityHint.isEmpty ? route.name : "\(route.name) · \(route.qualityHint)"
            config.attributedTitle = AttributedString(
                labelText,
                attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 12.5, weight: selected ? .semibold : .medium)])
            )
            button.configuration = config
            button.tag = idx
            button.addTarget(self, action: #selector(didTapRoute(_:)), for: .touchUpInside)
            routesStack.addArrangedSubview(button)
        }
    }

    private func rebuildEpisodes() {
        let episodes = orderedEpisodes
        episodesSection.isHidden = episodes.isEmpty
        guard !episodes.isEmpty else { return }

        episodesTitleLabel.text = isBookshelfMode ? "目录" : "选集"
        episodesCountLabel.text = "全 \(episodes.count) \(episodeUnit)"

        var orderConfig = orderToggleButton.configuration
        orderConfig?.attributedTitle = AttributedString(
            isReversedOrder ? "倒序" : "正序",
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .regular)])
        )
        orderToggleButton.configuration = orderConfig

        let chunkSize = 30
        let totalChunks = max(1, Int(ceil(Double(episodes.count) / Double(chunkSize))))
        if selectedRangeIndex >= totalChunks {
            selectedRangeIndex = 0
        }

        rangeStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        rangeScrollView.isHidden = episodes.count <= chunkSize
        if episodes.count > chunkSize {
            for chunkIdx in 0..<totalChunks {
                let start = chunkIdx * chunkSize
                let end = min(start + chunkSize, episodes.count)
                guard start < end else { continue }
                let firstNum = episodes[start].index + 1
                let lastNum = episodes[end - 1].index + 1
                let title = "\(firstNum)-\(lastNum)"

                let selected = chunkIdx == selectedRangeIndex
                let pill = UIButton(type: .system)
                var config = UIButton.Configuration.filled()
                config.baseBackgroundColor = selected ? UIColor(white: 1.0, alpha: 0.12) : .clear
                config.baseForegroundColor = selected ? .white : UIColor(white: 1.0, alpha: 0.48)
                config.cornerStyle = .fixed
                config.background.cornerRadius = 8
                config.contentInsets = NSDirectionalEdgeInsets(top: 5, leading: 10, bottom: 5, trailing: 10)
                config.attributedTitle = AttributedString(
                    title,
                    attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 12.5, weight: selected ? .semibold : .medium)])
                )
                pill.configuration = config
                pill.applyContinuousCorners(8)
                pill.tag = chunkIdx
                pill.addTarget(self, action: #selector(didTapRange(_:)), for: .touchUpInside)
                rangeStack.addArrangedSubview(pill)
            }
        }

        let sliceStart = selectedRangeIndex * chunkSize
        let sliceEnd = min(sliceStart + chunkSize, episodes.count)
        let visibleEpisodes = sliceStart < sliceEnd ? Array(episodes[sliceStart..<sliceEnd]) : []

        episodeGridContainer.arrangedSubviews.forEach { $0.removeFromSuperview() }

        if isBookshelfMode {
            buildChapterRows(visibleEpisodes)
        } else {
            buildEpisodeGrid(visibleEpisodes)
        }
    }

    private func buildChapterRows(_ chapters: [EpisodeItem]) {
        let list = UIStackView()
        list.axis = .vertical
        list.spacing = 0

        let activeAccent = moodTheme.glowTint
        for (rowIdx, ch) in chapters.enumerated() {
            let row = DetailPressControl()
            row.tag = ch.index
            row.addTarget(self, action: #selector(didTapEpisode(_:)), for: .touchUpInside)
            row.translatesAutoresizingMaskIntoConstraints = false
            row.heightAnchor.constraint(greaterThanOrEqualToConstant: 46).isActive = true

            let label = UILabel()
            label.text = ch.title
            label.font = ch.isCurrent ? .systemFont(ofSize: 15, weight: .semibold) : .systemFont(ofSize: 15, weight: .regular)
            label.textColor = ch.isCurrent ? activeAccent : UIColor(white: 1.0, alpha: 0.86)
            label.isUserInteractionEnabled = false
            label.translatesAutoresizingMaskIntoConstraints = false

            let status = UILabel()
            status.text = ch.isCurrent ? "正在读" : ""
            status.font = Theme.Font.meta()
            status.textColor = activeAccent
            status.isUserInteractionEnabled = false
            status.translatesAutoresizingMaskIntoConstraints = false

            let chevron = UIImageView(
                image: UIImage(
                    systemName: "chevron.right",
                    withConfiguration: UIImage.SymbolConfiguration(pointSize: 11, weight: .medium)
                )
            )
            chevron.tintColor = UIColor(white: 1.0, alpha: 0.34)
            chevron.isUserInteractionEnabled = false
            chevron.translatesAutoresizingMaskIntoConstraints = false

            row.addSubview(label)
            row.addSubview(status)
            row.addSubview(chevron)

            NSLayoutConstraint.activate([
                label.leadingAnchor.constraint(equalTo: row.leadingAnchor),
                label.centerYAnchor.constraint(equalTo: row.centerYAnchor),
                label.trailingAnchor.constraint(lessThanOrEqualTo: status.leadingAnchor, constant: -8),

                status.trailingAnchor.constraint(equalTo: chevron.leadingAnchor, constant: -6),
                status.centerYAnchor.constraint(equalTo: row.centerYAnchor),

                chevron.trailingAnchor.constraint(equalTo: row.trailingAnchor),
                chevron.centerYAnchor.constraint(equalTo: row.centerYAnchor),
            ])

            list.addArrangedSubview(row)

            if rowIdx < chapters.count - 1 {
                let hairline = makeHorizontalHairline()
                list.addArrangedSubview(hairline)
            }
        }

        episodeGridContainer.addArrangedSubview(list)
    }

    private func buildEpisodeGrid(_ episodes: [EpisodeItem]) {
        let columns = 5
        let rows = Int(ceil(Double(episodes.count) / Double(columns)))
        let theme = moodTheme

        for r in 0..<rows {
            let rowStack = UIStackView()
            rowStack.axis = .horizontal
            rowStack.distribution = .fillEqually
            rowStack.spacing = 8

            for c in 0..<columns {
                let idx = r * columns + c
                if idx < episodes.count {
                    rowStack.addArrangedSubview(makeEpisodeTileButton(episodes[idx], theme: theme))
                } else {
                    let spacer = UIView()
                    spacer.isUserInteractionEnabled = false
                    rowStack.addArrangedSubview(spacer)
                }
            }
            episodeGridContainer.addArrangedSubview(rowStack)
        }
    }

    private func makeEpisodeTileButton(_ ep: EpisodeItem, theme: MoodSurfaceTheme) -> UIView {
        let button = UIButton(type: .system)
        button.tag = ep.index
        button.translatesAutoresizingMaskIntoConstraints = false
        button.heightAnchor.constraint(equalToConstant: 42).isActive = true

        var config = UIButton.Configuration.filled()
        config.baseBackgroundColor = ep.isCurrent
            ? theme.actionAccent.withAlphaComponent(0.26)
            : UIColor(white: 1.0, alpha: 0.06)
        config.baseForegroundColor = ep.isCurrent ? .white : UIColor(white: 1.0, alpha: 0.84)
        config.cornerStyle = .fixed
        config.background.cornerRadius = 10
        config.background.strokeColor = ep.isCurrent
            ? theme.glowTint.withAlphaComponent(0.72)
            : UIColor(white: 1.0, alpha: 0.06)
        config.background.strokeWidth = ep.isCurrent ? 1.0 : 0.5
        config.contentInsets = .zero
        config.attributedTitle = AttributedString(
            "\(ep.index + 1)",
            attributes: AttributeContainer([
                .font: Theme.Font.tabularMeta(size: 14, weight: ep.isCurrent ? .semibold : .medium)
            ])
        )
        button.configuration = config
        button.applyContinuousCorners(10)
        button.addTarget(self, action: #selector(didTapEpisode(_:)), for: .touchUpInside)

        if !ep.badge.isEmpty {
            let badge = UILabel()
            badge.text = ep.badge
            badge.font = .systemFont(ofSize: 9, weight: .bold)
            badge.textColor = .white
            badge.backgroundColor = theme.actionAccent
            badge.textAlignment = .center
            badge.clipsToBounds = true
            badge.applyContinuousCorners(4)
            badge.isUserInteractionEnabled = false
            badge.translatesAutoresizingMaskIntoConstraints = false
            button.addSubview(badge)
            NSLayoutConstraint.activate([
                badge.topAnchor.constraint(equalTo: button.topAnchor, constant: 2),
                badge.trailingAnchor.constraint(equalTo: button.trailingAnchor, constant: -2),
                badge.widthAnchor.constraint(greaterThanOrEqualToConstant: 15),
                badge.heightAnchor.constraint(equalToConstant: 13),
            ])
        }

        return button
    }

    private func rebuildRelatedShelf() {
        relatedStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        relatedShelfItems.removeAll()

        if let novel = detail.originalNovelCard {
            relatedShelfItems.append(.originalNovel(novel))
        }
        for (idx, season) in detail.seasons.enumerated() where idx != selectedSeasonIndex {
            relatedShelfItems.append(.season(index: idx, season: season))
        }
        for relatedCard in detail.related {
            relatedShelfItems.append(.relatedCard(relatedCard))
        }

        relatedSection.isHidden = relatedShelfItems.isEmpty
        guard !relatedShelfItems.isEmpty else { return }

        for (idx, item) in relatedShelfItems.enumerated() {
            let tile = RelatedPosterCardView()
            tile.tag = idx
            tile.addTarget(self, action: #selector(didTapRelatedShelfItem(_:)), for: .touchUpInside)

            switch item {
            case .originalNovel(let novel):
                tile.configure(
                    mood: novel.artworkMood,
                    monogram: novel.artworkMonogram,
                    title: novel.title,
                    subtitle: novel.author,
                    badgeText: "原著小说",
                    badgeFill: UIColor(hex: 0xE7AD3E),
                    badgeInk: UIColor(hex: 0x1E1404),
                    bookStyle: true,
                    coverURL: novel.coverURL
                )
            case .season(_, let season):
                let seasonTag = season.seasonNumber > 0 ? "第 \(season.seasonNumber) 季" : season.label
                tile.configure(
                    mood: season.mood,
                    monogram: "",
                    title: seasonArcHeadline(for: season),
                    subtitle: "全 \(season.episodeCount) \(episodeUnit) · \(season.score)分",
                    badgeText: seasonTag,
                    badgeFill: UIColor(white: 0.0, alpha: 0.62),
                    badgeInk: .white,
                    bookStyle: false,
                    coverURL: nil
                )
            case .relatedCard(let relatedCard):
                let scoreBadge = relatedCard.score.isEmpty ? nil : "\(relatedCard.score)分"
                tile.configure(
                    mood: relatedCard.artworkMood,
                    monogram: (relatedCard.source.isReaderMode || relatedCard.source.isComicMode) ? relatedCard.artworkMonogram : "",
                    title: relatedCard.title,
                    subtitle: relatedCard.author,
                    badgeText: scoreBadge,
                    badgeFill: UIColor(white: 0.0, alpha: 0.60),
                    badgeInk: UIColor(hex: 0xFFD26A),
                    bookStyle: relatedCard.source.isReaderMode || relatedCard.source.isComicMode,
                    coverURL: relatedCard.coverURL
                )
            }

            relatedStack.addArrangedSubview(tile)
        }
    }

    private func updateBottomCommentsRow() {
        let actionTitle = isBookshelfMode ? "查看全部书评" : "查看全部剧评"
        let countText = formattedReviewCountBadge()
        bottomCommentsLabel.text = actionTitle
        bottomCommentsCountLabel.text = countText
        bottomCommentsControl.accessibilityLabel = "\(actionTitle)，共 \(countText)"
    }

    private func formattedReviewCountBadge() -> String {
        if let season = activeSeason {
            let raw = season.ratingCountText
                .replacingOccurrences(of: "人评分", with: "")
                .replacingOccurrences(of: "条评论", with: "")
                .replacingOccurrences(of: "评论", with: "")
                .replacingOccurrences(of: "条", with: "")
                .trimmingCharacters(in: .whitespacesAndNewlines)
            if !raw.isEmpty {
                return "\(raw) 条"
            }
        }
        let rawCard = card.commentCountText
            .replacingOccurrences(of: "书评", with: "")
            .replacingOccurrences(of: "剧评", with: "")
            .replacingOccurrences(of: "条评论", with: "")
            .replacingOccurrences(of: "人评分", with: "")
            .replacingOccurrences(of: "条", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if !rawCard.isEmpty && rawCard != "实时弹幕" {
            return "\(rawCard) 条"
        }
        return "\(detail.comments.count) 条"
    }

    // MARK: - Scroll-Driven Chrome & Stretchy Backdrop

    private func updateScrollChrome(for offsetY: CGFloat) {
        // 1. Seamless rubber-band pull-down stretch of full-bleed cinema artwork
        let stretchOffset = min(0, offsetY)
        if heroArtworkTopConstraint?.constant != stretchOffset {
            heroArtworkTopConstraint?.constant = stretchOffset
        }

        // 2. Fade in subtle frosted nav bar & quiet title ONLY after scrolling past the cinema stage
        let stageHeight = heroStageView.bounds.height > 0 ? heroStageView.bounds.height : targetHeroStageHeight
        let fadeStart = max(260, stageHeight - 160)

        let barProgress = min(max((offsetY - fadeStart) / 48.0, 0), 1)
        navTopScrimView.alpha = barProgress

        let titleProgress = min(max((offsetY - (fadeStart + 10)) / 36.0, 0), 1)
        navTitleLabel.alpha = titleProgress
        navTitleLabel.transform = CGAffineTransform(translationX: 0, y: (1 - titleProgress) * 4)
    }

    // MARK: - Playback Routing

    private func launchEpisode(at index: Int) {
        if let season = activeSeason, season.isUpcoming {
            ToastPresenter.show("「\(season.label)」暂未上线", in: self)
            return
        }
        let targetCard = activeSeasonCard
        router.play(
            targetCard, episodeIndex: index, playlist: [targetCard] + detail.related,
            detail: isDetailLoaded ? activeSeasonDetail : nil, from: self
        )
    }

    private func selectSeason(at index: Int, scrollToTop: Bool) {
        guard detail.seasons.indices.contains(index) else { return }
        let changed = index != selectedSeasonIndex
        selectedSeasonIndex = index
        let season = detail.seasons[index]
        if changed {
            isSynopsisExpanded = false
            isReversedOrder = false
            let cached = !season.seriesId.isEmpty ? loadedSeasonDetails[season.seriesId] : nil
            let resumeEp = cached?.resumeEpisodeIndex ?? (index == detail.activeSeasonIndex ? detail.resumeEpisodeIndex : 0)
            selectedRangeIndex = resumeEp >= 30 ? resumeEp / 30 : 0
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            applyActiveSeason(animated: true)
            loadSeasonDetailIfNeeded(for: season, at: index)

            if seasonTabViews.indices.contains(index) {
                let targetFrame = seasonTabViews[index].frame.insetBy(dx: -16, dy: 0)
                seasonTabScrollView.scrollRectToVisible(targetFrame, animated: true)
            }
        }

        if scrollToTop {
            scrollView.setContentOffset(.zero, animated: true)
        }
    }

    // MARK: - Actions

    @objc private func didTapBack() {
        if let nav = navigationController, nav.viewControllers.first !== self {
            nav.popViewController(animated: true)
        } else {
            dismiss(animated: true)
        }
    }

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func didTapShare() {
        let shareTitle: String
        if let season = activeSeason {
            let arc = seasonArcHeadline(for: season)
            shareTitle = arc.isEmpty ? resolvedSeriesTitle : "\(resolvedSeriesTitle)（\(arc)）"
        } else {
            shareTitle = resolvedSeriesTitle
        }
        let shareText = "\(shareTitle) · \(resolvedStudioName)"
        let activity = UIActivityViewController(activityItems: [shareText], applicationActivities: nil)
        activity.popoverPresentationController?.barButtonItem = shareBarButtonItem
        present(activity, animated: true)
    }

    /// Follows the uploader in the platform account; the button flips at once and back on a refusal.
    @objc private func didTapStudioFollow() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        let wanted = !isStudioFollowed
        isStudioFollowed = wanted
        refreshStudioFollowState()
        refreshMoreMenu()
        Task { [weak self] in
            guard let self else { return }
            do {
                self.isStudioFollowed = try await self.store.setFollowing(
                    wanted, source: self.card.source,
                    id: self.card.id, authorId: self.card.authorId
                )
                ToastPresenter.show(wanted ? "已关注 \(self.resolvedStudioName)" : "已取消关注 \(self.resolvedStudioName)", in: self)
            } catch {
                self.isStudioFollowed = !wanted
                ToastPresenter.show("关注失败：\(error.localizedDescription)", in: self)
            }
            self.refreshStudioFollowState()
            self.refreshMoreMenu()
        }
    }

    @objc private func didTapSeasonTab(_ sender: UIControl) {
        selectSeason(at: sender.tag, scrollToTop: false)
    }

    @objc private func didTapPrimaryAction() {
        if card.source.isComicMode {
            router.openComicReader(
                comic: activeSeasonCard,
                chapterId: nil,
                detail: isDetailLoaded ? activeSeasonDetail : nil,
                from: self
            )
            return
        }
        let startIndex: Int
        if card.source.isReaderMode {
            startIndex = max(0, card.episode - 1)
        } else if detail.seasons.isEmpty || selectedSeasonIndex == detail.activeSeasonIndex {
            startIndex = detail.resumeEpisodeIndex
        } else {
            startIndex = 0
        }
        launchEpisode(at: startIndex)
    }

    /// Video and audio a player opens can be downloaded; live rooms, novels and comics cannot.
    private var canDownload: Bool {
        !store.usesMockData && !card.isLive && card.source != .live && card.source != .fanqie && !card.source.isComicMode
    }

    /// Queues the episode the primary button would play (POST /api/v1/downloads).
    @objc private func didTapDownload() {
        let currentDetail = activeSeasonDetail
        let targetCard = activeSeasonCard
        let route = currentDetail.routes.first { $0.id == currentDetail.resumeRouteId } ?? currentDetail.routes.first
        let index = currentDetail.resumeEpisodeIndex
        let episodeId = route?.episodes.first { $0.index == index }?.id ?? ""
        Task { [weak self] in
            guard let self else { return }
            do {
                try await self.store.enqueueDownload(for: targetCard, episodeIndex: index, episodeId: episodeId, routeId: route?.id ?? "")
                ToastPresenter.show("已加入离线下载", in: self)
            } catch {
                ToastPresenter.show("下载失败：\(PlaybackEngine.message(for: error))", in: self)
            }
        }
    }

    /// Collects in the platform account (POST /api/v1/play/interact); rolls back with a toast on a refusal.
    @objc private func didTapCollect() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        let targetCard = activeSeasonCard
        let wanted = !store.isCollected(targetCard)
        let actionWord = isBookshelfMode
            ? "书架"
            : ((targetCard.source == .hongguo || targetCard.source == .renren || !detail.seasons.isEmpty) ? "追剧列表" : "收藏")
        Task { [weak self] in
            guard let self else { return }
            do {
                try await self.store.setCollectedRemotely(wanted, card: targetCard)
                ToastPresenter.show(wanted ? "已加入\(actionWord)" : "已移出\(actionWord)", in: self)
            } catch {
                ToastPresenter.show("操作失败：\(error.localizedDescription)", in: self)
            }
            self.refreshCollectState()
        }
    }

    @objc private func didTapOriginalNovel() {
        guard let novel = detail.originalNovelCard else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        router.openNovelReader(book: novel, chapterIndex: 0, from: self)
    }

    @objc private func didTapComments() {
        let ep: EpisodeItem?
        if card.source == .hongguo {
            let resumeIdx = max(0, detail.resumeEpisodeIndex)
            ep = activeSeasonEpisodes.first(where: { $0.index == resumeIdx }) ?? activeSeasonEpisodes.first
        } else {
            ep = nil
        }
        router.openComments(for: card, episode: ep, defaultToEpisode: false, from: self)
    }

    @objc private func didTapSynopsis() {
        isSynopsisExpanded.toggle()
        updateSynopsisContent()
        UIView.animate(withDuration: 0.22) {
            self.view.layoutIfNeeded()
        }
    }

    @objc private func didTapRoute(_ sender: UIButton) {
        guard detail.routes.indices.contains(sender.tag) else { return }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        selectedRouteIndex = sender.tag
        selectedRangeIndex = 0
        rebuildRoutes()
        rebuildEpisodes()
        if let route = currentRoute {
            ToastPresenter.show("已切换线路：\(route.name) · \(route.qualityHint)", in: self)
        }
    }

    @objc private func didPullToRefreshCatalog() {
        loadDetail(refresh: true, userInitiated: true)
    }

    @objc private func didTapRefreshCatalog() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        loadDetail(refresh: true, userInitiated: true)
    }

    @objc private func didTapOrderToggle() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        isReversedOrder.toggle()
        selectedRangeIndex = 0
        rebuildEpisodes()
    }

    @objc private func didTapRange(_ sender: UIButton) {
        selectedRangeIndex = sender.tag
        rebuildEpisodes()
    }

    @objc private func didTapEpisode(_ sender: UIControl) {
        if card.source.isComicMode {
            let episode = activeSeasonEpisodes.first(where: { $0.index == sender.tag })
            router.openComicReader(
                comic: activeSeasonCard,
                chapterId: episode?.id,
                detail: isDetailLoaded ? activeSeasonDetail : nil,
                from: self
            )
            return
        }
        launchEpisode(at: sender.tag)
    }

    @objc private func didTapRelatedShelfItem(_ sender: UIControl) {
        guard relatedShelfItems.indices.contains(sender.tag) else { return }
        switch relatedShelfItems[sender.tag] {
        case .originalNovel(let novel):
            router.openNovelReader(book: novel, chapterIndex: 0, from: self)
        case .season(let idx, _):
            selectSeason(at: idx, scrollToTop: true)
        case .relatedCard(let relatedCard):
            router.openCard(relatedCard, playlist: [], from: self)
        }
    }

    @objc private func handleLibraryDidChange() {
        refreshCollectState()
    }
}

// MARK: - UIScrollViewDelegate & UIGestureRecognizerDelegate

extension MediaDetailViewController: UIScrollViewDelegate, UIGestureRecognizerDelegate {
    func scrollViewDidScroll(_ scrollView: UIScrollView) {
        guard scrollView === self.scrollView else { return }
        updateScrollChrome(for: scrollView.contentOffset.y)
    }

    func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
        guard let nav = navigationController,
              gestureRecognizer === nav.interactivePopGestureRecognizer else {
            return true
        }
        return nav.viewControllers.count > 1
            && nav.topViewController === self
            && nav.transitionCoordinator == nil
    }

    func gestureRecognizer(
        _ gestureRecognizer: UIGestureRecognizer,
        shouldBeRequiredToFailBy otherGestureRecognizer: UIGestureRecognizer
    ) -> Bool {
        guard let pop = navigationController?.interactivePopGestureRecognizer,
              gestureRecognizer === pop else {
            return false
        }
        guard let otherPan = otherGestureRecognizer as? UIPanGestureRecognizer,
              let scrollView = otherPan.view as? UIScrollView,
              otherPan === scrollView.panGestureRecognizer else {
            return false
        }
        return scrollView.isDescendant(of: view)
    }
}

// MARK: - Helper Subviews

/// Vertical gradient overlay with implicit-action-free frame resizing and optional smooth color transitions.
@MainActor
private final class GradientOverlayView: UIView {
    private let gradientLayer = CAGradientLayer()

    override init(frame: CGRect) {
        super.init(frame: frame)
        isUserInteractionEnabled = false
        gradientLayer.startPoint = CGPoint(x: 0.5, y: 0.0)
        gradientLayer.endPoint = CGPoint(x: 0.5, y: 1.0)
        layer.addSublayer(gradientLayer)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        gradientLayer.frame = bounds
        CATransaction.commit()
    }

    func configure(colors: [UIColor], locations: [NSNumber], animated: Bool) {
        let newCGColors = colors.map(\.cgColor)
        if animated, let oldColors = gradientLayer.colors {
            let anim = CABasicAnimation(keyPath: "colors")
            anim.fromValue = oldColors
            anim.toValue = newCGColors
            anim.duration = 0.34
            anim.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
            gradientLayer.add(anim, forKey: "moodColorsTransition")
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        gradientLayer.locations = locations
        gradientLayer.colors = newCGColors
        CATransaction.commit()
    }
}

/// Sleek `46×46` circular frosted glass icon button for secondary hero actions (`★` / `book`).
@MainActor
private final class FrostedCircleActionButton: UIControl {
    private let blurView = UIVisualEffectView(effect: UIBlurEffect(style: .systemThinMaterialDark))
    private let tintOverlay = UIView()
    private let iconView = UIImageView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        translatesAutoresizingMaskIntoConstraints = false
        clipsToBounds = true
        layer.cornerRadius = 23
        layer.borderWidth = 0.5
        layer.borderColor = UIColor(white: 1.0, alpha: 0.22).cgColor

        blurView.isUserInteractionEnabled = false
        blurView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(blurView)

        tintOverlay.backgroundColor = UIColor(white: 1.0, alpha: 0.12)
        tintOverlay.isUserInteractionEnabled = false
        tintOverlay.translatesAutoresizingMaskIntoConstraints = false
        addSubview(tintOverlay)

        iconView.contentMode = .scaleAspectFit
        iconView.tintColor = .white
        iconView.isUserInteractionEnabled = false
        iconView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(iconView)

        NSLayoutConstraint.activate([
            widthAnchor.constraint(equalToConstant: 46),
            heightAnchor.constraint(equalToConstant: 46),

            blurView.topAnchor.constraint(equalTo: topAnchor),
            blurView.leadingAnchor.constraint(equalTo: leadingAnchor),
            blurView.trailingAnchor.constraint(equalTo: trailingAnchor),
            blurView.bottomAnchor.constraint(equalTo: bottomAnchor),

            tintOverlay.topAnchor.constraint(equalTo: topAnchor),
            tintOverlay.leadingAnchor.constraint(equalTo: leadingAnchor),
            tintOverlay.trailingAnchor.constraint(equalTo: trailingAnchor),
            tintOverlay.bottomAnchor.constraint(equalTo: bottomAnchor),

            iconView.centerXAnchor.constraint(equalTo: centerXAnchor),
            iconView.centerYAnchor.constraint(equalTo: centerYAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.transform = self.isHighlighted
                    ? CGAffineTransform(scaleX: 0.93, y: 0.93)
                    : .identity
                self.alpha = self.isHighlighted ? 0.80 : 1.0
            }
        }
    }

    func configure(symbolName: String, tint: UIColor, highlightedBorder: Bool) {
        iconView.image = UIImage(
            systemName: symbolName,
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 16.5, weight: .semibold)
        )
        iconView.tintColor = tint
        tintOverlay.backgroundColor = highlightedBorder
            ? UIColor(white: 1.0, alpha: 0.16)
            : UIColor(white: 1.0, alpha: 0.12)
        layer.borderColor = highlightedBorder
            ? tint.withAlphaComponent(0.45).cgColor
            : UIColor(white: 1.0, alpha: 0.22).cgColor
    }
}

/// Minimal season tab with crisp white active typography and a subtle `2pt` glowing accent underline pill.
@MainActor
private final class SeasonUnderlineTabControl: UIControl {
    private let titleLabel = UILabel()
    private let indicatorView = UIView()

    init(title: String) {
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false

        titleLabel.text = title
        titleLabel.textAlignment = .center
        titleLabel.font = .systemFont(ofSize: 15, weight: .medium)
        titleLabel.textColor = UIColor(white: 1.0, alpha: 0.48)
        titleLabel.isUserInteractionEnabled = false
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(titleLabel)

        indicatorView.layer.cornerRadius = 1
        indicatorView.isUserInteractionEnabled = false
        indicatorView.alpha = 0
        indicatorView.layer.shadowRadius = 4
        indicatorView.layer.shadowOpacity = 0.75
        indicatorView.layer.shadowOffset = .zero
        indicatorView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(indicatorView)

        NSLayoutConstraint.activate([
            titleLabel.topAnchor.constraint(equalTo: topAnchor, constant: 4),
            titleLabel.leadingAnchor.constraint(equalTo: leadingAnchor),
            titleLabel.trailingAnchor.constraint(equalTo: trailingAnchor),
            titleLabel.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -8),

            indicatorView.centerXAnchor.constraint(equalTo: centerXAnchor),
            indicatorView.bottomAnchor.constraint(equalTo: bottomAnchor),
            indicatorView.widthAnchor.constraint(equalToConstant: 22),
            indicatorView.heightAnchor.constraint(equalToConstant: 2),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        bounds.insetBy(dx: -8, dy: -6).contains(point)
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.12) {
                self.titleLabel.alpha = self.isHighlighted ? 0.62 : 1.0
            }
        }
    }

    func setSelected(_ selected: Bool, glowColor: UIColor, animated: Bool) {
        titleLabel.font = .systemFont(ofSize: selected ? 15.5 : 15, weight: selected ? .semibold : .medium)
        indicatorView.backgroundColor = glowColor
        indicatorView.layer.shadowColor = glowColor.cgColor

        let apply = {
            self.titleLabel.textColor = selected ? .white : UIColor(white: 1.0, alpha: 0.48)
            self.indicatorView.alpha = selected ? 1.0 : 0.0
            self.indicatorView.transform = selected
                ? .identity
                : CGAffineTransform(scaleX: 0.4, y: 1.0)
        }

        if animated {
            UIView.animate(withDuration: 0.22, delay: 0, options: [.curveEaseOut, .allowUserInteraction], animations: apply)
        } else {
            apply()
        }
    }
}

@MainActor
private final class DetailPressControl: UIControl {
    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.alpha = self.isHighlighted ? 0.68 : 1.0
            }
        }
    }
}

/// Text-only action button with generous touch hit area while remaining visually minimal.
@MainActor
private final class QuietTapButton: UIButton {
    override func point(inside point: CGPoint, with event: UIEvent?) -> Bool {
        bounds.insetBy(dx: -8, dy: -10).contains(point)
    }
}

/// Clean circular cast portrait tile (`54×54` avatar + name + quiet role underneath).
@MainActor
private final class CastMemberCardView: UIControl {
    private let avatarView = AvatarBadgeView()
    private let nameLabel = UILabel()
    private let roleLabel = UILabel()

    private var onTapProfile: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        translatesAutoresizingMaskIntoConstraints = false
        addTarget(self, action: #selector(handleProfileTap), for: .touchUpInside)

        avatarView.isUserInteractionEnabled = false
        avatarView.layer.borderWidth = 0.5
        avatarView.layer.borderColor = UIColor(white: 1.0, alpha: 0.16).cgColor
        avatarView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(avatarView)

        nameLabel.font = .systemFont(ofSize: 13, weight: .medium)
        nameLabel.textColor = .white
        nameLabel.textAlignment = .center
        nameLabel.numberOfLines = 1
        nameLabel.lineBreakMode = .byTruncatingTail
        nameLabel.adjustsFontSizeToFitWidth = true
        nameLabel.minimumScaleFactor = 0.85
        nameLabel.isUserInteractionEnabled = false
        nameLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(nameLabel)

        roleLabel.font = .systemFont(ofSize: 11.5, weight: .regular)
        roleLabel.textColor = UIColor(white: 1.0, alpha: 0.50)
        roleLabel.textAlignment = .center
        roleLabel.numberOfLines = 1
        roleLabel.lineBreakMode = .byTruncatingTail
        roleLabel.isUserInteractionEnabled = false
        roleLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(roleLabel)

        NSLayoutConstraint.activate([
            widthAnchor.constraint(equalToConstant: 68),

            avatarView.topAnchor.constraint(equalTo: topAnchor),
            avatarView.centerXAnchor.constraint(equalTo: centerXAnchor),
            avatarView.widthAnchor.constraint(equalToConstant: 54),
            avatarView.heightAnchor.constraint(equalToConstant: 54),

            nameLabel.topAnchor.constraint(equalTo: avatarView.bottomAnchor, constant: 8),
            nameLabel.leadingAnchor.constraint(equalTo: leadingAnchor),
            nameLabel.trailingAnchor.constraint(equalTo: trailingAnchor),

            roleLabel.topAnchor.constraint(equalTo: nameLabel.bottomAnchor, constant: 2),
            roleLabel.leadingAnchor.constraint(equalTo: leadingAnchor),
            roleLabel.trailingAnchor.constraint(equalTo: trailingAnchor),
            roleLabel.bottomAnchor.constraint(lessThanOrEqualTo: bottomAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.alpha = self.isHighlighted ? 0.68 : 1.0
                self.avatarView.transform = self.isHighlighted
                    ? CGAffineTransform(scaleX: 0.96, y: 0.96)
                    : .identity
            }
        }
    }

    func configure(
        name: String,
        role: String,
        mood: ArtworkMood,
        onTapProfile: @escaping () -> Void
    ) {
        self.onTapProfile = onTapProfile
        avatarView.configure(name: name, mood: mood, fontSize: 18)
        nameLabel.text = name
        roleLabel.text = role
        accessibilityLabel = "\(name)，\(role)"
    }

    @objc private func handleProfileTap() {
        onTapProfile?()
    }
}

/// Sleek `98×138` continuous-squircle poster card used inside the `相关作品` horizontal shelf.
@MainActor
private final class RelatedPosterCardView: UIControl {
    private let artworkView = MediaArtworkView()
    private let badgeContainer = UIView()
    private let badgeLabel = UILabel()
    private let titleLabel = UILabel()
    private let subtitleLabel = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        translatesAutoresizingMaskIntoConstraints = false

        artworkView.isUserInteractionEnabled = false
        artworkView.applyContinuousCorners(11)
        artworkView.layer.borderWidth = 0.5
        artworkView.layer.borderColor = UIColor(white: 1.0, alpha: 0.10).cgColor
        artworkView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(artworkView)

        badgeContainer.isUserInteractionEnabled = false
        badgeContainer.applyContinuousCorners(5)
        badgeContainer.isHidden = true
        badgeContainer.translatesAutoresizingMaskIntoConstraints = false
        artworkView.addSubview(badgeContainer)

        badgeLabel.font = .systemFont(ofSize: 10, weight: .bold)
        badgeLabel.isUserInteractionEnabled = false
        badgeLabel.translatesAutoresizingMaskIntoConstraints = false
        badgeContainer.addSubview(badgeLabel)

        titleLabel.font = .systemFont(ofSize: 12.5, weight: .medium)
        titleLabel.textColor = UIColor(white: 1.0, alpha: 0.90)
        titleLabel.numberOfLines = 2
        titleLabel.lineBreakMode = .byTruncatingTail
        titleLabel.isUserInteractionEnabled = false
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(titleLabel)

        subtitleLabel.font = .systemFont(ofSize: 11, weight: .regular)
        subtitleLabel.textColor = UIColor(white: 1.0, alpha: 0.50)
        subtitleLabel.numberOfLines = 1
        subtitleLabel.lineBreakMode = .byTruncatingTail
        subtitleLabel.isUserInteractionEnabled = false
        subtitleLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(subtitleLabel)

        NSLayoutConstraint.activate([
            widthAnchor.constraint(equalToConstant: 98),

            artworkView.topAnchor.constraint(equalTo: topAnchor),
            artworkView.leadingAnchor.constraint(equalTo: leadingAnchor),
            artworkView.trailingAnchor.constraint(equalTo: trailingAnchor),
            artworkView.heightAnchor.constraint(equalToConstant: 138),

            badgeContainer.topAnchor.constraint(equalTo: artworkView.topAnchor, constant: 6),
            badgeContainer.trailingAnchor.constraint(equalTo: artworkView.trailingAnchor, constant: -6),

            badgeLabel.topAnchor.constraint(equalTo: badgeContainer.topAnchor, constant: 2.5),
            badgeLabel.bottomAnchor.constraint(equalTo: badgeContainer.bottomAnchor, constant: -2.5),
            badgeLabel.leadingAnchor.constraint(equalTo: badgeContainer.leadingAnchor, constant: 5.5),
            badgeLabel.trailingAnchor.constraint(equalTo: badgeContainer.trailingAnchor, constant: -5.5),

            titleLabel.topAnchor.constraint(equalTo: artworkView.bottomAnchor, constant: 7),
            titleLabel.leadingAnchor.constraint(equalTo: leadingAnchor),
            titleLabel.trailingAnchor.constraint(equalTo: trailingAnchor),

            subtitleLabel.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 2),
            subtitleLabel.leadingAnchor.constraint(equalTo: leadingAnchor),
            subtitleLabel.trailingAnchor.constraint(equalTo: trailingAnchor),
            subtitleLabel.bottomAnchor.constraint(lessThanOrEqualTo: bottomAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.alpha = self.isHighlighted ? 0.72 : 1.0
                self.artworkView.transform = self.isHighlighted
                    ? CGAffineTransform(scaleX: 0.97, y: 0.97)
                    : .identity
            }
        }
    }

    func configure(
        mood: ArtworkMood,
        monogram: String,
        title: String,
        subtitle: String,
        badgeText: String?,
        badgeFill: UIColor,
        badgeInk: UIColor,
        bookStyle: Bool,
        coverURL: URL?
    ) {
        artworkView.configure(
            mood: mood,
            monogram: monogram,
            bookStyle: bookStyle,
            showBottomScrim: false,
            coverURL: coverURL
        )
        titleLabel.text = title
        subtitleLabel.text = subtitle
        if let badgeText, !badgeText.isEmpty {
            badgeContainer.isHidden = false
            badgeContainer.backgroundColor = badgeFill
            badgeLabel.text = badgeText
            badgeLabel.textColor = badgeInk
        } else {
            badgeContainer.isHidden = true
        }
    }
}

/// One picture of a post at its own shape (square when unknown); a tap opens the gallery.
private final class PostPictureView: UIControl {
    private let imageView = UIImageView()
    private let loader = RemoteImageLoader()
    private let url: URL

    init(url: URL, ratio: Double) {
        self.url = url
        super.init(frame: .zero)
        isAccessibilityElement = true
        accessibilityTraits = [.image, .button]
        backgroundColor = UIColor(white: 1.0, alpha: 0.06)
        layer.cornerRadius = 12
        clipsToBounds = true
        imageView.contentMode = .scaleAspectFill
        imageView.isUserInteractionEnabled = false
        imageView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(imageView)
        NSLayoutConstraint.activate([
            imageView.topAnchor.constraint(equalTo: topAnchor),
            imageView.leadingAnchor.constraint(equalTo: leadingAnchor),
            imageView.trailingAnchor.constraint(equalTo: trailingAnchor),
            imageView.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        heightAnchor.constraint(equalTo: widthAnchor, multiplier: 1 / CGFloat(ratio > 0 ? ratio : 1)).isActive = true
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        guard window != nil else { return }
        loader.load(url) { [weak self] image, _ in self?.imageView.image = image }
    }
}

/// The detail's loading spinner, or its failure with 重试; collapses once the detail is in.
@MainActor
private final class DetailLoadStatusView: UIStackView {
    var onRetry: (() -> Void)?
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let messageLabel = UILabel()
    private let retryButton = UIButton(type: .system)

    override init(frame: CGRect) {
        super.init(frame: frame)
        axis = .vertical
        alignment = .center
        spacing = 10
        spinner.color = UIColor(white: 1.0, alpha: 0.7)
        messageLabel.font = .systemFont(ofSize: 13.5, weight: .medium)
        messageLabel.textColor = UIColor(white: 1.0, alpha: 0.7)
        messageLabel.numberOfLines = 0
        messageLabel.textAlignment = .center
        var config = UIButton.Configuration.tinted()
        config.cornerStyle = .capsule
        config.title = "重试"
        config.baseForegroundColor = .white
        retryButton.configuration = config
        retryButton.addAction(UIAction { [weak self] _ in self?.onRetry?() }, for: .touchUpInside)
        addArrangedSubview(spinner)
        addArrangedSubview(messageLabel)
        addArrangedSubview(retryButton)
        isHidden = true
    }

    required init(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    /// Neither loading nor a message hides the row.
    func configure(loading: Bool, message: String?) {
        isHidden = !loading && message == nil
        spinner.isHidden = !loading
        if loading { spinner.startAnimating() } else { spinner.stopAnimating() }
        messageLabel.text = message
        messageLabel.isHidden = message == nil
        retryButton.isHidden = message == nil
    }
}
