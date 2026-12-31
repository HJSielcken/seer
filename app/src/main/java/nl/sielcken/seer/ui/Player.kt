package nl.sielcken.seer.ui

import kotlinx.coroutines.launch

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import kotlin.math.roundToInt
import kotlin.time.TimeSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.map
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.model.BarFinder
import nl.sielcken.seer.core.model.Bars
import nl.sielcken.seer.core.model.PlayNext
import nl.sielcken.seer.core.model.PlaySubtitles
import nl.sielcken.seer.core.model.PlayWish
import nl.sielcken.seer.core.model.Playback
import nl.sielcken.seer.core.model.SWIPE_PART
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.StreamStatus
import nl.sielcken.seer.core.model.streamRoute
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.SubtitleLook
import nl.sielcken.seer.core.model.VideoCue
import nl.sielcken.seer.core.model.at
import nl.sielcken.seer.core.model.behind
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.cueParts
import nl.sielcken.seer.core.model.edge
import nl.sielcken.seer.core.model.falls
import nl.sielcken.seer.core.model.heading
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.ink
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.letters
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.quality
import nl.sielcken.seer.core.model.readCues
import nl.sielcken.seer.core.model.screenBars
import nl.sielcken.seer.core.model.shown
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.watchRoute
import nl.sielcken.seer.core.model.with

private val w = Strings.Play

/** Black in both themes, as around any video. */
internal val videoShade = Color.Black.copy(alpha = .72f)
private val panelColour = Color(0xFF171A22)
private val panelLine = Color.White.copy(alpha = .28f)

private enum class PanelKind(val label: String) { SUBTITLES(w.subtitles), OPTIONS(w.options), DETAILS(w.details), DEVICES(w.devices) }

/** How long the button to skip something stays by itself, in milliseconds. After that it shows along with the controls. */
private const val SKIP_SHOWS = 5000L

/** What seer says to a player whose video goes on on another device. */
private const val MOVED = 409

private enum class Past { TIME, BACK }

/** The brightness you chose, on its way to the next episode. */
private var kept: Float? = null

/** What a swipe up or down over the picture changes: on the left how bright, on the right how loud. */
private enum class Swipe(val icon: String, val label: String) { BRIGHTNESS("sun", w.brightness), VOLUME("volume", w.volume) }

/**
 * The player: a video over the whole screen, with seer's own controls and subtitles. [at] is where to start, in seconds, and
 * [move] what brought the video here from another device, which stops once it plays here. [stream] is a torrent that comes in
 * (Streams.kt), in place of something of the library.
 */
@Composable
fun PlayerPage(mediaId: Long, season: Int, episode: Int, at: Double?, move: String? = null, stream: String? = null) {
    val app = LocalApp.current
    CompositionLocalProvider(LocalPalette provides Palette.Dark, LocalInk provides Color.White) {
        val scope = rememberCoroutineScope()
        val watch = remember { Watch(app, scope, mediaId, season, episode, at, move, stream) }
        DisposableEffect(watch) { onDispose { watch.leave() } }
        DisposableEffect(Unit) {
            app.platform.watching(true)
            kept?.let { app.platform.brightness = it }
            kept = null
            onDispose { app.platform.watching(false) }
        }
        PlayerScreen(watch)
    }
}

/** What a remote on another device asks of the player here. */
@Serializable
private data class Orders(val orders: List<Order> = emptyList()) {
    @Serializable
    data class Order(val id: Long, val message: JsonObject)
}

/** One time of watching: the playbacks the server made for it, and the phone's player with the latest. */
@Stable
private class Watch(val app: App, private val scope: CoroutineScope, val mediaId: Long, val season: Int, val episode: Int, private val at: Double?, private var coming: String?, val stream: String?) : PlayingControls {
    val video = app.platform.video(app.client.base)
    var p by mutableStateOf<Playback?>(null)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var ended by mutableStateOf(false)
    var subtitle by mutableStateOf(-1)
        private set
    var look by mutableStateOf(SubtitleLook())
        private set
    var bars by mutableStateOf(Bars())
        private set
    var cues by mutableStateOf(emptyList<VideoCue>())
        private set

    /** How the stream does, from before it plays. */
    var status by mutableStateOf<StreamStatus?>(null)
        private set
    private val sent = coming != null
    private var retried: TimeSource.Monotonic.ValueTimeMark? = null
    private var gone = false
    private var starting: Job? = null
    private var saving: Job? = null
    private var delaying: Job? = null
    private var reading: Job? = null
    private var steering: Job? = null
    private var loud = .5f // before a remote turned the sound off

    /** Whether the page offers the next episode, and what it does with that. */
    var offers by mutableStateOf(false)
    var onNext: (PlayNext) -> Unit = {}
    var onStay: () -> Unit = {}

    /** The next episode starts in place of this one, so a remote waits for it. */
    var goesOn = false

    init {
        start()
        scope.launch { while (true) { delay(10_000); if (video.state.value.playing) tell() } }
        // What changed in the subtitles while it was paused shows right away.
        scope.launch { snapshotFlow { video.state.value.playing }.collect { if (it) tell() } }
        // The remote on another device shows at once what somebody does here.
        scope.launch { snapshotFlow { listOf(p?.id, video.state.value.playing, video.state.value.waiting, subtitle, offers) }.drop(1).collect { if (coming == null) tell() } }
        // The device it came from stops as soon as it plays here.
        scope.launch { snapshotFlow { coming != null && plays }.collect { if (it) tell() } }
        // Leaving the app stops the picture, not your place in it. From the notification it goes on, as sound. This is not
        // in the page, which stands still while nobody sees it.
        scope.launch { snapshotFlow { app.platform.visible.value }.collect { if (!it) { video.pause(); tell() } } }
        scope.launch { snapshotFlow { p?.takeIf { error == null }?.let { nowPlaying(it, video.state.value) } }.collect { if (it == null) app.playing.gone(this@Watch) else if (!gone) app.playing.here(it, this@Watch) } }
    }

    private val position get() = video.state.value.position.takeIf { it > 0 } ?: p?.position ?: 0.0
    private val plays get() = video.state.value.run { playing && !waiting }

    /** What another device goes on with. Here it pauses at once. */
    fun onNow() = buildJsonObject {
        put("position", position); put("paused", !video.state.value.playing); put("subtitle", subtitle)
        p?.audio?.takeIf { it >= 0 }?.let { put("audio", it) }
    }

    private fun progress() = buildJsonObject { put("position", position); put("paused", !video.state.value.playing) }

    /** What the remote on another device shows of this player. */
    private fun steered(at: Double = position, done: Long = 0, error: String = "") = buildJsonObject {
        val now = video.state.value
        val volume = app.platform.volume
        put("status", buildJsonObject {
            put("player", when { now.waiting && now.width == 0 -> "LOADING"; !now.playing -> "PAUSED"; now.waiting -> "BUFFERING"; else -> "PLAYING" })
            put("position", at); put("volume", if (volume > 0) volume else loud); put("muted", volume == 0f); put("counting", offers)
        })
        put("subtitle", subtitle); put("done", done); put("error", error)
    }

    /**
     * Another device of the same person can steer this player (`internal/play/steer.go`). It asks for orders for as long as it
     * is open, and does what they say as if somebody pressed its buttons. The web app's side is in `web/src/player.jsx`.
     */
    private suspend fun steer(id: String) {
        var after = 0L
        while (true) {
            try {
                for (order in app.client.get<Orders>("/play/orders/$id?after=$after").orders) {
                    after = order.id
                    var error = ""
                    var then: (() -> Unit)? = null
                    try { then = obey(order.message) } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: e.toString() }
                    val at = order.message["currentTime"]?.jsonPrimitive?.doubleOrNull ?: position // the player is not there yet
                    try { app.client.quiet("POST", "/play/$id/progress", JsonObject(progress() + mapOf("position" to JsonPrimitive(at), "steered" to steered(at, order.id, error)))) } catch (e: CancellationException) { throw e } catch (e: Exception) { /* then the remote says so */ }
                    then?.invoke()
                }
            } catch (e: CancellationException) { throw e } catch (e: ApiError) {
                if (e.status == MOVED) moved() else if (e.status == 410) { video.pause(); error = e.message }
                if (e.status < 500) return // the next playback asks again
                delay(2_000)
            } catch (e: Exception) { delay(2_000) }
        }
    }

    /** Does what a remote asks. What closes this player or starts it again comes back, for after the answer. */
    private fun obey(m: JsonObject): (() -> Unit)? {
        fun number(key: String) = m[key]?.jsonPrimitive?.intOrNull
        val next = p?.next
        when (val type = m["type"]?.jsonPrimitive?.content) {
            "PLAY" -> if (ended && next != null) return { onNext(next) } else video.play()
            "PAUSE" -> video.pause()
            "SEEK" -> seek(m.getValue("currentTime").jsonPrimitive.doubleOrNull ?: 0.0)
            "SET_VOLUME" -> {
                val to = m.getValue("volume").jsonObject
                val now = app.platform.volume
                if (now > 0) loud = now
                to["level"]?.jsonPrimitive?.doubleOrNull?.let { app.platform.volume = it.toFloat() }
                to["muted"]?.jsonPrimitive?.booleanOrNull?.let { app.platform.volume = if (it) 0f else loud }
            }
            "NEXT" -> return { next?.let(onNext) }
            "TORRENT" -> return { goesOn = true; app.replace(streamRoute(m.getValue("stream").jsonPrimitive.content, position)) }
            "STAY" -> return onStay
            "STOP" -> return { if (!gone) app.back() }
            "TRACKS" -> {
                val quality = m["quality"]?.jsonPrimitive?.content?.ifEmpty { null }
                if (number("audio") != null || quality != null) return { start(number("audio"), number("subtitle"), quality) }
                number("subtitle")?.let(::pick)
            }
            "SUBTITLES" -> changed(m["key"]?.jsonPrimitive?.content.orEmpty(), m["same"]?.jsonPrimitive?.booleanOrNull == true)
            "STYLE" -> { saving?.cancel(); look = SeerJson.decodeFromJsonElement(m.getValue("style")) }
            "DELAY" -> p = p?.withDelay(m.getValue("subtitle").jsonPrimitive.intOrNull ?: -1, m.getValue("delay").jsonPrimitive.doubleOrNull ?: 0.0)
            else -> error("this app is too old for $type")
        }
        return null
    }

    private var redraw = false // seer has to convert the picture of the stream
    private fun screen() = app.platform.screen().copy(redraw = redraw)

    /** Has seer convert the picture of a stream that the phone can't show after all, once. */
    private fun redraws(): Boolean {
        val now = p
        if (gone || stream == null || now == null || redraw || now.converts == "picture") return false
        redraw = true
        app.toast(Strings.Stream.redraws)
        start()
        return true
    }

    /** Asks for the video, at first or because something else is wanted. */
    fun start(audio: Int? = null, subtitle: Int? = null, quality: String? = null) {
        val old = p
        val wish = if (old == null) PlayWish(
            mediaId, season, episode, screen(), audioLang = app.remembered(Remembered.SOUND), subtitleLang = app.remembered(Remembered.SUBTITLES), quality = app.remembered(Remembered.QUALITY), position = at, move = coming, here = app.mover.id, stream = stream,
        ) else PlayWish(mediaId, season, episode, screen(), audio ?: old.audio.takeIf { it >= 0 }, subtitle ?: this.subtitle, quality = quality ?: old.quality, position = position, move = coming, instead = old.id, here = app.mover.id, stream = stream)
        error = null
        ended = false
        starting?.cancel()
        val since = TimeSource.Monotonic.markNow()
        starting = scope.launch {
            try {
                delaying?.join() // or the new one still has the old delay
                if (stream != null) app.streams.untilReady(stream) { status = it }
                var said: JsonElement? = null
                // The network can go away just as a video comes from another device, which waits for it.
                while (said == null) said = try { app.client.quiet("POST", "/play", SeerJson.encodeToJsonElement(wish)) } catch (e: Unreachable) { if (coming == null || since.elapsedNow().inWholeSeconds > 60) throw e; delay(2_000); null }
                val next = SeerJson.decodeFromJsonElement<Playback>(said)
                if (gone) { stop(next.id, 0.0); return@launch }
                if (old != null) stop(old.id, position)
                p = next
                steering?.cancel()
                steering = scope.launch { steer(next.id) }
                look = next.style
                bars = next.bars
                show(next.subtitle)
                video.load(app.client.base + next.url, next.type, next.position)
                video.play()
            } catch (e: CancellationException) { throw e } catch (e: Exception) { if (e is ApiError && e.status == MOVED) moved() else error = problem(e) }
        }
    }

    /** It goes on on another device. */
    fun moved() { if (!gone) { gone = true; app.back() } }

    private fun stop(id: String, position: Double, next: Boolean = false) = app.scope.launch { runCatching { app.client.quiet("POST", "/play/$id/stop", buildJsonObject { put("position", position); if (next) put("next", true) }) } }

    /** Tells seer where it is, so it goes on from there on any screen. */
    fun tell(found: Bars? = null, chosen: Int? = null) {
        val id = p?.id ?: return
        val starts = coming != null && plays
        val body = JsonObject(progress() + buildMap {
            put("steered", steered())
            if (starts) put("plays", JsonPrimitive(true))
            found?.let { put("bars", SeerJson.encodeToJsonElement(it)) }
            chosen?.let { put("subtitle", JsonPrimitive(it)) } // the subtitle, for the next time on any screen
        })
        app.scope.launch {
            try {
                val said = app.client.quiet("POST", "/play/$id/progress", body)
                if (starts && p?.id == id) { coming = null; app.player.choose(null) }
                // The other one stood somewhere else when it stopped.
                (said as? JsonObject)?.get("position")?.jsonPrimitive?.doubleOrNull?.let { if (!gone && p?.id == id) seek(it) }
                // Somebody changed the text of a subtitle, such as Claude.
                if (!gone && p?.id == id && (said as? JsonObject)?.containsKey("subtitles") == true) changed("", false)
            } catch (e: ApiError) {
                if (gone || p?.id != id) return@launch
                if (e.status == MOVED) moved()
                else if (e.status == 410) { video.pause(); error = e.message } // somebody stopped it
                else if (e.status == 404) again(e.message.orEmpty())
            } catch (e: CancellationException) { throw e } catch (e: Exception) { /* the next time */ }
        }
    }

    /** seer may have restarted, or the phone slept: once again from here, but not all the time. */
    fun again(text: String) {
        if (gone) return
        if (retried.let { it == null || it.elapsedNow().inWholeSeconds > 60 }) { retried = TimeSource.Monotonic.markNow(); start() } else if (!redraws()) error = text
    }

    /** Another torrent, to go on from here. */
    fun otherTorrent() = app.streams.another(status?.title, video.state.value.position.takeIf { it > 0 } ?: at)

    fun retry() { retried = null; start() }

    fun leave() {
        gone = true
        app.playing.gone(this)
        p?.let { stop(it.id, position, goesOn) }
        if (stream != null && p == null && !sent) app.streams.drop(stream)
        video.release()
        // Where you are now is on Home and on the title.
        app.scope.launch { delay(300); app.client.changed() }
    }

    override fun seek(position: Double) {
        video.seek(position.coerceIn(0.0, ((p?.duration ?: 1.0) - 1).coerceAtLeast(0.0)))
        ended = false
    }

    fun skip(by: Double) = seek(position + by)
    override fun play(on: Boolean) = if (on) video.play() else { video.pause(); tell() }
    fun toggle() = play(!video.state.value.playing)

    // ---- subtitles

    fun pick(index: Int) {
        val p = p ?: return
        app.remember(Remembered.SUBTITLES, p.subtitles.find { it.index == index }?.lang.orEmpty())
        tell(chosen = index)
        // Pictures go into the video, which takes another one.
        if (index >= 0 && !p.isText(index) || subtitle >= 0 && !p.isText(subtitle)) start(subtitle = index) else show(index)
    }

    private fun show(index: Int) {
        val url = p?.subtitles?.find { it.index == index }?.url.orEmpty()
        if (subtitle != index || url.isEmpty()) cues = emptyList() // or the old text stays until the new one is there
        subtitle = index
        reading?.cancel()
        if (url.isEmpty()) return
        val live = p?.subtitles?.find { it.index == index }?.live == true
        reading = scope.launch {
            var last: String? = null
            do {
                try {
                    val text = app.client.text(url)
                    if (text != last) cues = readCues(text)
                    last = text
                } catch (e: CancellationException) { throw e } catch (e: Exception) {
                    if (last == null) app.toast(w.noSubtitleSent, true)
                    last = last.orEmpty()
                }
                if (live) delay(4_000) // more of the torrent has come in by then
            } while (live)
        }
    }

    /** A new subtitle, or one without its tags, shows without starting again. */
    fun changed(key: String, same: Boolean) {
        val id = p?.id ?: return
        val on = subtitle
        app.launch {
            delaying?.join()
            val body = buildJsonObject { put("key", key); put("same", same); put("subtitle", on) }
            val now = SeerJson.decodeFromJsonElement<PlaySubtitles>(app.client.quiet("POST", "/play/$id/subtitles", body))
            val old = p?.takeIf { it.id == id && !gone } ?: return@launch
            val was = old.subtitles.find { it.index == on }
            val to = now.subtitles.find { it.index == now.subtitle }
            p = old.copy(subtitles = now.subtitles)
            if (subtitle != on) return@launch // they chose another one meanwhile
            if (now.subtitle != on) app.remember(Remembered.SUBTITLES, to?.lang.orEmpty())
            if (now.subtitle != on && (was?.image == true || to?.image == true)) start(subtitle = now.subtitle)
            else if (now.subtitle != on || to?.url != was?.url) show(now.subtitle)
        }
    }

    private var held = false // it played when something came over the picture

    fun hold() { held = video.state.value.playing; video.pause() }
    fun goOn() { if (held && !gone) video.play() }

    /** Moving the text follows your finger; it is saved when you let go. */
    fun restyle(to: SubtitleLook, save: Boolean = true) {
        look = to
        saving?.cancel()
        if (save) saving = app.scope.launch { delay(400); try { app.client.quiet("PUT", "/play/style", SeerJson.encodeToJsonElement(to)) } catch (e: ApiError) { app.toast(problem(e), true) } }
    }

    /** Moves the subtitle that is on in time. One is saved after the other, so the last press counts. */
    fun later(to: Double) {
        val now = p ?: return
        val track = subtitle
        p = now.withDelay(track, to)
        val before = delaying
        delaying = app.scope.launch {
            before?.join()
            try { app.client.quiet("POST", "/play/${now.id}/delay", buildJsonObject { put("subtitle", track); put("delay", to) }) } catch (e: CancellationException) { throw e } catch (e: Exception) { app.toast(problem(e), true) }
        }
    }

    /** Looks for black bars in the video itself. */
    suspend fun findBars() {
        val finder = BarFinder()
        while (true) {
            delay(2000)
            if (!video.state.value.playing) continue
            val found = video.lines()?.let(finder::look) ?: continue
            bars = found
            tell(found)
            return
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PlayerScreen(watch: Watch) {
    val app = LocalApp.current
    val p = watch.p
    val state by watch.video.state
    var panel by remember { mutableStateOf<PanelKind?>(null) }
    var tab by remember { mutableStateOf(SubtitleTab.CHOOSE) }
    var active by remember { mutableStateOf(true) }
    var touched by remember { mutableStateOf(0) }
    var held by remember { mutableStateOf(false) }
    var filled by remember { mutableStateOf(app.remembered(Remembered.FILL) == "1") }
    var swiped by remember { mutableStateOf<Pair<Swipe, Float>?>(null) }
    var swiping by remember { mutableStateOf(false) }
    var dimmed by remember { mutableStateOf(kept != null) }
    var declined by remember { mutableStateOf(false) } // the next episode, during these credits
    var past by remember { mutableStateOf<Past?>(null) } // why the button to skip this part went
    LaunchedEffect(swiping) { if (!swiping) { delay(700); swiped = null } }
    val to = app.mover.goesTo(PlaysAt())
    val shown = active || !state.playing || held || (panel != null && panel != PanelKind.DETAILS) // details can stay while you watch
    fun wake() { active = true; touched++ }
    fun back() = app.back()
    fun go(n: PlayNext) {
        kept = if (dimmed) app.platform.brightness else null
        watch.goesOn = true
        app.replace(watchRoute(watch.mediaId, n.season, n.episode))
    }
    // The controls go away while nothing happens.
    LaunchedEffect(touched, state.playing, panel, held) { if (state.playing && !held) { delay(3000); active = false } }
    LaunchedEffect(p?.id) { if (p != null) watch.findBars() }
    LaunchedEffect(state.ended) { if (state.ended) { watch.tell(); active = true; if (watch.p?.next != null) watch.ended = true else back() } }
    val failed by watch.video.error
    LaunchedEffect(failed) { failed?.let { watch.again(if (watch.stream != null) Strings.Stream.cannot else it) } }
    // The intro to skip, or the next episode as soon as the credits begin.
    fun part() = watch.p?.skipAt(state.position)?.takeIf { watch.error == null && !watch.ended }
    fun skippable() = part()?.takeIf { panel == null || panel == PanelKind.DETAILS }
    // Back first puts away the next episode, or what can be skipped.
    app.platform.Back(app.sheets.isEmpty()) {
        val skip = skippable()
        when {
            skip?.last == true && !declined -> declined = true
            skip?.last == false && past == null -> past = Past.BACK
            panel != null -> panel = null
            else -> back()
        }
    }

    app.platform.Space(app.sheets.isEmpty() && p != null && watch.error == null && !watch.ended) { wake(); watch.toggle() }

    BoxWithConstraints(Modifier.fillMaxSize().background(Color.Black)) {
        val width = maxWidth
        val height = maxHeight
        val fill = filled && width > height
        Box(Modifier.fillMaxSize().pointerInput(Unit) {
            detectTapGestures(onDoubleTap = { at -> if (at.x < size.width / 2) watch.skip(-10.0) else watch.skip(30.0); wake() }) {
                if (panel != null) panel = null
                else if (active && watch.video.state.value.playing) active = false else wake()
            }
        }.pointerInput(Unit) {
            var what: Swipe? = null
            var level = 0f
            detectVerticalDragGestures(
                { at ->
                    // From the edges the phone opens its own things.
                    val free = at.y > size.height * .1f && at.y < size.height * .9f && (panel == null || panel == PanelKind.DETAILS)
                    what = if (!free) null else if (at.x < size.width / 2) Swipe.BRIGHTNESS else Swipe.VOLUME
                    level = if (what == Swipe.VOLUME) app.platform.volume else app.platform.brightness
                    swiping = what != null
                },
                { swiping = false }, { swiping = false },
            ) { change, by ->
                val now = what ?: return@detectVerticalDragGestures
                change.consume()
                level = (level - by / (size.height * SWIPE_PART)).coerceIn(0f, 1f)
                if (now == Swipe.VOLUME) app.platform.volume = level else { app.platform.brightness = level; dimmed = true }
                swiped = now to level
            }
        }) { watch.video.Picture(Modifier.fillMaxSize(), fill) }

        if (watch.error == null) {
            val now = state.position - (p?.delayOf(watch.subtitle) ?: 0.0)
            val text = watch.cues.filter { now >= it.from && now < it.to }.joinToString("\n") { it.text }
                .ifEmpty { if (panel == PanelKind.SUBTITLES && p != null && (p.isText(watch.subtitle) || watch.subtitle < 0 && tab != SubtitleTab.CHOOSE)) w.example else "" }
            val bars = screenBars(width.value.toDouble(), height.value.toDouble(), state.width, state.height, watch.bars, fill)
            val lift = if (shown && panel != PanelKind.SUBTITLES) minOf(40.0, 108 / height.value * 100.0) else 0.0
            if (text.isNotEmpty()) SubtitleText(text, watch.look, bars, width, height, lift) { place, done -> watch.restyle(watch.look.at(place, bars), done) }
        }
        swiped?.let { (what, level) -> SwipeLevel(what, level, Modifier.align(Alignment.TopCenter).padding(top = height * .2f)) }
        val error = watch.error
        val middle = if (height <= 480.dp) (-28).dp else 0.dp
        if (error == null && p == null && watch.stream != null) StreamStarts(watch.status, Modifier.align(Alignment.Center)) { watch.otherTorrent() }
        else if (error == null && state.waiting) Spinner(Modifier.align(Alignment.Center).offset(y = middle), 44.dp)
        if (error != null) Column(Modifier.fillMaxSize().background(videoShade).padding(24.dp), Arrangement.spacedBy(14.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
            Icon("warn", 32.dp)
            Txt(error, size = Size.t4, align = TextAlign.Center)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (watch.stream != null) Btn(Strings.Stream.another, kind = Kind.SOLID) { watch.otherTorrent() }
                Btn(Strings.App.tryAgain, kind = if (watch.stream != null) Kind.EDGE else Kind.SOLID) { watch.retry() }
                Btn(Strings.Common.back) { back() }
            }
        }

        AnimatedVisibility(shown, Modifier.align(Alignment.TopStart), fadeIn(), fadeOut()) {
            Row(
                Modifier.fillMaxWidth().background(Brush.verticalGradient(listOf(videoShade, Color.Transparent))).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Top))
                    .padding(start = 8.dp, end = 8.dp, top = 10.dp, bottom = 40.dp),
                Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
            ) {
                IconBtn("left", Strings.Common.back, kind = Kind.PLAIN, size = 26.dp) { back() }
                Column(Modifier.weight(1f)) {
                    Head(p?.title ?: watch.status?.title?.title.orEmpty(), size = Size.h4, lines = 2)
                    val line = if (to.isEmpty()) p?.line ?: watch.status?.title?.line else w.startingOn(to)
                    if (!line.isNullOrEmpty()) Small(line, color = Color.White, lines = if (to.isEmpty()) 1 else 2)
                }
                fun open(to: PanelKind) { panel = if (panel == to) null else to; wake() }
                if (p != null) IconBtn("info", w.details, kind = Kind.PLAIN, size = 24.dp) { open(PanelKind.DETAILS) }
                if (p != null) IconBtn("devices", w.devices, kind = Kind.PLAIN, size = 24.dp) { open(PanelKind.DEVICES) }
            }
        }
        // In the middle, where you touch the picture anyway. On a low screen a bit higher, above the subtitles.
        AnimatedVisibility(p != null && error == null && shown && !watch.ended && (panel == null || panel == PanelKind.DETAILS), Modifier.align(Alignment.Center).offset(y = middle), fadeIn(), fadeOut()) {
            Row(horizontalArrangement = Arrangement.spacedBy(28.dp), verticalAlignment = Alignment.CenterVertically) {
                Round("back10", w.back10, 56.dp, 28.dp) { wake(); watch.skip(-10.0) }
                if (state.waiting) Box(Modifier.size(76.dp)) // the spinner is there
                else Round(if (state.playing) "pause" else "play", if (state.playing) w.pause else w.play, 76.dp, 40.dp) { wake(); watch.toggle() }
                Round("on30", w.on30, 56.dp, 28.dp) { wake(); watch.skip(30.0) }
            }
        }
        // Out of the way while you place the subtitles.
        AnimatedVisibility(p != null && error == null && shown && panel != PanelKind.SUBTITLES, Modifier.align(Alignment.BottomStart), fadeIn(), fadeOut()) {
            Column(
                Modifier.fillMaxWidth().background(Brush.verticalGradient(0f to Color.Transparent, .6f to videoShade, 1f to videoShade)).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))
                    .padding(start = 18.dp, end = 18.dp, top = 48.dp, bottom = 10.dp),
                Arrangement.spacedBy(2.dp),
            ) {
                TimeLine(state.position, p?.duration ?: 0.0, state.buffered, true, { held = it; if (!it) wake() }) { watch.seek(it) }
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    fun open(to: PanelKind) { panel = if (panel == to) null else to }
                    p?.next?.let { n -> IconBtn("skip", w.next(n.title), kind = Kind.PLAIN, size = 24.dp) { go(n) } }
                    Box(Modifier.weight(1f))
                    IconBtn("subtitle", w.subtitles, kind = Kind.PLAIN, size = 24.dp) { open(PanelKind.SUBTITLES) }
                    IconBtn("tune", if (watch.stream != null) Strings.Stream.options else w.options, kind = Kind.PLAIN, size = 24.dp) { open(PanelKind.OPTIONS) }
                    IconBtn(if (filled) "fit" else "fill", if (filled) w.whole else w.fill, kind = Kind.PLAIN, size = 24.dp) { wake(); filled = !filled; app.remember(Remembered.FILL, if (filled) "1" else "") }
                }
            }
        }
        val open = panel
        if (open != null && p != null) {
            // A phone that lies down has little height, one that stands up has room below the picture. Either way the subtitles stay in view.
            val place = when {
                height <= 480.dp -> Modifier.align(Alignment.TopEnd).windowInsetsPadding(WindowInsets.safeDrawing).padding(top = 8.dp, end = 18.dp, bottom = 8.dp).width(minOf(300.dp, width * .46f)).heightIn(max = height - 16.dp).clip(rounded).background(panelColour).border(1.dp, panelLine, rounded)
                width <= 760.dp -> Modifier.align(Alignment.BottomStart).fillMaxWidth().heightIn(max = height * .37f).background(panelColour).lineTop(panelLine).navigationBarsPadding()
                else -> Modifier.align(Alignment.TopEnd).padding(top = 76.dp, end = 18.dp).width(370.dp).heightIn(max = height - 200.dp).clip(rounded).background(panelColour).border(1.dp, panelLine, rounded)
            }
            val scroll = rememberScrollState()
            val scope = rememberCoroutineScope()
            Column(place.pointerInput(Unit) { detectTapGestures { } }.verticalScroll(scroll).then(if (height <= 480.dp) Modifier.padding(12.dp) else Modifier.padding(start = 16.dp, end = 16.dp, top = 14.dp, bottom = 16.dp))) {
                val close = @Composable { IconBtn("x", Strings.Common.close, kind = Kind.PLAIN) { panel = null } }
                // The tabs of the subtitles stand where another panel has its name, which leaves room for what is under them.
                if (open != PanelKind.SUBTITLES || p.subtitles.isEmpty()) Row(verticalAlignment = Alignment.CenterVertically) {
                    Head(if (open == PanelKind.OPTIONS && watch.stream != null) Strings.Stream.options else open.label, Modifier.weight(1f).semantics { heading() }, Size.h4)
                    close()
                }
                when (open) {
                    PanelKind.SUBTITLES -> Subtitles(p, watch.subtitle, tab, { tab = it }, watch.look, p.delayOf(watch.subtitle), { watch.later(it) }, { watch.restyle(it) }, {
                        SubtitleTools(p, p.subtitles.find { it.index == watch.subtitle }, watch::hold, watch::goOn, watch::changed)
                    }, close) {
                        watch.pick(it)
                        scope.launch { scroll.scrollTo(0) } // the list can be long, and its settings are at the top
                    }
                    PanelKind.OPTIONS -> {
                        watch.stream?.let { TorrentLine(it) { watch.otherTorrent() } }
                        if (p.audioTracks.size > 1) {
                            Part(w.sound)
                            Choices(p.soundChoices, p.audio) { i -> app.remember(Remembered.SOUND, p.audioTracks.find { it.index == i }?.lang.orEmpty()); watch.start(audio = i); panel = null }
                        }
                        if (watch.stream == null || p.qualities.size > 1) {
                            Part(w.quality)
                            Choices(p.qualityChoices, p.quality) { app.remember(Remembered.QUALITY, it); watch.start(quality = it); panel = null }
                        }
                    }
                    PanelKind.DETAILS -> PlaybackDetails(p, listOfNotNull(
                        if (state.width > 0) w.shownAs to "${state.width} × ${state.height}" else null,
                        w.ready to w.ahead((state.buffered - state.position).roundToInt().coerceAtLeast(0)),
                        if (state.shown > 0) w.frames to w.skipped(state.skipped, state.shown + state.skipped) else null,
                    ))
                    PanelKind.DEVICES -> Devices(PlaysAt(play = p.id), watch::onNow, { panel = null }, watch.video::pause, watch::moved)
                }
            }
        }
        val skip = skippable()
        val part = part()
        LaunchedEffect(part?.last, part?.start) { if (part?.last != true && !watch.ended) declined = false; past = null }
        LaunchedEffect(part?.start, state.playing, past) { if (part != null && state.playing && past == null) { delay(SKIP_SHOWS); past = Past.TIME } }
        val corner = Modifier.align(Alignment.BottomEnd).windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)).padding(end = 24.dp, bottom = if (shown && !watch.ended || height > 480.dp) 130.dp else 24.dp)
        val next = p?.next
        SideEffect {
            watch.offers = next != null && (watch.ended || skip?.last == true && !declined)
            watch.onNext = ::go
            watch.onStay = { if (watch.ended) back() else declined = true }
        }
        if (next != null && (watch.ended || skip?.last == true && !declined)) {
            // One size, whatever the title, that only grows with the phone's own text size.
            val box = with(LocalDensity.current) { DpSize(240.sp.toDp(), 132.sp.toDp()) }
            UpNext(next, watch.ended || state.playing, if (watch.ended) w.stop else w.notNow, corner.size(box), { go(next) }) { if (watch.ended) back() else declined = true }
        } else if (skip != null && !skip.last && (past == null || past == Past.TIME && shown)) Btn(skip.label, corner.clip(rounded).background(panelColour), icon = "skip") { watch.seek(skip.end) }
    }
}

/** A round button on the picture itself. */
@Composable
private fun Round(icon: String, label: String, size: Dp, iconSize: Dp, onTap: () -> Unit) =
    Box(Modifier.size(size).clip(CircleShape).background(Color.Black.copy(alpha = .5f)).tap(label = label, onTap = onTap), Alignment.Center) { Icon(icon, iconSize, color = Color.White) }

/** How bright or loud it is now, while you swipe. */
@Composable
private fun SwipeLevel(what: Swipe, level: Float, modifier: Modifier) = Row(
    modifier.clip(rounded).background(videoShade).padding(horizontal = 16.dp, vertical = 10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
) {
    Icon(if (what == Swipe.VOLUME && level == 0f) "mute" else what.icon, 22.dp)
    Box(Modifier.width(130.dp).height(5.dp).clip(rounded).background(Color.White.copy(alpha = .25f))) { Box(Modifier.fillMaxHeight().fillMaxWidth(level).background(Color.White)) }
    Txt("${(level * 100).roundToInt()}%", Modifier.width(44.dp).semantics { contentDescription = "${what.label} ${(level * 100).roundToInt()}%" }, Size.t2, FontWeight.SemiBold, align = TextAlign.End)
}

/** Starts the next episode by itself after a few seconds. It waits while the video is paused: not [counting]. */
@Composable
private fun UpNext(next: PlayNext, counting: Boolean, stay: String, modifier: Modifier, onGo: () -> Unit, onStay: () -> Unit) {
    var left by remember { mutableStateOf(10) }
    LaunchedEffect(counting) { if (counting) { while (left > 1) { delay(1000); left-- }; delay(1000); onGo() } }
    Column(modifier.clip(rounded).background(panelColour).border(1.dp, panelLine, rounded).pointerInput(Unit) { detectTapGestures { } }.padding(14.dp)) {
        Small(w.nextIn(left), color = Color.White)
        Head(next.title, Modifier.padding(top = 4.dp), Size.h4, lines = 1)
        Box(Modifier.weight(1f))
        // Equally wide, so they end where the texts begin and where the prompt ends.
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Btn(w.playNow, Modifier.weight(1f), kind = Kind.SOLID, small = true, padding = 4.dp, onTap = onGo)
            Btn(stay, Modifier.weight(1f), small = true, padding = 4.dp, onTap = onStay)
        }
    }
}

/** A text over the video. It can be dragged up and down. */
@Composable
private fun SubtitleText(text: String, look: SubtitleLook, bars: Bars, width: Dp, height: Dp, lift: Double, onMove: (Double, Boolean) -> Unit) {
    val density = LocalDensity.current
    // On a phone that stands up the picture is small, and so is its text.
    val size = maxOf(11f, minOf(height.value, width.value * .5625f) * .048f * look.size / 100)
    val font = look.letters
    val full = with(density) { height.toPx() }
    var tall by remember { mutableStateOf(0) }
    val part = tall / full * 100.0
    val at = look.place(part, bars)
    val drawn = remember(text) {
        buildAnnotatedString {
            cueParts(text).forEach { c ->
                withStyle(SpanStyle(fontWeight = if (c.bold) FontWeight.Bold else null, fontStyle = if (c.italic) FontStyle.Italic else null, textDecoration = if (c.underline) TextDecoration.Underline else null)) { append(c.text) }
            }
        }
    }
    val from by rememberUpdatedState(at)
    val move by rememberUpdatedState(onMove)
    Box(Modifier.fillMaxSize().padding(horizontal = width * .04f), Alignment.BottomCenter) {
        val px = with(density) { (size * font.scale).dp.toPx() }
        val style = TextStyle(Color(look.ink.colour), with(density) { px.toSp() }, FontWeight.SemiBold, fontFamily = LocalFonts.current.of(font), lineHeight = 1.25.em, textAlign = TextAlign.Center)
        val edge = look.edge.width
        val falls = look.falls.takeIf { it.dark > 0 }
        // The blur of the web app is a bit wider than Android's for the same number.
        val shadow = falls?.let { Shadow(Color.Black.copy(alpha = it.dark), Offset(it.x * px, it.y * px), it.blur * px * .87f) }
        Box(
            Modifier.offset(y = -(height * (maxOf(at, lift) / 100).toFloat())).onSizeChanged { tall = it.height }.pointerInput(Unit) {
                var y = 0f
                var start = 0.0
                fun to() = start - y / full * 100
                detectVerticalDragGestures({ y = 0f; start = from }, { move(to(), true) }, { move(to(), true) }) { change, by -> change.consume(); y += by; move(to(), false) }
            }.then(if (look.behind.dark > 0) with(density) { Modifier.background(Color.Black.copy(alpha = look.behind.dark), RoundedCornerShape((px * .12f).toDp())).padding((px * .45f).toDp(), (px * .12f).toDp(), (px * .45f).toDp(), (px * .16f).toDp()) } else Modifier),
        ) {
            // The black edge under the letters, which has the shadow.
            if (edge > 0) BasicText(drawn, style = style.copy(color = Color.Black, drawStyle = Stroke(px * edge * 2, join = StrokeJoin.Round), shadow = shadow))
            BasicText(drawn, style = if (edge > 0) style else style.copy(shadow = shadow))
        }
    }
}
