package nl.sielcken.seer

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.Cast
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.ChosenTV
import nl.sielcken.seer.core.model.PlayNext
import nl.sielcken.seer.core.model.Playback
import nl.sielcken.seer.core.model.TV
import nl.sielcken.seer.screenshots.FakePlatform
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.NowPlaying
import nl.sielcken.seer.ui.PlayingControls
import nl.sielcken.seer.ui.PlayingTV
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class NowPlayingTest {
    private val nobody = object : HttpTransport {
        override suspend fun send(method: String, url: String, body: String?) = HttpAnswer(200, "{}")
        override suspend fun stream(url: String, onLine: suspend (String) -> Unit) = HttpAnswer(200, "")
    }
    private val platform = FakePlatform(nobody, mutableMapOf())
    private val app = App(platform, CoroutineScope(Dispatchers.Unconfined))

    // Nobody is signed in here, so your name is empty.
    private fun cast(name: String = "Living room", state: String = "playing", position: Double = 60.0, user: String = "", error: String = "", fixed: Boolean = false) = Cast(
        TV("id of $name", name), state, position, volume = .4, user = user, error = error, fixedVolume = fixed,
        play = Playback(title = "The Cartographers", line = "S01E02 Second", poster = "/p.jpg", duration = 3000.0, next = PlayNext(1, 3, "S01E03 Third")),
    )

    private val video = NowPlaying("The Salt Lantern", "", null, 5.0, 6000.0, playing = true, loading = false)
    private val player = object : PlayingControls {
        override fun play(on: Boolean) = Unit
        override fun seek(position: Double) = Unit
    }

    @Test
    fun aTV() {
        app.playing.heard(CastState(casts = listOf(cast())))
        val expected = NowPlaying(
            "The Cartographers", "S01E02 Second, On Living room", "https://image.tmdb.org/t/p/w500/p.jpg", 60.0, 3000.0, playing = true, loading = false, next = "S01E03 Third", tv = PlayingTV("id of Living room", .4),
        )
        assertEquals(expected, platform.told.single().first)
        app.playing.heard(CastState(casts = listOf(cast())))
        assertEquals("the same is no news", 1, platform.told.size)
        app.playing.heard(CastState(casts = listOf(cast(state = "paused", fixed = true))))
        assertFalse(platform.told.last().first!!.playing)
        assertNull("a TV that can't change its volume has none", platform.told.last().first!!.tv!!.volume)
        app.playing.heard(CastState())
        assertNull(platform.told.last().first)
        assertEquals(3, platform.told.size)
    }

    @Test
    fun onlyYours() {
        app.playing.heard(CastState(casts = listOf(cast(user = "sam"), cast(error = "The TV did not answer"))))
        assertTrue(platform.told.isEmpty())
        app.playing.heard(CastState(casts = listOf(cast("Bedroom", "paused"), cast("Kitchen"))))
        assertEquals("the one that plays comes first", "id of Kitchen", platform.told.single().first!!.tv!!.id)
    }

    @Test
    fun whatSomebodyWatchesOnTheTVItself() {
        val state = CastState(listOf(TV("lg", "Bedroom"), TV("tv", "Kitchen")), listOf(Cast(TV("lg", "Bedroom"), "paused", play = Playback(title = "The Cartographers", line = "S01E02 Second"), byTV = true)))
        assertEquals("nobody is connected with it", emptyList<Cast>(), state.steered(null))
        assertEquals(emptyList<Cast>(), state.steered(ChosenTV("tv", "Kitchen", 0)))
        assertEquals(state.casts, state.steered(ChosenTV("lg", "Bedroom", 0)))
        assertEquals("webOS\nPaused: The Cartographers S01E02 Second", state.about(TV("lg", "Bedroom", kind = "webos")))
        assertEquals("Chromecast", state.about(TV("tv", "Kitchen", kind = "chromecast")))
        app.playing.heard(state)
        assertTrue(platform.told.isEmpty())
    }

    /** Another phone or browser has the same notification as a TV, for who is connected with it. */
    @Test
    fun aBrowser() {
        val server = object : HttpTransport by nobody {
            override suspend fun send(method: String, url: String, body: String?) =
                HttpAnswer(200, if (url.endsWith("/auth/me")) """{"user":{"id":"u1","permissions":["watch"]},"loginRequired":true}""" else "{}")
        }
        val platform = FakePlatform(server, mutableMapOf("server" to "http://seer"))
        val scope = CoroutineScope(Dispatchers.Unconfined + Job())
        val app = App(platform, scope)
        app.start()
        assertTrue(app.can("watch"))
        val state = CastState(emptyList(), listOf(cast("Firefox").copy(device = TV("screen:b1", "Firefox"), byTV = true)))
        app.playing.heard(state)
        assertTrue(platform.told.isEmpty())
        assertEquals(state.casts, state.steered(ChosenTV("screen:b1", "Firefox", 0)))
        assertEquals("another browser with that name", emptyList<Cast>(), state.steered(ChosenTV("screen:b2", "Firefox", 0)))
        app.player.choose(TV("screen:b1", "Firefox"))
        app.playing.heard(state)
        assertEquals(PlayingTV("screen:b1", .4), platform.told.single().first!!.tv)
        scope.cancel()
    }

    @Test
    fun thisPhoneGoesFirst() {
        app.playing.heard(CastState(casts = listOf(cast())))
        app.playing.here(video, player)
        assertEquals(video, platform.told.last().first)
        app.playing.gone(object : PlayingControls by player {})
        assertEquals("another player that closes is not this one", video, platform.told.last().first)
        app.playing.gone(player)
        assertEquals("The Cartographers", platform.told.last().first!!.title)
    }

    @Test
    fun goesOnByItself() {
        assertTrue(video.copy(position = 15.2).follows(video, 10.0))
        assertFalse("a jump is news", video.copy(position = 45.0).follows(video, 10.0))
        assertFalse(video.copy(playing = false, position = 15.0).follows(video, 10.0))
        val paused = video.copy(playing = false)
        assertTrue(paused.follows(paused, 100.0))
    }
}
