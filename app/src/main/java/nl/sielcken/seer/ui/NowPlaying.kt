package nl.sielcken.seer.ui

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import kotlin.math.abs
import kotlin.time.TimeSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.Cast
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.Playback
import nl.sielcken.seer.core.model.Strings

/** What plays, as the phone shows it outside the app: in its notification and on the lock screen. Times are in seconds. */
data class NowPlaying(
    val title: String, val about: String, val picture: String?, val position: Double, val duration: Double, val playing: Boolean, val loading: Boolean,
    /** The next episode, when there is a button for it. */
    val next: String? = null,
    /** The TV, or the other phone or browser, it plays on; null is the phone itself. */
    val tv: PlayingTV? = null,
) {
    /** Whether this says the same as [old] did [seconds] ago, when that has gone on by itself. */
    fun follows(old: NowPlaying, seconds: Double): Boolean {
        val expected = old.position + if (old.playing && !old.loading) seconds else 0.0
        return copy(position = old.position) == old && abs(position - expected) < 1.5
    }
}

/** [volume] is 0 to 1, or null when the TV can't change it. */
data class PlayingTV(val id: String, val volume: Double?)

/** The buttons around what plays. */
interface PlayingControls {
    fun play(on: Boolean)
    fun seek(position: Double)
    fun next() = Unit
    fun stop() = Unit
    fun volume(level: Double) = Unit
}

/** The video on the phone, for its notification. */
internal fun nowPlaying(p: Playback, state: VideoState) =
    NowPlaying(p.title, p.line, tmdbPicture(p.poster, "w500"), state.position, p.duration, state.playing, state.waiting)

/** What is on a TV, for the notification; null when there is nothing to steer. */
internal fun nowPlaying(cast: Cast): NowPlaying? {
    val p = cast.play ?: return null
    if (cast.error.isNotEmpty()) return null
    return NowPlaying(
        p.title, listOf(p.line, Strings.Play.on(cast.device.name)).filter { it.isNotEmpty() }.joinToString(", "), tmdbPicture(p.poster, "w500"), cast.position, p.duration,
        !cast.isPaused, cast.state == "loading" || cast.state == "buffering", p.next?.title, PlayingTV(cast.device.id, cast.volume.takeUnless { cast.fixedVolume }),
    )
}

/**
 * Tells the phone what plays: the video on this phone, or else what you play on a TV, or on the phone or browser you are connected with. Nobody needs a notification of
 * what somebody else in the house watches, so a TV that others use only has its bar in the app.
 */
@Stable
class PlayingNews(private val app: App) {
    private var here: Pair<NowPlaying, PlayingControls>? = null
    private var onTV by mutableStateOf<NowPlaying?>(null)
    private var told: NowPlaying? = null
    private var toldAt = TimeSource.Monotonic.markNow()
    private var remoteOpen = false

    /** The pages ask for the TVs while the app is on the screen, and nobody does after that: then this goes on, for as long as there is a notification. */
    fun start() = app.scope.launch {
        snapshotFlow { onTV != null && !app.platform.visible.value }.collectLatest { alone ->
            var missed = 0
            while (alone) {
                val seen = app.client.changes.value
                withTimeoutOrNull(EVERY) { app.client.changes.first { it != seen } }
                try {
                    heard(app.client.get<CastState>(app.castPath ?: return@collectLatest))
                    missed = 0
                } catch (e: CancellationException) { throw e } catch (e: Exception) { if (++missed == MISSED) heard(CastState()) }
            }
        }
    }

    /** What the server says is on the TVs. */
    fun heard(state: CastState) {
        val yours = state.steered(app.player.tv).filter { it.byTV || it.user == app.user.name }.mapNotNull(::nowPlaying)
        onTV = yours.find { it.playing } ?: yours.firstOrNull()
        tell()
    }

    /** The video on this phone. [by] is the player it is in, which says [gone] when it closes. */
    fun here(now: NowPlaying, by: PlayingControls) { here = now to by; tell() }
    fun gone(by: PlayingControls) { if (here?.second === by) { here = null; tell() } }

    fun signedOut() { here = null; heard(CastState()) }

    /** Opens the remote of the TV in the notification. */
    fun openRemote() {
        val tv = onTV?.tv ?: return
        if (remoteOpen) return
        remoteOpen = true
        app.remote(tv.id) { remoteOpen = false }
    }

    private fun tell() {
        val (now, by) = here ?: onTV?.let { it to OfTV(it.tv?.id.orEmpty()) } ?: (null to null)
        val old = told
        if (if (now == null || old == null) now == old else now.follows(old, toldAt.elapsedNow().inWholeMilliseconds / 1000.0)) return
        told = now
        toldAt = TimeSource.Monotonic.markNow()
        app.platform.nowPlaying(now, by)
    }

    private inner class OfTV(private val tv: String) : PlayingControls {
        private fun press(action: String, body: JsonObject = JsonObject(emptyMap())) = app.launch { app.client.post("/cast/$tv/$action", body) }
        override fun play(on: Boolean) = press(if (on) "play" else "pause")
        override fun seek(position: Double) = press("seek", buildJsonObject { put("position", position) })
        override fun next() = press("next")
        override fun stop() = press("stop")
        override fun volume(level: Double) = press("volume", buildJsonObject { put("volume", level) })
    }

    private companion object {
        const val EVERY = 5_000L

        /** After so many times without an answer, a minute, the phone is probably no longer at home. */
        const val MISSED = 12
    }
}
