# Android 手机 / 平板、Android TV 与无头 Docker 客厅伴侣指南

[返回 README 总览](../README.md) · [English](en/android-tv-and-companion.md)

MyDouyin 移动端与大屏端共享一套原生 Go 内核（`internal/core`），覆盖 **Android 手机与平板（触屏沉浸界面）** 和 **Android TV（遥控器 D-pad 界面）**，并可搭配桌面端或 **无头 Linux / Docker 客厅伴侣（`mydouyin-companion`）** 实现配置、账号会话、TVBox 订阅源、T3 源引擎与观看历史的局域网或跨网加密同步。

---

## 一、Android 手机与平板（触屏体验）

- **透明状态栏沉浸全屏播放**：Android 手机端开启可见透明状态栏下全屏铺满播放，细长竖屏手机播放竖版短剧时自动等比填充消除顶部黑带（横屏片源与平板保持完整适应）；清屏态顶部保留轻薄渐变衬底，弹幕、音频与阅读页均避让系统安全区。
- **触屏排版与手势**：番茄小说阅读器按手机与 TV 区分字号范围（触屏 `14–36 sp` 默认 `18 sp`，TV `20–44 sp` 默认 `28 sp`）与三档版心宽度；抖音直播与电视直播支持上下滑动直接切台。
- **定时关闭**：支持「播完本集」以及 `15` 到 `120 分钟` 定时关闭，到点自动暂停并释放屏幕常亮息屏。

---

## 二、Android TV 功能与交互

Android TV 同步涵盖全部十种内置模式（六大分类组：短视频 / 红果短剧 / 长视频 / 影视 / 聚合直播 / 阅读听书）及纯 Go `moejs` 插件运行时：

| 模块 | 电视端特性 |
| --- | --- |
| **四栏设置与平台显隐管理** | 「设置」分为 **通用与播放 / 弹幕与字幕 / 平台管理 / 平台与账号** 四栏。支持按需隐藏不常用平台（至少保留 1 个），开启 **新增平台默认隐藏** 后新版本新增的平台不会打乱菜单布局；隐藏某平台后同步收起其侧栏入口、设置与账号项。 |
| **全局定时关闭** | 支持「播完本集」与 `15–120 分钟` 定时关闭，到点自动暂停并释放常亮息屏。 |
| **抖音搜索增强与直播切台** | 单模式搜索展示「用户」横栏、「直播」横栏与自动翻页的多列视频网格，支持从搜索卡片或播放页直接打开作者主页查看在播直播与全部作品；直播全屏支持遥控器 `↑` / `↓` 直接切台。 |
| **红果跨季连播与相关作品** | 播完本季最后一集自动衔接已上线下一季第 1 集；详情页与播放页抽屉（`选集 / 相关作品 / 评论`）聚合展示同系列多季、同原著不同版改编剧与相关推荐。 |
| **番茄小说与账号同步** | 遥控器 `→` / `↓` / OK 往后翻页、`←` / `↑` 往前翻页，翻到章末自动进入下一章；长按 OK 或按菜单键调字号、版心、切章与目录。支持手机扫码助手（`/remote`）导入 Cookie、桌面/Docker 客厅伴侣会话与书架无损合并同步，并自动拉取云书架与上报进度。 |
| **聚合直播与喜马拉雅** | 内置四平台聚合直播（支持手机扫码助手粘贴房间号或链接直开）与喜马拉雅（支持 `nyx` 云端历史跨端续播与极速版收听时长诚实计量）。 |
| **飞鼠进度条与在线自更新** | 长视频进度条提供 `32 dp` 指向遥控器 / 空中飞鼠点击与拖动热区；在线更新主源超时 5 秒自动回退 GitHub Release 镜像，通过 `PackageInstaller.Session` 预检后流式安装（兼容老版本安卓 6 / 8 的未知来源权限多级回退与 `ACTION_VIEW` 降级）。 |

---

## 三、Android / Android TV 安装包选型与安装

### 1. 选择对应的 APK

从 [官网国内加速下载页](https://mydouyin.pages.dev/#install) 或 **[GitHub 移动端最新版（`mobile-latest`）](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest)** 下载：

- **通用标准版（Android 6.0+）**：不确定芯片架构直接选 `mydouyin-tv-<版本>-universal.apk`；确认电视/手机为 64 位系统可选更小的 `arm64-v8a`，32 位系统选 `armeabi-v7a`（很多电视芯片为 64 位但系统为 32 位，装错会提示无法安装）。暂不支持 x86 盒子。
- **Android 5.1（API 22）老电视专用版**：下载 `mydouyin-tv-api22-<版本>-<架构>.apk`（独立包名 `dev.margbug.mydouyin.tv.legacy`，可与标准版共存）。因老系统自带 WebView 过旧，网页登录和 YouTube 可能受限，请改用扫码或客厅伴侣登录。

### 2. 安装方式与 TCL / 雷鸟国行电视说明

常规电视与手机可通过 U 盘、局域网传输（开启允许未知来源安装）或 `adb install mydouyin-tv-<版本>-universal.apk` 安装。

**TCL / 雷鸟国行电视（2023 年后的 Android 11 固件）**：系统安装器会拦截所有 `adb install` / `pm install` 并报 `INSTALL_FAILED_VERIFICATION_FAILURE`（日志见 `OverseasAppConfig: Verifying begin`），与包名或签名无关。请直接将 APK 拷到 U 盘，在电视界面通过「电视卫士 → 应用安装」（或文件管理器 / 当贝市场）安装。若此前停用过电视卫士，先运行 `adb shell pm enable com.tcl.guard`。如果只能通过 `adb` 安装，可按以下步骤临时停用系统安装器并在**装完后立刻恢复**：

```bash
adb shell pm disable-user --user 0 com.android.packageinstaller
adb install -r mydouyin-tv-<版本>-armeabi-v7a.apk
adb shell pm enable --user 0 com.android.packageinstaller
```

---

## 四、桌面客厅伴侣与无头 Linux / Docker 伴侣服务端

Android TV 可与两种伴侣配对同步配置、十平台账号登录态、TVBox 订阅源、T3 源引擎与观看历史：

### 方式 A：桌面端内置客厅伴侣

1. 在 macOS / Windows 桌面端打开「设置 → 客厅电视」，开启 **客厅伴侣服务**（默认固定监听 `43220/tcp`，可用 `MYDOUYIN_COMPANION_PORT` 覆盖；支持多网卡 mDNS 与 `/24` 子网单播发现）。
2. 在 Android TV 侧栏打开「桌面伴侣」，选择自动发现的电脑或点击「手动输入地址」填写 `IP:43220`，输入电脑上显示的 6 位配对码（5 分钟有效）即可完成绑定。

### 方式 B：无头 Linux / Docker 伴侣服务端（`mydouyin-companion` + WebUI）

适合群晖、飞牛 fnOS、Unraid、极空间、绿联、树莓派与软路由 24 小时常驻运行，无需保持电脑开机。纯 Go 零 GUI 静态编译（`linux/amd64` 与 `linux/arm64`），镜像预装 Eclipse Temurin JRE 21 开箱支持 TVBox T3 Spider 引擎，并提供零外部依赖暗色响应式 WebUI 管理台（支持 10 平台 Cookie 导入，其中 B 站、喜马拉雅、虎牙、斗鱼支持网页直出二维码扫码登录）。

```bash
# 使用仓库根目录 docker-compose.yml 快速构建并启动
mkdir -p data && chown 10001:10001 data
docker compose up -d --build

# 查看健康状态与自动生成的管理员口令
curl -fsS http://127.0.0.1:43221/healthz
cat ./data/admin-token
```

浏览器访问 `http://<NAS_IP>:43221` 登录 WebUI 即可管理配对码、十平台账号、TVBox 订阅源与代理/TTS 配置。

#### 端口分工与安全边界

| 端口 | 用途 | 暴露建议 |
| --- | --- | --- |
| `43220/tcp` | Android TV 端到端加密伴侣同步（X25519 + HMAC + AES-GCM） | 局域网开放；异地电视连接时可单独在路由器转发此端口 |
| `43219/udp` | 局域网 UDP 广播 / 单播发现探测 | 仅限局域网，勿转发到公网 |
| `43221/tcp` | 管理员 WebUI 与 `/admin/api/*`（需管理员口令） | **仅限受信任局域网或本机回环，严禁暴露至公网 WAN** |

> [!NOTE]
> 为保持镜像轻量，无头容器不捆绑 Chromium，因此不宣告 `WebEval` 与 `YTPrepare` 能力；Android TV 检测到后自动回退本机签名与解析。完整 NAS 权限配置、`network_mode: host` 与反向代理示例请查阅 [deploy/README.md](../deploy/README.md)。
