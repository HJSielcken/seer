package nl.sielcken.seer

import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.screenshots.FakePlatform
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.PlaysAt
import nl.sielcken.seer.ui.Target
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

private const val MOVE = """{"id":"m1","state":"waiting","mediaId":7,"season":1,"episode":2,"position":60.5}"""

class DevicesTest {
    private val asked = CopyOnWriteArrayList<String>()

    /** A server that answers with [answer], or never when that gives nothing. */
    private fun app(answer: (String, String) -> String?): Pair<App, CoroutineScope> {
        val server = object : HttpTransport {
            override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
                val path = url.substringAfter("/api")
                if (path == "/auth/me") return HttpAnswer(200, """{"user":{"id":"u1","name":"sam","permissions":["watch","cast"]},"loginRequired":true}""")
                asked += "$path ${body.orEmpty()}"
                return HttpAnswer(200, answer(path, body.orEmpty()) ?: awaitCancellation())
            }

            override suspend fun stream(url: String, onLine: suspend (String) -> Unit) = HttpAnswer(200, "")
        }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        return App(FakePlatform(server, mutableMapOf("server" to "http://seer")), scope).also { it.start() } to scope
    }

    private suspend fun until(what: String, ok: () -> Boolean) = assertTrue(what, withTimeoutOrNull(5_000) { while (!ok()) delay(20); true } == true)

    /** What another device sends opens the player here, once, and seer hears that it came. */
    @Test
    fun playsWhatAnotherDeviceSends() = runBlocking {
        val (app, scope) = app { _, body -> if ("\"got\":\"\"" in body) """{"move":$MOVE}""" else null }
        try {
            delay(200)
            scope.launch { app.mover.listen() }
            until("seer hears that it came") { asked.any { "\"got\":\"m1\"" in it } }
            assertEquals("/watch/7/1/2?move=m1", app.page.route)
            assertEquals(2, app.pages.size)
            assertTrue(app.mover.id.matches(Regex("[0-9a-f]{32}")))
        } finally { scope.cancel() }
    }

    /** The player here closes only once it plays there, also when the network goes away while it asks. */
    @Test
    fun closesOnceItPlaysThere() = runBlocking {
        var away = true
        val (app, scope) = app { path, _ ->
            when {
                path == "/move" -> MOVE
                away -> { away = false; throw Unreachable() }
                path.endsWith("was=waiting") -> MOVE.replace("waiting", "tap")
                path.endsWith("was=tap") -> MOVE.replace("waiting", "done")
                else -> null
            }
        }
        try {
            delay(200)
            var done = false
            app.mover.go(PlaysAt(play = "p1"), Target("Firefox", "", screen = "s1"), JsonObject(emptyMap())) { done = true }
            until("it says where it goes") { app.mover.goesTo(PlaysAt(play = "p1")) == "Firefox" }
            assertFalse(done)
            until("it plays there") { done }
            assertEquals("the remote is that of the device it went to", "screen:s1", app.player.tv?.id)
            assertEquals("""/move {"from":{"play":"p1"},"to":{"screen":"s1"}}""", asked.first { it.startsWith("/move ") })
            assertEquals(listOf(Strings.Play.pressPlay("Firefox"), Strings.Play.playingOn("Firefox")), app.toasts.map { it.text })
            until("nothing is on its way") { app.mover.goesTo(PlaysAt()).isEmpty() }
        } finally { scope.cancel() }
    }

    @Test
    fun saysWhyItStays() = runBlocking {
        val (app, scope) = app { path, _ -> if (path == "/move") MOVE else """{"id":"m1","state":"failed","error":"The TV is off."}""" }
        try {
            delay(200)
            var done = false
            app.mover.go(PlaysAt(play = "p1"), Target("TV", "", tv = "tv1"), JsonObject(emptyMap())) { done = true }
            until("it says why") { app.toasts.any { it.bad && it.text == Strings.Play.notMoved("The TV is off.") } }
            assertFalse(done)
            assertEquals(null, app.player.tv)
        } finally { scope.cancel() }
    }
}
