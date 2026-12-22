<div align="center">

<p>
  <img src="docs/douyin-icon.png" width="56" height="56" alt="MyDouyin 抖音图标">
  &nbsp;
  <img src="docs/hongguo-icon.png" width="56" height="56" alt="MyHongguo 红果短剧图标">
  &nbsp;
  <img src="docs/tiktok-icon.png" width="56" height="56" alt="MyTikTok 图标">
  &nbsp;
  <img src="docs/bilibili-icon.png" width="56" height="56" alt="MyBili 哔哩哔哩图标">
  &nbsp;
  <img src="docs/youtube-icon.png" width="56" height="56" alt="MyYouTube 图标">
  &nbsp;
  <img src="docs/renren-icon.png" width="56" height="56" alt="MyRenren 人人视频图标">
  &nbsp;
  <img src="docs/tvbox-icon.png" width="56" height="56" alt="MyTV 影视图标">
  &nbsp;
  <img src="docs/fanqie-icon.png" width="56" height="56" alt="MyFanqie 番茄小说图标">
  &nbsp;
  <img src="docs/live-icon.png" width="56" height="56" alt="MyLive 聚合直播图标">
  &nbsp;
  <img src="docs/ximalaya-icon.png" width="56" height="56" alt="MyXimalaya 喜马拉雅图标">
</p>

# MyDouyin

**开源原生十合一视频、直播、小说与有声书多端客户端（macOS / Windows / Linux / Android / Android TV / iOS / Docker Web 与伴侣）**

**简体中文** · [English](README.en.md)

[![桌面端最新版](https://img.shields.io/github/v/release/margbug01/MyDouyin?style=flat-square&label=%E6%A1%8C%E9%9D%A2%E7%AB%AF&color=fe2c55)](https://github.com/margbug01/MyDouyin/releases/latest) [![移动端最新版 APK / IPA](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fmydouyin.pages.dev%2Fmydouyin%2Fmobile-latest.json&query=%24.version&label=Android%20%2F%20iOS&style=flat-square&color=3ddc84)](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest) [![iOS 未签名 IPA](https://img.shields.io/badge/iOS%2017%2B-%E6%9C%AA%E7%AD%BE%E5%90%8D%20IPA-111111?style=flat-square&logo=apple&logoColor=white)](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest) [![macOS 13+ Apple Silicon | Intel](https://img.shields.io/badge/macOS%2013%2B-Apple%20Silicon%20%7C%20Intel-111111?style=flat-square&logo=apple&logoColor=white)](https://github.com/margbug01/MyDouyin/releases/latest) [![Windows 10/11 x64 | ARM64](https://img.shields.io/badge/Windows-10%20%7C%2011%20x64%20%7C%20ARM64-0078d4?style=flat-square)](https://github.com/margbug01/MyDouyin/releases/latest) ![Go + MyGo](https://img.shields.io/badge/Go-MyGo%20Native-00add8?style=flat-square&logo=go&logoColor=white) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

[![Docker 伴侣最新版](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fmydouyin.pages.dev%2Fmydouyin%2Fcompanion-latest.json&query=%24.version&label=Docker%20Companion&style=flat-square&color=2496ed)](docker-compose.yml) [![Docker Web 最新版](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fmydouyin.pages.dev%2Fmydouyin%2Fupdate-linux-amd64.json&query=%24.version&label=Docker%20Web&style=flat-square&color=2496ed)](docker-compose.web.yml)

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/mydouyin)

**[下载桌面端](https://github.com/margbug01/MyDouyin/releases/latest)** · **[下载 Android APK / iOS IPA](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest)** · **[官网加速下载](https://mydouyin.pages.dev/#install)** · **[爱发电赞助](https://afdian.com/a/margbug01)**<br>
[端侧兼容矩阵](#端侧与平台兼容矩阵) · [模式目录与详细文档](#内置模式与插件导航目录) · [安装与部署](#快速下载与安装) · [全局特性](#全局能力与快捷键概览) · [性能实测](#性能与资源占用亮点) · [更新日志](CHANGELOG.md) · [路线图](ROADMAP.md)

<br>

<img src="docs/screenshots/hero.webp" width="860" alt="MyDouyin 引力场首页截图，展示极净瓷白浅色与纯黑黑洞深色双主题及左侧悬浮导航栏">

</div>

MyDouyin 基于 Go 与 [MyGo](https://github.com/egoist/mygo) 构建，在一个轻量原生窗口内集成 **抖音、红果短剧、TikTok、哔哩哔哩、YouTube、人人视频、TVBox 影视、番茄小说、四平台聚合直播、喜马拉雅** 十种模式与按需扩展的 **插件市场**。无需 Electron、安卓模拟器、FFmpeg 或 Node / Deno / yt-dlp，视频直走系统硬件解码管线，国内平台直连与海外代理自动隔离。

> [!IMPORTANT]
> MyDouyin 是个人开源项目，与抖音、红果短剧、番茄小说、TikTok、字节跳动、哔哩哔哩、YouTube / Google、人人视频、虎牙直播、斗鱼直播及喜马拉雅没有任何官方关联。所有数据仅存于本地，零遥测收集；请仅使用个人账号并遵守对应平台条款。
>
> MyTV 模式不内置、不提供也不推荐任何片源；MyFanqie 模式仅直读免费章节，不绕过任何付费鉴权。自定义书源、订阅源与第三方插件均由用户自行配置，请自行确认其合法性。

---

## 端侧与平台兼容矩阵

| 端侧 / 平台 | 架构与系统要求 | 界面与解码管线 | 详细说明 |
| --- | --- | --- | --- |
| **Windows 桌面端** | Windows 10 / 11（`x64` / `ARM64`） | Media Foundation + D3D11 硬解（无 FFmpeg），支持 D3D11 软件兼容渲染模式与后台 0% GPU 省电 | [全局与诊断](guides/global-and-shortcuts.md) |
| **macOS 桌面端** | macOS 13 Ventura 及以上（`Apple Silicon` / `Intel`） | AVFoundation 原生零写盘硬解（1080p 约 65 MB），支持应用内签名增量更新 | [全局与 FAQ](guides/global-and-shortcuts.md) |
| **Linux 桌面端** | `x86_64` 发行版包或源码编译（实验性） | MyGo（OpenGL）+ GStreamer（VA-API / NVDEC）+ WebKitGTK 4.1 | [Linux 源码构建](guides/global-and-shortcuts.md#五linux-从源码编译与运行实验性) |
| **Android 手机与平板** | Android 6.0+（`arm64-v8a` / `armeabi-v7a` / `universal`） | 触屏沉浸式透明状态栏全屏播放、手势切台、独立触屏排版与定时关闭 | [Android 端指南](guides/android-tv-and-companion.md) |
| **Android TV** | 标准版 Android 6.0+ 与独立老电视版 **Android 5.1（API 22+）** | 遥控器 D-pad 界面、四栏设置与平台显隐管理、飞鼠进度条、定时关闭与自更新 | [下载 APK](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest) · [Android TV 指南](guides/android-tv-and-companion.md) |
| **iOS / iPadOS（侧载）** | iOS / iPadOS 15.0+（`arm64` 未签名 `.ipa`） | 原生 UIKit + AVFoundation 硬件解码、共享 Go 内核、支持 TrollStore / SideStore / AltStore / Sideloadly 侧载 | [下载 IPA](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest) |
| **Docker Web 浏览器客户端** | `linux/amd64` / `linux/arm64`（`mydouyin-web`） | 浏览器直接看片、读小说，多台设备共用登录与历史（`8080`） | [Web 部署指南](deploy/web.md) |
| **无头 Linux / Docker 伴侣** | `linux/amd64` / `linux/arm64`（`mydouyin-companion`） | 零 GUI 静态 Go 服务 + 内置 JRE 21（TVBox T3 引擎）+ 独立鉴权暗色 WebUI（`43221`） | [伴侣与 Docker 指南](guides/android-tv-and-companion.md#四桌面客厅伴侣与无头-linux--docker-伴侣服务端) · [NAS 部署](deploy/README.md) |

---

## 内置模式与插件导航目录

桌面端将十种内置模式归并为六大分类组（`⌘1`–`⌘6` 或 `Ctrl+1`–`Ctrl+6`，同组再按切子模式），未进入的模式按需懒加载、零后台请求。点击右侧链接查看各模式完整功能、快捷键与排查指南：

| 分组快捷键 | 模式 | 核心能力摘要 | 详细指南 |
| --- | --- | --- | --- |
| `⌘1` / `Ctrl+1` | **抖音（MyDouyin）** | 引力场首页、1080p 硬解、7 档画面缩放裁切、章节清单与预览、长简介展开、自定义侧栏、双击空格点赞、直播与带图评论 | [抖音 / TikTok 指南](guides/douyin-tiktok.md) |
| `⌘1` / `Ctrl+1` | **TikTok（MyTikTok）** | For You / 关注 / 直播、WebVTT 多语言字幕自动译中、文案翻译、Windows DPAPI 加密会话与海外代理隔离 | [抖音 / TikTok 指南](guides/douyin-tiktok.md#tiktok-模式mytiktok) |
| `⌘2` / `Ctrl+2` | **红果短剧（MyHongguo）** | 免登录看真人短剧与漫剧、双星引力场、流式 CENC 解密、播完自动连下一季、番茄原著与同原著改编清单、上新筛选 | [红果短剧指南](guides/hongguo.md) |
| `⌘3` / `Ctrl+3` | **哔哩哔哩（MyBili）** | 个性化 App / 网页双推荐源、多账号借用大会员 4K 流、海外多 CDN DASH 加速、纯 Go 批量下载、收藏夹批量管理、分段弹幕与三标签登录 | [哔哩哔哩指南](guides/bilibili.md) |
| `⌘3` / `Ctrl+3` | **YouTube（MyYouTube）** | 纯 Go SABR 硬解（无 Node / yt-dlp）、多语言原声音轨切换、中英双语字幕、章节抽屉与 YouTube TV 一键 OAuth2 登录 | [YouTube / 人人指南](guides/youtube-renren.md) |
| `⌘4` / `Ctrl+4` | **人人视频（MyRenren）** | 美剧 / 韩剧 / 日剧 / 电影 / 动漫纯 Go 直连、阿里云 CDN 容灾、全部/精选弹幕跳转与短信 / 扫码 / 网页三方式登录 | [YouTube / 人人指南](guides/youtube-renren.md#人人视频模式myrenren) |
| `⌘4` / `Ctrl+4` | **影视（MyTV / TVBox）** | TVBox 订阅（FongMi / 摸鱼源 / alist-tvbox）、OpenList / WebDAV 网盘、纯 Go MKV 多音轨与内嵌字幕、M3U 直播、DLNA 投屏与可选 T3 引擎 | [MyTV 影视指南](guides/mytv-tvbox.md) |
| `⌘5` / `Ctrl+5` | **聚合直播（MyLive）** | 虎牙 / 斗鱼 / B 站 / 抖音四平台纯 Go 直连、`1x1` 到 `2x2` 五种多宫格布局、主画面互换、300% 音量增益、实时弹幕与小窗轮切 | [聚合直播指南](guides/mylive.md) |
| `⌘6` / `Ctrl+6` | **番茄小说（MyFanqie）** | 免登录直读免费章节、段评/章评/书评同步、50–2000 字/分自动阅读、云书架与进度自动推进、离线/OpenAI 听书、分栏伴读与自定义书源 | [番茄 / 喜马拉雅指南](guides/fanqie-ximalaya.md) |
| `⌘6` / `Ctrl+6` | **喜马拉雅（MyXimalaya）** | 有声书与播客、文稿抽屉、`nyx` 云端历史跨端续播、切去读小说时底部迷你条后台常驻播放、极速版收听时长解锁 | [番茄 / 喜马拉雅指南](guides/fanqie-ximalaya.md#喜马拉雅模式myximalaya) |
| 按清单归组 | **插件市场 / 懂片帝（Dongpian）** | 纯 Go `moejs` TypeScript 插件运行时按需安装与更新；首批上线懂片帝插件，支持秒开切线与毫秒级全量弹幕 | [插件生态与懂片帝指南](guides/plugins.md) |
| 按清单归组 | **小红书（MyXHS，插件）** | 小红书图文与视频笔记：推荐/频道信息流、搜索筛选、图文图集、视频多码率播放、扫码登录与 Cookie 导入 | [插件生态与懂片帝指南](guides/plugins.md#小红书-myxhs-插件) |
| 按清单归组 | **知乎（MyZhihu，插件）** | 知乎热榜、问答多回答阅读、专栏长文、想法图集与知乎视频：免登录热榜、高清插图、MP4 播放、评论互动与扫码/Cookie 登录 | [插件生态与懂片帝指南](guides/plugins.md#知乎-myzhihu-插件) |

---

## 快速下载与安装

> [!TIP]
> **双端独立发布**：桌面端与移动端各自独立发版，安装与校验文件（`SHA256SUMS`）同步分发在 GitHub Releases（`https://mydouyin.pages.dev/mydouyin/` 会跳转过去）、[官网下载页](https://mydouyin.pages.dev/#install) 与 GitHub Releases：
> - **桌面端（macOS / Windows / Linux）与 Linux 伴侣**：前往 **[GitHub 桌面端最新版（`releases/latest`）](https://github.com/margbug01/MyDouyin/releases/latest)**
> - **移动端（Android 手机 / 平板 / TV `.apk` 与 iOS `.ipa`）**：前往 **[GitHub 移动端最新版（`mobile-latest`）](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest)**

### 1. 桌面端（macOS / Windows / Linux）

- **macOS（需 13 Ventura 及以上）**：下载 `mydouyin-<版本>-arm64.dmg`（Apple Silicon）或 `amd64.dmg`（Intel），拖入 `/Applications`。首次打开未公证包时在「系统设置 › 隐私与安全性」点「仍要打开」，或执行：

```sh
xattr -dr com.apple.quarantine /Applications/MyDouyin.app
```

- **Windows 10 / 11（自动识别 x64 / ARM64）**：下载 `mydouyin-setup-<版本>-amd64.exe` / `arm64.exe`，或在 PowerShell 一行安装：

```powershell
irm https://mydouyin.pages.dev/mydouyin/install.ps1 | iex
```

  Windows 版无需 FFmpeg、yt-dlp 或 HEIF 扩展；播红果短剧缺少 HEVC 解码器时在播放页点 **一键安装** 即可获取微软官方免费 HEVC 扩展。

- **Linux（`x86_64`，实验性）**：下载 `.deb` / `.rpm` / `.tar.gz`，或一行安装（依赖 GTK3、WebKitGTK 4.1 与 GStreamer 插件）：

```sh
curl -fsSL https://mydouyin.pages.dev/mydouyin/install.sh | sh
```

  Linux 端使用番茄小说离线听书（系统 TTS）需自行安装 [Piper](https://github.com/rhasspy/piper) 及中文语音模型（`.onnx`）；系统托盘（常驻托盘、关闭 / 最小化缩到托盘、老板键）需安装 `libayatana-appindicator3`（或 `libappindicator3`），缺失时不影响主程序运行，但托盘功能不会生效（Wayland 会话下协议不上报最小化事件，「最小化窗口时缩到托盘」需使用 X11 / XWayland 或改用「关闭窗口时缩到托盘」）。

### 2. Android 手机 / 平板 / TV 与 iOS（独立移动端版本）

**直接下载**：**[GitHub 移动端最新版（`mobile-latest`）](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest)** · **[官网国内加速下载](https://mydouyin.pages.dev/#install)**

- **Android 标准版（Android 6.0+）**：不确定架构直接装 `mydouyin-tv-<版本>-universal.apk`（确认位数可选更小的 `arm64-v8a` 64 位或 `armeabi-v7a` 32 位）。
- **Android 5.1（API 22）老电视**：装独立包 `mydouyin-tv-api22-<版本>-<架构>.apk`（`dev.margbug.mydouyin.tv.legacy`）。
- **iOS / iPadOS 未签名侧载版（iOS / iPadOS 15.0+）**：下载 `mydouyin-ios-<版本>-unsigned.ipa`，通过 TrollStore（含 iOS 15.0–16.6.1 / iPadOS 16）、SideStore、AltStore 或 Sideloadly 侧载安装。
- 完整选包、TCL / 雷鸟国行电视安装方法与伴侣配对步骤见 [Android 端与客厅伴侣指南](guides/android-tv-and-companion.md)。

### 3. Docker Web 浏览器客户端（NAS / Linux）

在可信局域网的服务器上使用 [Web Compose 模板](docker-compose.web.yml)，须先设置 `MYDOUYIN_WEB_PASSWORD`，否则服务拒绝在局域网地址上启动。

```sh
docker compose -f docker-compose.web.yml up -d
```

在手机、平板或电脑打开 `http://<NAS_IP>:8080`，即可浏览、播放或接着阅读。镜像、源码构建和配对步骤见 [Web 部署指南](deploy/web.md)。

### 4. 无头 Docker 客厅伴侣服务端（NAS / Linux）

无需电脑常开，即可为 Android TV 提供 24 小时加密同步、十平台 WebUI 扫码 / Cookie 管理与内置 JRE 21 的 TVBox T3 引擎（详见 [deploy/README.md](deploy/README.md)）：

```sh
mkdir -p data && chown 10001:10001 data && docker compose up -d --build
```

启动后访问 `http://<NAS_IP>:43221`，口令见 `./data/admin-token`（`43221` 仅限局域网，异地连接电视只转发 `43220/tcp`）。

---

## 全局能力与快捷键概览

- **同进程双屏独立副窗口**：按 `T` 开启分屏，点击 **弹出独立窗口** 可在单进程内将副屏视频或 `MyLive` 网格迁出到第二块显示器独立缩放与全屏（支持 CLI `--new-window [模式]`），关闭或点 **收回分屏** 无损迁回且不互踢登录态。
- **隐身模式、置顶与后台省电**：播放栏眼睛按钮或全局热键开启隐身模式，鼠标移出即完全透明、点击穿透并自动暂停播放；`⌘⇧T` / `Ctrl+Shift+T` 随时置顶；Windows 最小化或缩到托盘 2 秒后停止视频纹理硬解，后台 GPU 解码占用降至 `0%`。
- **响度均衡与全局 AI 字幕**：内置跨流响度均衡与全局默认倍速；支持接入本机 `whisper-server` 或 OpenAI 兼容语音转写接口。Windows x64 还可直接下载 Whisper 识别模型与 Qwen 翻译模型生成离线字幕，支持可选 Vulkan GPU 加速，详见[本地 AI 字幕设置](guides/global-and-shortcuts.md#本地-ai-字幕windows-x64)。
- **完整快捷键、CLI 与诊断**：支持自定义全部播放与各模式快捷键（应用内按 `?` 查看），支持 CLI 唤起与无焦点后台控播（`mydouyin toggle / pause / next / prev / mute`），并在「设置 → 更新」提供一键复制诊断信息（含 HDR 状态、叠加层 DLL 与进程资源计数）。

查看完整快捷键总表、CLI 命令、Windows 兼容渲染模式、数据存储路径与常见问题：[全局功能、快捷键与 FAQ 指南](guides/global-and-shortcuts.md)。

---

## 性能与资源占用亮点

所有实测方法与数据记录于 [PERFORMANCE.md](PERFORMANCE.md)，版本演进记录于 [CHANGELOG.md](CHANGELOG.md)：

- **macOS 1080p 解码约 65 MB**：使用 `AVPlayerLayer` 原生视频层后，`VTDecoderXPCService` 物理内存由约 180 MB 降至约 65 MB。
- **macOS 刷视频零写盘**：显式启用 `AVURLAssetUsesNoPersistentCacheKey`，避免连看 8 条视频向 `$TMPDIR/MediaCache` 写入约 300 MB 临时文件。
- **按需签名页闲置自动释放**：抖音写操作签名页约 80 MB（闲置 10 秒销毁）；YouTube 隐藏 WebView 仅在铸造 PoToken / 签名时拉起（闲置 3 分钟销毁）。
- **起播延迟与并发控制**：虚拟化列表与 12 路封面下载 / 4 路解码上传 GPU 即释放 CPU 像素；红果 CENC 首轮 512 KiB 单次探测拉齐 `moov` 盒；代理分块缓存与 B 站 6 路多 CDN 并发加速显著缩短起播与拖拽等待。

---

## 从源码构建与测试

需要 **Go 1.27.3+**（通过 `go tool mygo` 调用内置 MyGo 工具链）：

```sh
# 本地开发运行
go run .

# 运行单元测试与仓库不变量校验
go test -short . ./internal/...
```

- **macOS 跨平台发版打包**（`darwin/arm64`、`darwin/amd64`、`windows/amd64`、`windows/arm64`、`linux/amd64`）：`./scripts/build-release.sh`（默认仅保留最新 1 份 `build.noindex/release-*`）。
- **发布至 Cloudflare R2 与 GitHub Releases**：`./scripts/publish-release.sh`（只发 R2 可加 `--r2-only`）。
- **Windows 本地打包（PowerShell 7）**：`./scripts/build-windows.ps1`（支持 `-Arch amd64`、`-Arch arm64`、`-Arch all`）。

---

## 路线图、贡献与开源许可

- **规划路线**：跨端与长期规划见 [ROADMAP.md](ROADMAP.md)。
- **反馈与贡献**：提交 bug 或建议请使用 [Issue 表单](https://github.com/margbug01/MyDouyin/issues/new/choose)（每个 issue 只写一件事）。提交 PR 前请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md)；使用 AI Agent 参与仓库开发前需安装 [pstack](https://github.com/backnotprop/pstack) 并加载 `poteto-mode`。
- **致谢**：感谢 [MyGo](https://github.com/egoist/mygo)、[openhongguo](https://github.com/beilunyang/openhongguo)（及 [J3n5en/openhongguo](https://github.com/J3n5en/openhongguo)）、[purego](https://github.com/ebitengine/purego)、[gen2brain/h265](https://github.com/gen2brain/h265)、[FongMi/TV](https://github.com/FongMi/TV)、[alist-tvbox](https://github.com/power721/alist-tvbox)、[xiugou-tv](https://github.com/qfw66/xiugou-tv) 与 [moejs](https://github.com/MoeForge/moejs) 等开源项目。
- **友链**：[LINUX DO](https://linux.do)（真诚、友善、团结、专业的开源与技术交流社区）。
- **开源许可**：本项目基于 [Apache License 2.0](LICENSE) 开源。
