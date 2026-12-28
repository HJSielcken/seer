package nl.sielcken.seer.core.client

import kotlinx.coroutines.test.runTest
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.MovieCollection
import nl.sielcken.seer.core.model.ReleaseSearch
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SeerClientTest {
    private val server = MockWebServer()
    private val client by lazy { SeerClient(server.url("/").toString().trimEnd('/'), OkHttpTransport(OkHttpClient())) }

    @After fun stop() = server.shutdown()

    private fun answer(body: String, status: Int = 200) = server.enqueue(MockResponse().setResponseCode(status).setBody(body))

    @Test fun `reads a list, and no list as an empty one`() = runTest {
        answer("""[{"id":4,"title":"A Borrowed Winter","something":"new"}]""")
        assertEquals("A Borrowed Winter", client.list<Media>("/library").single().title)
        assertEquals("/api/library", server.takeRequest().path)
        answer("null")
        assertTrue(client.list<Media>("/library").isEmpty())
    }

    @Test fun `a movie without a collection has none`() = runTest {
        answer("null")
        assertNull(client.get<MovieCollection?>("/collections/of/1"))
    }

    @Test fun `says what the server says`() = runTest {
        answer("""{"error":"The disk is full."}""", 500)
        val e = runCatching { client.post("/downloads/pause") }.exceptionOrNull() as ApiError
        assertEquals("The disk is full.", e.message)
        assertEquals(500, e.status)
    }

    @Test fun `pauses many downloads in one call`() = runTest {
        answer("""{"changed":2}""")
        assertEquals(2, client.pauseDownloads(false, listOf(3, 5)))
        server.takeRequest().let {
            assertEquals("/api/downloads/pause", it.path)
            assertEquals("""{"ids":[3,5]}""", it.body.readUtf8())
        }
        answer("""{"changed":0}""")
        assertEquals(0, client.pauseDownloads(true))
        assertEquals("/api/downloads/resume", server.takeRequest().path)
    }

    @Test fun `a session that is over tells the app`() = runTest {
        var over = false
        client.onUnauthorized = { over = true }
        answer("""{"error":"Sign in first."}""", 401)
        runCatching { client.list<Media>("/library") }
        assertTrue(over)
    }

    @Test fun `a server that is gone is unreachable`() = runTest {
        val gone = SeerClient("http://127.0.0.1:1", OkHttpTransport(OkHttpClient()))
        assertTrue(runCatching { gone.session() }.exceptionOrNull() is Unreachable)
    }

    @Test fun `hands over each part of a search`() = runTest {
        answer("{\"sites\":2,\"waiting\":[\"One\"]}\n{\"sites\":2,\"waiting\":[]}\n")
        val waiting = mutableListOf<Int>()
        client.stream("/media/1/releases", ReleaseSearch.serializer()) { waiting += it.waiting.size }
        assertEquals(listOf(1, 0), waiting)
    }

    @Test fun `an address gets what is left out`() {
        assertEquals("https://seer.example.com", SeerClient.address(" seer.example.com/ "))
        assertEquals("a%20b%26c", escaped("a b&c"))
    }
}
