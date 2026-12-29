package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.ui.test.junit4.v2.createComposeRule
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Discover has the type you don't look at ready. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class PreloadTest {
    @get:Rule
    val compose = createComposeRule()

    @Test fun `home asks for the series after the movies, with their posters`() {
        val asked = mutableListOf<String>()
        val fake = FakeServer(true, false)
        val server = object : HttpTransport by fake {
            override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
                if ("/discover/home" in url) asked += url.substringAfter("type=")
                return fake.send(method, url, body)
            }
        }
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val platform = FakePlatform(server, mutableMapOf("server" to "https://seer.example.com"))
        val app = App(platform, scope, Format())
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        compose.waitUntil(5000) { platform.preloaded.any { "/w92/" in it } }
        assertEquals(listOf("movie", "tv"), asked)
        assertEquals(10, platform.preloaded.count { "/w92/" in it })
        scope.cancel()
    }
}
