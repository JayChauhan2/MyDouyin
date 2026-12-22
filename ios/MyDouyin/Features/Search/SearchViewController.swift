import UIKit

/// Cross-platform & single-mode search screen with compact top search bar, removable recent chips,
/// ranked hot trends, secondary category tabs, and compact user list rows.
@MainActor
final class SearchViewController: UIViewController, SystemNavigationBarHiding {

    var prefersHiddenNavigationBar: Bool { true }

    enum SearchResultTab: String, CaseIterable, Hashable, Sendable {
        case all
        case video
        case live
        case user

        var title: String {
            switch self {
            case .all: return "综合"
            case .video: return "视频"
            case .live: return "直播"
            case .user: return "用户"
            }
        }

        var countUnit: String {
            switch self {
            case .user: return "位"
            case .live: return "场"
            case .all, .video: return "条"
            }
        }
    }

    private struct HotTrendItem {
        let rank: Int
        let keyword: String
        let mode: ModeID
    }

    private struct DisplayedResultSection {
        let data: SearchSectionData
        let sourceSectionId: String
        let kind: SearchResultTab
        let totalCount: Int
        let isSingleScope: Bool
        let preferHorizontalRail: Bool
        let switchToTab: SearchResultTab?
    }

    private enum SearchSection {
        case recent([String])
        /// One platform's hot searches: all of them, or its top few in the 全部 overview.
        case hotTrends(mode: ModeID, items: [HotTrendItem], isPreview: Bool)
        /// What is typed (searched on tap) followed by the core's completions.
        case suggestions([String])
        case results(DisplayedResultSection)
        case message(SearchMessage)
        case aiAnswer(String, mode: ModeID)

        var itemCount: Int {
            switch self {
            case .aiAnswer: return 1
            case .recent(let words): return words.count
            case .hotTrends(_, let trends, _): return trends.count
            case .suggestions(let words): return words.count
            case .results(let displayed): return displayed.data.items.count
            case .message: return 1
            }
        }
    }

    fileprivate enum SearchMessage {
        case loading
        case empty(String)
        /// A failed search or one platform's error; `action` is the fix the button offers.
        case failed(text: String, action: CoreErrorAction, source: ModeID?)
        case loadMore(sectionId: String)
    }

    private let store: AppStore
    private let router: AppRouting

    /// Where a search goes: one platform (fast, the default), or every platform at once (slow).
    private enum SearchTarget: Hashable {
        case all
        case platform(ModeID)

        var mode: ModeID? {
            if case .platform(let mode) = self { return mode }
            return nil
        }
    }

    /// Built-in platforms whose core adapter has a hot-search list (`Hot` in internal/core).
    private static let hotSearchModes: Set<ModeID> = [.douyin, .bili, .hongguo, .renren, .ximalaya]
    private static let previewCount = 5
    private static let userPreviewLimit = 3

    private var currentQuery: String = ""
    private var target: SearchTarget
    private(set) var selectedResultTab: SearchResultTab = .all
    /// The platform's POST /api/v1/modes/{mode}/ai_search instead of its search, for plugins that have it.
    private var usesAISearch = false
    private var aiAnswer = ""
    private var sections: [SearchSection] = []
    private var hotByMode: [ModeID: [String]] = [:]
    private var hotLoading: Set<ModeID> = []
    private var suggestions: [String] = []
    /// The query whose results (or failure) are on screen.
    private var submittedQuery = ""
    private var results: [SearchSectionData] = []
    private var followedOverrides: [String: Bool] = [:]
    private var followInFlight: Set<String> = []
    private var isSearching = false
    private var searchError: (any Error)?
    private var loadingMoreId: String?
    private var suggestTask: Task<Void, Never>?
    private var searchTask: Task<Void, Never>?

    private let headerContainer = UIView()
    private let topSearchRow = UIStackView()
    private let sidebarRevealButton = UIButton(type: .system)
    private let searchPillView = UIView()
    private let searchIconView = UIImageView()
    private let searchTextField = UITextField()
    private let clearButton = UIButton(type: .system)
    private let platformScroll = UIScrollView()
    private let platformStack = UIStackView()
    private let resultTabContainer = UIView()
    private let resultTabStack = UIStackView()
    private let resultTabIndicator = UIView()
    private var resultTabButtons: [SearchResultTab: UIButton] = [:]
    private var renderedResultTabs: [SearchResultTab] = []
    private let aiControl = UISegmentedControl(items: ["搜索", "AI 找片"])
    private let headerHairline = UIView()
    private var collectionView: UICollectionView!

    private var mainShell: MainShellController? {
        var current = parent
        while let candidate = current {
            if let shell = candidate as? MainShellController { return shell }
            current = candidate.parent
        }
        return nil
    }

    init(store: AppStore, router: AppRouting) {
        self.store = store
        self.router = router
        self.target = .platform(store.activeMode)
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.canvas
        navigationItem.title = nil
        navigationItem.largeTitleDisplayMode = .never

        setupSearchHeader()
        setupCollectionView()
        updateTargetControls()
        updateResultTabControls()
        rebuildSections()
        loadHot(for: [target.mode ?? store.activeMode])

        observeUserInterfaceStyleChange { vc in
            vc.updateSearchPillChrome(focused: vc.searchTextField.isFirstResponder)
        }

        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleModeDidChange),
            name: .myDouyinModeDidChange,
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
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        navigationController?.syncNavigationBarHiddenForTopViewController(animated: animated)
        refreshSidebarRevealButton()
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        refreshSidebarRevealButton()
        updateResultTabIndicatorPosition(animated: false)
    }

    func refreshSidebarRevealButton() {
        guard isViewLoaded else { return }
        let show = mainShell?.showsSidebarRevealButton == true
        if sidebarRevealButton.isHidden == show {
            sidebarRevealButton.isHidden = !show
        }
    }

    @objc private func didTapShowSidebar() {
        mainShell?.setSidebarCollapsed(false, animated: true)
    }

    // MARK: - Search Header

    private func setupSearchHeader() {
        headerContainer.backgroundColor = Theme.canvas
        headerContainer.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(headerContainer)

        let sidebarCfg = UIImage.SymbolConfiguration(pointSize: 16, weight: .medium)
        sidebarRevealButton.setImage(UIImage(systemName: "sidebar.left", withConfiguration: sidebarCfg), for: .normal)
        sidebarRevealButton.tintColor = Theme.textPrimary
        sidebarRevealButton.backgroundColor = Theme.surface
        sidebarRevealButton.applyContinuousCorners(19)
        sidebarRevealButton.accessibilityLabel = "显示侧边栏"
        sidebarRevealButton.isHidden = true
        sidebarRevealButton.addTarget(self, action: #selector(didTapShowSidebar), for: .touchUpInside)
        sidebarRevealButton.translatesAutoresizingMaskIntoConstraints = false

        searchPillView.backgroundColor = Theme.surface
        searchPillView.applyContinuousCorners(21)
        searchPillView.translatesAutoresizingMaskIntoConstraints = false

        topSearchRow.axis = .horizontal
        topSearchRow.alignment = .center
        topSearchRow.spacing = Theme.Space.sm
        topSearchRow.addArrangedSubview(sidebarRevealButton)
        topSearchRow.addArrangedSubview(searchPillView)
        topSearchRow.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(topSearchRow)

        let iconCfg = UIImage.SymbolConfiguration(pointSize: 15, weight: .medium)
        searchIconView.image = UIImage(systemName: "magnifyingglass", withConfiguration: iconCfg)
        searchIconView.tintColor = Theme.textSecondary
        searchIconView.translatesAutoresizingMaskIntoConstraints = false
        searchPillView.addSubview(searchIconView)

        searchTextField.font = Theme.Font.body()
        searchTextField.textColor = Theme.textPrimary
        searchTextField.attributedPlaceholder = NSAttributedString(
            string: "搜索视频、短剧、影视、直播、小说与播客",
            attributes: [.foregroundColor: Theme.textTertiary]
        )
        searchTextField.returnKeyType = .search
        searchTextField.autocorrectionType = .no
        searchTextField.delegate = self
        searchTextField.addTarget(self, action: #selector(handleTextChanged), for: .editingChanged)
        searchTextField.translatesAutoresizingMaskIntoConstraints = false
        searchPillView.addSubview(searchTextField)

        let clearCfg = UIImage.SymbolConfiguration(pointSize: 15, weight: .medium)
        clearButton.setImage(UIImage(systemName: "xmark.circle.fill", withConfiguration: clearCfg), for: .normal)
        clearButton.tintColor = Theme.textTertiary
        clearButton.isHidden = true
        clearButton.accessibilityLabel = "清空搜索词"
        clearButton.addTarget(self, action: #selector(didTapClear), for: .touchUpInside)
        clearButton.translatesAutoresizingMaskIntoConstraints = false
        searchPillView.addSubview(clearButton)

        platformScroll.showsHorizontalScrollIndicator = false
        platformScroll.alwaysBounceHorizontal = true
        platformStack.axis = .horizontal
        platformStack.spacing = Theme.Space.sm
        platformStack.translatesAutoresizingMaskIntoConstraints = false
        platformScroll.addSubview(platformStack)

        resultTabContainer.accessibilityIdentifier = "search.resultTabBar"
        resultTabContainer.isHidden = true
        resultTabContainer.translatesAutoresizingMaskIntoConstraints = false

        resultTabStack.axis = .horizontal
        resultTabStack.distribution = .fillEqually
        resultTabStack.alignment = .fill
        resultTabStack.translatesAutoresizingMaskIntoConstraints = false
        resultTabContainer.addSubview(resultTabStack)

        resultTabIndicator.applyContinuousCorners(1.5)
        resultTabContainer.addSubview(resultTabIndicator)

        aiControl.selectedSegmentIndex = 0
        aiControl.addTarget(self, action: #selector(handleAIScopeChanged), for: .valueChanged)

        let controls = UIStackView(arrangedSubviews: [platformScroll, resultTabContainer, aiControl])
        controls.axis = .vertical
        controls.spacing = Theme.Space.sm
        controls.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(controls)

        headerHairline.backgroundColor = Theme.hairline
        headerHairline.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(headerHairline)

        let scale = max(traitCollection.displayScale, 2.0)

        NSLayoutConstraint.activate([
            headerContainer.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
            headerContainer.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            headerContainer.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            topSearchRow.topAnchor.constraint(equalTo: headerContainer.topAnchor, constant: Theme.Space.sm),
            topSearchRow.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor, constant: Theme.Space.lg),
            topSearchRow.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor, constant: -Theme.Space.lg),

            sidebarRevealButton.widthAnchor.constraint(equalToConstant: 38),
            sidebarRevealButton.heightAnchor.constraint(equalToConstant: 38),

            searchPillView.heightAnchor.constraint(equalToConstant: 42),

            searchIconView.leadingAnchor.constraint(equalTo: searchPillView.leadingAnchor, constant: 14),
            searchIconView.centerYAnchor.constraint(equalTo: searchPillView.centerYAnchor),
            searchIconView.widthAnchor.constraint(equalToConstant: 18),
            searchIconView.heightAnchor.constraint(equalToConstant: 18),

            searchTextField.leadingAnchor.constraint(equalTo: searchIconView.trailingAnchor, constant: 8),
            searchTextField.trailingAnchor.constraint(equalTo: clearButton.leadingAnchor, constant: -2),
            searchTextField.topAnchor.constraint(equalTo: searchPillView.topAnchor),
            searchTextField.bottomAnchor.constraint(equalTo: searchPillView.bottomAnchor),

            clearButton.trailingAnchor.constraint(equalTo: searchPillView.trailingAnchor, constant: -2),
            clearButton.centerYAnchor.constraint(equalTo: searchPillView.centerYAnchor),
            clearButton.widthAnchor.constraint(equalToConstant: 42),
            clearButton.heightAnchor.constraint(equalToConstant: 42),

            controls.topAnchor.constraint(equalTo: topSearchRow.bottomAnchor, constant: Theme.Space.sm),
            controls.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor),
            controls.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor),
            controls.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor, constant: -Theme.Space.sm),

            platformScroll.heightAnchor.constraint(equalToConstant: 32),
            platformStack.topAnchor.constraint(equalTo: platformScroll.contentLayoutGuide.topAnchor),
            platformStack.bottomAnchor.constraint(equalTo: platformScroll.contentLayoutGuide.bottomAnchor),
            platformStack.leadingAnchor.constraint(equalTo: platformScroll.contentLayoutGuide.leadingAnchor, constant: Theme.Space.lg),
            platformStack.trailingAnchor.constraint(equalTo: platformScroll.contentLayoutGuide.trailingAnchor, constant: -Theme.Space.lg),
            platformStack.heightAnchor.constraint(equalTo: platformScroll.frameLayoutGuide.heightAnchor),

            resultTabContainer.heightAnchor.constraint(equalToConstant: 36),
            resultTabStack.topAnchor.constraint(equalTo: resultTabContainer.topAnchor),
            resultTabStack.leadingAnchor.constraint(equalTo: resultTabContainer.leadingAnchor, constant: Theme.Space.sm),
            resultTabStack.trailingAnchor.constraint(equalTo: resultTabContainer.trailingAnchor, constant: -Theme.Space.sm),
            resultTabStack.bottomAnchor.constraint(equalTo: resultTabContainer.bottomAnchor, constant: -2),

            aiControl.leadingAnchor.constraint(equalTo: controls.leadingAnchor, constant: Theme.Space.lg),
            aiControl.trailingAnchor.constraint(equalTo: controls.trailingAnchor, constant: -Theme.Space.lg),

            headerHairline.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor),
            headerHairline.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor),
            headerHairline.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            headerHairline.heightAnchor.constraint(equalToConstant: 1.0 / scale),
        ])

        updateSearchPillChrome(focused: false)
    }

    private func updateSearchPillChrome(focused: Bool) {
        let scale = max(traitCollection.displayScale, 2.0)
        searchPillView.layer.borderWidth = focused ? 1.5 : (1.0 / scale)
        if focused {
            let accent = Theme.accent(for: store.activeMode).resolvedColor(with: traitCollection)
            searchPillView.layer.borderColor = accent.withAlphaComponent(0.65).cgColor
        } else {
            searchPillView.layer.borderColor = Theme.hairlineStrong.resolvedColor(with: traitCollection).cgColor
        }
    }

    /// The platforms the chip row offers: every visible one that searches (built-ins, and plugins
    /// declaring `search`), in the app's group order.
    private var platformModes: [ModeID] {
        store.visibleGroups.flatMap { store.visibleModes(in: $0) }.filter(\.supportsSearch)
    }

    private func hasHotSearch(_ mode: ModeID) -> Bool {
        Self.hotSearchModes.contains(mode) || mode.capabilities.contains(.suggest)
    }

    private func offersAISearch(_ target: SearchTarget) -> Bool {
        target.mode?.capabilities.contains(.aiSearch) ?? false
    }

    /// The chip row, the AI toggle and the placeholder, from `target`.
    private func updateTargetControls() {
        if let mode = target.mode, !platformModes.contains(mode) {
            target = .platform(store.activeMode)
        }
        if !offersAISearch(target) { usesAISearch = false }

        platformStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        let chips: [(SearchTarget, String)] = [(.all, "全部")] + platformModes.map { (.platform($0), $0.label) }
        for (chipTarget, title) in chips {
            platformStack.addArrangedSubview(makePlatformChip(title: title, target: chipTarget))
        }

        aiControl.isHidden = !offersAISearch(target)
        aiControl.selectedSegmentIndex = usesAISearch ? 1 : 0
        let placeholder: String
        switch target {
        case .all: placeholder = "在所有平台里搜（较慢）"
        case .platform(let mode): placeholder = usesAISearch ? "用一句话描述想看的剧情或感觉" : "搜索\(mode.label)"
        }
        searchTextField.attributedPlaceholder = NSAttributedString(
            string: placeholder,
            attributes: [.foregroundColor: Theme.textTertiary]
        )
    }

    private func makePlatformChip(title: String, target chipTarget: SearchTarget) -> UIButton {
        let selected = chipTarget == target
        let accent = Theme.accent(for: chipTarget.mode ?? store.activeMode)
        var config = UIButton.Configuration.filled()
        config.cornerStyle = .capsule
        config.baseBackgroundColor = selected ? accent : Theme.surface
        config.baseForegroundColor = selected ? .white : Theme.textSecondary
        config.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 14, bottom: 6, trailing: 14)
        var titleAttributes = AttributeContainer()
        titleAttributes.font = UIFont.systemFont(ofSize: 14, weight: selected ? .semibold : .medium)
        config.attributedTitle = AttributedString(title, attributes: titleAttributes)
        let button = UIButton(configuration: config)
        button.accessibilityTraits = selected ? [.button, .selected] : .button
        button.addAction(UIAction { [weak self] _ in self?.selectTarget(chipTarget) }, for: .touchUpInside)
        return button
    }

    /// A chip, or a hot word from another platform: the hot list and the search follow the platform.
    private func selectTarget(_ newTarget: SearchTarget, search: Bool = true) {
        guard newTarget != target else { return }
        target = newTarget
        selectedResultTab = .all
        followedOverrides.removeAll()
        updateTargetControls()
        updateResultTabControls()
        switch newTarget {
        case .all: loadHot(for: platformModes.filter(hasHotSearch))
        case .platform(let mode): loadHot(for: [mode])
        }
        if search, !submittedQuery.isEmpty {
            submitSearch(submittedQuery)
        } else {
            rebuildSections()
        }
    }

    // MARK: - Secondary Result Category Tabs

    static func sectionKind(of data: SearchSectionData) -> SearchResultTab {
        let parts = data.id.split(separator: "#")
        if parts.count >= 2 {
            switch parts[1] {
            case "user": return .user
            case "live": return .live
            case "video": return .video
            default: break
            }
        }
        if data.title == "用户" { return .user }
        if data.title == "直播" { return .live }
        if data.title == "视频" { return .video }
        if !data.items.isEmpty {
            if data.items.allSatisfy({ $0.destination == .creator }) { return .user }
            if data.items.allSatisfy(\.isLive) { return .live }
        }
        return .video
    }

    private struct NormalizedSection {
        let kind: SearchResultTab
        let data: SearchSectionData
        let sourceSectionId: String
    }

    /// Normalizes Core (or mock) sections into typed user / live / video buckets so user cards
    /// always render in the compact list layout even if a source returns mixed items in one section.
    private func normalizedResultSections() -> [NormalizedSection] {
        var out: [NormalizedSection] = []
        for data in results {
            let baseKind = Self.sectionKind(of: data)
            if baseKind == .user || baseKind == .live || data.items.isEmpty {
                out.append(NormalizedSection(kind: baseKind, data: data, sourceSectionId: data.id))
                continue
            }
            let users = data.items.filter { $0.destination == .creator }
            let lives = data.items.filter { $0.destination != .creator && $0.isLive }
            let videos = data.items.filter { $0.destination != .creator && !$0.isLive }

            if users.isEmpty && lives.isEmpty {
                out.append(NormalizedSection(kind: .video, data: data, sourceSectionId: data.id))
                continue
            }
            if !users.isEmpty {
                let userData = SearchSectionData(
                    id: "\(data.id)#split-user",
                    source: data.source,
                    title: "用户",
                    items: users
                )
                out.append(NormalizedSection(kind: .user, data: userData, sourceSectionId: data.id))
            }
            if !lives.isEmpty {
                let liveData = SearchSectionData(
                    id: "\(data.id)#split-live",
                    source: data.source,
                    title: "直播",
                    items: lives
                )
                out.append(NormalizedSection(kind: .live, data: liveData, sourceSectionId: data.id))
            }
            if !videos.isEmpty || !data.errorMessage.isEmpty {
                let videoData = SearchSectionData(
                    id: data.id,
                    source: data.source,
                    title: data.source == .douyin ? "视频" : data.title,
                    items: videos,
                    errorMessage: data.errorMessage,
                    errorCode: data.errorCode,
                    nextCursor: data.nextCursor
                )
                out.append(NormalizedSection(kind: .video, data: videoData, sourceSectionId: data.id))
            }
        }
        return out
    }

    private func availableResultTabs(for normalized: [NormalizedSection]) -> [SearchResultTab] {
        let trimmed = currentQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !submittedQuery.isEmpty, trimmed == submittedQuery, !usesAISearch, target != .all else {
            return []
        }
        if target == .platform(.douyin) {
            return SearchResultTab.allCases
        }
        let kinds = Set(normalized.map(\.kind))
        guard kinds.count > 1 else { return [] }
        let ordered: [SearchResultTab] = [.video, .live, .user].filter { kinds.contains($0) }
        return [.all] + ordered
    }

    private func updateResultTabControls(normalized: [NormalizedSection]? = nil) {
        let tabs = availableResultTabs(for: normalized ?? normalizedResultSections())
        let shouldShow = !tabs.isEmpty
        if !shouldShow {
            resultTabContainer.isHidden = true
            if !renderedResultTabs.isEmpty {
                selectedResultTab = .all
            }
            return
        }
        if !tabs.contains(selectedResultTab) {
            selectedResultTab = .all
        }
        resultTabContainer.isHidden = false
        if tabs != renderedResultTabs {
            renderedResultTabs = tabs
            resultTabStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
            resultTabButtons.removeAll()
            for tab in tabs {
                let button = UIButton(type: .system)
                button.accessibilityIdentifier = "search.resultTab.\(tab.rawValue)"
                button.accessibilityLabel = tab.title
                button.addAction(UIAction { [weak self] _ in
                    self?.selectResultTab(tab)
                }, for: .touchUpInside)
                resultTabStack.addArrangedSubview(button)
                resultTabButtons[tab] = button
            }
        }
        let accent = Theme.accent(for: target.mode ?? store.activeMode)
        resultTabIndicator.backgroundColor = accent
        for tab in tabs {
            guard let button = resultTabButtons[tab] else { continue }
            let selected = tab == selectedResultTab
            var config = UIButton.Configuration.plain()
            config.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 8, bottom: 8, trailing: 8)
            var attrs = AttributeContainer()
            attrs.font = .systemFont(ofSize: 14.5, weight: selected ? .semibold : .medium)
            attrs.foregroundColor = selected ? Theme.textPrimary : Theme.textSecondary
            config.attributedTitle = AttributedString(tab.title, attributes: attrs)
            button.configuration = config
            button.accessibilityTraits = selected ? [.button, .selected] : .button
        }
        resultTabContainer.layoutIfNeeded()
        updateResultTabIndicatorPosition(animated: false)
    }

    private func updateResultTabIndicatorPosition(animated: Bool) {
        guard !resultTabContainer.isHidden,
              let activeButton = resultTabButtons[selectedResultTab],
              activeButton.bounds.width > 0 else {
            resultTabIndicator.isHidden = true
            return
        }
        resultTabIndicator.isHidden = false
        let buttonFrame = resultTabContainer.convert(activeButton.bounds, from: activeButton)
        let indicatorWidth: CGFloat = min(28, max(18, buttonFrame.width * 0.36))
        let targetFrame = CGRect(
            x: buttonFrame.midX - indicatorWidth / 2,
            y: resultTabContainer.bounds.height - 3,
            width: indicatorWidth,
            height: 2.5
        )
        if animated {
            UIView.animate(withDuration: 0.2, delay: 0, options: [.curveEaseOut, .beginFromCurrentState]) {
                self.resultTabIndicator.frame = targetFrame
            }
        } else {
            resultTabIndicator.frame = targetFrame
        }
    }

    func selectResultTab(_ tab: SearchResultTab) {
        guard selectedResultTab != tab else { return }
        selectedResultTab = tab
        updateResultTabControls()
        updateResultTabIndicatorPosition(animated: true)
        rebuildSections()
        if collectionView.contentOffset.y > 0 {
            collectionView.setContentOffset(.zero, animated: false)
        }
    }

    // MARK: - Collection View

    private func setupCollectionView() {
        let layout = UICollectionViewCompositionalLayout { [weak self] sectionIndex, environment in
            guard let self, self.sections.indices.contains(sectionIndex) else {
                return Self.fallbackLayout()
            }
            return self.makeLayout(for: self.sections[sectionIndex], environment: environment)
        }

        collectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        collectionView.backgroundColor = Theme.canvas
        collectionView.keyboardDismissMode = .interactive
        collectionView.alwaysBounceVertical = true
        collectionView.dataSource = self
        collectionView.delegate = self
        collectionView.prefetchDataSource = self

        collectionView.register(RecentSearchChipCell.self, forCellWithReuseIdentifier: RecentSearchChipCell.reuseId)
        collectionView.register(HotTrendRowCell.self, forCellWithReuseIdentifier: HotTrendRowCell.reuseId)
        collectionView.register(SearchMessageCell.self, forCellWithReuseIdentifier: SearchMessageCell.reuseId)
        collectionView.register(SearchAIAnswerCell.self, forCellWithReuseIdentifier: SearchAIAnswerCell.reuseId)
        collectionView.register(SearchUserRowCell.self, forCellWithReuseIdentifier: SearchUserRowCell.reuseId)
        collectionView.register(ShortVideoCardCell.self, forCellWithReuseIdentifier: ShortVideoCardCell.reuseId)
        collectionView.register(DramaPosterCardCell.self, forCellWithReuseIdentifier: DramaPosterCardCell.reuseId)
        collectionView.register(LandscapeVideoCardCell.self, forCellWithReuseIdentifier: LandscapeVideoCardCell.reuseId)
        collectionView.register(LiveRoomCardCell.self, forCellWithReuseIdentifier: LiveRoomCardCell.reuseId)
        collectionView.register(BookListRowCell.self, forCellWithReuseIdentifier: BookListRowCell.reuseId)
        collectionView.register(ZhihuFeedCardCell.self, forCellWithReuseIdentifier: ZhihuFeedCardCell.reuseId)
        collectionView.register(AudioRowCell.self, forCellWithReuseIdentifier: AudioRowCell.reuseId)

        collectionView.register(
            ShelfSectionHeaderView.self,
            forSupplementaryViewOfKind: UICollectionView.elementKindSectionHeader,
            withReuseIdentifier: ShelfSectionHeaderView.reuseId
        )
        collectionView.register(
            SearchPlatformHeaderView.self,
            forSupplementaryViewOfKind: UICollectionView.elementKindSectionHeader,
            withReuseIdentifier: SearchPlatformHeaderView.reuseId
        )

        collectionView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(collectionView)

        NSLayoutConstraint.activate([
            collectionView.topAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            collectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            collectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            collectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private func makeLayout(
        for section: SearchSection,
        environment: any NSCollectionLayoutEnvironment
    ) -> NSCollectionLayoutSection {
        let width = environment.container.effectiveContentSize.width
        let inset = Theme.Space.lg

        switch section {
        case .recent:
            let itemSize = NSCollectionLayoutSize(widthDimension: .estimated(110), heightDimension: .absolute(34))
            let item = NSCollectionLayoutItem(layoutSize: itemSize)
            let groupSize = NSCollectionLayoutSize(widthDimension: .estimated(110), heightDimension: .absolute(34))
            let group = NSCollectionLayoutGroup.horizontal(layoutSize: groupSize, subitems: [item])

            let layoutSection = NSCollectionLayoutSection(group: group)
            layoutSection.orthogonalScrollingBehavior = .continuous
            layoutSection.interGroupSpacing = Theme.Space.sm
            layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: inset, bottom: Theme.Space.lg, trailing: inset)
            layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 34)]
            return layoutSection

        case .aiAnswer:
            let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(96))
            let item = NSCollectionLayoutItem(layoutSize: itemSize)
            let group = NSCollectionLayoutGroup.horizontal(layoutSize: itemSize, subitems: [item])
            let layoutSection = NSCollectionLayoutSection(group: group)
            layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: inset, bottom: Theme.Space.lg, trailing: inset)
            return layoutSection

        case .message(let message):
            let height: CGFloat
            if case .loadMore = message { height = 52 } else { height = 150 }
            let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .absolute(height))
            let item = NSCollectionLayoutItem(layoutSize: itemSize)
            let group = NSCollectionLayoutGroup.horizontal(layoutSize: itemSize, subitems: [item])
            let layoutSection = NSCollectionLayoutSection(group: group)
            layoutSection.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: inset, bottom: Theme.Space.lg, trailing: inset)
            return layoutSection

        case .hotTrends, .suggestions:
            let itemSize = NSCollectionLayoutSize(
                widthDimension: .fractionalWidth(1.0),
                heightDimension: .estimated(50)
            )
            let item = NSCollectionLayoutItem(layoutSize: itemSize)
            let group = NSCollectionLayoutGroup.horizontal(layoutSize: itemSize, subitems: [item])

            let layoutSection = NSCollectionLayoutSection(group: group)
            layoutSection.interGroupSpacing = 0
            layoutSection.contentInsets = NSDirectionalEdgeInsets(
                top: Theme.Space.sm,
                leading: inset,
                bottom: Theme.Space.xxl,
                trailing: inset
            )
            if case .hotTrends = section {
                layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 34)]
            }
            return layoutSection

        case .results(let displayed):
            let data = displayed.data
            if displayed.kind == .user {
                let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(74))
                let item = NSCollectionLayoutItem(layoutSize: itemSize)
                let group = NSCollectionLayoutGroup.horizontal(layoutSize: itemSize, subitems: [item])
                let layoutSection = NSCollectionLayoutSection(group: group)
                layoutSection.interGroupSpacing = 0
                layoutSection.contentInsets = NSDirectionalEdgeInsets(
                    top: Theme.Space.xs,
                    leading: inset,
                    bottom: Theme.Space.lg,
                    trailing: inset
                )
                layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 36)]
                return layoutSection
            }

            let presentation = CardPresentation.of(data.source, aspect: data.items.first?.aspect)
            if presentation == .feedRow {
                let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(176))
                let item = NSCollectionLayoutItem(layoutSize: itemSize)
                let group = NSCollectionLayoutGroup.horizontal(layoutSize: itemSize, subitems: [item])
                let layoutSection = NSCollectionLayoutSection(group: group)
                layoutSection.interGroupSpacing = 0
                layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: 0, bottom: Theme.Space.xl, trailing: 0)
                layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 40)]
                return layoutSection
            }
            if presentation == .bookRow {
                let columns = width >= 760 ? 2 : 1
                let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0 / CGFloat(columns)), heightDimension: .estimated(122))
                let item = NSCollectionLayoutItem(layoutSize: itemSize)
                let groupSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(122))
                let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: groupSize, repeatingSubitem: item, count: columns)
                group.interItemSpacing = .fixed(Theme.Space.md)

                let layoutSection = NSCollectionLayoutSection(group: group)
                layoutSection.interGroupSpacing = 10
                layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: inset, bottom: Theme.Space.xl, trailing: inset)
                layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 40)]
                return layoutSection
            }

            if presentation == .audioRow {
                let columns = width >= 760 ? 2 : 1
                let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0 / CGFloat(columns)), heightDimension: .estimated(90))
                let item = NSCollectionLayoutItem(layoutSize: itemSize)
                let groupSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(90))
                let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: groupSize, repeatingSubitem: item, count: columns)
                group.interItemSpacing = .fixed(Theme.Space.md)

                let layoutSection = NSCollectionLayoutSection(group: group)
                layoutSection.interGroupSpacing = 10
                layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: inset, bottom: Theme.Space.xl, trailing: inset)
                layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 40)]
                return layoutSection
            }

            if !displayed.isSingleScope || displayed.preferHorizontalRail {
                let itemWidth: CGFloat
                let estHeight: CGFloat
                switch presentation {
                case .landscape, .liveRoom:
                    itemWidth = width >= 600 ? 276 : 244
                    estHeight = 204
                case .shortVideo:
                    itemWidth = width >= 600 ? 168 : 150
                    estHeight = 258
                case .poster, .bookRow, .audioRow, .feedRow:
                    itemWidth = width >= 600 ? 146 : 128
                    estHeight = 236
                }

                let itemSize = NSCollectionLayoutSize(widthDimension: .absolute(itemWidth), heightDimension: .estimated(estHeight))
                let item = NSCollectionLayoutItem(layoutSize: itemSize)
                let group = NSCollectionLayoutGroup.horizontal(layoutSize: itemSize, subitems: [item])

                let layoutSection = NSCollectionLayoutSection(group: group)
                layoutSection.orthogonalScrollingBehavior = .continuousGroupLeadingBoundary
                layoutSection.interGroupSpacing = Theme.Space.md
                layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: inset, bottom: Theme.Space.xl, trailing: inset)
                layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 40)]
                return layoutSection
            }

            // Single-platform grid layout
            let columns: Int
            let estHeight: CGFloat
            switch presentation {
            case .poster:
                columns = width >= 900 ? 4 : (width >= 600 ? 3 : 2)
                estHeight = 250
            case .landscape, .liveRoom:
                columns = width >= 900 ? 3 : 2
                estHeight = 180
            case .shortVideo, .bookRow, .audioRow, .feedRow:
                columns = width >= 900 ? 4 : (width >= 600 ? 3 : 2)
                estHeight = 280
            }

            let itemSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0 / CGFloat(columns)), heightDimension: .estimated(estHeight))
            let item = NSCollectionLayoutItem(layoutSize: itemSize)
            let groupSize = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(estHeight))
            let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: groupSize, repeatingSubitem: item, count: columns)
            group.interItemSpacing = .fixed(Theme.Space.md)

            let layoutSection = NSCollectionLayoutSection(group: group)
            layoutSection.interGroupSpacing = Theme.Space.lg
            layoutSection.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: inset, bottom: Theme.Space.xxl, trailing: inset)
            layoutSection.boundarySupplementaryItems = [makeHeaderItem(height: 40)]
            return layoutSection
        }
    }

    private func makeHeaderItem(height: CGFloat) -> NSCollectionLayoutBoundarySupplementaryItem {
        let size = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .estimated(height))
        return NSCollectionLayoutBoundarySupplementaryItem(
            layoutSize: size,
            elementKind: UICollectionView.elementKindSectionHeader,
            alignment: .top
        )
    }

    private static func fallbackLayout() -> NSCollectionLayoutSection {
        let size = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1.0), heightDimension: .absolute(60))
        let item = NSCollectionLayoutItem(layoutSize: size)
        let group = NSCollectionLayoutGroup.horizontal(layoutSize: size, subitems: [item])
        return NSCollectionLayoutSection(group: group)
    }

    // MARK: - Section Data Builder

    private func rebuildSections() {
        let trimmed = currentQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalized = normalizedResultSections()
        updateResultTabControls(normalized: normalized)
        var built: [SearchSection] = []

        if trimmed.isEmpty {
            if !store.recentSearches.isEmpty {
                built.append(.recent(store.recentSearches))
            }
            built.append(contentsOf: hotSections())
        } else if trimmed == submittedQuery {
            if isSearching {
                built.append(.message(.loading))
            } else if let searchError {
                built.append(.message(Self.failure(searchError, source: nil)))
            } else if normalized.isEmpty, aiAnswer.isEmpty {
                built.append(.message(.empty("没有找到「\(trimmed)」相关内容")))
            }
            if !isSearching, !aiAnswer.isEmpty, let mode = target.mode {
                built.append(.aiAnswer(aiAnswer, mode: mode))
            }

            let isSingleScope = target != .all
            let hasTabs = !resultTabContainer.isHidden
            let activeTab = hasTabs ? selectedResultTab : .all
            let filtered: [NormalizedSection]
            if activeTab == .all {
                filtered = normalized
            } else {
                filtered = normalized.filter { $0.kind == activeTab }
            }

            let hasNonUserInAll = activeTab == .all && filtered.contains { $0.kind != .user && !$0.data.items.isEmpty }
            let hasVideoInAll = activeTab == .all && filtered.contains { $0.kind == .video && !$0.data.items.isEmpty }

            if !isSearching, searchError == nil, activeTab != .all, filtered.allSatisfy({ $0.data.items.isEmpty && $0.data.errorMessage.isEmpty }) {
                built.append(.message(.empty("没有找到「\(trimmed)」相关\(activeTab.title)")))
            } else {
                for entry in filtered {
                    let totalCount = entry.data.items.count
                    var displayData = entry.data
                    var switchToTab: SearchResultTab? = nil
                    var preferRail = false

                    if activeTab == .all, entry.kind == .user, hasNonUserInAll, totalCount > Self.userPreviewLimit {
                        displayData = SearchSectionData(
                            id: entry.data.id,
                            source: entry.data.source,
                            title: entry.data.title,
                            items: Array(entry.data.items.prefix(Self.userPreviewLimit)),
                            errorMessage: entry.data.errorMessage,
                            errorCode: entry.data.errorCode,
                            nextCursor: entry.data.nextCursor
                        )
                        if hasTabs { switchToTab = .user }
                    } else if activeTab == .all, entry.kind == .live, hasVideoInAll, !entry.data.items.isEmpty {
                        preferRail = true
                        if hasTabs { switchToTab = .live }
                    }

                    let displayed = DisplayedResultSection(
                        data: displayData,
                        sourceSectionId: entry.sourceSectionId,
                        kind: entry.kind,
                        totalCount: totalCount,
                        isSingleScope: isSingleScope,
                        preferHorizontalRail: preferRail,
                        switchToTab: switchToTab
                    )
                    built.append(.results(displayed))

                    if displayData.items.isEmpty, !displayData.errorMessage.isEmpty {
                        built.append(.message(.failed(
                            text: displayData.errorMessage,
                            action: Self.action(forCode: displayData.errorCode),
                            source: displayData.source
                        )))
                    } else if isSingleScope, !usesAISearch, !displayData.nextCursor.isEmpty, !preferRail {
                        built.append(.message(loadingMoreId == entry.sourceSectionId ? .loading : .loadMore(sectionId: entry.sourceSectionId)))
                    }
                }
            }
        } else {
            built.append(.suggestions([trimmed] + suggestions.filter { $0 != trimmed }))
        }

        sections = built
        collectionView.reloadData()
    }

    /// One platform: its whole hot list, or a note that it has none. 全部: each platform's top few.
    private func hotSections() -> [SearchSection] {
        func items(_ mode: ModeID, limit: Int) -> [HotTrendItem] {
            (hotByMode[mode] ?? []).prefix(limit).enumerated().map { HotTrendItem(rank: $0 + 1, keyword: $1, mode: mode) }
        }
        switch target {
        case .platform(let mode):
            let list = items(mode, limit: .max)
            if !list.isEmpty { return [.hotTrends(mode: mode, items: list, isPreview: false)] }
            if hotLoading.contains(mode) || usesAISearch { return [] }
            return [.message(.empty("\(mode.label)没有热搜榜，直接输入关键词搜索"))]
        case .all:
            return platformModes.filter(hasHotSearch).compactMap { mode in
                let list = items(mode, limit: Self.previewCount)
                return list.isEmpty ? nil : .hotTrends(mode: mode, items: list, isPreview: true)
            }
        }
    }

    private static func action(forCode code: String) -> CoreErrorAction {
        switch code {
        case "need_login": return .login
        case "need_proxy": return .proxy
        case "need_companion", "need_local_t3": return .companion
        default: return .retry
        }
    }

    private static func failure(_ error: any Error, source: ModeID?) -> SearchMessage {
        if case .server(_, let detail)? = error as? CoreClientError {
            return .failed(text: detail.message, action: detail.action, source: source)
        }
        return .failed(text: error.localizedDescription, action: .retry, source: source)
    }

    /// Each platform's hot keywords, and the recent queries, from GET /api/v1/search/suggest with q="";
    /// a platform loads once per screen, all of them in parallel.
    private func loadHot(for modes: [ModeID]) {
        let wanted = modes.filter { hotByMode[$0] == nil && !hotLoading.contains($0) }
        guard !wanted.isEmpty else { return }
        hotLoading.formUnion(wanted)
        for mode in wanted {
            Task { [weak self] in
                guard let self else { return }
                var hot: [String] = []
                if self.store.usesMockData {
                    hot = (try? await self.store.media().hotKeywords(for: mode)) ?? []
                } else if let reply = try? await self.store.client().suggest(query: "", mode: mode) {
                    hot = reply.hot
                    self.store.updateRecentSearches(reply.recent)
                }
                self.hotLoading.remove(mode)
                self.hotByMode[mode] = hot
                if self.currentQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    self.rebuildSections()
                }
            }
        }
    }

    /// Live completions while typing, 250 ms after the last keystroke.
    private func scheduleSuggestions(for query: String) {
        suggestTask?.cancel()
        suggestions = []
        guard !query.isEmpty, !store.usesMockData, !usesAISearch else { return }
        let mode = target.mode ?? store.activeMode
        suggestTask = Task { [weak self] in
            try? await Task.sleepCompat(milliseconds: 250)
            guard !Task.isCancelled, let self,
                  let reply = try? await self.store.client().suggest(query: query, mode: mode),
                  !Task.isCancelled,
                  self.currentQuery.trimmingCharacters(in: .whitespacesAndNewlines) == query else { return }
            self.suggestions = reply.suggestions
            self.rebuildSections()
        }
    }

    /// Searches the chosen platform, or every one (GET /api/v1/search); a newer query or target cancels it.
    private func submitSearch(_ query: String) {
        searchTask?.cancel()
        suggestTask?.cancel()
        submittedQuery = query
        results = []
        followedOverrides.removeAll()
        followInFlight.removeAll()
        aiAnswer = ""
        searchError = nil
        loadingMoreId = nil
        guard !query.isEmpty else {
            isSearching = false
            rebuildSections()
            return
        }
        isSearching = true
        let mode = target.mode
        let asksAI = usesAISearch
        if !asksAI {
            store.addRecentSearch(query)
        }
        searchTask = Task { [weak self] in
            guard let self else { return }
            do {
                if asksAI, let mode {
                    let found = try await self.store.aiSearch(prompt: query, in: mode)
                    guard !Task.isCancelled else { return }
                    self.aiAnswer = found.answer
                    self.results = found.section.items.isEmpty ? [] : [found.section]
                } else {
                    let sections = try await self.store.media().search(query: query, mode: mode, cursor: "")
                    guard !Task.isCancelled else { return }
                    self.results = sections
                }
            } catch {
                guard !Task.isCancelled else { return }
                self.searchError = error
            }
            self.isSearching = false
            self.rebuildSections()
        }
        rebuildSections()
    }

    /// The next page of one platform's results, in single-platform scope.
    private func loadMore(sectionId: String) {
        guard loadingMoreId == nil, let index = results.firstIndex(where: { $0.id == sectionId }) else { return }
        let section = results[index]
        let expectedKind = Self.sectionKind(of: section)
        let query = submittedQuery
        loadingMoreId = sectionId
        rebuildSections()
        Task { [weak self] in
            guard let self else { return }
            do {
                let page = try await self.store.media().search(query: query, mode: section.source, cursor: section.nextCursor)
                guard query == self.submittedQuery, let current = self.results.firstIndex(where: { $0.id == sectionId }) else { return }
                let more = page.first { $0.source == section.source && Self.sectionKind(of: $0) == expectedKind }
                    ?? page.first { $0.source == section.source }
                let seen = Set(self.results[current].items.map(\.id))
                let old = self.results[current]
                self.results[current] = SearchSectionData(
                    id: old.id, source: old.source, title: old.title,
                    items: old.items + (more?.items ?? []).filter { !seen.contains($0.id) },
                    errorMessage: "", errorCode: "", nextCursor: more?.nextCursor ?? ""
                )
            } catch {
                ToastPresenter.show("加载更多失败：\(error.localizedDescription)", in: self)
            }
            self.loadingMoreId = nil
            self.rebuildSections()
        }
    }

    private func isUserFollowed(_ card: MediaCard) -> Bool {
        followedOverrides[card.id] ?? (card.extra["followed"]?.boolValue ?? false)
    }

    private func toggleFollow(for card: MediaCard) {
        guard !followInFlight.contains(card.id) else { return }
        let targetState = !isUserFollowed(card)
        followInFlight.insert(card.id)
        collectionView.reloadData()
        Task { [weak self] in
            guard let self else { return }
            do {
                let updated = try await self.store.setFollowing(
                    targetState,
                    source: card.source,
                    id: card.id,
                    authorId: card.creatorId
                )
                self.followedOverrides[card.id] = updated
            } catch {
                ToastPresenter.show("关注操作失败：\(error.localizedDescription)", in: self)
            }
            self.followInFlight.remove(card.id)
            self.collectionView.reloadData()
        }
    }

    private func performMessageAction(_ message: SearchMessage) {
        switch message {
        case .loadMore(let sectionId):
            loadMore(sectionId: sectionId)
        case .failed(_, let action, let source):
            switch action {
            case .login: router.openAccounts(highlighting: source ?? target.mode ?? store.activeMode, from: self)
            case .proxy: router.openAccounts(highlighting: nil, from: self)
            case .companion: router.openCompanion(from: self)
            default: submitSearch(submittedQuery)
            }
        case .empty, .loading:
            break
        }
    }

    /// Programmatically triggers a search (e.g. from `mydouyin://search?q=...` deep link).
    func openSearch(query: String) {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        loadViewIfNeeded()
        applyQuery(trimmed, commitRecent: true)
    }

    private func applyQuery(_ keyword: String, commitRecent: Bool) {
        currentQuery = keyword
        searchTextField.text = keyword
        clearButton.isHidden = keyword.isEmpty
        if commitRecent {
            searchTextField.resignFirstResponder()
            submitSearch(keyword)
        } else {
            rebuildSections()
        }
    }

    // MARK: - Actions & Observers

    @objc private func handleTextChanged() {
        currentQuery = searchTextField.text ?? ""
        clearButton.isHidden = currentQuery.isEmpty
        let trimmed = currentQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed != submittedQuery {
            searchTask?.cancel()
            isSearching = false
        }
        scheduleSuggestions(for: trimmed)
        rebuildSections()
    }

    @objc private func didTapClear() {
        searchTask?.cancel()
        submittedQuery = ""
        selectedResultTab = .all
        followedOverrides.removeAll()
        applyQuery("", commitRecent: false)
    }

    @objc private func handleAIScopeChanged() {
        usesAISearch = aiControl.selectedSegmentIndex == 1
        updateTargetControls()
        if !submittedQuery.isEmpty {
            submitSearch(submittedQuery)
        } else {
            rebuildSections()
        }
    }

    /// Switching platform in the app points an unfinished search at the new platform; 全部 stays.
    @objc private func handleModeDidChange() {
        updateSearchPillChrome(focused: searchTextField.isFirstResponder)
        guard target != .all else { return }
        selectTarget(.platform(store.activeMode), search: target.mode != store.activeMode)
    }

    /// Hiding a platform or installing a plugin changes the chips, and may add or drop AI 找片.
    @objc private func handleSettingsDidChange() {
        let chips = platformStack.arrangedSubviews.count
        let hadAI = !aiControl.isHidden
        guard chips != platformModes.count + 1 || hadAI != offersAISearch(target) else { return }
        updateTargetControls()
        rebuildSections()
    }

    @objc private func handleAudioDidChange() {
        if !currentQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            collectionView.reloadData()
        }
    }
}

// MARK: - UITextFieldDelegate

extension SearchViewController: UITextFieldDelegate {
    func textFieldDidBeginEditing(_ textField: UITextField) {
        updateSearchPillChrome(focused: true)
    }

    func textFieldDidEndEditing(_ textField: UITextField) {
        updateSearchPillChrome(focused: false)
    }

    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        let trimmed = (textField.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        applyQuery(trimmed, commitRecent: !trimmed.isEmpty)
        return true
    }
}

// MARK: - UICollectionViewDataSource & Delegate

extension SearchViewController: UICollectionViewDataSource, UICollectionViewDelegate {
    func numberOfSections(in collectionView: UICollectionView) -> Int {
        sections.count
    }

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        sections[section].itemCount
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        let section = sections[indexPath.section]

        switch section {
        case .recent(let words):
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: RecentSearchChipCell.reuseId,
                for: indexPath
            ) as? RecentSearchChipCell else { return UICollectionViewCell() }
            let word = words[indexPath.item]
            cell.configure(word: word) { [weak self] in
                guard let self else { return }
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                self.store.removeRecentSearch(word)
                self.rebuildSections()
            }
            return cell

        case .suggestions(let words):
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: HotTrendRowCell.reuseId,
                for: indexPath
            ) as? HotTrendRowCell else { return UICollectionViewCell() }
            cell.configure(
                rank: 0,
                keyword: words[indexPath.item],
                platformLabel: indexPath.item == 0 ? "搜索" : "",
                accent: Theme.accent(for: target.mode ?? store.activeMode),
                isFirst: indexPath.item == 0,
                isLast: indexPath.item == words.count - 1
            )
            return cell

        case .aiAnswer(let answer, let mode):
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: SearchAIAnswerCell.reuseId,
                for: indexPath
            ) as? SearchAIAnswerCell else { return UICollectionViewCell() }
            cell.configure(answer: answer, mode: mode)
            return cell

        case .message(let message):
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: SearchMessageCell.reuseId,
                for: indexPath
            ) as? SearchMessageCell else { return UICollectionViewCell() }
            cell.configure(message: message, accent: Theme.accent(for: target.mode ?? store.activeMode)) { [weak self] in
                self?.performMessageAction(message)
            }
            return cell

        case .hotTrends(let mode, let trends, _):
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: HotTrendRowCell.reuseId,
                for: indexPath
            ) as? HotTrendRowCell else { return UICollectionViewCell() }
            let item = trends[indexPath.item]
            cell.configure(
                rank: item.rank,
                keyword: item.keyword,
                platformLabel: "",
                accent: Theme.accent(for: mode),
                isFirst: indexPath.item == 0,
                isLast: indexPath.item == trends.count - 1
            )
            return cell

        case .results(let displayed):
            let data = displayed.data
            let card = data.items[indexPath.item]
            if displayed.kind == .user || card.destination == .creator {
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: SearchUserRowCell.reuseId,
                    for: indexPath
                ) as? SearchUserRowCell else { return UICollectionViewCell() }
                let canFollow = card.extra["canFollow"]?.boolValue ?? false
                cell.configure(
                    card: card,
                    followed: isUserFollowed(card),
                    canFollow: canFollow,
                    isFollowLoading: followInFlight.contains(card.id),
                    accent: Theme.accent(for: card.source),
                    isFirst: indexPath.item == 0,
                    isLast: indexPath.item == data.items.count - 1
                ) { [weak self] in
                    self?.toggleFollow(for: card)
                }
                return cell
            }
            switch card.presentation {
            case .shortVideo:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: ShortVideoCardCell.reuseId,
                    for: indexPath
                ) as? ShortVideoCardCell else { return UICollectionViewCell() }
                cell.configure(with: card)
                return cell

            case .poster:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: DramaPosterCardCell.reuseId,
                    for: indexPath
                ) as? DramaPosterCardCell else { return UICollectionViewCell() }
                cell.configure(with: card, aspectOverride: data.source == .hongguo || card.aspect == .portrait ? .portrait : .poster)
                return cell

            case .landscape:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: LandscapeVideoCardCell.reuseId,
                    for: indexPath
                ) as? LandscapeVideoCardCell else { return UICollectionViewCell() }
                cell.configure(with: card)
                return cell

            case .liveRoom:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: LiveRoomCardCell.reuseId,
                    for: indexPath
                ) as? LiveRoomCardCell else { return UICollectionViewCell() }
                cell.configure(with: card)
                return cell

            case .bookRow:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: BookListRowCell.reuseId,
                    for: indexPath
                ) as? BookListRowCell else { return UICollectionViewCell() }
                cell.configure(with: card)
                return cell

            case .feedRow:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: ZhihuFeedCardCell.reuseId,
                    for: indexPath
                ) as? ZhihuFeedCardCell else { return UICollectionViewCell() }
                cell.configure(with: card) { [weak self] in
                    guard let self, !card.creatorId.isEmpty else { return }
                    self.router.openCreator(of: card, from: self)
                }
                return cell

            case .audioRow:
                guard let cell = collectionView.dequeueReusableCell(
                    withReuseIdentifier: AudioRowCell.reuseId,
                    for: indexPath
                ) as? AudioRowCell else { return UICollectionViewCell() }
                let isPlaying = store.activeAudio?.card.id == card.id && store.activeAudio?.isPlaying == true
                cell.configure(with: card, isPlaying: isPlaying) { [weak self] in
                    guard let self else { return }
                    if self.store.activeAudio?.card.id == card.id {
                        self.store.toggleAudioPlayPause()
                    } else {
                        self.store.startAudio(from: card)
                    }
                }
                return cell
            }
        }
    }

    func collectionView(
        _ collectionView: UICollectionView,
        viewForSupplementaryElementOfKind kind: String,
        at indexPath: IndexPath
    ) -> UICollectionReusableView {
        guard kind == UICollectionView.elementKindSectionHeader,
              sections.indices.contains(indexPath.section) else {
            return UICollectionReusableView()
        }

        switch sections[indexPath.section] {
        case .recent:
            guard let header = collectionView.dequeueReusableSupplementaryView(
                ofKind: kind,
                withReuseIdentifier: ShelfSectionHeaderView.reuseId,
                for: indexPath
            ) as? ShelfSectionHeaderView else { return UICollectionReusableView() }
            header.configure(
                title: "最近搜索",
                actionTitle: "清空",
                accent: Theme.textSecondary
            ) { [weak self] in
                guard let self else { return }
                self.store.removeRecentSearch("")
                self.rebuildSections()
            }
            return header

        case .hotTrends(let mode, _, let isPreview):
            guard let header = collectionView.dequeueReusableSupplementaryView(
                ofKind: kind,
                withReuseIdentifier: ShelfSectionHeaderView.reuseId,
                for: indexPath
            ) as? ShelfSectionHeaderView else { return UICollectionReusableView() }
            if isPreview {
                header.configure(title: "\(mode.label)热搜", actionTitle: "查看全部", accent: Theme.accent(for: mode)) { [weak self] in
                    self?.selectTarget(.platform(mode))
                }
            } else {
                header.configure(title: "热搜榜", subtitle: mode.label)
            }
            return header

        case .results(let displayed):
            guard let header = collectionView.dequeueReusableSupplementaryView(
                ofKind: kind,
                withReuseIdentifier: SearchPlatformHeaderView.reuseId,
                for: indexPath
            ) as? SearchPlatformHeaderView else { return UICollectionReusableView() }
            let actionTitle: String?
            if let nextTab = displayed.switchToTab {
                actionTitle = nextTab == .user ? "查看全部 \(displayed.totalCount) 位" : "查看全部"
            } else {
                actionTitle = nil
            }
            header.configure(
                source: displayed.data.source,
                title: displayed.data.title,
                count: displayed.totalCount,
                unit: displayed.kind.countUnit,
                actionTitle: actionTitle,
                accent: Theme.accent(for: displayed.data.source)
            ) { [weak self] in
                guard let nextTab = displayed.switchToTab else { return }
                self?.selectResultTab(nextTab)
            }
            return header

        case .suggestions, .message, .aiAnswer:
            return UICollectionReusableView()
        }
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        guard sections.indices.contains(indexPath.section) else { return }
        switch sections[indexPath.section] {
        case .recent(let words):
            guard words.indices.contains(indexPath.item) else { return }
            applyQuery(words[indexPath.item], commitRecent: true)

        case .hotTrends(let mode, let trends, _):
            guard trends.indices.contains(indexPath.item) else { return }
            selectTarget(.platform(mode), search: false)
            applyQuery(trends[indexPath.item].keyword, commitRecent: true)

        case .suggestions(let words):
            guard words.indices.contains(indexPath.item) else { return }
            applyQuery(words[indexPath.item], commitRecent: true)

        case .results(let displayed):
            let data = displayed.data
            guard data.items.indices.contains(indexPath.item) else { return }
            searchTextField.resignFirstResponder()
            router.openCard(data.items[indexPath.item], playlist: data.items, from: self)

        case .message, .aiAnswer:
            break
        }
    }

    func collectionView(
        _ collectionView: UICollectionView,
        contextMenuConfigurationForItemAt indexPath: IndexPath,
        point: CGPoint
    ) -> UIContextMenuConfiguration? {
        guard sections.indices.contains(indexPath.section),
              case .results(let displayed) = sections[indexPath.section],
              displayed.data.items.indices.contains(indexPath.item) else {
            return nil
        }

        let card = displayed.data.items[indexPath.item]
        if displayed.kind == .user || card.destination == .creator {
            return UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
                guard let self else { return nil }
                var actions: [UIAction] = [
                    UIAction(
                        title: "查看创作者主页",
                        image: UIImage(systemName: "person.crop.circle")
                    ) { [weak self] _ in
                        guard let self else { return }
                        self.router.openCreator(of: card, from: self)
                    }
                ]
                if card.extra["canFollow"]?.boolValue == true {
                    let followed = self.isUserFollowed(card)
                    actions.append(UIAction(
                        title: followed ? "取消关注" : "关注创作者",
                        image: UIImage(systemName: followed ? "person.badge.minus" : "person.badge.plus")
                    ) { [weak self] _ in
                        self?.toggleFollow(for: card)
                    })
                }
                return UIMenu(title: card.title, children: actions)
            }
        }
        return UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
            guard let self else { return nil }
            let collected = self.store.isCollected(card)
            let detail = UIAction(title: "查看详情", image: UIImage(systemName: "info.circle")) { [weak self] _ in
                guard let self else { return }
                self.router.openDetail(for: card, from: self)
            }
            let collect = UIAction(
                title: collected ? "移出收藏" : "加入收藏",
                image: UIImage(systemName: collected ? "bookmark.slash" : "bookmark")
            ) { [weak self] _ in
                Task { [weak self] in
                    do {
                        try await self?.store.setCollectedRemotely(!collected, card: card)
                        guard let self else { return }
                        ToastPresenter.show(collected ? "已移出收藏" : "已加入收藏「\(card.title)」", in: self)
                    } catch {
                        guard let self else { return }
                        ToastPresenter.show("操作失败：\(error.localizedDescription)", in: self)
                    }
                }
            }
            let creator = UIAction(
                title: "查看创作者 · \(card.author)",
                image: UIImage(systemName: "person.crop.circle")
            ) { [weak self] _ in
                guard let self else { return }
                self.router.openCreator(of: card, from: self)
            }
            return UIMenu(title: card.title, children: [detail, collect, creator])
        }
    }
}

// MARK: - UICollectionViewDataSourcePrefetching

extension SearchViewController: UICollectionViewDataSourcePrefetching {
    private func prefetchURLs(for indexPaths: [IndexPath]) -> [URL] {
        var urls: [URL] = []
        urls.reserveCapacity(indexPaths.count * 2)
        for indexPath in indexPaths {
            guard sections.indices.contains(indexPath.section),
                  case .results(let displayed) = sections[indexPath.section],
                  displayed.data.items.indices.contains(indexPath.item) else { continue }
            let card = displayed.data.items[indexPath.item]
            if let cover = card.coverURL { urls.append(cover) }
            if let avatar = card.authorAvatarURL { urls.append(avatar) }
        }
        return urls
    }

    func collectionView(_ collectionView: UICollectionView, prefetchItemsAt indexPaths: [IndexPath]) {
        let urls = prefetchURLs(for: indexPaths)
        guard !urls.isEmpty else { return }
        let scale = max(traitCollection.displayScale, 2.0)
        let targetPixelSize = CGSize(width: 240 * scale, height: 320 * scale)
        Task {
            await ImagePipeline.shared.prefetch(urls: urls, targetPixelSize: targetPixelSize)
        }
    }

    func collectionView(_ collectionView: UICollectionView, cancelPrefetchingForItemsAt indexPaths: [IndexPath]) {
        let urls = prefetchURLs(for: indexPaths)
        guard !urls.isEmpty else { return }
        Task {
            await ImagePipeline.shared.cancelPrefetch(urls: urls)
        }
    }
}

// MARK: - Search Custom Cells & Platform Header

@MainActor
private final class RecentSearchChipCell: UICollectionViewCell {
    static let reuseId = "RecentSearchChipCell"

    private var onRemove: (() -> Void)?
    private let titleLabel = UILabel()
    private let removeButton = UIButton(type: .system)

    override init(frame: CGRect) {
        super.init(frame: frame)
        contentView.backgroundColor = Theme.surfaceElevated
        contentView.applyContinuousCorners(17)
        contentView.layer.borderWidth = 0

        titleLabel.font = .systemFont(ofSize: 13.5, weight: .medium)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(titleLabel)

        let cfg = UIImage.SymbolConfiguration(pointSize: 10, weight: .bold)
        removeButton.setImage(UIImage(systemName: "xmark", withConfiguration: cfg), for: .normal)
        removeButton.tintColor = Theme.textTertiary
        removeButton.accessibilityLabel = "移除搜索记录"
        removeButton.addTarget(self, action: #selector(didTapRemove), for: .touchUpInside)
        removeButton.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(removeButton)

        NSLayoutConstraint.activate([
            titleLabel.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 13),
            titleLabel.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),

            removeButton.leadingAnchor.constraint(equalTo: titleLabel.trailingAnchor, constant: 2),
            removeButton.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -4),
            removeButton.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),
            removeButton.widthAnchor.constraint(equalToConstant: 28),
            removeButton.heightAnchor.constraint(equalToConstant: 34),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.12) {
                self.contentView.alpha = self.isHighlighted ? 0.72 : 1.0
            }
        }
    }

    func configure(word: String, onRemove: @escaping () -> Void) {
        self.onRemove = onRemove
        titleLabel.text = word
    }

    @objc private func didTapRemove() {
        onRemove?()
    }
}

@MainActor
private final class HotTrendRowCell: UICollectionViewCell {
    static let reuseId = "HotTrendRowCell"

    private let cardContainer = UIView()
    private let rankLabel = UILabel()
    private let keywordLabel = UILabel()
    private let platformBadge = PillBadgeView()
    private let arrowView = UIImageView()
    private let separatorView = UIView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .clear
        contentView.backgroundColor = .clear

        cardContainer.backgroundColor = Theme.surface
        cardContainer.layer.cornerCurve = .continuous
        cardContainer.clipsToBounds = true
        cardContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(cardContainer)

        rankLabel.font = Theme.Font.tabularMeta(size: 15, weight: .bold)
        rankLabel.textAlignment = .center
        rankLabel.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(rankLabel)

        keywordLabel.font = .systemFont(ofSize: 15, weight: .medium)
        keywordLabel.textColor = Theme.textPrimary
        keywordLabel.numberOfLines = 1
        keywordLabel.lineBreakMode = .byTruncatingTail
        keywordLabel.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(keywordLabel)

        platformBadge.setContentHuggingPriority(.required, for: .horizontal)
        platformBadge.setContentCompressionResistancePriority(.required, for: .horizontal)
        platformBadge.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(platformBadge)

        let cfg = UIImage.SymbolConfiguration(pointSize: 11, weight: .semibold)
        arrowView.image = UIImage(systemName: "arrow.up.right", withConfiguration: cfg)
        arrowView.tintColor = Theme.textTertiary
        arrowView.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(arrowView)

        separatorView.backgroundColor = Theme.hairline
        separatorView.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(separatorView)

        let scale = max(traitCollection.displayScale, 2.0)

        NSLayoutConstraint.activate([
            cardContainer.topAnchor.constraint(equalTo: contentView.topAnchor),
            cardContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            cardContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            cardContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),
            cardContainer.heightAnchor.constraint(greaterThanOrEqualToConstant: 50),

            rankLabel.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 14),
            rankLabel.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),
            rankLabel.widthAnchor.constraint(equalToConstant: 24),

            keywordLabel.leadingAnchor.constraint(equalTo: rankLabel.trailingAnchor, constant: 10),
            keywordLabel.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),
            keywordLabel.trailingAnchor.constraint(lessThanOrEqualTo: platformBadge.leadingAnchor, constant: -10),

            platformBadge.trailingAnchor.constraint(equalTo: arrowView.leadingAnchor, constant: -8),
            platformBadge.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),

            arrowView.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            arrowView.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),

            separatorView.leadingAnchor.constraint(equalTo: keywordLabel.leadingAnchor),
            separatorView.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            separatorView.bottomAnchor.constraint(equalTo: cardContainer.bottomAnchor),
            separatorView.heightAnchor.constraint(equalToConstant: 1.0 / scale),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.12) {
                self.cardContainer.backgroundColor = self.isHighlighted ? Theme.surfaceElevated : Theme.surface
            }
        }
    }

    /// `rank` 0 shows no number; an empty `platformLabel` hides the badge.
    func configure(rank: Int, keyword: String, platformLabel: String, accent: UIColor, isFirst: Bool, isLast: Bool) {
        rankLabel.text = rank > 0 ? "\(rank)" : ""
        platformBadge.isHidden = platformLabel.isEmpty
        if rank <= 3 {
            rankLabel.textColor = accent
            rankLabel.font = Theme.Font.tabularMeta(size: 16, weight: .bold)
        } else {
            rankLabel.textColor = Theme.textTertiary
            rankLabel.font = Theme.Font.tabularMeta(size: 14, weight: .semibold)
        }

        keywordLabel.text = keyword
        platformBadge.configure(
            text: platformLabel,
            fill: Theme.surfaceElevated,
            ink: Theme.textSecondary
        )

        var maskedCorners: CACornerMask = []
        if isFirst {
            maskedCorners.formUnion([.layerMinXMinYCorner, .layerMaxXMinYCorner])
        }
        if isLast {
            maskedCorners.formUnion([.layerMinXMaxYCorner, .layerMaxXMaxYCorner])
        }
        cardContainer.layer.cornerRadius = maskedCorners.isEmpty ? 0 : Theme.Radius.card
        cardContainer.layer.maskedCorners = maskedCorners
        separatorView.isHidden = isLast
    }
}

@MainActor
private final class SearchPlatformHeaderView: UICollectionReusableView {
    static let reuseId = "SearchPlatformHeaderView"

    private let iconView = UIImageView()
    private let titleLabel = UILabel()
    private let countBadge = PillBadgeView()
    private let actionButton = UIButton(type: .system)
    private var onAction: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)

        iconView.contentMode = .scaleAspectFit
        iconView.applyContinuousCorners(6)
        iconView.clipsToBounds = true
        iconView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(iconView)

        titleLabel.font = Theme.Font.sectionTitle()
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(titleLabel)

        countBadge.translatesAutoresizingMaskIntoConstraints = false
        addSubview(countBadge)

        actionButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .medium)
        actionButton.setContentHuggingPriority(.required, for: .horizontal)
        actionButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        actionButton.addTarget(self, action: #selector(didTapAction), for: .touchUpInside)
        actionButton.translatesAutoresizingMaskIntoConstraints = false
        addSubview(actionButton)

        NSLayoutConstraint.activate([
            iconView.leadingAnchor.constraint(equalTo: leadingAnchor),
            iconView.centerYAnchor.constraint(equalTo: centerYAnchor, constant: 2),
            iconView.widthAnchor.constraint(equalToConstant: 22),
            iconView.heightAnchor.constraint(equalToConstant: 22),

            titleLabel.leadingAnchor.constraint(equalTo: iconView.trailingAnchor, constant: 8),
            titleLabel.centerYAnchor.constraint(equalTo: iconView.centerYAnchor),

            countBadge.leadingAnchor.constraint(equalTo: titleLabel.trailingAnchor, constant: 8),
            countBadge.centerYAnchor.constraint(equalTo: iconView.centerYAnchor),
            countBadge.trailingAnchor.constraint(lessThanOrEqualTo: actionButton.leadingAnchor, constant: -8),

            actionButton.trailingAnchor.constraint(equalTo: trailingAnchor),
            actionButton.centerYAnchor.constraint(equalTo: iconView.centerYAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(
        source: ModeID,
        title: String,
        count: Int,
        unit: String = "条",
        actionTitle: String? = nil,
        accent: UIColor? = nil,
        onAction: (() -> Void)? = nil
    ) {
        ModeIcon.apply(source, to: iconView)
        titleLabel.text = title
        countBadge.configure(
            text: "\(count) \(unit)",
            fill: Theme.surfaceElevated,
            ink: Theme.textSecondary
        )
        self.onAction = onAction
        if let actionTitle, !actionTitle.isEmpty {
            actionButton.isHidden = false
            actionButton.setTitle(actionTitle, for: .normal)
            actionButton.setTitleColor(accent ?? Theme.textSecondary, for: .normal)
        } else {
            actionButton.isHidden = true
            actionButton.setTitle(nil, for: .normal)
        }
    }

    @objc private func didTapAction() {
        onAction?()
    }
}

/// Searching, nothing found, a platform's error with its fix (登录, 代理, 伴侣, 重试), or 加载更多.
@MainActor
private final class SearchMessageCell: UICollectionViewCell {
    static let reuseId = "SearchMessageCell"

    private let spinner = UIActivityIndicatorView(style: .medium)
    private let messageLabel = UILabel()
    private let actionButton = UIButton(type: .system)
    private var onAction: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        messageLabel.font = .systemFont(ofSize: 14, weight: .medium)
        messageLabel.textColor = Theme.textSecondary
        messageLabel.textAlignment = .center
        messageLabel.numberOfLines = 3

        var config = UIButton.Configuration.tinted()
        config.cornerStyle = .capsule
        actionButton.configuration = config
        actionButton.addTarget(self, action: #selector(didTapAction), for: .touchUpInside)

        let stack = UIStackView(arrangedSubviews: [spinner, messageLabel, actionButton])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 10
        stack.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(stack)
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),
            stack.leadingAnchor.constraint(greaterThanOrEqualTo: contentView.leadingAnchor, constant: 12),
            stack.trailingAnchor.constraint(lessThanOrEqualTo: contentView.trailingAnchor, constant: -12),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(message: SearchViewController.SearchMessage, accent: UIColor, onAction: @escaping () -> Void) {
        self.onAction = onAction
        var text = ""
        var actionTitle: String?
        var spinning = false
        switch message {
        case .loading:
            spinning = true
        case .empty(let value):
            text = value
        case .failed(let value, let action, let source):
            text = source.map { "\($0.label)：\(value)" } ?? value
            switch action {
            case .login: actionTitle = "去登录"
            case .proxy: actionTitle = "配置代理"
            case .companion: actionTitle = "连接伴侣"
            default: actionTitle = "重试"
            }
        case .loadMore:
            actionTitle = "加载更多"
        }
        spinner.isHidden = !spinning
        if spinning { spinner.startAnimating() } else { spinner.stopAnimating() }
        messageLabel.text = text
        messageLabel.isHidden = text.isEmpty
        actionButton.isHidden = actionTitle == nil
        actionButton.configuration?.title = actionTitle
        actionButton.configuration?.baseForegroundColor = accent
        actionButton.configuration?.baseBackgroundColor = accent
    }

    @objc private func didTapAction() {
        onAction?()
    }
}
