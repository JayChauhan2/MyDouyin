package dev.margbug.mydouyin.tv.ui

import android.app.Activity
import android.app.PendingIntent
import android.content.ActivityNotFoundException
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipDescription
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.util.Log
import androidx.core.content.FileProvider
import dev.margbug.mydouyin.tv.BuildConfig
import dev.margbug.mydouyin.tv.core.TvDownload
import dev.margbug.mydouyin.tv.core.TvUpdate
import dev.margbug.mydouyin.tv.core.runningAbi
import java.io.File
import java.lang.ref.WeakReference
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow

/**
 * Settings' 版本与更新 (#304). The core checks the release, picks the APK for this box and downloads
 * it with its SHA-256 checked; the app shows where that is and hands the APK to the system installer.
 */
sealed interface UpdateUi {
    data object Idle : UpdateUi
    data object Checking : UpdateUi
    data class Latest(val version: String) : UpdateUi
    data class Found(val update: TvUpdate) : UpdateUi
    data class Downloading(val update: TvUpdate, val done: Long, val total: Long) : UpdateUi
    /**
     * The checked APK; [needsPermission] while the system does not let the app install packages,
     * [installing] while streaming the APK into [PackageInstaller.Session].
     */
    data class Ready(
        val update: TvUpdate,
        val path: String,
        val needsPermission: Boolean = false,
        val installing: Boolean = false,
        val permissionAttempted: Boolean = false,
    ) : UpdateUi
    /** With [update], retrying downloads it again; without, it checks again. */
    data class Failed(val message: String, val update: TvUpdate? = null) : UpdateUi
}

/** The release named by [UpdateUi] states past a check. */
val UpdateUi.release: TvUpdate?
    get() = when (this) {
        is UpdateUi.Found -> update
        is UpdateUi.Downloading -> update
        is UpdateUi.Ready -> update
        is UpdateUi.Failed -> update
        else -> null
    }

internal fun checked(r: TvUpdate): UpdateUi = when {
    !r.newer -> UpdateUi.Latest(r.latest)
    r.asset.isEmpty() -> UpdateUi.Failed("新版本 ${r.latest} 没有适合这台设备的安装包")
    else -> UpdateUi.Found(r)
}

/** One poll of the core's download; an empty state is a cancelled one. */
internal fun downloadStep(update: TvUpdate, d: TvDownload): UpdateUi = when (d.state) {
    "downloading" -> UpdateUi.Downloading(update, d.done, d.total)
    "ready" -> UpdateUi.Ready(update, d.path)
    "failed" -> UpdateUi.Failed(d.error.ifEmpty { "下载失败" }, update)
    else -> UpdateUi.Found(update)
}

/** Release notes are the desktop's Markdown: drop the emphasis marks a TV shows as text. */
internal fun plainNotes(notes: String): String = notes.replace("**", "").replace("`", "").trim()

/** 0.2.91 · 标准版 · arm64-v8a */
fun appVersionLine(context: Context): String {
    val variant = if (BuildConfig.APPLICATION_ID.endsWith(".legacy")) "API 22 兼容版" else "标准版"
    return listOfNotNull(BuildConfig.VERSION_NAME.substringBefore('-'), variant, runningAbi(context)).joinToString(" · ")
}

/** Immediate outcome of handing a downloaded APK to Android's installer. */
sealed interface ApkInstallResult {
    /** Streamed into [PackageInstaller.Session]; confirmation/result arrives via [ApkInstallReceiver]. */
    data object SessionCommitted : ApkInstallResult
    /** Fell back to external ACTION_VIEW installer activity. */
    data object StartedFallback : ApkInstallResult
    data class Failed(val message: String) : ApkInstallResult
}

/** Asynchronous status broadcast from [PackageInstaller.Session.commit]. */
sealed interface ApkInstallEvent {
    data object PendingUserAction : ApkInstallEvent
    data object Succeeded : ApkInstallEvent
    data object Aborted : ApkInstallEvent
    data class Failed(val message: String) : ApkInstallEvent
}

internal fun validateApkArchive(
    fileExists: Boolean,
    fileLength: Long,
    expectedPackage: String,
    parsedPackage: String?,
): String? = when {
    !fileExists || fileLength <= 0L -> "安装包文件不存在或为空，请重新下载"
    parsedPackage.isNullOrBlank() -> "安装包无法解析，可能与当前系统不兼容或文件损坏"
    parsedPackage != expectedPackage -> "安装包类型不匹配（当前 $expectedPackage，安装包 $parsedPackage）"
    else -> null
}

internal fun installEventFromStatus(status: Int, statusMessage: String?): ApkInstallEvent = when (status) {
    PackageInstaller.STATUS_PENDING_USER_ACTION -> ApkInstallEvent.PendingUserAction
    PackageInstaller.STATUS_SUCCESS -> ApkInstallEvent.Succeeded
    PackageInstaller.STATUS_FAILURE_ABORTED -> ApkInstallEvent.Aborted
    PackageInstaller.STATUS_FAILURE_STORAGE -> ApkInstallEvent.Failed("存储空间不足，无法安装更新")
    PackageInstaller.STATUS_FAILURE_INCOMPATIBLE -> ApkInstallEvent.Failed("安装包与当前设备不兼容")
    PackageInstaller.STATUS_FAILURE_CONFLICT -> ApkInstallEvent.Failed("与已安装应用签名冲突，请卸载后手动安装")
    PackageInstaller.STATUS_FAILURE_INVALID -> ApkInstallEvent.Failed(withDetail("安装包无效或解析失败", statusMessage))
    PackageInstaller.STATUS_FAILURE_BLOCKED -> ApkInstallEvent.Failed(withDetail("系统禁止安装此更新", statusMessage))
    else -> ApkInstallEvent.Failed(withDetail("安装失败", statusMessage))
}

internal fun isUnpromptedSessionRejection(status: Int, sessionConfirmed: Boolean): Boolean =
    !sessionConfirmed && (
        status == PackageInstaller.STATUS_FAILURE_BLOCKED ||
            status == PackageInstaller.STATUS_FAILURE ||
            status == PackageInstaller.STATUS_FAILURE_INVALID ||
            status == PackageInstaller.STATUS_FAILURE_ABORTED
        )

internal fun applyInstallEvent(current: UpdateUi, event: ApkInstallEvent): Pair<UpdateUi, String?> {
    if (current !is UpdateUi.Ready) return current to null
    return when (event) {
        ApkInstallEvent.PendingUserAction -> current.copy(installing = false) to null
        ApkInstallEvent.Succeeded -> current.copy(installing = false) to "更新安装完成"
        ApkInstallEvent.Aborted -> current.copy(installing = false) to "已取消安装"
        is ApkInstallEvent.Failed -> UpdateUi.Failed(event.message, current.update) to null
    }
}

private fun withDetail(prefix: String, detail: String?): String {
    val clean = detail?.trim().orEmpty()
    return if (clean.isEmpty()) prefix else "$prefix（$clean）"
}

/**
 * Grants world-read on [apk] and world-traverse on every parent directory up through [cacheDir]'s
 * parent (`dataDir`), so Android 6 and older external installers can open `file://` URIs (#410).
 */
@Suppress("SetWorldReadable")
internal fun readableByOthers(cacheDir: File, apk: File) {
    apk.setReadable(true, false)
    val stopAt = cacheDir.parentFile ?: cacheDir
    var dir = apk.parentFile
    while (dir != null) {
        dir.setExecutable(true, false)
        if (dir == stopAt) break
        dir = dir.parentFile
    }
    stopAt.setExecutable(true, false)
}

/**
 * Hands a checked APK to Android's [PackageInstaller.Session] so the full archive is staged inside
 * the system installer before our app leaves the foreground (#410), avoiding LMK process death,
 * cache eviction, and OEM FileProvider/file:// parse failures. Falls back to ACTION_VIEW if session
 * creation or commit throws, or if the committed session never answers (#975).
 */
object ApkInstall {
    private const val TAG = "ApkInstall"
    internal const val APK_MIME_TYPE = "application/vnd.android.package-archive"
    internal const val ACTION_INSTALL_RESULT = "dev.margbug.mydouyin.tv.action.INSTALL_RESULT"
    internal const val EXTRA_APK_PATH = "apk_path"
    private val MIUI_INSTALLER_PACKAGES = setOf(
        "com.miui.packageinstaller",
        "com.miui.global.packageinstaller",
    )
    private val XIAOMI_BRANDS = setOf("xiaomi", "redmi", "poco")

    /**
     * How long a committed session may stay silent before ACTION_VIEW takes over. VIDDA's Android 11
     * ROM seals and commits the session but never sends any status, not even PENDING_USER_ACTION (#975).
     */
    internal const val COMMIT_ANSWER_TIMEOUT_MS = 8_000L

    @Volatile
    private var confirmedSessionId: Int = -1

    /** The committed session the watchdog still waits on; set before commit, cleared by its first status. */
    @Volatile
    private var unansweredSessionId: Int = -1

    /** Sessions this app abandoned; their late ABORTED broadcasts are not about the current install. */
    private val abandonedSessionIds: MutableSet<Int> = java.util.Collections.synchronizedSet(HashSet())

    private val main by lazy { Handler(Looper.getMainLooper()) }

    private val _events = MutableSharedFlow<ApkInstallEvent>(extraBufferCapacity = 4)
    val events: SharedFlow<ApkInstallEvent> = _events

    internal fun emitEvent(event: ApkInstallEvent) {
        _events.tryEmit(event)
    }

    internal fun markSessionConfirmed(sessionId: Int) {
        if (sessionId >= 0) confirmedSessionId = sessionId
    }

    internal fun wasSessionConfirmed(sessionId: Int): Boolean =
        sessionId >= 0 && confirmedSessionId == sessionId

    /** Records that [sessionId] answered; false when it is a session this app already abandoned. */
    internal fun answered(sessionId: Int): Boolean {
        if (sessionId in abandonedSessionIds) return false
        if (sessionId == unansweredSessionId) unansweredSessionId = -1
        return true
    }

    /**
     * Android 8 asks the user to let each app install packages. Before it one global 未知来源 switch
     * decides: off, the system installer refuses the APK with the ROM's own words (a Skyworth 5.1 TV
     * sends the user to the maker's website, #1054), so the update asks for the switch first (#1065).
     */
    fun allowed(context: Context): Boolean =
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
            @Suppress("DEPRECATION")
            runCatching { Settings.Secure.getInt(context.contentResolver, Settings.Secure.INSTALL_NON_MARKET_APPS, 1) != 0 }.getOrDefault(true)
        } else {
            runCatching { context.packageManager.canRequestPackageInstalls() }.getOrDefault(true)
        }

    /** Whether the app's activity is off screen; set by [MainActivity] (#1065). */
    @Volatile
    private var inBackground = false

    /** Live foreground activity, used so Android 14+ / HyperOS 2 BAL allows launching installer UIs (#1260). */
    @Volatile
    private var foregroundActivity: WeakReference<Activity>? = null

    /** The installer screen waiting for the app to come back on screen. */
    @Volatile
    private var deferredLaunch: Intent? = null

    fun onAppBackground() {
        inBackground = true
        foregroundActivity = null
    }

    /** Opens the installer screen an off-screen install could not open, from the activity now on screen. */
    fun onAppForeground(activity: Context) {
        inBackground = false
        foregroundActivity = (activity as? Activity)?.let(::WeakReference)
        val intent = deferredLaunch ?: return
        deferredLaunch = null
        runCatching { activity.startActivity(intent) }.onFailure {
            Log.w(TAG, "deferred installer screen failed", it)
            emitEvent(ApkInstallEvent.Failed(launchErrorMessage(it)))
        }
    }

    private fun launchContext(fallback: Context): Context {
        if (fallback is Activity) return fallback
        val host = foregroundActivity?.get()
        if (host != null && !host.isFinishing && !host.isDestroyed) return host
        return fallback
    }

    /**
     * Opens [intent], an installer screen. Android 10+ silently drops an activity start from an app
     * that is off screen, as when a download finishes after the user left (HyperOS on a Xiaomi
     * 22041216C never showed the confirmation, #1065): such a start waits for [onAppForeground].
     * When on screen, routes through the live foreground [Activity] so Android 14+ / HyperOS 2 do
     * not block a BroadcastReceiver or Application context from opening the system installer (#1260).
     */
    internal fun launch(context: Context, intent: Intent, sdkInt: Int = Build.VERSION.SDK_INT) {
        if (sdkInt >= Build.VERSION_CODES.Q && inBackground) {
            Log.i(TAG, "app off screen, installer screen waits for it: ${intent.action}")
            deferredLaunch = intent
            return
        }
        launchContext(context).startActivity(intent)
    }

    private fun readSystemProperty(key: String): String = runCatching {
        val cls = Class.forName("android.os.SystemProperties")
        val getter = cls.getMethod("get", String::class.java, String::class.java)
        (getter.invoke(null, key, "") as? String).orEmpty().trim()
    }.getOrDefault("")

    private fun isMiuiOrHyperOs(): Boolean =
        readSystemProperty("ro.miui.ui.version.name").isNotEmpty() ||
            readSystemProperty("ro.miui.ui.version.code").isNotEmpty() ||
            readSystemProperty("ro.mi.os.version.name").isNotEmpty()

    private fun isXiaomiDevice(manufacturer: String, brand: String): Boolean =
        manufacturer.trim().lowercase() in XIAOMI_BRANDS ||
            brand.trim().lowercase() in XIAOMI_BRANDS

    private fun isPackageInstalledAndEnabled(context: Context, packageName: String): Boolean = runCatching {
        val pm = context.packageManager
        val info = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.getPackageInfo(packageName, PackageManager.PackageInfoFlags.of(0))
        } else {
            @Suppress("DEPRECATION")
            pm.getPackageInfo(packageName, 0)
        }
        info.applicationInfo?.enabled != false
    }.getOrDefault(false)

    private fun queryActivityPackages(context: Context, intent: Intent, flags: Int): List<String> = runCatching {
        val pm = context.packageManager
        val resolved = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.queryIntentActivities(intent, PackageManager.ResolveInfoFlags.of(flags.toLong()))
        } else {
            @Suppress("DEPRECATION")
            pm.queryIntentActivities(intent, flags)
        }
        resolved.mapNotNull { it.activityInfo?.packageName }.distinct()
    }.getOrDefault(emptyList())

    private fun resolveInstallerPackages(context: Context, intent: Intent): List<String> {
        val packages = LinkedHashSet<String>()
        packages += queryActivityPackages(context, intent, PackageManager.MATCH_DEFAULT_ONLY)
        if (packages.isEmpty()) {
            packages += queryActivityPackages(context, intent, 0)
        }
        if (packages.isEmpty()) {
            val mimeOnly = Intent(Intent.ACTION_VIEW).setType(APK_MIME_TYPE)
            packages += queryActivityPackages(context, mimeOnly, PackageManager.MATCH_DEFAULT_ONLY)
        }
        for (miuiPkg in MIUI_INSTALLER_PACKAGES) {
            if (isPackageInstalledAndEnabled(context, miuiPkg)) {
                packages += miuiPkg
            }
        }
        return packages.toList()
    }

    private fun hasMiuiPackageInstaller(context: Context): Boolean {
        val probe = Intent(Intent.ACTION_VIEW).setDataAndType(
            Uri.parse("content://${context.packageName}.update/probe.apk"),
            APK_MIME_TYPE,
        )
        return resolveInstallerPackages(context, probe).any { it in MIUI_INSTALLER_PACKAGES }
    }

    /**
     * Xiaomi MIUI / HyperOS's customized `com.miui.packageinstaller` breaks third-party
     * `PackageInstaller.Session` confirmation intents (`CONFIRM_INSTALL`) when MIUI optimization
     * is enabled: its confirmation trampoline flashes briefly and exits silently without installing
     * or emitting a retryable error (#1320). On Android 7+ (API 24+, where FileProvider content://
     * URIs work), launch MIUI/HyperOS directly through ACTION_VIEW + FileProvider + ClipData +
     * explicit URI read grants instead of committing a session first; API 22/23 legacy builds and
     * non-MIUI devices keep the PackageInstaller.Session primary path (#410).
     */
    internal fun prefersActionViewInstall(
        context: Context,
        sdkInt: Int = Build.VERSION.SDK_INT,
        manufacturer: String = Build.MANUFACTURER.orEmpty(),
        brand: String = Build.BRAND.orEmpty(),
    ): Boolean {
        if (sdkInt < Build.VERSION_CODES.N) return false
        if (hasMiuiPackageInstaller(context)) return true
        if (isMiuiOrHyperOs()) return true
        return sdkInt >= Build.VERSION_CODES.Q && isXiaomiDevice(manufacturer, brand)
    }

    fun start(context: Context, apk: File): ApkInstallResult {
        val archiveErr = validateApkArchive(
            fileExists = apk.isFile,
            fileLength = if (apk.isFile) apk.length() else 0L,
            expectedPackage = context.packageName,
            parsedPackage = if (apk.isFile && apk.length() > 0L) parseArchivePackageName(context, apk) else null,
        )
        if (archiveErr != null) {
            return ApkInstallResult.Failed(archiveErr)
        }
        if (prefersActionViewInstall(context)) {
            val viewResult = startViaActionView(context, apk)
            if (viewResult !is ApkInstallResult.Failed) {
                return viewResult
            }
            Log.w(TAG, "ACTION_VIEW install failed on MIUI/Xiaomi (${viewResult.message}), falling back to PackageInstaller.Session")
            return try {
                val sessionId = installViaSession(context, apk)
                main.postDelayed({ fallBackIfUnanswered(context, sessionId, apk) }, COMMIT_ANSWER_TIMEOUT_MS)
                ApkInstallResult.SessionCommitted
            } catch (t: Throwable) {
                Log.w(TAG, "PackageInstaller.Session fallback also failed", t)
                viewResult
            }
        }
        return try {
            val sessionId = installViaSession(context, apk)
            main.postDelayed({ fallBackIfUnanswered(context, sessionId, apk) }, COMMIT_ANSWER_TIMEOUT_MS)
            ApkInstallResult.SessionCommitted
        } catch (t: Throwable) {
            Log.w(TAG, "PackageInstaller.Session failed, falling back to ACTION_VIEW", t)
            startViaActionView(context, apk)
        }
    }

    private fun parseArchivePackageName(context: Context, apk: File): String? = runCatching {
        val pm = context.packageManager
        val info = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            pm.getPackageArchiveInfo(apk.absolutePath, PackageManager.PackageInfoFlags.of(0))
        } else {
            @Suppress("DEPRECATION")
            pm.getPackageArchiveInfo(apk.absolutePath, 0)
        }
        info?.packageName
    }.getOrNull()

    /**
     * The #975 watchdog, on the main thread like [ApkInstallReceiver]: a session still silent after
     * [COMMIT_ANSWER_TIMEOUT_MS] is abandoned and the APK goes to the ACTION_VIEW installer instead.
     */
    private fun fallBackIfUnanswered(context: Context, sessionId: Int, apk: File) {
        if (unansweredSessionId != sessionId) return
        unansweredSessionId = -1
        Log.w(TAG, "session $sessionId gave no status in ${COMMIT_ANSWER_TIMEOUT_MS}ms, falling back to ACTION_VIEW")
        abandon(context.packageManager.packageInstaller, sessionId)
        emitEvent(
            when (val fb = startViaActionView(context, apk)) {
                is ApkInstallResult.Failed -> ApkInstallEvent.Failed("系统安装程序没有响应，备用安装方式也失败：${fb.message}")
                else -> ApkInstallEvent.PendingUserAction
            },
        )
    }

    private fun abandon(installer: PackageInstaller, sessionId: Int) {
        abandonedSessionIds += sessionId
        runCatching { installer.abandonSession(sessionId) }
            .onFailure { Log.w(TAG, "abandonSession($sessionId) failed", it) }
    }

    /** Returns the committed session's id. */
    private fun installViaSession(context: Context, apk: File): Int {
        val installer = context.packageManager.packageInstaller
        // Sessions a silent ROM left sealed and committed pile up across attempts (#975).
        runCatching { installer.mySessions }.getOrDefault(emptyList()).forEach { abandon(installer, it.sessionId) }
        val length = apk.length()
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setSize(length)
            setAppPackageName(context.packageName)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                setInstallReason(PackageManager.INSTALL_REASON_USER)
            }
        }
        val sessionId = installer.createSession(params)
        abandonedSessionIds -= sessionId
        if (confirmedSessionId == sessionId) confirmedSessionId = -1
        try {
            installer.openSession(sessionId).use { session ->
                session.openWrite("update.apk", 0, length).use { out ->
                    apk.inputStream().use { input ->
                        input.copyTo(out, bufferSize = 64 * 1024)
                    }
                    session.fsync(out)
                }
                val callback = Intent(context, ApkInstallReceiver::class.java)
                    .setAction(ACTION_INSTALL_RESULT)
                    .putExtra(EXTRA_APK_PATH, apk.absolutePath)
                val flags = PendingIntent.FLAG_UPDATE_CURRENT or
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
                val pi = PendingIntent.getBroadcast(context, sessionId, callback, flags)
                unansweredSessionId = sessionId
                session.commit(pi.intentSender)
            }
        } catch (t: Throwable) {
            abandon(installer, sessionId)
            throw t
        }
        return sessionId
    }

    /**
     * Copies [apk] into app-specific external cache (`externalCacheDir/update/`) when available.
     * Xiaomi HyperOS 2's package installer trampoline rejects or fails to read `FileProvider` URIs
     * backed by internal private `cacheDir` on some Android 14 builds (#1260). Falls back to [apk]
     * whenever external cache is unavailable or unwritable.
     */
    internal fun stageForExternalInstaller(context: Context, apk: File): File {
        val extCache = runCatching { context.externalCacheDir }.getOrNull() ?: return apk
        val dir = File(extCache, "update")
        val target = File(dir, apk.name)
        val sameFile = runCatching { apk.canonicalFile == target.canonicalFile }.getOrDefault(false)
        if (sameFile) return apk
        return runCatching {
            if (!dir.isDirectory && !dir.mkdirs()) return apk
            dir.listFiles()?.forEach { old ->
                if (old.name != target.name) old.delete()
            }
            if (target.isFile && target.length() == apk.length() && target.lastModified() == apk.lastModified()) {
                return target
            }
            val tmp = File(dir, "${apk.name}.tmp")
            try {
                apk.inputStream().use { input ->
                    tmp.outputStream().use { output ->
                        input.copyTo(output, bufferSize = 64 * 1024)
                    }
                }
                if (target.exists() && !target.delete()) {
                    apk.inputStream().use { input ->
                        target.outputStream().use { output ->
                            input.copyTo(output, bufferSize = 64 * 1024)
                        }
                    }
                    tmp.delete()
                } else if (!tmp.renameTo(target)) {
                    tmp.copyTo(target, overwrite = true)
                    tmp.delete()
                }
                target.setLastModified(apk.lastModified())
                target
            } catch (t: Throwable) {
                tmp.delete()
                throw t
            }
        }.onFailure {
            Log.w(TAG, "stageForExternalInstaller failed, using original apk path", it)
        }.getOrDefault(apk)
    }

    private fun fileProviderUri(context: Context, apk: File): Uri {
        val authority = "${context.packageName}.update"
        val staged = stageForExternalInstaller(context, apk)
        if (staged != apk) {
            runCatching { FileProvider.getUriForFile(context, authority, staged) }
                .onSuccess { return it }
                .onFailure { Log.w(TAG, "FileProvider rejected staged external apk, falling back to cacheDir", it) }
        }
        return FileProvider.getUriForFile(context, authority, apk)
    }

    private fun grantReadPermissionToInstallers(context: Context, intent: Intent, uri: Uri) {
        resolveInstallerPackages(context, intent).forEach { pkg ->
            runCatching {
                context.grantUriPermission(pkg, uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }.onFailure {
                Log.w(TAG, "grantUriPermission($pkg) failed", it)
            }
        }
    }

    private fun launchErrorMessage(t: Throwable): String = when (t) {
        is ActivityNotFoundException -> "这台设备没有系统安装器，打不开安装包"
        is SecurityException -> "系统拒绝打开安装包"
        else -> withDetail("无法打开系统安装器", t.message)
    }

    internal fun buildActionViewIntent(
        context: Context,
        apk: File,
        sdkInt: Int = Build.VERSION.SDK_INT,
    ): Intent {
        val useContentUri = sdkInt >= Build.VERSION_CODES.N
        val uri = if (useContentUri) {
            fileProviderUri(context, apk)
        } else {
            // Before Android 7 the installer reads file:// URIs directly as another UID.
            readableByOthers(context.cacheDir, apk)
            Uri.fromFile(apk)
        }
        val intent = Intent(Intent.ACTION_VIEW)
            .setDataAndType(uri, APK_MIME_TYPE)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_GRANT_READ_URI_PERMISSION)
        if (useContentUri) {
            // Attach ClipData and explicit package grants so HyperOS / MIUI installer
            // trampolines preserve read access across forwarded internal activities (#1260, #1320).
            intent.clipData = ClipData(
                ClipDescription("update.apk", arrayOf(APK_MIME_TYPE)),
                ClipData.Item(uri),
            )
            grantReadPermissionToInstallers(context, intent, uri)
        }
        return intent
    }

    internal fun startViaActionView(context: Context, apk: File): ApkInstallResult {
        if (!apk.isFile || apk.length() <= 0L) {
            return ApkInstallResult.Failed("安装包文件不存在或为空，请重新下载")
        }
        return try {
            val intent = buildActionViewIntent(context, apk)
            launch(context, intent)
            ApkInstallResult.StartedFallback
        } catch (t: Throwable) {
            ApkInstallResult.Failed(launchErrorMessage(t))
        }
    }

    internal fun permissionSettingsIntents(packageName: String, sdkInt: Int = Build.VERSION.SDK_INT): List<Intent> {
        val pkgUri = Uri.parse("package:$packageName")
        // Before Android 8 the 未知来源 switch is in 安全, and app details has none.
        if (sdkInt < Build.VERSION_CODES.O) return listOf(Intent(Settings.ACTION_SECURITY_SETTINGS), Intent(Settings.ACTION_SETTINGS))
        return listOf(
            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, pkgUri),
            // Android 8 Leanback TvSettings often omits <data android:scheme="package"/> on its filter.
            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES),
            // Xiaomi MIUI TV and domestic TV ROMs often omit MANAGE_UNKNOWN_APP_SOURCES and place the
            // install toggle under app details, global security settings, app list, or root settings.
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkgUri),
            Intent(Settings.ACTION_SECURITY_SETTINGS),
            Intent(Settings.ACTION_MANAGE_APPLICATIONS_SETTINGS),
            Intent(Settings.ACTION_SETTINGS),
        )
    }

    /** The system page that lets this app install packages; false when the box has none. */
    fun openPermissionSettings(context: Context): Boolean {
        val host = launchContext(context)
        return permissionSettingsIntents(context.packageName).any { intent ->
            runCatching { host.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess
        }
    }
}

/** Receives [PackageInstaller.Session.commit] results and opens the system confirmation UI. */
class ApkInstallReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        val sessionId = intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)
        val message = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
        val apk = intent.getStringExtra(ApkInstall.EXTRA_APK_PATH)?.let(::File)?.takeIf { it.isFile }
        if (!ApkInstall.answered(sessionId)) return
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            val confirm: Intent? = runCatching {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                } else {
                    @Suppress("DEPRECATION")
                    intent.getParcelableExtra(Intent.EXTRA_INTENT)
                }
            }.getOrNull()
            if (confirm != null) {
                val launched = runCatching { ApkInstall.launch(context, confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isSuccess
                if (launched) {
                    ApkInstall.markSessionConfirmed(sessionId)
                    ApkInstall.emitEvent(ApkInstallEvent.PendingUserAction)
                    return
                }
            }
            if (apk != null && fallbackToActionView(context, apk)) return
            val err = if (confirm == null) "系统未返回安装确认页面" else "无法打开系统安装确认页面"
            ApkInstall.emitEvent(ApkInstallEvent.Failed(err))
            return
        }
        if (isUnpromptedSessionRejection(status, ApkInstall.wasSessionConfirmed(sessionId)) &&
            apk != null &&
            fallbackToActionView(context, apk)
        ) {
            return
        }
        ApkInstall.emitEvent(installEventFromStatus(status, message))
    }

    private fun fallbackToActionView(context: Context, apk: File): Boolean =
        when (val fb = ApkInstall.startViaActionView(context, apk)) {
            ApkInstallResult.StartedFallback -> {
                ApkInstall.emitEvent(ApkInstallEvent.PendingUserAction)
                true
            }
            is ApkInstallResult.Failed -> {
                ApkInstall.emitEvent(ApkInstallEvent.Failed(fb.message))
                true
            }
            ApkInstallResult.SessionCommitted -> false
        }
}
