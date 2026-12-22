# PROGRESS

## PR 自动检查恢复可用（2026-12-22）

- **播放进度可能倒退**：每次上报各开一个协程，旧进度可能后写入。现在同一模式的上报按顺序执行（`internal/core/server.go` `reportInOrder`，入口是 `POST /api/v1/play/progress`）。
- **宽字体下的布局**：Linux 英文界面里，红果刷剧的「追剧」被挤出画面，现在放不下就分两行（`hgStageTopOverlay`）；直播顶栏和侧栏的「弹出副窗」会收缩并省略。抖音「画面」菜单开着时不再弹缩放提示，提示条会盖住菜单、吃掉点击（`setVideoZoom`）。
- **测试内存从 20.9 GB（4 核 Linux）降到 4.6 GB（macOS）**：四张按 `*app` 存的全局表改成了 `app` 的字段，`TestUnusedAppIsFreed` 防止再出现。属于某个 `app` 的状态不要放进包级 map。
- 测试里后台写盘会写完再返回（`diskWritesWait`），不再和删除临时目录撞上。安卓的 Robolectric 依赖有缓存。
- 已知局限：安卓单测偶尔会卡满 60 秒，原因未查明。2026-12-22 本机全量跑，`PluginMarketTest` 的两个电视用例卡过一次，之后连续 9 遍没有再现；CI 上 `touchSearchRetainsCursorAndCardsAcrossVerification[28]` 也在 20 秒上限时超时过一次，不确定是不是同一个原因。`awaitMain` 超时时会报出当时屏幕上的文字，下次先看它：没有弹窗就是点击没点中，停在「正在加载」就是请求没有回音。

## MyXHS 评论滚到底自动加载下一页（2026-12-17）

- 笔记页的评论不用再点「展开更多评论」：滚到底部附近会自动加载下一页，和网页一样。用的是瀑布流同一套 `autoPager`（底部进入视口 300ms 后请求，空页连续几次就停）。按钮还保留，加载失败或停下来时可以手动点（`pluginNoteComments`，`pluginComments.auto`）。楼中楼的「展开 N 条回复」还是手动点，网页也是这样。测试 `TestWaterfallNoteCommentsLoadAsTheyScroll`：三页评论只靠滚动就全部加载完；去掉这个改动就失败。

## MyXHS 再点一次「发现」或当前频道 tab 会刷新（2026-12-17）

- 侧栏的频道（发现、视频、我）已经选中时再点一次，或者顶部已选中的 tab（推荐、穿搭…）再点一次，会从第一页重新加载（推荐流会换一批），并回到顶部（`pluginWaterfallSelect` → `pluginWaterfallRefresh`）。和其他模式的侧栏一样：点已选中的项就是刷新。测试 `TestWaterfallPressedAgainRefreshes`（去掉这个改动就失败）。

## MyXHS 返回不再重新加载封面；标题表情和话题；别人的主页、@、话题可点（2026-12-17）

- **返回时封面重新加载**：插件的图片缓存用的是默认上限（48 张、12MB 解码后像素）。一屏瀑布流就有 20 多张封面（每张约 1.2MB）加 20 多个头像，打开笔记时的大图（最多约 8MB）一进来，封面就全被挤掉，返回后只能一张张重新加载。和 B 站 #349 是同一个问题。现在 waterfall 插件的上限改成 240 张、64MB（`pluginWaterfallPictureKeep/Budget`，`initImages`）。卡片上的头像和笔记页的头像共用一个缓存键（`@cmav:`，96），不再下载两次。测试 `TestWaterfallKeepsCoversAcrossANote`：24 张真实 JPEG 封面，打开笔记再返回，封面一张不少、没有一张被重新下载；改回默认上限时，12 张只剩 3 张。
- **文字排版**（`pluginNoteText`，`plugin_people.go`）：标题、正文、评论、回复、瀑布流卡片标题都改用它。`[xxR]` 表情显示成图片，`#话题[话题]#` 显示成蓝色 `#话题`，`@昵称` 是蓝色链接。点话题按话题名搜索，点 @ 打开那个人的主页。卡片标题里的话题和 @ 只上色，不能点（点卡片就是打开笔记）。写法照 B 站评论：在 RichText 里内嵌 `ui.Link`。
- **别人的主页**：笔记页作者（头像和昵称）、评论和回复的作者（头像和昵称）、瀑布流卡片上的作者都可以点，点开的页面压在当前页上面，返回会回到原来的页面。主页头部用插件新钩子 `userProfile`（契约 `plugin.Profiler`），接口是网页同款 `user/otherinfo`：头像、昵称、小红书号、IP 属地、简介、关注、粉丝、获赞与收藏，还有「关注」按钮（`Interact("user:<id>:<token>", follow)`，不是自己时才显示）。下面是 TA 的笔记瀑布流，用 `BrowseCatalog` 的 list `user:<id>:<xsec_token>`，接口是 `user_posted`（`xsec_source=pc_note`），按 cursor 翻页。
- **契约**：`CatalogCard.AuthorID/AuthorToken`；`NoteSocial.AuthorToken/AtUsers`；`CommentItem.AuthorID/AuthorToken/AtUsers`；`NoteUser`、`UserList()`、`UserProfile`、`Profiler`。`clone.go` 已覆盖这些新字段。xhs 插件从笔记 `at_user_list`、评论 `at_users` 和 `user_info` 里取 `user_id` 和 `xsec_token`（字段名是线上实测的）。
- **测试**：`TestXHSPeoplePages`（作者、@、评论作者的 id 和 token；otherinfo 的解析；user_posted 带 token 翻两页；从主页关注时请求的是那个用户）、`TestWaterfallPeopleAndLinks`（标题里的表情和话题；点 @、作者、卡片作者都打开对应主页，头部和笔记都对，返回回到笔记；点话题会搜索）。开发版里看到话题显示成蓝色；开发版窗口当时主人在用，所以没有点进主页截图。

## MyWXRead：分类页里搜索、继续阅读封面和条数（2026-12-17）

- 分类页里搜索返回分类的书：书单页和搜索页是同一种页（`pluginPageSearch`），在书单页搜索时沿用这一页只改了 `query`，`list` 还在，而 `list` 优先。现在书单页上的搜索另开一页，返回键回到分类（`pluginSearchFor`）；扫码登录后重建页面也带上 `list`。
- 继续阅读没封面：记录的书名、封面取自打开它的卡片，没封面的记录点开后写出的新记录还是没封面，一直循环。现在卡片缺书名或封面时，打开前先取一次书籍详情（`pluginOpenReaderWork`）。
- 继续阅读只有几本：插件自己的阅读记录（`weread-history.json`）是 a2d30db7 才开始写的。v0.3.21 读过的书只在 MyFanqie 的进度库里（`fanqie-shelf.json`，外部来源），不进继续阅读。首页加载后每次启动补一遍（`pluginFillReading`）：进度库里有、记录里没有的书补进来，缺书名或封面的从详情补上。
- 云端：`/web/shelf/sync` 只有书架上的书，这个账号的网页书架本身也只有 1 本；`/web/readdata/*`、`/web/mine/readbook` 是 404，App 接口 `i.weread.qq.com/mine/readbook` 不认网页会话（401 登录超时）。网页版目前拿不到书架以外的阅读记录列表。
- 验证：`TestReaderPluginHomeAndQRSignIn`（分类页搜索、返回）、`TestReaderPluginReadingTilesComplete`（旧进度补进来、无封面记录补全、无封面卡片打开后记录带封面），这四处逐一改回旧代码都会让测试失败。开发数据副本离屏加载首页：继续阅读从 3 本变成 14 本，全部带书名和封面地址。


## MyXHS 视频笔记的滚轮也切笔记，Alt+滚轮调音量；鼠标侧键返回（2026-12-17）

- **大图显示不出来**：桌面端解码图片有上限，16M 像素（`maxPicturePixels`，`internal/app/images.go:218`）。小红书原图可以到 4080×4400（约 1800 万像素），超了就显示「图片没载入」。插件统一用 `ciImageURL` 拼 ci 链接，加上 `imageView2/2/w/2560/h/2560`，长边最多 2560，小图不放大；实测《巴菲特遗嘱里还免除了牌友的债务》这张从 1.1MB 降到 0.54MB，能正常解码。笔记图和评论图都走这里。
- **侧键实测**：在开发版窗口上用 CGEvent 发一次标准后退键（buttonNumber 3），笔记页能回到列表。主人反馈侧键没反应，当时是远程控制这台 Mac：用事件监听在 90 秒里只录到键盘事件，没有任何鼠标侧键事件，说明远程工具没把侧键转发过来，App 根本没收到。
- 修了 `TestWaterfallNotePageAndInteract` 的一处竞态：表情是异步加载的，测试没等加载完就去检查。
- 之前视频笔记上滚轮调音量，图文笔记上滚轮切换笔记，两边不一致。现在 waterfall 插件的视频笔记（非全屏时）也用 `pluginNoteWheel` 切上一篇/下一篇，按住 Alt 再滚才调音量（和红果 `hgWheelVolume` 的 Alt 习惯一致）。入口在 `pluginStage` 的画面输入。全屏时保持原样，滚轮仍调音量。
- 鼠标侧键（后退）本来就走 `a.escape` → `pluginEscape` → `pluginPopFor`（#33）。这次在测试里给图文笔记和视频笔记都按了一下，确认能回到列表。
- 测试：`TestWaterfallVideoNoteWheelAndMouseBack`（滚轮切到下一篇且音量不变、Alt+滚轮改音量、侧键返回；去掉修复时卡在「滚轮切下一篇」，音量被调到 0%）、`TestWaterfallNoteStepsThroughItsList` 加了侧键。开发版窗口在台前调度条里，点击发不进去，没在真窗口上滚过，也没按过实体侧键。

## MyXHS 表情显示成图片、评论图片点开看大图（2026-12-17）

- 表情：插件新钩子 `emojis()`（契约 `plugin.Emojier`），读网页同款 `GET /api/im/redmoji/detail`，取 `data.emoji.tabs[].collection[].emoji[]` 的 `image_name → image`。访客也能拿到，实测 166 个，名字形如 `[微笑R]`；结果在 kv 里缓存一天。桌面端打开笔记时请求一次，存在 `p.wf.emojis`（失败的话下一篇再请求）。笔记正文、评论和回复都用 `pluginNoteText` 排版：表情名换成 1.25 倍字高的内嵌图（复用 B 站评论的 `emojiPics` / `DrawObjects`），话题照旧是蓝色。不在表里的方括号保持原样。开发版实测评论里的表情能显示成图片。
- 评论图片：`pluginNoteCommentPics`，一张时 140 见方，多张时 96 见方，点击用 App 现有的图片查看器（`openPicViewer`，能缩放、复制、保存）打开大图。
- 测试：`TestXHSNoteSocialAndInteract`（表情表的解析，第二次请求走缓存，只请求一次接口）、`TestWaterfallNotePageAndInteract`（表情已加载，点评论图片打开查看器）。

## MyXHS 视频笔记黑屏、翻帖子更顺手（2026-12-17）

- **视频黑屏**：原生播放器把画面画在窗口底层，舞台上面那一块必须是透明的（`nativeSurface.background` 留出的洞）。笔记卡片原来铺了 `pal.raised` 底色，左侧又铺了黑底，把画面盖住了，只剩进度在走。现在卡片本身不画底色，只给右侧面板和图文笔记的左侧画底色（`pluginNoteLayout`）。开发版实测视频能出画面（H264 720p）。
- **翻帖子**：笔记左上角有 ✕，点卡片外面也会返回，Esc 原来就能返回。右上角有 ︿/﹀，↑/↓ 键也行，在打开这篇时所在的列表里切到上一篇或下一篇，后来翻页加载的也算在内（`pluginWaterfall.seq`，`pluginNoteStep` 会替换当前页，所以返回还是回到列表）。在图文笔记上滚滚轮也能切换：滚一格，或者触控板划过 80 点就切一篇，惯性滚动不算，切完 450ms 内不再切（`pluginNoteWheel`）。视频上的滚轮还是调音量，和其他播放器一样。
- 测试：`TestWaterfallNoteStepsThroughItsList`（↓、上一篇、✕）。

## MyXHS 侧栏换回悬浮栏、回复直接显示、海外图片 404（2026-12-17）

- 侧栏：按主人的意见换回和其他模式一样的悬浮栏（`pluginDock` 列出插件频道），删掉了常驻宽侧栏 `pluginWaterfallSidebar`。页面左边距回到 `a.pageLeft()`。
- 评论：和网页一样，一级评论下面直接列出接口带回来的前几条回复（`sub_comments`），还有更多时才在下面靠左显示「展开 N 条回复」。契约新增 `CommentItem.Replies / ReplyCursor / ReplyHasMore`；桌面端在 `pluginNoteReplies` 里用它们作为回复列表的起点，继续展开时从 `ReplyCursor` 接着翻。评论里的回复图标改成描边，不再是黑色实心。
- 图片打不开：根子在 `imageTraceToken`。存在海外节点的图，路径里多一段区域（`oss-sg/notes_pre_post/…`），重建 `ci.xiaohongshu.com` 链接时把这一段丢了，结果 404。现在保留区域段；实测补上区域段返回 200 image/jpeg（`TestXHSNoteSocialAndInteract` 断言了重建结果）。

## MyWXRead 生僻字图片排在句子里，不再当插图（2026-12-17）

- 用户报《平凡的世界》第一章出现半页大的「塄」。原文是 `山乡圪<img class="s-pic" … data-w="175px" data-ratio="1.143"/>，谁没在…`：书里没有字形的生僻字用图代替，网页按字号排在行内。上次的插图解析把文字段里的图也拎成了单独的插图段（宽 175px 过了 60px 的小图门槛），句子里反而少了这个字。
- 插件（`chapter.ts` `xhtmlContent`）：文字段里的图原地留 U+FFFC，`images` 记 `inline: true`；脚注角标（note 类、相对路径）连占位符一起去掉；只有图没有字的段落照旧当插图。进度定位的探针取占位符前面的字。
- 桌面（`prepareChapter`）把 U+FFFC 换成同为 3 字节的全角空格并记下位置 `rd.inlineAt`；`fqReaderInlinePictures` 用 `ShapeText` + `CaretAt(…, TextDownstream)` 求出那个空格的位置，把图按一个字宽、按比例的高度（最多 1.3 个字高）叠上去。单页用段落外包盒子上一帧的宽度排版，双页用 `layout.textW` 并只画落在本页切片里的。核心层给 TV/手机的正文去掉占位符（它们不画图）。
- 验证：`TestWeReadWireDecryptsEncryptedFragments`（s-pic 留在句子里且标 inline）、`TestWeReadCryptoGoldens`（脚注角标仍去掉）、`TestReaderPluginInlineGlyph`（单页/双页：句子显示一个字宽空位、不产生插图段、段高是一行）。真实账号离屏渲染该章：大图消失，「圪塄」在句中；用真实「塄」字图片渲染确认大小与正文一致。开发数据里 11 本书的微信读书章节缓存移到临时目录（旧格式）。
- 市场版 0.2.0 不跟进这次改动：v0.3.21 不认识 U+FFFC，会把它显示成方框。
- **会话续期修好（见下一节）**。

## MyWXRead 登录 1.5 小时后掉线：续期参数照网页版（2026-12-17）

- 现象：`wr_skey` 过期后插件续期失败，`/web/login/renewal` 回 `-2013 鉴权失败` 并下发清空 `wr_vid/wr_skey/wr_rt/wr_pf` 的 Set-Cookie，宿主照存，等于登出。
- 根因（读网页阅读器 `app.js` 的续期代码 + 真实账号实测）：`ql` 应是 `wr_ql` Cookie 是否为 `"1"`，插件写死 `true`（该账号 `wr_ql=0`）；网页版把 `-12013「继续购买需跳转到微信重新登录」`在非购买页当作续上了，这个回包同时带新的 `wr_vid/wr_skey/wr_pf/wr_rt`，插件把它当失败。另外网页对 `-2010` 也续期。扫码流程本身没问题：新版网页（nuxt）扫码后同样只写 `wr_vid/wr_skey`，不调 `weblogin`（之前的猜测不对）。
- 修复：`renewSession`（`weread/api.ts`）按 `wr_ql` 发 `ql`，`succ === 1` 或 `-12013` 都算续上；接口与正文碎片遇 `-2012/-2010` 都续期重试一次。
- 验证：`TestWeReadResumeAndProgressUpload` 的续期桩照真实服务端行为（`ql` 不对回 -2013 并清 Cookie，对了回 -12013 带新 Cookie）；把 `ql` 改回写死 `true` 时该测试失败。真实账号：开发数据里已过期会话的副本经插件读《平凡的世界》第一章，自动续期（`wr_skey` 换新、`wr_rt` 不变）并读到正文。

## MyXHS 照网页版：5 列、宽侧栏、大搜索框、笔记详情页，点赞/收藏/关注（2026-12-17）

- 瀑布流：最小列宽 250，最多 5 列（`plugin_waterfall.go`），窗口铺满时和网页一样是 5 列。
- 侧栏：waterfall 插件不再用浮动的 dock，改成常驻的 200 宽侧栏（`pluginWaterfallSidebar`，入口 `pluginView`），有 发现 / 视频 / 我 / 历史，未登录时底部是红色「登录」。页面左边距统一走 `pluginContentLeft`。
- 搜索框：44 高的长条圆角，最宽 600，在笔记区上方居中（`pluginWaterfallSearchField`，`pluginTopBar`）。
- 笔记详情（`plugin_note.go`）：图文（`pluginGalleryView`）和视频（`pluginPlayerView`，非全屏时）都走 `pluginNoteLayout`。左边是图片或视频；右边依次是作者头像、昵称和「关注」，标题，正文（`#xx[话题]#` 显示成蓝色 #xx），日期和地点，「共 N 条评论」，评论按网页样式排（头像 36、♡ 数、💬 回复数、回复缩进、「展开 N 条回复」）；底部是「说点什么…」（点开是输入框加发送和取消）和 ♡ ☆ 💬 计数。
- 契约：`WorkDetail.Social`（`NoteSocial`：作者、时间、地点、话题、各项计数、自己是否点赞/收藏/关注），`clone.go` 已覆盖。新能力 `interact`、钩子 `interact(workID, action, on)` 对应 `plugin.Interactor`。xhs 用的接口是 `note/like|dislike {note_oid}`、`note/collect {note_id}`、`note/uncollect {note_ids}`、`user/follow|unfollow {target_user_id}`，写法照开源 xhs 客户端，**还没在真账号上按过**。界面先变，失败就退回并显示错误；未登录点击会打开扫码登录。
- 测试：`TestXHSNoteSocialAndInteract`（详情的 social 字段、未登录不能点赞、六个接口的路径和参数）、`TestWaterfallNotePageAndInteract`（详情页内容、话题不显示原始标记、未登录点赞打开登录、登录后关注 / 赞 / 收藏，计数 +1）。
- 开发版实测（已登录）：5 列、图文详情布局正常。（宽侧栏后来换回悬浮栏；图片打不开的原因见上一条。）
- 还没做：侧栏的 通知 / 消息 / 直播，需要先在网页上登录后抓接口。

## MyWXRead 阅读进度与网页/App 双向同步（2026-12-17）

- **打开书谁新用谁**：插件 `readChapter("")` 带回云端记录的时间（`/web/book/getProgress` 的 `updateTime` → 契约 `ChapterContent.ProgressAt`）。`pluginRecordNewer`（`internal/app/plugin_reader.go`）比较它和本机记录（`fq.LocalReadTime`）：云端晚 1 分钟以上就从云端位置打开，同一章也一样（原来同一章一律用本机位置，手机上往后读的部分接不上）；1 分钟的余量是本 App 自己的上报，它比本机保存晚几秒到。云端胜出时显式传段落号（原来传 -1 会回到本机那章的旧位置）。
- **边读边传**：复用番茄阅读器的停留上报（`fqProgressUploadCurrent`，翻页后停 25 秒上报一次），外部书源走 `pluginUploadReadProgress`；`fqReaderCheckpoint` 也走同一个函数（换章、退出照旧上报）。
- **继续阅读并入云端**：契约卡片加 `ReadAt`（登录用户在任一端最后读它的时间）。插件书架卡片里在读的书带上 `/web/shelf/sync` 的 `updateTime`；`pluginReadingSection` 把本机记录和首页里带 `ReadAt` 的卡片合并，同一本书取更晚的那条，按时间倒序。
- 触发入口：打开书 → `pluginOpenReaderWork`；阅读中翻页停留 → `fqReaderView` 的 idle 检查 → `fqProgressUploadCurrent`；首页 → `pluginHomeView` → `pluginReadingSection`。
- 验证：`TestReaderPluginOpensAtTheLaterReading`（手机上更晚读过 → 云端位置；本 App 自己 20 秒前的上报 → 本机位置；本机更晚 → 本机位置）、`TestReaderPluginUploadsWhileReading`、`TestReaderPluginReadingSection`、`TestWeReadResumeAndProgressUpload`（ProgressAt）、`TestWeReadShelfSection`（ReadAt）。真实账号确认 `getProgress` 返回 `updateTime`。
- 已知局限：不在书架、只在网页/App 读过的书，微信读书没有接口能查到，进不了「继续阅读」（打开时仍会续读到云端位置）；同步只在打开书时拉一次，阅读中不轮询别的设备。

## MyXHS 桌面端对标 xiaohongshu.com：侧栏频道、顶部频道 tab、瀑布流笔记卡；访客不再当已登录（2026-12-17）

- **侧栏**：manifest 新增 `"layout": "waterfall"`（`plugin.LayoutWaterfall`）。这类插件的侧栏直接列插件自己的频道（`Channels()`），不再写死「推荐 / 影视库」：历史、发现、视频，登录后多一个「我」。入口 `pluginDock`（`internal/app/plugin_ui.go`）→ `pluginWaterfallSelect`；登录状态变了会重新读频道（`pluginWaterfallEnsure`）。
- **发现页**：顶部一排频道 tab，照网页 `__INITIAL_STATE__.feed.channels`（ego lite 抓的）：推荐 穿搭 美食 彩妆 影视 职场 情感 家居 游戏 旅行 健身。网页 tab 里的「视频」放在侧栏（`homefeed.video_v3`）。去掉了「小红书推荐 / 热播影视精选」这种影视站的标题。tab 是频道的第一个 filter，`BrowseCatalog{Kind: 频道 id, Filters: {key: tab}}`。
- **瀑布流**（`internal/app/plugin_waterfall.go`）：封面按原图宽高比（限制在 3:4 到 4:3，和网页一样），卡片进当前最短的一列；卡片是标题最多两行、头像加昵称、♡ 点赞数，视频右上角 ▶，不再出现两遍「图文」角标。搜索结果也用同样的瀑布流。契约新增 `CatalogCard.PosterAspect`、`AvatarURL`。`clone.go` 的卡片复制改成先整体拷贝再分离字符串，新字段不会再被漏掉（之前 `FeedSection.More` 被漏过一次）。
- **「视频」**：请求网页的 `homefeed.video_v3`。开发版里访客拿到的是空列表（没有报错）。这时改从推荐流里挑视频笔记，后面几页也接着翻推荐流（`videoFeedPage`，`TestXHSVideoChannelFallsBackToRecommendVideos`）。`video_v3` 对登录用户返回什么还没验证：当时连续探测触发了 IP 风控，推荐流也开始要人机验证，就停了。
- **「我」**：笔记 / 收藏 / 点赞，接口是 `user_posted`、`note/collect/page`、`note/like/page`，按 cursor 翻页（cursor 按页码存 kv）。**还没用真账号验证**，开发版没登录小红书；返回结构照 `user_posted`（`notes` / `cursor` / `has_more`）写的。
- **访客误判成已登录（老 bug）**：访客激活也会发 `web_session`，`user/me` 对访客返回 `{guest:true, user_id}`（线上实测），原来照样算已登录，右上角显示「已导入会话」。现在 guest 算未登录并标 `is_guest`；风控挡住 `user/me` 时，只有以前真登录过（kv 里有 user_id）才继续算登录。
- 访客翻页撞到人机验证时，底部显示「登录后继续浏览更多笔记」和「登录」按钮，不再出现红色 Error。
- **开发版 CLI 修复**：`MYGO_DEV=1 mydouyin-dev plugin install` 以前装进了正式版的插件目录（registry 在定 profile 路径之前就打开了）。现在 `main.go` 先调 `app.InitRuntimePaths()` 再跑 CLI，`RunCLI` 本身不改进程级路径。第一版把这一步放进了 `RunCLI`，结果 `TestRunCLI` 把 mygo 的 WebKit 目录改到别处，后面的 companion 测试在 `Cookies.List` 上卡死，所以改成放在 main 里（`TestDevBuildCLIInstallsIntoDevProfile`）。
- 验证：`TestXHSChannelsAndMyNotes`（访客 / 登录的频道、我的收藏按 cursor 翻页、封面比例、头像、1.2万 解析；去掉 guest 修复时这个测试失败）、`TestXHSExploreChannelFollowsCategoryAndCursor`、`TestWaterfallPluginSidebarTabsAndNotes`（侧栏频道、tab、封面高度不同、访客第 2 页提示登录、美食 tab、视频、登录后出现「我」）。开发版实测发现页、翻页和访客状态都正常。
## MyWXRead 首页「继续阅读」与「我的书架」分开 + 阅读器书评（2026-12-17）

- **继续阅读**：微信读书没有阅读记录接口（`/web/shelf/sync` 只给书架上的书的进度），没加书架的书只有本机知道。复用插件自带、由宿主持久化的观看历史 `p.hist`（`<id>-history.json`）：读书时记 hub 历史的同一处（`fqRecordHubProgress`，`internal/app/fq_hg_link.go`）同时写一条（书名、封面、作者、读到的章节）；阅读类插件首页用阅读首页的小横卡画成「继续阅读」（`pluginReadingSection`，`internal/app/plugin_reader_home.go`；`pluginHomeView` 原来对阅读类插件隐藏这份历史）。点卡片照常从阅读器自己的记录续读。插件 kv 只在内存里，不能拿来存。
- **我的书架**：插件首页的书架分区改名「我的书架」（id `shelf`），在读的排前面带「已读 N%」，「查看全部」打开整个书架。
- **书评**：插件加 `comments` 能力，`/web/review/list`（`listType=3` 按时间倒序；`maxIdx` 是偏移，接口回前 `maxIdx+count` 条，`hasMore` 恒为 0，所以按偏移切页，每页 20 条），评分显示为「推荐/一般/不行 · 日期」。阅读器的「评论」按钮对有评论能力的阅读类插件重新显示，打开的评论窗标题「书评」，内容复用插件评论面板 `pluginCommentsSection`（加了 title 参数，阅读器里不重复标题）。
- 触发入口：桌面微信读书首页 → `pluginHomeView`（继续阅读 / 我的书架）；阅读器顶栏「评论」→ `fqReaderToggleComments` → `fqReaderCommentsDrawerContent` → `fqReaderPluginComments`。
- 验证：`TestWeReadShelfSection`、`TestWeReadReviewsPage`（插件）、`TestReaderPluginBookHistoryOpensInPlugin`（读完首页出现继续阅读与章节）、`TestReaderPluginBookOpensInFanqieReader`（评论按钮打开插件书评，不出番茄评论）。真实账号离屏渲染：首页「继续阅读」「我的书架」两栏；《非暴力沟通》书评弹窗显示真实书评。
- 已知局限：此前（本次之前）读过的书不在「继续阅读」里，重新打开读一次才会出现；TV 端没有这份历史，只有「我的书架」；书评只读，不能发。

## MyWXRead 历史记到微信读书名下 + 插图显示 + 付费章试读（2026-12-17）

- **历史**：读微信读书的书原来记成番茄的条目（`src:plugin-weread:<id>`，没有书名封面，点开进番茄）。现在 `fqRecordHubProgress`（`internal/app/fq_hg_link.go`）对 `plugin-` 书源改记到插件自己的来源（`weread`），带书名、作者、封面，副标题显示「第 N 章」；点开走 `pluginHubOpen` → `pluginOpenReaderWork`，回到微信读书的阅读器。书名等来自打开时的卡片：`pluginBookSource.remember`（`internal/app/plugin_reader.go`），同时填进章节的 `BookName/Author`，阅读器页眉也有了书名。测试 `TestReaderPluginBookHistoryOpensInPlugin`。
- **插图**：插件把 XHTML 里的 `<img>` 解析成 `images`（`chapter.ts` `xhtmlContent`，每张占一个空段，`data-ratio` 定高宽比）；契约加 `plugin.ChapterImage`、`fq.ChapterContent.Images`（段落下标 → 图）。番茄阅读器单页（`fq_reader.go` `fqReaderBody`）和双页（`fq_dual_page.go` `buildFQBookLayout`）都给图片排版：宽度撑满正文、高度不超过一页；剩余空间够六成时缩小放在本页，不跨页。跳过：脚注角标（class 含 note、相对路径）、宽不到 60px 的行内图、`basemap` 底图页上的装饰纹理（透明底白花纹，放在纸色上只是空白）。测试 `TestWeReadCryptoGoldens`、`TestWeReadWireDecryptsEncryptedFragments`、`TestReaderPluginChapterPicture`。
- **付费章节**：原来的「（本章只有图片）」多数其实是没买的章节——epub 书没买时回约 200 字的试读纯文本（无标签、结尾「...」），XHTML 解析不出段落。现在显示试读正文，下面接「试读结束」的购买提示（锁定卡片）。测试 `TestWeReadTrialChapterShowsTrialThenLocks`。
- 验证：真实账号（开发数据副本，进度上报替换为空操作，没有写回微信读书）离屏渲染《非暴力沟通》：封面章双页/单页都完整显示封面；第一章不再有章首空白；第二章显示试读 + 购买提示；读完后历史条目为 weread 来源、书名封面正确、第 9 章。
- 已知局限：TV 端不画图片，图片位置是空段；开发数据里此前记下的 11 条 `src:plugin-weread:*` 番茄历史条目不迁移（功能未发布，只存在于开发数据）。


## MyWXRead 首页收紧成网页版版式 + 分类；修双页阅读点「重新加载」崩溃（2026-12-17）

- **首页对齐 weread.qq.com**（ego lite 对照网页截图）：最近热搜 4 个 → 继续阅读（书架，小横卡 4 列 2 行，右上「我的书架」看全部）→ 猜你喜欢（一行封面 +「换一批」）→ 榜单（只留网页的 4 个：飙升/新书/总榜/神作，每个 6 本两列，底部「查看全部」）→ **分类**（22 个，小横卡显示封面和「N 本书籍」，先显示 3 行，「查看全部 · 22 个」展开）。原来 12 张大封面 + 6 个榜单各 10 行，页面约 5 屏，现在约 2 屏。
- 契约只加两样：`FeedSection.More`（查看全部对应的书单 id）和卡片 `content_kind: "list"`（分类卡片），都由 `browseCatalog` 的 `filters.list` 打开：`shelf`、`rank:<id>`（`/web/bookListInCategory/<id>?rank=1&maxIndex=`）、`cat:<id>`（同接口不带 rank），每页 20 本可继续加载。分类数据来自 `/api/rank/indexPage`（与榜单同一个请求）。桌面新增 section 类型 `tiles`、`batch`（`internal/app/plugin_reader_home.go`）；TV 端过滤掉 list 卡片（TV 没有书单页）。
- 触发入口：桌面 MyWXRead 首页 → `pluginHomeView`；点分类卡片或「查看全部」→ `pluginOpenListFor` → 书单页（复用搜索结果页，标题是榜单/分类名）。
- **崩溃修复**：用户 13:55 的 crash.log 是 `fqReaderDualLeaf` 空指针（`fq_dual_page.go:882`）。双页模式下左页的按钮（锁定卡片的「重新加载」、章末「下一章」）在绘制中途同步换章，右页随后读到 nil 章节。`fqReaderDualBody` 画完左页后发现章节变了就停止本帧绘制。番茄自己的书同样会触发，是番茄阅读器的老问题。双页锁定卡片也改成和单页共用 `fqLockedCopy`/`fqLockedActions`：微信读书的书显示插件给的原因，「登录」走微信读书扫码，不再出现番茄的「登录网页账号 / 配置外部解析」。
- 验证：`TestWeReadHomeMirrorsWebIndex`（分区顺序、分类解析、分类书单第 2 页请求 maxIndex=20）、`TestReaderPluginHomeAndQRSignIn`（猜你喜欢一行、换一批、分类展开、查看全部与分类打开书单）、`TestReaderPluginLockedChapterInDualSpread`（去掉守卫时复现同一个 `fq_dual_page.go:882` 崩溃，加上后通过）。开发版实测首页、「精品小说」分类书单、飙升榜全部书单都正常。

## MyWXRead 用番茄阅读器读书 + 进度同步微信读书（2026-12-17）

- **桌面阅读复用 MyFanqie 阅读器**：`internal/fq` 新增外部书源（`fq.ExternalSource`，id 前缀 `plugin-`，见 `internal/fq/external.go`），`Service.BookDetail/Directory/Chapter` 把 `plugin-weread` 路由到插件的 `detail/allEpisodes/readChapter`。点开微信读书的书 → `pluginOpenReaderWork`（`internal/app/plugin_reader.go`）注册书源并调用 `fqOpenChapterAt`，番茄阅读器在插件页全屏渲染（`pluginView` → `pluginReaderView` → `fqReaderView`）：整章分页/双页、翻页手势与点击区、五套背景与字体、自动阅读、听书（非番茄官方音色）、书签、书内查找、目录抽屉、本地续读都直接沿用。番茄专属的段评/评论按钮对外部书源隐藏；锁定卡片显示插件给的原因，「登录」走插件的扫码登录；右下角来源显示「微信读书」。
- 删除泛化阅读器 `internal/app/text_reader.go`（765 行）及测试、设置里的 `trFontSize/trLineHeight`、`i18n_en_weread.go`（仍在用的 8 条并入 `plugin_i18n.go`）。
- 本地进度存番茄的 shelf store（续读到段落/滚动比例），`Store.ListShelf/ListRecent` 过滤 `plugin-` 书源，不进番茄书架/最近阅读（桌面与 core 两处都生效）；导入的规则书源不能用 `plugin-` 开头的 id。离开插件模式时把阅读器还给番茄（记下书，回来自动重开），插件页的旧「继续观看」行对阅读类插件隐藏，打开书不再用观看记录里的章节（之前会把人带回第 1 章「封面」）。
- **进度上报改成网页同款**（ego lite 抓 reader chunk 的 `FETCH_READER_BOOK_READ`）：`appId`=wb+UA 前 12 段长度个位数+h+UA 滚动哈希、`b/c`=encodeE、`ci/co/sm/pr/rt/ts/rn`、`sg`=sha256(ts+rn+token)（token 来自 `/web/getConfig`）、`ps/pc`=e(时间戳)、`s`=chapterSign(sortedQS)。`co` 是段落在解密 XHTML 里的字符位置（实测「版权信息」= 384，与网页记录一致）。打开书时读 `/web/book/getProgress`，从任一设备的阅读位置续读；与本机上次读的是同一章时用本机更细的位置。`wr_skey` 约 1.5 小时过期，接口回 -2012 时用 `wr_rt` 调 `/web/login/renewal` 续期后重试一次（含正文碎片）；图片章节（封面）不再当成锁定章节。
- 触发入口：桌面 MyWXRead 首页/搜索点书 → `pluginOpenCardFor` → `pluginOpenReaderWork`；翻章/退出 → `fqReaderCheckpoint` → `pluginUploadReadProgress`。TV 走同一插件的 `readChapter/saveChapterProgress`，续读与进度上报应同样生效（未在 TV 上实测）。
- 验证：`TestReaderPluginBookOpensInFanqieReader`（桌面：在番茄阅读器打开、按插件记录续读、观看记录不改变打开位置、退出后上报进度且不进番茄最近阅读、无评论按钮、来源显示微信读书）、`TestWeReadResumeAndProgressUpload`（续读段落、会话续期、上报字段与签名）、`TestWeReadAppIDDigits`（UA 段长个位数与真实账号记录一致）。真实账号：开发版打开《三体全集》进入番茄阅读器并定位到服务端记录的「版权信息」；同一位置上报被接受（updateTime 更新、offset 384、summary「版权信息」），中途一次测试上报曾把位置写成第 7 段，已用修正后的上报写回原位。
- 已知局限：会话续期按网页逻辑实现，但本机还没等到真实 `wr_skey` 过期验证过；外部书源的目录走 24h 目录缓存，书更新后最多一天才看到新章。

## MyWXRead 首页仿网页版 + 微信扫码登录（2026-12-17）

- **首页照 weread.qq.com 排版**（接口用 ego lite 从网页版抓的，全部免登录）：居中 Logo 与大搜索框、「最近热搜」chips（`/api/rank/indexPage` 的 hot_search 前 5）、登录后的在读/书架、「大家都在看」（`/api/promo/list`，带推荐语或推荐值）、6 个榜单（飙升/新书/小说/总榜/神作/神作潜力，两列面板、名次、「N 人在读」）。插件契约只加了两种 section type：`chips` 与 `ranking`，桌面通用插件界面按 type 渲染（`internal/app/plugin_reader_home.go`）。任一来源失败只少一块。
- **微信扫码登录，不再粘贴 Cookie**：照网页版流程，`GET /api/auth/getLoginUid` 拿 uid，二维码内容 `https://weread.qq.com/web/confirm?uid=<uid>`；`/api/auth/getLoginInfo` 是长轮询（未扫码约 55s 回 LOGIN_TIMEOUT），确认后回 `webLoginVid`/`accessToken`，即 `wr_vid`/`wr_skey`。插件实现现有 `qrStart`/`qrPoll` 契约（每次长轮询最多 20s，适配 TV 的 45s 读超时），TV 自动可用；桌面新增 `plugin_qr.go` 原生二维码弹窗，声明 `qr_login` 的插件（微信读书、小红书）点登录直接出二维码，设置页的账号行也改为「登录微信读书 / 退出登录」。
- 触发入口：桌面切到 MyWXRead → 首页 `pluginHomeView` → `pluginReaderHero`；右上角「登录」或首页「扫码登录」→ `pluginOpenAuth` → `pluginStartQR`（`internal/app/plugin_qr.go`）。
- 验证：`TestWeReadHomeMirrorsWebIndex`、`TestWeReadQRLogin`（插件）、`TestReaderPluginHomeAndQRSignIn`（桌面界面）；线上实测首页 8 个分区数据齐全；真实微信扫码登录成功（开发版），登录后书架出现、《三体全集》第 15/109 章正文正常解密显示，重启开发版后仍是登录状态（`weread-session.json`）。
- 已知局限：扫码后若微信要求输入手机上的 4 位验证码（`NEED_OTP`），目前只提示刷新重试，契约里还没有输入通道；本次实测未触发。（进度上报已在下一条修好。）

## MyWXRead 只剩插件：删除桌面原生实现（2026-12-17）

- 删除 `internal/weread`（Go 客户端与加密链）、`cmd/wrsign`、桌面原生界面 `internal/app/wr_state.go`/`wr_ui.go`/`wr_auth.go`、`modeWeread` 及其 Logo；桌面不再隐藏 weread 插件，微信读书在桌面、TV、手机上都是同一个 `internal/plugin/builtin/weread` 插件。旧设置里保存的模式名 `myweread`（当前模式、排序、隐藏）通过 `legacyModeNames` 映射到插件 `weread`；CLI `wr`、`myweread` 照常可用。
- golden 向量迁到插件：原来插件的 `TestWeReadCryptoGoldens` 只检查能否编译，golden 全在被删的 Go 包里、测的也是 Go 版。现在 `internal/plugin/weread_crypto_test.go` 直接调用 TS 的 `encodeE`/`chapterSign`/`chkStrip`/`decryptDT`/`xhtmlParagraphs` 对照真实抓包（`internal/plugin/testdata/weread/`，段落基线由 Go 版删除前导出）。实测改坏 chapterSign 种子或 dT 置换各一处，测试都会失败。
- 顺带修的插件问题（真实渲染/线上实测发现）：
  - 搜索参数是 `keyword` 不是 `query`：传 `query` 服务端照样 200 但 books 恒为空，原生 Go 版同样有这个错误，此前搜索一直搜不到书。
  - 封面 `replace("s:", "t6:")` 把 `https:` 改成了 `httpt6:`，所有封面都是坏链；改为路径上的 `s_` → `t6_` 大图。
  - `authStatus` 返回 `authenticated`，宿主读的是 `signed_in`，所以无论是否登录都显示未登录（MyXHS 同样问题，一并修复）。
  - 未登录时详情/目录/正文返回 -2010「用户不存在」，改为提示先登录；只有搜索免登录。
- 桌面通用插件界面为阅读类插件（reader 能力）调整：首页标题「我的书架」、未登录时显示登录引导并可直接打开导入；搜索页显示「本相关书籍」；阅读类插件不再被当成电台（原来 read_listen 分组一律按电台渲染）；右上角未登录显示「登录」（有额度的插件仍显示「会话 / 额度」）；插件 Cookie 导入支持粘贴 DevTools 的 Copy as cURL（原来提示可以粘贴 cURL，实际会因为换行被拒绝）。微信读书去掉了没有内容的 catalog 能力。
- 触发入口：桌面选择 MyWXRead（`internal/app/plugin_ui.go` `pluginHomeView`/搜索页，`plugin_state.go` `pluginImportCookieFor`）。测试：`TestReaderPluginSignedOutShelfImportsCurlCookie`、`TestWeReadImportedCookieSignsIn`、`TestWeReadSearchSendsKeyword`、`TestWeReadCryptoGoldens`、`TestModeLayoutSettings`（旧名迁移）。真实开发版截图确认：书架登录引导、搜索 24 本带封面、未登录打开书显示登录提示。
- 已知局限：（登录后书架与正文已在下一条之前用真实账号验证；进度上报见最上面一条。）

## MyXHS / MyWXRead 评审修复（2026-12-17，插件 0.1.1）

- **MyWXRead 书架在 TV 上为空**：`shelf` 频道原为 `kind: grid`，core 把它路由到 `browseCatalog`（空 query 直接返回空），`homeFeed` 从未被调用；改为 `kind: shelves`。没有实现的「榜单」频道已删除。触发：TV 进入微信读书 → 默认/书架 tab（`internal/core/mode_plugin.go:353` → `weread/plugin.ts` `homeFeed`）。回归测试 `TestWeReadShelfChannelServesHomeFeed`。
- **MyXHS「频道」tab**：`browseCatalog` 原先忽略 `filters.category`、也不带 cursor，10 个分类和每一页都是同一份推荐流；现在按分类映射 homefeed category，并把每页的 `cursor_score` 存进 kv，下一页按页码取回。触发：TV 小红书 → 频道 tab → 选分类/下滑翻页。线上实测「美食」返回美食笔记。回归测试 `TestXHSExploreChannelFollowsCategoryAndCursor`。
- **MyXHS 信息流卡片标题全是「小红书笔记」**：homefeed 的 note_card 只给 `display_title`，`noteToCard` 只读 `title`。线上实测修复后标题正常。
- **MyXHS 扫码登录**：会话原存在模块变量里，宿主是 worker 池，轮询期间只要有并发 hook（例如加载信息流），`qrPoll` 就会落到另一个 worker 上，误报「二维码已过期」；改存 kv。回归测试 `TestXHSQRPollOnAnotherWorker`。
- **网络白名单**：两个 manifest 都删掉了 `"*"`（moejs 见到 `"*"` 就放行所有 host），以及 `sns-img-*.xhscdn.com` 这类 moejs 不支持的中间通配符。封面和视频走 media client，不受影响；`TestXHSLiveSmoke` 线上通过。
- **0101 签名回归**：`TestXHSCmpUpstream` 原先只打日志，现在断言 x3/x-s/x-s-common。实测把 `MNS0101_KEYSTREAM` 改坏一个字符，新断言会失败，而原有的 0301 golden 测试照样通过。
- 少发请求：小红书最近一条笔记缓存 5 分钟（详情→播放不再重复请求 `/feed`）；微信读书记住每本书的 epub/txt 格式，翻章不再每章都拉一次书籍信息。
- 已知局限：
  - 小红书游客会话第二次请求 homefeed（任何分类，包括推荐翻页）就会触发人机验证，详情、联想、评论则不受影响；登录态下未测。这是之前就有的问题，此前线上只测过第 1 页。
  - （已修，见最上面一条）微信读书进度上报 `/web/book/read` 的参数格式不对：网页版实际发 `b/c`（encodeE）、`ci`、`co`、`pr`、`rt`、`sg=sha256(ts+rn+KEY)`、`s=chapterSign(sortedQS)`（公开实现 funnyzak/weread-bot、findmover/wxread），插件（`weread/api.ts` `uploadProgress`）发的是 `bookId/progress/sig:""`。`appId`/`ps`/`pc` 的生成规则需要拿真实账号抓一次包才能确定。
  - （已解决，见上条）当时桌面走 Go、TV 走 TS 两份实现。

## MyWXRead 微信读书插件化：reader 契约 + 加密链 TS 移植（2026-12-17）

- **插件契约扩展**：`internal/plugin` 新增 `CapReader`/`ChapterContent`/`ChapterProgress`/`ChapterReader` 可选接口（与 QRAuthenticator 同模式），`readChapter`/`saveChapterProgress` 两个沙箱 hook；core 新增泛化端点 `GET /api/v1/modes/{mode}/chapter` 与 `POST /api/v1/modes/{mode}/progress`（任何实现 chapterServer 的 adapter——fanqie/weread/reader 插件），legacy `/api/v1/weread/chapter` 保留转发兼容旧 TV 客户端。
- **weread 彻底插件化**：builtin Go mode 移除（modeMeta/builtinModes/adapter），`internal/plugin/builtin/weread` 作为预装插件独占 `weread` id（与 dongpian 同机制），插件市场种子表登记 MyWXRead。
- **加密链 TS 移植**（逆向结论见 testdata/weread/ANALYSIS.md）：`crypto.ts`（encodeE/sortedQS/chapterSign/chkStrip/dtPositions/decryptDT）+ `chapter.ts`（chapterContentParams/decryptFragments/xhtmlParagraphs/splitLines）。golden 验证 20/20：encodeE 三向量、chapterSign a6287e40、decryptDT 对真实捕获 7706 字节级一致、xhtmlParagraphs 11 段逐条一致；Go 沙箱 wire 测试用逆置换加密 fixture 端到端解密通过。
- **api.ts/plugin.ts**：书架同步（homeFeed）、web 搜索免登录（browseCatalog/suggest）、detail/episodes 目录映射（chapterUid token 化 + kv 缓存）、readChapter（epub e0..e3 / txt t0/t1 碎片并行解密、{} 空响应→locked）、saveChapterProgress（/web/book/read）、cookie 导入登录。
- **TV 端泛化**：`readChapter/saveReadProgress` 统一走 `modes/{id}/chapter` 泛化路由；reader 入口判定 `isReadableSource` 支持任何带 reader 能力的插件模式。
- 桌面壳泛化阅读器另见下条（进行中）。
- internal/weread Go 包保留为算法参考实现与 golden 测试载体（core 不再接线）。

## 小红书插件评论区 + 图文无水印修复（2026-12-17）

- 插件契约新增 `comments`/`comment_post` 能力与 `Commenter`/`CommentPoster` 可选接口：`comments(workID, cursor, rootCommentID, replyCursor)` 一级分页与楼中楼展开合一（rootCommentID 非空走 `comment/sub/page`）、`postComment` 发表一级或回复；桌面端 `plugin_comments.go` 通用评论区挂在图文画廊侧栏与视频播放页抽屉（头像/作者/时间/IP 属地/点赞数/带图评论/展开回复/分页/回复输入框）。
- 图文图片修复：`notes_pre_post`/`spectrum`/`.jpg` 三种已知形状重建为 `ci.xiaohongshu.com` 无水印永久链（token 必须保留 `notes_pre_post/` 目录段，上游 Spider_XHS 同款规则），其余形状直接用接口返回的原始签名 `url_default`（裸 token 重建是死链）。线上实测 13/13 张全部 200。
- 验证：wire 测试覆盖 comment/page+sub/page+post 的字段映射与游标；`TestXHSLiveSmoke` 线上实测一级评论真实数据（作者/内容/点赞/楼中楼数/分页游标）。已知局限：游客态 `comment/sub/page` 触发人机验证（服务端风控），登录态解锁；发表评论需登录态（`/comment/post` 需 x-rap-param，已实现但未在真实账号上实测）。

## 小红书（MyXHS）插件：Web 端签名栈还原 + 扫码登录契约（2026-12-16）

- 新增内置插件 `internal/plugin/builtin/xhs`（市场按需安装，不在首启预装列表）：`crypto.ts`（CRC32/gens9、xxHash32、murmur3_32、SHA-1、RC4、XXTEA、AES-128-ECB 可换 S 盒、AES-256-GCM 解密、X25519 BigInt、gzip 存储块、自定义 Base64/58 字母表）、`sign.ts`（144 字节明文帧、dsf、MNS 0101/0201/0301 三档签名、`XYS_` 信封、x-s-common、xy-direction、`x-rap-param` 指纹模板、XYW_ 回退；signVersion 4.4.3 / webBuild 6.57.6 常量内嵌）、`api.ts`（a1/webId 本地生成、`_dsl`/b1 会话自举、webSsk X25519+AES-256-GCM 激活、riskHeaders、签名请求与错误映射）、`plugin.ts`（契约 hooks）。完整算法与常量基线见 `docs/xhs-web-signing-spec.md`。
- 内容侧：推荐首页 cursor 翻页；视频频道走 `short_feed` 沉浸式播单；搜索走 `so.xiaohongshu.com` 的 `search/notes`（综合/最新/最热/评论最多/收藏最多排序 + 全部/视频/图文类型筛选 + `search/hint_list` 联想）；详情区分视频笔记（`video.media.stream.h264/h265/av1` 多码率流 + `origin_video_key` 兜底）与图文笔记（`content_kind="gallery"` 图集，优先 `ci.xiaohongshu.com` 无水印原图）。note_id 编码为 `xhs:<id>:<xsecToken>`，搜索框可直开 `xiaohongshu.com` 链接。
- 契约扩展：`plugin/types.go` 新增 `CapQRLogin` + 可选接口 `QRAuthenticator`（`QRSessionStart/QRSessionPoll`），`scriptInstance` 实现两个新 hook（`qrStart`/`qrPoll`），`pluginMode.Auth/QRStart/QRPoll` 据此暴露扫码登录——小红书 App 扫一扫 `qrcode/create`+`status` 轮询，确认后 `web_session` 落盘；Cookie 导入仍是兜底通道（461/471/`-1` 风控时建议走扫码助手/桌面伴侣导入）。
- 验证：`TestXHSSignGoldenVector` 用固定输入（version/ts/loadts/seq/envConst/a1）复现抓包 golden vector 的 x-s 与 x3（逐字节一致）；`TestXHSCryptoPrimitives` 校验 CRC32/gens9/xxHash32/murmur3 参考值；`TestXHSWireSearchAndDetail` 用 httptest 假服务端验证签名头（x-s/x-s-common/x-rap-param/xy-direction）+ 搜索/信息流/详情/联想的 wire 行为；`TestXHSBundleInstallAndOpen` 走市场安装链路。全仓 `go test -short . ./internal/...` 通过。
- 线上实测（2026-12-17）：推荐信息流（24 卡片）、笔记详情、图文图集、视频播放 URL 解析、搜索联想全部通过真实服务器签名验证；`webprofile`/`login/activate`/QR create 全链 200。根因修复：`MNS0101_KEYSTREAM` 内嵌少 3 个 b64 字符导致 keystream 全错（406），已用上游权威常量替换并加 `TestXHSCmpUpstream` 逐字节回归；信封补 `x5`/`x6`/`x7`（webSsk 激活后）；视频流 codec 键适配 EF4–EF7；suggest 改 `search/recommend`（成功码 1000）。
- 已知局限：`search/notes`（so 域）签名正确但服务端返回 -104 要求登录态（游客会话权限策略，导入 Cookie 或扫码登录后可用）；JSVMP websectiga 已移植为 `websectiga.ts`（moejs 内 eval 服务端 VM 程序）但未在完整风控链路压测；B1 指纹模板是抓包基准值；Go `net/http` 无法精确控制请求头顺序（风控的一个维度）；未在真实登录账号上实测扫码登录闭环。

## 央视官方直播只有声音没画面（2026-12-16）

- 央视 VDN 的 `cdrm` 线路是 H5E 加密 H.264：片数据被加扰，系统播放器解出来是整片灰屏，只有声音。桌面端用隐藏 WebView 加载 tv.cctv.com，跑官方 `CNTVModule`（WASM）解每个片，本地代理把解好的 NAL 塞回 TS（`internal/media/h5e_live.go`、`internal/app/cctv_h5e.go`）。
- 后处理照官方 `liveplayer_controls.js`：只解大于 128 字节的 1/5 型片（更小的片本来就是明文）；SPS 只喂给模块，保留原字节、清掉保留位；解出的片中点（输出长度 >> 1）的 16 字节还要和 xorshift 密钥流异或（种子是媒体标签 `h5player_player` 的 FNV-1a）；模块输出自带 `00 00 03`，只转义 `00 00 00/01/02`。整页只建一个模块（每个 16 MB），和官方一致，切频道不再泄漏。
- 插件宿主在装了解密器时给 `host.config().cctvH5E = true`。CCTV 插件 0.1.6 只在有这个标志时把官方线路排在前面，否则明文公共源优先（旧版 app、Android TV、iOS、网页版都没有解密器，插件 0.1.5 在它们上面默认只有声音）。
- 已知局限：官方对 liveVersion 3（SPS 第 3 字节低 2 位为 3）还会对片头字节做一次查表替换，2026-12-16 所有频道都是 2，没有流可以验证，所以没做；以后出现 3 时画面会花。
- 验证：抓 CCTV-1/2/5/6/13/14/5+ 的真实切片，用无头 Chrome 跑官方模块、用这里的 Go 代码重建 TS，ffmpeg 解码 14 个切片全是 0 错误（原始切片每个 15–107 条错误）。装好的测试版（11707646）在 macOS 上点开 CCTV-1，默认「腾讯云 · 自适应」加密线路出画、画面在动，诊断日志 36 个切片全部解密、0 失败（首个 2.6 秒含 WebView 冷启动，之后 50–250 ms）。Windows、Linux 没有实测。

## 手机端同步并切换抖音多账号（2026-12-15，#787）

- 桌面端每个抖音账号的 Cookie 存在各自的 WebView 会话里，以前同步只带走当前账号的 `cookies.json`。现在桌面导出（客厅伴侣与 WebDAV 共用 `companionExportWithPlugins`）额外写 `Douyin/douyin-accounts-cookies.json`（`dy.LoginsFile`）：每个已保存账号的 sec_uid、昵称、头像和它会话里的 Cookie；登录已失效的账号不导出。文件名以 `-cookies.json` 结尾，WebDAV 现有规则直接把它当登录文件。
- 手机或电视导入时与本机已有的账号合并（同一账号用新来的 Cookie，只在本机的账号保留），被同步覆盖的本机当前登录也先存进列表。「正在用哪个账号」不单独存：就是 `cookies.json` 里 sessionid 对上的那个，两个文件不会互相矛盾。
- core 给抖音实现了已有的 `accountSwitcher`（列表、切换、移除）并标 `multiAccount`，Android 沿用 YouTube 那套账号弹窗：点账号切换，「移除」忘掉，「添加账号」在手机上开网页登录、电视上开扫码。添加前先清掉 WebView 里的抖音 Cookie，不然登录页会直接显示当前账号；新登录导入时，原来的账号自动留在列表里。退出当前账号后，列表里剩下的第一个接替，和桌面一致。切换后清掉推荐、评论、私信等缓存，下一次 WebView 调用会按新账号重新注入 Cookie。
- 已知局限：手机切到「不是电脑当前账号」的同步账号后，点赞、评论这类写操作仍走电脑的页面，core 会因为电脑登录对不上而提示重新登录；要在手机上写，需要在手机上用网页登录这个账号。手机上加的账号不会回传给桌面的多账号列表（桌面只认它自己的 WebView 会话）。B 站等其他平台的多账号同步没有做。
- 用 Go 测试（模拟桌面账号文件导出、导入合并、切换、移除、退出接替）和 Robolectric（账号列表一键切换、添加账号打开网页登录、只清抖音 Cookie）验证。未在真机和真实抖音账号上切换过。

## Android 抖音二级评论的验证（2026-12-15，#761）

- 实测（2026-12-15）：游客 Go 客户端请求 `/aweme/v1/web/comment/list/reply/`，3 个视频 3/3 都带 `X-Vc-Bdturing-Parameters` 被扣下，一级评论正常；在真实 Chromium 的抖音页里 fetch 同一个回复接口，页面直接弹出「依次点击文字」验证码。所以触发验证不是缺签名参数，是抖音对回复列表本身的风控。桌面端能用，是因为它有可见的验证面板；Android 只把错误映射成「去配对的电脑上刷一下」，用户在手机上没有任何地方能过验证，去官方 App 也不算（不同设备）。
- dy 层把被扣下的读请求包成 `*dy.VerifyError{URL}`（仍是 `ErrVerify`），记下页面该怎么请求它。core 在本机 WebView 负责读页面时（本机网页登录，或根本没配对电脑）把评论、回复的这类错误改成 `need_verify`，`Error.verify` 带 `pageUrl`（`dy.LoginURL`）和 `probeUrl`。action 仍是 companion，iOS 等旧客户端照旧。新增 `POST /api/v1/auth/{mode}/verified`：保存页面 Cookie，并让回复在 10 分钟内走页面（Douyin 刚验证完仍会扣 Go 客户端的请求，与桌面一致）。
- Android 手机端：评论或回复失败带 `verify` 时显示「去验证」，弹出可见的抖音页（与隐藏签名页共用 Cookie），在页面里反复 fetch 被扣的那个请求，抖音脚本会在这个可见页面弹出验证码；判定规则照搬桌面 `verifyProbePassed`。通过后通知 core 并自动重试。电视遥控器点不了验证码，TV 端仍只给「连接桌面伴侣」。
- 登录保存在已配对电脑上的账号，页面读请求走电脑，本机验证没用，所以不提供。
- 用 Go 测试（模拟 Douyin 扣请求、模拟桥）和 Robolectric（点「去验证」、通过后重试拿到回复）验证。未在 Android 16 真机、真实账号上过一遍真验证码；验证通过后 Douyin 会放行多久、隐藏页与可见页是否总能共享通过状态，都还没实测。

## 电脑关机后电视 T3 卡住（2026-12-15，#812）

- 电视每 15 秒在伴侣事件流上 ping 一次电脑，10 秒没回就断开、算离线。以前电脑断电不会发 FIN，事件流要等 TCP 超时几分钟才断，期间 `Online()` 一直是真，T3 请求全发给已关机的电脑。离线后，打开了本机解析的电视直接走本机 DEX，不再先去连电脑。
- tvbox 连桌面引擎的 HTTP 连接加了 5 秒建连超时。离线判定前发出的那次请求不再等系统几分钟的 connect 超时，失败后马上交给本机引擎。
- 已配对但电脑离线、本机解析关闭时，片库报错改说「已配对的电脑现在不在线」，错误码仍是 `need_local_t3`，Android 报错页照旧给「本机解析 T3」一键开启。
- 本机解析仍默认关闭：它会下载并以应用权限运行订阅里的代码（#690 的安全边界），由用户在报错页或设置里明确开启。
- 用 synctest 模拟断电（连接静默、无 FIN）和 Go 测试（模拟订阅、模拟桥、离线伴侣）验证。未在真机电视和真实电脑断电下实测。

## Windows 开系统代理后 B 站无法播放（2026-12-15，#772）

- Media Foundation 报 `0xc00d0035`（NS_E_SERVER_NOT_FOUND，网络源连不上本地回环代理）时，AVC 的 DASH 点播和 MP4 改走已有的 Source Reader 兜底：Go 下载整段写成本地文件，MF 只读文件、不再联网。红果的重试判定 `hgSourceReaderError` 同样收下这个错误码。
- 引擎已经报错的播放器不再被无画面计时器判成卡住：之前最后一档失败 20 秒后会记一条 `player stall`，并把界面上的 MF 错误换成「no picture for 20 s」。
- `MF server not found` 日志补上 `media_requests`，下次能直接看出 MF 有没有请求过分片。
- **已知局限**：没有在真机 Windows + Sparkle 上复现或验证，当时 MSI 离线。MF 的 HLS 网络源明明设了「回环不走代理」的定位器，为什么还是连不上本地代理，仍然只是推断（与 #258 同类），没有抓到 MF 把分片请求发到了哪里。兜底要先下完整段才出画面，受 45 秒和 512 MiB 限制，长视频或慢网会超时，之后再换下一档清晰度。HEVC 的 DASH 候选不走兜底（`sourceReaderCandidate` 只收 AVC），会先失败一次再换到 AVC 候选。

## iOS 评论数、听抖音、片库搜索与按平台分组的热搜（2026-12-14）

- 短视频右侧栏的评论数取自内核播放会话里的 `commentCount`，会话到达后连同点赞数一起刷新；没有评论数的平台（TikTok、红果等）仍显示「评论」。
- 听抖音（TikTok 叫「听音频」）是右侧栏的耳机按钮，和桌面端一样只在本次短视频流里有效，不写进设置。开启后画面换成封面，切到后台或锁屏也继续播放，播完自动接下一条。锁屏可以暂停、播放、切上一条和下一条，但只在短视频流还在屏幕上时生效；离开短视频流页面会交还锁屏控制。锁屏谁说了算由 `NowPlayingOwner` 决定，最后开始播放的一方（喜马拉雅或听抖音）拥有锁屏。
- 搜索页默认只搜当前平台，热搜也只显示这个平台的；「全部」才做全平台聚合搜索，热搜按平台分组、每组前 5 条。内核不标注内置平台有没有热搜，「全部」页只请求抖音、B 站、红果、人人、喜马拉雅和声明了 suggest 的插件，这份名单写在 `SearchViewController.hotSearchModes`，内核新增 `Hot` 实现时要同步改。
- 片库搜索框跨继续观看、收藏追剧、书架订阅和离线下载查找片名、简介和作者，只在本机已加载的数据里找：继续观看是内核最近 60 条，收藏和书架是各平台第一页。

## iOS 投币三连、抖音不感兴趣、红果云同步与隐藏精选（2026-12-14）

- B 站视频的互动区新增「投币」「三连」，仅当 core 对该视频给出 `canLike` 时显示，番剧季没有。core 固定投 1 枚且不顺带点赞，PlayActions 里没有投币状态，所以按钮不会显示「已投」。硬币不足、投满等 B 站错误以「操作失败：…」提示。模拟器只验证了未登录时 core 返回 need_login、界面提示去登录，没有用登录账号实际投币。
- 抖音「不感兴趣」入口在短视频流分享面板。浏览页网格卡片（如「精选」）还没有这个入口。
- 红果在进入模式时同步（45 秒节流），登录后立即同步。回到前台不会触发同步，TV 端会。模拟器里没有红果账号，同步节流只有单测覆盖。「我的预约」只在登录后出现，长按删除没有在模拟器里实际点过。

## iOS 插件市场与插件 AI 找片（2026-12-14）

- 市场列表和安装都放在 Go core：`GET /api/v1/plugins/market` 合并官方索引和本机已装插件，由 core 用 `plugin.CompareVersions` 判定未安装、已安装或可更新。`POST /api/v1/plugins/market/{id}/install` 下载市场插件包并安装，更新走同一路由。TV 也能直接用这两个路由。`DELETE /api/v1/plugins/{id}` 改用 `Registry.Uninstall`，和桌面一样可以卸载预装的懂片帝，之后可从市场重装。
- iOS「设置 → 平台与账号 → 插件市场」支持列出、安装、更新、卸载。模式切换面板、侧栏和「平台显隐与分组」只显示 core 已安装的插件模式。当前插件模式声明 `ai_search` 时，搜索页多一个「AI 找片」范围。
- 局限：iOS 的模式列表是固定的 `ModeID` 枚举，只有懂片帝有模式页。网络电台等其他插件可以安装，市场里会标注「iOS 暂无该插件的模式页」，但不会出现在模式切换里。
- 局限：AI 找片要等插件生成完整回答才返回，iOS 请求空闲超时 45 秒，超过会失败。本机实测懂片帝一次在 13 秒内返回。懂片帝的 AI 结果不带海报，iOS 显示占位图，普通搜索结果有海报。
- core 没有用户自定义的市场订阅源，只读官方索引（R2，失败回退 GitHub）。iOS 也没有桌面端那样的后台更新检查和红点，可更新状态要打开插件市场才看得到。
- 用独立 iPhone 17 Pro 模拟器（iOS 27.2）和真实 core 跑了一个临时 XCUITest（未提交）：卸载预装的懂片帝后模式消失，从市场安装后模式重新出现，在懂片帝里搜「凡人修仙传」返回 19 条，AI 找片返回回答和 36 条结果，最后卸载，模式再次消失。

## Windows 红果首帧黑屏和 HEVC 解码失败（2026-12-14，#701）

- 红果收到视频数据却连续 20 秒没有首帧时，用 Source Reader 重试同一条流。收到解码错误时立即重试。红果负责切换清晰度和重试，通用播放器不再重复下载同一档。
- 如果 Windows 拒绝解码，播放器用内置 HEVC 解码器读取已下载的 MP4，音频仍由 Windows 解码。当前支持索引在前、带关键帧表的恒定帧率 MP4，限 8 位 4:2:0 有限范围，按 BT.709 转色，单帧最多 2,359,296 像素。分片 MP4 和 10 位视频仍依赖系统解码器。软解也失败时保留系统错误码和 HEVC 扩展安装入口。
- 内置软解连续播放时，解码和 BT.709 转色并行进行。预读队列最多保留 36 帧 4:2:0 画面，1080p 的像素平面约占 107 MiB。拖动时停掉旧队列，暂停时保留已解出的帧。正常系统解码和清晰度选择保持原样。
- 在 MSI（Windows 11，Core Ultra 9 185H）上用反馈剧集第 1 集的 1080p 原片做离屏测试。模拟系统拒绝输出 RGB32 后，从第 35 秒起播放 4 秒，交替测 5 轮，软解帧率中位数从 25.20 提高到 29.89 FPS，正常系统解码为 29.94 FPS。整集 2,614 帧用时 87.175 秒，视频时长 87.133 秒。首秒后音画时钟差中位数 7 毫秒，95 分位 47 毫秒，最大 188 毫秒。仍有短暂缓冲。测试进程每 3 秒采样的 Go 堆分配量最高 361 MiB。
- macOS 上逐帧对比 360p、540p 和 1080p，7,842 帧的 RGBA 校验值与优化前一致，27 次跳转均与顺序播放一致。MSI 已装 HEVC 扩展，尚未在反馈者的 HD Graphics 4600 机器上实测。

## MyTV 电视本机解析 T3 源（2026-12-14，#690）

- 「设置 → 平台与账号」和 MyTV「片源」共用一个实验开关，默认关闭。已配对且桌面引擎可用时优先用桌面。开启后，在未配对、离线或引擎不可用时，Go 经已有的鉴权 WebSocket 调用 Android 的 `DexClassLoader`。没有新增监听端口或运行时依赖。
- 只加载含 `classes.dex` 的只读 JAR。下载上限 32 MiB，归档展开和磁盘缓存上限各 96 MiB。单次调用最多等待 15 秒，失败按 JAR、类、站点和扩展参数组合记忆一分钟。片源页和搜索结果分别标出「本机可解析」与「必须伴侣」。
- 第三方代码使用应用自身权限，只应启用可信订阅。超时和取消可停止等待并请求中断，不能强制结束忽略中断的代码。需要 JVM、额外原生库或 Spider 专用代理转发的源仍需伴侣。
- Android TV API 31 ARM64 模拟器上，用 D8 编译测试 Spider，实测默认关闭不取 JAR、打开后片库和混合搜索返回结果、纯 JVM 源提示伴侣、冷启动保留开关并复用只读文件、关闭后恢复原提示。R8 映射保留三个 CatVod 宿主类名。未实测 Android TV 11 真机、Android 14 及以上的 ART、第三方订阅或真实桌面配对。

## MyTV 本机 T3 的入口（2026-12-15，#747）

- 本机解析关闭且没有可用桌面引擎时，解码器会丢掉全部 type-3 站点，报错只能让人配对电脑。现在丢掉时另记其中含 Java 类名和 JAR 的站点数。片库、搜索和按片名找片报错时，若这些站点能由本机 DEX 引擎运行，错误码改为 `need_local_t3`（动作仍是 companion）。Android 报错页和搜索分区直接给「本机解析 T3」，开启后重试，同时保留「连接桌面伴侣」。iOS 把它当 need_companion。仅含 Python / JS 的订阅仍只提示伴侣。
- 引擎没改。`;md5;` 后缀、站点自己的 jar 覆盖全局 spider、插件自带 Init 都已支持。仍需伴侣的情况：Spider 播放地址走 `proxy://` 或本机 `/proxy`（需要宿主调用 `proxyLocal` 转发），drpy / Python 脚本源，以及依赖宿主提供的 CatVod 辅助类（如 `com.github.catvod.net.OkHttp`）的 JAR。最后一种这里只提供了 `Spider`、`SpiderDebug`、`Init`，没有用真实第三方 JAR 核对过缺哪些类。
- 用 Go 测试（模拟订阅和桥）与 Robolectric 验证。未在真机、真实订阅或 iOS 上运行。

## 抖音私信发送（2026-12-13，#638）

- 文字、表情、图片、视频和文件在发送前核对会话与网页登录状态，由抖音网页的 IM 身份组件补齐设备信息。附件仍由客户端上传。身份组件超时后不再发起发送请求。私信和分享统一解析 JSON 与 Protobuf 回执，遇到仅自己可见或回执缺失时不显示成功。
- 私信回复收到验证参数时打开官方验证窗口，保留草稿和待发附件，验证后由用户再次点发送。#638 的 8610 样本没有验证参数，显示受限和处理建议。原截图缺少响应正文，无法确定具体状态码。
- 在抖音网页运行五种消息的请求构造，最后一步由本地模拟传输接收，核对中文、长会话号、设备身份字段和超时后零发送。用模拟回执验证界面和草稿保留。未向真实联系人发信，未实测线上验证和投递。网页 SDK 导出或协议变化可能影响发送，平台账号限制仍需按官方提示处理。

## 番茄跨端阅读与抖音验证（2026-12-12，#584、#585、#600、#579）

- **#584** 打开番茄内置书源的书时读取单书进度，按时间合并阅读历史。自动刷新按书冷却 60 秒，已登录时「排版 → 同步进度」可立即刷新。书架同步最多补查最近活动的一本，其他书打开时再查。模拟服务复现原来刚同步书架时请求为 0 次、停在第 3352 章。改后阅读器实际显示第 3439 章，立即手动同步发出第二次请求，旧历史再次合并不回退。未接入真实番茄账号验证响应格式。
- **#585** 登录、朗读和伴侣读取共用系统钥匙串适配器。成功读取的同一项仅在进程内缓存，写入更新、删除失效，失败可重试。模拟后端 16 次并发读取从 16 次降到 1 次。本机安装版为 ad-hoc 签名，未改发布签名，升级后、读取不同项或授权失败时仍可能询问。未操作真实钥匙串。
- **#600** 私信发送和附件上传授权识别抖音返回的身份验证决定，走官方验证窗口。草稿和待发附件保留，验证通过后由用户再次点击发送。模拟 HTTP 403 和验证回调，确认仅发送一次，SDK 不可用时不报成功。未发送真实私信，线上是否返回同类验证头、短信和扫码流程仍待实测。
- **#579** Android 抖音搜索清空输入时结束旧搜索，合并进行中的同词提交。补页遇到验证保留视频和游标，暂停自动加载，手机可打开抖音官方同词搜索页，完成登录后点「重试加载」，电视可连接桌面伴侣。个人中心新增「公开作品」，仅展示明确标记公开且没有部分可见标记的作品，原「我的作品」仍可查看全部。使用模拟响应在 Robolectric API 23、26、28、35 验证保留首条、原游标续取第二条，并查看 360dp 窄屏渲染。未实测生产环境验证或登录后的作品可见性。扫码助手通信、伴侣配对与重连的本地测试通过，未复现反馈者的局域网连接故障。
- 本轮全仓 Go 短测试 30 包通过，四个相关包定向竞态测试各两轮通过。Android 相关 30 项测试全部通过。

## 历史连播、B 站直播与网盘原画（2026-12-12，#607、#609、#601）

- **#607** 从侧栏历史打开抖音或 TikTok 短视频时，保留所点位置与同平台的历史顺序，跳过直播和其他平台，进入每条时再请求详情。macOS 和 Windows 上通过实际点击抖音历史面板、模拟详情和片尾回绕，确认第 2 条播完自动进入第 4 条。另测「我的」历史网格和轨道入口。未使用登录账号测试实网连播，TikTok 复用同一逻辑。
- **#609** 自动选流先看实际清晰度，手选时优先命中该档。菜单汇总可用档位，显示协议、封装与编码。Windows 同档优先 FLV AVC，再尝试 HLS-fMP4，保留同档备线。模拟接口混合返回原画 FLV 和蓝光 HLS，旧版选蓝光，新版选原画，手选蓝光也正常。Mac 实际渲染原帖房间的 12 条线路菜单。
- **#609 实测限制** MSI 访客进入 1418308 只拿到 720p。原默认 HLS-TS 首帧 7.34 秒，改后两次默认 FLV AVC 分别 4.19 和 4.75 秒。后两轮同一节点的两条 HLS-fMP4 备线报 0xc00d36cb，另一个节点曾成功。各轮网络和节点不完全一致，未验证登录后原画码率、网页对比和端到端直播延迟。
- **#601** 本机网盘中转对零偏移请求返回整片时，先核对末字节能否单独读出、文件总长是否一致，再从已经读到的文件头响应开头探测。后续响应位置或长度不符就停止拼接。原画打开失败或播放中报错会尝试同网盘同集转码，保留进度，换集或手动重试时再重置已试路线。剧集按清理后的文件名唯一匹配，单部电影允许线路间片名不同。
- **#601 实测限制** 用 16 秒尾置 moov 的 MP4、本地模拟网盘和 macOS AVFoundation 实播。仅忽略起点或后续每次截断至 61,713 字节时原画可播，全部忽略范围时切到模拟转码线路。三次跳到 12 秒均继续播至约 13.2 秒。未使用原帖夸克账号和 8 GB 原片，本机复现的打开错误为 -12939，原帖为 -12847，无法确定原片根因完全一致。
- 全仓首次短测试遇到红果分屏测试目录清理失败。该测试环境改用离线 B 站服务并在清理前写完设置，分屏用例在竞态检测下连续 10 次通过，全仓短测试重跑通过。

## Windows 分轨播放与弱网回退（2026-12-12，#522、#475、#582、#590）

- **#522** 分轨声音停止推进时，画面等待读取恢复，避免反复跳到还没下载的位置。持续停顿 8 秒后，原生播放器从等待位置接手。取消旧请求产生的 `0x8000ffff` 不再提前上报，原生播放器确实打不开时返回实际原因并停止重试。MSI 上同一条限速 MP4 的两次对照中，音画最大位置差从 2.461 秒降至 245 毫秒。单独阻塞音频读取，8.10 秒后原生播放器从等待位置接手。
- **#475** 快进后 Windows 会提前报告目标时间。分轨声音先定位，等画面时钟推进再播放。在 MSI 上连续快进 12 次，其中 10 次画面等待数据，这些等待段的音频领先量从 157–195 毫秒降到 0。恢复网络后自动续播，8 秒内出帧 231 张，末尾音画位置差约 3 毫秒。B 站三条原片的方向键长按和松开没有触发换播放器。
- **#582** 暂停或缓冲后丢弃此前测得的慢速，保留用户选择的倍速。长暂停恢复日志增加目标倍速、期间是否调速或跳转及前后音画位置差。MSI 上合成 4K MP4 暂停 65 秒后，2.024 秒内画面推进 2.023 秒，声音推进 2.016 秒。
- **#590** 本次回归主线 `42a7d959` 的音频分段连续计数修复。访客 DASH 播放 `BV1BUCiztE9z` 163.168 秒，实际出帧 4890 张。起播 3 秒后音画时钟最大位置差 18 毫秒（改动前同片为 24 毫秒），两次均未见持续增长。
- **已知局限** 本次测的是媒体时钟和实际出帧，未做真人口型对齐测量。B 站访客拿到 480p，未覆盖登录后 1080p。一次 `BV1BUCiztE9z` 连续快进和变速期间约 13.6 秒未出新帧，暂停恢复后继续，单独再测正常，原因未定。抖音实网 1 倍速下暂停恢复后 2 秒推进 4–5 秒的情况尚未复现。带宽低于码率时仍会等待缓冲，限速样本最长一次约 3.9 秒。

## 第十一波第四批修复：番茄大书架云同步超时与按需补全降级（2026-12-09，#442）

- **做了什么**：
  - **番茄云书架按缺字段补拉与超时隔离（#442，`9d0d0a7`）**：桌面端 `internal/app/fq_shelf_sync.go` 整轮云书架同步预算从 `20s` 独立扩至 `90s`（`fqShelfSyncTimeout`），TV 端 `internal/core/mode_fanqie.go` 从 `8s` 扩至 `30s`（留出 Android TV `CoreClient` `45s` 读超时余量）；`internal/fq/cloud_shelf.go` 仅对 `multidetail` 与本地书架缓存后仍缺书名/作者/封面的书籍子集请求 `/api/book/simple/info`（大书架请求量接近减半），并为单批 `multidetail`/`simple/info` 设置 `15s` 子超时，单批或父上下文触发 `DeadlineExceeded` 时降级记录 warning 并完整保留已获取的书单与已完成批次（鉴权过期 `ErrSessionExpired` 与主动取消 `context.Canceled` 仍严格中止）。
- **已知局限**：
  - **#442 真实超大规模线上书架边界**：已通过 `httptest` 260 本多批、默认 `1.5 QPS` 限流与单批/总超时注入及 `-race` 校验，待真实数百本书的番茄线上账号升级验证。

## 第十一波第三批新提 Bug 修复：MyTV 纯音频歌曲误报、红果后台/最小化切集与抖音托盘连播（2026-12-09，#437 #439 #440）

- **做了什么**：
  - **MyTV 纯音频歌曲免误报 `no picture for 20 s`（#437，`3b57e40`）**：修复 `internal/app/stream.go` 中 `watchState` 仅在 `ready == true`（收到视频首帧）时判活导致纯音频流在播放 20 秒后触发 `errNoPicture` 报错遮罩的问题，对非直播流识别「无画面但播放时钟持续推进」为健康播放（卡顿满 20 秒仍正常报错，直播间冻结画面 5 秒检测保持不变）；同步在 macOS `internal/media/live_darwin.go` 的 `WaitReady` 与 `streamPlayer.update` 中补齐纯音频 VOD 就绪判定（识别有 `soun` 轨且无 `vide` 轨），通过真实 `AVPlayer` 单测验证。
  - **红果最小化/后台切集与抖音托盘连播根因修复（#439、#440，mygo `74b83221` + `4b4824c`）**：
    - `mygo`（`v0.11.2-0.20261209115632-74b83221ddf7`）修复 `ui/engine_video.go` 与 `ui/video.go`：允许对非静音播放器显式调用 `Play()`（或 `Play()` 后取消静音）时解除初始 `held` 挂起，使窗口在最小化、缩到托盘或被遮挡停帧期间新切出的下一集/下一条视频立即起播（仍保持预加载未播放与静音后台流挂起）；同时在 `Ended`/`Err`/`Buffering`/`Playing`/`Play` 中同步刷新底层引擎状态，避免停帧期读到陈旧状态。
    - `MyDouyin` 将 `followWhileMinimized` 统一扩展为 `windowAway` / `awayPlaybackActive` / `syncFollowAway`，同时跟踪主窗口与独立副窗口的最小化、托盘与失焦/遮挡态（并覆盖红果、抖音、B 站、人人、YouTube、MyTV、插件与喜马拉雅），在回到前台或暂停时干净停止轮询协程；修复 Windows `internal/media/split_windows.go` `enterParkedLocked` 在片中短暂卡顿进入休眠时误把循环流倒回 `0` 导致托盘提前跳下一条视频的问题。
- **已知局限**：
  - **#439 / #440 Windows 真机实测边界**：`mygo` 后台起播/状态同步单测、Windows 双架构 `go vet`、`GOOS=windows GOARCH=amd64 go test -c ./internal/media` 与多集/多视频无帧模拟单测均已通过，待发版后在 Windows 11 真机最小化、托盘与多窗口遮挡场景目视复核。

## 第十一波第二批功能增强：MyBili App 推荐流/负反馈屏蔽/纯 Go DASH 下载、番茄段评章评书评与双屏独立副窗口（2026-12-09，#429 #428 #349 #430 #431）

- **做了什么**：
  - **MyBili 首页「个性化（App）/ 网页推荐」双推荐源切换（#429，`06b4036`）**：`internal/bili/app_feed.go` 接入移动端 `GET https://app.bilibili.com/x/v2/feed/index`（`appkey=1d8b6e7d45233436` MD5 排序参数签名 + 64 位 XOR `AVToBV` 转换 `aid`），提取播放量、弹幕数、时长、推荐角标与 `three_point_v2` 负反馈标签；MyBili 推荐页顶栏新增「个性化（App）/ 网页推荐」切换胶囊并持久化至 `<biliProfileDir>/recommend-source.json`（已登录默认启用 App 个性化流，上游异常时单次回退网页推荐并提示）。
  - **MyBili 推荐卡片「不感兴趣 / 屏蔽 UP 主」与屏蔽管理（#428，`06b4036`）**：推荐与热门网格卡片右上角新增 `⋯` 负反馈菜单，支持「不感兴趣」按标签/频道过滤、「屏蔽 UP 主：xxx」（已登录同步调用 B 站 `/x/relation/modify` `act=5` 拉黑，取消屏蔽同步 `act=6`）以及一键撤销 Toast；顶栏新增「屏蔽管理」弹窗管理已屏蔽 UP 主与标签/关键词，持久化至 `<biliProfileDir>/dislike-filter.json`。
  - **MyBili 单 P / 分 P / 合集 / 番剧纯 Go DASH 无损下载（#349 第 5 项，`06b4036`）**：`internal/media/dash_download.go` 新增零 FFmpeg 依赖的 `media.DownloadDASH`，复用 `newDASHPlan`（`ForceMuxedFMP4: true`）与 `sabrDownloadCheckpoint` 将 B 站音视频分离 `.m4s` 流式重封装为标准 `.mp4`（`.mp4.part` 原子落盘、取消清理与多账号大会员高码率流借用）；播放器控制栏新增下载按钮（单 P 直下、多 P 弹出勾选面板），右侧选集抽屉支持多 P、UGC 合集与 PGC 番剧正片（跳过 `Badge == "预告"`）的「选集下载 / 下载全部」，进度统一接入顶栏 `a.dl` 下载面板（`哔哩哔哩` 平台标签）。
  - **番茄小说段评、章评与详情页书评同步（#430，`8fe4b6e`）**：`internal/fq/app_reader.go` 解析加密章节 XHTML `<p idx="…">` 与 `<h1 idx="10000">` 保留官方段落索引 `ParagraphIndices`；`internal/fq/comments.go` 基于 `fq.SignGET` 签名打通番茄 App 段评气泡计数（`/novel/commentapi/idea/list/<itemID>/v1/`）、段评/章评列表（`comment_source=2, group_type=15`）、书评列表（`comment_source=1, server_channel=34, group_type=1, comment_type=2`）及二级楼中楼回复翻页（热门 `sort=1` / 最新 `sort=3`）；阅读器正文段尾内嵌计数气泡（排版面板可一键显隐）、顶栏与章末卡片提供评论抽屉（宽屏 `>= 1080 DIP` 并排停靠、窄屏浮层覆盖，`段评 / 本章章评 / 书评` 三栏切换），书籍详情页新增「书评」弹窗（含评分徽章、阅读时长、附图预览与长评展开），第三方书源保持隐藏。
  - **同进程双屏独立副窗口与 CLI 唤起（#431，`0b57c0e`）**：为规避双进程共享配置目录导致抖音双 WebView 签名密钥互踢掉线，在单进程内新增 `a.splitWin *mygo.Window`（`internal/app/split_window.go`）：分屏栏新增「弹出独立窗口」（快捷键 `Ctrl/Cmd+Shift+T`），将副屏视频舞台或 `MyLive` 多路网格无损迁出至可自由拖去第二块显示器、独立缩放与 `F11` 全屏的原生窗口，主窗口立即恢复 `100%` 宽度；关闭副窗口或点「收回分屏」平滑迁回主窗口右侧分屏而不中断播放；新增 `--new-window` / `--secondary [mode]` CLI 参数并支持 `OnSecondInstance` 单实例转发唤起副窗口。
- **已知局限**：
  - **#429 / #428 / #430 写操作与线上账号边界**：番茄 App 段评/章评/书评本次为只读同步浏览（未开放发评/点赞写接口）；B 站 App 推荐流拉取与番茄三类评论线上接口已通过匿名实测与 `httptest` 单测验证，B 站已登录态 `/x/relation/modify` 线上账号拉黑联动与 App 推荐流个性化权重待真实登录账号日常复核。
  - **#349 下载范围边界**：支持普通单 P、多 P、UGC 合集与无 DRM 的 PGC 番剧 DASH/MP4 流下载，受版权 DRM 保护或仅限特定地区代理解锁的付费番剧以实际可拉取的播放流为准。
  - **#431 双显示器真机目视边界**：`splitWin` 弹出/收回、模式互换与 `--secondary` 单实例转发已通过跨平台 `go vet`（macOS + Windows amd64/arm64）与 7 项状态不变量单测，尚未在物理双显示器桌面上做跨屏 DPI 拖拽与双全屏目视走查。

## 第十一波第一批 Issue 修复：全屏四角露白、清屏底边进度条、摸鱼订阅源 UA、弱网 CENC 预检续期与番茄双端排版（2026-12-09，#436 #426 #425 #433 #432）

- **做了什么**：
  - **浅色主题全屏与网页全屏消除四角露白（#436，`b2bd473`）**：`internal/app/ui.go` 的 `stage`、`albumPicture` 与 `mainVideo.video` 在 `a.theater`（含 `toggleFullScreen` 开启的全屏态）下将 `12 DIP` 圆角归零，同时统一 `hgStage` 与 `biliStage` 在 `a.theater` 展开侧栏时保持舞台 `0` 圆角，避免无内边距舞台四角裁切露出浅色主题白色 `pal.bg`。
  - **短视频清屏沉浸态底边细进度条（#426，`b2bd473`）**：在非直播、非图文短视频开启 `a.clear` 清屏且完整控制栏淡出期间，于舞台最底边绘制 `2.5 DIP` 高的 `PassThrough` 半透明进度细线（播放时按 `30fps` 动画帧平滑推进，不拦截点击，唤起控制栏时按 `1 - alpha` 平滑让位）。
  - **MyTV 订阅源 `okhttp/3.15` User-Agent 协商与回退（#425，`59e17c5`）**：`internal/tvbox/decoder.go` 拉取远程 HTTP(S) 订阅配置时优先携带 `User-Agent: okhttp/3.15`，若拉取或解析失败（排除多仓父配置已解析成功后的子仓错误）再单次回退默认浏览器 `c.ua`；实测 `https://www.y456y.com` 直接解析出 `104` 个站点、Spider JAR 与 `1` 路直播源。
  - **弱网抖音 CENC 加密流预检按字节推进续期（#432 / #408，`59e17c5`）**：修复 `internal/media/proxy.go` 中 `len(opts.DecryptKey) == 16` 分支遗留的 `15s` 固定总超时，统一改为 `withIdleDeadline`（空闲 `12s`、总上限 `90s`），无论是否启用 `vodCache` 均在收到响应头与每个字节块时自动续期，无字节死流仍在 `12s` 报 `context.DeadlineExceeded`。
  - **番茄小说 Android 手机/TV 与 Windows 桌面端排版修复（#433、#432，`2c5eaa2`、`b2bd473`）**：Android 端 `AppViewModel` 与 `ReaderScreen` 按 `isTv` 区分字号范围与默认值（触屏 `14..36sp` 默认 `18sp`，TV `20..44sp` 默认 `28sp`），新增持久化的「版心宽度」三档切换（触屏单侧总边距 `16/24/44dp`，TV `56/120/192dp`），修复 `ReaderMenu` 半透明遮罩点击穿透翻页并适配触屏单行底栏提示；桌面端独立 `MyFanqie` 模式最小窗口宽度从 `960 DIP` 放宽至 `500 DIP`（切回视频模式时识别最小宽度上调、不误触 `autoTheater`）、最大版心宽度上限从 `1200` 提至 `1800`，并在滚动阅读模式已达章末（距底 `<= 2 DIP`）后再次主动下滚时自动加载下一章（过滤惯性滑动防误跳）。
- **已知局限**：
  - **#425 `y456y.com` 站点类型依赖 T3 引擎**：`https://www.y456y.com` 订阅内的 `104` 个点播源均为 `type: 3` JAR Spider 源，配置解析已打通，实际点播检索需桌面端或无头伴侣已启用 Android 源引擎（JVM companion）。
  - **#433 / #436 真机目视边界**：Android 手机端字号/版心档位与 Windows 10 浅色全屏圆角修复已通过 JVM 单测、双变体 Kotlin 编译、跨平台 `go vet` 与无头 UI 几何单测，尚未在 ColorOS 17 手机与 Windows 10 22H2 物理显示器上人工截图复核。

## 无头 Linux / Docker 独立客厅伴侣服务端与响应式 WebUI 管理台（2026-12-09，#416）

- **做了什么**：
  - **纯 Go 无头客厅伴侣守护进程与物理端口/鉴权隔离（#416，`cmd/mydouyin-companion`、`internal/companiond`）**：新增零 GUI / 零 CGO 依赖（`CGO_ENABLED=0` 静态编译 `linux/amd64` 与 `linux/arm64`）的无头伴侣服务；`43220`（TCP）与 `43219`（UDP）仅承载面向 Android TV 的 X25519 + AES-GCM 伴侣同步协议（如实广播 `export`、`history`、`tvbox-engine` 能力，TV 端对网页脚本签名自动回退本机），`43221` 独立监听局域网管理后台并强制校验 32 位随机管理员 Token（`Bearer` / `X-Admin-Token` / `HttpOnly; SameSite=Strict` 会话 Cookie + 状态写接口 CSRF `Content-Type: application/json` 校验）；打通配对码生成与设备解绑、`<dataDir>/Douyin/settings.json`（代理、TikTok 地区、弹幕屏蔽词及 OpenAI 兼容 TTS 参数）、`tvbox.Client` 订阅源/TMDB/T3 JVM 引擎安装启停，以及十平台（B 站、喜马拉雅、虎牙、斗鱼纯 Go 扫码与 PNG 二维码直出，加全十平台多格式 Cookie / 会话导入与登出）。
  - **零外部依赖单文件响应式 WebUI（#416，`internal/companiond/webui`）**：通过 `//go:embed` 内嵌无任何外部 CDN 依赖的响应式暗色管理台（兼容 375px 双手机扫码/导 Cookie 与桌面 NAS 浏览器，含纯 HTTP 局域网剪贴板回退、二维码高亮白框留白与 2 秒自动轮询）。
  - **多架构 Docker 镜像与真实 TV 内核端到端闭环验证（#416，`Dockerfile`、`docker-compose.yml`、`deploy/`、`internal/companiond/e2e`）**：提供 `golang:1.27-bookworm` 静态交叉编译 + `eclipse-temurin:21-jre-jammy` 非 root（`10001:10001`）运行镜像（开箱支持 TVBox T3 Spider 引擎与 `/healthz` 探针）及 NAS 部署指南；新增真实 `internal/core.Start` Android TV 内核与 `companiond` + `webui` 的端到端联调单测，验证配对、配置、TVBox 订阅源、多平台登录态与观看历史双向合并全链路。
- **已知局限**：
  - **无头环境不捆绑 Chromium 浏览器**：`mydouyin-companion` 不宣告 `web-eval` 与 `yt-sign`，由 Android TV 本机系统 WebView 与纯 Go 签名自动回退处理；暂未在本机无 `docker` CLI 环境下实跑一次 `docker build`，已通过 `Dockerfile` 语法不变量检查与双架构 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64/arm64` 静态编译校验。
  - **TTS 范围边界**：v1 在 WebUI 支持持久化与同步 OpenAI 兼容 TTS 接口参数（`apiUrl` / `apiKey` / `model` / `voice`），不在容器内内置本地大体积语音合成模型。

## 抖音 / TikTok / 本地短视频长作品简介「展开 / 收起」可滚动阅读修复（2026-12-09，#424）

- **做了什么**：
  - **长作品简介按截断检测展示「展开 / 收起」与滚轮隔离（#424）**：核对确认抖音与 TikTok 上游接口返回的 `Video.Desc` 原本就是完整无截断文案，此前仅因 `descText`、`ui.go` 与 `dy_local.go` 写死 `MaxLines(2)` 且无展开入口导致超过两行的正文无法阅读。现统一通过 `captionDesc` 与 `descTextAt` 检测段落 `.Truncated()`（短简介不显示按钮）；超两行时显示「展开」，点击后在半透明深色底衬内展开为最高不超过舞台高度 `42%`（上限 `280 DIP`）的可滚动完整富文本（保留全部 `#话题`、`@某人` 点击与文本框选复制），展开期间固定底栏浮层不自动渐隐、指针位于展开框内滚动滚轮仅滚动简介而不误切下一条视频，底部常驻「收起」且切视频时自动折叠。
- **已知局限**：
  - 展开态滚轮隔离按指针位于展开简介浮层矩形内生效；在浮层外上方画面区域滚动滚轮仍保持正常的上下切视频体验。

## 第十波新提 Issue 修复与体验对齐：MyBili 网页/Cookie 登录、番茄云进度与自动阅读提速、抖音验证风暴/macOS 直播秒开、红果桌面「相关作品」（2026-12-09，#418 #419 #420 #421 #422 #423）

- **做了什么**：
  - **MyBili Cookie 导入与内置网页登录（#418，`c69a372`）**：`internal/bili` 新增 `ImportCookie`（兼容 HTTP `Cookie` 请求头、Cookie-Editor JSON 数组/对象、Netscape `cookies.txt` 与换行键值对），经 `/x/web-interface/nav` 校验通过后无损写入多账号库（失败不污染现有账号）；`biliLoginDialog` 升级为「扫码登录 / 网页登录 / Cookie 登录」三标签（同时支持首次登录与 `+ 添加账号`），网页登录加载静音独立 `mygo.WebView` 自动提取 `.bilibili.com` Cookie 与 `ac_time_value`。
  - **番茄小说跨端云进度自动推进与防旧章回写（#422，`a8def6e`）**：`AutoSyncCloudProgress` 默认开启（保留显式关闭持久化），`Store.MergeCloudProgress` 在云端进度更新时直接推进书架卡片与续读定位的 `LastItemID`/`LastOrder`/`LastTitle`/`LastReadAt`（本地更新时保留本地）；`read_history` 切换为 `full_field=true`、拉取上限扩至 4 页（200 本），补充提取 `book_shelf_info` 与 `multidetail` 上的阅读进度字段并联动缓存目录补齐章号；修复打开未推进的旧保存章节时刷写 `LocalReadAt` 与退出时反向上传旧进度覆盖手机端进度的陷阱，手动「同步」显式展示 `read_history` 异常。
  - **番茄小说自动阅读提速至 `2000 字/分`（#420，`a8def6e`）**：上限从 `300` 提至 `2000 字/分`，翻页最短停留阈值降至 `0.35s`（高速档 `50ms` 轮询），新增 `10/25/50/100` 自适应分段步进与「慢 100 / 中 200 / 快 450 / 极速 900」四档预设。
  - **Windows 抖音搜索/评论验证死循环修复与 macOS 推荐直播秒开（#421、#419，`9d461bd`）**：为 `page`、`sheet`、`thread` 增加 `verifying`/`verifyHold` 门控并拦截 `ui.List` 空网格在 `p.msg != ""` 时每帧重调 `a.more(p)` 的 150ms 请求风暴，按目标去重 `verifyFor` 队列；`passVerification` 改为解析探测响应 JSON（剔除 HTTP 200 下 `status_code != 0`、`verify_data`、`search_nil_type=verify`、`X-Vc-Bdturing-Parameters` 等假通过载荷），并将无真实鼠标移动时的单次预热合成移动扩展至全平台 WebView；推荐流已携带新鲜直播流地址的卡片标记 `liveFreshAt` 直接起播（失败再回退 `LiveRoom`），macOS `live_darwin.go` 启用 `fragStartBack = 2000` 复用 CDN GOP 突发缓存（实测 `AVPlayer` `WaitReady` 从 `1.55s–2.10s` 降至 `291ms–376ms`，0 卡顿）。
  - **红果桌面端「相关作品」与播放页「简介」内嵌「原著 → 改编作品」清单（#423，`355d7d7` + follow-up）**：将 TV 端 `#399` 的同系列多季、原著定位与同原著/同名改编聚合下沉为 `internal/hg/related.go` 的共享 `hg.ResolveRelated`（删除 `mode_hongguo.go` 256 行重复逻辑）；桌面端红果详情页新增「相关作品」区块，播放页与「刷剧」侧栏抽屉保持清爽四标签（`选集 / 简介 / 评论 / 弹幕`）并将番茄原著卡片（支持一键跳 `MyFanqie` 阅读）、含「正在观看」标记在内的完整改编清单（标注「真人短剧 / 漫剧」、集数、演员与热度，点击直接切剧播放并同步 `刷剧` 队列）及「同类型漫剧推荐」直接内嵌在「简介」底部，离线/超时静默降级不报错。
- **已知局限**：
  - **#422 超长历史未在书架且滑出前 200 条边界**：若某本书既不在云书架内、又在手机阅读历史中排在 200 本之后，首次同步不会扫到该书进度；常规在架或近期阅读的 200 本内书籍均已覆盖，仍需真实双端番茄账号联调核对 `full_field=true` 字段表现。
  - **#421 / #418 Windows 真机 WebView2 交互边界**：`verifyProbePassed` 与 `biliLoginDialog` 内置 WebView 登录已通过跨平台 `go vet` 与单测，尚未在 Windows 11 真机上实走一次字节跳动滑块验证码与 B 站国际版账号网页登录。
  - **#423 上游未挂 `RelatedNovel` 的异名改编边界**：与 TV `#399` 一致，若两部同源改编剧在红果上游均未返回 `RelatedNovel` 字段且剧名核心词完全不同，服务端搜索无法自动归并进同一原著清单。

## 第九波第二批体验与安全增强：手机沉浸式状态栏播放、TV 设置分类/平台显隐与 Windows TikTok DPAPI 加密的已知局限（2026-12-09，#407 #414 #404）

- **做了什么**：
  - **Android 手机端（`!isTv`）沉浸式可见状态栏全屏播放（#407，`5f2cf4e`）**：`MainActivity` 仅在 `!isTv` 分支开启 `WindowCompat.setDecorFitsSystemWindows(window, false)`、透明系统栏、刘海屏 `LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES` 与浅色状态栏图标，保持状态栏常显；移除 `TouchShortFeed` 与 `TouchLongPlayer` 视频舞台容器上的 `safeDrawingPadding()`，新增 `touchShortVideoScale` 在 `9:16..9:21` 竖屏手机上对竖屏短剧启用 `RESIZE_MODE_ZOOM` 消除顶部黑带与左右黑边（横屏片源与平板维持 `FIT`），并为清屏态顶部状态栏补齐轻薄渐变衬底与弹幕/音频/阅读页安全区内边距。
  - **Android TV 设置页四栏分类与平台显隐管理（#414，`e95cb57`）**：`internal/core/settings.go` 与 `TvSettings` 向后兼容新增 `hiddenModes`、`newModesDisabled`、`knownModes`（至少保留 1 个启用平台，隐藏当前或默认平台时自动平滑回退首可见平台，开启「新增平台默认隐藏」后未来新版本出现的新平台自动归入隐藏）；`ModeGroups`、`ModePickerOverlay` 与 `Rail` 按可见平台自动折叠多模式组或隐藏整组；`SettingsPane` 整理为「通用与播放 / 弹幕与字幕 / 平台管理 / 平台与账号」四标签，隐藏某平台时同步隐藏其专属设置与账号项。
  - **Windows MyTikTok 零 CGO DPAPI 会话加密与平滑迁移（#404，`2bad6d6`）**：`internal/tiktok` 基于 `golang.org/x/sys/windows` 实现绑定当前 Windows 用户的 `CryptProtectData`/`CryptUnprotectData`（带独立熵值，解密后擦除明文缓冲），落盘前在内存完成加密并原子写入 `TikTok/cookies.dpapi`（临时与正式文件均无明文）；启动时自动校验迁移旧版 `cookies.json` 并在读回解密比对一致后清理旧明文文件（失败保留原文件下次重试，加解密或落盘异常显式报错且绝不静默回退明文）；退出登录同步清理磁盘四文件与 WebView `tiktok.com` 全站 Cookie；`companionExport` 改为内存解密导出至端到端加密的伴侣同步载荷。
- **已知局限**：
  - **#407 极细长带鱼屏手机边缘裁切与真机目视边界**：`9:16` 短剧在 `9:20` 等细长竖屏手机上采用等比 `ZOOM` 铺满宽与高，左右边缘各有约 `5%–10%` 画面自然出界（与红果原生 App 一致，宽画幅视频仍保持完整 `FIT`）；尚未在多品牌异形挖孔屏 Android 手机真机上逐台截图核验。
  - **#414 全局聚合搜索范围边界**：隐藏平台当前收起 TV 端模式切换器、侧栏同组切换、默认启动项及设置/账号项，尚未在 `internal/core` 全源聚合搜索（`在所有来源中搜索`）服务端强制剔除已隐藏模式。
  - **#404 保护边界与其他模式范围**：Windows DPAPI 保护范围为配置文件或备份目录被复制到其他设备/用户时的静态凭据隔离，同 Windows 登录用户权限下的本地进程仍属同一信任域；本次按 `#404` 仅覆盖 `MyTikTok`（macOS/Linux 维持 `0600` 文件存储，`Douyin`/`huya`/`douyu` 暂未切换 DPAPI）。

## 第九波第一批高频修复：红果清屏弹幕、喜马拉雅历史、弱网播放、Windows 三键热区、TV 自更新与伴侣固定端口的已知局限（2026-12-09，#405 #413 #408 #412 #410 #417）

- **做了什么**：
  - **红果清屏保留「弹」按钮对弹幕的独立控制（#405，`2f61938`）**：解除 `hg_player.go` 与小窗 `ui.go` 中红果弹幕层对 `!a.clear` 的硬绑定；清屏仅负责隐藏左上角剧名并在自动切集时保持底栏静默，弹幕显隐交由「弹」开关单独决定。
  - **喜马拉雅云端历史切至 `nyx` 同步库并补齐左栏「我的 / 历史」（#413，`7695055`）**：`Client.History` 改为分页读取官方多端共用的 `/nyx/v1/history/query/android`（兼容 `type` `1`/`9`、过滤 `deleteTime > 0` 并按专辑保留最新记录，仅在异常时回退 `/fmobile-playhistory`），同时将左栏导航更新为直观的「我的」与独立「历史」入口。
  - **弱网（50–150 KB/s）防重开死循环与 B 站超时自动降档（#408，`6a5bcb2`）**：`internal/media` 本地代理追踪上游实时字节推进并将 `mp4Split.fetchBlock` 的 15 秒固定总超时改为有字节推进即续期的空闲超时且逐块即时刷出；`streamPlayer` 在底层仍有字节流入时抑制 10 秒无画面重开（上限 60 秒，0 字节死流维持 10 秒重开）；MyBili 会话级保持用户手动所选清晰度，并在高码率 DASH 索引拉取超时后自动跳过同档编码、向下降一档重试。
  - **Windows 标题栏三键命中框收紧与右上角缩放边透传（#412，mygo `faca4c9a`）**：`mygo` 的 `internal/windows/titlebar.go` 将三键命中区收紧至 `36×28 DIP` 视觉圆角胶囊，非最大化可缩放窗口在顶边与关闭键外侧右边缘返回 `HTTOP`/`HTTOPRIGHT`/`HTRIGHT` 并转发非客户区按下事件至主窗口，胶囊外空白返回 `HTTRANSPARENT`，最大化状态下保留屏幕顶/右边缘贴边命中，已推送并接入 `go.mod`（`v0.11.2-0.20261209033438-faca4c9a7a4f`）。
  - **Android TV 自更新改走 `PackageInstaller.Session` 与包预检（#410，`8ad2bd7`）**：`ApkInstall` 先经 `getPackageArchiveInfo` 校验包名与归档完整性，再由本进程将已校验 APK 流式写入系统 `PackageInstaller.Session`（`openWrite` + `fsync` + `commit` + `ApkInstallReceiver` 拉起确认页），避免切后台后 `FileProvider` 进程被回收或 `cacheDir` 清理导致「解析安装包异常」；`ACTION_VIEW` 兜底路径同步补齐 API < 24 下 `dataDir` 可执行权限遍历。
  - **桌面客厅伴侣固定默认 TCP 端口 `43220` 持久化（#417，`e3277ab`）**：`companion.Server` 默认优先绑定 `companion.json` 已保存端口或 `DefaultPort`（`43220`）并落盘（端口冲突时回退临时端口且不覆盖原配置），同时支持 `MYDOUYIN_COMPANION_PORT` 环境变量覆盖，配合 `v0.2.99` TV 端「手动输入地址」即可跨网单 TCP 端口稳定转发。
- **已知局限**：
  - **#412 Windows 真机拖拽手感待复核**：`faca4c9a` 已接入 `go.mod` 并通过双架构交叉编译与 16 项多 DPI 命中几何单测，待在 Windows 11 真机上复核右上角拖拽缩放与 Snap Layout 悬停手感。
  - **#408 极弱网与跨国 CDN 物理带宽上限**：当真实带宽低于当前平台最低档视频码率（如 360P/540P 仍高于 50 KB/s）时，首帧虽不再被 10 秒死循环掐断，播放中途仍需正常等待缓冲；B 站手动清晰度当前为会话级记忆，重启应用恢复默认策略。
  - **#410 / #413 真机联调边界**：`PackageInstaller.Session` 安装确认弹窗与异常状态回调已在 JVM 单测与双变体（标准版 + API 22）编译验证，尚未在 32 位 `armeabi-v7a` 物理电视盒上实装走查；喜马拉雅 `nyx` 历史分页未在超长历史账号上压测多页翻页。

## 第八波红果漫剧详情页推荐与「上新」日历类型筛选的已知局限（2026-12-09，#401 #402）

- **做了什么**：
  - **红果漫剧详情页「相关推荐」优先显示漫剧（#401，`4ba7b24`）**：实测确认红果漫剧 `GetSeries` 返回 `ContentType = 1004`（`motion_comic`，而 `Category` 为题材名），且漫剧调 `SeriesRecommend` 时上游仅返回 `ContentType = 1` 的通用真人剧列表，同时 `hgSwitchSeason` 切季重建 `p.series` 会丢弃原季 `ContentType`。现于 `hgPage` 与 `hgDetailCacheEntry` 持久化 `isComic` 与 `recFallback`、切季保留 `ContentType` 与漫剧身份，并按「`SeriesRecommend` 中的漫剧 → 本地已缓存的发现『漫剧』列表 → 实时拉取 `Discover("漫剧")` → 按题材关键词 `Search(..., hg.SearchComic)`」依次补充漫剧推荐、异步 `GetSeriesBatch` 补齐封面热度、剔除当前剧及同系列全部季；仅当所有漫剧来源均无结果而回退通用推荐时，将底部标题标为「更多好剧」（`More Dramas`）。
  - **红果「上新」日历按全部 / 真人剧 / 漫剧筛选（#402，`ab789fd`）**：实测确认上游 `NewReleases`（`/reading/user/subscribe/list/`）不支持服务端类型参数且漫剧 `categories` 不含「漫剧」字样，但原始 JSON 已携带精确类型（已上线剧集为 `subscribe_data.content_type`，未上线预告为 `detail_schema` 中的 `video_content_type`，`1` 为真人短剧、`1004` 为漫剧）。现于 `internal/hg` 在同一次 `NewReleases` 响应中零额外请求提取并回填 `Series.ContentType`（缺失时由 `GetSeriesBatch` 异步补全并缓存），在「上新」日期栏正下方新增「全部（默认）/ 真人剧 / 漫剧」筛选胶囊：切换日期严格保留筛选选中态，过滤结果不足 12 部且有下一页时自动续拉（上限 8 页，避免第 1 页全为真人剧时点「漫剧」首屏空白），无匹配条目时展示对应类型的空状态文案。
- **已知局限**：
  - **#401 无显式标记漫剧与候选多样性边界**：若用户从非漫剧入口打开一部既无 `ContentType = 1004` 又无漫剧关键词标签的漫剧，前端无法仅凭上游响应识别其漫剧身份，会展示原始 `SeriesRecommend`；因平台无专属「相似漫剧」接口，补充顺序优先复用本地「发现 → 漫剧」缓存，不同漫剧详情页可能共享部分热门漫剧候选（已排除当前剧与同系列各季）。
  - **#402 未来预告新类型编码与自动补拉上限边界**：未来预告日期中出现的非 `1004` 新编码（实测见 `video_content_type = 1002` 虚拍短剧与 `1007`）当前归入「真人剧」组，若后续上游将新编码划归漫剧体系需在 `hgClassifyNewSeries` 补充常量；单日期自动续拉安全上限为 8 页，极端情况下前 8 页全为另一类型时需继续向下滚动触发按需翻页。

## 第七波红果片尾尾音、发现热度/TV 相关作品与 MyBili 快捷键/播放列表的已知局限（2026-12-08，#398 #400 #399 #395 #397）

- **做了什么**：
  - **红果短剧片尾对白完整排空（#398，`db20ab1`）**：移除 `hgPlayer.ended` 提前 `300ms` 判完捷径并改走 `Live.Ended()` 统一真相源（距末尾 `500ms` 内位置静止满 `1.5s` 才触发死锁兜底，片尾 2s 轮询提至 `100ms`）；修复 Windows `splitAudio` 在视频末帧静止 `200ms` 后误调 `s.p.Pause()` 掐断尾音、`mp4Sound`/`splitDecoder` `250ms` 窄 EOF 容差误触发 `restoreNative`、以及 `AudioDecoder.Read` 在 `mfStreamFlagEOS` 同帧丢弃尾包的问题。
  - **红果桌面「发现」封面热度与 TV「相关作品」（#400、#399，`9f4a0cd`）**：因发现页上游原始 JSON 不含 `hot_score`，`hgLoadDiscover` 首屏直出卡片后按 10 部一批经 `GetSeriesBatch` 异步补齐热度与集数/分类并回写缓存，封面统一为左下集数/状态 + 右下热度（无热度留空）；TV 端 `hongguoMode.Detail` 在 4s 预算内并发聚合「同系列多季 → 同原著/同名不同版（带主演与热度）→ 相关推荐」，并在 TV 红果播放页操作坞与侧边抽屉（`选集 / 相关作品 / 评论`）及详情页支持一键切剧播放。
  - **MyBili 网页快捷键同步/改键与稍后再看/收藏夹播放列表（#395、#397，`74b8ccf`）**：`scopeBili` 补齐 13 项快捷键（`F` 全屏、`Shift+T` 宽屏、`Q` 点赞、`Shift+Q` 三连、`C` 投币、`E` 收藏、`B` 弹幕、`Shift+M` 静音、`L` 稍后再看、`G` 关注、`P/PageUp` 与 `N/PageDown` 上下条、`Cmd+[`/`Alt+Left`/`Backspace` 返回上一页）并接入「设置 → 快捷键」持久化改绑；稍后再看与收藏夹新增 `biliPlaylist`（支持顺序 / 倒序 / 确定性 PCG 随机洗牌、顶栏一键起播或单卡直开自动挂队列、侧栏播放列表面板、底栏上下条切换、分页续拉与多 P 播完自动连播）。
- **已知局限**：
  - **#398 Windows 真机听感与其余播放器边界**：`split_ending_windows_test.go` 已通过 Windows 双架构交叉编译，但 `msi` 离线尚未在 Windows 真机跑 WASAPI + Media Foundation 真片 `1.5x` 听感复核；本次仅调整 `hg_player.go`，`bili_player.go`/`rr_player.go`/`tv_player.go` 暂维持原有结束判定。
  - **#400 / #399 上游字段与真机焦点边界**：发现页热度依赖二次批量查询，弱网或限流时右下角自然留空；若同本小说的不同改编短剧启用了完全不同的剧名且上游未挂载 `RelatedNovel`，不会自动归入「同原著不同版」；TV 侧边抽屉标签切换焦点尚未在物理电视上目视走查。
  - **#395 / #397 默认避让键位与快照边界**：因 `W`（全局保留上下切换）、`D`（通用快进）、`T`（分屏）、`M`（切模式）已被全局/通用层占用，B 站投币/弹幕/宽屏/静音默认采用 `C` / `B` / `Shift+T` / `Shift+M`（可在设置中按需交换，`W` 除外）；播放器已挂载的「稍后再看」列表为进入时快照，移除条目后重进列表即可同步。

## Android TV 番茄小说账号登录、客厅伴侣同步与云端书架闭环的已知局限（2026-12-08，#394）

- **做了什么**：
  - **TV 端账号入口与网页登录**：解除 `SettingsPane` 对 `Mode.FANQIE` 的排除，在侧边栏（`Rail.kt`）补齐当前模式账号入口、在番茄空书架补齐未登录引导按钮；`WebLoginSite` 新增 `FANQIE`（登录页 `https://fanqienovel.com/main/writer/login`，Cookie 域 `https://fanqienovel.com/`）；纯遥控器电视端（`isTv == true`）点击无原生扫码接口的模式（番茄小说、TikTok）直接弹出手机扫码辅助登录弹窗（指引手机导入 Cookie、桌面伴侣一键同步或外接鼠标网页登录），并在收到 `auth.updated` 后自动关闭并刷新；伴侣配对与同步完成后同步刷新 `auth`、模式状态与全部频道缓存。
  - **手机扫码助手（`/remote`）**：补齐番茄小说 Cookie 导入下拉项、搜索标签，以及 `fanqienovel.com/page/<bookID>` 链接直达识别。
  - **Go Core 番茄认证持久化与云端书架/进度闭环**：新增 `fq.FileSecretStore`（`0600` 原子写入，退出登录自动清理文件），接入 `fanqieMode` 与 `sessionFiles[ModeFanqie]`；实现 `Info`、`Auth`、`ImportAuth`、`Logout`，导入后校验会话并自动同步云端书架与阅读进度，访问书架频道带 60s 冷却自动拉云端书架，保存阅读进度时异步上报云端。
  - **桌面客厅伴侣导出与 TV 无损合并导入**：桌面端 `companionExport` 纳入 `Douyin/fanqie/fanqie-shelf.json` 并从钥匙串（单测走注入钩子，不触发系统弹窗）导出 `Douyin/fanqie/fanqie-session.json`；TV 端 `importFiles` 对 `fanqie-session.json` 按 `0600` 原子落盘、对 `fanqie-shelf.json` 走 `fq.Store.ImportJSON` 时间戳无损合并。
- **验证到哪一步**：
  - `gofmt -l` 全部变更 Go 文件输出为空；`go vet . ./internal/...`、`GOOS=windows GOARCH=amd64 go vet`、`GOOS=windows GOARCH=arm64 go vet` 全绿；`go test -short . ./internal/...` 全包通过（含新增 `TestFileSecretStore`、`TestFanqieAuthImportCloudShelfProgressAndRemote`、`TestCompanionSyncFanqieSessionAndLosslessShelfMerge`、`TestCompanionExportIncludesFanqieSessionAndShelf`）。
  - Android TV `./gradlew compileDebugKotlin testDebugUnitTest --no-daemon`（116/116 通过，含新增 `WebLoginSite.FANQIE` 与 `PhoneRemoteTest` 用例，并同步修正基线 10 模式下的 `ModePickerTest` 末尾枚举断言）与 `-Papi22=true compileDebugKotlin --no-daemon` 双包全绿，随后已彻底清理 Gradle/Kotlin/adb 守护进程。
- **已知局限**：
  - **真实已登录番茄账号端到端未实测**：云端书架拉取、云端阅读进度合并与异步上报仅通过本地 mock 服务验证，尚需真实已登录番茄账号走通一次实机联调。
  - **纯遥控器 TV 端无官方原生扫码接口**：番茄小说未开放 TV 扫码登录协议，纯电视遥控场景依赖手机扫码助手导入 Cookie、桌面伴侣一键同步或外接鼠标使用内置网页登录。
  - **真机/模拟器 UI 与遥控器焦点未目视走查**：本次未重编 `libmydouyin_core.so` 安装到 Android TV 模拟器或真机上做端到端视觉与焦点验证。

## 第六波全平台功能增强与稳定性修复的已知局限（2026-12-08，#385 #369 #379 #383 #386 #388 #384 #387 #389 #390 #391 #392 #393）

- **做了什么**：
  - **TV 模式切换双行网格与纯 Spider 源搜索诊断（#385、#369，`db1738d`）**：`ModePickerOverlay` 改为每行最多 5 张的居中双行网格（首帧全量组合）+ 3 帧焦点重试；TV 端无安卓源引擎/未配对伴侣搜索纯 `type: 3` Spider 订阅时返回精准 `need_companion` 引导。
  - **MyTV 内置播放器 MKV 多音轨与内嵌文本字幕（#379，`60ae316`）**：解析 EBML 音轨/字幕元数据并在分片重封装同一趟扫描中实时提取 `UTF-8`/`ASS`/`SSA`/`WEBVTT`（含 zlib 解压与 ASS 绘图/样式清理），底栏新增「音轨」无缝切轨续播菜单与「字幕」内嵌轨选项。
  - **Windows 弹窗避让三键、MyLive `300%` 音量与番茄自动阅读（#383、#386、#388，`5092307`）**：`hubOverlay` 与 `settingsDialog` 接入 `dialogSafeSize` 避让 Windows 右上角原生三键热区；MyLive 关闭无元数据直播默认 `-6 dB` 压限并将单元格音量放开至 `0%–300%`（含 `100%` 一键重置）；番茄阅读页新增 `50–300 字/分` 滚动/翻页双模式自动阅读。
  - **Windows ARM64 原生构建与桌面 CLI 支持（#384 `abed72e`、#387 `f2d436c`、`7d5a1d2`）**：默认发版矩阵加入 `windows/arm64`（过滤非 `windows-amd64` 裸 `MyDouyin.exe` 防发布冲突）、官网与 `install.ps1` 自动识别 ARM64、TVBox 引擎支持 Prism x64 Java 回退；桌面端支持全十模式 CLI 唤起与单实例转发（`mydouyin hg <剧名>` 自动搜索开播，以及不抢焦点的 `toggle`/`pause`/`next`/`prev`/`mute` 后台控播）。
  - **番茄云端阅读进度同步、MyBili 多账号借用大会员高清流、抖音双击空格点赞与加载加速、Windows 原生回退防卡死（#389 `812fe57`、#390 `fcb5d8e`、#391+#392 `e4d9f35`、#393 `bfcf9ad`）**：番茄书架同步双向拉取/上报 `read_history` 与 `read_progress` 并在阅读页提示跨端新进度；MyBili 无损迁移多账号存储并自动借用大会员账号拉取 4K/高码率流（失败自动回退、清晰度菜单提示借用账号）；抖音支持双击空格点赞爆红心、本地代理 `24 MiB/64 MiB` 分块内存缓存（含 CENC 解密流）、32 连接池与重试、`HEAD` 预热、倒数第二条翻页预取及 Seek `300ms` 缓冲胶囊；Windows `restoreNative` 改为后台异步建流 + `mp4Split` 回退前置停用与 `fetchBlock` 半块断流断点续拉。
- **已知局限**：
  - **#379 MKV 轨道边界**：`PGS`/`VOBSUB` 位图字幕与 `DTS`/`TrueHD` 音轨当前安全跳过不渲染，仍需外置播放器；多音轨与内嵌字幕枚举仅覆盖经本地代理转封装的 MKV（原生 MP4/HLS 多音轨暂未接入）；Windows Media Foundation 真机切轨听感待实机复核。
  - **#383 / #386 / #388 桌面细节边界**：`dialogSafeSize` 本次接入了观看历史/全局搜索与设置弹窗，其余独立小弹窗（如更新、下载弹窗）未改；MyLive 在走原生 HLS（`AVPlayer` / `IMFMediaEngine`）而非软件音频管线的流上，底层硬件播放器音量仍钳位在 `1.0`（但已消除 `-6 dB` 压限）；番茄自动阅读开启期间为支持点击正文空白暂停/继续会暂时关闭正文划词选中，且速度档位保持会话级记忆不跨重启自动滚。
  - **#384 Windows ARM64 真机未实测**：双架构 NSIS 安装包（PE `0xaa64`）与 `publish-release.sh --dry-run` 已在 Mac 实跑通过，尚未在骁龙 Windows 11 ARM64 物理真机上实测 Media Foundation 硬解、自更新与 Prism 转译 JRE 表现。
  - **#387 CLI Windows 控制台子系统限制**：Windows GUI 子系统（`-H=windowsgui`）下从 cmd/PowerShell 直接运行 `--help`/`--version` 默认不附着父控制台标准输出；真窗口双进程转发与托盘/老板键唤起待真机走查。
  - **#389 / #390 线上真账号联调边界**：番茄云端阅读进度读写（书架同步默认拉前 2 页共 100 条近期记录）与 B 站双账号（普通号 + 大会员号）线网真流借用均基于 `httptest.Server` 完整验证，待真实双端账号实机走查；非活跃状态的大会员账号不会在后台轮询刷新 Cookie，过期时自动回退当前活跃账号。
  - **#391 / #392 / #393 桌面播放边界**：双击空格采用「首击 0 延迟翻转、250ms 内次击还原」方案，极慢速双击可能有百毫秒级瞬时停顿；代理 `24 MiB` 分块缓存仅针对单文件 HTTP Range 点播流（普通 MP4 与 CENC MP4）；`#393` 的 4 项 Windows Media Foundation 真机单测（`split_restore_windows_test.go`）因测试机 `msi` 当前离线（`Tailscale offline`）仅完成双架构交叉编译，待 `msi` 上线后补跑。

## 第五波回归修复：Windows 后台省电与回环直连、TV 短视频单容器舞台与客厅伴侣 5G 发现的已知局限（2026-12-08，#372 #258 #267 #265 #373）

- **做了什么**：
  - **Windows 最小化/托盘省电停视频解码与还原对齐（#372，mygo `b8242a09`、MyDouyin `ad847db`）**：`mfEngine` 仅在 `unseenGrace`（`2s`）内维持 `100ms` `OnVideoStreamTick`，超过 `2s` 无 `Frame()` 取帧即进入 `dormant` 省电态并退出后台 tick 协程；音画合一单流由 MF 内部继续播声音、还原首帧通过 `SetPlaybackRate(rate*1.001) → SetPlaybackRate(rate)` 解除 MFT 1fps 关键帧丢弃态；音画拆轨纯画面流在 `dormant` 时直接 `enginePause` 并切到 `splitAudio` 音频主时钟推进进度、循环与结束检测，还原窗口时立即将视频引擎 `Seek` 到当前音频位置。
  - **Windows 系统代理下 MF 回环直连加固与诊断（#258，mygo `b8242a09`、MyDouyin `ad847db`）**：`IMFMediaEngine` 与 `IMFSourceReader` 的回环属性存储同时写入 `MFNETSOURCE_PROXYLOCATORFACTORY`、`MFNETSOURCE_PROXYSETTINGS = MFNET_PROXYSETTING_NONE`、`MFNETSOURCE_PROXYRERUNAUTODETECTION = 1` 与 `MFNETSOURCE_PROXYBYPASSFORLOCAL = 1`，补齐 `QueryInterface` `AddRef` 与代理回调计数；`MF server not found` 日志新增实际交给 MF 的回环 URL、`localProxy` 监听地址及代理定位器回调次数。
  - **Android TV 短视频单容器舞台与首帧封面生命周期（#267、#265，`ff26920`）**：拆除 `ShortFeedScreen` 横竖双分支（`Row` / `Box`），统一为单 `Box` + `shortStageLayout` 自适应几何（消除 `640×360dp` 等低逻辑宽度屏幕挤压与横竖切条销毁重建 `SurfaceView`）；`ActionDock`、`SideDrawer`、`PlaybackOptionsPanel` 移出 `AnimatedVisibility` 直接渲染在舞台之上、锁定背景焦点并带 3 帧焦点重试；切条/切集瞬间 `prepareSwitch` 立即停掉旧流音画，首帧前铺纯黑底 + `alpha = 1f` 不透明封面，监听 `onRenderedFirstFrame`（带 `>= 150ms` 播放推进兜底）撤除封面并刷新 `requestTransparentRegion` 打孔。
  - **客厅伴侣 5G 同频发现回退与 TV 手动地址配对（#373，`be4f049`）**：桌面端 mDNS 改为遍历活跃组播网卡逐一监听；`Discover` 在 `350ms` 内未收到广播/组播响应时自动对本机前 2 个掩码 `>= /24` 的私有局域网段单播探测 `:43219`；桌面端「设置 → 客厅伴侣服务」展示本机局域网 `地址 <IP>:<端口>`；TV 端「桌面 / NAS 伴侣」新增「手动输入地址」面板（支持仅填 `IP` 自动单播查端口或填 `IP:端口` 直连）。
- **验证到哪一步**：
  - MSI（Win11 `22621`，Intel Arc + RTX 4070 Laptop）实测 1080p60 后台 `GPU Engine(*engtype_VideoDecode*)` 占用从旧版 `13.0%–13.5%` 降至 `0%`；还原后单流 60fps 源出帧 `[45, 60, 61]` fps、拆轨 30fps 源首帧延迟 `17ms` 且出帧 `[30, 30, 30]` fps；回环 HLS 打开触发 `directProxyLocator` 回调 5 次并正常出帧，`mygo/ui/video` 10/10 与 `internal/media` 定向 9/9 单测全绿。
  - Mac 本机全仓 `go vet`、Windows 交叉编译、`go test -short . ./internal/...`、`internal/companion` 与 `internal/core` `-race` 单测，以及 `tv/android` `:app:compileDebugKotlin` + `testDebugUnitTest`（109 项 JUnit 单测）全绿。
- **已知局限**：
  - **#258 Win11 26H2 (`26300`) + Mihomo 现场未直接复现**：MSI 为 `22621`，未在 `26300` 开启 Mihomo 系统代理下端到端复测；若仍触发 `0xc00d0035`，新版 `MF server not found` 日志可直接从回环 URL、监听端口与 `locator_calls` 计数分辨拦截位置。
  - **#372 拆轨还原首帧 1–2 帧过渡**：`Live.Sync()` 在还原后的第 2 帧触发 `vp.Seek(audioPos)`，叠加约 `17ms` seek 落地，总计约 `33ms` 对齐画面，音频全程不中断。
  - **#267 / #265 未在海信 VIDAA 投影仪真机与模拟器真流上点按**：本次未重编 `libmydouyin_core.so` 进模拟器跑真流，UI 渲染与 `SurfaceView` 打孔刷新待打包 APK 后在模拟器及海信 VIDAA Android 11 真机复核。
  - **#373 彻底 AP 客户端隔离限制**：若路由器在 5G 频段连无线客户端之间的单播 UDP/TCP 一并隔离，自动单播回退与手动输入地址仍会被路由器阻断，需关闭路由器 AP 隔离或改走有线/跨频段；自动单播回退不扫 `/16` 宽网段与 Tailscale `100.64.0.0/10`（此类网络用「手动输入地址」填完整 `IP:端口` 直连）。

## MyLive 交互整理与虎牙原生扫码的已知局限（2026-12-08）

- **做了什么**：顶栏只留布局与全局静音，右侧按 `topRightX` 让出主题/置顶/账号/设置，窄窗口布局按钮只留图标；「弹幕」「互动」「分屏」移出顶栏（分屏本在品牌菜单）。每格底栏改成与 B 站直播同款渐变条、鼠标静止 2.5 秒自动隐藏：左侧播放、弹、弹幕设置，右侧线路、适应/铺满、小窗、网页全屏、互动（最右下角，三态：开到本格 / 切到本格 / 收起）。格子画面双击放大（单屏时网页全屏）、滚轮调本格音量、右键菜单；多宫格焦点格描边，「与 #1 主画面互换」不重新缓冲；所有布局都能开本格音量滑块；`1x2/2x1` 不再丢线路按钮。MyLive 接入小窗（滚轮/↑↓ 在有直播的格子间切换）。快捷键 H/Y/J/Space 走通用 `playerKeys`，X 互动、Enter 互动并聚焦输入框、B 本格弹幕、P 小窗、Shift+=/- 调本格音量。账号入口按焦点格平台直达并在登录成功后自动关窗，锁定画质可点去扫码，B 站只读互动栏有「去登录」。左栏点主播优先填空闲格；订阅/分组删除改为二次确认；「返回订阅」与 Esc 清空搜索词。虎牙扫码改为 Go 直接调 `udblgn.huya.com` 的 `getQrId → getQrImg → tryQrLogin`，不再从隐藏 WebView 截二维码。
- **验证到哪一步**：全仓 `go test -short . ./internal/...` 与 `go vet` 通过（`TestBiliPhase3DynamicMineSpacePGCAndLive` 全量跑时偶发超时一次，单跑 5/5 通过，与本次改动无关）；虎牙接口用真请求拿到 qrId、300×300 PNG 和 `stage 0`，httptest 覆盖「等待 → 确认带 Cookie」「拒绝即过期」。`macbox` 真窗口走查：1x1/2x2 底栏、窄格收起、互动右下角打开、右键菜单、小窗打开/回到主窗口、窄窗口顶栏不重叠、虎牙弹窗直接出码。
- **已知局限**：
  - 虎牙扫码确认后的 `stage` 值（按前端 SDK 约定取 2）与 Cookie 下发方式（`Set-Cookie` 或 `domainUrlList`）**没有真扫过**；每次状态变化会写一行 `huya qr: stage N, M cookies` 日志，扫一次即可核对。确认后没拿到 `yyuid/udb_*` 时提示改用网页密码登录或粘贴 Cookie。
  - 斗鱼仍走隐藏 WebView 截二维码，没改；若斗鱼也出不来码，可照虎牙改成原生接口。
  - 网页全屏下格子标题栏兼作拖窗区，右上角互动栏展开时 Windows 标题栏三键可能压在互动栏头部，没在 Windows 真机看过。
  - 「与主画面互换」只在格子标题栏按钮和右键菜单，没做拖拽标题栏互换。

## Android TV 番茄小说（MyFanqie）的已知局限（2026-12-08，#374）

- **做法**：内核新增第九个 TV 模式 `fanqie`（`internal/core/mode_fanqie.go`），直接用桌面的 `internal/fq`，数据放在 `Douyin/fanqie`（和桌面同样的目录结构，但在电视本机）。频道依次是推荐、书架、最近在读、排行；搜索走 `fq.Service.Search`。书的详情页把目录当成唯一一条线路的选集；加入书架走 `Interact` 的 collect。另加两个接口：`GET /api/v1/fanqie/chapter`（不带 item 时从上次读到的那一章、那一段开始）和 `POST /api/v1/fanqie/progress`。进度写进 `fanqie-shelf.json`，同时按桌面 `fqRecordHubProgress` 的格式写进 hub，所以「继续观看 · 七端同步」里会出现这本书；桌面自定义书源的条目（`src:` 开头）在 TV 历史里滤掉。电视端新加 `RemoteState.Reader` 和 `ui/ReaderScreen.kt`：→ ↓ 频道下、OK 单击翻到下一页，← ↑ 频道上翻到上一页；翻过章末进下一章（下一章已预取），翻过章首回到上一章的最后一页；长按 OK 或按菜单键打开字号、上一章/下一章、目录、退出的面板；字号存在电视本机。触屏上点左三分之一往前翻、点右三分之一往后翻、点中间打开面板。
- **验证到哪一步**：Go 端假站点测试覆盖「读第一章 → 记到第二章第 3 段 → 重新打开从那一段开始、从目录点进去从章首开始、最近在读与继续观看都显示读到第 2 章」；契约夹具加了 `readChapter`、`readProgress`，Kotlin 端解码通过；状态机测试覆盖翻页、长按 OK 开面板、返回键退出。Android TV 12 模拟器（1080p）连真实番茄接口实测：推荐、排行有封面；《国医圣手》662 章目录分组正常；阅读器翻页、调字号、章末自动进下一章、往回翻落到上一章最后一页、退出后详情页显示「继续阅读 第2章」、重启 App 后进度和书架都还在；内核直连真实接口搜「十日终焉」返回 9 本，读第一本第 1 章（共 1496 章）拿到 66 段正文。电视界面上的搜索（九宫格输入）没点过。
- **已知局限**：
  - 阅读进度只存在电视本机，不和电脑的书架、进度同步（客厅伴侣没有同步 `fanqie` 目录），也没接番茄云书架。
  - 付费、锁定章节只显示「需要在番茄小说 App 里购买或登录后才能读」，电视上没有番茄登录。用了番茄私有字体、而内置字表又对不上的章节，会提示「有些字显示不出来」，没有像桌面那样下载字体来渲染。
  - 按屏幕高度减一行来翻页，页底最后一行可能只露出半截（下一页会从它开始）；没有按行精确分页。
  - 没在真实电视和触屏平板上走过，也没测过付费书、自定义书源（TV 上只显示内置番茄源的书）。
  - 详情页的目录一次把全部章节传给电视，几千章的书 JSON 会到几百 KB，没在低端盒子上量过打开速度。

## 第四波桌面播放底层与小窗/下载/隐身体验的已知局限（2026-12-08，#310 #372 #313 #363 #366 #371 #370）

- **Windows 本机回环流 `IStream` Range 读取（#310，mygo `5e105276`）**：`v0.2.96` 提报者日志确认 Windows 11 26300 上系统 Media Foundation 网络源对本机回环 HTTP 流不给 `MFMEDIASOURCE_CAN_SEEK`（`source flags 0x4, seekable none`）。现改为对回环、总长已知且支持 Range 的非清单流由 Go 直接发 Range 请求封装 `IStream` + `MFCreateMFByteStreamOnStream` 喂给引擎（含断流续读与释放即取消请求），HLS/DASH/直播流维持原网络源。MSI（Win11 22621）全量 `ui/video` 测试矩阵通过，**仍需提报者在 Windows 11 26300 真机复测（HLS 与 Source Reader 路径未改）**。
- **Windows 窗口不可见时后台推进解码帧（#372、#313，mygo `5d176e48`）**：MF 帧服务模式仅在 `OnVideoStreamTick` 时放帧，此前只在窗口重绘 `Frame()` 中调用；MSI 实测窗口隐藏 15s 后恢复，带音轨视频前 4s 掉至 6–9fps（`#313`），音画拆轨的无声视频流（抖音/红果）画面与进度彻底冻在隐藏时刻（`#372`）。现改为播放中且 200ms 无窗口取帧时后台每 100ms 调一次 `OnVideoStreamTick`（不拷贝纹理，暂停/关闭即停），MSI 实测恢复后立即 30fps 且进度与真实时间一致。
- **macOS 抖音内嵌页后台预热初始鼠标移动（#363，`9f3ec37`）**：吸收贡献者补丁思路，在 macOS 的 `web.page()` 确认安全 SDK 就绪后对尚未见过真实 `isTrusted` `mousemove` 的文档派发一次居中 `mousemove` 并等待 300ms（在 `warm()` 阶段提前消化耗时；用户已移动过真实光标的验证面板绝不补发）。`goja` 行为单测通过，**待真实抖音登录环境复测免闪窗效果**。
- **自定义下载位置（#366，`722504f`）、小窗滚轮/快捷键与横竖屏固定（#371，`fb32464`）、隐身模式（#370，`bb578c9`、`4af2f4b`）**：「设置 → 通用 → 下载位置」与下载列表支持更改目录/恢复默认并在 WebDAV 备份 `keepLocal` 中隔离本机路径；小窗补齐透明滚轮接收层、常用播放/切集快捷键与「自动 / 竖屏 / 横屏」方向锁定；新增会话级「隐身模式」（抖音/TikTok/红果/B站/小窗控制栏眼睛按钮 + 全局快捷键），鼠标移出窗口 150ms（6px 边缘容差）后全透明 + 鼠标穿透 + 去阴影，移回即恢复。无头 UI 测试与单测全绿，**尚未在双平台多 DPI 真窗口下做人工走查**。

## 第三波桌面跨平台修复与窗口体验的已知局限（2026-12-08，#363 #300 #329 #350 #362 #345 #310 #347）

- **macOS 视频宿主层遮挡网页鼠标移动（#363、#300，`3821ced`）**：播放视频后 `internal/media/layer_darwin.go` 的全窗宿主 `NSView` 即使隐藏画面仍响应 `hitTest:`，导致 WebKit `WKMouseTrackingObserver` 丢弃全部 `mousemove` / `pointermove`，仅放行点击，触发抖音验证码 `[5014][502]`。现改用 `MyDouyinVideoHostView`（`hitTest:` 返回 `0`），未采用 JS 合成事件。`macbox` 实测播视频后弹验证面板 `isTrusted` `mousemove/pointermove` 从 `0/0` 恢复为 `20/20`，原生控件遮挡区不穿透。**尚未在真实字节验证码上复测**；后台隐藏透明签名页本就收不到真实鼠标移动，不在本次修复范围内。
- **Windows 标题栏三键圆角背板与清屏自动隐藏（#329、#350，mygo `92140d46`、`21c74fb5`，MyDouyin `22d3740`）**：三键悬停/按下背板改为 36×28 DIP 圆角矩形（圆角 6 DIP，关闭键保留系统红色）；`Window.SetWindowButtonsAutoHide(true)` 在清屏且当前帧显示了播放器（抖音/TikTok、红果、B 站点播与直播、人人、TV）时把三键绘制为 `alpha 1` 透明像素，鼠标移入右上角立即显形。纯函数像素单测与 `TestClearScreenHidesWindowButtonsOverPlayers` 通过，**尚未在 Windows 真机核验深浅色/高 DPI 观感与 Snap Layout 悬停菜单**。
- **最小化缩到托盘与托盘继续播放（#362，`76c0be5`）**：外观与窗口新增「最小化窗口时缩到托盘」（`minimizeToTray`）和「缩到托盘时继续播放」（`trayPlaying`）；进入托盘后「切走窗口时」自动让路，复用后台跟进计时器维持循环与连播。`macbox` 实测 `⌘M` 收进托盘继续播放并正常还原，**尚未在 Windows 真机复测托盘长时循环音频**。
- **Wayland 长按 `→` 不进 2 倍速（#345，mygo `ea071092`）**：mygo Linux 画布此前拿到键盘焦点就调用 `gtk_im_context_focus_in`，Wayland `im-wayland` 启用 `zwp_text_input_v3` 后 Fcitx 5 把长按重复键拆成「松开 + 按下」，`ShortcutRepeated()` 恒为 `false`。现改为仅在「有键盘焦点 + 聚焦文本输入框 + 未禁输入法」时给输入法焦点。WSL Ubuntu 单测通过，**尚未在真实 Wayland + Fcitx 5 桌面实测**。
- **Windows Media Foundation 忽略跳转与位置卡死（#310，mygo `a220c48b`）**：MSI（Windows 11 22621）上用无 Range 的流复现了 `SetCurrentTime` 返回 `S_OK` 却不跳转、不发 `SEEKED`、`Position()` 永远卡在目标秒数的同款症状。现改为在「有新画面且引擎未处于 seeking」或 `SetCurrentTime` 失败时释放卡住的目标时间，并记录 `HRESULT`、实际位置、`ready/network state`、`seekable` 范围与 `source flags`。**提报者 Windows 11 26300 上各平台源为何不可跳仍待升级后日志确认**。
- **红果长暂停后续播头两秒无声诊断（#347，`560565e`）**：代码侧无法区分「mygo 空闲 5 秒关闭 WASAPI 输出后声卡唤醒吞字」与「暂停期预读挤出拆轨 2 MB 音频块导致重连 CDN」。拆轨暂停 10 秒以上续播 2 秒后记录一行 `split: resumed after … the picture moved … and the sound …, the sound sought N times`，待提报者复现日志定位。

## MyBili 一批体验改进的已知局限（2026-12-08，#351 #359 #360 #361 #349）

- **做了什么**：F5 刷新当前列表（#351）；分享一点即复制链接，右键复制 BV 号（#359）；普通视频按本机时间线续播到上次的分 P 和秒数（#360）；画面右键单击/双击可映射到开关评论区、返回上一页、回到首页（#361）；#349 里的首页封面常驻、弹幕滑块、同色括号计数、弹幕占上方黑边、X 开关侧栏与拖拽侧栏宽度。
- **验证到哪一步**：每项都有行为单测（多数在旧代码上先红后绿），全仓 `go test -short . ./internal/...`、`go vet`、Windows amd64 交叉编译通过；弹幕设置面板、两种合并样式、600 px 侧栏在 headless 渲染里看过。没在真窗口、真 B 站账号下点过，深色/英文界面也没逐项看。
- **已知局限**：
  - #360 只读本机时间线（hub），不读登录后 `/x/player/wbi/v2` 的 `last_play_time`：在手机或网页上看到一半，回到这里不会接上。本次之前记下的多 P 视频记录没有分 P（`Ref` 为 0），会在第 1 P 的那个秒数续播，看过一次后就对了。10 秒内、离结尾 5 秒内不续播。
  - #361 设了双击动作时，单击要等 500 ms（取系统默认双击时间）才执行；系统双击时间调得更长的人，两次点击间隔在 500 ms 以上时会先执行单击再执行双击。只接了点播画面，直播间画面没接。
  - #349 同色括号只换计数的样式，不像 pakku 那样按重复次数放大字号；默认仍是彩色角标。占上方黑边只对 B 站、人人和分屏副栏生效，下方黑边始终留空。侧栏宽度只有点播页能拖，直播间侧栏仍随窗口。首页封面缓存加到 200 张 / 80 MB（GPU 纹理为主），没在低显存机器上量过。
  - #349 第 5 项「分 P 下载 / 全部下载」没做：`internal/media` 的 DASH 计划已有纯 Go 的音视频合流（`buildDASHMuxedInit`、`muxDASHSegmentToFMP4`），可以照 `DownloadSABR` 写一个 `DownloadDASH`，任务接进 `dyDownloadJob` 的下载列表（像红果的 `platformHongguo`）；但它是一整个功能（每任务重新取流、地址约 2 小时过期、Referer、画质随登录、分 P 批量、断点续传），要用真实 B 站 CDN 验证，留作单独一批。

## 番茄小说（MyFanqie）功能全量补齐的已知局限（2026-12-08，#323 #353 #354 #355）

- **做法与合入范围**：
  - **免登录直读与口径收尾（#323，`2a5d67a`、`da50847`、`c4a4ea7`）**：`Service.Chapter` 与 `Service.Directory` 默认优先走匿名 App 通道，自动失效旧 `fanqie-web` 目录快照，失败或付费章节回退网页通道；付费章节/短篇/出版物仍保持锁定。同步更新应用内文案、英文 `i18n`、角标（`番茄正文`/`试读` vs `网页正文`/`网页试读`）、`ROADMAP.md` 与 `#323` 评论，修复 `saveProfileLocked` 建目录顺序与 `app_reader.go` `errors.Is`。
  - **基础增强（`2635eba`）**：修复分屏副栏阅读器抢占主栏快捷键（未放大时不注册窗口快捷键）；#353 安全子集接入 SSRF 防护 URL 书源导入（复用 `publicClient` DNS+dial 校验、禁 HTTPS 降级、限重定向与 4 MiB 上限，继续显式拒绝 Legado JS 书源）；WebDAV 备份可选同步 `mydouyin-fanqie-shelf.json` 与 `mydouyin-fanqie-sources.json`（合并恢复、404 向后兼容、不被动触发 `ensureFQ` 与钥匙串）；`appClient` 补齐只读 `BookDetail` 与 `Search` 回退（MIT `openfanqie` 端点）。
  - **听书 TTS MVP（#355，`7e33934`）**：新增 `internal/fq/tts` 与 `internal/app/fq_tts.go`，支持系统离线语音（macOS `/usr/bin/say` WAV、Windows 零 CGO 隐藏 PowerShell SAPI WAV）与 OpenAI 兼容 `/v1/audio/speech`（WAV/MP3，API Key 仅存系统钥匙串，配置页明示第三方音色提示）、失败自动降级系统语音、独立 LRU 磁盘音频缓存（默认 200 MiB，WebDAV `keepLocal` 隔离本机 `cacheDir`）、段落高亮与自动滚动/翻页、下一段预合成、自动切章、`mygo/audio` 0.5x–2.0x 保调变速与 `mygo.NowPlaying`。引入纯 Go `go-mp3`（Apache-2.0），未引入 LGPL `mygo/audio/aac`。
  - **云端书架同步（#354，`4e7de21`）**：经 `ego-browser` 实测 `fanqienovel.com` 已登录网页书架读写接口（`bookshelf/info/v:version/`、`api/bookshelf/multidetail`、`api/book/simple/info`、`bookshelf/add/v:version`、`bookshelf/delete/v:version`），clean-room 实现 `internal/fq/cloud_shelf.go` 与 `internal/app/fq_shelf_sync.go`。严格只同步内置 `fanqie` 源（自定义书源与全部书签完全隔离），保留本地阅读进度与历史，乐观增删失败回滚，顶栏显示「同步」与「上次同步：HH:MM」，报错显式提示不静默吞错。顺手修复 `auth.go` `/api/reader/user/info` 漏解析 `data.id`。
  - **整书节流缓存、TXT 导出与阅读快捷键（`30dbde1`）**：新增 `internal/fq/batch.go` 与 `internal/app/fq_batch.go`（默认 `1.0s + 0~600ms` 抖动、每 20 章休 6s、可随时取消、连错 5 次熔断、跳过锁定与已缓存章节、原子 `.part` 导出 UTF-8 TXT）；在 `shortcuts.go` 新增 `scopeFanqie` 与 8 项可自定义阅读快捷键（默认 `[`、`]`、`PageUp`、`PageDown`、`G`、`B`、`R`、`Cmd+F`），并修复副栏放大时 `playerKeys`/`playPause` 抢键及关闭查找栏后焦点残留。
  - **文档（`9a02581`）**：新增透明底 `docs/fanqie-icon.png`，更新 `README.md` 与 `README.en.md` 至八模式。
- **已知局限与未验证项**：
  - **#355 官方听书音色**：`ego-browser` 核查确认 `fanqienovel.com` 网页端无官方听书/TTS 接口（`BookShelf.js` 直接显示「浏览器暂不支持听书」）；官方服务端音色待后续协议抓包或 Sidecar 扩展。Linux 系统离线 TTS 返回 `ErrUnavailable`（可改配 OpenAI 兼容服务）。
  - **#354 云书架实测缺口**：`ego-browser` 禁用 CDP `Network.getCookies`，未能枚举 HttpOnly Cookie，需用 Go 侧仅带 `allowedFanqieCookies` 的真实登录态复测一次；实测 `multidetail` 与 `simple/info` 均省略 `author`，新同步书籍在打开详情/目录前不显示作者；云端阅读进度（`/api/reader/book/progress`）与分组/置顶字段未纳入本次范围（测试账号为空书架/空进度）。若官网后续启用 `x-secsdk-csrf-token`，需补 `HEAD /ttwid/check/` 握手（`csrf_session_id` 已入白名单）。
  - **出版物付费判定**：`app_reader.go` 仍保守将 `sale_type == "publication"` 判为 `paidPublication = true`；网页探测发现 `三体I`（`7475670062314032152`）在 `bookPayInfo["0"]` 为 VIP 而在 `bookPayInfo["1967"]` 免费。
  - **目录回退缓存**：`app_catalog.go` 失败回退写入 `fanqie-web` 快照后，`Service.Directory` 下次仍跳过 24h TTL 重试 App 通道。
  - **未做项**：`#353` Legado（阅读）JS 书源不计划内置；EPUB 导出、`docs/index.html` 官网页、MyFanqie 实机截图、`FQ_LIVE_TEST=1` 本轮复跑与 Android 平板端未做。

## Windows 长时间连播内存与线程增长的已知局限（2026-12-08，#342）

- **查到什么**：MSI（Windows 11 22621，Intel Arc + RTX 4070 Laptop）桌面会话实测，原先 `mygo/ui/video` 每打开一集视频都新建一套独立的 `ID3D11Device`、`ID3D11DeviceContext` 与 `IMFDXGIDeviceManager`。`IMFMediaEngine::Shutdown()` 与 `Release()` 同步返回那一刻，Media Foundation 后台异步队列仍持有 `mgr=7, ctx=3, dev=27` 个 COM 引用，而 `e.notify` 用假引用计数（恒返回 1）当场调 `CoTaskMemFree`，压测重用该内存块时触发崩溃。对照实验确认：仅残留 1 个 `ID3D11Device` 引用就会钉死 `+17.2` 个驱动工作线程、`+40.0 MiB` 私有内存、`+110` 个句柄；残留整套引擎与设备为 `+18.2~25` 线程、`+65~90 MiB` 私有内存、`+180` 句柄，按红果每分钟切 1 集算，120 分钟正好对应报告的 `2934 线程 / 22167 句柄 / 12.4 GB`。
- **改了什么**：① `mygo/ui/video/mf_windows.go` 改为全进程共享单个视频 `ID3D11Device` 与 `IMFDXGIDeviceManager`（仅在 `GetDeviceRemovedReason != 0` 时退役重建），关闭引擎释放环形纹理后冲洗上下文；② `e.notify` 改为真实原子 COM 引用计数，等 Media Foundation 最后一个异步引用 `Release` 归零再 `CoTaskMemFree`；③ `mygo/internal/gpu/d3d11` 给共享视频纹理与 NV12 纹理补齐弱引用，窗口最小化空闲 `TrimIdleImages` 与周期 `sweep` 在源表面被 GC 回收后立即释放共享纹理；④ `MyDouyin`「复制诊断信息」新增 `进程资源` 行（Windows 私有内存、线程、句柄，以及各平台 Go 堆、协程、播放器活跃/累计打开数）。
- **验证到哪一步**：MSI 桌面会话实跑 `mygo` 的 `ui/video` 与 `internal/gpu/d3d11` 单测全过（除原本即失败的 `TestOpenDataContainers`）；`MyDouyin` 接入新 `mygo` 后，双路 1080P CENC 视频（HEVC + H.264）同帧分屏并发硬解正常出画（总线程 47），连续 30 集 `1080×1920` HEVC CENC 预热 + MP4 拆轨 + 响度均衡切集后收尾 `PM=204.6 MiB`、`Threads=46`、`LiveCounts 活跃 0 / 累计 33`。
- **没覆盖的**：MSI 是 Windows 11 22621，没有报告者的 Windows 11 Pro for Workstations Dev（`10.0.29716`）环境，未在 `29716` 上实跑 2 小时红果自动连播。若 `29716` 的 `mfmediaengine.dll` 自身还有独立于 D3D11 设备的后台线程泄漏，升级后复跑 20 分钟点一次「复制诊断信息」即可从 `进程资源` 行直接确认。

## Windows 红果拖进度条无效（#310）、切回前台画面卡（#313）没复现（2026-12-07）

- **测了什么**：MSI（Windows 11 22621，Intel Arc + RTX 4070 Laptop）上：① 窗口里用 Media Engine 播 ffmpeg 造的 CENC 加密 MP4、真实红果一集（1080P hvc1，本机放和直连红果 CDN 两种），走 #223 的 MP4 拆轨，拖到 20 s / 40%、+5 s、−10 s、2 倍速，0.1 s 内落到目标，`split sound to` 跟着走；② 编出本仓库的真 App（单独的 APPDATA，复制 Mac 上的红果设备与会话），打开真实剧集，走 `hgSeek` 和 V/方向键同一条 `seekBy`，开着 AI 字幕自动启用，都正常；③ 同进程开一个更大的窗口盖住播放窗口并抢走焦点 10 s，再切回，帧率约 58/s 不掉、画面位置一直走。
- **差在哪**：两位报告者都是 Windows 11 26300（26H2），MSI 是 22621；#258 也是 26300，报告者说开系统代理时 MF 连本地回环地址都受代理支配。#310 的报告者同时配了 AI 字幕（#314）。这几项在 MSI 上都没法照搬，没有找到代码里的根因，没改播放逻辑。
- **加了什么**：Media Engine 把一次拖动吞掉（1.5 s 后画面还在原处）时，app.log 记一行 `player: a seek to … had not landed after 1.5 s: the picture at …, MP4 split / segment split / the sound with the picture`。等数据时 MF 会直接报目标位置，这种情况不记（那是转圈，不是「没反应」）。正常拖动和卡数据的拖动在 MSI 上都核对过不会误记；真正被吞的拖动在 MSI 上造不出来，这一行没有实际触发过。
- **要报告者给的**：升级后复现一次，贴「复制诊断信息」里的这一行；再试关掉系统代理是否就好；和 v0.2.89（#223 拆轨之前）对比一下进度条。

## 红果短剧下载的已知局限（2026-12-07，#315）

- **做法**：红果的集作为「下载列表」里的第三种任务（`platformHongguo`，`internal/app/hg_download.go`），和抖音/TikTok 共用取消、重试、在文件夹中显示、清除记录和 `douyin-downloads.json`。每次下载都重新 `ResolvePlayback`（地址会过期），经 `media.ExposeProxy` 拿到和外部播放同一份解密后的流（加密单文件 MP4 解密并做 HEVC Level 修正；DASH 合成分片 MP4），写 `.part`，收全后改名；失败或取消删 `.part`。只有账号本来能播的集拿得到地址，没有绕过任何付费或鉴权。
- **入口**：播放栏「下载这一集」图标（排在最后，栏窄时最先让位）、红果播放页的 V 键、选集抽屉「下载全部」（逐集排队，显示「下载中 X/N · 取消」，跳过已在「下载」里的集）、红果侧栏「下载列表」。文件在 `下载/<剧名>/第001集.mp4`，剧名去掉 Windows/macOS 不允许的字符、结尾的点和空格、设备名，最长 80 字。
- **验证到哪一步**：单测覆盖文件名、跳过已下载、取消不留文件、短包不落盘，以及用 ffmpeg 造的 CENC 加密 MP4 经真实代理下载后画面、声音解码 md5 和明文一致（Mac 和 MSI Windows 都跑过）。真实红果一集（1080P，hvc1+AAC，7.3 MB）在 Mac 上经 `hgSaveEpisode` 下载，解码 md5 和 `ffmpeg -decryption_key` 解原文件一致。界面只在 headless 渲染里看过浅色主题，没在真窗口里点过，也没看深色主题。
- **没做的**：没有断点续传，中断后从头下；清晰度用当时播放的那档，重启后从列表重试按「智能」；同名的两部剧会进同一个文件夹，集号相同的会被当成已下载跳过；DASH（独立音轨）路径没用真实红果流下载过（抽样里没遇到 DASH）。

## Windows Source Reader 打开回环地址的已知局限（2026-12-07，#314）

- **改了什么**：MyDouyin 自己用 Source Reader 打开本地代理地址的地方（AI 实时字幕取音频、红果/抖音 MP4 拆轨的声音、DASH 拆轨的 `audio.ts`）以前走 `MFCreateSourceReaderFromURL`，按浏览器代理设置联网；mygo 的 Media Engine 从 `eeb28452` 起对回环地址不走代理，这几处没有。现在回环地址经 `IMFSourceResolver::CreateObjectFromURL` 打开，属性里放一个 `MFNET_PROXYSETTING_NONE` 的代理定位器工厂（`internal/media/mf_loopback_windows.go`）。AI 字幕打不开音频时不再一律报「无法解码此音轨」，只有 MF 读到了却不支持的格式才这么说，连不上报「无法读取当前视频的音频…」，HRESULT 记进 app.log。
- **验证到哪一步**：MSI（Windows 11 22621）上新路径确实调用了工厂；字幕相关测试、Source Reader 测试全过；红果真实一集在窗口里拆轨播放、拖动、±5/10 秒都正常。新单测在原代码上红（连不上被报成「无法解码此音轨」）、新代码上绿。**22621 本来就不对 127.x 走代理**，连手动指定一个不存在的代理都照样能读，所以「系统代理导致 Source Reader 读不到」在这台机器上复现不了，是按 #258 和 MS 文档（HTTP 默认用浏览器代理）推断的。#258 的报告者在 26300 上说 mygo 的同类修复对 Media Engine 没生效，这次的修复在 26300 上管不管用也没验证，要等 #314 报告者升级后看 app.log 里的 `AI subtitles:` 行。

## macOS MyBili 2.5× / 3× 的已知局限（2026-12-07，#284）

- **根因**：macOS 上 B 站 DASH 原本经代理转成 HLS（fMP4 分轨，无 I 帧列表）交给 AVPlayer。AVPlayer 对这种 HLS 的 `canPlayFastForward` 为 false，倍速超过 2× 就停（rate 回 0），`poll` 的「停了就重启」每次只往前推一点，画面约每秒 1 张。ffmpeg 自己切的普通 HLS 同样如此，和代理无关。实测：同一片子渐进 MP4、单个分片 MP4 文件在 3× 都是每秒约 90 张不同画面。
- **改法**：DASH 点播在 macOS 改由 `AVMutableComposition` 拼两条轨，代理把每条轨整个当文件给（`video.mp4` / `audio.mp4`，就是原来的 `serveM4S`，加密轨照旧边读边解）；文件里的 hev1/dvhe 改名成 hvc1/dvh1，否则 AVFoundation 当文件播不出画面（HLS 时接受 hev1）。拼不起来（拿不到轨道）时退回原来的 HLS。
- **验证到哪一步**：本机（Apple Silicon，macOS 27.2）用 ffmpeg 造的 H.264、HEVC hvc1、HEVC hev1、AV1、E-AC-3、FLAC、10 分钟长片，3× 都是每秒约 90 张不同画面、时钟 3.00×；原生 AVPlayerLayer 路径（不取像素）rate=3、时钟 3.00×。真实 B 站访客 DASH（480P，只给到 avc1）3 个视频：修复前 3× 每秒 0–1.3 张、有一个直接 20 秒无画面；修复后 75–90 张。没用登录账号的 1080P/4K/HDR、杜比视界和真 HEVC/AV1 线上流测过；没在 App 界面里点着看，也没听声音是否跟画面对齐。
- **同样的限制还在**：YouTube（SABR 转 HLS）、人人、MyTV 等走 AVPlayer HLS 的点播，在 macOS 选 2.5× / 3× 应该也会这样（推断：普通 HLS 对照组同样失败），这次没改。它们不是整文件，要另想办法。
- **合成要做的**：开播时用已弃用但仍可用的同步 `tracksWithMediaType:` 读轨道。响度均衡沿用 HLS 时的做法（不挂 tap）。
- **合成的代价（2026-12-07，#303）**：上面「本机 7–80 ms」只对短片成立。AVFoundation 拿分片 MP4 当文件时会把整条轨从头读到尾才交出轨道（文件末尾补 `mfra` 也一样，只有非分片 MP4 只读文件头）。#303 那条 31 分钟 480P 视频：合成 9 s、起播前下 114 MB；HLS 0.3–0.5 s、0.6 MB；登录后的 1080P/4K 只会更久，原先 12 s 一档的超时还会逐档降清晰度。所以 0.2.90、0.2.91 的 MyBili 长视频在 macOS 起播很慢。现在默认仍走 HLS，只在 B 站倍速高于 2× 时用合成：打开时已高于 2× 就直接合成（每档等 90 s），播放中调到高于 2× 就在原位重开一次，画面上显示「正在准备 2 倍以上倍速…」，要等整条轨下完。常用 2.5× / 3× 的人每个视频仍会等这么久，要根治得让代理自己读出各分片的 moof 拼成普通 MP4 的 moov（未做）。

## 4K 超分与插帧的已知局限（2026-12-05，#185）

- **做的是交给外部播放器**：红果播放栏的「外部播放」把这一集经本机代理解密后交给 mpv / PotPlayer / IINA / VLC，从内置播放器停下的地方接着播（`internal/app/ext_player.go`）。设置 → 红果短剧里选播放器、填启动参数，mpv 有三个预设：RTX 超分（`--vf=d3d11vpp=scale=2:scaling-mode=nvidia`，只有 Windows）、Anime4K 着色器、SVP 插帧（`--input-ipc-server`）。Windows 上 SVP 自带的 mpv（`SVP 4\mpv64\mpv.exe`）会单独列出来。
- **内置播放器做不了的原因**：Windows 上 mygo 的 `ui/video/mf_windows.go` 用 IMFMediaEngine 帧服务模式，每帧用 `TransferVideoFrame` 按片源原尺寸（`GetNativeVideoSize`）转成 BGRA 共享纹理，再由 mygo 的渲染器缩放。整条管线没有 ID3D11VideoProcessor，RTX VSR 要在 `VideoProcessorBlt` 之前对处理器调 `VideoProcessorSetStreamExtension`（NVIDIA 的私有 GUID），只能在 mygo 里新建一个视频处理器替掉这一步，改的是 mygo 模块，不在本仓库。macOS 上 AVPlayerLayer 自己画帧，要做 MetalFX 超分得改用 AVPlayerItemVideoOutput 取帧再送 Metal，也是重写渲染。插帧要拿连续的解码帧做光流并改输出帧率，两边的系统播放器都不交出帧，纯 Go 里也没有能实时跑的光流实现。
- **验证到哪一步**：参数位置和预设有单测；加密流用 ffmpeg 造了 CENC 加密 MP4，经 `media.ExposeProxy` 解密后用 `BuildExternalPlayerArgs` 起 ffprobe 逐帧解，60/60 帧、无报错（直接读加密文件有 9 行解码错误）。没用真红果流走过，没在 RTX 显卡、装了 SVP 或 Anime4K 的机器上看过画面；MSI（RTX 4070）可以去测 RTX 超分预设。
- **范围**：只接了红果。MyTV 本来就有外部播放；B站和 YouTube 是音视频分轨（YouTube 还是 SABR），人人、抖音没接。启动参数对 macOS 的 .app（IINA、VLC.app）不生效，它们走 `open -a`。
- **播放栏变挤**：红果播放栏多了「外部播放」和「分屏」两个图标，按宽度预算排在小窗前后；1100 宽的窗口开着选集时，清晰度那一格会先让出来。

## 分屏的已知局限（2026-12-05，#166）

- **两栏是两个模式**：每个模式只有一份状态（`a.hg`、`a.bili`…），副栏就是把一个模式留着不挂起，只画它的播放器和一条控制栏（`internal/app/split.go`）。所以同一个模式开不了两路（两个红果、两个抖音号都不行），也只有两格，没做 3/4 格和「场景」保存。
- **抖音、TikTok 只能放主栏**：短视频共用 `a.pages`、`a.paused` 和直播间 WebView，有 24 处 `isShortVideo()` 按 `a.mode` 判断。副栏只放红果、B站（点播和直播）、YouTube、人人、影视。主栏是抖音时点「交换主副栏」，抖音会停掉，副栏变空，在主栏选好后点「固定到分屏」放回去，抖音再从原处打开。
- **副栏只有播放器**：播放暂停、上一集下一集、静音、时间。没有弹幕、进度条拖动、清晰度和倍速；要这些就交换到主栏。快捷键仍只管主栏。副栏不封顶 1080P，两路 4K 硬解没在弱显卡上试过。
- **音量一份，静音两份**：音量大小两栏共用；主栏的静音就是原来的静音按钮（`a.muted`），副栏的在副栏标题栏，交换时静音跟着内容走。
- **主栏变窄时**：各模式按 `a.roomSize` 排版（窗口宽乘主栏比例），侧边抽屉在换栏后按新宽度重新决定开不开。主栏窄于约 600 时，抖音顶栏的搜索框会压住左边的品牌字。只用 headless Tester 和假播放器验证了布局、静音、换集、交换和关闭后释放；没在真窗口里同时放过两路 AVPlayer / Media Foundation，Windows 只做了交叉编译和 vet。

## 抖音多账号的已知局限（2026-12-05，#167）

- **每个账号一个 WebView Session**：账号列表存在 `Douyin/accounts.json`，各账号的 cookie 和 localStorage（含 ticket guard 签名密钥）放在各自的 mygo Session 里（`internal/app/dy_accounts.go`）。升级前的那个登录还在默认 Session，资料载入后自动记成第一个账号，不用搬数据。`Douyin/cookies.json` 和 `guard.json` 只镜像当前账号，伴侣同步和 TV 端读到的也是当前账号。
- **macOS 13 及更早**：mygo 的命名 Session 在这些系统上只存在内存里，App 退出后新加的账号会丢登录，切过去会弹扫码。默认 Session 里的老账号不受影响。只在 macOS 27 上跑过单测和渲染，没在 macOS 13 上实测。
- **没在真账号上切换过**：切换、添加、移除的界面和状态清理用单测和 headless 渲染验证，没用两个真抖音账号扫码切换过，也没验证切换后点赞、评论这类经页面写入的请求不会让会话失效。Windows 只做了交叉编译和 vet。
- **切换时丢掉没上报的观看记录**：和退出登录一样，切换时上一个账号还没上报给抖音的观看记录直接丢弃，不会算到下一个账号头上。

## AI 实时字幕的已知局限（2026-12-04，#132）

- 直播通过首批分段与当时的播放器时钟对齐，之后按分段序号接续。字幕延迟包含分段、转写和翻译时间。用本地 FLV 和 MPEG-TS 直播流验证了出音频，尚未在真实直播间测量字幕与画面的偏差。
- PCM 能量门限会跳过静音和低能量底噪，服务返回高 `no_speech_prob` 的段也会被丢弃。有声背景音乐和人声仍可能同时触发转写。只返回纯文本的接口按整块音频显示字幕。
- macOS 通过 HTTP 读取普通 MP4 音频时要求源站支持字节范围。Linux 需要系统 GStreamer 和对应的音频解码插件。
- Windows Media Foundation 已通过零 CGO 交叉编译。MSI 的 SSH 连接超时，尚未实机验证。Linux GStreamer 的原生解码与定位在 arm64 Linux 来宾系统验证，amd64 完成了零 CGO 交叉编译。

## YouTube 固定画质、默认剧场、前贴片倒计时与后台更新的已知局限（2026-12-04，#128 #129 #130 #131）

- **前贴片没法真跳过（#129）**：广告本来就没播，SABR 每次请求都把广告槽报成「拒绝」（`internal/media/sabr.go` 的 `adSkips`）。剩下的等待是 YouTube 服务器给的 backoff，时长约为广告长度的 0.8 倍（[yt-dlp #14646](https://github.com/yt-dlp/yt-dlp/issues/14646)、[iter.ca](https://iter.ca/post/yt-adblock/)），等待期间服务器不给任何正片分段，所以也没法在等的时候预取正片。网上流传的 `contentPlaybackContext.isInlinePlaybackNoAd: true` 已经失效：2026-12-04 用 WEB 客户端对 dQw4w9WgXcQ 请求 `/youtubei/v1/player`，带不带这个参数都返回 `SLOT_TRIGGER_EVENT_BEFORE_CONTENT` 的前贴片槽；另外 4 条视频直接要求人机验证，没测到。这次只做了倒计时和进度条，没在 App 里用真带广告的视频看过倒计时。
- **重启后只回到长视频（#131）**：B 站、YouTube、红果、人人、影视的播放页会按 hub 时间线记的位置重新打开；抖音、TikTok 的推荐流和各家直播间只回到原来的模式。参数往返（`--resume=<源>:<ID>`）用假播放器测过，没用正式签名的更新包走过一次真重启。
- **装好后不马上重启时**：mygo 的 `Install` 不影响正在运行的 App。macOS 是退出后由辅助进程换包；Windows 是运行中就把文件换掉，旧进程继续跑。Windows 上换完文件后长时间继续播放有没有问题，没实测。
- **双击切剧场会先闪一下暂停（#130）**：第一下单击照常暂停，第二下恢复播放再切剧场，和 YouTube 网页一样。测试里的 Tester 只发单击，双击没在真窗口里点过。
- **固定 2K、4K 要有 AV1 硬解**：没有 AV1 硬解的电脑选不到 2K、4K，固定成 4K 时按 1080P 播，画质菜单里会写「本片没有 4K，已回退到 1080P」。

## R2 连不上时回退 GitHub 的已知局限（2026-12-04，#87）

- **只在连接出错时回退**：更新检查、更新下载、引擎清单和引擎安装包连 `dl.imclawd.tech` 出错（如运营商 reset）时，改从 GitHub Release 的 `latest/download/<同名文件>` 再取一次（`internal/netproxy/mirror.go`）。R2 返回 4xx/5xx 不回退；连接被吞、一直没响应时，mygo 30 秒的响应头超时可能先到，也不回退。本机用造出来的 reset 验证过：清单和 12 MB 安装包都从 GitHub 取到，大小与清单一致。报告者那边的运营商没实测，GitHub 在他那边能不能直连不知道。
- **取的是 GitHub 最新 Release**：R2 先发、GitHub 后发的那几分钟里，两边版本可能对不上，这时回退会 404，下次检查再取。
- **引擎回退要求 xiugou-tv 有 Release**：`publish-tvbox-engine.sh` 从 1.3.3 起同时在 `margbug01/xiugou-tv` 建 Release；1.3.2 及更早只在 R2 上。红果播放配置 `hg-playback.json` 不回退，取不到用内置默认值。

## 红果搜索与抖音互动（2026-12-03，#73 #72）

- 红果综合搜索首屏的条数由上游决定。本机搜「重生」，请求 20 条和 40 条的首屏都返回 5 条。桌面端会在首屏显示后提前取一页，当前搜索页会保留各分类的结果和滚动位置。
- 抖音的三个写入动作已按网页版表单接线，界面和请求格式用测试替身验证。尚未在独立测试账号上提交不感兴趣、推荐与取消推荐。

## YouTube 的 HDR 回退（2026-12-03）

- macOS 原生播放器以 `-11868` 拒绝当前显示输出的视频轨时，YouTube SABR 播放会保留进度和暂停状态，复用当前视频会话并尝试一次 SDR。源端没有兼容 SDR 时，播放器显示错误。本机用单轨 PQ 和 SDR 的本地 HLS 验证了原生错误和出画，YouTube 上触发闪退的原视频未端到端复测。

## 图文实况与推荐流的已知局限（2026-12-03，#69）

- **实况被截短的原因是停留时间从图片出现算起**：实况图停留 max(3.5 s, 实况长度)，却是从图片出现开始计时，实况要下载、出第一帧才开始播，打开慢多少就被截掉多少（假播放器复现：3 s 的实况打开要 2 s，只播了约 1.5 s）。现在停留时间从实况第一帧算起，打开中的实况最多等到 10 s（`maxLiveDwell`），打不开就当原图翻过去。真播放器打开要多久没量到：这台 Mac 上软件解码 80～150 ms 出第一帧，原生 AVPlayer 没有窗口出不了画面，没法在测试里量；报告者那边（看录屏是 Windows）多慢不知道。没做预加载下一张实况（网页版会提前建好后几张的 `<video>`）。
- **实况本身就只有两三秒**：接口给的 `duration` 和文件实际时长一致（实测 2.167 s 对 2.166667 s，65 帧 30fps）；同一条帖子另一张 2.9 s，抖音网页版另几张 2.1 s、1.73 s。图片字段里没有「循环播放」之类的标志（看过 `clip_type`、`live_photo_type`、`video` 全部字段）。左上角「实况」标签可以点：从头再播一遍，暂停时也能播，播完回到原图；自动播放时会等重播播完再翻下一张。自动播放仍只播一遍（#59）。重播是重新打开这段实况，没用跳转；只用假播放器测过逻辑，没在真窗口里点过。
- **`TestLivePhotoPausesWithSlideshow` 本来就偶尔失败**：约 1/10（#69 之前的代码 30 次失败 3 次），失败时暂停后假播放器的 `Playing()` 还是 true；`toggle` 会同步调 `syncClip` 暂停实况，像是测试用的 `ui.VideoPlayer` 暂停不是立即生效，没深查。
- **推荐流刷不到图文是抖音服务器给的**：`tab/feed` 把 `video_type_select` 换成 0、2、去掉，登录状态各取 6 页，48 条全是 `aweme_type 0`；「精选」57 条也全是视频。抖音网页版自己的推荐页（ego lite，未登录）刷了 22 条，也全是视频，参数和我们一样。图文只能从作者主页、搜索、关注、历史里看到。没在登录的网页版上核对过。

## 抖音私信、通知看视频的已知局限（2026-12-03，#68）

- **认得的分享只有三种**：视频（消息类型 8）、图文（77）、评论（105），三种 content 都带 `itemId`，在会话里照抖音网页版画成卡片：视频、图文是竖封面加作者，图文右上角有叠图标；评论是「分享 @某人 的评论」加内容，下面是「来自视频」的小封面和标题。三种都是在网页里转发给自己的真消息，实测点开后作品 ID 对得上，视频有播放地址，图文有 7 张图。直播间、名片、商品等其他分享仍显示「[分享或卡片，请在抖音里查看]」，没见过它们的格式。
- **作者和评论所在作品的标题要多读一次**：私信 content 里没有作者名（没有 `content_name`），评论分享也没有作品标题，所以打开会话时按 `itemId` 逐个调 `Video()` 读一遍（从最新的读起，读好的会缓存，再点卡片当场打开，不等请求）。读到之前卡片上只有封面，没有作者和标题；某条读失败就一直缺这些，点了退回原来的边读边打开。请求一条接一条发，分享多的会话就读多少次，没限量；靠后的卡片要等前面的读完才有作者。
- **私信只有每个会话最近几条**：仍然只读收件箱首次同步带的消息，更早的要 `get_by_conversation`（cmd 301），没做。会话列表最多翻 10 页；用每页 5 个强制翻页实测过，17 个会话全拿到、没有重复，默认每页多少个没量过。
- **通知只有点赞、评论、回复带「查看视频」**：用的是通知顶层的 `aweme_id`，关注通知没有视频。

## YouTube 4K 的已知局限（2026-12-03）

- **4K 只走 AV1，VP9 的 4K 播不了**：YouTube 的 H.264 最高 1080p，4K 只有 AV1 和 VP9。实测 macOS 27.2（M6）的 AVPlayer 打开 MP4 封装的 4K VP9，进度在走，但 3.5 秒里一帧都没解出来（同样的 4K H.264 解出 102 帧），VideoToolbox 也报 VP9 不能硬解。所以只给了 AV1 版 4K 的视频才有 4K 选项，只有 VP9 版的仍最高 1080p。
- **Windows 的 AV1 走合轨 fMP4，只在 2K、4K 用**：检测到装了 AV1 视频扩展、显卡有 AV1 解码能力（`SABRSupportsAV1`）才列出 2K、4K；选了才走 AV1，「自动」和 1080p 及以下仍是原来的 H.264 + MPEG-TS。MSI（RTX 4070 + Intel Arc）在桌面会话里实测：本地造的 12 秒 4K AV1 + AAC 经合轨 fMP4 HLS，约 1 秒出画，3840×2160，1 倍速走，拖到 8 秒从 8.46 秒接着播，截图有画面。没在 Windows 上用真 YouTube 视频播过（这次 YouTube 一直要求验证）；没有 AV1 硬解的 Windows 电脑看不到 2K、4K。
- **真 YouTube 视频的 AV1 格式没核对过**：发版前格式列表拿不到（要求验证），用的是 SVT-AV1 本地编码的素材，没确认 YouTube 的 AV1 init 和分段跟它一样能被合轨。
- **Windows 上两个 SABR 测试原本就失败**：`TestSABRProxyFMP4AndSeek`、`TestSABRPlaysBeforeTheOpeningAnswerEnds` 测的是 macOS 的分轨 fMP4，Windows 走 TS 拿不到 `video_seg_*.m4s`，主干上同样失败，不是这次改出来的。

## YouTube 下载的已知局限（2026-12-03，#58）

- **没用真 YouTube 下载过，速度不知道**：发版前实测时，这台机器上的正式版和测试版点开 YouTube 视频都被要求「确认不是机器人」，没起播，所以没量到下载一个 10 分钟视频要多久。SABR 是给边看边拉设计的，服务器会不会按播放进度限速、10 分钟视频要不要下 10 分钟，都还没确认。复测：完成登录验证后，`DY_YT_CHECK=aqz-KE-bpKQ DY_YT_SAVE=1` 跑同包标识的测试版，日志里 `youtube: saved` 那行有耗时。
- **验证过的只有文件本身**：用 ffmpeg 造的 H.264/AAC 分轨分片素材，走假 SABR 服务器下载。900 帧视频一帧不少、能完整解码；macOS AVPlayer 和 Windows MediaPlayer（MSI）都能读出时长、播放、拖到第 20 秒。Windows 拖动的快慢没测准：SSH 会话里拖一次要 7～34 秒，普通 MP4 也一样，没在桌面会话里测。
- **按正在播的清晰度下载**：1080p 及以下存 H.264（哪里都能放）；2K、4K 存 AV1，只有 YouTube 给了 AV1 版、这台电脑又能硬解 AV1 时才有。直播、会员和受 DRM 保护的视频不支持，点了会提示。
- **下载是分片 MP4**（每个视频分段一个 moof+mdat），没改写成 moov 在前的普通 MP4。VLC、Windows「电影和电视」旧版是否都认，没测。
- **下载中途退出 App 会留下 `.part` 文件**在「下载」文件夹里；下载期间关掉播放页不影响下载。
- **一个视频一次下载**：点了以后按钮变成「下载中…」，另一路 SABR 会话和播放同时拉流，带宽两边分。

## MyTikTok 写入与直播列表的已知局限（2026-12-03，#42）

- **本机没有 TikTok 账号，写入没实测**：图片帖、图片帖配乐、收藏换成 `/api/item/collect/`（取消是 `action=2`）这几项，都是报告者 @aiwenhan2012-star 在 macOS 上用真账号实测过的补丁；这边只用测试服务器核对了发出去的参数。
- **关注改回 `/api/commit/follow/user/`（2026-12-19，#1102），没用真账号验证过**：`/api/follow/` 参数和网页版一致，服务器却回 `follow_status 1` 加 `request ghosted`，实际没关注上。网页版 JS（2026-12-19 抓取）里，`/api/follow/` 只给 A/B 实验 `use_follow_v2` 分到 v2 的账号用，默认 v1；作者主页的关注按钮写死 `useFollowV2:!1`，走 `/api/commit/follow/user/`。#42 之前我们走的是 V1，但参数不全；#42 补齐参数时又同时换成了 V2，「V1 + 完整参数」这个组合一直没试过。现在发的就是这个组合。「ghosted 是因为不在 v2 实验组」是从网页代码推出来的，本机没有 TikTok 账号，要等报告者用真账号确认。连续被 ghosted 十几次后，同一个 WebView 的收藏也会开始无声失败。
- **点赞是账号风控**：同一个账号在 Chrome 和官方 Mac App 上也点不了，红心 3 秒后会被撤回，所以 App 这边没改。
- **直播列表要借直播页签名**（报告者补丁）：`webcast/feed/` 只有在 `/live` 页面上发，安全 SDK 才会签上 X-Gnarly、X-Dynosaur。所以每拉一次列表，隐藏 WebView 都要先切到 `/live`，连拉 3 页，再切回原页面。这一趟要好几秒，期间其他 TikTok 接口会排队等 WebView 回来（`pageMu`）。本机没有账号，真实列表没实测，是报告者用真账号在 macOS 上测的。
- **打开直播间时 `/api/live/detail/` 总回 400**（`status 10201 missing required fields`）：失败后会用列表里的地址播放，不影响观看，但每次打开都多一次白跑的请求。缺哪个字段没查到，要有账号对照网页版才能定位。
- **电视端只有 FLV 的 TikTok 直播间**：`playLive` 会在所有 HLS 地址之后再试 FLV，经代理转成 HLS。单测用本地 FLV 样本跑通了，还没在真电视上播过 TikTok 直播。
- **TikTok 图片帖的签名地址过期后不会刷新**：`refreshAlbum` 只会拿抖音的 ID 重新读，所以在 TikTok 模式下不跑。很久以前载入的图片帖如果图片打不开，要刷新一下列表。
- **TikTok 模式没有「观看历史」「稍后再看」**：「我的」里这两个标签、底栏的「稍后再看」按钮和 L 键都已隐藏或失效，看过的视频也不再报给抖音。只会记进本地的跨模式历史。

## TikTok 作者作品被拒的已知局限（2026-12-03，#60 #51）

- **App 这边拿不回来，只改了提示**：Mac（WKWebView）和 MSI（WebView2）上用全新的匿名身份，作者作品接口一开始都正常（23 个）。同一个身份连跑几轮之后，`/api/post/item_list/` 开始返回 200 但内容为空，加 `from_page=user`、`coverFormat` 等网页版参数也一样。此时推荐和评论照常能加载，TikTok **自己的**作者主页也只显示资料、没有作品，视频页、探索页、搜索页、作者主页上都没有出现滑块。等了 5 分钟、删掉 `ttwid` 后都没有恢复。所以没加「弹出验证」：试过，但验证页上没东西可点，等 3 分钟才会关掉。
- **什么时候恢复、换代理节点或登录有没有用，都没测出来**：提示里只写了「稍后再试」。

## 标题栏按钮、实况图、下载的已知局限（2026-12-03，#57 #59）

- **标题栏按钮只在 MSI 上反向复现过**：报告者的条件是 App 深色、系统浅色，按钮被画成黑色。MSI 系统是深色，没去改主人的系统设置，复现用的是反过来的条件（App 浅色、系统深色）：修复前按钮是白色，修复后是黑色，属于同一个机制。
- **实况视频本身只有 720p**：抖音网页接口给的实况视频只有一档 `normal_720_0`（H.264，720x960 或 1280x720，0.47～2.0 Mbps；看了观看历史里的 7 条，2026-12-03），静态图则是原图（最大 2160x2880）。所以视频播放的那 1.5～3 秒画面一定比原图软，而且视频和原图的取景不一样，开始和结束都会跳一下。现在的做法是只播一遍，播完回到原图，不再循环。
- **实况视频打开慢时，可能在播完前被切走**：每张图停留 `max(3.5 秒, 视频时长)`，从图片出现开始算，但视频从打开到出第一帧在 MSI 上要 0.4～0.6 秒。所以接近 3 秒的视频（比如 2.967 秒那条）最后一小段可能被下一张切掉。这次没改停留时长。
- **下载进度只在测试里看过**：`TestSaveVideoShowsProgress` 在 macOS 上和 MSI 上（交叉编译的测试程序）都通过了，没有在运行中的 App 里真的下一个视频看提示。
- **「下载」挪过位置的情况没实测**：MSI 上 `KnownFolderPath(FOLDERID_Downloads)` 读到的和注册表 `User Shell Folders` 里的设置一致，但 MSI 的「下载」没挪过，没在真正挪到别的盘的机器上试。也没加自选下载路径的设置项：报告者要的就是跟着挪过的「下载」走。

## Win11 抖音长按右箭头的切速停顿（2026-12-03，#33 #26）

- 长按 `→` 时，`playerKeys` 在首次键盘重复时切到 2×，松开时恢复原倍速，两次都直接调用 `applyRate`。短按仍前进 5 秒。#26 的 120 毫秒合并只用于加速、减速和重置快捷键，合并连续按键后仍须调用一次 `SetRate`。
- MSI 的 Win11 22621.3880 桌面会话里，用 `OpenVideoWithOptions` 经回环代理播放 540×960、30 fps 的 H.264 MP4。测试在 1× → 2× → 1× 时使用 App 的 `Live.SetSpeed`，并采样 Media Foundation 交给 D3D11 的新帧。各组交替跑五次，确认了实际速率和播放进度。素材为合成视频，带 AAC 和去掉 AAC 的版本使用同一份视频码流。测量覆盖播放层，未驱动 App 键盘或报告者的原始视频。

| 条件 | 进入 2× 的最长帧间隔（毫秒，中位数〔范围〕） | 恢复 1× 的最长帧间隔（毫秒，中位数〔范围〕） |
| --- | ---: | ---: |
| AAC，有声 | 170〔146–185〕 | 121〔109–157〕 |
| AAC，静音 | 135〔129–153〕 | 109〔104–136〕 |
| AAC，只调 `SetPlaybackRate` | 173〔148–183〕 | 139〔106–157〕 |
| 移除音轨 | 31〔27–31〕 | 36〔36–37〕 |

- 各组切速前的最长帧间隔约 36 毫秒。只调 `SetPlaybackRate` 时，调用在 0.1 毫秒内返回，仍要等后续帧。`IsPaused` 在两次调用返回时都为假。现有证据把停顿定位到 MF 播放含音轨 MP4 时的切速过程。微软的 API 文档只承诺设置播放速率，未保证无缝切换。[IMFMediaEngine::SetPlaybackRate](https://learn.microsoft.com/en-us/windows/win32/api/mfmediaengine/nf-mfmediaengine-imfmediaengine-setplaybackrate)

### 抖音 MP4 拆轨后的对照结果

- 抖音普通点播在 Windows 上启用独立音轨。只处理 `moov` 在预读头内、恰有一条视频和一条 AAC 音轨的渐进式 MP4。其他视频沿用原播放器。
- 独立音轨由 mygo/audio 保调变速。Media Foundation 引擎没有保调选项，倍速时音调跟着升（#78）。原先只拆不超过 16 MiB 的文件，压缩块缓存是 8 格的数组，从不淘汰。现在缓存改为最多保留 8 块（16 MiB），按最近读取淘汰，大文件也能拆轨。往回跳到已淘汰的块时重新下载。MSI 上一个 23 MB、60 秒的 H.264/AAC 文件已确认拆轨，声音播放器开了保调，速度为 2.000。SSH 下没有窗口取帧，MF 画面时钟不走，所以还没测到实际出声的音高。B 站、YouTube 和 MyTV 的直链 MP4 仍由 Media Foundation 合轨播放，倍速会变调；红果见下方 #223。
- 环回代理给 MF 的 MP4 把音轨 `trak` 改成等长 `free`。独立音频解码器读同一路由的原始头，两边共用按需读取的 2 MiB 压缩数据块。MSI 上两个读取方若只共享原先的 256 KiB 预读头，9,314,865 字节的素材会产生 18,367,586 字节的上游响应。共用压缩块时是 9,347,633 字节、6 个请求，原播放器是 9,314,865 字节、1 个请求。多出的 32 KiB 来自取消预读请求时已经发出的数据。
- MSI 交互桌面用合成 540×960、30 fps H.264/AAC 素材交替跑五组。每个模拟 CDN 请求先等 30 毫秒，响应限速 8 MiB/s。从请求到首帧的中位数为 376 → 402 毫秒。切到 2× 后的最长帧间隔中位数为 79 → 34 毫秒，恢复 1× 时为 78 → 36 毫秒。
- 两次切速、跳转和循环后都测到 WASAPI 有输出。正常播放及两次切速时，两路时钟的最大偏差为 88 毫秒，跳到 14.237 秒并稳定后为 11–13 毫秒。四次寻址解码出首个样本的时间戳领先目标 8–19 毫秒。尚未用报告者的片源、App 按键或音画标记实测。
- 启动时返回 Range 503 后恢复了 MF 原音轨。通过预加载打开的视频在约 3.1 秒处注入解码错误，也从该位置恢复原音轨。恢复过程在该次测试中出现 411 毫秒帧间隔。
- #110（2026-12-04）：抖音推荐抽样 14 条视频，旧版 256 KiB 预读让其中 8 条因 `moov` 不完整而跳过拆轨。用同批视频的 MP4 文件头重放 CDN 的 Range 响应，回环代理按需预读最多 2 MiB，14 条都生成了视频与音频两路。`moov` 在文件末尾或超出预读上限时仍用 Media Foundation 合轨播放。MSI 离线，本次只验证了拆轨响应和 Windows amd64 测试二进制的交叉编译，尚未复测按键切速时的实际音频输出。

## Windows MyTV 调速不卡的已知局限（2026-12-03，#26）

- **只拆了 HLS 的 TS 片源**：MyTV 点播的 HLS 若是普通 MPEG-TS 分片、音轨是 AAC 或 MPEG 音频，画面交给 MF（代理把音轨剥掉），声音走 `audio.ts` 由 mygo/audio 保调变速播放。直链 MP4、网盘文件、MKV、fMP4 分片、AES 加密、声音在单独 rendition 里的 HLS 都没拆，交给 MF 带声音播，调速仍会停 170–410ms。抖音普通点播另见上方 #33 的 MP4 拆轨实测。
- **拆分时只给 MF 留码率最高的那一路**：MF 在没有音轨时切码率，时钟会往回跳一个分片长（bipbop 实测回跳约 10 秒，带声音时不会），所以主列表只留一个 variant，不再自适应码率。
- **拖进度后声音最多晚约 1 秒出来**：往回拖或跳出 15 秒外要重开 `audio.ts`，先要拉到那一段（经 Tailscale 转发的非凡片源实测约 0.9 秒），拉到之前只有画面；往前追不超过 15 秒的直接丢帧，不重开。
- **对口型用的是分片里画面和声音首个 PTS 之差**（`segmentPTS`），没有用画面闪光加提示音实测过音画同步，只测了两路的播放位置差（±60ms 以内）。
- **实测都是在 MSI 桌面会话里用探针跑的 `OpenVideoWithOptions` + 每帧 `Sync`**，和 App 的调用一样，但没有在 Windows App 界面里点着 MyTV 播过。非凡资源的 CDN 在 MSI 上 403，经 Mac 转发后测的。
- **Windows 上 `TestSABRPlaysBeforeTheOpeningAnswerEnds`、`TestSABRProxyFMP4AndSeek` 原本就失败**（改动前的 HEAD 在 MSI 上同样失败），与这次无关。

## Windows 红果倍速保调的已知局限（2026-12-06，#223）

- **红果 DASH（独立音轨，主力路径）已拆**：MF 播 `video-only.m3u8`（只有画面的 fMP4），声音走 `audio.ts?from=i`（音轨解密后按 sidx 子段封成只含 AAC 的 MPEG-TS），由和 MyTV 同一个 `splitDecoder` 解码、mygo/audio 保调变速。原合轨 `stream.m3u8` 不变：开播时画面或首帧声音任一打不开就直接播合轨；播放中声音解码失败、输出设备出错或画面报错，`restoreNative` 从当前位置换回合轨，只试一次。
- **未加密的红果单文件 MP4** 打开了 `SplitMP4Audio`，复用抖音的 MP4 拆轨：只有 URL 扩展名是 `.mp4`、`moov` 在前、一条视频一条 AAC 的才会拆，其余照旧合轨。真实红果单文件的 URL 形态没核对过。
- **加密单文件 CENC MP4 也拆了（2026-12-07，v0.2.88 后的复测）**：上面「主力是 DASH」的判断是错的。2026-12-07 用 App 自己的 `ResolvePlayback` 抽了 23 部剧、46 集（每部第 1 集和中间一集），全部是加密单文件 MP4（`cenc-aes-ctr`，没有 `dynamic_audio_list`），没有一集走到 DASH，所以 v0.2.88 上所有剧倍速仍然变调。抽 8 部看解密后的结构，全都是 `moov` 在前的渐进式 MP4（不是 fMP4），一条 hvc1 视频加一条 AAC-LC 立体声，单段 elst，现有 MP4 拆轨能直接接受。现在 CENC 路由的 `mp4Split` 从 `cencPlan.serve` 读解密后的字节（`cencPlan.openRange`），文件头在 `newCENCPlan` 已缓存的前缀里，不多发请求；HEVC Level 降级和 `stream.mp4` 走的是同一段代码。真实 3 集在 Mac 上核对过：代理给的 `audio-source.mp4` 解出的 PCM 和 `ffmpeg -decryption_key` 解原文件的 md5 一致，`video-only.mp4` 只剩 hevc 一条流、逐帧 md5 一致。分片的 CENC fMP4 和 Source Reader 兜底仍不走这条拆轨（后者本来就是 mygo/audio 保调）。**没在 Windows 上听过**，复跑步骤同下。
- **音画对齐靠时间线推算，没在 Windows 实测**：`audio.ts` 的起点按音轨 sidx 的最早呈现时间减去 elst 偏移算（和合轨时两条轨用的时间线相同），假定 MF 报出的画面位置就是这条时间线。MSI 本次离线（SSH 超时），没在 Windows 上听过声音、测过音画差，也没测切速停顿。只验证了代理输出（单测）、Windows amd64/arm64 测试程序交叉编译和 `go vet`。
- **复跑步骤**：MSI 上设 `MYDOUYIN_VIDEO_DIAG=1` 打开红果任意一集，日志不应出现 `DASH split video open` / `DASH split audio`；切 2× 听音调，拖进度、暂停、静音、调音量、切集各试一次；让输出设备出错（比如拔掉正在用的 USB 耳机，未验证这样能触发 `audio.Err`）时，应出现 `split sound failed, restoring native playback` 并继续出声。

## 抖音分享给朋友、红果分类「全部」的已知局限（2026-12-03，#53 #55）

- **分享名单只取一页，最多 50 人**：`ShareFriends` 调 `im/spotlight/relation` 时用 `count=50`，没翻页。实测账号只返回 13 人、`has_more` 为 0，所以多于 50 人时接口怎么翻页、抖音面板会不会列更多，都没验证过。
- **分享名单里的群聊没在真群上试过**（2026-12-04，#134）：顺序照网页版来，最近分享过的人和群、`sorted_info` 里的人和群、互关、单向关注、其他；群名和群头像用 IM 的 `get_info_list`（命令 610）按会话短 ID 查，退出的、被封的（`a:s_banned`）、群类型 1021 的不列。测试账号没有群，610 只在单聊会话上实测过（只给短 ID 和类型就能查到），群这一类型的返回和 `ShareTo` 在面板里按群名找行都没在真数据上跑过；`sorted_info` 也一直为空。私信里的群聊（群名、群头像、每条消息的发送人 `sec_sender`）同样只按 IM SDK 的 protobuf 定义写了，没见过真群的数据。
- **没有真的发出过一条分享**：新的找人代码是在 ego 浏览器的真实抖音页面上跑的，把最后的「点分享」换成了「返回找到的那一行」（改过名的靠头像 1 秒找到，第 13 个靠滚动 2 秒找到，不存在的人报「面板里没有」）。点下去之后读发送结果的那段没改，也没再跑。App 后台隐藏网页里面板会不会自己收起没测过；收起了会重新悬停打开。
- **按头像认人，前提是对方没同时换头像**：面板里的名字是抖音网页的旧缓存（头像是不是也会旧没确认），改名的同时又换了头像的人可能还是找不到，这时提示「抖音的分享面板里没有某某」。
- **红果「全部…」那一项是 App 自己补的**：服务器的分类行里没有「不选」这一项，所以第一项不是值为空时，就在最前面补一个，名字用这一行的名字（「全部主题」）；行名不是「全部」开头的，补上「全部」二字。选了它就不带这一行的条件，实测接口照常返回。

## 红果 Windows「HEVC 扩展已装好还是解不了」的已知局限（2026-12-04，#52）

- 报告者在 Windows 10 + AMD RX 5700 XT 上对照同一个已修正 HEVC Level 的文件，Media Engine 返回 `0xc00d36b4`，Source Reader 能正常出画。MSI 的 RTX 4070 两条路径都能打开同一红果样本，本次改动仍需在报告者的 AMD 机器上确认。
- 红果点播遇到 `0xc00d5212` 或 `0xc00d36b4` 会先用 Source Reader 重试同一清晰度。回退支持 MP4 和双轨 DASH，要先把当集写成临时 MP4，下载上限为 45 秒和 512 MiB，关闭播放器会清理文件。设备仍需有能解码片源的 Media Foundation 解码器。
- 0.2.80 上 RX 6750 GRE 的回退打开了临时文件，但一直不出帧，进程 CPU 为 0。根因没有找到：MSI（RTX 4070 + Intel Arc）上用同一条 App 流程和真实加密样片（含单声道 44.1k 音轨、续播 seek）都正常出画，手头没有 AMD 卡。已知的结构差别只有一个：报告能出画的 RX 5700 XT 补丁是一开始就走 Source Reader，0.2.80 则先让 Media Engine 失败再回退。所以 Source Reader 播起来过一次后，设置里记 `hgSourceReader`，之后（包括重启后）直接用 Source Reader，不再先试 Media Engine，也不用 Media Engine 预热；Source Reader 打不开而 Media Engine 能播时清掉这条记录。只在 Source Reader 真播起来后才记，没装 HEVC 扩展时两者都失败，一键安装、一键修复的引导照常出现。
- 回退各步（拒绝原因、写入字节与耗时、文件尺寸与时长、首帧耗时、失败原因）写进 app.log；Source Reader 单次读取超过 5 秒会记一行，读完再记一次总耗时，用来定位「零 CPU 卡住」卡在首帧、seek 后还是播放中。这些行在 AMD 机器上的结果还没拿到。

## 红果「刷剧」与老板键的已知局限（2026-12-03，#47 #48）

- **老板键没在真键盘上按到过**：测的时候 Mac 锁着屏（`loginwindow` 占着安全输入），CGEvent 和 osascript 发出的 Ctrl+Option+B 到不了任何 App。验证过的部分：在真窗口里录制、保存，`mygo.GlobalShortcut.Register` 返回成功；在真窗口里直接调回调，藏起、回来、再藏起都对（自动化读到的窗口 `visible` 依次是 false、true、false）。系统热键怎么投递是 mygo 现成的 Carbon（macOS）和 `RegisterHotKey`（Windows）做的。Windows 没有实机跑。暂停后再接着播没实测（测试版没登录也没在放视频），用的是「关闭窗口时缩到托盘」那条暂停的路，播放器的切换函数也是同一个。
- **「快捷键改不了」的原因是推断的**：报告者没说用什么系统、按了哪个键。旧版把带 ⌘ 的组合（Windows 上是 Ctrl）一律当成窗口快捷键拒掉，现在只拒窗口自己用的和系统、编辑用的那些（`windowKeys`、`systemKeys`）。macOS 上不带修饰键的录制，在真窗口里本来就是好的（改成 Q 后能保存）。
- **刷剧的剧都来自「发现」的三个频道**（推荐、真人剧、漫剧），一页页往下翻，不是红果 App 自己的推荐流。没看过的优先，没看过的用完了再挑看过的；「发现」翻到底、全都刷过之后，会从头再轮。
- **老板键藏起窗口后，托盘图标还在**：除了再按一次老板键，这是唯一能把窗口叫回来的地方。

## 抖音直播改走 FLV 短分段的已知局限（2026-12-03，#41）

- **Windows 上低帧率的房间仍然起播慢、落后多**：256×256、15 fps 的 HEVC 房间，MF 起播 5.9～8.0 秒，落后桥的最新一帧 7.8～8.1 秒（30 fps 的房间是 1.8～3.5 秒和 3.4～4.6 秒）。MF 起播前攒的缓冲像是按帧数或字节算，不是按秒（推断）；同一房间在 macOS 上起播 0.9～1.8 秒、落后 2.1 秒。
- **Windows 上 HEVC 房间的抖音 HLS 不出画**：MF 播不了 HEVC 的 MPEG-TS，30 秒里一帧都没有；FLV 这条路（fMP4 的 hvc1）能播。所以 HEVC 房间的 FLV 失败、兜底到 HLS 时，Windows 上仍然没画面，和改之前一样。
- **音频是 MP3 的直播 FLV 还走老路**：每段 2 秒整 GOP 的 MPEG-TS，延迟没改善；第一个关键帧后 1 秒视频里没出现音频的流按无声处理，之后来的音频丢掉。
- **只发了 GOP 缓存就断、之后连不上的流**：重连拿到的都是已发过的帧，被去重丢掉，要等 5 次重连失败（约 15 秒）、播放列表加上 ENDLIST 才把那一点点播完。真实断流才会这样。
- **窗口 12 段是余量，不是量出来的必需**：窗口 8 和 12 在 6 个房间各 30 秒里卡顿和起播都一样；选 12 是因为 MF 的播放位置落后最新一段 3.4～4.6 秒，8 段（3.2 秒）已经不包含它正在播的那段。
- **没和网页版直接比**：网页版同样拉 FLV，本方案在 FLV 的 CDN 边缘之后，macOS 再晚 1.7～2.1 秒、Windows 3.4～4.6 秒（推断网页版 flv.js 的缓冲在 1 秒上下，没量）。落后时间用播放位置算：macOS 的 AVPlayer 从首个播放列表的第一段起算（实测位置从 0 开始），Windows 按同样理解，和原型用烧录帧号量出的 3.66～4.63 秒一致。和同一房间的抖音 HLS 比是逐帧对画面量的：macOS 上 HLS 晚 2.0～13.8 秒，Windows 上 H.264 房间晚 0.5～19.5 秒（有的房间 HLS 分段短，差得少）。
- **Windows 的最终数字来自和最终代码相同的那版**：最后一轮复测时 MSI 掉线了（ssh、ping 都不通），用的是 Windows 代码已定稿后的那轮（之后只改了 macOS 的常量和注释）；那轮的落后时间在起播于 0 时刻的房间少算了 0.40～0.46 秒，上面已按此修正。Windows 是在 SSH 会话里跑的，没在桌面会话里跑。

## 抖音直播比网页版晚几秒：Plan A 与 Plan B 原型的测量结论（2026-12-03，#41）

- **只调起播位置和缓冲参数（Plan A）在 macOS 上没有效果，所以没改播放代码**：AVPlayer（macOS 27.2.1）从离播放列表末尾至少 3 个 TARGETDURATION 的分段开播，之后一直保持这个距离，`recommendedTimeOffsetFromLive` 读出来正好是 6.00 / 12.00 秒。抖音的 HLS 窗口只有 3 个整 GOP 分段，所以总从最旧那段开播。按 App 的打开方式（`OpenNativeWithOptions` 经代理）在本地模拟直播间里量：2 秒 GOP 落后 6.44 / 7.02 / 7.83 秒，4 秒 GOP 落后 12.43 / 14.05 / 15.66 秒（分段发布后 0.1 / 0.5 / 0.9 段时打开），都等于 3×TARGETDURATION 加上最新一段已发布的时长，0 卡顿。复测：`DY_TEST_LIVE_EDGE=1 go test ./internal/media -run TestLiveEdgeLag -v`。
- **逐项实测，都推不动**（HOLD-BACK 和 TARGETDURATION 两种房间都测了，其余只在 2 秒 GOP 上测）：`#EXT-X-START`（-0.5 段、-1.5 段）、`preferredForwardBufferDuration`=2、`automaticallyPreservesTimeOffsetFromLive`、`configuredTimeOffsetFromLive`（在条目就绪前设会被丢掉；就绪后设能读回 1.00，但跳到 +∞ 也不前移）；首个播放列表只给最新 1 段时，AVPlayer 会取最新段，但要等 4.3 秒才开播，落后时间不变。`EXT-X-SERVER-CONTROL:HOLD-BACK` 小于 3 个目标时长时，条目直接失败（CoreMediaErrorDomain -1002）。把 TARGETDURATION 报成一半：2 秒 GOP 少落后 2 秒，但 25 秒里卡了 4 次；4 秒 GOP 完全没变。
- **`flvLiveWindow` 没从 8 改成 4**：FLV 转出的 HLS 第一次交给播放器时只有 2 段，AVPlayer 同样要退后 3 个目标时长，窗口大小不影响起播延迟（推断，FLV 这条路径没单独量）。改小只会让卡顿后更早掉段，还会缩短不支持 Range 的 FLV 点播能往回拖的范围。
- **Windows（MSI，Windows 11 22621，`IMFMediaEngine`）同样推不动，`OpenLiveURL` 没用**：MF 总从播放列表里的第一段开播，3 段整 GOP 窗口下 2 秒 GOP 落后 7.33 秒、4 秒 GOP 落后 14.40 秒，0 卡顿。`OpenLiveURL`（`MF_MEDIA_ENGINE_REAL_TIME_MODE`）是 7.31 / 14.34，`#EXT-X-START:TIME-OFFSET=-1.5` 不论用哪种打开方式都是 7.31～7.32 / 14.29～14.38，等于没变。只有裁短首个播放列表有效，正好少一段：留 2 段是 5.29 / 10.30 秒，0 卡顿；留 1 段时 2 秒 GOP 要等 2.55 秒才开播（落后 5.49），4 秒 GOP 卡了一次 1.44 秒（落后 7.69）。所以 mygo 的 `feat/mf-realtime-mode` 不必合并，也不用接进 MyDouyin。
- **Plan B 原型的结论：HTTP-FLV 桥成 0.4 秒 fMP4 短分段 HLS，两端都能用，不需要 TLS**（一次性原型，只在临时目录，见下）。每 0.4 秒一个 `moof+mdat` 作为一段，`TARGETDURATION:1`，带 `EXT-X-MAP`，首个播放列表从最新关键帧那段开始，之后滑动窗口 8 段，走现在的明文回环 HTTP。以画面里烧录的帧号对比摄入时刻来算落后，分别在 0.1 / 0.5 / 0.9 段的时刻打开：macOS AVPlayer 落后 1.75～2.51 秒，起播 0.05～2.15 秒；Windows MF 落后 3.66～4.63 秒，起播 0.36～3.64 秒（MF 要攒约 3 秒缓冲才开播）。两端都是 0 卡顿，跑 60～70 秒也不漂移；每片随机晚到 0～0.8 秒时也一样（macOS 2.19～2.20，Windows 4.35～4.44）。关键帧离开播点超过 3×TARGETDURATION 时，AVPlayer 从非关键帧那段开始取，等下一个关键帧才出画（起播 2.15 秒，落后 1.75），能正常往下播。
- **LL-HLS 只在 macOS、并且只有 HTTP/2 加系统信任的证书才生效**：明文 HTTP/1.1 时 AVPlayer 记 `CoreMediaErrorDomain -15410 Low Latency: Server must support http2 ECN and SACK`，退回普通 HLS（落后 7.3 秒）。用钥匙串里已经受信的 CA 给 127.0.0.1 签证书走 h2，落后 1.67～1.89 秒，0 卡顿（2/4 秒 GOP，PART-TARGET 0.4、PART-HOLD-BACK 1.2，阻塞刷新和预载提示都用上了），加 0～0.8 秒抖动时是 1.79～2.43。自签证书直接失败（`NSURLErrorDomain -1202`），`AVAssetResourceLoaderDelegate` 的信任质询根本不会被调用。比短分段只快约 0.3～0.5 秒，却要给每台机器装一个受信 CA，不值得。Windows MF 完全不认 LL-HLS：不发 `_HLS_msn`，也不取 part，只按整段 fMP4 从第一段开播（落后 9.35 秒）。
- **Windows 上试过、不采用的做法**：持续推送的分块 fMP4（`video/mp4`，无长度）用 `OpenURL` 起播 3.1～4.1 秒，落后 4.85 秒，还卡 1 次 1.6 秒；用 `OpenLiveURL` 起播 12.4 秒（2 秒 GOP）或 24.3 秒（4 秒 GOP）。在短分段上用 1.2 倍速追帧，MF 会把缓冲吃空再重新攒，每次都卡一次 1.6～3.0 秒，落后也只到 3.6～4.2 秒。TARGETDURATION 报成 0 时 MF 只快 0.1～0.2 秒，AVPlayer 直接拒绝（-12642）。自定义 `IMFByteStream` 没试。
- **还没验证的部分**：直播源是预先编码的 25 fps 无 B 帧 H.264+AAC，按真实时间放出；FLV 到 fMP4 的转封装由 ffmpeg（`-c copy -frag_duration 0.4`）离线完成，没走 `flvReader`，也没拉真实的抖音 FLV（抖音的 `flv_pull_url` 目前也没解析）。弱网下 2 秒缓冲比 6 秒更容易卡，没测。网页版自己落后多少也没量，「追上网页版」是推断。Windows 是在 SSH 会话里跑的，没在桌面会话里跑。原型和复测步骤在 `/var/folders/nd/2kwqw2n51k16x_h68_16_bhr0000gn/T/proto-issue-41/README.md`（系统临时目录，会被清掉）。

## 抖音身份验证 [5014][502] 的已知局限（2026-12-02，#34）

- **没有在真验证码上复现前后对比**：抖音的验证没法按需触发，拿主人的账号去刷又有被判异常、掉登录的风险。根因来自截图取色（遮罩外 100% 是 `rgb(124,124,124)`，即 signPage 的空白页）和 macOS 27.2.1 上量到的 0×0 隐藏页；修好后已在真 WebKit 里实测：验证面板里的 douyinHome 是 900×648、`visible`；从没摆出来过的完整页也是 0×0。
- **只在「已过验证」的窗口里，被拦下的读才交给页面**：这个窗口（`KeepReplyPage`，10 分钟）也会被「回复接口回空包」打开。窗口内评论或搜索若被拦，仍会去后台页问一次，可能在隐藏页上白白挂出一个验证码；用户看到的验证总是新载入的 douyinHome，不会再拿这个验证码给用户做。
- **新建页面后的第一帧之前，页面已经开始载入**：`verify` 在 UI 线程上 `open(douyinHome)` 后，下一帧面板才给它尺寸。passVerification 的 fetch 会等视口不为 0 才发，但如果抖音在页面自己的首批请求上就挂验证码，那个验证码仍可能生在 0×0 上。页面载入要走网络，应该远长于一帧（推断，没单独计时）。

## FLV 播放与 MyTV HEVC 一键安装的已知局限（2026-12-02，#30）

- **Windows 上没有实机播过**：MSI 当天离线。FLV 转成的 HLS 用的是 DASH 已在线上使用的 MPEG-TS 桥（`muxDASHSegmentToTS`），ffmpeg 解码和 macOS AVPlayer 都实测过（`flv_test.go`、`flv_darwin_test.go`），MF 那一侧是推断。MyTV 的「一键安装」只在 headless 测试里点过。
- **直播 FLV 比原流晚几秒**：每段在过了 2 秒后的第一个关键帧处切，播放列表凑够 2 段才给播放器，延迟大约是 2 到 3 个 GOP。
- **不带 keyframes 索引的 FLV 点播会在后台整个读一遍**：边读边记录关键帧位置、切出分段，播放列表是 EVENT 型，读完才变成 VOD 并显示总时长；读完之前只能在已读的部分里拖动。流量大约是文件大小的一倍（加上播放时按 Range 取的部分）。
- **服务器不支持 Range 的 FLV 点播按直播方式播**：只保留最近 8 段，不能拖回去。
- **macOS 上 HEVC + MP3 的 FLV 没有声音**：HEVC 要转成 fMP4 给 AVPlayer，复用的 `remuxTSToFMP4` 只带 AAC。
- **直播源遇到不支持的编码（VP6、Speex 等）只显示「播放失败」**：MyTV 只对点播接住 `ErrNeedsExternalPlayer` 自动交给外部播放器。
- **「一键安装」装的一定是 HEVC 扩展**：MF 只说「找不到解码器」，不说缺哪种。MyTV 片源若是 AV1/VP9，装完会显示「扩展已经装好，但还是解不了」。

## TikTok「关注」页与个人资料的已知局限（2026-12-01，#19）

- **登录态下没实测**：本机和 ego lite 都没有 TikTok 登录。匿名实测：旧参数 `count&cursor` 回 400 `missing required fields`，补上 `pullType`、`level` 后变成 400 `login required`（字段校验已通过）；登录后能否拿到关注的视频、翻页时 `level` 的取值，要用真账号确认。
- **个人资料走主页内嵌数据兜底**：`/api/user/detail/` 匿名时对任何账号都回 200 空正文（TikTok 自己的主页也是），资料改从 WebView 里同源取 `/@handle` 的 `webapp.user-detail`，每次约 1 秒。兜底只对按 handle 查询生效。
- **别人主页的资料头部**：#65（2026-12-03）已经把作者的 `uniqueId` 从信息流、评论、搜索一路带到 `openAuthorHandle`，接口回空时会改读 `/@handle`。仍缺 handle 的是评论里的 @ 链接和合集作者（`comment_links.go`），这两处只有 secUid。
- **关注列表（「关注」页顶部那一排）**：走 `/api/user/list/?scene=21`，`maxCursor` 恒为 0、`minCursor` 接上一页，和网页版查自己关注时一样不带 secUid。匿名实测：不带 secUid 回 400 `not login`；带别人的 secUid 能拿到真实列表（`@tiktok` 的 2 个关注），返回结构已按这份数据核对过。登录后查自己这条没实测。和抖音一样登录后一次拉完，关注几千人时要翻很多页。点头像打开对方作品页，资料接口回空时也会改读 `/@handle`（见上一条）。
- **作品/喜欢标签切换时一闪而过的 `verification required (empty…)`**：同样是 profile 类接口（`post/item_list`）回空正文，匿名下 TikTok 自己的主页也是 0 个作品，没法在未登录时定位，这次没改。

## MyTV 网盘扫码登录的已知局限（2026-12-01，用饭太硬实测）

- **二维码约 40 秒就过期，播放时只弹一次**：这是饭太硬爬虫自己定的（`未扫码登录无法观看`），桌面端改不了。同一次引擎运行里再点「重试」不会再出码，所以播放失败后的「重新扫码」走订阅的配置站（`我的云盘┃配置 → 登入自己网盘`），替用户点好对应网盘，关掉登录弹窗后自动重播。没有配置站的订阅，「重新扫码」只是重试。
- **「手动推送网盘授权」在电脑上用不了**：引擎给的二维码指向 `100.64.x.x:9978`（取到了代理/虚拟网卡的地址），而 9978 只监听 127.0.0.1，手机扫了打不开。要改引擎（xiugou-tv）取地址和监听地址，MyTV 这边没动。
- **UC 二维码的链接里混着一串乱码参数**：`scan_confirm?t=&ok=&en=…&token=…`，像是引擎模拟的 `android.net.Uri` 把原查询串按两个字一段拆开了；真正的 `token`、`client_id` 还在后面，能不能扫通要拿 UC 浏览器实测。
- **扫码成功的那一步没有实测**：要用主人的手机扫，只验证到出码、过期、重新出码和关窗后重播。
- **内嵌网页登录（`tv_quark.go`）还留着**：没弹过爬虫二维码的播放失败仍走「登录夸克网盘 / 打开内置配置中心」，它们写的是 9978 的 `do=pan` 接口；饭太硬没有这个接口（返回 `not found: /proxy`），所以饭太硬一律走上面的原生扫码。

## MyTV 添加片源的已知局限（2026-12-01）

- **订阅先载入成功才保存**：添加时整份配置要在 `tvConfigTimeout` 内载入完，慢的订阅这段时间只显示「导入中…」，载入失败时不会留下记录。关掉「片源管理」不会取消正在导入的订阅，载入成功后照样会加进来；关掉「添加网盘」会放弃正在连接的网盘。
- **Windows 上「拒绝连接」的提示较笼统**：错误分类靠 `syscall.ECONNREFUSED`，Windows 的 WSAECONNREFUSED 匹配不到，会落到「连不上服务器，检查网络和地址」。只在 macOS 上实测过。

## MyYouTube 已知局限（2026-11-30）

- **起播有 4 到 24 秒是 YouTube 强制的前贴片等待**：非 Premium 账号的匿名播放流，第一个 SABR 请求带回 SNACKBAR（67 号分片）、类型 5 的上下文和等长的 backoff，网页上这段时间在放广告。账号 `shouldShowPremiumLogo:false`，TV 客户端 `/player` 返回 UNPLAYABLE，换不了身份。不要试图绕过；现在这段等待一次等完，不再因 20 秒总期限打不开。
- **Windows 不支持 YouTube 直播**：MPEG-TS 桥接是按点播的 sidx 时间轴切分的，直播会明确提示改用浏览器打开（`media.ErrSABRLiveUnsupported`）。
- **「直播」标签不能无限翻页**：直播话题墙刷完就停（约 60 条），因为直播的相关推荐大多不是直播，不适合接相关视频续页。
- **「登录验证」只确认过 macOS 能打开 Google 登录页**：WKWebView（带 Safari UA）能打开并提交登录页，但会不会被判成「不安全的浏览器」得拿真账号才验得出；Windows 的 WebView2 没试过。被拒时只能换节点重试或「在浏览器打开」。TV 登录过不了这个机器人检查：TV `/player` 不管带不带 token 都回 UNPLAYABLE「需要重新加载页面」，WEB `/player` 拒收 TV token（HTTP 400）。
- **缓冲转圈只在用户跳转后出现**：`media.Live` 不报告缓冲状态，转圈靠「在播但位置停住」判断，只在点章节、进度条、方向键、播完重播之后看（`seekWait`）；正常播放中途卡顿不显示，因为界面不会为此一直重绘。

## 跨模式历史与全局搜索的已知局限（2026-11-30）

- **服务端历史要在对应模式里登录才算进来**：抖音、B站、YouTube 的服务端历史只在已登录时并入；未登录时「历史」里只有本地记录（`~/Library/Application Support/…/Douyin/hub.json`）。抖音历史接口被要求验证时同样只显示本地部分，面板不报错。
- **抖音、YouTube 的服务端历史没有观看时间**：这两站只给顺序，所以只在本地没记过的条目排在「更早」末尾、不显示时间；本地记过的按本地时间排。
- **本地记录的门槛**：抖音/TikTok 播满 2 秒、B站/YouTube 在上报点或暂停/退出、红果在进度检查点时写入；红果和 YouTube 的续播位置来自各模式自己的存储，历史卡片只负责把条目带回播放页。
- **B站多 P 视频只记视频维度**：同一 BV 的各个分 P 共用一条记录，续播位置按最后播放的分 P 存，换 P 后从首页第一个分 P 打开。番剧按整部（`ss` 号）记一条，带最后一集的 ep 号，点开回到那一集。
