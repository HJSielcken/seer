package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.ui.test.junit4.v2.createComposeRule
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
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

/** The player, when a video comes from another device and goes on to the next. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class MovedTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun saysThatItPlaysAndLeavesOnceItIsElsewhere() {
        val asked = mutableListOf<String>()
        var elsewhere = false
        val fake = FakeServer(signedIn = true, casting = false)
        val server = object : HttpTransport by fake {
            override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
                val path = url.substringAfter("/api")
                if (path.startsWith("/play") && method == "POST") asked += "$path ${body.orEmpty()}"
                if (elsewhere && path.endsWith("/progress")) return HttpAnswer(409, """{"error":"This goes on on another device."}""")
                return fake.send(method, url, body)
            }
        }
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val app = App(FakePlatform(server, mutableMapOf("server" to "https://seer.example.com", "player" to """{"id":"tv1","name":"Living room","at":${System.currentTimeMillis()}}""")), scope)
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        fun settle(ms: Long = 1200) { compose.mainClock.advanceTimeBy(ms); compose.waitForIdle() }
        settle()
        compose.runOnUiThread { app.go("/watch/1/0/0?move=m1") }
        settle()
        assertTrue("it says what brought it: $asked", asked.first { it.startsWith("/play ") }.contains(""""move":"m1""""))
        assertEquals("it says once that it plays", 1, asked.count { "\"plays\":true" in it })
        assertEquals("Play goes to this phone again", null, app.player.tv)
        assertEquals(2, app.pages.size)

        elsewhere = true
        settle(11_000)
        assertEquals("the player closes, and only the player", 1, app.pages.size)
        scope.cancel()
    }
}
