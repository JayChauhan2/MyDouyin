import UIKit

/// One circular action button in the bottom utility row of `DouyinShareSheetController`.
@MainActor
struct DouyinShareUtilityAction {
    let id: String
    let title: String
    let systemImage: String
    let isDestructive: Bool
    let dismissBeforeAction: Bool
    let handler: @MainActor () -> Void

    init(
        id: String,
        title: String,
        systemImage: String,
        isDestructive: Bool = false,
        dismissBeforeAction: Bool = true,
        handler: @escaping @MainActor () -> Void
    ) {
        self.id = id
        self.title = title
        self.systemImage = systemImage
        self.isDestructive = isDestructive
        self.dismissBeforeAction = dismissBeforeAction
        self.handler = handler
    }
}

/// Native iOS Douyin share sheet (#1340): recent Douyin friends & group chats at the top
/// with search + optional short message input, plus a bottom utility row keeping「复制链接」,
///「系统分享」(UIActivityViewController), and player actions. Compatible with iOS 15.0+.
@MainActor
final class DouyinShareSheetController: UIViewController {

    enum FriendSendState: Equatable {
        case idle
        case sending
        case sent
        case unconfirmed
    }

    static let searchVisibilityThreshold = 4

    // MARK: - Public URL / Share Text Helpers

    /// Public Douyin web URL for a video, note, replay, or live room when the ID is valid.
    nonisolated static func shareURL(for card: MediaCard) -> String? {
        guard card.source == .douyin else { return nil }
        let rawId = card.id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !rawId.isEmpty else { return nil }
        if rawId.hasPrefix("live:") {
            let rid = String(rawId.dropFirst("live:".count)).trimmingCharacters(in: .whitespacesAndNewlines)
            return rid.isEmpty ? nil : "https://live.douyin.com/\(rid)"
        }
        if rawId.hasPrefix("replay:") {
            let rid = String(rawId.dropFirst("replay:".count)).trimmingCharacters(in: .whitespacesAndNewlines)
            return rid.isEmpty ? nil : "https://www.douyin.com/vsdetail/\(rid)"
        }
        if rawId.allSatisfy({ $0.isASCII && $0.isNumber }) {
            return "https://www.douyin.com/video/\(rawId)"
        }
        return nil
    }

    /// Plain-text payload used for clipboard fallback and system share (`UIActivityViewController`).
    nonisolated static func systemShareText(for card: MediaCard) -> String {
        let base: String
        if card.author.isEmpty {
            base = "\(card.title) (\(card.source.label))"
        } else {
            base = "\(card.title) — @\(card.author) (\(card.source.label))"
        }
        if let url = shareURL(for: card) {
            return "\(base)\n\(url)"
        }
        return base
    }

    /// Case-insensitive match against friend remark (`name`) or original `nickname`.
    nonisolated static func matchesQuery(_ query: String, friend: DouyinShareFriendItem) -> Bool {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !trimmed.isEmpty else { return true }
        return friend.name.lowercased().contains(trimmed) || friend.nickname.lowercased().contains(trimmed)
    }

    // MARK: - Dependencies & State

    private let card: MediaCard
    private var isSignedIn: Bool
    private let loadFriends: @MainActor () async throws -> [DouyinShareFriendItem]
    private let sendShare: @MainActor (DouyinShareFriendItem, String) async throws -> DouyinShareSendResult
    private let onSystemShare: @MainActor () -> Void
    private let onRequestSignIn: @MainActor () -> Void
    private let copyToPasteboard: @MainActor (String) -> Void
    private let extraActions: [DouyinShareUtilityAction]

    private var allFriends: [DouyinShareFriendItem] = []
    private(set) var visibleFriends: [DouyinShareFriendItem] = []
    private var sendStates: [String: FriendSendState] = [:]
    private var searchQuery: String = ""
    private var isLoadingFriends = false
    private var loadErrorMessage: String?
    private var loadTask: Task<Void, Never>?
    private var sendTasks: [String: Task<Void, Never>] = [:]
    private var utilityActions: [DouyinShareUtilityAction] = []
    private var utilityButtonsById: [String: UIButton] = [:]

    private(set) var lastStatusMessage: String?

    // MARK: - UI

    private let contentStack = UIStackView()
    private let headerRow = UIView()
    private let titleLabel = UILabel()
    private let subtitleLabel = UILabel()
    private let closeButton = UIButton(type: .system)

    private let searchContainer = UIView()
    private let searchIconView = UIImageView()
    private let searchField = UITextField()

    private let friendsAreaContainer = UIView()
    private var friendsCollectionView: UICollectionView!

    private let loadingView = UIStackView()
    private let loadingSpinner = UIActivityIndicatorView(style: .medium)
    private let loadingLabel = UILabel()

    private let signInCard = UIView()
    private let signInIconView = UIImageView()
    private let signInLabel = UILabel()
    private let signInButton = UIButton(type: .system)

    private let emptyStateStack = UIStackView()
    private let emptyStateLabel = UILabel()
    private let retryButton = UIButton(type: .system)

    private let noteContainer = UIView()
    private let noteField = UITextField()

    private let dividerView = UIView()
    private let utilityScrollView = UIScrollView()
    private let utilityStack = UIStackView()

    private let selectionFeedback = UISelectionFeedbackGenerator()
    private let notificationFeedback = UINotificationFeedbackGenerator()

    // MARK: - Inspection Helpers

    var isShowingSignInPrompt: Bool { !signInCard.isHidden }
    var isSearchFieldVisible: Bool { !searchContainer.isHidden }
    var isNoteFieldVisible: Bool { !noteContainer.isHidden }
    var utilityActionTitles: [String] { utilityActions.map(\.title) }

    func sendState(for friend: DouyinShareFriendItem) -> FriendSendState {
        sendStates[friend.cacheKey] ?? .idle
    }

    // MARK: - Init

    init(
        card: MediaCard,
        isSignedIn: Bool,
        interfaceStyle: UIUserInterfaceStyle = .unspecified,
        extraActions: [DouyinShareUtilityAction] = [],
        loadFriends: @escaping @MainActor () async throws -> [DouyinShareFriendItem],
        sendShare: @escaping @MainActor (DouyinShareFriendItem, String) async throws -> DouyinShareSendResult,
        onSystemShare: @escaping @MainActor () -> Void,
        onRequestSignIn: @escaping @MainActor () -> Void,
        copyToPasteboard: @escaping @MainActor (String) -> Void = { UIPasteboard.general.string = $0 }
    ) {
        self.card = card
        self.isSignedIn = isSignedIn
        self.extraActions = extraActions
        self.loadFriends = loadFriends
        self.sendShare = sendShare
        self.onSystemShare = onSystemShare
        self.onRequestSignIn = onRequestSignIn
        self.copyToPasteboard = copyToPasteboard
        super.init(nibName: nil, bundle: nil)
        overrideUserInterfaceStyle = interfaceStyle
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        loadTask?.cancel()
        sendTasks.values.forEach { $0.cancel() }
    }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.surfacePopover

        setupLayout()
        buildUtilityActions()
        applyDynamicColors()
        observeUserInterfaceStyleChange { vc in
            vc.applyDynamicColors()
        }

        if isSignedIn {
            beginLoadingFriends()
        } else {
            updateFriendsSectionVisibility()
        }
    }

    // MARK: - Public Programmatic Triggers (also used by tests)

    func updateSearchQuery(_ query: String) {
        searchField.text = query
        searchQuery = query
        applySearchFilter()
    }

    func setNoteText(_ text: String) {
        noteField.text = text
    }

    func triggerFriendTap(at index: Int) {
        guard visibleFriends.indices.contains(index) else { return }
        handleFriendSelection(visibleFriends[index])
    }

    @discardableResult
    func triggerUtilityAction(id: String) -> Bool {
        guard let action = utilityActions.first(where: { $0.id == id }) else { return false }
        performUtilityAction(action)
        return true
    }

    // MARK: - UI Setup

    private func setupLayout() {
        contentStack.axis = .vertical
        contentStack.spacing = 12
        contentStack.alignment = .fill
        contentStack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(contentStack)

        NSLayoutConstraint.activate([
            contentStack.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 14),
            contentStack.leadingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.leadingAnchor),
            contentStack.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor),
            contentStack.bottomAnchor.constraint(lessThanOrEqualTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -10),
        ])

        setupHeader()
        setupSearchBar()
        setupFriendsArea()
        setupNoteInput()
        setupDivider()
        setupUtilityRow()

        contentStack.addArrangedSubview(headerRow)
        contentStack.addArrangedSubview(searchContainer)
        contentStack.addArrangedSubview(friendsAreaContainer)
        contentStack.addArrangedSubview(noteContainer)
        contentStack.addArrangedSubview(dividerView)
        contentStack.addArrangedSubview(utilityScrollView)

        contentStack.setCustomSpacing(10, after: headerRow)
        contentStack.setCustomSpacing(10, after: searchContainer)
        contentStack.setCustomSpacing(10, after: friendsAreaContainer)
        contentStack.setCustomSpacing(12, after: noteContainer)
        contentStack.setCustomSpacing(12, after: dividerView)
    }

    private func setupHeader() {
        headerRow.translatesAutoresizingMaskIntoConstraints = false

        titleLabel.text = "分享给朋友"
        titleLabel.font = .systemFont(ofSize: 16, weight: .semibold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        let rawTitle = card.title.trimmingCharacters(in: .whitespacesAndNewlines)
        subtitleLabel.text = rawTitle
        subtitleLabel.font = Theme.Font.meta()
        subtitleLabel.textColor = Theme.textSecondary
        subtitleLabel.lineBreakMode = .byTruncatingTail
        subtitleLabel.isHidden = rawTitle.isEmpty
        subtitleLabel.translatesAutoresizingMaskIntoConstraints = false

        let textStack = UIStackView(arrangedSubviews: [titleLabel, subtitleLabel])
        textStack.axis = .vertical
        textStack.spacing = 2
        textStack.translatesAutoresizingMaskIntoConstraints = false

        closeButton.setImage(
            UIImage(systemName: "xmark", withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .semibold)),
            for: .normal
        )
        closeButton.tintColor = Theme.textSecondary
        closeButton.backgroundColor = Theme.surfaceElevated
        closeButton.layer.cornerRadius = 14
        closeButton.accessibilityLabel = "关闭分享弹窗"
        closeButton.translatesAutoresizingMaskIntoConstraints = false
        closeButton.addTarget(self, action: #selector(didTapClose), for: .touchUpInside)

        headerRow.addSubview(textStack)
        headerRow.addSubview(closeButton)

        NSLayoutConstraint.activate([
            textStack.topAnchor.constraint(equalTo: headerRow.topAnchor),
            textStack.bottomAnchor.constraint(equalTo: headerRow.bottomAnchor),
            textStack.leadingAnchor.constraint(equalTo: headerRow.leadingAnchor, constant: Theme.Space.lg),
            textStack.trailingAnchor.constraint(lessThanOrEqualTo: closeButton.leadingAnchor, constant: -12),

            closeButton.trailingAnchor.constraint(equalTo: headerRow.trailingAnchor, constant: -Theme.Space.lg),
            closeButton.centerYAnchor.constraint(equalTo: headerRow.centerYAnchor),
            closeButton.widthAnchor.constraint(equalToConstant: 28),
            closeButton.heightAnchor.constraint(equalToConstant: 28),
        ])
    }

    private func setupSearchBar() {
        searchContainer.translatesAutoresizingMaskIntoConstraints = false
        searchContainer.isHidden = true

        let pill = UIView()
        pill.tag = 901
        pill.applyContinuousCorners(10)
        pill.translatesAutoresizingMaskIntoConstraints = false
        searchContainer.addSubview(pill)

        searchIconView.image = UIImage(
            systemName: "magnifyingglass",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .medium)
        )
        searchIconView.tintColor = Theme.textTertiary
        searchIconView.translatesAutoresizingMaskIntoConstraints = false

        searchField.placeholder = "搜索好友或群聊"
        searchField.font = .systemFont(ofSize: 14)
        searchField.textColor = Theme.textPrimary
        searchField.clearButtonMode = .whileEditing
        searchField.returnKeyType = .search
        searchField.delegate = self
        searchField.accessibilityIdentifier = "douyinShareSearchField"
        searchField.addTarget(self, action: #selector(searchTextDidChange), for: .editingChanged)
        searchField.translatesAutoresizingMaskIntoConstraints = false

        pill.addSubview(searchIconView)
        pill.addSubview(searchField)

        NSLayoutConstraint.activate([
            pill.topAnchor.constraint(equalTo: searchContainer.topAnchor),
            pill.bottomAnchor.constraint(equalTo: searchContainer.bottomAnchor),
            pill.leadingAnchor.constraint(equalTo: searchContainer.leadingAnchor, constant: Theme.Space.lg),
            pill.trailingAnchor.constraint(equalTo: searchContainer.trailingAnchor, constant: -Theme.Space.lg),
            pill.heightAnchor.constraint(equalToConstant: 36),

            searchIconView.leadingAnchor.constraint(equalTo: pill.leadingAnchor, constant: 10),
            searchIconView.centerYAnchor.constraint(equalTo: pill.centerYAnchor),
            searchIconView.widthAnchor.constraint(equalToConstant: 15),
            searchIconView.heightAnchor.constraint(equalToConstant: 15),

            searchField.leadingAnchor.constraint(equalTo: searchIconView.trailingAnchor, constant: 8),
            searchField.trailingAnchor.constraint(equalTo: pill.trailingAnchor, constant: -8),
            searchField.topAnchor.constraint(equalTo: pill.topAnchor),
            searchField.bottomAnchor.constraint(equalTo: pill.bottomAnchor),
        ])
    }

    private func setupFriendsArea() {
        friendsAreaContainer.translatesAutoresizingMaskIntoConstraints = false

        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .horizontal
        layout.itemSize = CGSize(width: 74, height: 104)
        layout.minimumLineSpacing = 6
        layout.sectionInset = UIEdgeInsets(top: 2, left: Theme.Space.lg, bottom: 2, right: Theme.Space.lg)

        friendsCollectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        friendsCollectionView.backgroundColor = .clear
        friendsCollectionView.showsHorizontalScrollIndicator = false
        friendsCollectionView.alwaysBounceHorizontal = true
        friendsCollectionView.dataSource = self
        friendsCollectionView.delegate = self
        friendsCollectionView.register(DouyinShareFriendCell.self, forCellWithReuseIdentifier: DouyinShareFriendCell.reuseId)
        friendsCollectionView.accessibilityIdentifier = "douyinShareFriendsCollection"
        friendsCollectionView.translatesAutoresizingMaskIntoConstraints = false
        friendsAreaContainer.addSubview(friendsCollectionView)

        // Loading state
        loadingSpinner.hidesWhenStopped = true
        loadingLabel.text = "正在加载抖音好友…"
        loadingLabel.font = Theme.Font.caption()
        loadingLabel.textColor = Theme.textSecondary
        loadingView.axis = .horizontal
        loadingView.spacing = 8
        loadingView.alignment = .center
        loadingView.addArrangedSubview(loadingSpinner)
        loadingView.addArrangedSubview(loadingLabel)
        loadingView.isHidden = true
        loadingView.translatesAutoresizingMaskIntoConstraints = false
        friendsAreaContainer.addSubview(loadingView)

        // Sign-in prompt card (keeps bottom utility row usable when signed out)
        signInCard.applyContinuousCorners(14)
        signInCard.layer.borderWidth = 1.0 / UIScreen.main.scale
        signInCard.isHidden = true
        signInCard.translatesAutoresizingMaskIntoConstraints = false

        signInIconView.image = UIImage(
            systemName: "person.crop.circle.badge.exclamationmark",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 22, weight: .medium)
        )
        signInIconView.tintColor = Theme.accent(for: .douyin)
        signInIconView.translatesAutoresizingMaskIntoConstraints = false

        signInLabel.text = "登录抖音后可直接分享给好友和群聊"
        signInLabel.font = .systemFont(ofSize: 13.5, weight: .medium)
        signInLabel.textColor = Theme.textPrimary
        signInLabel.numberOfLines = 2
        signInLabel.translatesAutoresizingMaskIntoConstraints = false

        signInButton.setTitle("去登录", for: .normal)
        signInButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .semibold)
        signInButton.setTitleColor(.white, for: .normal)
        signInButton.backgroundColor = Theme.accent(for: .douyin)
        signInButton.applyContinuousCorners(15)
        signInButton.contentEdgeInsets = UIEdgeInsets(top: 6, left: 14, bottom: 6, right: 14)
        signInButton.setContentHuggingPriority(.required, for: .horizontal)
        signInButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        signInButton.accessibilityIdentifier = "douyinShareSignInButton"
        signInButton.addTarget(self, action: #selector(didTapSignIn), for: .touchUpInside)
        signInButton.translatesAutoresizingMaskIntoConstraints = false

        signInCard.addSubview(signInIconView)
        signInCard.addSubview(signInLabel)
        signInCard.addSubview(signInButton)
        friendsAreaContainer.addSubview(signInCard)

        // Empty / error state
        emptyStateLabel.font = Theme.Font.caption()
        emptyStateLabel.textColor = Theme.textSecondary
        emptyStateLabel.textAlignment = .center
        emptyStateLabel.numberOfLines = 2

        retryButton.setTitle("重试", for: .normal)
        retryButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .semibold)
        retryButton.setTitleColor(Theme.accent(for: .douyin), for: .normal)
        retryButton.addTarget(self, action: #selector(didTapRetryLoad), for: .touchUpInside)
        retryButton.isHidden = true

        emptyStateStack.axis = .vertical
        emptyStateStack.spacing = 6
        emptyStateStack.alignment = .center
        emptyStateStack.addArrangedSubview(emptyStateLabel)
        emptyStateStack.addArrangedSubview(retryButton)
        emptyStateStack.isHidden = true
        emptyStateStack.translatesAutoresizingMaskIntoConstraints = false
        friendsAreaContainer.addSubview(emptyStateStack)

        NSLayoutConstraint.activate([
            friendsAreaContainer.heightAnchor.constraint(equalToConstant: 108),

            friendsCollectionView.topAnchor.constraint(equalTo: friendsAreaContainer.topAnchor),
            friendsCollectionView.bottomAnchor.constraint(equalTo: friendsAreaContainer.bottomAnchor),
            friendsCollectionView.leadingAnchor.constraint(equalTo: friendsAreaContainer.leadingAnchor),
            friendsCollectionView.trailingAnchor.constraint(equalTo: friendsAreaContainer.trailingAnchor),

            loadingView.centerXAnchor.constraint(equalTo: friendsAreaContainer.centerXAnchor),
            loadingView.centerYAnchor.constraint(equalTo: friendsAreaContainer.centerYAnchor),

            signInCard.leadingAnchor.constraint(equalTo: friendsAreaContainer.leadingAnchor, constant: Theme.Space.lg),
            signInCard.trailingAnchor.constraint(equalTo: friendsAreaContainer.trailingAnchor, constant: -Theme.Space.lg),
            signInCard.centerYAnchor.constraint(equalTo: friendsAreaContainer.centerYAnchor),
            signInCard.heightAnchor.constraint(greaterThanOrEqualToConstant: 68),

            signInIconView.leadingAnchor.constraint(equalTo: signInCard.leadingAnchor, constant: 14),
            signInIconView.centerYAnchor.constraint(equalTo: signInCard.centerYAnchor),
            signInIconView.widthAnchor.constraint(equalToConstant: 26),
            signInIconView.heightAnchor.constraint(equalToConstant: 26),

            signInLabel.leadingAnchor.constraint(equalTo: signInIconView.trailingAnchor, constant: 10),
            signInLabel.trailingAnchor.constraint(lessThanOrEqualTo: signInButton.leadingAnchor, constant: -10),
            signInLabel.topAnchor.constraint(equalTo: signInCard.topAnchor, constant: 14),
            signInLabel.bottomAnchor.constraint(equalTo: signInCard.bottomAnchor, constant: -14),

            signInButton.trailingAnchor.constraint(equalTo: signInCard.trailingAnchor, constant: -14),
            signInButton.centerYAnchor.constraint(equalTo: signInCard.centerYAnchor),
            signInButton.heightAnchor.constraint(equalToConstant: 30),

            emptyStateStack.centerXAnchor.constraint(equalTo: friendsAreaContainer.centerXAnchor),
            emptyStateStack.centerYAnchor.constraint(equalTo: friendsAreaContainer.centerYAnchor),
            emptyStateStack.leadingAnchor.constraint(greaterThanOrEqualTo: friendsAreaContainer.leadingAnchor, constant: Theme.Space.xl),
            emptyStateStack.trailingAnchor.constraint(lessThanOrEqualTo: friendsAreaContainer.trailingAnchor, constant: -Theme.Space.xl),
        ])
    }

    private func setupNoteInput() {
        noteContainer.translatesAutoresizingMaskIntoConstraints = false
        noteContainer.isHidden = true

        let pill = UIView()
        pill.tag = 902
        pill.applyContinuousCorners(10)
        pill.translatesAutoresizingMaskIntoConstraints = false
        noteContainer.addSubview(pill)

        noteField.placeholder = "附言（可选）：点击上方好友头像即可直接分享"
        noteField.font = .systemFont(ofSize: 13.5)
        noteField.textColor = Theme.textPrimary
        noteField.clearButtonMode = .whileEditing
        noteField.returnKeyType = .done
        noteField.delegate = self
        noteField.accessibilityIdentifier = "douyinShareNoteField"
        noteField.translatesAutoresizingMaskIntoConstraints = false
        pill.addSubview(noteField)

        NSLayoutConstraint.activate([
            pill.topAnchor.constraint(equalTo: noteContainer.topAnchor),
            pill.bottomAnchor.constraint(equalTo: noteContainer.bottomAnchor),
            pill.leadingAnchor.constraint(equalTo: noteContainer.leadingAnchor, constant: Theme.Space.lg),
            pill.trailingAnchor.constraint(equalTo: noteContainer.trailingAnchor, constant: -Theme.Space.lg),
            pill.heightAnchor.constraint(equalToConstant: 36),

            noteField.leadingAnchor.constraint(equalTo: pill.leadingAnchor, constant: 12),
            noteField.trailingAnchor.constraint(equalTo: pill.trailingAnchor, constant: -10),
            noteField.topAnchor.constraint(equalTo: pill.topAnchor),
            noteField.bottomAnchor.constraint(equalTo: pill.bottomAnchor),
        ])
    }

    private func setupDivider() {
        dividerView.translatesAutoresizingMaskIntoConstraints = false
        let hairline = 1.0 / max(UIScreen.main.scale, 1)
        dividerView.heightAnchor.constraint(equalToConstant: hairline).isActive = true
    }

    private func setupUtilityRow() {
        utilityScrollView.showsHorizontalScrollIndicator = false
        utilityScrollView.alwaysBounceHorizontal = true
        utilityScrollView.translatesAutoresizingMaskIntoConstraints = false

        utilityStack.axis = .horizontal
        utilityStack.spacing = 14
        utilityStack.alignment = .top
        utilityStack.translatesAutoresizingMaskIntoConstraints = false
        utilityScrollView.addSubview(utilityStack)

        NSLayoutConstraint.activate([
            utilityScrollView.heightAnchor.constraint(equalToConstant: 84),

            utilityStack.topAnchor.constraint(equalTo: utilityScrollView.contentLayoutGuide.topAnchor, constant: 2),
            utilityStack.bottomAnchor.constraint(equalTo: utilityScrollView.contentLayoutGuide.bottomAnchor, constant: -2),
            utilityStack.leadingAnchor.constraint(equalTo: utilityScrollView.contentLayoutGuide.leadingAnchor, constant: Theme.Space.lg),
            utilityStack.trailingAnchor.constraint(equalTo: utilityScrollView.contentLayoutGuide.trailingAnchor, constant: -Theme.Space.lg),
            utilityStack.heightAnchor.constraint(equalTo: utilityScrollView.frameLayoutGuide.heightAnchor, constant: -4),
        ])
    }

    private func buildUtilityActions() {
        let copyAction = DouyinShareUtilityAction(
            id: "copy_link",
            title: "复制链接",
            systemImage: "link",
            dismissBeforeAction: false
        ) { [weak self] in
            self?.performCopyLink()
        }
        let systemShareAction = DouyinShareUtilityAction(
            id: "system_share",
            title: "系统分享",
            systemImage: "square.and.arrow.up",
            dismissBeforeAction: true
        ) { [weak self] in
            self?.onSystemShare()
        }

        utilityActions = [copyAction, systemShareAction] + extraActions
        utilityStack.arrangedSubviews.forEach {
            utilityStack.removeArrangedSubview($0)
            $0.removeFromSuperview()
        }
        utilityButtonsById.removeAll()

        for action in utilityActions {
            let item = makeUtilityActionView(action)
            utilityStack.addArrangedSubview(item)
        }
    }

    private func makeUtilityActionView(_ action: DouyinShareUtilityAction) -> UIView {
        let container = UIView()
        container.translatesAutoresizingMaskIntoConstraints = false
        container.widthAnchor.constraint(equalToConstant: 62).isActive = true

        let circle = UIButton(type: .system)
        circle.tag = 903
        circle.backgroundColor = Theme.surfaceElevated
        circle.tintColor = action.isDestructive ? Theme.danger : Theme.textPrimary
        circle.layer.cornerRadius = 25
        circle.setImage(
            UIImage(systemName: action.systemImage, withConfiguration: UIImage.SymbolConfiguration(pointSize: 19, weight: .medium)),
            for: .normal
        )
        circle.accessibilityLabel = action.title
        circle.accessibilityIdentifier = "douyinShareAction_\(action.id)"
        circle.translatesAutoresizingMaskIntoConstraints = false
        circle.addAction(UIAction { [weak self] _ in
            self?.performUtilityAction(action)
        }, for: .touchUpInside)
        utilityButtonsById[action.id] = circle

        let label = UILabel()
        label.text = action.title
        label.font = .systemFont(ofSize: 11.5, weight: .regular)
        label.textColor = action.isDestructive ? Theme.danger : Theme.textSecondary
        label.textAlignment = .center
        label.numberOfLines = 1
        label.lineBreakMode = .byTruncatingTail
        label.translatesAutoresizingMaskIntoConstraints = false

        container.addSubview(circle)
        container.addSubview(label)

        NSLayoutConstraint.activate([
            circle.topAnchor.constraint(equalTo: container.topAnchor),
            circle.centerXAnchor.constraint(equalTo: container.centerXAnchor),
            circle.widthAnchor.constraint(equalToConstant: 50),
            circle.heightAnchor.constraint(equalToConstant: 50),

            label.topAnchor.constraint(equalTo: circle.bottomAnchor, constant: 6),
            label.leadingAnchor.constraint(equalTo: container.leadingAnchor),
            label.trailingAnchor.constraint(equalTo: container.trailingAnchor),
            label.bottomAnchor.constraint(lessThanOrEqualTo: container.bottomAnchor),
        ])

        return container
    }

    private func applyDynamicColors() {
        view.backgroundColor = Theme.surfacePopover
        dividerView.backgroundColor = Theme.hairline
        signInCard.backgroundColor = Theme.surfaceElevated
        signInCard.layer.borderColor = Theme.hairline.resolvedColor(with: traitCollection).cgColor
        if let searchPill = searchContainer.viewWithTag(901) {
            searchPill.backgroundColor = Theme.surfaceElevated
        }
        if let notePill = noteContainer.viewWithTag(902) {
            notePill.backgroundColor = Theme.surfaceElevated
        }
    }

    // MARK: - Loading & Filtering

    private func beginLoadingFriends() {
        loadTask?.cancel()
        isLoadingFriends = true
        loadErrorMessage = nil
        updateFriendsSectionVisibility()

        let loader = loadFriends
        loadTask = Task { [weak self] in
            do {
                let friends = try await loader()
                guard !Task.isCancelled, let self else { return }
                self.isLoadingFriends = false
                self.allFriends = friends
                self.applySearchFilter()
            } catch {
                guard !Task.isCancelled, let self else { return }
                self.isLoadingFriends = false
                if Self.isLoginRequiredError(error) {
                    self.isSignedIn = false
                    self.allFriends = []
                    self.visibleFriends = []
                    self.loadErrorMessage = nil
                } else {
                    self.loadErrorMessage = "好友列表加载失败：\(PlaybackEngine.message(for: error))"
                }
                self.updateFriendsSectionVisibility()
            }
        }
    }

    private func applySearchFilter() {
        visibleFriends = allFriends.filter { Self.matchesQuery(searchQuery, friend: $0) }
        updateFriendsSectionVisibility()
        friendsCollectionView.reloadData()
    }

    private func updateFriendsSectionVisibility() {
        let showSearch = isSignedIn && !isLoadingFriends && allFriends.count > Self.searchVisibilityThreshold
        searchContainer.isHidden = !showSearch

        let showNote = isSignedIn && !isLoadingFriends && !allFriends.isEmpty
        noteContainer.isHidden = !showNote

        if !isSignedIn {
            loadingSpinner.stopAnimating()
            loadingView.isHidden = true
            signInCard.isHidden = false
            friendsCollectionView.isHidden = true
            emptyStateStack.isHidden = true
            return
        }

        signInCard.isHidden = true

        if isLoadingFriends {
            loadingView.isHidden = false
            loadingSpinner.startAnimating()
            friendsCollectionView.isHidden = true
            emptyStateStack.isHidden = true
            return
        }

        loadingSpinner.stopAnimating()
        loadingView.isHidden = true

        if let loadErrorMessage {
            friendsCollectionView.isHidden = true
            emptyStateStack.isHidden = false
            emptyStateLabel.text = loadErrorMessage
            retryButton.isHidden = false
            return
        }

        if visibleFriends.isEmpty {
            friendsCollectionView.isHidden = true
            emptyStateStack.isHidden = false
            retryButton.isHidden = !allFriends.isEmpty
            emptyStateLabel.text = allFriends.isEmpty ? "抖音分享列表里还没有好友" : "没有找到匹配的好友"
            return
        }

        emptyStateStack.isHidden = true
        friendsCollectionView.isHidden = false
    }

    // MARK: - Actions

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func didTapSignIn() {
        let signIn = onRequestSignIn
        if presentingViewController != nil {
            dismiss(animated: true) {
                signIn()
            }
        } else {
            signIn()
        }
    }

    @objc private func didTapRetryLoad() {
        beginLoadingFriends()
    }

    @objc private func searchTextDidChange() {
        searchQuery = searchField.text ?? ""
        applySearchFilter()
    }

    private func performCopyLink() {
        let payload = Self.shareURL(for: card) ?? Self.systemShareText(for: card)
        copyToPasteboard(payload)
        notificationFeedback.notificationOccurred(.success)
        showFeedback("已复制链接")
    }

    private func performUtilityAction(_ action: DouyinShareUtilityAction) {
        view.endEditing(true)
        if action.dismissBeforeAction && presentingViewController != nil {
            dismiss(animated: true) {
                action.handler()
            }
        } else {
            action.handler()
        }
    }

    private func handleFriendSelection(_ friend: DouyinShareFriendItem) {
        let key = friend.cacheKey
        guard (sendStates[key] ?? .idle) == .idle else { return }
        view.endEditing(true)
        selectionFeedback.selectionChanged()

        let note = (noteField.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        sendStates[key] = .sending
        reloadFriendCell(for: key)

        let sender = sendShare
        sendTasks[key]?.cancel()
        sendTasks[key] = Task { [weak self] in
            do {
                let result = try await sender(friend, note)
                guard !Task.isCancelled, let self else { return }
                self.sendTasks[key] = nil
                if result.unconfirmed {
                    self.sendStates[key] = .unconfirmed
                    let detail = result.message.isEmpty ? "分享结果待确认，请到私信查看" : result.message
                    self.showFeedback("分享给 \(friend.name)：\(detail)")
                } else {
                    self.sendStates[key] = .sent
                    if !note.isEmpty {
                        self.noteField.text = nil
                    }
                    self.notificationFeedback.notificationOccurred(.success)
                    if !result.noteError.isEmpty {
                        self.showFeedback("已分享给 \(friend.name)，但附言未发出")
                    } else {
                        self.showFeedback("已分享给 \(friend.name)")
                    }
                }
                self.reloadFriendCell(for: key)
            } catch {
                guard !Task.isCancelled, let self else { return }
                self.sendTasks[key] = nil
                self.sendStates[key] = .idle
                self.notificationFeedback.notificationOccurred(.error)
                if Self.isLoginRequiredError(error) {
                    self.isSignedIn = false
                    self.allFriends = []
                    self.visibleFriends = []
                    self.updateFriendsSectionVisibility()
                    self.showFeedback("请先登录抖音账号后再分享")
                } else {
                    self.reloadFriendCell(for: key)
                    self.showFeedback("分享失败：\(PlaybackEngine.message(for: error))")
                }
            }
        }
    }

    private func reloadFriendCell(for cacheKey: String) {
        guard let idx = visibleFriends.firstIndex(where: { $0.cacheKey == cacheKey }) else { return }
        friendsCollectionView.reloadItems(at: [IndexPath(item: idx, section: 0)])
    }

    private func showFeedback(_ message: String) {
        lastStatusMessage = message
        ToastPresenter.show(message, in: self)
    }

    private static func isLoginRequiredError(_ error: any Error) -> Bool {
        if case let CoreClientError.server(_, detail) = error {
            return detail.action == .login || detail.code == "need_login"
        }
        return false
    }
}

// MARK: - UICollectionViewDataSource & Delegate

extension DouyinShareSheetController: UICollectionViewDataSource, UICollectionViewDelegate {
    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        visibleFriends.count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        let cell = collectionView.dequeueReusableCell(
            withReuseIdentifier: DouyinShareFriendCell.reuseId,
            for: indexPath
        ) as! DouyinShareFriendCell
        let friend = visibleFriends[indexPath.item]
        cell.configure(friend: friend, state: sendState(for: friend))
        return cell
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        guard visibleFriends.indices.contains(indexPath.item) else { return }
        handleFriendSelection(visibleFriends[indexPath.item])
    }
}

// MARK: - UITextFieldDelegate

extension DouyinShareSheetController: UITextFieldDelegate {
    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        textField.resignFirstResponder()
        return true
    }
}

// MARK: - Friend Avatar Cell

@MainActor
private final class DouyinShareFriendCell: UICollectionViewCell {
    static let reuseId = "DouyinShareFriendCell"

    private let avatarContainer = UIView()
    private let avatarView = AvatarBadgeView()
    private let groupTagLabel = UILabel()
    private let sendingOverlay = UIView()
    private let sendingSpinner = UIActivityIndicatorView(style: .medium)
    private let statusIconView = UIImageView()
    private let nameLabel = UILabel()
    private let statusLabel = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)

        avatarContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(avatarContainer)

        avatarView.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(avatarView)

        sendingOverlay.backgroundColor = UIColor.black.withAlphaComponent(0.42)
        sendingOverlay.layer.cornerRadius = 27
        sendingOverlay.clipsToBounds = true
        sendingOverlay.isHidden = true
        sendingOverlay.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(sendingOverlay)

        sendingSpinner.color = .white
        sendingSpinner.hidesWhenStopped = true
        sendingSpinner.translatesAutoresizingMaskIntoConstraints = false
        sendingOverlay.addSubview(sendingSpinner)

        groupTagLabel.text = "群"
        groupTagLabel.font = .systemFont(ofSize: 9.5, weight: .bold)
        groupTagLabel.textColor = .white
        groupTagLabel.backgroundColor = Theme.accent(for: .douyin)
        groupTagLabel.textAlignment = .center
        groupTagLabel.layer.cornerRadius = 8
        groupTagLabel.clipsToBounds = true
        groupTagLabel.isHidden = true
        groupTagLabel.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(groupTagLabel)

        statusIconView.contentMode = .scaleAspectFit
        statusIconView.backgroundColor = Theme.surfacePopover
        statusIconView.layer.cornerRadius = 10
        statusIconView.clipsToBounds = true
        statusIconView.isHidden = true
        statusIconView.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(statusIconView)

        nameLabel.font = .systemFont(ofSize: 12, weight: .medium)
        nameLabel.textColor = Theme.textPrimary
        nameLabel.textAlignment = .center
        nameLabel.numberOfLines = 1
        nameLabel.lineBreakMode = .byTruncatingTail
        nameLabel.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(nameLabel)

        statusLabel.font = .systemFont(ofSize: 10.5, weight: .medium)
        statusLabel.textAlignment = .center
        statusLabel.isHidden = true
        statusLabel.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(statusLabel)

        NSLayoutConstraint.activate([
            avatarContainer.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 4),
            avatarContainer.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            avatarContainer.widthAnchor.constraint(equalToConstant: 54),
            avatarContainer.heightAnchor.constraint(equalToConstant: 54),

            avatarView.topAnchor.constraint(equalTo: avatarContainer.topAnchor),
            avatarView.leadingAnchor.constraint(equalTo: avatarContainer.leadingAnchor),
            avatarView.trailingAnchor.constraint(equalTo: avatarContainer.trailingAnchor),
            avatarView.bottomAnchor.constraint(equalTo: avatarContainer.bottomAnchor),

            sendingOverlay.topAnchor.constraint(equalTo: avatarContainer.topAnchor),
            sendingOverlay.leadingAnchor.constraint(equalTo: avatarContainer.leadingAnchor),
            sendingOverlay.trailingAnchor.constraint(equalTo: avatarContainer.trailingAnchor),
            sendingOverlay.bottomAnchor.constraint(equalTo: avatarContainer.bottomAnchor),

            sendingSpinner.centerXAnchor.constraint(equalTo: sendingOverlay.centerXAnchor),
            sendingSpinner.centerYAnchor.constraint(equalTo: sendingOverlay.centerYAnchor),

            groupTagLabel.trailingAnchor.constraint(equalTo: avatarContainer.trailingAnchor, constant: 2),
            groupTagLabel.bottomAnchor.constraint(equalTo: avatarContainer.bottomAnchor, constant: 1),
            groupTagLabel.widthAnchor.constraint(equalToConstant: 16),
            groupTagLabel.heightAnchor.constraint(equalToConstant: 16),

            statusIconView.trailingAnchor.constraint(equalTo: avatarContainer.trailingAnchor, constant: 2),
            statusIconView.bottomAnchor.constraint(equalTo: avatarContainer.bottomAnchor, constant: 1),
            statusIconView.widthAnchor.constraint(equalToConstant: 20),
            statusIconView.heightAnchor.constraint(equalToConstant: 20),

            nameLabel.topAnchor.constraint(equalTo: avatarContainer.bottomAnchor, constant: 7),
            nameLabel.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 2),
            nameLabel.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -2),

            statusLabel.topAnchor.constraint(equalTo: nameLabel.bottomAnchor, constant: 2),
            statusLabel.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 2),
            statusLabel.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -2),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.avatarContainer.transform = self.isHighlighted
                    ? CGAffineTransform(scaleX: 0.92, y: 0.92)
                    : .identity
            }
        }
    }

    func configure(friend: DouyinShareFriendItem, state: DouyinShareSheetController.FriendSendState) {
        avatarView.configure(name: friend.name, mood: friend.artworkMood, fontSize: 18, avatarURL: friend.avatarURL)
        nameLabel.text = friend.name
        isAccessibilityElement = true
        accessibilityLabel = friend.isGroup ? "群聊 \(friend.name)" : "好友 \(friend.name)"

        switch state {
        case .idle:
            sendingOverlay.isHidden = true
            sendingSpinner.stopAnimating()
            statusIconView.isHidden = true
            groupTagLabel.isHidden = !friend.isGroup
            statusLabel.isHidden = true
            statusLabel.text = nil
            accessibilityHint = "点按发送分享卡片"

        case .sending:
            sendingOverlay.isHidden = false
            sendingSpinner.startAnimating()
            statusIconView.isHidden = true
            groupTagLabel.isHidden = true
            statusLabel.isHidden = false
            statusLabel.text = "发送中…"
            statusLabel.textColor = Theme.textSecondary
            accessibilityHint = "正在发送"

        case .sent:
            sendingOverlay.isHidden = true
            sendingSpinner.stopAnimating()
            groupTagLabel.isHidden = true
            statusIconView.isHidden = false
            statusIconView.image = UIImage(
                systemName: "checkmark.circle.fill",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 18, weight: .semibold)
            )
            statusIconView.tintColor = Theme.positive
            statusLabel.isHidden = false
            statusLabel.text = "已分享"
            statusLabel.textColor = Theme.positive
            accessibilityHint = "已分享"

        case .unconfirmed:
            sendingOverlay.isHidden = true
            sendingSpinner.stopAnimating()
            groupTagLabel.isHidden = true
            statusIconView.isHidden = false
            statusIconView.image = UIImage(
                systemName: "clock.fill",
                withConfiguration: UIImage.SymbolConfiguration(pointSize: 17, weight: .semibold)
            )
            statusIconView.tintColor = Theme.warning
            statusLabel.isHidden = false
            statusLabel.text = "待确认"
            statusLabel.textColor = Theme.warning
            accessibilityHint = "待确认"
        }
    }
}
