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
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.TV
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.NearbyTV
import nl.sielcken.seer.ui.TVLink
import nl.sielcken.seer.ui.TVStatus
import nl.sielcken.seer.ui.with
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CastingTest {
    private val told = CopyOnWriteArrayList<String>()
    private val sent = CopyOnWriteArrayList<String>()

    private val server = object : HttpTransport {
        override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
            if ("/cast/links/" !in url) return HttpAnswer(200, """{"user":null,"loginRequired":true}""")
            if (method == "GET") {
                if ("after=0" in url) return HttpAnswer(200, """{"orders":[{"id":7,"message":{"type":"PAUSE"}}]}""")
                awaitCancellation()
            }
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
        override suspend fun send(message: JsonObject) = "".also { sent += message.toString() }
    }

    /**
     * seer's orders get to the TV and seer hears how it is doing. A number that JSON doesn't have can't be sent: that
     * must not end the app, nor what it tells after.
     */
    @Test
    fun passesOrdersAndStatusOn() = runBlocking {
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
            assertEquals(listOf("""{"type":"PAUSE"}"""), sent.toList())
            assertTrue("seer hears that the order is done", told.any { "\"done\":7" in it })
        } finally { scope.cancel() }
    }

    /** seer and the phone both find a TV: it is in the list once, whatever each of them calls it. */
    @Test
    fun listsATVOnce() {
        fun names(devices: List<TV>, vararg nearby: NearbyTV) = CastState(devices).with(nearby.toList()).map { it.id to it.name }
        val near = NearbyTV("aa-bb", "Living room", "", "192.168.1.5")
        assertEquals(listOf("own:aa-bb" to "Living room"), names(emptyList(), near))
        assertEquals("the same ID", listOf("aabb" to "Room"), names(listOf(TV("aabb", "Room")), near))
        assertEquals("the same address", listOf("cc" to "Room"), names(listOf(TV("cc", "Room", host = "192.168.1.5")), near))
        assertEquals("seer's app on an LG TV, of which only the phone knows the name", listOf("lg-1" to "Living room"), names(listOf(TV("lg-1", "LG TV", host = "192.168.1.5")), near))
        assertEquals("another TV", 2, names(listOf(TV("lg-1", "LG TV", host = "192.168.1.6")), near).size)
        assertEquals("addresses nobody knows aren't the same", 2, names(listOf(TV("cc", "Bedroom")), near.copy(host = "")).size)
    }
}
