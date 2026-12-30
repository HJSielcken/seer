package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.runtime.Composable
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.v2.createComposeRule
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Platform
import nl.sielcken.seer.ui.Seer
import nl.sielcken.seer.ui.Video
import nl.sielcken.seer.ui.VideoState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The player does what the remote on another device asks. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class SteeredTest {
    @get:Rule
    val compose = createComposeRule()

    private class Playing : Video {
        override val state = mutableStateOf(VideoState(playing = true, waiting = false, position = 100.0, width = 1920, height = 804))
        override val error = mutableStateOf<String?>(null)
        override fun load(url: String, type: String, position: Double) = Unit
        override fun play() { state.value = state.value.copy(playing = true) }
        override fun pause() { state.value = state.value.copy(playing = false) }
        override fun seek(position: Double) { state.value = state.value.copy(position = position) }
        override fun release() = Unit
        override suspend fun lines(): BooleanArray? = null
        @Composable override fun Picture(modifier: Modifier, fill: Boolean) = Unit
    }

    @Test
    fun doesWhatTheRemoteAsks() {
        val asked = mutableListOf<String>()
        val orders = ArrayDeque(listOf(
            """{"type":"PAUSE"}""", """{"type":"SEEK","currentTime":600}""", """{"type":"SET_VOLUME","volume":{"level":0.8}}""", """{"type":"SET_VOLUME","volume":{"muted":true}}""",
            """{"type":"SET_VOLUME","volume":{"muted":false}}""", """{"type":"DANCE"}""", """{"type":"PLAY"}""", """{"type":"STOP"}""",
        ))
        val fake = FakeServer(signedIn = true, casting = false)
        val server = object : HttpTransport by fake {
            override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
                val path = url.substringAfter("/api")
                if (method == "POST" && path.startsWith("/play")) asked += "$path ${body.orEmpty()}"
                if (path.startsWith("/play/orders/")) {
                    val after = path.substringAfter("after=").toInt()
                    return HttpAnswer(200, """{"orders":[{"id":${after + 1},"message":${orders.removeFirstOrNull() ?: awaitCancellation()}}]}""")
                }
                return fake.send(method, url, body)
            }
        }
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val video = Playing()
        val phone = FakePlatform(server, mutableMapOf("server" to "https://seer.example.com"))
        val app = App(object : Platform by phone { override fun video(server: String): Video = video }, scope)
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        fun settle() { compose.mainClock.advanceTimeBy(1200); compose.waitForIdle() }
        settle()
        compose.runOnUiThread { app.go("/watch/1/0/0") }
        settle()
        assertTrue("seer knows which phone plays: $asked", asked.first { it.startsWith("/play ") }.contains(""""here":"${app.mover.id}""""))
        fun answer(id: Int) = asked.single { "\"done\":$id," in it }
        assertTrue(answer(1), "\"player\":\"PAUSED\"" in answer(1) && "\"error\":\"\"" in answer(1))
        assertTrue(answer(2), "\"position\":600.0" in answer(2))
        assertTrue(answer(3), "\"volume\":0.8" in answer(3))
        assertTrue(answer(4), "\"muted\":true" in answer(4))
        assertTrue(answer(5), "\"volume\":0.8" in answer(5) && "\"muted\":false" in answer(5))
        assertTrue(answer(6), "DANCE" in answer(6))
        assertTrue(answer(7), "\"player\":\"PLAYING\"" in answer(7))
        assertTrue("it answers before it closes", asked.indexOf(answer(8)) < asked.indexOfFirst { "/stop " in it })
        assertEquals("the player closes", 1, app.pages.size)
        scope.cancel()
    }
}
