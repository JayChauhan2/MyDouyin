# Android Phone / Tablet, Android TV, and Docker Companion guide

[Back to README](../../README.en.md) · [简体中文](../android-tv-and-companion.md)

MyDouyin mobile and TV builds share one native Go core (`internal/core`), delivering a touch UI for **Android Phones and Tablets** and a D-pad remote UI for **Android TV**. Pair Android TV with either the desktop companion or the **headless Linux / Docker companion server (`mydouyin-companion`)** to sync settings, sessions across all ten platforms, TVBox subscriptions, T3 spider execution, and watch history over LAN or remote networks.

---

## 1. Android Phone and Tablet (touch UI)

- **Immersive transparent status bar playback**: Android phones play fullscreen beneath a visible transparent status bar, automatically applying aspect-preserving zoom for vertical short dramas on tall portrait phones to eliminate top black bars (landscape videos and tablets remain fit-to-screen). Clean screen adds a subtle status-bar scrim, and danmaku, audio, and novel views respect display cutouts and system insets.
- **Touch typography and gestures**: MyFanqie distinguishes touch vs TV font-size ranges (`14–36 sp`, default `18 sp` on touch; `20–44 sp`, default `28 sp` on TV) and three page-width presets. Douyin Live and TV Live support vertical swipe channel switching.
- **Sleep timer**: Supports **End of episode** and `15` to `120 min` timers that pause playback automatically and release wake locks so the screen can turn off.

---

## 2. Android TV features

Android TV covers all ten built-in modes organized into six groups (Short Video, Hongguo, Long Video, Series & Movies, Multi-Live, Reading & Audio) plus the pure-Go `moejs` plugin runtime:

| Module | TV capabilities |
| --- | --- |
| **Four-tab settings and mode visibility** | Settings organizes into **General & Playback / Danmaku & Subtitles / Mode Manager / Platforms & Accounts**. Hide unused modes (keeping at least one enabled) and enable **Hide new modes by default** so future additions do not clutter your launcher; hidden modes also hide their rail, settings, and account entries. |
| **Global sleep timer** | **End of episode** and `15–120 min` sleep timer with automatic pause and screen-sleep release. |
| **Enhanced Douyin search and live zapping** | Single-mode Douyin search displays a horizontal **Users** rail, a **Live** rail, and an auto-paginating multi-column video grid; open creator profiles directly from search cards or playback to browse live rooms and full uploads. Press `Up` / `Down` in live fullscreen to zap channels. |
| **Hongguo auto next season and related works** | Automatically continues from a season finale into Episode 1 of the next released season. Detail pages and player drawers (**Episodes / Related / Comments**) aggregate multi-season entries, same-novel adaptations, and recommendations. |
| **MyFanqie reader and account sync** | Press `Right` / `Down` / `OK` for next page and `Left` / `Up` for previous page, auto-advancing at chapter ends. Long-press `OK` or press Menu for font size, page width, chapters, and TOC. Supports phone scan helper (`/remote`) cookie import and lossless desktop/Docker companion sync for sessions, cloud bookshelf, and reading progress. |
| **MyLive and MyXimalaya** | Includes 4-platform live viewing (paste room IDs or URLs via phone helper) and Ximalaya audio with `nyx` cloud history resume and honest lite listen-time metering. |
| **Air-mouse seek bar and resilient updates** | Long-video seek bars provide a `32 dp` hit target for air-mouse click and drag. Self-updates fall back from the primary mirror to GitHub Releases within 5 seconds and install via `PackageInstaller.Session` with archive pre-validation plus Android 6 / 8 permission and `ACTION_VIEW` fallbacks. |

---

## 3. Choosing and installing the Android APK

### 1. Pick the right build

Download from the [website mirror](https://mydouyin.pages.dev/#install), or **[GitHub Mobile Latest (`mobile-latest`)](https://github.com/margbug01/MyDouyin/releases/tag/mobile-latest)**:

- **Standard (Android 6.0+)**: If unsure of CPU ABI, install `mydouyin-tv-<version>-universal.apk`. If confirmed 64-bit OS, use the smaller `arm64-v8a`; for 32-bit OS, use `armeabi-v7a` (many TVs have 64-bit chips running 32-bit Android). x86 TV boxes are not supported.
- **Android 5.1 (API 22) legacy TVs**: Install `mydouyin-tv-api22-<version>-<abi>.apk` (separate package ID `dev.margbug.mydouyin.tv.legacy`, can coexist with standard builds). Because legacy system WebViews are outdated, web login and YouTube may be unavailable; use QR sign-in or companion sync instead.

### 2. Installation and TCL / Thunderbird China TV notes

Install via USB drive, LAN file transfer (with unknown sources enabled), or `adb install mydouyin-tv-<version>-universal.apk`.

**TCL / Thunderbird domestic Android 11+ firmware (2023+)**: The stock installer rejects all `adb install` / `pm install` calls with `INSTALL_FAILED_VERIFICATION_FAILURE` (`OverseasAppConfig: Verifying begin`). Copy the APK to a USB drive and install from the TV UI via TV Guard > App Install (or any TV file manager). If TV Guard (`com.tcl.guard`) was disabled, re-enable it first with `adb shell pm enable com.tcl.guard`. If you must use `adb`, temporarily disable the system installer and **re-enable it immediately after**:

```bash
adb shell pm disable-user --user 0 com.android.packageinstaller
adb install -r mydouyin-tv-<version>-armeabi-v7a.apk
adb shell pm enable --user 0 com.android.packageinstaller
```

---

## 4. Desktop companion and headless Linux / Docker companion server

Pair Android TV with either companion backend to sync settings, sessions across all ten platforms, TVBox subscriptions, T3 spider execution, and cross-device watch history:

### Option A: Built-in desktop companion

1. On macOS or Windows desktop, open **Settings > Living Room TV** and enable **Companion Service** (persists TCP port `43220` by default, overridable via `MYDOUYIN_COMPANION_PORT`, with multi-interface mDNS and `/24` unicast discovery).
2. On Android TV, open **Desktop Companion** in the sidebar, select the discovered host or use **Manual address** (`IP:43220`), and enter the 6-digit pairing code (valid 5 minutes).

### Option B: Headless Linux / Docker companion (`mydouyin-companion` + WebUI)

Runs 24/7 on Synology, fnOS, Unraid, Raspberry Pi, OpenWrt, or any Linux server without leaving a desktop computer on. Built as a zero-GUI, zero-CGO static Go binary (`linux/amd64` and `linux/arm64`) paired with Eclipse Temurin JRE 21 for TVBox T3 Spider execution and an embedded dark responsive WebUI (zero external CDN dependencies; supports cookie import for all 10 platforms and live QR sign-in for bilibili, Ximalaya, Huya, and Douyu).

```bash
# Quick start using docker-compose.yml in the repository root
mkdir -p data && chown 10001:10001 data
docker compose up -d --build

# Check health and inspect the auto-generated admin token
curl -fsS http://127.0.0.1:43221/healthz
cat ./data/admin-token
```

Open `http://<NAS_IP>:43221` in a LAN browser, enter the admin token, and manage pairing codes, accounts, TVBox subscriptions, proxies, and OpenAI-compatible TTS settings.

#### Port split and security boundaries

| Port | Purpose | Exposure policy |
| --- | --- | --- |
| `43220/tcp` | Encrypted Android TV companion sync (X25519 + HMAC + AES-GCM) | LAN; safe to port-forward alone if pairing a remote TV |
| `43219/udp` | LAN UDP broadcast / unicast discovery probe | LAN only; do not expose to WAN |
| `43221/tcp` | Admin WebUI and `/admin/api/*` (requires admin token) | **Trusted LAN or loopback only; never expose to public WAN** |

> [!NOTE]
> The headless container omits Chromium to stay small and does not advertise `WebEval` or `YTPrepare`; Android TV automatically falls back to on-device signing. For full NAS UID/GID setup, `network_mode: host`, and reverse-proxy rules, see [deploy/README.md](../../deploy/README.md).
