package nl.sielcken.seer.screenshots

import android.app.Application
import android.os.Looper
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.swipe
import java.util.concurrent.TimeUnit
import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.datetime.TimeZone
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** Answers after a moment, as a real server. Once [busy], the first title has a download, which is a part more on its page. */
private class Slow(private val server: HttpTransport) : HttpTransport by server {
    var busy = false

    override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
        delay(300)
        val answer = server.send(method, url, body)
        if (!busy || !url.endsWith("/api/media/1")) return answer
        val running = Json.parseToJsonElement(server.send("GET", url.replace("/media/1", "/downloads"), null).body).jsonArray.first()
        return HttpAnswer(200, JsonObject(Json.parseToJsonElement(answer.body).jsonObject + ("downloads" to JsonArray(listOf(running)))).toString())
    }
}

/** Going back returns to where a row of cards was, not to its start. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h914dp-xhdpi", application = Application::class)
class BackTest {
    @get:Rule
    val compose = createComposeRule()

    private val sideways = SemanticsMatcher.keyIsDefined(SemanticsProperties.HorizontalScrollAxisRange)
    private val page = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange) and hasScrollToIndexAction()

    private fun settle() = repeat(6) { shadowOf(Looper.getMainLooper()).idleFor(400, TimeUnit.MILLISECONDS); compose.mainClock.advanceTimeBy(400); compose.waitForIdle() }

    /** How far each row on the screen is scrolled sideways. */
    private fun places() = compose.onAllNodes(sideways).fetchSemanticsNodes().map { it.config[SemanticsProperties.HorizontalScrollAxisRange].value() }

    /** Swipes the rows on the screen with the page at the heading [at], opens [card] and comes back. With [away] the rows are off the screen by then. */
    private fun returns(route: String, at: String, card: String, away: Boolean = false, then: Slow.() -> Unit = {}) {
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val clock = object : Clock { override fun now() = Instant.parse("2026-12-24T09:12:00Z") }
        val server = Slow(FakeServer(true, false))
        val app = App(FakePlatform(server, mutableMapOf("server" to "https://seer.example.com")), scope, Format(TimeZone.of("Europe/Amsterdam"), clock))
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        settle()
        if (route != "/") { compose.runOnUiThread { app.go(route) }; settle() }
        compose.onAllNodes(page).onFirst().performScrollToNode(hasText(at) and isHeading())
        settle()
        val rows = compose.onAllNodes(sideways).fetchSemanticsNodes().size
        for (i in 0 until rows) repeat(2) { compose.onAllNodes(sideways)[i].performTouchInput { swipe(center, center - Offset(centerX - 40f * i, 0f), 600) }; settle() }
        val before = places()
        assertTrue("the rows did not scroll", before.any { it > 0 })
        if (away) { compose.onAllNodes(page).onFirst().performScrollToIndex(0); settle(); compose.runOnUiThread { app.go("/tmdb/movie/107") } }
        else compose.onAllNodes(hasText(card) and hasClickAction()).onLast().performSemanticsAction(SemanticsActions.OnClick)
        settle()
        assertEquals("/tmdb/movie/", app.page.route.dropLast(3))
        assertNotEquals(route, app.page.route)
        server.then()
        compose.runOnUiThread { app.back() }
        settle()
        if (away || server.busy) { compose.onAllNodes(page).onFirst().performScrollToNode(hasText(at) and isHeading()); settle() }
        assertEquals(before, places())
        scope.cancel()
    }

    @Test fun `home keeps its rows`() = returns("/", "In cinemas", "Glass Harbour")
    @Test fun `home keeps a row that is off the screen`() = returns("/", "In cinemas", "", away = true)
    @Test fun `a title in the library keeps its rows`() = returns("/tmdb/movie/101", "Similar", "Seven Umbrellas")
    @Test fun `a title not in the library keeps its rows`() = returns("/tmdb/movie/105", "Similar", "Seven Umbrellas")
    @Test fun `a title that changed meanwhile keeps its rows`() = returns("/media/1", "Similar", "Seven Umbrellas") { busy = true }

    /** How far down the page is, once it is scrolled by a swipe or by itself. */
    private fun depth() = compose.onAllNodes(page).onFirst().fetchSemanticsNode().config[SemanticsProperties.VerticalScrollAxisRange].value()

    @Test fun `the overview of Settings keeps its place`() {
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val platform = FakePlatform(Slow(FakeServer(true, false)), mutableMapOf("server" to "https://seer.example.com"))
        val app = App(platform, scope, Format(TimeZone.of("Europe/Amsterdam")))
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        settle()
        compose.runOnUiThread { app.go("/settings") }
        settle()
        compose.onAllNodes(page).onFirst().performTouchInput { swipe(center, center - Offset(0f, 700f), 600) }
        settle()
        val before = depth()
        assertTrue("the page did not scroll", before > 0)

        // A section starts at its top, and Back returns to the same place, twice.
        repeat(2) {
            compose.onAllNodes(hasText("Email") and hasClickAction()).onLast().performSemanticsAction(SemanticsActions.OnClick)
            settle()
            assertEquals(0f, depth())
            compose.runOnUiThread { platform.backs.last()() }
            settle()
            assertEquals(before, depth())
        }

        // Another page over it, after which the settings load anew.
        compose.runOnUiThread { app.go("/media/1") }
        settle()
        compose.runOnUiThread { platform.backs.last()() }
        settle()
        assertEquals(before, depth())
        scope.cancel()
    }
}
