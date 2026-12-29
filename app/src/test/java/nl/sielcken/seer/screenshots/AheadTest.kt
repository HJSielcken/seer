package nl.sielcken.seer.screenshots

import android.app.Application
import android.os.Looper
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performSemanticsAction
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** A title opens in the view it stays in, and complete when it was in view. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h914dp-xhdpi", application = Application::class)
class AheadTest {
    @get:Rule
    val compose = createComposeRule()

    private val asked = mutableListOf<String>()
    private val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())

    /** Answers after [wait] ms, what can be played after [play]. */
    private fun start(wait: Long, play: Long): Pair<App, FakePlatform> {
        val fake = FakeServer(true, false)
        val server = object : HttpTransport by fake {
            override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
                asked += url.substringAfter("/api")
                delay(if ("/play/info/" in url) play else wait)
                return fake.send(method, url, body)
            }
        }
        val platform = FakePlatform(server, mutableMapOf("server" to "https://seer.example.com"))
        val app = App(platform, scope, Format())
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        pass(3000)
        return app to platform
    }

    private fun pass(ms: Long) { shadowOf(Looper.getMainLooper()).idleFor(ms, TimeUnit.MILLISECONDS); compose.mainClock.advanceTimeBy(ms); compose.waitForIdle() }
    private fun shows(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty()

    /** Every view the page of [route] was in, looking every 50 ms. */
    private fun views(app: App, route: String): List<String> {
        compose.runOnUiThread { app.go(route) }
        val seen = mutableListOf<String>()
        repeat(120) {
            pass(50)
            val now = if (shows(Strings.Title.autoDownload)) "manage" else if (shows(Strings.Title.trailer)) "watch" else "waiting"
            if (now != seen.lastOrNull()) seen += now
        }
        return seen.filter { it != "waiting" }
    }

    @Test fun `what can be played opens to watch`() {
        assertEquals(listOf("watch"), views(start(100, 900).first, "/media/1"))
        scope.cancel()
    }

    @Test fun `without a file it opens to manage`() {
        assertEquals(listOf("manage"), views(start(100, 900).first, "/media/4"))
        scope.cancel()
    }

    @Test fun `it stays in the view it opened in when Jellyfin is slow`() {
        assertEquals(listOf("manage"), views(start(100, 5000).first, "/media/1"))
        scope.cancel()
    }

    @Test fun `a title in view opens at once`() {
        val (app, platform) = start(100, 100)
        compose.runOnUiThread { app.go("/library") }
        repeat(20) { pass(200) }
        assertTrue("$asked", asked.containsAll(listOf("/media/1", "/play/info/1", "/tmdb/movie/101")))
        assertTrue("${platform.preloaded}", platform.preloaded.any { it.endsWith("/w780/b101.jpg") })
        compose.onAllNodes(hasText("The Salt Lantern") and hasClickAction()).onFirst().performSemanticsAction(SemanticsActions.OnClick)
        pass(17)
        assertTrue("not there at once", shows(Strings.Title.trailer) && !shows(Strings.Title.autoDownload))
        scope.cancel()
    }
}
