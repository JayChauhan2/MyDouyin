package dev.margbug.mydouyin.tv.ui

import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.ComposeTimeoutException
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.test.ext.junit.rules.ActivityScenarioRule
import org.robolectric.shadows.ShadowLooper

/** True once `compose.setContent` has attached a Compose root to the activity's content frame. */
internal fun <A : ComponentActivity> AndroidComposeTestRule<ActivityScenarioRule<A>, A>.hasContentRoot(): Boolean {
    val content = activity.findViewById<ViewGroup>(android.R.id.content)
    return content != null && content.childCount > 0
}

/**
 * Like [AndroidComposeTestRule.runOnIdle], but avoids Compose's 2-second empty-root
 * `CountDownLatch.await(2, SECONDS)` stall on Robolectric's main thread when no Compose root is
 * mounted yet (pre-`setContent` setup, ViewModel-only tests, or `@After` cleanup).
 */
internal fun <A : ComponentActivity, R> AndroidComposeTestRule<ActivityScenarioRule<A>, A>.runMain(block: () -> R): R {
    if (hasContentRoot()) return runOnIdle(block)
    val result = block()
    ShadowLooper.idleMainLooper()
    return result
}

/** Like [AndroidComposeTestRule.waitForIdle], avoiding the 2-second empty-root stall before `setContent`. */
internal fun <A : ComponentActivity> AndroidComposeTestRule<ActivityScenarioRule<A>, A>.idleMain() {
    if (hasContentRoot()) waitForIdle() else ShadowLooper.idleMainLooper()
}

/**
 * Polls [ready] on Robolectric's main looper, avoiding the 2-second empty-root stall before `setContent`.
 * [timeoutMs] is only when to give up: tests taking 4 s on a fast desktop took 40 on a busy one, as CI's are.
 */
internal fun <A : ComponentActivity> AndroidComposeTestRule<ActivityScenarioRule<A>, A>.awaitMain(
    timeoutMs: Long = 60_000L,
    ready: () -> Boolean,
) {
    if (hasContentRoot()) {
        try {
            waitUntil(timeoutMs) {
                ShadowLooper.idleMainLooper()
                ready()
            }
        } catch (e: ComposeTimeoutException) {
            val shown = onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsProperties.Text)).fetchSemanticsNodes()
                .flatMap { it.config[SemanticsProperties.Text] }.joinToString(" | ")
            throw AssertionError("${e.message}; on screen: $shown", e)
        }
        waitForIdle()
        return
    }
    val deadline = System.currentTimeMillis() + timeoutMs
    while (!ready()) {
        check(System.currentTimeMillis() < deadline) { "awaitMain timed out after ${timeoutMs}ms" }
        ShadowLooper.idleMainLooper()
        Thread.sleep(2)
    }
    ShadowLooper.idleMainLooper()
}
