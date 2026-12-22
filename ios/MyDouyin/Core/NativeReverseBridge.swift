import Foundation
import Network
import UIKit
import WebKit

/// A site whose web login the core reuses (as tv/android NativeReverseBridge.kt WebLoginSite).
struct WebLoginSite: Sendable, Hashable {
    let domain: String
    let sessionCookies: [String]
    /// Whether the core's `seedCookies` are written into the page's cookie store before loading.
    let seedsCookies: Bool

    static let douyin = WebLoginSite(domain: "douyin.com", sessionCookies: ["sessionid", "sid_tt", "sessionid_ss"], seedsCookies: true)
    static let tiktok = WebLoginSite(domain: "tiktok.com", sessionCookies: ["sessionid", "sid_tt", "sessionid_ss"], seedsCookies: true)
    static let fanqie = WebLoginSite(domain: "fanqienovel.com", sessionCookies: ["sessionid", "sessionid_ss", "sid_tt"], seedsCookies: false)
    static let ximalaya = WebLoginSite(domain: "ximalaya.com", sessionCookies: ["1&_token", "1%26_token", "_token"], seedsCookies: false)
    static let all: [WebLoginSite] = [.douyin, .tiktok, .fanqie, .ximalaya]

    /// The site `url` belongs to, when it is plain https on port 443 with no credentials.
    static func matching(_ url: String) -> WebLoginSite? {
        guard let components = URLComponents(string: url),
              components.scheme?.lowercased() == "https",
              components.port == nil || components.port == 443,
              components.user == nil, components.password == nil,
              let host = components.host?.lowercased() else { return nil }
        return all.first { host == $0.domain || host.hasSuffix("." + $0.domain) }
    }

    func owns(cookieDomain: String) -> Bool {
        let domain = Self.normalized(cookieDomain)
        return domain == self.domain || domain.hasSuffix("." + self.domain)
    }

    static func normalized(_ cookieDomain: String) -> String {
        var domain = cookieDomain.lowercased()
        while domain.hasPrefix(".") { domain.removeFirst() }
        return domain
    }
}

enum NativeBridgeError: LocalizedError, Equatable {
    case timeout(Int)
    case pageFailed(String)
    case webContentTerminated
    case unsupported(String)

    var errorDescription: String? {
        switch self {
        case .timeout(let ms): return "网页脚本超时（\(ms) 毫秒）"
        case .pageFailed(let reason): return "页面打不开：\(reason)"
        case .webContentTerminated: return "WebView 内容进程已重启"
        case .unsupported(let method): return "unsupported method: \(method)"
        }
    }
}

/// iOS capabilities the Go core asks for (contract §4.1 "Reverse Bridge"): the
/// system HTTP proxy, pushed to POST /api/v1/native/proxy at start and on every
/// network change, and `webview.eval` requests on WS /api/v1/native/bridge, run
/// one at a time in one persistent hidden WKWebView.
@MainActor
final class NativeReverseBridge: NSObject {
    /// A desktop Safari UA: the login sites serve their desktop pages to it, and it matches the WebKit engine underneath.
    static let desktopUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"

    private let client: CoreClient
    private let wakeup = CoreSocketWakeup()
    private var bridgeTask: Task<Void, Never>?
    private var pathMonitor: NWPathMonitor?
    private var lastProxy: String?

    init(client: CoreClient) {
        self.client = client
        super.init()
    }

    func start() {
        guard bridgeTask == nil else { return }
        publishProxy(CoreRuntime.currentSystemProxyURL())
        let monitor = NWPathMonitor()
        monitor.pathUpdateHandler = { [weak self] _ in
            let proxy = CoreRuntime.currentSystemProxyURL()
            Task { @MainActor in
                self?.publishProxy(proxy)
                await AppStore.shared.refreshLoopbackProxyProbe()
            }
        }
        monitor.start(queue: DispatchQueue(label: "dev.margbug.mydouyin.bridge.path"))
        pathMonitor = monitor

        let client = self.client
        let wakeup = self.wakeup
        bridgeTask = Task { [weak self] in
            await CoreSocketLoop.run(
                open: { try client.bridgeWebSocket() },
                onOpen: { [weak self] in
                    await MainActor.run {
                        guard let self, self.lastProxy == nil else { return }
                        self.publishProxy(CoreRuntime.currentSystemProxyURL(), force: true)
                    }
                },
                onMessage: { text, socket in
                    // Answer each frame on its own so a slow eval never holds up reading the next one.
                    Task { @MainActor in
                        guard let self else { return }
                        let reply = await self.handle(text)
                        try? await socket.send(.string(reply))
                    }
                },
                wakeup: wakeup
            )
        }
    }

    /// Breaks out of backoff sleep (or any stale socket), republishes the active system proxy,
    /// and refreshes the loopback proxy-interception probe.
    func reconnectNow() {
        wakeup.reconnectNow()
        publishProxy(CoreRuntime.currentSystemProxyURL(), force: true)
        Task { @MainActor in
            await AppStore.shared.refreshLoopbackProxyProbe()
        }
    }

    /// Drops the cached Douyin page so the next bridge eval loads a fresh page, discarding any
    /// captcha modal left behind by a previously held-back read (#761, #1325).
    func reloadDouyinPage() {
        guard let current = pageKey else { return }
        let rawURL = current.hasPrefix("blank:") ? String(current.dropFirst("blank:".count)) : current
        if WebLoginSite.matching(rawURL) == .douyin {
            pageKey = nil
            pageLoaded = false
            pageError = nil
        }
    }

    func stop() {
        wakeup.reconnectNow()
        bridgeTask?.cancel()
        bridgeTask = nil
        pathMonitor?.cancel()
        pathMonitor = nil
        lastProxy = nil
        resetWebView(failing: CancellationError())
    }

    private func publishProxy(_ proxy: String, force: Bool = false) {
        guard force || proxy != lastProxy else { return }
        lastProxy = proxy
        let client = self.client
        Task { [weak self] in
            do {
                try await client.reportProxy(proxy)
            } catch {
                // Not delivered: let the next change, or the next start, send it again.
                if self?.lastProxy == proxy { self?.lastProxy = nil }
            }
        }
    }

    // MARK: - Frames

    /// Answers one bridge frame; a failure becomes the reply's `error`, never a dropped request.
    func handle(_ frame: String) async -> String {
        let decoder = CoreJSON.decoder()
        guard let request = try? decoder.decode(CoreBridgeRequest.self, from: Data(frame.utf8)) else {
            return Self.encode(CoreBridgeReply(id: "", error: "bad request frame"))
        }
        var reply = CoreBridgeReply(id: request.id)
        do {
            switch request.method {
            case "webview.eval":
                let params = try decoder.decode(CoreWebEvalParams.self, from: CoreJSON.encoder().encode(request.params))
                let result = try await serialized { try await self.eval(params) }
                reply.result = try decoder.decode(JSONValue.self, from: CoreJSON.encoder().encode(result))
            default:
                throw NativeBridgeError.unsupported(request.method)
            }
        } catch {
            reply.error = error.localizedDescription
        }
        return Self.encode(reply)
    }

    private static func encode(_ reply: CoreBridgeReply) -> String {
        guard let data = try? CoreJSON.encoder().encode(reply) else {
            return #"{"id":"","error":"encode failed"}"#
        }
        return String(decoding: data, as: UTF8.self)
    }

    // MARK: - One eval at a time

    private var evalTail: Task<Void, Never>?

    private func serialized<T: Sendable>(_ operation: @escaping @MainActor () async throws -> T) async throws -> T {
        let previous = evalTail
        let task = Task { @MainActor () async throws -> T in
            await previous?.value
            return try await operation()
        }
        evalTail = Task { _ = try? await task.value }
        return try await task.value
    }

    /// Runs `operation`, or fails with a timeout after `ms`; a timed-out operation is cancelled.
    private func withTimeout<T: Sendable>(ms: Int, _ operation: @escaping @MainActor () async throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<T, any Error>) in
            var settled = false
            func settle(_ result: Result<T, any Error>) -> Bool {
                guard !settled else { return false }
                settled = true
                continuation.resume(with: result)
                return true
            }
            let work = Task { @MainActor in
                do {
                    _ = settle(.success(try await operation()))
                } catch {
                    _ = settle(.failure(error))
                }
            }
            Task { @MainActor in
                try? await Task.sleepCompat(milliseconds: max(ms, 1))
                if settle(.failure(NativeBridgeError.timeout(ms))) {
                    work.cancel()
                    self.failPageWaiters(NativeBridgeError.timeout(ms))
                }
            }
        }
    }

    // MARK: - webview.eval

    private func eval(_ params: CoreWebEvalParams) async throws -> CoreWebEvalResult {
        try await withTimeout(ms: params.timeoutMs) { @MainActor in
            if !params.seedCookies.isEmpty, !params.blank, await self.seed(params.seedCookies, for: params.url) {
                self.pageKey = nil // another login: reload the page under it
            }
            var value = ""
            for attempt in 0...1 {
                let view = try await self.page(url: params.url, blank: params.blank)
                let generation = self.navigationGeneration
                do {
                    value = try await Self.evaluate(params.js, in: view)
                    break
                } catch {
                    // A WAF challenge or redirect navigated the page mid-eval: wait for it and retry once.
                    if attempt == 1 || generation == self.navigationGeneration || Task.isCancelled { throw error }
                }
            }
            return CoreWebEvalResult(value: value, cookies: await self.cookies(for: params.url))
        }
    }

    /// Settles `js` (an expression that may be a Promise) and answers it as text: a
    /// string as it is, anything else as JSON. Inlined rather than eval'd, so a page CSP cannot block it.
    private static func evaluate(_ js: String, in view: WKWebView) async throws -> String {
        var expression = js.trimmingCharacters(in: .whitespacesAndNewlines)
        while expression.hasSuffix(";") {
            expression.removeLast()
        }
        let result = try await view.callAsyncJavaScript("return await (\n\(expression)\n);", contentWorld: .page)
        switch result {
        case nil, is NSNull:
            return "null"
        case let text as String:
            return text
        case let number as NSNumber:
            return CFGetTypeID(number) == CFBooleanGetTypeID() ? (number.boolValue ? "true" : "false") : number.stringValue
        case let object?:
            guard JSONSerialization.isValidJSONObject(object),
                  let data = try? JSONSerialization.data(withJSONObject: object) else { return "null" }
            return String(decoding: data, as: UTF8.self)
        }
    }

    // MARK: - The page

    private var webView: WKWebView?
    /// What is loaded: the URL, or "blank:" + URL for an empty page at its origin.
    private var pageKey: String?
    private var pageLoaded = false
    private var pageError: (any Error)?
    private var pageWaiters: [UUID: CheckedContinuation<Void, any Error>] = [:]
    private var navigationGeneration = 0

    /// The web view with `url` loaded (or a blank page at its origin), loading it only
    /// when it is not the page already open: YouTube's BotGuard keeps state in the page.
    private func page(url: String, blank: Bool) async throws -> WKWebView {
        guard let target = URL(string: url) else { throw NativeBridgeError.pageFailed(url) }
        let view = webView ?? makeWebView()
        attach(view)
        let key = blank ? "blank:" + url : url
        if pageKey != key {
            let site = WebLoginSite.matching(url)
            view.customUserAgent = site == nil ? nil : Self.desktopUserAgent
            // A login page laid out at 1x1 hides its centered prompt.
            let size = !blank && site == .douyin ? CGSize(width: 1280, height: 800) : CGSize(width: 1, height: 1)
            view.frame = CGRect(origin: .zero, size: size)
            pageKey = key
            pageLoaded = false
            pageError = nil
            if blank {
                view.loadHTMLString("<!doctype html><html><head></head><body></body></html>", baseURL: target)
            } else {
                view.load(URLRequest(url: target))
            }
        }
        try await waitForPage()
        return view
    }

    private func makeWebView() -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .default()
        configuration.defaultWebpagePreferences.allowsContentJavaScript = true
        configuration.mediaTypesRequiringUserActionForPlayback = .all
        configuration.allowsInlineMediaPlayback = true
        let view = WKWebView(frame: CGRect(x: 0, y: 0, width: 1, height: 1), configuration: configuration)
        view.navigationDelegate = self
        view.isUserInteractionEnabled = false
        view.accessibilityElementsHidden = true
        // Kept in a window, behind everything and all but transparent, so WebKit does not throttle its timers.
        view.alpha = 0.01
        webView = view
        return view
    }

    private func attach(_ view: WKWebView) {
        guard view.window == nil else { return }
        let windows = UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
            .flatMap(\.windows)
        guard let window = windows.first(where: \.isKeyWindow) ?? windows.first else { return }
        window.insertSubview(view, at: 0)
    }

    private func waitForPage() async throws {
        if let pageError { throw pageError }
        if pageLoaded { return }
        let id = UUID()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, any Error>) in
                if Task.isCancelled {
                    continuation.resume(throwing: CancellationError())
                } else {
                    pageWaiters[id] = continuation
                }
            }
        } onCancel: {
            Task { @MainActor in self.pageWaiters.removeValue(forKey: id)?.resume(throwing: CancellationError()) }
        }
    }

    private func finishPage(_ error: (any Error)?) {
        pageLoaded = error == nil
        pageError = error
        if error != nil { pageKey = nil } // load it again next time
        let waiters = pageWaiters
        pageWaiters = [:]
        for continuation in waiters.values {
            if let error {
                continuation.resume(throwing: error)
            } else {
                continuation.resume()
            }
        }
    }

    private func failPageWaiters(_ error: any Error) {
        if !pageLoaded {
            pageKey = nil
        }
        let waiters = pageWaiters
        pageWaiters = [:]
        for continuation in waiters.values {
            continuation.resume(throwing: error)
        }
    }

    private func resetWebView(failing error: any Error) {
        webView?.navigationDelegate = nil
        webView?.stopLoading()
        webView?.removeFromSuperview()
        webView = nil
        pageKey = nil
        pageLoaded = false
        pageError = nil
        failPageWaiters(error)
    }

    // MARK: - Cookies

    /// Writes the core's login cookies for Douyin or TikTok into the web view's store.
    /// Returns true when they carry a different login than the store had, so the page must reload.
    private func seed(_ seeds: [CoreCookie], for url: String) async -> Bool {
        guard let site = WebLoginSite.matching(url), site.seedsCookies else { return false }
        let now = Int64(Date().timeIntervalSince1970)
        let valid = seeds.filter { cookie in
            let domain = WebLoginSite.normalized(cookie.domain)
            let forbidden = { (text: String) in text.unicodeScalars.contains { $0 == ";" || CharacterSet.controlCharacters.contains($0) } }
            return (domain.isEmpty || site.owns(cookieDomain: domain))
                && !cookie.name.trimmingCharacters(in: .whitespaces).isEmpty
                && !cookie.name.contains("=") && !cookie.value.isEmpty
                && (cookie.expires <= 0 || cookie.expires > now)
                && (cookie.path.isEmpty || cookie.path.hasPrefix("/"))
                && !forbidden(cookie.name) && !forbidden(cookie.value) && !forbidden(cookie.path)
        }
        guard let session = site.sessionCookies.lazy.compactMap({ name in valid.first { $0.name == name } }).first else {
            return false
        }
        let store = WKWebsiteDataStore.default().httpCookieStore
        let existing = await store.allCookies().filter { site.owns(cookieDomain: $0.domain) }
        let changedLogin = !existing.contains { $0.name == session.name && $0.value == session.value }
        for cookie in valid {
            let domain = WebLoginSite.normalized(cookie.domain).isEmpty ? site.domain : WebLoginSite.normalized(cookie.domain)
            let present = existing.contains {
                $0.name == cookie.name && WebLoginSite.normalized($0.domain) == domain && !$0.value.isEmpty
            }
            if present, !changedLogin { continue }
            var properties: [HTTPCookiePropertyKey: Any] = [
                .name: cookie.name,
                .value: cookie.value,
                .domain: "." + domain,
                .path: cookie.path.isEmpty ? "/" : cookie.path,
                .secure: "TRUE",
            ]
            if cookie.expires > 0 {
                properties[.expires] = Date(timeIntervalSince1970: TimeInterval(cookie.expires))
            }
            if cookie.httpOnly {
                properties[HTTPCookiePropertyKey("HttpOnly")] = "TRUE"
            }
            if let httpCookie = HTTPCookie(properties: properties) {
                await store.setCookie(httpCookie)
            }
        }
        return changedLogin
    }

    /// The cookies `url` would send, plus the login site's own (www.douyin.com for
    /// creator.douyin.com), so a session cookie set on the bare domain is never missed.
    private func cookies(for url: String) async -> [CoreCookie] {
        guard let host = URL(string: url)?.host?.lowercased() else { return [] }
        let site = WebLoginSite.matching(url)
        let all = await WKWebsiteDataStore.default().httpCookieStore.allCookies()
        var seen = Set<String>()
        return all.compactMap { cookie in
            let domain = WebLoginSite.normalized(cookie.domain)
            let sendsToHost = host == domain || host.hasSuffix("." + domain)
            let siteCookie = site.map { domain == $0.domain || domain == "www." + $0.domain } ?? false
            guard sendsToHost || siteCookie else { return nil }
            guard seen.insert(cookie.name + "\u{0}" + cookie.domain + "\u{0}" + cookie.path).inserted else { return nil }
            return CoreCookie(
                name: cookie.name,
                value: cookie.value,
                domain: cookie.domain,
                path: cookie.path,
                expires: Int64(cookie.expiresDate?.timeIntervalSince1970 ?? 0),
                secure: cookie.isSecure,
                httpOnly: cookie.isHTTPOnly
            )
        }
    }
}

extension NativeReverseBridge: WKNavigationDelegate {
    func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
        guard webView === self.webView else { return }
        navigationGeneration += 1
        pageLoaded = false
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        guard webView === self.webView else { return }
        finishPage(nil)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
        guard webView === self.webView, !Self.isCancelledNavigation(error) else { return }
        finishPage(NativeBridgeError.pageFailed(error.localizedDescription))
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
        guard webView === self.webView, !Self.isCancelledNavigation(error) else { return }
        finishPage(NativeBridgeError.pageFailed(error.localizedDescription))
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        guard webView === self.webView else { return }
        resetWebView(failing: NativeBridgeError.webContentTerminated)
    }

    /// A navigation replaced by the next one (a redirect, or our own reload) is not a failure.
    private static func isCancelledNavigation(_ error: any Error) -> Bool {
        let nsError = error as NSError
        return nsError.domain == NSURLErrorDomain && nsError.code == NSURLErrorCancelled
    }
}
