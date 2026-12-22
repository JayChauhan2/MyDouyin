import UIKit

/// Compact full-width horizontal list row for user/creator search results,
/// replacing oversized waterfall/grid cards with avatar, nickname, stats, bio,
/// and inline follow or profile disclosure.
@MainActor
final class SearchUserRowCell: UICollectionViewCell {
    static let reuseId = "SearchUserRowCell"

    private let cardContainer = UIView()
    private let avatarContainer = UIView()
    private let avatarRingView = UIView()
    private let avatarView = AvatarBadgeView()
    private let liveBadgeLabel = UILabel()

    private let textStack = UIStackView()
    private let nameLabel = UILabel()
    private let statsLabel = UILabel()
    private let bioLabel = UILabel()

    private let followButton = UIButton(type: .system)
    private let chevronView = UIImageView()
    private let separatorView = UIView()
    private var textTrailingToFollowConstraint: NSLayoutConstraint!
    private var textTrailingToChevronConstraint: NSLayoutConstraint!

    private var onToggleFollow: (() -> Void)?
    private var currentAccent: UIColor = Theme.accent(for: .douyin)
    private var isLiveUser = false

    override init(frame: CGRect) {
        super.init(frame: frame)
        setup()
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func setup() {
        backgroundColor = .clear
        contentView.backgroundColor = .clear

        cardContainer.backgroundColor = Theme.surface
        cardContainer.layer.cornerCurve = .continuous
        cardContainer.clipsToBounds = true
        cardContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(cardContainer)

        avatarContainer.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(avatarContainer)

        avatarRingView.backgroundColor = .clear
        avatarRingView.layer.borderWidth = 1.75
        avatarRingView.layer.cornerRadius = 26
        avatarRingView.isHidden = true
        avatarRingView.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(avatarRingView)

        avatarView.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(avatarView)

        liveBadgeLabel.font = .systemFont(ofSize: 9.5, weight: .bold)
        liveBadgeLabel.textColor = .white
        liveBadgeLabel.textAlignment = .center
        liveBadgeLabel.backgroundColor = Theme.danger
        liveBadgeLabel.applyContinuousCorners(4)
        liveBadgeLabel.clipsToBounds = true
        liveBadgeLabel.isHidden = true
        liveBadgeLabel.translatesAutoresizingMaskIntoConstraints = false
        avatarContainer.addSubview(liveBadgeLabel)

        nameLabel.font = .systemFont(ofSize: 15.5, weight: .semibold)
        nameLabel.textColor = Theme.textPrimary
        nameLabel.numberOfLines = 1
        nameLabel.lineBreakMode = .byTruncatingTail
        nameLabel.accessibilityIdentifier = "search.userRow.name"

        statsLabel.font = Theme.Font.caption()
        statsLabel.textColor = Theme.textSecondary
        statsLabel.numberOfLines = 1
        statsLabel.lineBreakMode = .byTruncatingTail
        statsLabel.accessibilityIdentifier = "search.userRow.stats"

        bioLabel.font = Theme.Font.meta()
        bioLabel.textColor = Theme.textTertiary
        bioLabel.numberOfLines = 1
        bioLabel.lineBreakMode = .byTruncatingTail
        bioLabel.accessibilityIdentifier = "search.userRow.bio"

        textStack.axis = .vertical
        textStack.spacing = 2.5
        textStack.alignment = .fill
        textStack.addArrangedSubview(nameLabel)
        textStack.addArrangedSubview(statsLabel)
        textStack.addArrangedSubview(bioLabel)
        textStack.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(textStack)

        followButton.accessibilityIdentifier = "search.userRow.followButton"
        followButton.setContentHuggingPriority(.required, for: .horizontal)
        followButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        followButton.addTarget(self, action: #selector(didTapFollow), for: .touchUpInside)
        followButton.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(followButton)

        let chevronCfg = UIImage.SymbolConfiguration(pointSize: 12, weight: .semibold)
        chevronView.image = UIImage(systemName: "chevron.right", withConfiguration: chevronCfg)
        chevronView.tintColor = Theme.textTertiary
        chevronView.contentMode = .scaleAspectFit
        chevronView.setContentHuggingPriority(.required, for: .horizontal)
        chevronView.setContentCompressionResistancePriority(.required, for: .horizontal)
        chevronView.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(chevronView)

        separatorView.backgroundColor = Theme.hairline
        separatorView.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(separatorView)

        let scale = max(traitCollection.displayScale, 2.0)
        textTrailingToFollowConstraint = textStack.trailingAnchor.constraint(lessThanOrEqualTo: followButton.leadingAnchor, constant: -10)
        textTrailingToChevronConstraint = textStack.trailingAnchor.constraint(lessThanOrEqualTo: chevronView.leadingAnchor, constant: -10)

        NSLayoutConstraint.activate([
            cardContainer.topAnchor.constraint(equalTo: contentView.topAnchor),
            cardContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            cardContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            cardContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            avatarContainer.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 14),
            avatarContainer.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),
            avatarContainer.widthAnchor.constraint(equalToConstant: 52),
            avatarContainer.heightAnchor.constraint(equalToConstant: 52),

            avatarRingView.centerXAnchor.constraint(equalTo: avatarContainer.centerXAnchor),
            avatarRingView.centerYAnchor.constraint(equalTo: avatarContainer.centerYAnchor),
            avatarRingView.widthAnchor.constraint(equalToConstant: 52),
            avatarRingView.heightAnchor.constraint(equalToConstant: 52),

            avatarView.centerXAnchor.constraint(equalTo: avatarContainer.centerXAnchor),
            avatarView.centerYAnchor.constraint(equalTo: avatarContainer.centerYAnchor),
            avatarView.widthAnchor.constraint(equalToConstant: 46),
            avatarView.heightAnchor.constraint(equalToConstant: 46),

            liveBadgeLabel.centerXAnchor.constraint(equalTo: avatarContainer.centerXAnchor),
            liveBadgeLabel.bottomAnchor.constraint(equalTo: avatarContainer.bottomAnchor, constant: 1),
            liveBadgeLabel.widthAnchor.constraint(greaterThanOrEqualToConstant: 36),
            liveBadgeLabel.heightAnchor.constraint(equalToConstant: 14),

            textStack.leadingAnchor.constraint(equalTo: avatarContainer.trailingAnchor, constant: 12),
            textStack.topAnchor.constraint(equalTo: cardContainer.topAnchor, constant: 12),
            textStack.bottomAnchor.constraint(equalTo: cardContainer.bottomAnchor, constant: -12),
            textStack.heightAnchor.constraint(greaterThanOrEqualToConstant: 48),
            textTrailingToChevronConstraint,

            followButton.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            followButton.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),
            followButton.heightAnchor.constraint(equalToConstant: 30),
            followButton.widthAnchor.constraint(greaterThanOrEqualToConstant: 64),

            chevronView.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            chevronView.centerYAnchor.constraint(equalTo: cardContainer.centerYAnchor),
            chevronView.widthAnchor.constraint(equalToConstant: 12),

            separatorView.leadingAnchor.constraint(equalTo: textStack.leadingAnchor),
            separatorView.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            separatorView.bottomAnchor.constraint(equalTo: cardContainer.bottomAnchor),
            separatorView.heightAnchor.constraint(equalToConstant: 1.0 / scale),
        ])

        observeUserInterfaceStyleChange { cell in
            cell.updateAvatarRingColor()
        }
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.12) {
                self.cardContainer.backgroundColor = self.isHighlighted ? Theme.surfaceElevated : Theme.surface
            }
        }
    }

    override func prepareForReuse() {
        super.prepareForReuse()
        onToggleFollow = nil
        isLiveUser = false
        liveBadgeLabel.isHidden = true
        avatarRingView.isHidden = true
        followButton.isEnabled = true
    }

    func configure(
        card: MediaCard,
        followed: Bool,
        canFollow: Bool,
        isFollowLoading: Bool,
        accent: UIColor,
        isFirst: Bool,
        isLast: Bool,
        onToggleFollow: @escaping () -> Void
    ) {
        self.onToggleFollow = onToggleFollow
        self.currentAccent = accent
        accessibilityIdentifier = "search.userRow.\(card.id)"

        let displayName = card.title.isEmpty ? card.author : card.title
        nameLabel.text = displayName

        let avatarURL = card.authorAvatarURL ?? card.coverURL
        avatarView.configure(name: displayName, mood: card.artworkMood, fontSize: 16, avatarURL: avatarURL)

        let badge = card.badge.trimmingCharacters(in: .whitespacesAndNewlines)
        isLiveUser = !badge.isEmpty
        liveBadgeLabel.text = " \(badge) "
        liveBadgeLabel.isHidden = badge.isEmpty
        avatarRingView.isHidden = badge.isEmpty
        updateAvatarRingColor()

        let stats = Self.statsText(for: card)
        statsLabel.text = stats
        statsLabel.isHidden = stats.isEmpty

        let bio = Self.bioText(for: card, excluding: stats)
        bioLabel.text = bio
        bioLabel.isHidden = bio.isEmpty

        followButton.isHidden = !canFollow
        chevronView.isHidden = canFollow
        textTrailingToFollowConstraint.isActive = canFollow
        textTrailingToChevronConstraint.isActive = !canFollow
        if canFollow {
            configureFollowButton(followed: followed, loading: isFollowLoading, accent: accent)
        }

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

    private func updateAvatarRingColor() {
        guard isLiveUser else { return }
        avatarRingView.layer.borderColor = currentAccent.resolvedColor(with: traitCollection).cgColor
    }

    private func configureFollowButton(followed: Bool, loading: Bool, accent: UIColor) {
        var config = UIButton.Configuration.filled()
        config.cornerStyle = .capsule
        config.baseBackgroundColor = followed ? Theme.surfaceElevated : accent
        config.baseForegroundColor = followed ? Theme.textSecondary : .white
        config.contentInsets = NSDirectionalEdgeInsets(top: 5, leading: 12, bottom: 5, trailing: 12)
        var attrs = AttributeContainer()
        attrs.font = .systemFont(ofSize: 12.5, weight: .semibold)
        let title = loading ? "…" : (followed ? "已关注" : "关注")
        config.attributedTitle = AttributedString(title, attributes: attrs)
        followButton.configuration = config
        followButton.isEnabled = !loading
        followButton.accessibilityLabel = followed ? "取消关注\(nameLabel.text ?? "")" : "关注\(nameLabel.text ?? "")"
        followButton.accessibilityTraits = followed ? [.button, .selected] : .button
    }

    @objc private func didTapFollow() {
        onToggleFollow?()
    }

    private static func statsText(for card: MediaCard) -> String {
        let subtitle = card.subtitle.trimmingCharacters(in: .whitespacesAndNewlines)
        if !subtitle.isEmpty {
            return subtitle
        }
        var parts: [String] = []
        if let followers = card.extra["followers"]?.intValue, followers > 0 {
            parts.append("\(MediaFormat.compactCount(followers))粉丝")
        }
        if let works = card.extra["works"]?.intValue, works > 0 {
            parts.append("\(works)作品")
        }
        if let handle = card.extra["handle"]?.stringValue, !handle.isEmpty, parts.isEmpty {
            parts.append("抖音号 \(handle)")
        }
        return parts.joined(separator: " · ")
    }

    private static func bioText(for card: MediaCard, excluding stats: String) -> String {
        let raw = (card.extra["signature"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !raw.isEmpty else { return "" }
        let singleLine = raw
            .replacingOccurrences(of: "\r\n", with: " ")
            .replacingOccurrences(of: "\n", with: " ")
        return singleLine == stats ? "" : singleLine
    }
}
