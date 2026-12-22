import UIKit

@MainActor
final class CommentsSheetController: UIViewController {

    private enum CommentScope: Hashable {
        case series
        case episode
    }

    private struct ScopeState {
        var comments: [CommentItem] = []
        var totalCount: Int = 0
        var nextCursor: String = ""
        var hasMore: Bool = false
        var isLoading: Bool = false
        var errorMessage: String?
        var verifyChallenge: CoreVerifyChallenge?
        var loadedOnce: Bool = false
        var replyCursorByParent: [String: String] = [:]
        var replyHasMoreByParent: [String: Bool] = [:]
        var replyVerifyByParent: [String: CoreVerifyChallenge] = [:]
        var loadingRepliesForParent: Set<String> = []
        var collapsedParents: Set<String> = []
    }

    private struct ReplyTarget: Sendable {
        let parent: CommentItem
        let replyToReplyId: String?
        let recipientName: String
    }

    private let card: MediaCard
    private let store: AppStore
    private let episode: EpisodeItem?
    private let supportsEpisodeTab: Bool

    private var activeScope: CommentScope
    private var scopes: [CommentScope: ScopeState] = [
        .series: ScopeState(),
        .episode: ScopeState(),
    ]
    private var sortNewestFirst: Bool = false
    /// The first page's `canPost`; nil until it arrives.
    private var serverCanPost: Bool?
    private var replyTarget: ReplyTarget?
    private var isPosting = false
    private var emotes: [EmotePackageItem] = []
    private var dismissKeyboardTap: UITapGestureRecognizer!
    /// Optional hook for presenting a local verification challenge (used by tests; defaults to `DouyinVerifyViewController`).
    var presentVerification: ((_ mode: ModeID, _ challenge: CoreVerifyChallenge, _ onPassed: @escaping @MainActor () -> Void) -> Void)?

    /// Modes whose comments the core can post; the compose bar shows for them while the first page loads.
    private static let postableSources: Set<ModeID> = [.douyin, .bili, .tiktok]

    private var showsCompose: Bool {
        if store.usesMockData { return Self.postableSources.contains(card.source) }
        return store.coreRepository != nil
            && (serverCanPost ?? (Self.postableSources.contains(card.source) || card.source.capabilities.contains(.commentPost)))
    }

    private var currentState: ScopeState {
        get { scopes[activeScope] ?? ScopeState() }
        set { scopes[activeScope] = newValue }
    }

    // Header chrome (official Douyin sheet style)
    private let headerContainer = UIView()
    private let searchPromptRow = UIView()
    private let searchPromptLabel = UILabel()
    private let searchPromptCloseButton = UIButton(type: .system)
    private let tabBarRow = UIView()
    private let primaryTabButton = UIButton(type: .custom)
    private let secondaryTabButton = UIButton(type: .custom)
    private let titleUnderline = UIView()
    private var underlineCenterXToPrimary: NSLayoutConstraint!
    private var underlineCenterXToSecondary: NSLayoutConstraint!
    private let sortButton = UIButton(type: .custom)
    private let closeButton = UIButton(type: .system)
    private let headerHairline = UIView()

    private let tableView = UITableView(frame: .zero, style: .plain)
    private let pagingSpinner = UIActivityIndicatorView(style: .medium)

    // Bottom sticky compose bar
    private let footerBackdrop = UIView()
    private let footerContainer = UIView()
    private let footerHairline = UIView()
    private let footerNotice = UILabel()
    private let replyBar = UIView()
    private let replyLabel = UILabel()
    private let inputRowStack = UIStackView()
    private let inputField = UITextField()
    private let emoteButton = UIButton(type: .system)
    private let sendButton = UIButton(type: .custom)

    private var accentColor: UIColor { Theme.accent(for: card.source) }

    /// "按时间" keeps the core's order; "按热度" sorts by likes. Pinned comments stay on top.
    private var displayedComments: [CommentItem] {
        let items = currentState.comments
        let pinned = items.filter(\.isPinned)
        let normal = items.filter { !$0.isPinned }
        if sortNewestFirst {
            return pinned + normal
        }
        return pinned + normal.sorted { $0.likeCount > $1.likeCount }
    }

    // MARK: - Init

    init(card: MediaCard, store: AppStore, episode: EpisodeItem? = nil, defaultToEpisode: Bool = false) {
        self.card = card
        self.store = store
        self.episode = episode
        let hasEpisode = card.source == .hongguo && episode != nil && !(episode?.id.isEmpty ?? true)
        self.supportsEpisodeTab = hasEpisode
        self.activeScope = (hasEpisode && defaultToEpisode) ? .episode : .series
        super.init(nibName: nil, bundle: nil)

        if store.coreRepository == nil {
            var series = ScopeState()
            series.comments = store.repository.comments(for: card)
            series.totalCount = card.source == .hongguo ? 1080 : 0
            series.loadedOnce = true
            scopes[.series] = series
            if let ep = episode, hasEpisode {
                var epState = ScopeState()
                epState.comments = MockMediaRepository.shared.episodeComments(for: card, episodeId: ep.id)
                epState.totalCount = 326
                epState.loadedOnce = true
                scopes[.episode] = epState
            }
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = store.settings.appearance.resolvedInterfaceStyle
        view.backgroundColor = Theme.canvas

        setupHeader()
        setupTableView()
        setupFooter()
        setupKeyboardDismissGesture()
        refreshHeaderTabs(animated: false)
        loadEmotes()
        refreshBackground()
        loadPage(for: activeScope, reset: true)

        observeUserInterfaceStyleChange { vc in
            vc.refreshHeaderChromeColors()
            vc.refreshHeaderTabs(animated: false)
            vc.tableView.reloadData()
        }
    }

    // MARK: - Setup

    private func setupHeader() {
        headerContainer.backgroundColor = Theme.canvas
        headerContainer.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(headerContainer)

        let headerStack = UIStackView()
        headerStack.axis = .vertical
        headerStack.spacing = 0
        headerStack.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(headerStack)

        // Optional top "大家都在搜：<word>" bar when video carries a search prompt
        let searchWord = (card.extra["commentSearch"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        searchPromptRow.isHidden = searchWord.isEmpty
        if !searchWord.isEmpty {
            let promptAttr = NSMutableAttributedString(
                string: "大家都在搜：",
                attributes: [
                    .font: UIFont.systemFont(ofSize: 13.5, weight: .regular),
                    .foregroundColor: Theme.textSecondary,
                ]
            )
            promptAttr.append(NSAttributedString(
                string: searchWord,
                attributes: [
                    .font: UIFont.systemFont(ofSize: 13.5, weight: .medium),
                    .foregroundColor: UIColor(hex: 0x2B6CB0),
                ]
            ))
            if let mag = UIImage(systemName: "magnifyingglass", withConfiguration: UIImage.SymbolConfiguration(pointSize: 11, weight: .semibold))?
                .withTintColor(UIColor(hex: 0x2B6CB0), renderingMode: .alwaysOriginal) {
                let attach = NSTextAttachment()
                attach.image = mag
                attach.bounds = CGRect(x: 2, y: -1.5, width: 11.5, height: 11.5)
                promptAttr.append(NSAttributedString(attachment: attach))
            }
            searchPromptLabel.attributedText = promptAttr
            searchPromptLabel.lineBreakMode = .byTruncatingTail
            searchPromptLabel.translatesAutoresizingMaskIntoConstraints = false

            configureCloseCircle(searchPromptCloseButton)
            searchPromptRow.addSubview(searchPromptLabel)
            searchPromptRow.addSubview(searchPromptCloseButton)

            NSLayoutConstraint.activate([
                searchPromptRow.heightAnchor.constraint(equalToConstant: 42),
                searchPromptLabel.leadingAnchor.constraint(equalTo: searchPromptRow.leadingAnchor, constant: 16),
                searchPromptLabel.centerYAnchor.constraint(equalTo: searchPromptRow.centerYAnchor, constant: 2),
                searchPromptLabel.trailingAnchor.constraint(lessThanOrEqualTo: searchPromptCloseButton.leadingAnchor, constant: -12),
                searchPromptCloseButton.trailingAnchor.constraint(equalTo: searchPromptRow.trailingAnchor, constant: -14),
                searchPromptCloseButton.centerYAnchor.constraint(equalTo: searchPromptRow.centerYAnchor, constant: 2),
                searchPromptCloseButton.widthAnchor.constraint(equalToConstant: 28),
                searchPromptCloseButton.heightAnchor.constraint(equalToConstant: 28),
            ])
        }

        // Main compact comment tab row:
        // Single tab: "评论 2072" (Douyin / Bili / etc.)
        // Dual tab (Hongguo with active episode): "剧评 1080   第12集 326" with animated underline
        primaryTabButton.contentHorizontalAlignment = .leading
        primaryTabButton.contentEdgeInsets = UIEdgeInsets(top: 6, left: 0, bottom: 6, right: 4)
        primaryTabButton.translatesAutoresizingMaskIntoConstraints = false
        primaryTabButton.addTarget(self, action: #selector(didTapPrimaryTab), for: .touchUpInside)

        secondaryTabButton.contentHorizontalAlignment = .leading
        secondaryTabButton.contentEdgeInsets = UIEdgeInsets(top: 6, left: 4, bottom: 6, right: 4)
        secondaryTabButton.isHidden = !supportsEpisodeTab
        secondaryTabButton.translatesAutoresizingMaskIntoConstraints = false
        secondaryTabButton.addTarget(self, action: #selector(didTapSecondaryTab), for: .touchUpInside)

        titleUnderline.backgroundColor = Theme.textPrimary
        titleUnderline.layer.cornerRadius = 1.25
        titleUnderline.translatesAutoresizingMaskIntoConstraints = false

        sortButton.titleLabel?.font = .systemFont(ofSize: 12.5, weight: .medium)
        sortButton.contentEdgeInsets = UIEdgeInsets(top: 6, left: 8, bottom: 6, right: 6)
        sortButton.addTarget(self, action: #selector(didToggleSort), for: .touchUpInside)
        sortButton.translatesAutoresizingMaskIntoConstraints = false

        configureCloseCircle(closeButton)
        closeButton.isHidden = !searchPromptRow.isHidden

        tabBarRow.addSubview(primaryTabButton)
        tabBarRow.addSubview(secondaryTabButton)
        tabBarRow.addSubview(titleUnderline)
        tabBarRow.addSubview(sortButton)
        tabBarRow.addSubview(closeButton)

        let sortTrailing = closeButton.isHidden
            ? sortButton.trailingAnchor.constraint(equalTo: tabBarRow.trailingAnchor, constant: -12)
            : sortButton.trailingAnchor.constraint(equalTo: closeButton.leadingAnchor, constant: -8)

        underlineCenterXToPrimary = titleUnderline.centerXAnchor.constraint(equalTo: primaryTabButton.centerXAnchor)
        underlineCenterXToSecondary = titleUnderline.centerXAnchor.constraint(equalTo: secondaryTabButton.centerXAnchor)

        NSLayoutConstraint.activate([
            tabBarRow.heightAnchor.constraint(equalToConstant: 44),

            primaryTabButton.leadingAnchor.constraint(equalTo: tabBarRow.leadingAnchor, constant: 16),
            primaryTabButton.centerYAnchor.constraint(equalTo: tabBarRow.centerYAnchor),

            secondaryTabButton.leadingAnchor.constraint(equalTo: primaryTabButton.trailingAnchor, constant: 18),
            secondaryTabButton.centerYAnchor.constraint(equalTo: tabBarRow.centerYAnchor),
            secondaryTabButton.trailingAnchor.constraint(lessThanOrEqualTo: sortButton.leadingAnchor, constant: -8),

            titleUnderline.widthAnchor.constraint(equalToConstant: 30),
            titleUnderline.bottomAnchor.constraint(equalTo: tabBarRow.bottomAnchor, constant: -1),
            titleUnderline.heightAnchor.constraint(equalToConstant: 2.5),

            closeButton.trailingAnchor.constraint(equalTo: tabBarRow.trailingAnchor, constant: -14),
            closeButton.centerYAnchor.constraint(equalTo: tabBarRow.centerYAnchor),
            closeButton.widthAnchor.constraint(equalToConstant: 28),
            closeButton.heightAnchor.constraint(equalToConstant: 28),

            sortTrailing,
            sortButton.centerYAnchor.constraint(equalTo: tabBarRow.centerYAnchor),
        ])

        underlineCenterXToPrimary.isActive = activeScope == .series
        underlineCenterXToSecondary.isActive = activeScope == .episode

        headerStack.addArrangedSubview(searchPromptRow)
        headerStack.addArrangedSubview(tabBarRow)

        headerHairline.backgroundColor = Theme.hairline
        headerHairline.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(headerHairline)

        let px = 1.0 / max(traitCollection.displayScale, 2.0)
        NSLayoutConstraint.activate([
            headerContainer.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 4),
            headerContainer.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            headerContainer.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            headerStack.topAnchor.constraint(equalTo: headerContainer.topAnchor),
            headerStack.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor),
            headerStack.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor),
            headerStack.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor),

            headerHairline.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor),
            headerHairline.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor),
            headerHairline.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            headerHairline.heightAnchor.constraint(equalToConstant: px),
        ])

        refreshSortButtonTitle()
        refreshHeaderChromeColors()
    }

    private func configureCloseCircle(_ button: UIButton) {
        button.setImage(
            UIImage(systemName: "xmark", withConfiguration: UIImage.SymbolConfiguration(pointSize: 12, weight: .semibold)),
            for: .normal
        )
        button.tintColor = Theme.textSecondary
        button.backgroundColor = Theme.surfaceElevated
        button.layer.cornerRadius = 14
        button.clipsToBounds = true
        button.accessibilityLabel = "关闭评论"
        button.translatesAutoresizingMaskIntoConstraints = false
        button.addTarget(self, action: #selector(didTapClose), for: .touchUpInside)
    }

    private func refreshHeaderChromeColors() {
        closeButton.backgroundColor = Theme.surfaceElevated
        searchPromptCloseButton.backgroundColor = Theme.surfaceElevated
        titleUnderline.backgroundColor = Theme.textPrimary
        headerHairline.backgroundColor = Theme.hairline
        footerHairline.backgroundColor = Theme.hairline
        refreshSortButtonTitle()
    }

    private func refreshSortButtonTitle() {
        let label = sortNewestFirst ? "按时间" : "按热度"
        let ink = Theme.textTertiary.resolvedColor(with: traitCollection)
        let attr = NSMutableAttributedString()
        if let icon = UIImage(systemName: "line.3.horizontal.decrease", withConfiguration: UIImage.SymbolConfiguration(pointSize: 10.5, weight: .semibold))?
            .withTintColor(ink, renderingMode: .alwaysOriginal) {
            let attach = NSTextAttachment()
            attach.image = icon
            attach.bounds = CGRect(x: 0, y: -1, width: 12, height: 10)
            attr.append(NSAttributedString(attachment: attach))
            attr.append(NSAttributedString(string: " "))
        }
        attr.append(NSAttributedString(
            string: label,
            attributes: [
                .font: UIFont.systemFont(ofSize: 12.5, weight: .medium),
                .foregroundColor: ink,
            ]
        ))
        sortButton.setAttributedTitle(attr, for: .normal)
    }

    private func setupTableView() {
        tableView.backgroundColor = Theme.canvas
        tableView.separatorStyle = .none
        tableView.keyboardDismissMode = .interactive
        tableView.rowHeight = UITableView.automaticDimension
        tableView.estimatedRowHeight = 140
        tableView.contentInset = UIEdgeInsets(top: 4, left: 0, bottom: 12, right: 0)
        tableView.translatesAutoresizingMaskIntoConstraints = false
        tableView.dataSource = self
        tableView.delegate = self
        tableView.register(DouyinCommentCell.self, forCellReuseIdentifier: DouyinCommentCell.reuseId)
        pagingSpinner.frame = CGRect(x: 0, y: 0, width: 0, height: 48)
        pagingSpinner.hidesWhenStopped = true
        tableView.tableFooterView = pagingSpinner
        view.addSubview(tableView)
    }

    /// Bottom compose bar riding `keyboardLayoutGuide`.
    private func setupFooter() {
        footerBackdrop.backgroundColor = Theme.canvas
        footerBackdrop.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(footerBackdrop)

        footerContainer.backgroundColor = Theme.canvas
        footerContainer.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(footerContainer)

        footerHairline.backgroundColor = Theme.hairline
        footerHairline.translatesAutoresizingMaskIntoConstraints = false
        footerContainer.addSubview(footerHairline)

        footerNotice.text = card.source == .hongguo ? "红果评论区暂仅支持浏览" : "评论区当前为只读浏览"
        footerNotice.font = .systemFont(ofSize: 12, weight: .regular)
        footerNotice.textColor = Theme.textTertiary
        footerNotice.textAlignment = .center

        replyLabel.font = Theme.Font.meta()
        replyLabel.textColor = Theme.textSecondary
        replyLabel.lineBreakMode = .byTruncatingTail
        replyLabel.translatesAutoresizingMaskIntoConstraints = false
        let clearReply = UIButton(type: .system)
        clearReply.setImage(UIImage(systemName: "xmark.circle.fill"), for: .normal)
        clearReply.tintColor = Theme.textTertiary
        clearReply.accessibilityLabel = "取消回复"
        clearReply.translatesAutoresizingMaskIntoConstraints = false
        clearReply.addAction(UIAction { [weak self] _ in self?.setReplyTarget(nil) }, for: .touchUpInside)
        replyBar.addSubview(replyLabel)
        replyBar.addSubview(clearReply)

        inputField.placeholder = "有什么想法，展开说说"
        inputField.font = .systemFont(ofSize: 14.5, weight: .regular)
        inputField.textColor = Theme.textPrimary
        inputField.backgroundColor = Theme.surfaceElevated
        inputField.applyContinuousCorners(19)
        inputField.leftView = UIView(frame: CGRect(x: 0, y: 0, width: 15, height: 1))
        inputField.leftViewMode = .always
        inputField.clearButtonMode = .whileEditing
        inputField.returnKeyType = .send
        inputField.enablesReturnKeyAutomatically = true
        inputField.delegate = self
        inputField.translatesAutoresizingMaskIntoConstraints = false
        inputField.addAction(UIAction { [weak self] _ in self?.refreshSendButton() }, for: .editingChanged)

        sendButton.layer.cornerRadius = 17
        sendButton.layer.cornerCurve = .continuous
        sendButton.clipsToBounds = true
        sendButton.titleLabel?.font = .systemFont(ofSize: 13.5, weight: .semibold)
        sendButton.contentEdgeInsets = UIEdgeInsets(top: 0, left: 16, bottom: 0, right: 16)
        sendButton.setContentHuggingPriority(.required, for: .horizontal)
        sendButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        sendButton.translatesAutoresizingMaskIntoConstraints = false
        sendButton.addAction(UIAction { [weak self] _ in self?.postComment() }, for: .touchUpInside)

        var emoteConfig = UIButton.Configuration.plain()
        emoteConfig.image = UIImage(systemName: "face.smiling", withConfiguration: UIImage.SymbolConfiguration(pointSize: 20, weight: .regular))
        emoteConfig.baseForegroundColor = Theme.textSecondary
        emoteConfig.contentInsets = NSDirectionalEdgeInsets(top: 4, leading: 4, bottom: 4, trailing: 4)
        emoteButton.configuration = emoteConfig
        emoteButton.accessibilityLabel = "表情"
        emoteButton.isHidden = true
        emoteButton.addAction(UIAction { [weak self] _ in self?.toggleEmotes() }, for: .touchUpInside)

        // Stack ensures hiding sendButton lets the input capsule span 100% width with zero trailing gap.
        inputRowStack.axis = .horizontal
        inputRowStack.alignment = .center
        inputRowStack.spacing = 8
        inputRowStack.addArrangedSubview(inputField)
        inputRowStack.addArrangedSubview(emoteButton)
        inputRowStack.addArrangedSubview(sendButton)

        let stack = UIStackView(arrangedSubviews: [replyBar, inputRowStack, footerNotice])
        stack.axis = .vertical
        stack.spacing = 8
        stack.translatesAutoresizingMaskIntoConstraints = false
        footerContainer.addSubview(stack)

        let px = 1.0 / max(traitCollection.displayScale, 2.0)
        NSLayoutConstraint.activate([
            tableView.topAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            tableView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            tableView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            tableView.bottomAnchor.constraint(equalTo: footerContainer.topAnchor),

            footerBackdrop.topAnchor.constraint(equalTo: footerContainer.topAnchor),
            footerBackdrop.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            footerBackdrop.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            footerBackdrop.bottomAnchor.constraint(equalTo: view.bottomAnchor),

            footerContainer.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            footerContainer.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            footerContainer.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),

            footerHairline.topAnchor.constraint(equalTo: footerContainer.topAnchor),
            footerHairline.leadingAnchor.constraint(equalTo: footerContainer.leadingAnchor),
            footerHairline.trailingAnchor.constraint(equalTo: footerContainer.trailingAnchor),
            footerHairline.heightAnchor.constraint(equalToConstant: px),

            stack.topAnchor.constraint(equalTo: footerContainer.topAnchor, constant: 9),
            stack.leadingAnchor.constraint(equalTo: footerContainer.leadingAnchor, constant: 14),
            stack.trailingAnchor.constraint(equalTo: footerContainer.trailingAnchor, constant: -14),
            stack.bottomAnchor.constraint(equalTo: footerContainer.bottomAnchor, constant: -9),

            replyLabel.leadingAnchor.constraint(equalTo: replyBar.leadingAnchor, constant: 4),
            replyLabel.centerYAnchor.constraint(equalTo: replyBar.centerYAnchor),
            clearReply.leadingAnchor.constraint(greaterThanOrEqualTo: replyLabel.trailingAnchor, constant: 8),
            clearReply.trailingAnchor.constraint(equalTo: replyBar.trailingAnchor),
            clearReply.topAnchor.constraint(equalTo: replyBar.topAnchor),
            clearReply.bottomAnchor.constraint(equalTo: replyBar.bottomAnchor),
            clearReply.widthAnchor.constraint(equalToConstant: 28),
            clearReply.heightAnchor.constraint(equalToConstant: 24),

            inputField.heightAnchor.constraint(equalToConstant: 38),
            sendButton.heightAnchor.constraint(equalToConstant: 34),
        ])
        refreshCompose()
    }

    // MARK: - Compose

    private func refreshCompose() {
        let compose = showsCompose
        inputRowStack.isHidden = !compose
        footerNotice.isHidden = compose
        replyBar.isHidden = !compose || replyTarget == nil
        if let replyTarget {
            replyLabel.text = "回复 @\(replyTarget.recipientName)"
            inputField.placeholder = "回复 @\(replyTarget.recipientName)…"
        } else {
            inputField.placeholder = "有什么想法，展开说说"
        }
        if !compose, inputField.isFirstResponder { inputField.resignFirstResponder() }
        refreshSendButton()
        refreshEmoteButton()
    }

    private func setupKeyboardDismissGesture() {
        let tap = UITapGestureRecognizer(target: self, action: #selector(handleDismissKeyboardTap))
        tap.cancelsTouchesInView = true
        tap.delegate = self
        view.addGestureRecognizer(tap)
        dismissKeyboardTap = tap
    }

    @objc private func handleDismissKeyboardTap() {
        dismissComposerKeyboard()
    }

    private func dismissComposerKeyboard() {
        inputField.inputView = nil
        inputField.resignFirstResponder()
        refreshEmoteButton()
    }

    private func loadEmotes() {
        let target = card
        Task { [weak self] in
            guard let self else { return }
            let packages = await EmotePanelCache.packages(for: target, store: self.store)
            guard self.card == target else { return }
            self.emotes = packages
            self.refreshEmoteButton()
        }
    }

    private func toggleEmotes() {
        guard !emotes.isEmpty else { return }
        inputField.toggleEmoteKeyboard(EmoteKeyboardView(
            packages: emotes,
            onInsert: { [weak self] text in self?.inputField.insertEmote(text) },
            onDelete: { [weak self] in self?.inputField.deleteEmoteBackward() }
        ))
        refreshEmoteButton()
    }

    private func refreshEmoteButton() {
        emoteButton.isHidden = !showsCompose || emotes.isEmpty
        emoteButton.configuration?.image = UIImage(
            systemName: inputField.inputView == nil ? "face.smiling" : "keyboard",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 20, weight: .regular)
        )
    }

    private func refreshSendButton() {
        let hasText = !draftText.isEmpty
        sendButton.isHidden = !hasText && !isPosting
        sendButton.backgroundColor = card.source == .douyin ? UIColor(hex: 0xFE2C55) : accentColor
        sendButton.setTitleColor(.white, for: .normal)
        sendButton.setTitle(isPosting ? "发送中" : "发送", for: .normal)
        sendButton.isEnabled = !isPosting && hasText
        inputField.isEnabled = !isPosting
    }

    private var draftText: String {
        (inputField.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private func setReplyTarget(_ target: ReplyTarget?) {
        replyTarget = target
        refreshCompose()
        if target != nil { inputField.becomeFirstResponder() }
    }

    private func postComment() {
        let text = draftText
        guard !text.isEmpty, !isPosting else { return }
        let target = replyTarget
        let scope = activeScope
        if store.usesMockData {
            var posted = CommentItem(
                id: "local-\(UUID().uuidString)",
                author: "我",
                location: "",
                text: text,
                timeText: "刚刚",
                likeCount: 0,
                liked: false,
                isPinned: false,
                replies: [],
                avatarMood: .slateCobalt
            )
            if let target, target.replyToReplyId != nil {
                posted.replyTo = target.recipientName
            }
            inputField.text = ""
            replyTarget = nil
            insertPosted(posted, under: target, in: scope)
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            ToastPresenter.show("评论已发布", in: self)
            refreshCompose()
            return
        }
        guard let repository = store.coreRepository else { return }
        isPosting = true
        refreshSendButton()
        let card = card
        let epId = episodeId(for: scope)
        Task { [weak self] in
            do {
                let posted = try await repository.postComment(
                    on: card,
                    episodeId: epId,
                    text: text,
                    replyId: target?.parent.id,
                    replyToReplyId: target?.replyToReplyId
                )
                guard let self else { return }
                self.inputField.text = ""
                self.replyTarget = nil
                self.insertPosted(posted, under: target, in: scope)
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                ToastPresenter.show("评论已发布", in: self)
            } catch {
                guard let self else { return }
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: card.source), in: self)
            }
            guard let self else { return }
            self.isPosting = false
            self.refreshCompose()
        }
    }

    private func insertPosted(_ posted: CommentItem, under target: ReplyTarget?, in scope: CommentScope) {
        var state = scopes[scope] ?? ScopeState()
        if let target, let index = state.comments.firstIndex(where: { $0.id == target.parent.id }) {
            let replyToName = !posted.replyTo.isEmpty
                ? posted.replyTo
                : (target.replyToReplyId != nil ? target.recipientName : "")
            let reply = CommentReplyItem(
                id: posted.id.isEmpty ? "\(target.parent.id)-mine-\(state.comments[index].replies.count)" : posted.id,
                author: posted.author,
                text: posted.text,
                timeText: posted.timeText.isEmpty ? "刚刚" : posted.timeText,
                avatarURL: posted.avatarURL,
                avatarMood: posted.avatarMood,
                replyTo: replyToName,
                location: posted.location,
                likeCount: posted.likeCount
            )
            state.comments[index].replies.append(reply)
            state.comments[index].replyCount += 1
            state.collapsedParents.remove(target.parent.id)
        } else {
            state.comments.insert(posted, at: 0)
            state.totalCount = max(state.totalCount + 1, state.comments.count)
            sortNewestFirst = true
            refreshSortButtonTitle()
        }
        scopes[scope] = state
        refreshHeaderTabs(animated: false)
        if scope == activeScope {
            refreshBackground()
            tableView.reloadData()
            if target == nil, !state.comments.isEmpty {
                tableView.scrollToRow(at: IndexPath(row: 0, section: 0), at: .top, animated: true)
            }
        }
    }

    // MARK: - Loading & Sub-Replies

    private func episodeId(for scope: CommentScope) -> String? {
        scope == .episode ? episode?.id : nil
    }

    private func loadPage(for scope: CommentScope, reset: Bool) {
        guard let repository = store.coreRepository else { return }
        var state = scopes[scope] ?? ScopeState()
        guard !state.isLoading else { return }
        if !reset, !state.hasMore { return }
        state.isLoading = true
        state.errorMessage = nil
        state.verifyChallenge = nil
        let cursor = reset ? "" : state.nextCursor
        scopes[scope] = state

        if scope == activeScope {
            if reset || state.comments.isEmpty {
                refreshBackground()
            } else {
                pagingSpinner.startAnimating()
            }
        }

        let card = card
        let epId = episodeId(for: scope)
        Task { [weak self] in
            do {
                let page = try await repository.comments(for: card, episodeId: epId, cursor: cursor)
                guard let self, !Task.isCancelled else { return }
                var next = self.scopes[scope] ?? ScopeState()
                let known = Set(next.comments.map(\.id))
                next.comments = reset ? page.items : next.comments + page.items.filter { !known.contains($0.id) }
                next.nextCursor = page.nextCursor
                next.hasMore = page.hasMore && !page.nextCursor.isEmpty
                next.loadedOnce = true
                if page.totalCount > 0 {
                    next.totalCount = page.totalCount
                } else if reset, next.totalCount == 0 {
                    next.totalCount = next.comments.count
                }
                next.isLoading = false
                self.scopes[scope] = next
                if reset {
                    self.serverCanPost = page.canPost
                    self.refreshCompose()
                }
            } catch {
                guard let self, !(error is CancellationError) else { return }
                var next = self.scopes[scope] ?? ScopeState()
                next.isLoading = false
                next.errorMessage = PlaybackEngine.message(for: error)
                if case CoreClientError.server(_, let detail) = error,
                   let challenge = detail.verify, !challenge.pageUrl.isEmpty {
                    next.verifyChallenge = challenge
                }
                self.scopes[scope] = next
            }
            guard let self else { return }
            self.refreshHeaderTabs(animated: false)
            if scope == self.activeScope {
                self.pagingSpinner.stopAnimating()
                self.refreshBackground()
                self.tableView.reloadData()
            }
        }
    }

    private func startVerification(_ challenge: CoreVerifyChallenge, onPassed: @escaping @MainActor () -> Void) {
        if let presentVerification {
            presentVerification(card.source, challenge, onPassed)
            return
        }
        let verifyVC = DouyinVerifyViewController(
            mode: card.source,
            challenge: challenge,
            store: store,
            onPassed: onPassed
        )
        let nav = UINavigationController(rootViewController: verifyVC)
        nav.modalPresentationStyle = .fullScreen
        present(nav, animated: true)
    }

    private func expandReplies(for commentId: String, allowExpiredRetry: Bool = true) {
        let scope = activeScope
        var state = scopes[scope] ?? ScopeState()
        if state.collapsedParents.contains(commentId) {
            state.collapsedParents.remove(commentId)
            scopes[scope] = state
            if let existing = state.comments.first(where: { $0.id == commentId }), !existing.replies.isEmpty {
                reloadCommentRow(commentId)
                return
            }
        }
        guard !state.loadingRepliesForParent.contains(commentId) else { return }
        state.loadingRepliesForParent.insert(commentId)
        state.replyVerifyByParent.removeValue(forKey: commentId)
        scopes[scope] = state
        reloadCommentRow(commentId)

        let cursor = state.replyCursorByParent[commentId] ?? ""
        let card = card
        let epId = episodeId(for: scope)
        Task { [weak self] in
            guard let self else { return }
            do {
                let media = try await self.store.media()
                let page = try await media.commentReplies(for: card, episodeId: epId, parentId: commentId, cursor: cursor)
                guard !Task.isCancelled else { return }
                var next = self.scopes[scope] ?? ScopeState()
                if let idx = next.comments.firstIndex(where: { $0.id == commentId }) {
                    var existing = Set(next.comments[idx].replies.map(\.id))
                    let mapped = page.items.enumerated().compactMap { offset, item -> CommentReplyItem? in
                        let base = item.asReply
                        let reply: CommentReplyItem
                        if base.id.isEmpty {
                            reply = CommentReplyItem(
                                id: "\(commentId)-r-\(next.comments[idx].replies.count + offset)",
                                author: base.author,
                                text: base.text,
                                timeText: base.timeText,
                                avatarURL: base.avatarURL,
                                avatarMood: base.avatarMood,
                                replyTo: base.replyTo,
                                location: base.location,
                                likeCount: base.likeCount,
                                liked: base.liked,
                                imageURLs: base.imageURLs,
                                segments: base.segments
                            )
                        } else {
                            reply = base
                        }
                        guard existing.insert(reply.id).inserted else { return nil }
                        return reply
                    }
                    next.comments[idx].replies.append(contentsOf: mapped)
                    next.comments[idx].replyCount = max(next.comments[idx].replyCount, next.comments[idx].replies.count)
                }
                next.replyCursorByParent[commentId] = page.nextCursor
                next.replyHasMoreByParent[commentId] = page.hasMore && !page.nextCursor.isEmpty
                next.replyVerifyByParent.removeValue(forKey: commentId)
                next.loadingRepliesForParent.remove(commentId)
                self.scopes[scope] = next
            } catch {
                guard !(error is CancellationError) else {
                    var next = self.scopes[scope] ?? ScopeState()
                    next.loadingRepliesForParent.remove(commentId)
                    self.scopes[scope] = next
                    if scope == self.activeScope { self.reloadCommentRow(commentId) }
                    return
                }
                if case CoreClientError.server(_, let detail) = error,
                   detail.code == "cursor_expired", !cursor.isEmpty, allowExpiredRetry {
                    var next = self.scopes[scope] ?? ScopeState()
                    next.replyCursorByParent.removeValue(forKey: commentId)
                    next.loadingRepliesForParent.remove(commentId)
                    self.scopes[scope] = next
                    if scope == self.activeScope {
                        self.expandReplies(for: commentId, allowExpiredRetry: false)
                    }
                    return
                }
                var next = self.scopes[scope] ?? ScopeState()
                next.loadingRepliesForParent.remove(commentId)
                if case CoreClientError.server(_, let detail) = error,
                   let challenge = detail.verify, !challenge.pageUrl.isEmpty {
                    next.replyVerifyByParent[commentId] = challenge
                    self.scopes[scope] = next
                } else {
                    self.scopes[scope] = next
                    ToastPresenter.show(PlaybackEngine.message(for: error), in: self)
                }
            }
            if scope == self.activeScope {
                self.reloadCommentRow(commentId)
            }
        }
    }

    private func collapseReplies(for commentId: String) {
        let rowIndex = displayedComments.firstIndex(where: { $0.id == commentId })
        let wasScrolledPastParent: Bool
        if let rowIndex {
            let rectBefore = tableView.rectForRow(at: IndexPath(row: rowIndex, section: 0))
            let visibleTop = tableView.contentOffset.y + tableView.adjustedContentInset.top
            wasScrolledPastParent = rectBefore.minY < visibleTop + 4
        } else {
            wasScrolledPastParent = false
        }

        var state = currentState
        state.collapsedParents.insert(commentId)
        currentState = state

        if let rowIndex {
            let indexPath = IndexPath(row: rowIndex, section: 0)
            UIView.performWithoutAnimation {
                tableView.reloadRows(at: [indexPath], with: .none)
                tableView.layoutIfNeeded()
                if wasScrolledPastParent {
                    tableView.scrollToRow(at: indexPath, at: .top, animated: false)
                }
            }
        } else {
            tableView.reloadData()
        }
    }

    private func toggleLike(commentId: String) {
        var state = currentState
        guard let idx = state.comments.firstIndex(where: { $0.id == commentId }) else { return }
        state.comments[idx].liked.toggle()
        state.comments[idx].likeCount = max(0, state.comments[idx].likeCount + (state.comments[idx].liked ? 1 : -1))
        currentState = state
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        reloadCommentRow(commentId)
    }

    private func toggleReplyLike(commentId: String, replyId: String) {
        var state = currentState
        guard let cIdx = state.comments.firstIndex(where: { $0.id == commentId }),
              let rIdx = state.comments[cIdx].replies.firstIndex(where: { $0.id == replyId }) else { return }
        state.comments[cIdx].replies[rIdx].liked.toggle()
        let delta = state.comments[cIdx].replies[rIdx].liked ? 1 : -1
        state.comments[cIdx].replies[rIdx].likeCount = max(0, state.comments[cIdx].replies[rIdx].likeCount + delta)
        currentState = state
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        reloadCommentRow(commentId)
    }

    private func reloadCommentRow(_ commentId: String) {
        let rows = displayedComments
        if let row = rows.firstIndex(where: { $0.id == commentId }),
           tableView.numberOfRows(inSection: 0) == rows.count {
            UIView.performWithoutAnimation {
                tableView.reloadRows(at: [IndexPath(row: row, section: 0)], with: .none)
            }
        } else {
            tableView.reloadData()
        }
    }

    private func refreshBackground() {
        let state = currentState
        guard state.comments.isEmpty else {
            tableView.backgroundView = nil
            if let errorMessage = state.errorMessage, !state.isLoading {
                ToastPresenter.show("加载更多评论失败：\(errorMessage)", in: self)
                var cleared = state
                cleared.errorMessage = nil
                currentState = cleared
            }
            return
        }
        let container = UIView()
        let stack = UIStackView()
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false
        container.addSubview(stack)
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: container.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: container.centerYAnchor, constant: -30),
            stack.leadingAnchor.constraint(greaterThanOrEqualTo: container.leadingAnchor, constant: 32),
            stack.trailingAnchor.constraint(lessThanOrEqualTo: container.trailingAnchor, constant: -32),
        ])
        if state.isLoading {
            let spinner = UIActivityIndicatorView(style: .medium)
            spinner.startAnimating()
            stack.addArrangedSubview(spinner)
        } else {
            let label = UILabel()
            if let errorMessage = state.errorMessage {
                label.text = "评论加载失败：\(errorMessage)"
            } else {
                label.text = activeScope == .episode ? "本集还没有评论" : "还没有评论"
            }
            label.font = Theme.Font.body()
            label.textColor = Theme.textTertiary
            label.textAlignment = .center
            label.numberOfLines = 0
            stack.addArrangedSubview(label)
            if let challenge = state.verifyChallenge {
                var cfg = UIButton.Configuration.filled()
                cfg.baseBackgroundColor = accentColor
                cfg.baseForegroundColor = Theme.accentOnFillInk(for: card.source)
                cfg.cornerStyle = .capsule
                cfg.title = "去验证"
                let verifyBtn = UIButton(configuration: cfg)
                let scope = activeScope
                verifyBtn.addAction(UIAction { [weak self] _ in
                    self?.startVerification(challenge) { [weak self] in
                        self?.loadPage(for: scope, reset: true)
                    }
                }, for: .touchUpInside)
                stack.addArrangedSubview(verifyBtn)
            } else if state.errorMessage != nil {
                var cfg = UIButton.Configuration.filled()
                cfg.baseBackgroundColor = accentColor
                cfg.baseForegroundColor = Theme.accentOnFillInk(for: card.source)
                cfg.cornerStyle = .capsule
                cfg.title = "重试"
                let retry = UIButton(configuration: cfg)
                let scope = activeScope
                retry.addAction(UIAction { [weak self] _ in self?.loadPage(for: scope, reset: true) }, for: .touchUpInside)
                stack.addArrangedSubview(retry)
            }
        }
        tableView.backgroundView = container
    }

    private func tabTitle(_ base: String, countText: String, selected: Bool) -> NSAttributedString {
        let ink = (selected ? Theme.textPrimary : Theme.textSecondary).resolvedColor(with: traitCollection)
        let attr = NSMutableAttributedString(
            string: base,
            attributes: [
                .font: UIFont.systemFont(ofSize: 15.5, weight: selected ? .semibold : .medium),
                .foregroundColor: ink,
            ]
        )
        if !countText.isEmpty {
            attr.append(NSAttributedString(
                string: " \(countText)",
                attributes: [
                    .font: Theme.Font.tabularMeta(size: 14, weight: selected ? .medium : .regular),
                    .foregroundColor: ink,
                ]
            ))
        }
        return attr
    }

    private func countText(for scope: CommentScope) -> String {
        let state = scopes[scope] ?? ScopeState()
        if state.totalCount > 0 {
            return MediaFormat.compactCount(state.totalCount)
        }
        if scope == .series, !card.commentCountText.isEmpty {
            return card.commentCountText
        }
        if !state.comments.isEmpty {
            return "\(state.comments.count)"
        }
        return ""
    }

    private func refreshHeaderTabs(animated: Bool) {
        let primaryLabel = supportsEpisodeTab ? "剧评" : "评论"
        primaryTabButton.setAttributedTitle(
            tabTitle(primaryLabel, countText: countText(for: .series), selected: activeScope == .series),
            for: .normal
        )

        if supportsEpisodeTab, let episode {
            let epLabel = "第\(episode.index + 1)集"
            secondaryTabButton.setAttributedTitle(
                tabTitle(epLabel, countText: countText(for: .episode), selected: activeScope == .episode),
                for: .normal
            )
        }

        underlineCenterXToPrimary.isActive = activeScope == .series
        underlineCenterXToSecondary.isActive = activeScope == .episode
        if animated {
            UIView.animate(withDuration: 0.22, delay: 0, options: [.curveEaseOut]) {
                self.tabBarRow.layoutIfNeeded()
            }
        }
    }

    private func selectScope(_ scope: CommentScope) {
        guard scope != activeScope else { return }
        activeScope = scope
        replyTarget = nil
        refreshCompose()
        refreshHeaderTabs(animated: true)
        pagingSpinner.stopAnimating()
        refreshBackground()
        tableView.reloadData()
        if !currentState.loadedOnce {
            loadPage(for: scope, reset: true)
        }
        if !displayedComments.isEmpty {
            tableView.setContentOffset(.zero, animated: false)
        }
    }

    // MARK: - Actions

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func didTapPrimaryTab() {
        selectScope(.series)
    }

    @objc private func didTapSecondaryTab() {
        guard supportsEpisodeTab else { return }
        selectScope(.episode)
    }

    @objc private func didToggleSort() {
        sortNewestFirst.toggle()
        refreshSortButtonTitle()
        tableView.reloadData()
    }
}

// MARK: - UITableViewDataSource & Delegate

extension CommentsSheetController: UITableViewDataSource, UITableViewDelegate {

    func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int {
        displayedComments.count
    }

    func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(
            withIdentifier: DouyinCommentCell.reuseId,
            for: indexPath
        ) as! DouyinCommentCell
        let state = currentState
        let item = displayedComments[indexPath.row]
        let isCollapsed = state.collapsedParents.contains(item.id)
        let isLoadingReplies = state.loadingRepliesForParent.contains(item.id)
        let serverMore = state.replyHasMoreByParent[item.id] ?? (item.replyCount > item.replies.count)
        let canExpandMore = isCollapsed || serverMore
        let canCollapse = !isCollapsed && !item.replies.isEmpty
        let verifyChallenge = state.replyVerifyByParent[item.id]
        cell.configure(
            item: item,
            source: card.source,
            accent: accentColor,
            canReply: showsCompose,
            isCollapsed: isCollapsed,
            isLoadingReplies: isLoadingReplies,
            canExpandMore: canExpandMore,
            canCollapse: canCollapse,
            verifyChallenge: verifyChallenge,
            onReply: { [weak self] in
                guard let self, self.showsCompose else { return }
                self.setReplyTarget(ReplyTarget(parent: item, replyToReplyId: nil, recipientName: item.author))
            },
            onReplyToReply: { [weak self] reply in
                guard let self, self.showsCompose else { return }
                self.setReplyTarget(ReplyTarget(parent: item, replyToReplyId: reply.id, recipientName: reply.author))
            },
            onToggleLike: { [weak self] in self?.toggleLike(commentId: item.id) },
            onToggleReplyLike: { [weak self] replyId in self?.toggleReplyLike(commentId: item.id, replyId: replyId) },
            onExpandMore: { [weak self] in self?.expandReplies(for: item.id) },
            onCollapse: { [weak self] in self?.collapseReplies(for: item.id) },
            onVerify: verifyChallenge.map { challenge in
                { [weak self] in
                    self?.startVerification(challenge) { [weak self] in
                        self?.expandReplies(for: item.id)
                    }
                }
            }
        )
        cell.onOpenImage = { [weak self] index in
            self?.present(ImageGalleryViewController(urls: item.imageURLs, startIndex: index), animated: true)
        }
        cell.onOpenReplyImages = { [weak self] urls, index in
            self?.present(ImageGalleryViewController(urls: urls, startIndex: index), animated: true)
        }
        cell.onOpenLink = { url in
            UIApplication.shared.open(url)
        }
        return cell
    }

    func tableView(_ tableView: UITableView, willDisplay cell: UITableViewCell, forRowAt indexPath: IndexPath) {
        if indexPath.row >= currentState.comments.count - 4 {
            loadPage(for: activeScope, reset: false)
        }
    }

    func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        if inputField.isFirstResponder {
            dismissComposerKeyboard()
        }
    }
}

extension CommentsSheetController: UITextFieldDelegate, UIGestureRecognizerDelegate {
    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        postComment()
        return false
    }

    func textFieldDidEndEditing(_ textField: UITextField) {
        textField.inputView = nil
        refreshEmoteButton()
    }

    func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
        if gestureRecognizer === dismissKeyboardTap {
            return inputField.isFirstResponder
        }
        return true
    }

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
        if gestureRecognizer === dismissKeyboardTap {
            guard inputField.isFirstResponder else { return false }
            let pt = touch.location(in: footerContainer)
            return !footerContainer.bounds.contains(pt)
        }
        return true
    }
}

// MARK: - Official Douyin Threaded Comment Cell

@MainActor
private final class DouyinCommentCell: UITableViewCell {
    static let reuseId = "DouyinCommentCell"

    private let avatarView = AvatarBadgeView()
    private let authorRow = UIStackView()
    private let authorLabel = UILabel()
    private let tagBadge = PillBadgeView()
    private let bodyLabel = CommentBodyLabel()
    private let imageStrip = UIStackView()
    private var imageViews: [UIImageView] = []
    private var imageLoaders: [RemoteImageLoader] = []
    private var replyImageLoaders: [RemoteImageLoader] = []
    var onOpenImage: ((Int) -> Void)?
    var onOpenReplyImages: (([URL], Int) -> Void)?
    var onOpenLink: ((URL) -> Void)?

    private let metaActionRow = UIView()
    private let metaLabel = UILabel()
    private let replyActionButton = UIButton(type: .custom)
    private let likeButton = UIButton(type: .custom)

    private let repliesContainerStack = UIStackView()
    private let repliesControlsRow = UIStackView()
    private let expandLine = UIView()
    private let expandButton = UIButton(type: .custom)
    private let verifyButton = UIButton(type: .custom)
    private let collapseButton = UIButton(type: .custom)

    private var configuredItemId = ""
    private var onReply: (() -> Void)?
    private var onReplyToReply: ((CommentReplyItem) -> Void)?
    private var onToggleLike: (() -> Void)?
    private var onToggleReplyLike: ((String) -> Void)?
    private var onExpandMore: (() -> Void)?
    private var onCollapse: (() -> Void)?
    private var onVerify: (() -> Void)?

    override init(style: UITableViewCell.CellStyle, reuseIdentifier: String?) {
        super.init(style: style, reuseIdentifier: reuseIdentifier)
        selectionStyle = .none
        backgroundColor = Theme.canvas
        contentView.backgroundColor = Theme.canvas
        setup()
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func prepareForReuse() {
        super.prepareForReuse()
        configuredItemId = ""
        avatarView.prepareForReuse()
        imageLoaders.forEach { $0.cancel() }
        replyImageLoaders.forEach { $0.cancel() }
        replyImageLoaders.removeAll()
        onReply = nil
        onReplyToReply = nil
        onToggleLike = nil
        onToggleReplyLike = nil
        onExpandMore = nil
        onCollapse = nil
        onVerify = nil
        onOpenImage = nil
        onOpenReplyImages = nil
        onOpenLink = nil
    }

    private func setup() {
        avatarView.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(avatarView)

        let mainStack = UIStackView()
        mainStack.axis = .vertical
        mainStack.spacing = 6
        mainStack.alignment = .fill
        mainStack.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(mainStack)

        authorRow.axis = .horizontal
        authorRow.alignment = .center
        authorRow.spacing = 6

        authorLabel.font = .systemFont(ofSize: 13, weight: .medium)
        authorLabel.textColor = Theme.textSecondary
        tagBadge.isHidden = true

        authorRow.addArrangedSubview(authorLabel)
        authorRow.addArrangedSubview(tagBadge)
        authorRow.addArrangedSubview(UIView())

        bodyLabel.font = .systemFont(ofSize: 15, weight: .regular)
        bodyLabel.textColor = Theme.textPrimary
        bodyLabel.numberOfLines = 0

        imageStrip.axis = .horizontal
        imageStrip.spacing = 6
        imageStrip.alignment = .leading
        for _ in 0..<3 {
            let imageView = UIImageView()
            imageView.contentMode = .scaleAspectFill
            imageView.clipsToBounds = true
            imageView.backgroundColor = Theme.surfaceElevated
            imageView.applyContinuousCorners(8)
            imageView.translatesAutoresizingMaskIntoConstraints = false
            NSLayoutConstraint.activate([
                imageView.widthAnchor.constraint(equalToConstant: 84),
                imageView.heightAnchor.constraint(equalToConstant: 84),
            ])
            imageView.isUserInteractionEnabled = true
            imageView.tag = imageViews.count
            imageView.addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(handleImageTap(_:))))
            imageViews.append(imageView)
            imageLoaders.append(RemoteImageLoader())
            imageStrip.addArrangedSubview(imageView)
        }
        imageStrip.addArrangedSubview(UIView())

        // Unified bottom meta + reply + heart row (matching official Douyin)
        metaLabel.font = .systemFont(ofSize: 12, weight: .regular)
        metaLabel.textColor = Theme.textTertiary
        metaLabel.translatesAutoresizingMaskIntoConstraints = false

        replyActionButton.setTitle("回复", for: .normal)
        replyActionButton.titleLabel?.font = .systemFont(ofSize: 12, weight: .medium)
        replyActionButton.setTitleColor(Theme.textSecondary, for: .normal)
        replyActionButton.contentEdgeInsets = UIEdgeInsets(top: 2, left: 6, bottom: 2, right: 6)
        replyActionButton.translatesAutoresizingMaskIntoConstraints = false
        replyActionButton.addTarget(self, action: #selector(handleReply), for: .touchUpInside)

        likeButton.contentEdgeInsets = UIEdgeInsets(top: 2, left: 6, bottom: 2, right: 0)
        likeButton.translatesAutoresizingMaskIntoConstraints = false
        likeButton.addTarget(self, action: #selector(handleLike), for: .touchUpInside)

        metaActionRow.translatesAutoresizingMaskIntoConstraints = false
        metaActionRow.addSubview(metaLabel)
        metaActionRow.addSubview(replyActionButton)
        metaActionRow.addSubview(likeButton)

        NSLayoutConstraint.activate([
            metaActionRow.heightAnchor.constraint(greaterThanOrEqualToConstant: 24),

            metaLabel.leadingAnchor.constraint(equalTo: metaActionRow.leadingAnchor),
            metaLabel.centerYAnchor.constraint(equalTo: metaActionRow.centerYAnchor),

            replyActionButton.leadingAnchor.constraint(equalTo: metaLabel.trailingAnchor, constant: 8),
            replyActionButton.centerYAnchor.constraint(equalTo: metaActionRow.centerYAnchor),
            replyActionButton.trailingAnchor.constraint(lessThanOrEqualTo: likeButton.leadingAnchor, constant: -8),

            likeButton.trailingAnchor.constraint(equalTo: metaActionRow.trailingAnchor),
            likeButton.centerYAnchor.constraint(equalTo: metaActionRow.centerYAnchor),
            likeButton.topAnchor.constraint(greaterThanOrEqualTo: metaActionRow.topAnchor),
            likeButton.bottomAnchor.constraint(lessThanOrEqualTo: metaActionRow.bottomAnchor),
        ])

        // Flat indented inline replies (no heavy gray container box)
        repliesContainerStack.axis = .vertical
        repliesContainerStack.spacing = 12
        repliesContainerStack.alignment = .fill

        expandLine.backgroundColor = Theme.textTertiary.withAlphaComponent(0.35)
        expandLine.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            expandLine.widthAnchor.constraint(equalToConstant: 18),
            expandLine.heightAnchor.constraint(equalToConstant: 1),
        ])

        expandButton.titleLabel?.font = .systemFont(ofSize: 12.5, weight: .medium)
        expandButton.contentEdgeInsets = UIEdgeInsets(top: 4, left: 0, bottom: 4, right: 4)
        expandButton.addTarget(self, action: #selector(handleExpand), for: .touchUpInside)

        verifyButton.setTitle("去验证", for: .normal)
        verifyButton.titleLabel?.font = .systemFont(ofSize: 12.5, weight: .medium)
        verifyButton.contentEdgeInsets = UIEdgeInsets(top: 3, left: 10, bottom: 3, right: 10)
        verifyButton.layer.cornerRadius = 11
        verifyButton.clipsToBounds = true
        verifyButton.isHidden = true
        verifyButton.addTarget(self, action: #selector(handleVerify), for: .touchUpInside)

        collapseButton.titleLabel?.font = .systemFont(ofSize: 12.5, weight: .medium)
        collapseButton.contentEdgeInsets = UIEdgeInsets(top: 4, left: 4, bottom: 4, right: 4)
        collapseButton.addTarget(self, action: #selector(handleCollapse), for: .touchUpInside)

        repliesControlsRow.axis = .horizontal
        repliesControlsRow.alignment = .center
        repliesControlsRow.spacing = 8
        repliesControlsRow.addArrangedSubview(expandLine)
        repliesControlsRow.addArrangedSubview(verifyButton)
        repliesControlsRow.addArrangedSubview(expandButton)
        repliesControlsRow.addArrangedSubview(collapseButton)
        repliesControlsRow.addArrangedSubview(UIView())
        repliesControlsRow.setCustomSpacing(16, after: expandButton)
        repliesControlsRow.setCustomSpacing(16, after: verifyButton)

        mainStack.addArrangedSubview(authorRow)
        mainStack.addArrangedSubview(bodyLabel)
        mainStack.addArrangedSubview(imageStrip)
        mainStack.addArrangedSubview(metaActionRow)
        mainStack.addArrangedSubview(repliesContainerStack)
        mainStack.addArrangedSubview(repliesControlsRow)
        mainStack.setCustomSpacing(3, after: authorRow)
        mainStack.setCustomSpacing(10, after: metaActionRow)
        mainStack.setCustomSpacing(6, after: repliesContainerStack)

        NSLayoutConstraint.activate([
            avatarView.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 14),
            avatarView.leadingAnchor.constraint(equalTo: contentView.leadingAnchor, constant: 16),
            avatarView.widthAnchor.constraint(equalToConstant: 36),
            avatarView.heightAnchor.constraint(equalToConstant: 36),

            mainStack.topAnchor.constraint(equalTo: contentView.topAnchor, constant: 12),
            mainStack.leadingAnchor.constraint(equalTo: avatarView.trailingAnchor, constant: 10),
            mainStack.trailingAnchor.constraint(equalTo: contentView.trailingAnchor, constant: -16),
            mainStack.bottomAnchor.constraint(equalTo: contentView.bottomAnchor, constant: -12),
        ])
    }

    func configure(
        item: CommentItem,
        source: ModeID,
        accent: UIColor,
        canReply: Bool,
        isCollapsed: Bool,
        isLoadingReplies: Bool,
        canExpandMore: Bool,
        canCollapse: Bool,
        verifyChallenge: CoreVerifyChallenge?,
        onReply: @escaping () -> Void,
        onReplyToReply: @escaping (CommentReplyItem) -> Void,
        onToggleLike: @escaping () -> Void,
        onToggleReplyLike: @escaping (String) -> Void,
        onExpandMore: @escaping () -> Void,
        onCollapse: @escaping () -> Void,
        onVerify: (() -> Void)?
    ) {
        configuredItemId = item.id
        self.onReply = onReply
        self.onReplyToReply = onReplyToReply
        self.onToggleLike = onToggleLike
        self.onToggleReplyLike = onToggleReplyLike
        self.onExpandMore = onExpandMore
        self.onCollapse = onCollapse
        self.onVerify = onVerify

        avatarView.configure(name: item.author, mood: item.avatarMood, fontSize: 14, avatarURL: item.avatarURL)
        authorLabel.text = item.author
        authorLabel.textColor = Theme.textSecondary

        if item.isAuthor {
            tagBadge.isHidden = false
            tagBadge.configure(text: "作者", fill: UIColor(hex: 0xFE2C55), ink: .white)
        } else if item.isPinned {
            tagBadge.isHidden = false
            tagBadge.configure(text: "置顶", fill: accent.withAlphaComponent(0.14), ink: accent)
        } else if !item.score.isEmpty {
            let cleanScore = item.score.trimmingCharacters(in: .whitespacesAndNewlines)
            let label = cleanScore.hasSuffix("分") ? "★ \(cleanScore)" : "★ \(cleanScore)分"
            let amberInk = traitCollection.userInterfaceStyle == .dark ? UIColor(hex: 0xFBBF24) : UIColor(hex: 0xB45309)
            tagBadge.isHidden = false
            tagBadge.configure(text: label, fill: UIColor(hex: 0xF59E0B).withAlphaComponent(0.14), ink: amberInk)
        } else {
            tagBadge.isHidden = true
        }

        applyItemBody(item)

        imageStrip.isHidden = item.imageURLs.isEmpty
        for (index, imageView) in imageViews.enumerated() {
            let url = item.imageURLs.indices.contains(index) ? item.imageURLs[index] : nil
            imageView.isHidden = url == nil
            imageLoaders[index].load(url) { image, _ in imageView.image = image }
        }

        let timeStr = MediaFormat.douyinCommentTime(item.timeText)
        metaLabel.text = [timeStr, item.location].filter { !$0.isEmpty }.joined(separator: " · ")
        replyActionButton.isHidden = !canReply

        configureHeartButton(likeButton, liked: item.liked, count: item.likeCount, iconSize: 13)

        // Flat inline replies
        replyImageLoaders.forEach { $0.cancel() }
        replyImageLoaders.removeAll()
        repliesContainerStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        let visibleReplies = isCollapsed ? [] : item.replies
        repliesContainerStack.isHidden = visibleReplies.isEmpty
        for reply in visibleReplies {
            repliesContainerStack.addArrangedSubview(makeReplyRow(reply, parentId: item.id, canReply: canReply))
        }

        let showVerify = verifyChallenge != nil && !isLoadingReplies
        let showExpand = !showVerify && (canExpandMore || isLoadingReplies)
        let showCollapse = canCollapse && !isLoadingReplies
        repliesControlsRow.isHidden = !showVerify && !showExpand && !showCollapse
        expandLine.backgroundColor = Theme.textTertiary.withAlphaComponent(0.35)
        verifyButton.isHidden = !showVerify
        if showVerify {
            verifyButton.setTitleColor(accent, for: .normal)
            verifyButton.backgroundColor = accent.withAlphaComponent(0.14)
        }
        expandButton.isHidden = !showExpand
        expandButton.isEnabled = !isLoadingReplies
        collapseButton.isHidden = !showCollapse

        if showExpand {
            let remaining = max(0, item.replyCount - visibleReplies.count)
            let label: String
            if isLoadingReplies {
                label = "加载回复中…"
            } else if isCollapsed && item.replyCount > 0 {
                label = "展开 \(item.replyCount) 条回复"
            } else if visibleReplies.isEmpty && remaining > 0 {
                label = "展开 \(remaining) 条回复"
            } else {
                label = "展开更多"
            }
            expandButton.setAttributedTitle(makeChevronActionTitle(label, symbol: isLoadingReplies ? nil : "chevron.down"), for: .normal)
        }
        if showCollapse {
            collapseButton.setAttributedTitle(makeChevronActionTitle("收起", symbol: "chevron.up"), for: .normal)
        }
    }

    private func applyItemBody(_ item: CommentItem) {
        let textColor = Theme.textPrimary.resolvedColor(with: traitCollection)
        let linkColor = PlayerPalette.linkBlue.resolvedColor(with: traitCollection)
        let targetId = item.id
        bodyLabel.attributedText = CommentRichText.make(
            text: item.text,
            segments: item.segments,
            font: .systemFont(ofSize: 15, weight: .regular),
            color: textColor,
            linkColor: linkColor,
            onEmotesLoaded: { [weak self] in
                guard let self, self.configuredItemId == targetId else { return }
                self.applyItemBody(item)
                self.bodyLabel.invalidateIntrinsicContentSize()
                self.setNeedsLayout()
            }
        )
    }

    private func applyReplyBody(_ reply: CommentReplyItem, to label: CommentBodyLabel, parentId: String) {
        let textColor = Theme.textPrimary.resolvedColor(with: traitCollection)
        let linkColor = PlayerPalette.linkBlue.resolvedColor(with: traitCollection)
        label.attributedText = CommentRichText.make(
            text: reply.text,
            segments: reply.segments,
            font: .systemFont(ofSize: 14.5, weight: .regular),
            color: textColor,
            linkColor: linkColor,
            onEmotesLoaded: { [weak self, weak label] in
                guard let self, let label, self.configuredItemId == parentId else { return }
                self.applyReplyBody(reply, to: label, parentId: parentId)
                label.invalidateIntrinsicContentSize()
            }
        )
    }

    private func makeReplyRow(_ reply: CommentReplyItem, parentId itemId: String, canReply: Bool) -> UIView {
        let row = ReplyRowControl()
        row.allowsRowTap = false
        let subAvatar = AvatarBadgeView()
        subAvatar.isUserInteractionEnabled = false
        subAvatar.configure(name: reply.author, mood: reply.avatarMood, fontSize: 10, avatarURL: reply.avatarURL)
        subAvatar.translatesAutoresizingMaskIntoConstraints = false

        let nameLabel = UILabel()
        let nameInk = Theme.textSecondary.resolvedColor(with: traitCollection)
        let nameAttr = NSMutableAttributedString(
            string: reply.author,
            attributes: [
                .font: UIFont.systemFont(ofSize: 12.5, weight: .medium),
                .foregroundColor: nameInk,
            ]
        )
        if !reply.replyTo.isEmpty {
            let triInk = Theme.textTertiary.resolvedColor(with: traitCollection)
            if let tri = UIImage(systemName: "play.fill", withConfiguration: UIImage.SymbolConfiguration(pointSize: 7.5, weight: .bold))?
                .withTintColor(triInk, renderingMode: .alwaysOriginal) {
                let attach = NSTextAttachment()
                attach.image = tri
                attach.bounds = CGRect(x: 0, y: 0.5, width: 7, height: 7.5)
                nameAttr.append(NSAttributedString(string: "  "))
                nameAttr.append(NSAttributedString(attachment: attach))
                nameAttr.append(NSAttributedString(string: "  "))
            } else {
                nameAttr.append(NSAttributedString(string: " ▶ ", attributes: [.foregroundColor: triInk]))
            }
            nameAttr.append(NSAttributedString(
                string: reply.replyTo,
                attributes: [
                    .font: UIFont.systemFont(ofSize: 12.5, weight: .medium),
                    .foregroundColor: nameInk,
                ]
            ))
        }
        nameLabel.attributedText = nameAttr
        nameLabel.numberOfLines = 1

        let textLabel = CommentBodyLabel()
        applyReplyBody(reply, to: textLabel, parentId: itemId)
        textLabel.numberOfLines = 0

        var contentViews: [UIView] = [nameLabel]
        if !reply.text.isEmpty || !reply.segments.isEmpty {
            contentViews.append(textLabel)
        }
        if !reply.imageURLs.isEmpty {
            let replyPics = UIStackView()
            replyPics.axis = .horizontal
            replyPics.spacing = 6
            replyPics.alignment = .leading
            let urls = reply.imageURLs
            for (picIdx, picURL) in urls.prefix(3).enumerated() {
                let btn = UIButton(type: .custom)
                btn.backgroundColor = Theme.surfaceElevated
                btn.applyContinuousCorners(8)
                btn.clipsToBounds = true
                btn.translatesAutoresizingMaskIntoConstraints = false
                NSLayoutConstraint.activate([
                    btn.widthAnchor.constraint(equalToConstant: 72),
                    btn.heightAnchor.constraint(equalToConstant: 72),
                ])
                let imgView = UIImageView()
                imgView.contentMode = .scaleAspectFill
                imgView.isUserInteractionEnabled = false
                imgView.translatesAutoresizingMaskIntoConstraints = false
                btn.addSubview(imgView)
                NSLayoutConstraint.activate([
                    imgView.topAnchor.constraint(equalTo: btn.topAnchor),
                    imgView.leadingAnchor.constraint(equalTo: btn.leadingAnchor),
                    imgView.trailingAnchor.constraint(equalTo: btn.trailingAnchor),
                    imgView.bottomAnchor.constraint(equalTo: btn.bottomAnchor),
                ])
                let loader = RemoteImageLoader()
                loader.load(picURL) { image, _ in imgView.image = image }
                replyImageLoaders.append(loader)
                btn.addAction(UIAction { [weak self] _ in self?.onOpenReplyImages?(urls, picIdx) }, for: .touchUpInside)
                replyPics.addArrangedSubview(btn)
            }
            replyPics.addArrangedSubview(UIView())
            contentViews.append(replyPics)
        }

        let subMetaRow = UIView()
        let subMetaLabel = UILabel()
        let subTime = MediaFormat.douyinCommentTime(reply.timeText)
        subMetaLabel.text = [subTime, reply.location].filter { !$0.isEmpty }.joined(separator: " · ")
        subMetaLabel.font = .systemFont(ofSize: 12, weight: .regular)
        subMetaLabel.textColor = Theme.textTertiary
        subMetaLabel.translatesAutoresizingMaskIntoConstraints = false

        let subReplyBtn = UIButton(type: .custom)
        subReplyBtn.setTitle("回复", for: .normal)
        subReplyBtn.titleLabel?.font = .systemFont(ofSize: 12, weight: .medium)
        subReplyBtn.setTitleColor(Theme.textSecondary, for: .normal)
        subReplyBtn.contentEdgeInsets = UIEdgeInsets(top: 2, left: 6, bottom: 2, right: 6)
        subReplyBtn.isHidden = !canReply
        subReplyBtn.translatesAutoresizingMaskIntoConstraints = false
        subReplyBtn.addAction(UIAction { [weak self] _ in self?.onReplyToReply?(reply) }, for: .touchUpInside)

        let subLikeBtn = UIButton(type: .custom)
        subLikeBtn.contentEdgeInsets = UIEdgeInsets(top: 2, left: 6, bottom: 2, right: 0)
        subLikeBtn.translatesAutoresizingMaskIntoConstraints = false
        configureHeartButton(subLikeBtn, liked: reply.liked, count: reply.likeCount, iconSize: 12)
        let replyId = reply.id
        subLikeBtn.addAction(UIAction { [weak self] _ in self?.onToggleReplyLike?(replyId) }, for: .touchUpInside)

        subMetaRow.addSubview(subMetaLabel)
        subMetaRow.addSubview(subReplyBtn)
        subMetaRow.addSubview(subLikeBtn)

        let replyBtnLeading: NSLayoutConstraint
        if subMetaLabel.text?.isEmpty != false {
            replyBtnLeading = subReplyBtn.leadingAnchor.constraint(equalTo: subMetaRow.leadingAnchor, constant: -6)
        } else {
            replyBtnLeading = subReplyBtn.leadingAnchor.constraint(equalTo: subMetaLabel.trailingAnchor, constant: 6)
        }

        NSLayoutConstraint.activate([
            subMetaRow.heightAnchor.constraint(greaterThanOrEqualToConstant: 22),
            subMetaLabel.leadingAnchor.constraint(equalTo: subMetaRow.leadingAnchor),
            subMetaLabel.centerYAnchor.constraint(equalTo: subMetaRow.centerYAnchor),
            replyBtnLeading,
            subReplyBtn.centerYAnchor.constraint(equalTo: subMetaRow.centerYAnchor),
            subReplyBtn.trailingAnchor.constraint(lessThanOrEqualTo: subLikeBtn.leadingAnchor, constant: -8),
            subLikeBtn.trailingAnchor.constraint(equalTo: subMetaRow.trailingAnchor),
            subLikeBtn.centerYAnchor.constraint(equalTo: subMetaRow.centerYAnchor),
        ])

        contentViews.append(subMetaRow)
        let contentStack = UIStackView(arrangedSubviews: contentViews)
        contentStack.axis = .vertical
        contentStack.spacing = 4
        contentStack.translatesAutoresizingMaskIntoConstraints = false

        row.addSubview(subAvatar)
        row.addSubview(contentStack)

        NSLayoutConstraint.activate([
            subAvatar.topAnchor.constraint(equalTo: row.topAnchor, constant: 1),
            subAvatar.leadingAnchor.constraint(equalTo: row.leadingAnchor),
            subAvatar.widthAnchor.constraint(equalToConstant: 22),
            subAvatar.heightAnchor.constraint(equalToConstant: 22),

            contentStack.topAnchor.constraint(equalTo: row.topAnchor),
            contentStack.leadingAnchor.constraint(equalTo: subAvatar.trailingAnchor, constant: 8),
            contentStack.trailingAnchor.constraint(equalTo: row.trailingAnchor),
            contentStack.bottomAnchor.constraint(equalTo: row.bottomAnchor),
        ])
        return row
    }

    private func configureHeartButton(_ button: UIButton, liked: Bool, count: Int, iconSize: CGFloat) {
        let activeRed = UIColor(hex: 0xFE2C55)
        let ink = liked ? activeRed : Theme.textTertiary.resolvedColor(with: traitCollection)
        let attr = NSMutableAttributedString()
        if let heart = UIImage(
            systemName: liked ? "heart.fill" : "heart",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: iconSize, weight: .regular, scale: .small)
        )?.withTintColor(ink, renderingMode: .alwaysOriginal) {
            let attach = NSTextAttachment()
            attach.image = heart
            attach.bounds = CGRect(x: 0, y: -2, width: iconSize + 0.5, height: iconSize)
            attr.append(NSAttributedString(attachment: attach))
        }
        if count > 0 {
            attr.append(NSAttributedString(
                string: " \(MediaFormat.compactCount(count))",
                attributes: [
                    .font: Theme.Font.tabularMeta(size: 12, weight: .regular),
                    .foregroundColor: liked ? activeRed : Theme.textSecondary.resolvedColor(with: traitCollection),
                ]
            ))
        }
        button.setAttributedTitle(attr, for: .normal)
    }

    private func makeChevronActionTitle(_ text: String, symbol: String?) -> NSAttributedString {
        let ink = Theme.textSecondary.resolvedColor(with: traitCollection)
        let attr = NSMutableAttributedString(
            string: text,
            attributes: [
                .font: UIFont.systemFont(ofSize: 12.5, weight: .medium),
                .foregroundColor: ink,
            ]
        )
        if let symbol,
           let img = UIImage(systemName: symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 9.5, weight: .semibold))?
            .withTintColor(ink, renderingMode: .alwaysOriginal) {
            let attach = NSTextAttachment()
            attach.image = img
            attach.bounds = CGRect(x: 3, y: -0.5, width: 10, height: 6.5)
            attr.append(NSAttributedString(attachment: attach))
        }
        return attr
    }

    @objc private func handleImageTap(_ tap: UITapGestureRecognizer) {
        onOpenImage?(tap.view?.tag ?? 0)
    }

    @objc private func handleReply() { onReply?() }
    @objc private func handleLike() { onToggleLike?() }
    @objc private func handleExpand() { onExpandMore?() }
    @objc private func handleCollapse() { onCollapse?() }
    @objc private func handleVerify() { onVerify?() }
}

@MainActor
private final class ReplyRowControl: UIControl {
    var allowsRowTap: Bool = true

    override var isHighlighted: Bool {
        didSet {
            guard allowsRowTap else { return }
            UIView.animate(withDuration: 0.12) {
                self.alpha = self.isHighlighted ? 0.65 : 1.0
            }
        }
    }

    override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
        guard isUserInteractionEnabled, !isHidden, alpha >= 0.01, self.point(inside: point, with: event) else {
            return nil
        }
        let hit = super.hitTest(point, with: event)
        if hit is UIButton {
            return hit
        }
        return allowsRowTap ? self : hit
    }
}
