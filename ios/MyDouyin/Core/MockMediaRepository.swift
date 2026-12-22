import Foundation

/// Protocol separating UI pages from data transport so `internal/core` HTTP/FFI can replace mocks without changing any view controller.
@MainActor
protocol MediaRepository {
    func channels(for mode: ModeID) -> [ChannelTab]
    func feed(mode: ModeID, channelId: String, filterChip: String?) -> FeedSnapshot
    func detail(for card: MediaCard) -> MediaDetailData
    func creatorProfile(authorId: String, name: String, source: ModeID) -> CreatorProfile
    func comments(for card: MediaCard) -> [CommentItem]
    func chapter(for book: MediaCard, chapterIndex: Int) -> ReadChapterData
    func audioTrack(for card: MediaCard) -> AudioTrackState
    func search(query: String, mode: ModeID?) -> [SearchSectionData]
    func hotKeywords(for mode: ModeID) -> [String]
    func initialHistory() -> [MediaCard]
    func initialCollections() -> [MediaCard]
    func initialBookshelf() -> [MediaCard]
    func tvboxSources() -> [TvboxSourceItem]
    func companions() -> [CompanionDevice]
    func modeStatuses() -> [ModeID: ModeStatusInfo]
}

@MainActor
final class MockMediaRepository: MediaRepository {

    static let shared = MockMediaRepository()

    private init() {}

    func channels(for mode: ModeID) -> [ChannelTab] {
        switch mode {
        case .douyin:
            return [
                ChannelTab(id: "recommend", title: "推荐", kind: .shortFeed),
                ChannelTab(id: "follow", title: "关注", kind: .shortFeed),
                ChannelTab(id: "picks", title: "精选", kind: .grid),
                ChannelTab(id: "live", title: "直播", kind: .live),
            ]
        case .tiktok:
            return [
                ChannelTab(id: "foryou", title: "For You", kind: .shortFeed),
                ChannelTab(id: "following", title: "关注", kind: .shortFeed),
                ChannelTab(id: "live", title: "直播", kind: .live),
            ]
        case .hongguo:
            return [
                ChannelTab(id: "recommend", title: "刷剧", kind: .dramaFeed),
                ChannelTab(id: "theater", title: "剧场", kind: .grid),
                ChannelTab(id: "rank", title: "榜单", kind: .grid),
                ChannelTab(id: "track", title: "追剧", kind: .grid),
            ]
        case .bili:
            return [
                ChannelTab(id: "app", title: "推荐", kind: .shelves),
                ChannelTab(id: "popular", title: "热门", kind: .grid),
                ChannelTab(id: "dynamic", title: "动态", kind: .grid),
                ChannelTab(id: "bangumi", title: "番剧影视", kind: .shelves),
                ChannelTab(id: "mine", title: "我的收藏", kind: .grid),
            ]
        case .youtube:
            return [
                ChannelTab(id: "home", title: "首页", kind: .shelves),
                ChannelTab(id: "subs", title: "订阅", kind: .grid),
                ChannelTab(id: "music", title: "音乐与播客", kind: .grid),
                ChannelTab(id: "history", title: "稍后观看", kind: .grid),
            ]
        case .renren:
            return [
                ChannelTab(id: "featured", title: "精选", kind: .shelves),
                ChannelTab(id: "us", title: "美剧", kind: .grid),
                ChannelTab(id: "kr", title: "韩剧", kind: .grid),
                ChannelTab(id: "jp", title: "日剧", kind: .grid),
                ChannelTab(id: "movie", title: "电影", kind: .grid),
            ]
        case .tvbox:
            return [
                ChannelTab(id: "home", title: "摸鱼源", kind: .shelves),
                ChannelTab(id: "drama", title: "剧集", kind: .grid),
                ChannelTab(id: "movie", title: "电影", kind: .grid),
                ChannelTab(id: "disk", title: "网盘", kind: .sources),
                ChannelTab(id: "m3u", title: "直播源", kind: .live),
            ]
        case .dongpian:
            return [
                ChannelTab(id: "hot", title: "热播片单", kind: .shelves),
                ChannelTab(id: "movie", title: "院线电影", kind: .grid),
                ChannelTab(id: "series", title: "剧集", kind: .grid),
                ChannelTab(id: "anime", title: "动漫", kind: .grid),
            ]
        case .live:
            return [
                ChannelTab(id: "all", title: "全部平台", kind: .live),
                ChannelTab(id: "huya", title: "虎牙", kind: .live),
                ChannelTab(id: "douyu", title: "斗鱼", kind: .live),
                ChannelTab(id: "bili", title: "B 站直播", kind: .live),
                ChannelTab(id: "douyin", title: "抖音直播", kind: .live),
            ]
        case .fanqie:
            return [
                ChannelTab(id: "shelf", title: "书城精选", kind: .books),
                ChannelTab(id: "rank", title: "巅峰榜", kind: .books),
                ChannelTab(id: "urban", title: "都市脑洞", kind: .books),
                ChannelTab(id: "fantasy", title: "玄幻仙侠", kind: .books),
            ]
        case .ximalaya:
            return [
                ChannelTab(id: "featured", title: "有声精选", kind: .audio),
                ChannelTab(id: "podcast", title: "播客", kind: .audio),
                ChannelTab(id: "history", title: "历史评书", kind: .audio),
                ChannelTab(id: "suspense", title: "悬疑推理", kind: .audio),
            ]
        default:
            return []
        }
    }

    func feed(mode: ModeID, channelId: String, filterChip: String?) -> FeedSnapshot {
        switch mode {
        case .douyin:
            if channelId == "live" {
                let liveItems = douyinLiveCards
                return FeedSnapshot(
                    mode: .douyin,
                    channelId: channelId,
                    hero: liveItems.first,
                    filterChips: [],
                    shelves: [],
                    gridItems: liveItems
                )
            }
            return FeedSnapshot(
                mode: .douyin,
                channelId: channelId,
                hero: douyinCards.first,
                filterChips: [],
                shelves: [],
                gridItems: channelId == "picks" ? Array(douyinCards.reversed()) : douyinCards
            )
        case .tiktok:
            return FeedSnapshot(
                mode: .tiktok,
                channelId: channelId,
                hero: tiktokCards.first,
                filterChips: [],
                shelves: [],
                gridItems: tiktokCards
            )
        case .hongguo:
            let filtered: [MediaCard]
            switch filterChip {
            case "真人剧":
                filtered = hongguoCards.filter { $0.categoryTag == "真人剧" }
            case "漫剧":
                filtered = hongguoCards.filter { $0.categoryTag == "漫剧" }
            default:
                filtered = hongguoCards
            }
            return FeedSnapshot(
                mode: .hongguo,
                channelId: channelId,
                hero: filtered.first,
                filterChips: ["双星", "真人剧", "漫剧"],
                shelves: [],
                gridItems: filtered
            )
        case .bili:
            return FeedSnapshot(
                mode: .bili,
                channelId: channelId,
                hero: biliCards.first,
                filterChips: [],
                shelves: [
                    MediaShelf(id: "bili-pick", title: "今日精选", subtitle: "4K 杜比 · 高弹幕密度", aspect: .landscape, items: Array(biliCards.prefix(4))),
                    MediaShelf(id: "bili-tech", title: "科技与硬核测评", subtitle: "原生硬件解码", aspect: .landscape, items: Array(biliCards.suffix(4))),
                ],
                gridItems: biliCards
            )
        case .youtube:
            return FeedSnapshot(
                mode: .youtube,
                channelId: channelId,
                hero: youtubeCards.first,
                filterChips: [],
                shelves: [
                    MediaShelf(id: "yt-sub", title: "订阅更新", subtitle: "中英双语字幕", aspect: .landscape, items: Array(youtubeCards.prefix(4))),
                    MediaShelf(id: "yt-doc", title: "长片与纪录", subtitle: "多语种原声音轨", aspect: .landscape, items: Array(youtubeCards.suffix(3))),
                ],
                gridItems: youtubeCards
            )
        case .renren:
            return FeedSnapshot(
                mode: .renren,
                channelId: channelId,
                hero: renrenCards.first,
                filterChips: [],
                shelves: [
                    MediaShelf(id: "rr-hot", title: "口碑热播剧", subtitle: "精选弹幕同步", aspect: .poster, items: Array(renrenCards.prefix(4))),
                    MediaShelf(id: "rr-new", title: "本周更新", subtitle: "高分英美韩日剧", aspect: .poster, items: Array(renrenCards.suffix(4))),
                ],
                gridItems: renrenCards
            )
        case .tvbox:
            return FeedSnapshot(
                mode: .tvbox,
                channelId: channelId,
                hero: tvboxCards.first,
                filterChips: ["摸鱼源", "豆瓣高分", "4K 蓝光", "阿里云盘"],
                shelves: [
                    MediaShelf(id: "tv-4k", title: "4K 原盘精选", subtitle: "MKV 多音轨 · 内嵌字幕", aspect: .poster, items: Array(tvboxCards.prefix(4))),
                    MediaShelf(id: "tv-series", title: "热播剧场", subtitle: "多线路秒切", aspect: .poster, items: Array(tvboxCards.suffix(3))),
                ],
                gridItems: tvboxCards
            )
        case .dongpian:
            return FeedSnapshot(
                mode: .dongpian,
                channelId: channelId,
                hero: dongpianCards.first,
                filterChips: [],
                shelves: [
                    MediaShelf(id: "dp-hot", title: "懂片帝片单", subtitle: "moejs 插件 · 全量弹幕", aspect: .poster, items: dongpianCards),
                ],
                gridItems: dongpianCards
            )
        case .live:
            let filtered: [MediaCard]
            switch channelId {
            case "huya": filtered = liveCards.filter { $0.categoryTag == "虎牙" }
            case "douyu": filtered = liveCards.filter { $0.categoryTag == "斗鱼" }
            case "bili": filtered = liveCards.filter { $0.categoryTag == "B站" }
            case "douyin": filtered = liveCards.filter { $0.categoryTag == "抖音" }
            default: filtered = liveCards
            }
            return FeedSnapshot(
                mode: .live,
                channelId: channelId,
                hero: filtered.first,
                filterChips: [],
                shelves: [],
                gridItems: filtered
            )
        case .fanqie:
            return FeedSnapshot(
                mode: .fanqie,
                channelId: channelId,
                hero: fanqieBooks.first,
                filterChips: [],
                shelves: [
                    MediaShelf(id: "fq-reading", title: "继续阅读", subtitle: "云书架自动同步", aspect: .poster, items: Array(fanqieBooks.prefix(3))),
                ],
                gridItems: fanqieBooks
            )
        case .ximalaya:
            return FeedSnapshot(
                mode: .ximalaya,
                channelId: channelId,
                hero: ximalayaTracks.first,
                filterChips: [],
                shelves: [
                    MediaShelf(id: "xm-pick", title: "精选有声书与播客", subtitle: "支持文稿抽屉与后台常驻", aspect: .square, items: ximalayaTracks),
                ],
                gridItems: ximalayaTracks
            )
        default:
            return FeedSnapshot(mode: mode, channelId: channelId, hero: nil, filterChips: [], shelves: [], gridItems: [])
        }
    }

    func detail(for card: MediaCard) -> MediaDetailData {
        let epCount: Int
        switch card.source {
        case .fanqie: epCount = max(card.totalEpisodes, 120)
        case .ximalaya: epCount = max(card.totalEpisodes, 48)
        case .hongguo: epCount = max(card.totalEpisodes, 24)
        default: epCount = max(card.totalEpisodes, 1)
        }
        let routes: [MediaRoute]
        switch card.source {
        case .tvbox, .dongpian:
            routes = [
                MediaRoute(id: "line-1", name: "极速蓝光", qualityHint: "4K HDR", episodes: makeEpisodes(count: epCount, current: max(0, card.episode - 1), prefix: "第", suffix: "集")),
                MediaRoute(id: "line-2", name: "CDN 备用", qualityHint: "1080P", episodes: makeEpisodes(count: epCount, current: max(0, card.episode - 1), prefix: "第", suffix: "集")),
                MediaRoute(id: "line-3", name: "原盘直连", qualityHint: "MKV 双轨", episodes: makeEpisodes(count: epCount, current: max(0, card.episode - 1), prefix: "第", suffix: "集")),
            ]
        case .renren:
            routes = [
                MediaRoute(id: "route-0", name: "蓝光直连", qualityHint: "4K HDR", episodes: makeEpisodes(count: epCount, current: max(0, card.episode - 1), prefix: "第", suffix: "集")),
            ]
        case .fanqie:
            routes = [
                MediaRoute(id: "book-main", name: "免费正文", qualityHint: "无广告直读", episodes: makeBookChapters(count: min(epCount, 90), current: max(0, card.episode - 1))),
            ]
        case .ximalaya:
            routes = [
                MediaRoute(id: "audio-main", name: "高品音质", qualityHint: "AAC 192K", episodes: makeEpisodes(count: min(epCount, 60), current: max(0, card.episode - 1), prefix: "第", suffix: "期")),
            ]
        default:
            routes = [
                MediaRoute(id: "default", name: "默认线路", qualityHint: "1080P", episodes: makeEpisodes(count: epCount, current: max(0, card.episode - 1), prefix: "第", suffix: "集")),
            ]
        }

        let relatedPool = allCards.filter { $0.source == card.source && $0.id != card.id }
        let actors: [String]
        let castMembers: [CastMember]
        let seasons: [SeasonItem]
        let seriesTitle: String
        let seriesMeta: String
        let studioName: String
        let originalNovelCard: MediaCard?

        switch card.source {
        case .hongguo:
            actors = ["都钊", "苏西", "林澈", "沈知意"]
            castMembers = [
                CastMember(id: "cast-1", name: "楚玄 · 都钊", role: "主演", mood: .crimsonGold, followed: false),
                CastMember(id: "cast-2", name: "沈璃 · 苏西", role: "主演", mood: .coralRose, followed: false),
                CastMember(id: "cast-3", name: "陆仁 · 林澈", role: "配角", mood: .slateCobalt, followed: false),
                CastMember(id: "cast-4", name: "云青瑶 · 沈知意", role: "配角", mood: .violetNoir, followed: false),
            ]
            seriesTitle = card.title
            seriesMeta = "更新至 4 季"
            studioName = card.categoryTag == "漫剧" ? "点燃漫剧场" : "红果剧场"
            originalNovelCard = fanqieBooks.first
            seasons = [
                SeasonItem(
                    seasonNumber: 1,
                    label: "第1季",
                    title: "第一季 · 大乾开坊",
                    episodeCount: epCount,
                    score: card.score.isEmpty ? "8.2" : card.score,
                    ratingCountText: "1302人评分",
                    heatValueText: "4512万",
                    heatLabel: "红果热度",
                    collectCountText: "13.5万",
                    description: descriptionText(for: card),
                    mood: card.artworkMood,
                    monogram: card.artworkMonogram,
                    episodes: routes.first?.episodes ?? []
                ),
                SeasonItem(
                    seasonNumber: 2,
                    label: "第2季",
                    title: "第二季 · 长安风云",
                    episodeCount: 136,
                    score: "8.5",
                    ratingCountText: "986人评分",
                    heatValueText: "4635万",
                    heatLabel: "红果热度",
                    collectCountText: "16.2万",
                    description: "半年之约只剩四个月，西市乐坊迎来京城最大商战。楚玄携新谱重开长安夜宴，以乐破局揭开朝堂暗涌。",
                    mood: .indigoMist,
                    monogram: "二季",
                    episodes: makeEpisodes(count: 136, current: 0, prefix: "第", suffix: "集")
                ),
                SeasonItem(
                    seasonNumber: 3,
                    label: "第3季",
                    title: "第三季 · 盛世新章",
                    episodeCount: 120,
                    score: "8.4",
                    ratingCountText: "742人评分",
                    heatValueText: "3890万",
                    heatLabel: "红果热度",
                    collectCountText: "11.8万",
                    description: "远赴江南采风，奇巧机关与丝竹雅乐再创传奇，旧友重逢开启全新篇章。",
                    mood: .violetNoir,
                    monogram: "三季",
                    episodes: makeEpisodes(count: 120, current: 0, prefix: "第", suffix: "集")
                ),
                SeasonItem(
                    seasonNumber: 4,
                    label: "第4季",
                    title: "第四季 · 终章",
                    episodeCount: 96,
                    score: "8.7",
                    ratingCountText: "618人评分",
                    heatValueText: "3420万",
                    heatLabel: "红果热度",
                    collectCountText: "9.4万",
                    description: "群像收官之季，前作所有伏笔层层揭晓，大乾乐坊名扬四海。",
                    mood: .obsidianEmber,
                    monogram: "四季",
                    episodes: makeEpisodes(count: 96, current: 0, prefix: "第", suffix: "集")
                ),
            ]
        case .renren, .tvbox, .dongpian:
            actors = ["佩德罗·帕斯卡", "贝拉·拉姆齐", "加布里埃尔·鲁纳"]
            castMembers = [
                CastMember(id: "cast-r1", name: "亚当·斯科特", role: "主演", mood: .midnightCyan, followed: false),
                CastMember(id: "cast-r2", name: "布丽特·洛薇尔", role: "主演", mood: .slateCobalt, followed: false),
                CastMember(id: "cast-r3", name: "本·斯蒂勒", role: "导演", mood: .inkPorcelain, followed: false),
            ]
            seriesTitle = card.title
            seriesMeta = card.totalEpisodes > 1 ? "更新至 2 季" : "4K 蓝光原盘"
            studioName = card.source.label
            originalNovelCard = nil
            seasons = card.totalEpisodes > 1 ? [
                SeasonItem(
                    seasonNumber: 1,
                    label: "第1季",
                    title: "\(card.title) · 第1季",
                    episodeCount: max(card.totalEpisodes, 10),
                    score: card.score.isEmpty ? "9.1" : card.score,
                    ratingCountText: "4.2万人评分",
                    heatValueText: "1840万",
                    heatLabel: "平台热度",
                    collectCountText: "24.8万",
                    description: descriptionText(for: card),
                    mood: card.artworkMood,
                    monogram: card.artworkMonogram,
                    episodes: routes.first?.episodes ?? []
                ),
                SeasonItem(
                    seasonNumber: 2,
                    label: "第2季",
                    title: "\(card.title) · 第2季",
                    episodeCount: 10,
                    score: "9.3",
                    ratingCountText: "3.1万人评分",
                    heatValueText: "2160万",
                    heatLabel: "平台热度",
                    collectCountText: "19.6万",
                    description: "延续第一季高能悬念，真相浮出水面，全季杜比视界与中英特效字幕同步呈现。",
                    mood: .slateCobalt,
                    monogram: "S2",
                    episodes: makeEpisodes(count: 10, current: 0, prefix: "第", suffix: "集")
                ),
            ] : []
        case .ximalaya:
            actors = [card.author, "声音工作室"]
            castMembers = [
                CastMember(id: "cast-x1", name: card.author, role: "主播", mood: card.artworkMood, followed: false),
                CastMember(id: "cast-x2", name: "声音工作室", role: "出品", mood: .warmOchre, followed: false),
            ]
            seriesTitle = card.title
            seriesMeta = "共 \(card.totalEpisodes) 期"
            studioName = "喜马拉雅"
            originalNovelCard = nil
            seasons = []
        default:
            actors = [card.author]
            castMembers = [
                CastMember(id: "cast-d1", name: card.author, role: card.source == .fanqie ? "作者" : "创作者", mood: card.artworkMood, followed: false),
            ]
            seriesTitle = card.title
            seriesMeta = card.badge.isEmpty ? card.source.label : card.badge
            studioName = card.source.label
            originalNovelCard = nil
            seasons = []
        }

        let richTags: [String]
        switch card.source {
        case .hongguo:
            richTags = [card.categoryTag.isEmpty ? "真人剧" : card.categoryTag, "古装", "逆袭翻身", "热血", "大男主", "高能反转"]
        case .renren, .tvbox, .dongpian:
            richTags = [card.categoryTag.isEmpty ? "剧集" : card.categoryTag, "4K HDR", "高分口碑", "中英双字"]
        case .fanqie:
            richTags = [card.categoryTag.isEmpty ? "小说" : card.categoryTag, "免费直读", "云书架同步"]
        default:
            richTags = tagsFor(card: card)
        }

        return MediaDetailData(
            card: card,
            seriesTitle: seriesTitle,
            seriesMeta: seriesMeta,
            studioName: studioName,
            description: descriptionText(for: card),
            year: "2026",
            area: card.source == .renren ? "美国" : (card.source == .youtube ? "全球" : "中国大陆"),
            tags: richTags,
            actors: actors,
            castMembers: castMembers,
            seasons: seasons,
            activeSeasonIndex: 0,
            originalNovelCard: originalNovelCard,
            routes: routes,
            resumeRouteId: routes.first?.id ?? "default",
            resumeEpisodeIndex: max(0, card.episode - 1),
            resumePositionSec: card.progressSec,
            collected: card.episode > 1,
            followed: card.source == .hongguo,
            related: Array(relatedPool.prefix(6)),
            comments: comments(for: card)
        )
    }

    func creatorProfile(authorId: String, name: String, source: ModeID) -> CreatorProfile {
        let works = allCards.filter { $0.source == source }
        return CreatorProfile(
            id: authorId,
            source: source,
            name: name.isEmpty ? "与我同行Yolo" : name,
            handle: "78872188016",
            location: "浙江",
            signature: "记录公路、山河与真实烟火。\n书单与独立思考，每周三、周六 20:00 更新长视频。",
            followersText: "71.7万",
            likesText: "460.8万",
            worksCountText: "\(max(works.count, 140))",
            followed: false,
            liveRoomCard: source == .douyin ? douyinLiveCards.first : liveCards.first,
            artworkMood: .slateCobalt,
            works: works,
            followingText: "0"
        )
    }

    func comments(for card: MediaCard) -> [CommentItem] {
        if card.source == .youtube {
            return [
                CommentItem(
                    id: "yt-c-1",
                    author: "Silicon Deep Dive",
                    location: "",
                    text: "Thanks for watching! Full benchmark spreadsheets and Metal/VideoToolbox pipeline notes are linked in the description.",
                    timeText: "2天前",
                    likeCount: 1840,
                    liked: false,
                    isPinned: true,
                    replies: [
                        CommentReplyItem(id: "yt-r-1", author: "dev_kaito", text: "The zero-copy CVPixelBuffer section at 08:20 solved our frame-drop issue immediately.", timeText: "1天前", avatarMood: .midnightCyan, likeCount: 214),
                        CommentReplyItem(id: "yt-r-2", author: "marcus.io", text: "Best deep dive on Apple Media Engine so far.", timeText: "18小时前", avatarMood: .warmOchre, likeCount: 68),
                    ],
                    avatarMood: .slateCobalt,
                    replyCount: 14,
                    isAuthor: true
                ),
                CommentItem(
                    id: "yt-c-2",
                    author: "林间架构师",
                    location: "",
                    text: "中英双语字幕开着看太爽了，章节跳转直接定位到硬解管线那段，干货密度拉满。",
                    timeText: "1天前",
                    likeCount: 492,
                    liked: false,
                    isPinned: false,
                    replies: [
                        CommentReplyItem(id: "yt-r-3", author: "pixel.craft", text: "确实，4K HDR 原画完全不发热。", timeText: "14小时前", avatarMood: .forestJade, likeCount: 31),
                    ],
                    avatarMood: .coralRose,
                    replyCount: 3
                ),
                CommentItem(
                    id: "yt-c-3",
                    author: "Alex Chen",
                    location: "",
                    text: "Would love a follow-up comparing AV1 vs HEVC decode power draw on M4 & A18 Pro.",
                    timeText: "12小时前",
                    likeCount: 165,
                    liked: false,
                    isPinned: false,
                    replies: [],
                    avatarMood: .violetNoir
                ),
            ]
        }
        if card.source == .renren {
            return [
                CommentItem(
                    id: "rr-c-1",
                    author: "卢蒙内部员工",
                    location: "",
                    text: "第二季的构图和配乐压迫感更强了，第一集结尾那个走廊长镜头直接起鸡皮疙瘩！",
                    timeText: "昨天 21:14",
                    likeCount: 836,
                    liked: false,
                    isPinned: false,
                    replies: [
                        CommentReplyItem(id: "rr-r-1", author: "美剧重度患者", text: "同感，本·斯蒂勒的运镜真的太稳了，每一帧都是对称美学。", timeText: "昨天 22:03", avatarMood: .midnightCyan, likeCount: 184),
                        CommentReplyItem(id: "rr-r-2", author: "夜猫子追剧", text: "中英双语字幕翻译得很地道，好多双关梗都翻出来了。", timeText: "今天 00:40", avatarMood: .warmOchre, likeCount: 52),
                    ],
                    avatarMood: .slateCobalt,
                    replyCount: 9
                ),
                CommentItem(
                    id: "rr-c-2",
                    author: "胶片放映室",
                    location: "",
                    text: "刚刷完第一季直接续播第二季，蓝光画质配半透明弹幕讨论细节太有氛围感了。",
                    timeText: "昨天 16:32",
                    likeCount: 412,
                    liked: true,
                    isPinned: false,
                    replies: [],
                    avatarMood: .forestJade,
                    replyCount: 2
                ),
                CommentItem(
                    id: "rr-c-3",
                    author: "北欧极光",
                    location: "",
                    text: "这一季把第一季埋下的所有暗线全接上了，年度最佳科幻悬疑预定。",
                    timeText: "12-12",
                    likeCount: 229,
                    liked: false,
                    isPinned: false,
                    replies: [],
                    avatarMood: .crimsonGold
                ),
            ]
        }
        if card.source == .hongguo {
            return [
                CommentItem(
                    id: "hg-c-1",
                    author: "墨染青衫",
                    location: "",
                    text: "《\(card.title)》前十集节奏特别利落，男主不憋屈、反转压得很稳，一口气连刷停不下来。",
                    timeText: "昨天 10:52",
                    likeCount: 642,
                    liked: false,
                    isPinned: false,
                    replies: [
                        CommentReplyItem(id: "hg-r-1", author: "晚风拂柳", text: "同感，特别是第 12 集乐坊翻盘那段，配乐一出鸡皮疙瘩起来了。", timeText: "昨天 12:18", avatarMood: .midnightCyan, likeCount: 215),
                        CommentReplyItem(id: "hg-r-2", author: "长安夜雨", text: "哈哈哈哈确实，全员演技在线。", timeText: "昨天 13:05", avatarMood: .warmOchre, replyTo: "晚风拂柳", likeCount: 34),
                    ],
                    avatarMood: .crimsonGold,
                    replyCount: 12,
                    score: "9.5"
                ),
                CommentItem(
                    id: "hg-c-2",
                    author: "追剧小分队",
                    location: "",
                    text: "服化道在竖屏短剧里算很精致了，开着弹幕刷完整季特别爽。",
                    timeText: "昨天 17:40",
                    likeCount: 318,
                    liked: true,
                    isPinned: false,
                    replies: [
                        CommentReplyItem(id: "hg-r-3", author: "半盏清茶", text: "第二季也已经上线了，接得特别丝滑。", timeText: "昨天 18:22", avatarMood: .slateCobalt, likeCount: 41),
                    ],
                    avatarMood: .forestJade,
                    replyCount: 4,
                    score: "9.0"
                ),
                CommentItem(
                    id: "hg-c-3",
                    author: "云端剧评人",
                    location: "",
                    text: "原著里乐坊账本那条暗线保留得很好，改编没有魔改主线。",
                    timeText: "12-12",
                    likeCount: 184,
                    liked: false,
                    isPinned: false,
                    replies: [],
                    avatarMood: .violetNoir,
                    replyCount: 0,
                    score: "8.8"
                ),
            ]
        }
        return [
            CommentItem(
                id: "c-1",
                author: "梦想成真",
                location: "河南",
                text: "《\(card.title)》节奏太干脆了，这几段转场和配乐压得特别稳，一口气连刷停不下来。",
                timeText: "昨天 10:52",
                likeCount: 984,
                liked: false,
                isPinned: false,
                replies: [
                    CommentReplyItem(id: "r-1", author: "没有老实气儿", text: "同感，尤其是中间那一镜到底的构图，节奏卡得刚好。", timeText: "昨天 12:56", avatarMood: .midnightCyan, location: "辽宁", likeCount: 902),
                    CommentReplyItem(id: "r-2", author: "朝天椒", text: "哈哈哈哈哈哈哈哈", timeText: "昨天 13:16", avatarMood: .warmOchre, replyTo: "没有老实气儿", location: "陕西", likeCount: 47),
                    CommentReplyItem(id: "r-3", author: "梦想成真", text: "很有创意，期待下一期继续拆解。", timeText: "昨天 14:52", avatarMood: .crimsonGold, replyTo: "没有老实气儿", location: "河南", likeCount: 25),
                ],
                avatarMood: .crimsonGold,
                replyCount: 8
            ),
            CommentItem(
                id: "c-2",
                author: "云端观影局",
                location: "广东",
                text: "原生硬解开高码率真丝滑，开着半透明弹幕一点不挡字幕。",
                timeText: "昨天 16:08",
                likeCount: 519,
                liked: true,
                isPinned: false,
                replies: [
                    CommentReplyItem(id: "r-4", author: "北纬三十度", text: "大屏看 4K 特别舒服，几乎不掉电。", timeText: "昨天 18:14", avatarMood: .slateCobalt, location: "上海", likeCount: 64),
                ],
                avatarMood: .midnightCyan,
                replyCount: 1
            ),
            CommentItem(
                id: "c-3",
                author: "慢热胶片",
                location: "北京",
                text: "第 3 分钟那段环境音处理得太好了，建议戴耳机开响度均衡听。",
                timeText: "12-12",
                likeCount: 286,
                liked: false,
                isPinned: false,
                replies: [],
                avatarMood: .forestJade
            ),
            CommentItem(
                id: "c-4",
                author: "深海听风",
                location: "上海",
                text: "终于把前几季的伏笔全收住了，坐等周末更新后续。",
                timeText: "12-10",
                likeCount: 164,
                liked: false,
                isPinned: false,
                replies: [],
                avatarMood: .violetNoir
            ),
        ]
    }

    func episodeComments(for card: MediaCard, episodeId: String) -> [CommentItem] {
        [
            CommentItem(
                id: "hg-ep-\(episodeId)-1",
                author: "听雨楼客",
                location: "",
                text: "这一集最后两分钟直接反转封神！前面铺的伏笔全对上了。",
                timeText: "今天 20:15",
                likeCount: 412,
                liked: false,
                isPinned: false,
                replies: [
                    CommentReplyItem(id: "hg-er-1", author: "橘子汽水", text: "弹幕全是高能预警，果断切下一集！", timeText: "今天 20:28", avatarMood: .warmOchre, likeCount: 89),
                    CommentReplyItem(id: "hg-er-2", author: "听雨楼客", text: "后面几集更炸，千万别跳片尾。", timeText: "今天 20:33", avatarMood: .crimsonGold, replyTo: "橘子汽水", likeCount: 27),
                ],
                avatarMood: .crimsonGold,
                replyCount: 6
            ),
            CommentItem(
                id: "hg-ep-\(episodeId)-2",
                author: "熬夜追完",
                location: "",
                text: "本集高光台词太解气了，男主眼神戏拿捏得死死的。",
                timeText: "昨天 23:11",
                likeCount: 196,
                liked: false,
                isPinned: false,
                replies: [],
                avatarMood: .slateCobalt,
                replyCount: 2
            ),
            CommentItem(
                id: "hg-ep-\(episodeId)-3",
                author: "青瓷映月",
                location: "",
                text: "卡在这里断章也太会钩人了，顺手点进下一集。",
                timeText: "12-13",
                likeCount: 128,
                liked: false,
                isPinned: false,
                replies: [],
                avatarMood: .forestJade,
                replyCount: 0
            ),
        ]
    }

    func chapter(for book: MediaCard, chapterIndex: Int) -> ReadChapterData {
        let titles = (1...60).map { i -> String in
            let names = [
                "雨夜乐坊的旧契约",
                "第一盏不灭的瓷灯",
                "长安西市的账本风波",
                "青铜匣里的半张残谱",
                "风起朱雀大街",
                "三更鼓后的密谈",
            ]
            return "第 \(i) 章 · \(names[(i - 1) % names.count])"
        }
        let safeIdx = min(max(0, chapterIndex), titles.count - 1)
        let paragraphs = [
            "秋雨落在青瓦檐角，顺着铜铃滴进石阶缝里，敲出细碎而有节奏的声响。楚玄推开吱呀作响的雕花木门，堂内只余一盏半明半暗的琉璃灯，将墙上那幅泛黄的曲谱照得轮廓分明。",
            "桌案上摊着三本厚厚的旧账册，边角已经卷起毛边。前任坊主留下的除了这间负债累累的乐坊，便只有角落里那口上了铜锁的樟木箱。",
            "“公子，城东牙行的人又来催房租了，说若是三日之内凑不齐二百两，便要收走这间铺子。”门廊边，提着伞的少年压低声音，眉眼间满是焦急。",
            "楚玄没有立刻应声。他指尖拂过账册最后一页被人刻意撕去的折痕，忽然停住。纸背残留着淡淡的松烟墨迹，逆着光细看，竟隐约透出几行工整小楷。",
            "“不必慌。”他合上账册，唇角微扬，“明天辰时，把门前的旧匾卸下来擦干净。既然大乾朝的乐坊都爱卖噱头，那我们便给长安城开一局真正的新戏。”",
            "窗外惊雷滚过云层，雨势渐收。远处的鼓楼敲响二更，整条西市渐渐沉入静谧，唯有乐坊二楼的灯火通明如昼，一直亮到天明。",
            "次日清晨，青石板被雨水冲刷得发亮。巷口早起挑担的货郎路过乐坊门前，惊讶地发现原本紧闭半月的朱漆大门敞开着，门楣下新挂起一块素净的瓷白木牌，上面只写了四个字，墨迹沉稳有力。",
            "路人纷纷驻足议论，谁也没想到，这场看似普通的开张，会在短短三个月内搅动整座长安城的商道与朝堂风波。",
        ]
        return ReadChapterData(
            bookId: book.id,
            bookTitle: book.title,
            author: book.author,
            chapterIndex: safeIdx,
            totalChapters: max(book.totalEpisodes, 60),
            title: titles[safeIdx],
            wordCount: 3180,
            paragraphs: paragraphs,
            tocTitles: titles,
            bookStatus: (book.badge == "已完结" || book.badge == "连载中") ? book.badge : ""
        )
    }

    func audioTrack(for card: MediaCard) -> AudioTrackState {
        let playlist = (0..<24).map { i in
            EpisodeItem(
                index: i,
                id: "ep-\(i)",
                title: "第 \(i + 1) 讲 · \(["丝路驼铃与星图", "长安灯市的昼与夜", "海运帆影与香料之路", "古建筑里的木构力学"][i % 4])",
                durationSec: 1240 + (i % 5) * 210,
                isCurrent: i == max(0, card.episode - 1),
                badge: i == 0 ? "试听" : ""
            )
        }
        let currentIndex = max(0, min(card.episode - 1, playlist.count - 1))
        return AudioTrackState(
            card: card,
            trackTitle: playlist[currentIndex].title,
            albumTitle: card.title,
            anchor: card.author,
            isPlaying: true,
            currentSec: max(card.progressSec, 268),
            durationSec: playlist[currentIndex].durationSec,
            speed: 1.0,
            transcriptLines: [
                "00:00  欢迎回到本期节目。今天我们把视角拉回公元八世纪的长安西市，看看一座百万人口的国际都会如何运转。",
                "01:45  如果你在秋分后的清晨走进朱雀大街，首先听到的不是叫卖声，而是三百六十声晨鼓次第传开。",
                "04:12  从粟特商队带来的玻璃器，到江南水运而来的青瓷与茶叶，每一笔交易都在市署的木简上留下了清晰记录。",
                "06:30  有意思的是，当时的夜间灯市并非全年开放，唯有上元前后三夜解除宵禁，灯火连绵十里不绝。",
            ],
            playlist: playlist,
            currentIndex: currentIndex
        )
    }

    func search(query: String, mode: ModeID?) -> [SearchSectionData] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let modesToSearch: [ModeID] = mode.map { [$0] } ?? [.douyin, .hongguo, .bili, .renren, .fanqie, .ximalaya]
        var sections: [SearchSectionData] = []
        for m in modesToSearch {
            let pool = cards(for: m)
            let matched = q.isEmpty
                ? pool
                : pool.filter {
                    $0.title.lowercased().contains(q)
                        || $0.author.lowercased().contains(q)
                        || $0.subtitle.lowercased().contains(q)
                        || $0.categoryTag.lowercased().contains(q)
                }
            let items = matched.isEmpty ? Array(pool.prefix(3)) : matched
            sections.append(SearchSectionData(id: "sec-\(m.rawValue)", source: m, title: m.label, items: items))
        }
        return sections
    }

    func hotKeywords(for mode: ModeID) -> [String] {
        switch mode {
        case .hongguo:
            return ["我只是个开乐坊的", "废土黑作坊", "天命纨绔", "空岛选择求生", "逆袭古装", "高分漫剧"]
        case .bili:
            return ["Apple Silicon 评测", "4K 航拍纪录片", "独立游戏开发日志", "手冲咖啡指南", "Swift UIKit"]
        case .fanqie:
            return ["开乐坊", "大乾长安", "十日终焉", "斩神", "历史架空", "硬核科幻"]
        case .ximalaya:
            return ["明朝那些事儿", "三体广播剧", "商业访谈录", "唐史深度讲", "睡前轻音乐"]
        default:
            return ["乐山跷脚牛肉", "贵阳漂流", "福建林阿婆茶叶蛋", "我只是个开乐坊的", "4K 公路旅行", "极简桌面"]
        }
    }

    func initialHistory() -> [MediaCard] {
        [
            biliCards[0],
            hongguoCards[0],
            renrenCards[0],
            fanqieBooks[0],
            ximalayaTracks[0],
            douyinCards[1],
        ]
    }

    func initialCollections() -> [MediaCard] {
        [
            hongguoCards[0],
            hongguoCards[2],
            renrenCards[1],
            biliCards[1],
            youtubeCards[0],
        ]
    }

    func initialBookshelf() -> [MediaCard] {
        Array(fanqieBooks.prefix(3)) + Array(ximalayaTracks.prefix(2))
    }

    func tvboxSources() -> [TvboxSourceItem] {
        [
            TvboxSourceItem(id: "sub-1", name: "摸鱼 4K 聚合主源", kindLabel: "TVBox 订阅", url: "https://sub.example.local/moyu.json", active: true),
            TvboxSourceItem(id: "sub-2", name: "FongMi 精选备用线", kindLabel: "TVBox 订阅", url: "https://sub.example.local/fongmi.json", active: false),
            TvboxSourceItem(id: "disk-1", name: "家庭 NAS OpenList", kindLabel: "WebDAV 网盘", url: "http://192.168.1.20:5244/dav", active: true),
            TvboxSourceItem(id: "live-1", name: "局域网 IPTV 组播源", kindLabel: "M3U 直播源", url: "http://192.168.1.20:8080/iptv.m3u", active: true),
        ]
    }

    func companions() -> [CompanionDevice] {
        [
            CompanionDevice(
                id: "peer-mac",
                name: "Mac Studio · 客厅桌面伴侣",
                host: "192.168.1.18",
                port: 43220,
                version: "v0.3.12",
                online: true,
                active: true,
                capabilities: ["账号加密同步", "TVBox T3 引擎", "YouTube PoToken", "历史续播"],
                lastSyncText: "刚刚 · 3 分钟前"
            ),
            CompanionDevice(
                id: "peer-nas",
                name: "Synology NAS · Docker 伴侣",
                host: "192.168.1.20",
                port: 43220,
                version: "v0.3.12",
                online: true,
                active: false,
                capabilities: ["24h 在线同步", "JRE 21 爬虫引擎", "WebUI 43221"],
                lastSyncText: "昨天 23:14"
            ),
        ]
    }

    func modeStatuses() -> [ModeID: ModeStatusInfo] {
        [
            .douyin: ModeStatusInfo(mode: .douyin, signedIn: true, accountName: "林夕的日常", proxyReady: true),
            .tiktok: ModeStatusInfo(mode: .tiktok, signedIn: false, accountName: "", proxyReady: true),
            .hongguo: ModeStatusInfo(mode: .hongguo, signedIn: true, accountName: "免登录直看", proxyReady: true),
            .bili: ModeStatusInfo(mode: .bili, signedIn: true, accountName: "LV6 · 大会员", proxyReady: true),
            .youtube: ModeStatusInfo(mode: .youtube, signedIn: true, accountName: "Google TV OAuth", proxyReady: true),
            .renren: ModeStatusInfo(mode: .renren, signedIn: true, accountName: "已登录", proxyReady: true),
            .tvbox: ModeStatusInfo(mode: .tvbox, signedIn: false, accountName: "", proxyReady: true),
            .dongpian: ModeStatusInfo(mode: .dongpian, signedIn: false, accountName: "", proxyReady: true),
            .live: ModeStatusInfo(mode: .live, signedIn: true, accountName: "四平台直连", proxyReady: true),
            .fanqie: ModeStatusInfo(mode: .fanqie, signedIn: false, accountName: "", proxyReady: true),
            .ximalaya: ModeStatusInfo(mode: .ximalaya, signedIn: true, accountName: "nyx 云历史", proxyReady: true),
        ]
    }

    // MARK: - Private Curated Datasets

    private func cards(for mode: ModeID) -> [MediaCard] {
        switch mode {
        case .douyin: return douyinCards
        case .tiktok: return tiktokCards
        case .hongguo: return hongguoCards
        case .bili: return biliCards
        case .youtube: return youtubeCards
        case .renren: return renrenCards
        case .tvbox: return tvboxCards
        case .dongpian: return dongpianCards
        case .live: return liveCards
        case .fanqie: return fanqieBooks
        case .ximalaya: return ximalayaTracks
        default: return []
        }
    }

    private var allCards: [MediaCard] {
        douyinCards + tiktokCards + hongguoCards + biliCards + youtubeCards + renrenCards + tvboxCards + dongpianCards + liveCards + fanqieBooks + ximalayaTracks
    }

    private lazy var douyinCards: [MediaCard] = [
        MediaCard(id: "dy-1", source: .douyin, title: "好梦一日游：贵阳峡谷漂流，迟到了三年的毕业旅行", subtitle: "欲买桂花同载酒，终不似少年游 #贵阳 #旅行", author: "与我同行Yolo", authorId: "u-yolo", aspect: .portrait, badge: "1080P", categoryTag: "旅行", score: "", durationSec: 1560, progressSec: 320, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "24.4万", commentCountText: "4958", publishedText: "10月10日", artworkMood: .forestJade, artworkMonogram: "贵阳", coverURL: nil, extra: ["pinned": .bool(true), "collects": .int(41200), "shares": .int(19300), "commentSearch": .string("贵阳漂流攻略")]),
        MediaCard(id: "dy-2", source: .douyin, title: "乐山跷脚牛肉，清醇骨汤蘸特制海椒面", subtitle: "清爽鲜辣相佐，街头三十年老店实拍", author: "舌尖家乡味", authorId: "u-food1", aspect: .portrait, badge: "精选", categoryTag: "美食", score: "", durationSec: 122, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "8.9万", commentCountText: "1204", publishedText: "10月19日", artworkMood: .warmOchre, artworkMonogram: "乐山", coverURL: nil, extra: ["pinned": .bool(true), "collects": .int(18400), "shares": .int(6420)]),
        MediaCard(id: "dy-3", source: .douyin, title: "福建林阿婆煮了三十年的私房茶叶蛋配方", subtitle: "软嫩带甜、回甘浓醇，全程一镜到底", author: "自由骆驼的厨房", authorId: "u-kitchen", aspect: .portrait, badge: "4K", categoryTag: "美食", score: "", durationSec: 196, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "16.2万", commentCountText: "2841", publishedText: "10月29日", artworkMood: .obsidianEmber, artworkMonogram: "茶蛋", coverURL: nil, extra: ["pinned": .bool(true), "collects": .int(32600), "shares": .int(9120)]),
        MediaCard(id: "dy-4", source: .douyin, title: "广西玉林酸笋：地方特色风味到底有多上头", subtitle: "从采笋到山泉缸发酵的真实记录", author: "食味江湖", authorId: "u-jianghu", aspect: .portrait, badge: "", categoryTag: "纪录", score: "", durationSec: 129, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "5.3万", commentCountText: "892", publishedText: "9月11日", artworkMood: .inkPorcelain, artworkMonogram: "酸笋", coverURL: nil, extra: ["collects": .int(7400), "shares": .int(2150)]),
        MediaCard(id: "dy-5", source: .douyin, title: "八大菜系里为什么没有东北菜？历史与迁徙全解析", subtitle: "地理气候与近代饮食融合的长篇拆解", author: "万象探源局", authorId: "u-origin", aspect: .portrait, badge: "合集", categoryTag: "人文", score: "", durationSec: 289, progressSec: 0, episode: 1, totalEpisodes: 12, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "19.7万", commentCountText: "3410", publishedText: "11月7日", artworkMood: .crimsonGold, artworkMonogram: "菜系", coverURL: nil, extra: ["collects": .int(52800), "shares": .int(14200)]),
        MediaCard(id: "dy-6", source: .douyin, title: "牛肉面汤底用百颗青苹果熬制，果香混着肉香", subtitle: "台北隐秘老灶房深夜出摊实录", author: "饕餮食典", authorId: "u-noodle", aspect: .portrait, badge: "1080P", categoryTag: "美食", score: "", durationSec: 209, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "11.6万", commentCountText: "1630", publishedText: "9月15日", artworkMood: .slateCobalt, artworkMonogram: "牛面", coverURL: nil, extra: ["collects": .int(21900), "shares": .int(4800)]),
    ]

    private lazy var douyinLiveCards: [MediaCard] = [
        MediaCard(id: "live:dy-gangzi", source: .douyin, title: "刚子甄选 · 田园生活与现熬好物分享", subtitle: "1019 在看", author: "刚子", authorId: "u-gangzi", aspect: .vertical, badge: "直播", categoryTag: "生活", score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: true, isVertical: true, viewerCountText: "1019", likeCountText: "5.5万", commentCountText: "", publishedText: "", artworkMood: .warmOchre, artworkMonogram: "刚子", coverURL: nil, extra: ["viewCount": .string("1019"), "likes": .int(55000)]),
        MediaCard(id: "live:dy-achuan", source: .douyin, title: "川藏线 318 自驾实时路况 · 雪山日落第一视角", subtitle: "8.4万 在看", author: "行者阿川", authorId: "u-achuan", aspect: .vertical, badge: "直播", categoryTag: "户外", score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: true, isVertical: true, viewerCountText: "8.4万", likeCountText: "12.3万", commentCountText: "", publishedText: "", artworkMood: .slateCobalt, artworkMonogram: "318", coverURL: nil, extra: ["viewCount": .string("8.4万"), "likes": .int(123000)]),
    ]

    private lazy var tiktokCards: [MediaCard] = [
        MediaCard(id: "tt-1", source: .tiktok, title: "Kyoto Rain at 5 AM: Silent Alleyways in 4K 60fps", subtitle: "双语字幕已译中 · 无损空间音频", author: "tokyo.frame", authorId: "u-tokyo", aspect: .portrait, badge: "CC 双语", categoryTag: "街拍", score: "", durationSec: 84, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "42.1万", commentCountText: "2180", publishedText: "3小时前", artworkMood: .midnightCyan, artworkMonogram: "KYOTO", coverURL: nil),
        MediaCard(id: "tt-2", source: .tiktok, title: "How Swiss Mechanical Watchmakers Polish a 1mm Gear", subtitle: "手工倒角抛光微距特写 · 已译中", author: "atelier.horology", authorId: "u-watch", aspect: .portrait, badge: "CC 双语", categoryTag: "工艺", score: "", durationSec: 112, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "31.8万", commentCountText: "1455", publishedText: "昨天", artworkMood: .inkPorcelain, artworkMonogram: "SWISS", coverURL: nil),
        MediaCard(id: "tt-3", source: .tiktok, title: "Nordic Timber Cabin Build in Deep Winter", subtitle: "挪威木屋建造全过程 #architecture", author: "nordic.craft", authorId: "u-nordic", aspect: .portrait, badge: "1080P", categoryTag: "建筑", score: "", durationSec: 145, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "18.5万", commentCountText: "920", publishedText: "2天前", artworkMood: .slateCobalt, artworkMonogram: "NORDIC", coverURL: nil),
        MediaCard(id: "tt-4", source: .tiktok, title: "Espresso Extraction Dial-In for Light Roast Ethiopia", subtitle: "浅烘水洗耶加雪菲萃取变量实测", author: "barista.lab", authorId: "u-coffee", aspect: .portrait, badge: "CC 双语", categoryTag: "咖啡", score: "", durationSec: 68, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "9.4万", commentCountText: "512", publishedText: "3天前", artworkMood: .warmOchre, artworkMonogram: "BREW", coverURL: nil),
    ]

    private lazy var hongguoCards: [MediaCard] = [
        MediaCard(id: "hg-1", source: .hongguo, title: "我只是个开乐坊的，真没想过造反", subtitle: "古装 · 逆袭翻身 · 4512.8万热度", author: "都钊 / 苏西", authorId: "u-hg1", aspect: .portrait, badge: "全111集", categoryTag: "真人剧", score: "8.1", durationSec: 146, progressSec: 65, episode: 12, totalEpisodes: 111, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "4512万热度", commentCountText: "1080", publishedText: "连载完结", artworkMood: .crimsonGold, artworkMonogram: "乐坊", coverURL: nil, extra: ["contentTypeLabel": .string("真人剧"), "followCount": .int(135000), "abstract": .string("现代青年楚玄意外穿越大乾王朝，接手负债累累的乐坊，以匠心器乐与奇巧编排重塑京城风尚，步步逆袭搅动风云。"), "tags": .array([.string("古装"), .string("逆袭翻身"), .string("热血")])]),
        MediaCard(id: "hg-2", source: .hongguo, title: "天命纨绔", subtitle: "古装权谋 · 高能反转 · 3820万热度", author: "林澈 / 许青", authorId: "u-hg2", aspect: .portrait, badge: "全81集", categoryTag: "真人剧", score: "8.4", durationSec: 138, progressSec: 0, episode: 1, totalEpisodes: 81, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "3820万热度", commentCountText: "742", publishedText: "新剧热播", artworkMood: .obsidianEmber, artworkMonogram: "纨绔", coverURL: nil, extra: ["contentTypeLabel": .string("真人剧"), "followCount": .int(94200), "abstract": .string("看似荒唐的京城纨绔世子暗藏经纬之才，于朝堂暗涌与商战棋局中连环破局。"), "tags": .array([.string("古装权谋"), .string("高能反转")])]),
        MediaCard(id: "hg-3", source: .hongguo, title: "废土黑作坊：从造一级弹开始", subtitle: "科幻末世 · 机甲硬核 · 2910万热度", author: "极星动画", authorId: "u-hg3", aspect: .portrait, badge: "全179集", categoryTag: "漫剧", score: "8.6", durationSec: 162, progressSec: 40, episode: 24, totalEpisodes: 179, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "2910万热度", commentCountText: "1940", publishedText: "每日更新", artworkMood: .indigoMist, artworkMonogram: "废土", coverURL: nil, extra: ["contentTypeLabel": .string("漫剧"), "followCount": .int(218000), "abstract": .string("废土拾荒工靠一间简陋作坊徒手造出初代能源弹，一路点亮重工科技树。"), "tags": .array([.string("科幻末世"), .string("机甲硬核")])]),
        MediaCard(id: "hg-4", source: .hongguo, title: "空岛选择求生：只有我能看到正确答案", subtitle: "奇幻求生 · 智斗爽剧 · 2460万热度", author: "云岚漫社", authorId: "u-hg4", aspect: .portrait, badge: "全185集", categoryTag: "漫剧", score: "8.3", durationSec: 150, progressSec: 0, episode: 1, totalEpisodes: 185, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "2460万热度", commentCountText: "1320", publishedText: "双星推荐", artworkMood: .violetNoir, artworkMonogram: "空岛", coverURL: nil, extra: ["contentTypeLabel": .string("漫剧"), "followCount": .int(86400), "abstract": .string("浮空群岛试炼开启，唯有他能看见隐藏词条与最优解，在绝境里步步为营。"), "tags": .array([.string("奇幻求生"), .string("智斗")])]),
        MediaCard(id: "hg-5", source: .hongguo, title: "女主不追主角，却倒追我这个反派", subtitle: "穿书古言 · 轻喜剧 · 1980万热度", author: "沈知意", authorId: "u-hg5", aspect: .portrait, badge: "全96集", categoryTag: "真人剧", score: "7.9", durationSec: 134, progressSec: 0, episode: 1, totalEpisodes: 96, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "1980万热度", commentCountText: "615", publishedText: "全集免费", artworkMood: .warmOchre, artworkMonogram: "反派", coverURL: nil, extra: ["contentTypeLabel": .string("真人剧"), "followCount": .int(61200), "abstract": .string("穿书成注定领盒饭的反派世子，只想低调保命，不料原书女主反而处处向他靠近。"), "tags": .array([.string("穿书"), .string("轻喜剧")])]),
        MediaCard(id: "hg-6", source: .hongguo, title: "从修仙回到都市，坏消息修为没了", subtitle: "高燃国漫 · 都市修仙 · 3120万热度", author: "苍穹制作", authorId: "u-hg6", aspect: .portrait, badge: "全1000集", categoryTag: "漫剧", score: "8.5", durationSec: 120, progressSec: 0, episode: 1, totalEpisodes: 1000, isLive: false, isVertical: true, viewerCountText: "", likeCountText: "3120万热度", commentCountText: "2810", publishedText: "爆款漫剧", artworkMood: .slateCobalt, artworkMonogram: "修仙", coverURL: nil, extra: ["contentTypeLabel": .string("漫剧"), "followCount": .int(312000), "abstract": .string("渡劫归来却发现灵力尽失，凭千年宗师眼界与阵法心得重走都市巅峰。"), "tags": .array([.string("高燃国漫"), .string("都市修仙")])]),
    ]

    private lazy var biliCards: [MediaCard] = [
        MediaCard(id: "bili-1", source: .bili, title: "耗时半年，我用纯原生硬件管线重写了跨平台视频播放器", subtitle: "1080p 仅占 65MB 内存 · 零写盘缓存深度剖析", author: "底层建筑师", authorId: "u-b1", aspect: .landscape, badge: "4K 60fps", categoryTag: "科技", score: "", durationSec: 1482, progressSec: 615, episode: 1, totalEpisodes: 3, isLive: false, isVertical: false, viewerCountText: "68.4万播放", likeCountText: "7.2万", commentCountText: "1840", publishedText: "昨天", artworkMood: .coralRose, artworkMonogram: "4K", coverURL: nil),
        MediaCard(id: "bili-2", source: .bili, title: "【航拍中国】川西秋色：4K HDR 杜比视界无损风光片", subtitle: "稻城亚丁到新都桥 · 无压缩高码率测试片", author: "云端航拍局", authorId: "u-b2", aspect: .landscape, badge: "杜比视界", categoryTag: "纪录片", score: "", durationSec: 940, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "112.6万播放", likeCountText: "14.8万", commentCountText: "3205", publishedText: "3天前", artworkMood: .warmOchre, artworkMonogram: "川西", coverURL: nil),
        MediaCard(id: "bili-3", source: .bili, title: "为什么极简瓷白和纯黑界面比满屏毛玻璃更耐看？", subtitle: "从 Dieter Rams 到现代 Apple UIKit 设计系统", author: "界面工坊", authorId: "u-b3", aspect: .landscape, badge: "1080P+", categoryTag: "设计", score: "", durationSec: 1125, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "34.2万播放", likeCountText: "4.6万", commentCountText: "910", publishedText: "5天前", artworkMood: .inkPorcelain, artworkMonogram: "UI", coverURL: nil),
        MediaCard(id: "bili-4", source: .bili, title: "从零搭建家庭 NAS 客厅影音库：Docker 伴侣与硬解实战", subtitle: "一篇讲透 WebDAV、TVBox 与局域网投屏", author: "极客客厅", authorId: "u-b4", aspect: .landscape, badge: "合集 · 6P", categoryTag: "数码", score: "", durationSec: 1840, progressSec: 0, episode: 2, totalEpisodes: 6, isLive: false, isVertical: false, viewerCountText: "49.1万播放", likeCountText: "5.1万", commentCountText: "1260", publishedText: "1周前", artworkMood: .slateCobalt, artworkMonogram: "NAS", coverURL: nil),
        MediaCard(id: "bili-5", source: .bili, title: "一首钢琴曲里藏着多少建筑比例？巴赫赋格可视化拆解", subtitle: "可视化乐理 · 分段弹幕笔记", author: "声景研究所", authorId: "u-b5", aspect: .landscape, badge: "Hi-Res", categoryTag: "音乐", score: "", durationSec: 865, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "27.8万播放", likeCountText: "3.9万", commentCountText: "640", publishedText: "1周前", artworkMood: .violetNoir, artworkMonogram: "BACH", coverURL: nil),
        MediaCard(id: "bili-6", source: .bili, title: "手搓一台复古铝合金 Mechanical Mac 桌面终端", subtitle: "CNC 阳极氧化全流程与固件开源", author: "硬核造物", authorId: "u-b6", aspect: .landscape, badge: "4K", categoryTag: "手工", score: "", durationSec: 1310, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "82.3万播放", likeCountText: "9.4万", commentCountText: "2190", publishedText: "2周前", artworkMood: .midnightCyan, artworkMonogram: "CNC", coverURL: nil),
    ]

    private lazy var youtubeCards: [MediaCard] = [
        MediaCard(id: "yt-1", source: .youtube, title: "Inside Apple's Silicon Media Engine: Hardware Video Pipelines Explained", subtitle: "中英双语字幕 · 含 8 个章节标记", author: "Silicon Deep Dive", authorId: "u-yt1", aspect: .landscape, badge: "4K HDR", categoryTag: "Tech", score: "", durationSec: 1620, progressSec: 410, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "94万观看", likeCountText: "6.8万", commentCountText: "2410", publishedText: "2天前", artworkMood: .slateCobalt, artworkMonogram: "SILICON", coverURL: nil, extra: ["authorFans": .string("42.6万订阅"), "viewCount": .string("94万观看"), "pubTime": .string("2天前"), "likeCount": .int(68000)]),
        MediaCard(id: "yt-2", source: .youtube, title: "Minimalist Architecture in Kyoto: Wood, Light & Silence", subtitle: "原声英语 / 日语音轨可切换", author: "Spatial Stories", authorId: "u-yt2", aspect: .landscape, badge: "CC 双语", categoryTag: "Design", score: "", durationSec: 1180, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "52万观看", likeCountText: "4.1万", commentCountText: "980", publishedText: "4天前", artworkMood: .warmOchre, artworkMonogram: "SPACE", coverURL: nil, extra: ["authorFans": .string("28.4万订阅"), "viewCount": .string("52万观看"), "pubTime": .string("4天前")]),
        MediaCard(id: "yt-3", source: .youtube, title: "Building a Zero-Latency Live Streaming Protocol from Scratch", subtitle: "纯 Go 网络协议工程实录", author: "Systems Craft", authorId: "u-yt3", aspect: .landscape, badge: "1080P60", categoryTag: "Engineering", score: "", durationSec: 2140, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "31万观看", likeCountText: "2.9万", commentCountText: "745", publishedText: "1周前", artworkMood: .midnightCyan, artworkMonogram: "STREAM", coverURL: nil, extra: ["authorFans": .string("19.2万订阅"), "viewCount": .string("31万观看"), "pubTime": .string("1周前")]),
        MediaCard(id: "yt-4", source: .youtube, title: "Ambient Synth Session: Late Night Tape Loops", subtitle: "无损音轨 · 适合专注工作", author: "Analog Drift", authorId: "u-yt4", aspect: .landscape, badge: "LIVE 录播", categoryTag: "Music", score: "", durationSec: 3420, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "18万观看", likeCountText: "1.5万", commentCountText: "412", publishedText: "2周前", artworkMood: .violetNoir, artworkMonogram: "SYNTH", coverURL: nil, extra: ["authorFans": .string("11.8万订阅"), "viewCount": .string("18万观看"), "pubTime": .string("2周前")]),
    ]

    private lazy var renrenCards: [MediaCard] = [
        MediaCard(id: "rr-1", source: .renren, title: "人生切割术 第二季", subtitle: "科幻 · 悬疑 · 更新至第10集", author: "本·斯蒂勒", authorId: "u-rr1", aspect: .poster, badge: "更新至10集", categoryTag: "美剧", score: "9.2", durationSec: 3120, progressSec: 1480, episode: 6, totalEpisodes: 10, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "18.4万", commentCountText: "4312", publishedText: "2026", artworkMood: .midnightCyan, artworkMonogram: "切割", coverURL: nil),
        MediaCard(id: "rr-2", source: .renren, title: "熊家餐馆 第三季", subtitle: "剧情 · 喜剧 · 全10集", author: "克里斯托弗·斯托勒", authorId: "u-rr2", aspect: .poster, badge: "全10集", categoryTag: "美剧", score: "8.9", durationSec: 2280, progressSec: 0, episode: 1, totalEpisodes: 10, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "12.1万", commentCountText: "2180", publishedText: "2025", artworkMood: .obsidianEmber, artworkMonogram: "餐馆", coverURL: nil),
        MediaCard(id: "rr-3", source: .renren, title: "重启人生", subtitle: "奇幻 · 治愈 · 全10集", author: "笨蛋节奏", authorId: "u-rr3", aspect: .poster, badge: "全10集", categoryTag: "日剧", score: "9.4", durationSec: 2760, progressSec: 0, episode: 1, totalEpisodes: 10, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "24.8万", commentCountText: "6190", publishedText: "2024", artworkMood: .warmOchre, artworkMonogram: "重启", coverURL: nil),
        MediaCard(id: "rr-4", source: .renren, title: "流人 第四季", subtitle: "谍战 · 黑色幽默 · 全6集", author: "加里·奥德曼", authorId: "u-rr4", aspect: .poster, badge: "全6集", categoryTag: "英剧", score: "9.1", durationSec: 2940, progressSec: 0, episode: 1, totalEpisodes: 6, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "9.6万", commentCountText: "1520", publishedText: "2025", artworkMood: .inkPorcelain, artworkMonogram: "流人", coverURL: nil),
        MediaCard(id: "rr-5", source: .renren, title: "苦尽柑来遇见你", subtitle: "年代 · 温情 · 全16集", author: "金元锡", authorId: "u-rr5", aspect: .poster, badge: "全16集", categoryTag: "韩剧", score: "9.3", durationSec: 3600, progressSec: 0, episode: 1, totalEpisodes: 16, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "31.2万", commentCountText: "8420", publishedText: "2025", artworkMood: .forestJade, artworkMonogram: "柑来", coverURL: nil),
    ]

    private lazy var tvboxCards: [MediaCard] = [
        MediaCard(id: "tv-1", source: .tvbox, title: "沙丘 2", subtitle: "4K REMUX · MKV 双音轨 · 杜比全景声", author: "丹尼斯·维伦纽瓦", authorId: "u-tv1", aspect: .poster, badge: "4K HDR", categoryTag: "科幻", score: "8.8", durationSec: 9960, progressSec: 2140, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "320", publishedText: "摸鱼源", artworkMood: .warmOchre, artworkMonogram: "DUNE", coverURL: nil),
        MediaCard(id: "tv-2", source: .tvbox, title: "繁花 4K 沪语原盘", subtitle: "国语 / 沪语双音轨 · 全30集", author: "王家卫", authorId: "u-tv2", aspect: .poster, badge: "双音轨", categoryTag: "剧集", score: "8.7", durationSec: 2880, progressSec: 0, episode: 1, totalEpisodes: 30, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "640", publishedText: "摸鱼源", artworkMood: .crimsonGold, artworkMonogram: "繁花", coverURL: nil),
        MediaCard(id: "tv-3", source: .tvbox, title: "奥本海默 IMAX 蓝光版", subtitle: "中英特效字幕 · 4K SDR", author: "克里斯托弗·诺兰", authorId: "u-tv3", aspect: .poster, badge: "IMAX", categoryTag: "传记", score: "8.9", durationSec: 10800, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "410", publishedText: "NAS 网盘", artworkMood: .obsidianEmber, artworkMonogram: "IMAX", coverURL: nil),
        MediaCard(id: "tv-4", source: .tvbox, title: "苍鹭与少年", subtitle: "日语原声 / 国配 · 内嵌简繁字幕", author: "宫崎骏", authorId: "u-tv4", aspect: .poster, badge: "蓝光原盘", categoryTag: "动画", score: "8.2", durationSec: 7440, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "288", publishedText: "摸鱼源", artworkMood: .slateCobalt, artworkMonogram: "苍鹭", coverURL: nil),
    ]

    private lazy var dongpianCards: [MediaCard] = [
        MediaCard(id: "dp-1", source: .dongpian, title: "三体 周年纪念版", subtitle: "秒开切线 · 毫秒级全量弹幕 · 全30集", author: "杨磊", authorId: "u-dp1", aspect: .poster, badge: "插件 4K", categoryTag: "科幻", score: "8.7", durationSec: 2700, progressSec: 0, episode: 1, totalEpisodes: 30, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "9200", publishedText: "懂片帝", artworkMood: .indigoMist, artworkMonogram: "三体", coverURL: nil),
        MediaCard(id: "dp-2", source: .dongpian, title: "漫长的季节", subtitle: "全12集 · 4K 高清修复", author: "辛爽", authorId: "u-dp2", aspect: .poster, badge: "9.4 高分", categoryTag: "悬疑", score: "9.4", durationSec: 3900, progressSec: 0, episode: 1, totalEpisodes: 12, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "1.4万", publishedText: "懂片帝", artworkMood: .warmOchre, artworkMonogram: "季节", coverURL: nil),
        MediaCard(id: "dp-3", source: .dongpian, title: "芙莉莲：葬送的芙莉莲", subtitle: "全28集 · 日语原声 + 弹幕同步", author: "斋藤圭一郎", authorId: "u-dp3", aspect: .poster, badge: "全28集", categoryTag: "动漫", score: "9.5", durationSec: 1440, progressSec: 0, episode: 1, totalEpisodes: 28, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "", commentCountText: "2.1万", publishedText: "懂片帝", artworkMood: .forestJade, artworkMonogram: "旅途", coverURL: nil),
    ]

    private lazy var liveCards: [MediaCard] = [
        MediaCard(id: "lv-1", source: .live, title: "LPL 季后赛蓝光直连 · 无延迟无广告主视角", subtitle: "虎牙 · 英雄联盟官方赛事", author: "英雄联盟赛事", authorId: "u-lv1", aspect: .landscape, badge: "LIVE", categoryTag: "虎牙", score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: true, isVertical: false, viewerCountText: "48.2万", likeCountText: "9.1万", commentCountText: "实时弹幕", publishedText: "虎牙 1080P60", artworkMood: .forestJade, artworkMonogram: "虎牙", coverURL: nil),
        MediaCard(id: "lv-2", source: .live, title: "深夜古典吉他与黑胶点歌台 · 无损 320K 音质", subtitle: "B站 · 音乐电台", author: "木吉他老周", authorId: "u-lv2", aspect: .landscape, badge: "LIVE", categoryTag: "B站", score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: true, isVertical: false, viewerCountText: "3.6万", likeCountText: "1.2万", commentCountText: "实时弹幕", publishedText: "B站 原画", artworkMood: .coralRose, artworkMonogram: "B站", coverURL: nil),
        MediaCard(id: "lv-3", source: .live, title: "CS2 Major 决赛中文解说 · 60帧原生流畅", subtitle: "斗鱼 · 电竞主场", author: "玩机器Machine", authorId: "u-lv3", aspect: .landscape, badge: "LIVE", categoryTag: "斗鱼", score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: true, isVertical: false, viewerCountText: "21.9万", likeCountText: "4.5万", commentCountText: "实时弹幕", publishedText: "斗鱼 蓝光8M", artworkMood: .obsidianEmber, artworkMonogram: "斗鱼", coverURL: nil),
        MediaCard(id: "lv-4", source: .live, title: "川藏线 318 自驾实时路况 · 雪山日落第一视角", subtitle: "抖音 · 户外慢直播", author: "行者阿川", authorId: "u-lv4", aspect: .landscape, badge: "LIVE", categoryTag: "抖音", score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: true, isVertical: false, viewerCountText: "8.4万", likeCountText: "2.3万", commentCountText: "实时弹幕", publishedText: "抖音 高清", artworkMood: .slateCobalt, artworkMonogram: "抖音", coverURL: nil),
    ]

    private lazy var fanqieBooks: [MediaCard] = [
        MediaCard(id: "fq-1", source: .fanqie, title: "我只是个开乐坊的，真没想过造反", subtitle: "历史脑洞 · 已读至第 18 章 · 142万字", author: "青衫折扇", authorId: "u-fq1", aspect: .poster, badge: "连载中", categoryTag: "历史架空", score: "9.3", durationSec: 100, progressSec: 28, episode: 18, totalEpisodes: 420, isLive: false, isVertical: false, viewerCountText: "28.4万在读", likeCountText: "9.3分", commentCountText: "3.4万书评", publishedText: "原著同步", artworkMood: .crimsonGold, artworkMonogram: "乐坊", coverURL: nil),
        MediaCard(id: "fq-2", source: .fanqie, title: "十日终焉", subtitle: "悬疑脑洞 · 无限流群像 · 完结 320万字", author: "杀虫队队员", authorId: "u-fq2", aspect: .poster, badge: "已完结", categoryTag: "悬疑推理", score: "9.8", durationSec: 100, progressSec: 64, episode: 214, totalEpisodes: 680, isLive: false, isVertical: false, viewerCountText: "112万在读", likeCountText: "9.8分", commentCountText: "18万书评", publishedText: "巅峰榜 #1", artworkMood: .inkPorcelain, artworkMonogram: "十日", coverURL: nil),
        MediaCard(id: "fq-3", source: .fanqie, title: "我在精神病院学斩神", subtitle: "都市高武 · 热血群像 · 已完结", author: "三九音域", authorId: "u-fq3", aspect: .poster, badge: "已完结", categoryTag: "都市高武", score: "9.7", durationSec: 100, progressSec: 12, episode: 42, totalEpisodes: 960, isLive: false, isVertical: false, viewerCountText: "84万在读", likeCountText: "9.7分", commentCountText: "12万书评", publishedText: "口碑神作", artworkMood: .midnightCyan, artworkMonogram: "斩神", coverURL: nil),
        MediaCard(id: "fq-4", source: .fanqie, title: "长安古建筑图考笔记", subtitle: "轻考据 · 盛唐日常 · 86万字", author: "墨斗先生", authorId: "u-fq4", aspect: .poster, badge: "连载中", categoryTag: "人文历史", score: "9.1", durationSec: 100, progressSec: 0, episode: 1, totalEpisodes: 260, isLive: false, isVertical: false, viewerCountText: "14万在读", likeCountText: "9.1分", commentCountText: "4820书评", publishedText: "免费直读", artworkMood: .warmOchre, artworkMonogram: "长安", coverURL: nil),
    ]

    private lazy var ximalayaTracks: [MediaCard] = [
        MediaCard(id: "xm-1", source: .ximalaya, title: "长安十二时辰 · 盛唐历史深度精讲", subtitle: "共 48 讲 · 支持逐字文稿与后台续播", author: "声音博物志", authorId: "u-xm1", aspect: .square, badge: "有声书", categoryTag: "历史", score: "9.5", durationSec: 1450, progressSec: 520, episode: 4, totalEpisodes: 48, isLive: false, isVertical: false, viewerCountText: "1840万收听", likeCountText: "9.5分", commentCountText: "1.1万", publishedText: "nyx 同步", artworkMood: .obsidianEmber, artworkMonogram: "长安", coverURL: nil),
        MediaCard(id: "xm-2", source: .ximalaya, title: "科技早知道 · 软件工程与 AI 架构圆桌", subtitle: "双周更播客 · 含章节时间轴", author: "声动活泼", authorId: "u-xm2", aspect: .square, badge: "播客", categoryTag: "科技", score: "9.4", durationSec: 2820, progressSec: 0, episode: 1, totalEpisodes: 186, isLive: false, isVertical: false, viewerCountText: "960万收听", likeCountText: "9.4分", commentCountText: "4320", publishedText: "最新一期", artworkMood: .slateCobalt, artworkMonogram: "播客", coverURL: nil),
        MediaCard(id: "xm-3", source: .ximalaya, title: "三体全集多人有声剧 · 杜比全景声", subtitle: "729 声工场演播 · 全 120 集", author: "729声工场", authorId: "u-xm3", aspect: .square, badge: "有声剧", categoryTag: "科幻", score: "9.8", durationSec: 1680, progressSec: 940, episode: 16, totalEpisodes: 120, isLive: false, isVertical: false, viewerCountText: "5200万收听", likeCountText: "9.8分", commentCountText: "6.4万", publishedText: "经典必听", artworkMood: .violetNoir, artworkMonogram: "三体", coverURL: nil),
        MediaCard(id: "xm-4", source: .ximalaya, title: "北欧雨林与壁炉白噪音 · 助眠专辑", subtitle: "无损循环 · 适配定时关闭", author: "静谧声场", authorId: "u-xm4", aspect: .square, badge: "助眠", categoryTag: "环境音", score: "9.2", durationSec: 3600, progressSec: 0, episode: 1, totalEpisodes: 24, isLive: false, isVertical: false, viewerCountText: "320万收听", likeCountText: "9.2分", commentCountText: "1890", publishedText: "高品音质", artworkMood: .forestJade, artworkMonogram: "静谧", coverURL: nil),
    ]

    private func makeEpisodes(count: Int, current: Int, prefix: String, suffix: String) -> [EpisodeItem] {
        (0..<count).map { idx in
            EpisodeItem(
                index: idx,
                id: "ep-\(idx)",
                title: "\(prefix)\(idx + 1)\(suffix)",
                durationSec: 150 + (idx % 6) * 45,
                isCurrent: idx == current,
                badge: idx == count - 1 ? "新" : ""
            )
        }
    }

    private func makeBookChapters(count: Int, current: Int) -> [EpisodeItem] {
        let names = ["雨夜乐坊的旧契约", "瓷灯初亮", "西市账本风波", "青铜匣残谱", "朱雀大街", "三更密谈"]
        return (0..<count).map { idx in
            EpisodeItem(
                index: idx,
                id: "ch-\(idx)",
                title: "第\(idx + 1)章 \(names[idx % names.count])",
                durationSec: 0,
                isCurrent: idx == current,
                badge: ""
            )
        }
    }

    private func descriptionText(for card: MediaCard) -> String {
        switch card.source {
        case .hongguo:
            return "现代青年楚玄意外穿越大乾王朝，接手一家负债累累的乐坊，以匠心器乐与奇巧编排重塑京城风尚。剧情紧凑反转不断，原生硬件解码直出高码率画质，播完自动衔接下一集。"
        case .fanqie:
            return "免费直读无广告，支持暖纸、护眼与 OLED 纯黑三种纸面主题，段评与云书架阅读进度跨端自动同步，并支持后台听书与自定义自动滚动速度。"
        case .ximalaya:
            return "高清人声演绎与逐字文稿同步呈现，切去浏览视频或阅读小说时底部悬浮迷你条后台常驻，随时一键呼出全屏播放页。"
        default:
            return "\(card.subtitle)。支持高帧率硬解、分段弹幕与中英双语字幕，观看进度与收藏状态与桌面端及客厅伴侣自动同步。"
        }
    }

    private func tagsFor(card: MediaCard) -> [String] {
        var out: [String] = []
        if !card.categoryTag.isEmpty { out.append(card.categoryTag) }
        if !card.badge.isEmpty { out.append(card.badge) }
        out.append(card.source.label)
        return out
    }

    func douyinShareFriends() -> [DouyinShareFriendItem] {
        [
            DouyinShareFriendItem(id: "sec-demo-1", uid: "1001", name: "阿明", nickname: "小明同学", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .crimsonGold),
            DouyinShareFriendItem(id: "sec-demo-2", uid: "1002", name: "林知夏", nickname: "知夏", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .forestJade),
            DouyinShareFriendItem(id: "558899", uid: "", name: "周末约饭群", nickname: "", avatarURL: nil, rawAvatarURL: "", isGroup: true, artworkMood: .warmOchre),
            DouyinShareFriendItem(id: "sec-demo-3", uid: "1003", name: "周远山", nickname: "远山摄影", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .slateCobalt),
            DouyinShareFriendItem(id: "sec-demo-4", uid: "1004", name: "小橘子", nickname: "橘子汽水", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .coralRose),
            DouyinShareFriendItem(id: "sec-demo-5", uid: "1005", name: "陈屿", nickname: "陈屿Studio", avatarURL: nil, rawAvatarURL: "", isGroup: false, artworkMood: .midnightCyan),
        ]
    }
}
