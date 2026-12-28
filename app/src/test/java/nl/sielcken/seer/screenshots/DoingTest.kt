package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import com.github.takahirom.roborazzi.ExperimentalRoborazziApi
import com.github.takahirom.roborazzi.RobolectricDeviceQualifiers
import com.github.takahirom.roborazzi.captureScreenRoboImage
import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.datetime.TimeZone
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** Pauses what it is asked to, but only answers once [done]. */
private class Pausing(private val server: HttpTransport) : HttpTransport by server {
    val done = CompletableDeferred<Unit>()
    val asked = mutableListOf<String>()

    override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
        val pause = method == "POST" && url.endsWith("/pause")
        if (pause) { asked += url.substringAfter("/api"); done.await() }
        val answer = server.send(method, url, body)
        return if (pause) HttpAnswer(200, """{"changed":2}""") else if ("/downloads?" !in url || !done.isCompleted) answer
            else HttpAnswer(200, answer.body.replace("\"state\":\"downloading\"", "\"state\":\"stoppedDL\""))
    }
}

/** A download says what is being done to it from the tap until the page shows what came of it. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = RobolectricDeviceQualifiers.Pixel7, application = Application::class)
@OptIn(ExperimentalRoborazziApi::class)
class DoingTest {
    @get:Rule
    val compose = createComposeRule()

    private val w = Strings.Downloads
    private fun settle() = repeat(3) { compose.mainClock.advanceTimeBy(400); compose.waitForIdle() }
    private fun count(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().size

    private fun taps(button: String, picture: String, path: String, doing: Int) {
        compose.mainClock.autoAdvance = false // a spinner never comes to rest
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val clock = object : Clock { override fun now() = Instant.parse("2026-12-24T09:12:00Z") }
        val server = Pausing(FakeServer(true, false))
        val app = App(FakePlatform(server, mutableMapOf("server" to "https://seer.example.com")), scope, Format(TimeZone.of("Europe/Amsterdam"), clock))
        app.start()
        app.go("/downloads")
        compose.setContent { Seer(app, seerFonts) }
        settle()
        compose.onAllNodes(hasText(button)).onFirst().performClick()
        settle()
        assertEquals(listOf(path), server.asked)
        assertEquals(doing, count(w.pausing))
        captureScreenRoboImage("build/outputs/roborazzi/$picture.png")
        server.done.complete(Unit)
        settle()
        assertEquals(0, count(w.pausing))
        assertEquals(2, count(w.resume))
        assertEquals(0, app.doing.size)
        scope.cancel()
    }

    @Test fun `one says that it is pausing`() = taps(w.pause, "07-downloads-pausing", "/downloads/1/pause", 1)

    @Test fun `with all of them each does, and the button`() = taps(w.pauseAll, "07-downloads-pausing-all", "/downloads/pause", 3)
}
