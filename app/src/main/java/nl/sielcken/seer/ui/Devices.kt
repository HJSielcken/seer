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
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.ChosenTV
import nl.sielcken.seer.core.model.Moving
import nl.sielcken.seer.core.model.OpenScreen
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TV
import nl.sielcken.seer.core.model.streamRoute
import nl.sielcken.seer.core.model.watchRoute

private val w = Strings.Play

private const val HERE = "here"

/** Where a video plays that can go on elsewhere: on a [tv] (or another phone or browser, by its ID among what plays), or on this phone as the playback [play]. */
data class PlaysAt(val tv: String? = null, val play: String? = null)

/** Where it can go: this phone when there is neither a [tv] nor a [screen], which is another phone or a browser. [on] is what plays there now. */
internal class Target(val name: String, val about: String, val tv: String? = null, val screen: String? = null, val on: String = "") {
    val key = tv ?: screen?.let { ChosenTV.SCREEN + it } ?: HERE
}

/**
 * Has what plays go on on another device, and plays here what another device sends. seer does the moving
 * (`internal/play/move.go`). The old device pauses at once, and stops when the new one really plays. So with a TV that is
 * off or a phone that went away it is still there, paused. The web app's side is `web/src/devices.jsx`.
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
        val route = if (move.stream.isNotEmpty()) streamRoute(move.stream, move = move.id) else watchRoute(move.mediaId, move.season, move.episode, move = move.id)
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
                if (to.key == HERE) { open(move); return@launch }
                now = mine
                if (own) app.casting.start(to.tv, buildJsonObject {
                    put("mediaId", move.mediaId); put("season", move.season); put("episode", move.episode); put("position", move.position); put("subtitle", move.subtitle); put("move", move.id)
                    if (move.audio >= 0) put("audio", move.audio)
                    if (move.stream.isNotEmpty()) put("stream", move.stream)
                })
                follow(move.id, to.name, { app.toast(w.notMoved(it), true) }) {
                    app.player.choose(TV(to.key, to.name))
                    done()
                    app.client.changed() // the bars show it at once
                }
            } catch (e: CancellationException) { throw e } catch (e: Exception) { app.toast(w.notMoved(problem(e)), true) } finally { if (now === mine) now = null }
        }
    }

    /** Starts something on a phone or browser that has seer open. [wish] is what `/api/move` takes, without the place. */
    fun send(screen: String, name: String, wish: JsonObjectBuilder.() -> Unit) {
        sending?.cancel()
        sending = app.scope.launch {
            try {
                val body = buildJsonObject {
                    putJsonObject("to") { put("screen", screen) }
                    wish()
                }
                val move = SeerJson.decodeFromJsonElement<Moving>(app.client.quiet("POST", "/move", body))
                app.toast(w.startingOn(name))
                follow(move.id, name, { app.toast(it, true) }) { app.client.changed() }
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

    /** The devices there are, the same everywhere: this phone, the TVs, and the phones and browsers that have seer open. */
    @Composable
    private fun targets(state: CastState, playsHere: Boolean): List<Target> {
        val screens = screens()
        return buildList {
            if (playsHere || app.can(Permission.WATCH)) add(Target(w.thisDevice, w.android))
            state.devices.forEach { tv -> add(Target(tv.name, state.about(tv), tv = tv.id, on = state.casts.find { it.device.id == tv.id && it.error.isEmpty() }?.play?.title.orEmpty())) }
            screens.forEach { add(Target(it.name, it.about, screen = it.id, on = it.title)) }
        }
    }

    @Composable
    private fun Rows(state: CastState, targets: List<Target>, at: String, onPick: (Target) -> Unit) {
        Choices(targets.map { Triple(it.key, it.name, it.about) }, at) { key -> onPick(targets.first { it.key == key }) }
        if (app.can(Permission.CAST) && !state.off && targets.all { it.key == HERE }) Txt(w.noTV, color = colours.muted)
        if (app.can(Permission.WATCH)) Small(w.openThere, Modifier.padding(start = 4.dp, end = 4.dp, top = 10.dp))
    }

    /** That list, with where it plays now ticked: what plays goes on on the one you pick. [onPick] comes when somebody chose. */
    @Composable
    internal fun List(from: PlaysAt, state: () -> JsonObject, onPick: () -> Unit, onMove: () -> Unit, done: () -> Unit) {
        val tvs = tvs()
        val at = from.tv ?: HERE
        Rows(tvs, targets(tvs, from.tv == null), at) { to ->
            if (to.key == at) onPick()
            else app.launch {
                if (to.on.isNotEmpty() && app.ask(w.replaceSure(to.name), w.replaceText(to.on), Choice(w.play, true, Kind.PRIMARY)) != true) return@launch
                val how = state()
                onPick()
                onMove()
                go(from, to, how, done)
            }
        }
    }

    /** The same list while nothing plays, with what Play goes to ticked: Play goes to the one you pick, and null is this phone. */
    @Composable
    internal fun Choose(chosen: ChosenTV?, onPick: (TV?) -> Unit) {
        val tvs = tvs()
        val found = targets(tvs, false)
        val there = chosen?.let { it.among(tvs.devices)?.id ?: it.id }
        // One that isn't in the list now is still what Play goes to.
        val all = if (chosen == null || found.any { it.key == there }) found else found.take(1) + Target(chosen.name, "", tv = chosen.id) + found.drop(1)
        Rows(tvs, all, there ?: HERE) { to -> onPick(if (to.key == HERE) null else TV(to.key, to.name)) }
    }

    @Serializable
    private data class Opened(val move: Moving? = null)

    private companion object { const val KEY = "device" }
}

/** The other phones and browsers that have seer open. */
@Composable
private fun screens(): List<OpenScreen> {
    val app = LocalApp.current
    return fetchList<OpenScreen>(if (app.can(Permission.WATCH)) "/screens?self=${app.mover.id}" else null, 5_000).data.orEmpty()
}

/** The list of devices, to have what plays at [from] go on on another one. [state] is how it plays on this phone, and [onMove] comes when it has to pause here. */
@Composable
fun Devices(from: PlaysAt, state: () -> JsonObject = { JsonObject(emptyMap()) }, onPick: () -> Unit, onMove: () -> Unit = {}, done: () -> Unit = {}) = LocalApp.current.mover.List(from, state, onPick, onMove, done)

/** Lets go of the chosen device, which plays on. */
@Composable
fun Disconnect(onDone: () -> Unit) {
    val app = LocalApp.current
    val tv = app.player.tv ?: return
    Btn(w.disconnect(tv.name), Modifier.fillMaxWidth().padding(top = 16.dp)) { onDone(); app.player.choose(null); app.toast(w.playsHere) }
}
