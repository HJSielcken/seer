package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.datetime.TimeZone
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Going back returns to where a row of cards was, not to its start. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = "w411dp-h914dp-xhdpi", application = Application::class)
class BackTest {
    @get:Rule
    val compose = createComposeRule()

    private val sideways = SemanticsMatcher.keyIsDefined(SemanticsProperties.HorizontalScrollAxisRange)
    private val page = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange) and hasScrollToIndexAction()

    private fun settle() = repeat(3) { compose.mainClock.advanceTimeBy(400); compose.waitForIdle() }

    /** How far the last row on the screen is scrolled sideways. */
    private fun place() = compose.onAllNodes(sideways).onLast().fetchSemanticsNode().config[SemanticsProperties.HorizontalScrollAxisRange].value()

    /** Scrolls the row under the heading [last], opens a title and comes back. */
    private fun returns(route: String, last: String) {
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val clock = object : Clock { override fun now() = Instant.parse("2026-12-24T09:12:00Z") }
        val app = App(FakePlatform(FakeServer(true, false), mutableMapOf("server" to "https://seer.example.com")), scope, Format(TimeZone.of("Europe/Amsterdam"), clock))
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        settle()
        if (route != "/") { compose.runOnUiThread { app.go(route) }; settle() }
        compose.onAllNodes(page).onFirst().performScrollToNode(hasText(last) and isHeading())
        settle()
        compose.onAllNodes(sideways).onLast().performScrollToIndex(3)
        settle()
        val before = place()
        assertTrue("the row did not scroll", before > 0)
        compose.runOnUiThread { app.go("/media/2") }
        settle()
        compose.runOnUiThread { app.back() }
        settle()
        assertEquals(before, place())
        scope.cancel()
    }

    @Test fun `home keeps its rows`() = returns("/", "In cinemas")
    @Test fun `a title keeps its rows`() = returns("/tmdb/movie/101", "Similar")
}
