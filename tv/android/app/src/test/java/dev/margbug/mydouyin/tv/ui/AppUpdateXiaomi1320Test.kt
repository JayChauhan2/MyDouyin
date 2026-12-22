package dev.margbug.mydouyin.tv.ui

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.ContextWrapper
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageInfo
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.net.Uri
import androidx.core.content.FileProvider
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/**
 * Regression tests for #1320: Xiaomi 10 (MIUI / HyperOS) in-app APK update launch.
 */
@RunWith(RobolectricTestRunner::class)
class AppUpdateXiaomi1320Test {

    @Before
    fun resetState() {
        FileProvider::class.java.getDeclaredField("sCache").apply {
            isAccessible = true
            (get(null) as? MutableMap<*, *>)?.clear()
        }
        ApkInstall.onAppForeground(RuntimeEnvironment.getApplication())
    }

    @After
    fun cleanUp() {
        ApkInstall.onAppForeground(RuntimeEnvironment.getApplication())
    }

    private fun registerMiuiInstaller(pkg: String = "com.miui.packageinstaller") {
        val base = RuntimeEnvironment.getApplication()
        val shadowPm = Shadows.shadowOf(base.packageManager)
        val component = ComponentName(pkg, "$pkg.InstallStart")
        shadowPm.addActivityIfNotPresent(component)
        shadowPm.addIntentFilterForActivity(
            component,
            IntentFilter(Intent.ACTION_VIEW).apply {
                addCategory(Intent.CATEGORY_DEFAULT)
                addDataType(ApkInstall.APK_MIME_TYPE)
            },
        )
    }

    private fun createDummyApk(subDir: String = "core/update/1320", name: String = "mydouyin-tv-0.4.12-arm64-v8a.apk"): File {
        val base = RuntimeEnvironment.getApplication()
        return File(File(base.cacheDir, subDir).apply { mkdirs() }, name).apply {
            writeBytes(ByteArray(2048) { (it and 0xff).toByte() })
        }
    }

    private fun validArchivePm(basePm: PackageManager, pkg: String): PackageManager =
        object : MiuiTestPackageManagerWrapper(basePm) {
            override fun getPackageArchiveInfo(archiveFilePath: String, flags: PackageManager.PackageInfoFlags): PackageInfo =
                PackageInfo().apply { packageName = pkg }

            @Deprecated("Deprecated in Java")
            override fun getPackageArchiveInfo(archiveFilePath: String, flags: Int): PackageInfo =
                PackageInfo().apply { packageName = pkg }
        }

    @Test
    @Config(sdk = [33, 34])
    fun miuiDeviceStartsActionViewDirectlyWithoutCommittingPackageInstallerSession() {
        val base = RuntimeEnvironment.getApplication()
        registerMiuiInstaller()
        val apk = createDummyApk()

        val launched = mutableListOf<Intent>()
        val granted = mutableListOf<Triple<String, Uri, Int>>()
        val pm = validArchivePm(base.packageManager, base.packageName)
        val ctx = object : ContextWrapper(base) {
            override fun getPackageManager(): PackageManager = pm
            override fun startActivity(intent: Intent) {
                launched += intent
            }
            override fun grantUriPermission(toPackage: String?, uri: Uri?, modeFlags: Int) {
                if (toPackage != null && uri != null) {
                    granted += Triple(toPackage, uri, modeFlags)
                }
            }
        }

        val result = ApkInstall.start(ctx, apk)
        assertEquals(ApkInstallResult.StartedFallback, result)
        assertTrue(
            "MIUI must bypass PackageInstaller.Session so CONFIRM_INSTALL does not flash and exit",
            base.packageManager.packageInstaller.mySessions.isEmpty(),
        )

        val intent = launched.single()
        assertEquals(Intent.ACTION_VIEW, intent.action)
        assertEquals(ApkInstall.APK_MIME_TYPE, intent.type)
        val uri = checkNotNull(intent.data)
        assertEquals("content", uri.scheme)
        assertEquals("${base.packageName}.update", uri.authority)
        assertTrue("URI should map through FileProvider ext_update root, got $uri", uri.path?.startsWith("/ext_update/") == true)
        assertTrue(intent.flags and Intent.FLAG_GRANT_READ_URI_PERMISSION != 0)
        assertTrue(intent.flags and Intent.FLAG_ACTIVITY_NEW_TASK != 0)

        val clip = checkNotNull(intent.clipData)
        assertEquals(uri, clip.getItemAt(0).uri)
        assertTrue(
            "ClipData description should declare APK MIME type",
            clip.description.hasMimeType(ApkInstall.APK_MIME_TYPE),
        )
        assertTrue(
            "com.miui.packageinstaller must receive explicit read URI grant, got $granted",
            granted.any { (pkg, grantedUri, flags) ->
                pkg == "com.miui.packageinstaller" &&
                    grantedUri == uri &&
                    (flags and Intent.FLAG_GRANT_READ_URI_PERMISSION) != 0
            },
        )
    }

    @Test
    @Config(sdk = [33])
    fun miuiDeviceLaunchesActionViewViaForegroundActivityWhenAvailable() {
        val base = RuntimeEnvironment.getApplication()
        registerMiuiInstaller()
        val apk = createDummyApk(subDir = "core/update/1321")

        val controller = Robolectric.buildActivity(Activity::class.java).setup()
        val activity = controller.get()
        ApkInstall.onAppForeground(activity)

        val fallbackLaunched = mutableListOf<Intent>()
        val pm = validArchivePm(base.packageManager, base.packageName)
        val appCtx = object : ContextWrapper(base) {
            override fun getPackageManager(): PackageManager = pm
            override fun startActivity(intent: Intent) {
                fallbackLaunched += intent
            }
        }

        assertEquals(ApkInstallResult.StartedFallback, ApkInstall.start(appCtx, apk))
        assertTrue("live foreground Activity should host startActivity instead of Application context", fallbackLaunched.isEmpty())
        val started = Shadows.shadowOf(activity).nextStartedActivity
        assertNotNull(started)
        assertEquals(Intent.ACTION_VIEW, started.action)
        assertEquals(ApkInstall.APK_MIME_TYPE, started.type)
        assertTrue(started.flags and Intent.FLAG_GRANT_READ_URI_PERMISSION != 0)
    }

    @Test
    @Config(sdk = [33])
    fun miuiActionViewFailureFallsBackToSessionAndSurfacesErrorWhenBothFail() {
        val base = RuntimeEnvironment.getApplication()
        registerMiuiInstaller()
        val apk = createDummyApk(subDir = "core/update/1322")

        // When ACTION_VIEW throws ActivityNotFoundException, PackageInstaller.Session takes over.
        val pmWithSession = validArchivePm(base.packageManager, base.packageName)
        val ctxSessionFallback = object : ContextWrapper(base) {
            override fun getPackageManager(): PackageManager = pmWithSession
            override fun startActivity(intent: Intent) {
                throw ActivityNotFoundException("disabled miui installer")
            }
        }
        assertEquals(ApkInstallResult.SessionCommitted, ApkInstall.start(ctxSessionFallback, apk))

        // When both ACTION_VIEW and PackageInstaller.Session fail, a clear error is returned.
        val pmNoSession = object : MiuiTestPackageManagerWrapper(pmWithSession) {
            override fun getPackageInstaller(): PackageInstaller {
                throw IllegalStateException("session blocked")
            }
        }
        val ctxBothFail = object : ContextWrapper(base) {
            override fun getPackageManager(): PackageManager = pmNoSession
            override fun startActivity(intent: Intent) {
                throw ActivityNotFoundException("no installer")
            }
        }
        val failed = ApkInstall.start(ctxBothFail, apk)
        assertTrue("expected ApkInstallResult.Failed, got $failed", failed is ApkInstallResult.Failed)
        assertTrue((failed as ApkInstallResult.Failed).message.contains("没有系统安装器"))
    }

    @Test
    @Config(sdk = [34])
    fun startViaActionViewRejectsMissingAndEmptyApkWithoutLaunchingInstaller() {
        val base = RuntimeEnvironment.getApplication()
        val launched = mutableListOf<Intent>()
        val ctx = object : ContextWrapper(base) {
            override fun startActivity(intent: Intent) {
                launched += intent
            }
        }

        val missing = File(base.cacheDir, "core/update/missing/mydouyin-tv-0.4.12-arm64-v8a.apk")
        val missingRes = ApkInstall.startViaActionView(ctx, missing)
        assertTrue(missingRes is ApkInstallResult.Failed)
        assertTrue((missingRes as ApkInstallResult.Failed).message.contains("不存在或为空"))

        val empty = File(File(base.cacheDir, "core/update/empty").apply { mkdirs() }, "mydouyin-tv-0.4.12-arm64-v8a.apk")
            .apply { writeBytes(ByteArray(0)) }
        val emptyRes = ApkInstall.startViaActionView(ctx, empty)
        assertTrue(emptyRes is ApkInstallResult.Failed)
        assertTrue("no installer activity should launch for missing/empty APK", launched.isEmpty())
    }

    @Test
    @Config(sdk = [23, 33])
    fun prefersActionViewRespectsXiaomiFingerprintAndPreservesApi22LegacyCompatibility() {
        val base = RuntimeEnvironment.getApplication()
        assertFalse(
            "generic non-Xiaomi device keeps PackageInstaller.Session primary",
            ApkInstall.prefersActionViewInstall(base, sdkInt = 33, manufacturer = "Google", brand = "google"),
        )
        assertTrue(
            "Xiaomi phone on Android 10+ uses ACTION_VIEW first",
            ApkInstall.prefersActionViewInstall(base, sdkInt = 33, manufacturer = "Xiaomi", brand = "Xiaomi"),
        )
        assertTrue(
            "Redmi phone on Android 10+ uses ACTION_VIEW first",
            ApkInstall.prefersActionViewInstall(base, sdkInt = 29, manufacturer = "Xiaomi", brand = "Redmi"),
        )
        assertFalse(
            "API 22 legacy builds must never skip PackageInstaller.Session",
            ApkInstall.prefersActionViewInstall(base, sdkInt = 22, manufacturer = "Xiaomi", brand = "Xiaomi"),
        )

        val apk = createDummyApk(subDir = "core/update/legacy22")
        val legacyIntent = ApkInstall.buildActionViewIntent(base, apk, sdkInt = 22)
        assertEquals(Intent.ACTION_VIEW, legacyIntent.action)
        assertEquals(ApkInstall.APK_MIME_TYPE, legacyIntent.type)
        assertEquals("file", legacyIntent.data?.scheme)
        assertEquals(apk.absolutePath, legacyIntent.data?.path)
        assertTrue(legacyIntent.flags and Intent.FLAG_ACTIVITY_NEW_TASK != 0)
    }

    @Test
    @Config(sdk = [34])
    fun deferredForegroundLaunchFailureEmitsErrorEventInsteadOfSwallowing() {
        val base = RuntimeEnvironment.getApplication()
        val apk = createDummyApk(subDir = "core/update/deferred")
        val events = mutableListOf<ApkInstallEvent>()
        val job = CoroutineScope(Dispatchers.Unconfined).launch { ApkInstall.events.collect { events += it } }
        try {
            ApkInstall.onAppBackground()
            assertEquals(ApkInstallResult.StartedFallback, ApkInstall.startViaActionView(base, apk))

            val failingForeground = object : ContextWrapper(base) {
                override fun startActivity(intent: Intent) {
                    throw SecurityException("blocked by MIUI")
                }
            }
            ApkInstall.onAppForeground(failingForeground)
            val failed = events.singleOrNull() as? ApkInstallEvent.Failed
            assertNotNull("expected ApkInstallEvent.Failed on deferred launch failure, got $events", failed)
            assertTrue(failed!!.message.contains("拒绝"))
        } finally {
            ApkInstall.onAppForeground(base)
            job.cancel()
        }
    }
}

@Suppress("DEPRECATION", "OVERRIDE_DEPRECATION")
private open class MiuiTestPackageManagerWrapper(private val delegate: PackageManager) : PackageManager() {
    override fun getPackageInfo(packageName: String, flags: Int) = delegate.getPackageInfo(packageName, flags)
    override fun getPackageInfo(packageName: String, flags: PackageInfoFlags) = delegate.getPackageInfo(packageName, flags)
    override fun getPackageInfo(versionedPackage: android.content.pm.VersionedPackage, flags: Int) = delegate.getPackageInfo(versionedPackage, flags)
    override fun currentToCanonicalPackageNames(names: Array<out String>): Array<String> = delegate.currentToCanonicalPackageNames(names)
    override fun canonicalToCurrentPackageNames(names: Array<out String>): Array<String> = delegate.canonicalToCurrentPackageNames(names)
    override fun getLaunchIntentForPackage(packageName: String) = delegate.getLaunchIntentForPackage(packageName)
    override fun getLeanbackLaunchIntentForPackage(packageName: String) = delegate.getLeanbackLaunchIntentForPackage(packageName)
    override fun getPackageGids(packageName: String): IntArray = delegate.getPackageGids(packageName)
    override fun getPackageGids(packageName: String, flags: Int): IntArray = delegate.getPackageGids(packageName, flags)
    override fun getPackageUid(packageName: String, flags: Int) = delegate.getPackageUid(packageName, flags)
    override fun getPermissionInfo(name: String, flags: Int) = delegate.getPermissionInfo(name, flags)
    override fun queryPermissionsByGroup(permissionGroup: String?, flags: Int) = delegate.queryPermissionsByGroup(permissionGroup, flags)
    override fun getPermissionGroupInfo(name: String, flags: Int) = delegate.getPermissionGroupInfo(name, flags)
    override fun getAllPermissionGroups(flags: Int) = delegate.getAllPermissionGroups(flags)
    override fun getApplicationInfo(packageName: String, flags: Int) = delegate.getApplicationInfo(packageName, flags)
    override fun getActivityInfo(component: ComponentName, flags: Int) = delegate.getActivityInfo(component, flags)
    override fun getReceiverInfo(component: ComponentName, flags: Int) = delegate.getReceiverInfo(component, flags)
    override fun getServiceInfo(component: ComponentName, flags: Int) = delegate.getServiceInfo(component, flags)
    override fun getProviderInfo(component: ComponentName, flags: Int) = delegate.getProviderInfo(component, flags)
    override fun checkSignatures(pkg1: String, pkg2: String) = delegate.checkSignatures(pkg1, pkg2)
    override fun checkSignatures(uid1: Int, uid2: Int) = delegate.checkSignatures(uid1, uid2)
    override fun getPackagesForUid(uid: Int): Array<String>? = delegate.getPackagesForUid(uid)
    override fun getNameForUid(uid: Int) = delegate.getNameForUid(uid)
    override fun getInstalledPackages(flags: Int) = delegate.getInstalledPackages(flags)
    override fun getPackagesHoldingPermissions(permissions: Array<out String>, flags: Int) = delegate.getPackagesHoldingPermissions(permissions, flags)
    override fun checkPermission(permName: String, pkgName: String) = delegate.checkPermission(permName, pkgName)
    override fun isPermissionRevokedByPolicy(permName: String, pkgName: String) = delegate.isPermissionRevokedByPolicy(permName, pkgName)
    override fun addPermission(info: android.content.pm.PermissionInfo) = delegate.addPermission(info)
    override fun addPermissionAsync(info: android.content.pm.PermissionInfo) = delegate.addPermissionAsync(info)
    override fun removePermission(name: String) = delegate.removePermission(name)
    override fun getInstalledApplications(flags: Int) = delegate.getInstalledApplications(flags)
    override fun isInstantApp() = delegate.isInstantApp
    override fun isInstantApp(packageName: String) = delegate.isInstantApp(packageName)
    override fun getInstantAppCookieMaxBytes() = delegate.instantAppCookieMaxBytes
    override fun getInstantAppCookie(): ByteArray = delegate.instantAppCookie
    override fun clearInstantAppCookie() = delegate.clearInstantAppCookie()
    override fun updateInstantAppCookie(cookie: ByteArray?) = delegate.updateInstantAppCookie(cookie)
    override fun getSystemSharedLibraryNames(): Array<String>? = delegate.systemSharedLibraryNames
    override fun getSharedLibraries(flags: Int) = delegate.getSharedLibraries(flags)
    override fun getChangedPackages(sequenceNumber: Int) = delegate.getChangedPackages(sequenceNumber)
    override fun getSystemAvailableFeatures(): Array<android.content.pm.FeatureInfo> = delegate.systemAvailableFeatures
    override fun hasSystemFeature(name: String) = delegate.hasSystemFeature(name)
    override fun hasSystemFeature(name: String, version: Int) = delegate.hasSystemFeature(name, version)
    override fun resolveActivity(intent: Intent, flags: Int) = delegate.resolveActivity(intent, flags)
    override fun queryIntentActivities(intent: Intent, flags: Int) = delegate.queryIntentActivities(intent, flags)
    override fun queryIntentActivities(intent: Intent, flags: ResolveInfoFlags) = delegate.queryIntentActivities(intent, flags)
    override fun queryIntentActivityOptions(caller: ComponentName?, specifics: Array<out Intent>?, intent: Intent, flags: Int) =
        delegate.queryIntentActivityOptions(caller, specifics, intent, flags)
    override fun queryBroadcastReceivers(intent: Intent, flags: Int) = delegate.queryBroadcastReceivers(intent, flags)
    override fun resolveService(intent: Intent, flags: Int) = delegate.resolveService(intent, flags)
    override fun queryIntentServices(intent: Intent, flags: Int) = delegate.queryIntentServices(intent, flags)
    override fun queryIntentContentProviders(intent: Intent, flags: Int) = delegate.queryIntentContentProviders(intent, flags)
    override fun resolveContentProvider(name: String, flags: Int) = delegate.resolveContentProvider(name, flags)
    override fun queryContentProviders(processName: String?, uid: Int, flags: Int) = delegate.queryContentProviders(processName, uid, flags)
    override fun getInstrumentationInfo(className: ComponentName, flags: Int) = delegate.getInstrumentationInfo(className, flags)
    override fun queryInstrumentation(targetPackage: String, flags: Int) = delegate.queryInstrumentation(targetPackage, flags)
    override fun getDrawable(packageName: String, resid: Int, appInfo: android.content.pm.ApplicationInfo?) = delegate.getDrawable(packageName, resid, appInfo)
    override fun getActivityIcon(activityName: ComponentName) = delegate.getActivityIcon(activityName)
    override fun getActivityIcon(intent: Intent) = delegate.getActivityIcon(intent)
    override fun getActivityBanner(activityName: ComponentName) = delegate.getActivityBanner(activityName)
    override fun getActivityBanner(intent: Intent) = delegate.getActivityBanner(intent)
    override fun getDefaultActivityIcon() = delegate.defaultActivityIcon
    override fun getApplicationIcon(info: android.content.pm.ApplicationInfo) = delegate.getApplicationIcon(info)
    override fun getApplicationIcon(packageName: String) = delegate.getApplicationIcon(packageName)
    override fun getApplicationBanner(info: android.content.pm.ApplicationInfo) = delegate.getApplicationBanner(info)
    override fun getApplicationBanner(packageName: String) = delegate.getApplicationBanner(packageName)
    override fun getActivityLogo(activityName: ComponentName) = delegate.getActivityLogo(activityName)
    override fun getActivityLogo(intent: Intent) = delegate.getActivityLogo(intent)
    override fun getApplicationLogo(info: android.content.pm.ApplicationInfo) = delegate.getApplicationLogo(info)
    override fun getApplicationLogo(packageName: String) = delegate.getApplicationLogo(packageName)
    override fun getUserBadgedIcon(icon: android.graphics.drawable.Drawable, user: android.os.UserHandle) = delegate.getUserBadgedIcon(icon, user)
    override fun getUserBadgedDrawableForDensity(drawable: android.graphics.drawable.Drawable, user: android.os.UserHandle, badgeLocation: android.graphics.Rect?, badgeDensity: Int) =
        delegate.getUserBadgedDrawableForDensity(drawable, user, badgeLocation, badgeDensity)
    override fun getUserBadgedLabel(label: CharSequence, user: android.os.UserHandle) = delegate.getUserBadgedLabel(label, user)
    override fun getText(packageName: String, resid: Int, appInfo: android.content.pm.ApplicationInfo?) = delegate.getText(packageName, resid, appInfo)
    override fun getXml(packageName: String, resid: Int, appInfo: android.content.pm.ApplicationInfo?) = delegate.getXml(packageName, resid, appInfo)
    override fun getApplicationLabel(info: android.content.pm.ApplicationInfo) = delegate.getApplicationLabel(info)
    override fun getResourcesForActivity(activityName: ComponentName) = delegate.getResourcesForActivity(activityName)
    override fun getResourcesForApplication(app: android.content.pm.ApplicationInfo) = delegate.getResourcesForApplication(app)
    override fun getResourcesForApplication(packageName: String) = delegate.getResourcesForApplication(packageName)
    override fun verifyPendingInstall(id: Int, verificationCode: Int) = delegate.verifyPendingInstall(id, verificationCode)
    override fun extendVerificationTimeout(id: Int, verificationCodeAtTimeout: Int, millisecondsToDelay: Long) =
        delegate.extendVerificationTimeout(id, verificationCodeAtTimeout, millisecondsToDelay)
    override fun setInstallerPackageName(targetPackage: String, installerPackageName: String?) =
        delegate.setInstallerPackageName(targetPackage, installerPackageName)
    override fun getInstallerPackageName(packageName: String) = delegate.getInstallerPackageName(packageName)
    override fun addPackageToPreferred(packageName: String) = delegate.addPackageToPreferred(packageName)
    override fun removePackageFromPreferred(packageName: String) = delegate.removePackageFromPreferred(packageName)
    override fun getPreferredPackages(flags: Int) = delegate.getPreferredPackages(flags)
    override fun addPreferredActivity(filter: IntentFilter, match: Int, set: Array<out ComponentName>?, activity: ComponentName) =
        delegate.addPreferredActivity(filter, match, set, activity)
    override fun clearPackagePreferredActivities(packageName: String) = delegate.clearPackagePreferredActivities(packageName)
    override fun getPreferredActivities(outFilters: MutableList<IntentFilter>, outActivities: MutableList<ComponentName>, packageName: String?) =
        delegate.getPreferredActivities(outFilters, outActivities, packageName)
    override fun setComponentEnabledSetting(componentName: ComponentName, newState: Int, flags: Int) =
        delegate.setComponentEnabledSetting(componentName, newState, flags)
    override fun getComponentEnabledSetting(componentName: ComponentName) = delegate.getComponentEnabledSetting(componentName)
    override fun setApplicationEnabledSetting(packageName: String, newState: Int, flags: Int) =
        delegate.setApplicationEnabledSetting(packageName, newState, flags)
    override fun getApplicationEnabledSetting(packageName: String) = delegate.getApplicationEnabledSetting(packageName)
    override fun isSafeMode() = delegate.isSafeMode
    override fun setApplicationCategoryHint(packageName: String, categoryHint: Int) = delegate.setApplicationCategoryHint(packageName, categoryHint)
    override fun getPackageInstaller(): PackageInstaller = delegate.packageInstaller
    override fun canRequestPackageInstalls(): Boolean = delegate.canRequestPackageInstalls()
    override fun getPackageArchiveInfo(archiveFilePath: String, flags: Int): PackageInfo? = delegate.getPackageArchiveInfo(archiveFilePath, flags)
    override fun getPackageArchiveInfo(archiveFilePath: String, flags: PackageInfoFlags): PackageInfo? = delegate.getPackageArchiveInfo(archiveFilePath, flags)
}
