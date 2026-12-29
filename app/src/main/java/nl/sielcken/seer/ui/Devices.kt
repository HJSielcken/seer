package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlin.random.Random
import kotlin.time.TimeSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.model.Moving
import nl.sielcken.seer.core.model.OpenScreen
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TV
import nl.sielcken.seer.core.model.watchRoute

private val w = Strings.Play

/** Where a video plays that can go on elsewhere: on a [tv], or on this phone as the playback [play]. */
data class PlaysAt(val tv: String? = null, val play: String? = null)

/** Where it can go: this phone when there is neither a [tv] nor a [screen], which is another phone or a browser. [on] is what plays there now. */
internal class Target(val name: String, val about: String, val tv: String? = null, val screen: String? = null, val on: String = "") {
    val key = tv?.let { "tv $it" } ?: screen?.let { "screen $it" } ?: "here"
}

/**
 * Has what plays go on on another device, and plays here what another device sends. seer does the moving
 * (`internal/play/move.go`). The old device plays on until the new one really plays, so a TV that is off or a phone that
 * went away changes nothing. The web app's side is `web/src/devices.jsx`.
 */
class Mover(private val app: App) {
    private class OnTheWay(val from: PlaysAt, val to: String)

    private var now by mutableStateOf<OnTheWay?>(null)
    private var following: Job? = null
    private var sending: Job? = null
    private var got = "" // the last one that came here

    /** How seer knows this phone among the others. */
    val id: String by lazy {
        app.platform.read(KEY) ?: List(32) { "0123456789abcdef"[Random.nextInt(16)] }.joinToString("").also { app.platform.write(KEY, it) }
    }

    /** The name of the device where what plays at a place starts now, or nothing. */
    fun goesTo(from: PlaysAt) = now?.takeIf { it.from.tv == from.tv }?.to.orEmpty()

    /** Has other devices find this phone, and plays what they send. It runs while the app is on the screen. */
    suspend fun listen() {
        while (true) {
            try {
                val ask = buildJsonObject { put("id", id); put("name", app.platform.screen().name); put("app", true); put("got", got) }
                val move = SeerJson.decodeFromJsonElement<Opened>(app.client.quiet("POST", "/screens/open", ask)).move
                if (move != null && move.id != got) { got = move.id; open(move) }
            } catch (e: CancellationException) { throw e } catch (e: ApiError) { delay(30_000) } catch (e: Exception) { delay(3_000) }
        }
    }

    /** Plays here what comes from another device. The player that is open makes room. */
    private fun open(move: Moving) {
        app.sheets.filter { !it.busy }.forEach { it.close() }
        val route = watchRoute(move.mediaId, move.season, move.episode, move = move.id)
        if (app.page.route.startsWith("/watch/")) app.replace(route) else app.go(route)
    }

    /** Moves what plays at [from]. [state] is how it plays here, and [done] comes once it plays there. */
    internal fun go(from: PlaysAt, to: Target, state: JsonObject, done: () -> Unit) {
        following?.cancel()
        val mine = OnTheWay(from, to.name)
        // Not the scope of the page: it goes on when the list or the player closes.
        following = app.scope.launch {
            try {
                val own = to.tv?.startsWith(OWN) == true
                val body = buildJsonObject {
                    putJsonObject("from") { from.tv?.let { put("device", it) }; from.play?.let { put("play", it) } }
                    putJsonObject("to") { if (!own) { to.tv?.let { put("device", it) }; to.screen?.let { put("screen", it) } } }
                    state.forEach { (key, value) -> put(key, value) }
                }
                val move = SeerJson.decodeFromJsonElement<Moving>(app.client.quiet("POST", "/move", body))
                if (to.key == "here") { open(move); return@launch }
                now = mine
                if (own) app.casting.start(to.tv, buildJsonObject {
                    put("mediaId", move.mediaId); put("season", move.season); put("episode", move.episode); put("position", move.position); put("subtitle", move.subtitle); put("move", move.id)
                    if (move.audio >= 0) put("audio", move.audio)
                })
                follow(move.id, to.name, { app.toast(w.notMoved(it), true) }) {
                    app.player.choose(to.tv?.let { TV(it, to.name) })
                    done()
                    app.client.changed() // the bars show it at once
                }
            } catch (e: CancellationException) { throw e } catch (e: Exception) { app.toast(w.notMoved(problem(e)), true) } finally { if (now === mine) now = null }
        }
    }

    /** Starts a movie or an episode on a phone or browser that has seer open. */
    fun send(screen: String, name: String, mediaId: Long, season: Int, episode: Int, at: Double?) {
        sending?.cancel()
        sending = app.scope.launch {
            try {
                val body = buildJsonObject {
                    putJsonObject("to") { put("screen", screen) }
                    put("mediaId", mediaId); put("season", season); put("episode", episode); at?.let { put("position", it) }
                }
                val move = SeerJson.decodeFromJsonElement<Moving>(app.client.quiet("POST", "/move", body))
                app.toast(w.startingOn(name))
                follow(move.id, name, { app.toast(it, true) }) { }
            } catch (e: CancellationException) { throw e } catch (e: Exception) { app.toast(problem(e), true) }
        }
    }

    /** Waits until a move is over. */
    private suspend fun follow(id: String, name: String, failed: (String) -> Unit, done: () -> Unit) {
        var was = Moving.WAITING
        val since = TimeSource.Monotonic.markNow()
        while (since.elapsedNow().inWholeMinutes < 6) {
            val move = try { app.client.get<Moving>("/move/$id?was=$was") } catch (e: Unreachable) { delay(2_000); continue } // the network is away for a moment
            if (move.state == Moving.TAP && was != Moving.TAP) app.toast(w.pressPlay(name))
            was = move.state
            if (was == Moving.FAILED) { failed(move.error); return }
            if (was == Moving.DONE) { app.toast(w.playingOn(name)); done(); return }
        }
    }

    /** The list of where what plays can go on, with where it is now ticked. [onPick] comes when somebody chose. */
    @Composable
    internal fun List(from: PlaysAt, state: () -> JsonObject, onPick: () -> Unit, done: () -> Unit) {
        val tvs = tvs()
        val watches = app.can(Permission.WATCH)
        val screens = screens()
        val targets = buildList {
            if (from.tv == null || watches) add(Target(w.thisDevice, w.android))
            tvs.devices.forEach { tv -> add(Target(tv.name, tvs.about(tv), tv = tv.id, on = tvs.casts.find { it.device.id == tv.id && it.error.isEmpty() }?.play?.title.orEmpty())) }
            screens.forEach { add(Target(it.name, it.about, screen = it.id, on = it.title)) }
        }
        val at = from.tv?.let { "tv $it" } ?: "here"
        Choices(targets.map { Triple(it.key, it.name, it.about) }, at) { key ->
            val to = targets.first { it.key == key }
            if (key == at) onPick()
            else app.launch {
                if (to.on.isNotEmpty() && app.ask(w.replaceSure(to.name), w.replaceText(to.on), Choice(w.play, true, Kind.PRIMARY)) != true) return@launch
                val how = state()
                onPick()
                go(from, to, how, done)
            }
        }
        OpenThere()
    }

    @Serializable
    private data class Opened(val move: Moving? = null)

    private companion object { const val KEY = "device" }
}

/** The other phones and browsers that have seer open. */
@Composable
internal fun screens(): List<OpenScreen> {
    val app = LocalApp.current
    return fetchList<OpenScreen>(if (app.can(Permission.WATCH)) "/screens?self=${app.mover.id}" else null, 5_000).data.orEmpty()
}

/** How a phone or browser gets in the list. */
@Composable
internal fun OpenThere() { if (LocalApp.current.can(Permission.WATCH)) Small(w.openThere, Modifier.padding(start = 4.dp, end = 4.dp, top = 10.dp)) }

/** The list of devices, to have what plays at [from] go on on another one. [state] is how it plays on this phone. */
@Composable
fun Devices(from: PlaysAt, state: () -> JsonObject = { JsonObject(emptyMap()) }, onPick: () -> Unit, done: () -> Unit = {}) = LocalApp.current.mover.List(from, state, onPick, done)

/** Lets go of the chosen TV, which plays on. */
@Composable
fun Disconnect(onDone: () -> Unit) {
    val app = LocalApp.current
    val tv = app.player.tv ?: return
    Btn(w.disconnect(tv.name), Modifier.fillMaxWidth().padding(top = 16.dp)) { onDone(); app.player.choose(null); app.toast(w.playsHere) }
}
