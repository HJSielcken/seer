package nl.sielcken.seer

import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.CoroutineExceptionHandler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.screenshots.FakePlatform
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.NearbyTV
import nl.sielcken.seer.ui.TVLink
import nl.sielcken.seer.ui.TVStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

class CastingTest {
    private val told = CopyOnWriteArrayList<String>()

    private val server = object : HttpTransport {
        override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
            if ("/cast/links/" !in url) return HttpAnswer(200, """{"user":null,"loginRequired":true}""")
            if (method == "GET") awaitCancellation()
            told += body.orEmpty()
            return HttpAnswer(200, "")
        }

        override suspend fun stream(url: String, onLine: suspend (String) -> Unit) = HttpAnswer(200, "")
    }

    private val tv = object : TVLink {
        override val tv = NearbyTV("tv", "TV", "")
        override val host = ""
        override val status = MutableStateFlow(TVStatus())
        override val over = MutableStateFlow(false)
        override suspend fun send(message: JsonObject) = ""
    }

    /** Numbers that JSON doesn't have can't be sent. That must not end the app, nor what it tells after. */
    @Test
    fun goesOnAfterAStrangeStatus() = runBlocking {
        val crashes = CopyOnWriteArrayList<Throwable>()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default + CoroutineExceptionHandler { _, e -> crashes += e })
        try {
            val app = App(FakePlatform(server, mutableMapOf("server" to "http://seer", "castKey" to "k")), scope)
            app.start()
            app.casting.resume(tv)
            delay(300)
            tv.status.value = TVStatus(volume = Double.NaN)
            delay(300)
            tv.status.value = TVStatus(player = "PLAYING")
            val heard = withTimeoutOrNull(3_000) { while (told.none { "PLAYING" in it }) delay(20); true }
            assertEquals(emptyList<Throwable>(), crashes.toList())
            assertNotNull("seer hears how the TV is doing", heard)
        } finally { scope.cancel() }
    }
}
