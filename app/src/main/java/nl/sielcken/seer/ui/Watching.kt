package nl.sielcken.seer.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitHorizontalTouchSlopOrCancellation
import androidx.compose.foundation.gestures.horizontalDrag
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TimeSource
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.datetime.minus
import kotlinx.datetime.plus
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.Cast
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.Continuing
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Playback
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.SubtitleLook
import nl.sielcken.seer.core.model.SubtitleOption
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.at
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.clock
import nl.sielcken.seer.core.model.delayText
import nl.sielcken.seer.core.model.heading
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.isPaused
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.lessDelay
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.moreDelay
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.quality
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.with

private val w = Strings.Play

/** The TVs there are, and what is on them and on the other phones and browsers of this person. */
@Composable
fun tvs(): CastState {
    val app = LocalApp.current
    var busy by remember { mutableStateOf(false) }
    val heard = fetch<CastState>(app.castPath, if (busy) 2_000 else 15_000).data
    val state = heard ?: CastState()
    LaunchedEffect(heard, app.player.tv) { heard?.let(app.playing::heard) }
    val nearby by app.platform.tvs.nearby
    LaunchedEffect(state.app) { app.platform.tvs.player = state.app }
    LaunchedEffect(state.casts.isEmpty()) { busy = state.casts.isNotEmpty() }
    return if (app.can(Permission.CAST)) state.copy(devices = state.with(nearby)) else state
}

/** Where to ask what plays elsewhere: not on this phone itself. */
internal val App.castPath get() = if (can(Permission.CAST) || can(Permission.WATCH)) "/cast?self=${mover.id}" else null

/** The languages and the quality somebody chose last are for the next title too. */
internal enum class Remembered { SOUND, SUBTITLES, QUALITY, FILL }

internal fun App.remember(what: Remembered, value: String) = platform.write("play ${what.name}", value)
internal fun App.remembered(what: Remembered) = platform.read("play ${what.name}")

/** Marks a title, a season or an episode. */
suspend fun App.markWatched(mediaId: Long, watched: Boolean, season: Int? = null, episode: Int? = null) {
    client.put("/play/watched", buildJsonObject { put("mediaId", mediaId); put("watched", watched); if (season != null) put("season", season); if (episode != null) put("episode", episode) })
}

/** The same for a title that is streamed: on to its next episode, or out of [ContinueWatching]. */
private suspend fun App.markStreamed(type: String, tmdbId: Long, watched: Boolean) {
    client.put("/play/watched", buildJsonObject { put("type", type); put("tmdbId", tmdbId); put("watched", watched) })
}

/** How far you are, as a thin line. */
@Composable
fun WatchedPart(part: Double, modifier: Modifier = Modifier, height: Dp = 4.dp) = Box(modifier.fillMaxWidth().height(height).clip(rounded).background(colours.track)) {
    Box(Modifier.fillMaxHeight().fillMaxWidth(part.toFloat().coerceIn(0f, 1f)).background(colours.blue))
}

/** What you were watching, to go on with. */
@Composable
fun ContinueWatching(list: List<Continuing>) {
    val app = LocalApp.current
    fun mark(x: Continuing, watched: Boolean) = app.launch { if (x.streamed) app.markStreamed(x.type, x.tmdbId, watched) else if (x.type == MOVIE) app.markWatched(x.mediaId, watched) else app.markWatched(x.mediaId, watched, x.season, x.episode) }
    fun stream(x: Continuing, begin: String?, at: Double? = null) = app.stream(x.type, x.tmdbId, x.mediaId, x.title, x.season, x.episode, at, begin)
    fun goOn(x: Continuing, at: Double? = null) { if (x.streamed) stream(x, x.stream.ifEmpty { null }, at) else app.play(x.mediaId, x.season, x.episode, at) }
    Column(Modifier.padding(bottom = 26.dp), Arrangement.spacedBy(14.dp)) {
        Row(Modifier.fillMaxWidth().heightIn(min = 44.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            SectionTitle(w.goOn, Modifier.weight(1f))
            PlayerBtn()
        }
        Scroller("continue", list, 232.dp) { x ->
            LoadAhead(x.route)
            Column {
                Box(
                    Modifier.fillMaxWidth().aspectRatio(16 / 9f).clip(rounded).background(colours.sunk)
                        .tap(label = "${if (x.position > 0) w.resume else w.play} ${x.title} ${x.line}") { goOn(x) },
                    Alignment.Center,
                ) {
                    Picture(tmdbPicture(x.backdrop.ifEmpty { x.poster }, "w500"), Modifier.fillMaxSize())
                    Box(Modifier.size(52.dp).clip(rounded).background(videoShade), Alignment.Center) { Icon("play", 26.dp, color = Color.White) }
                    if (x.position > 0) Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(6.dp).background(colours.track)) {
                        Box(Modifier.fillMaxHeight().fillMaxWidth(x.part.toFloat().coerceIn(0f, 1f)).background(colours.blue))
                    }
                }
                Row(Modifier.padding(top = 8.dp), Arrangement.spacedBy(4.dp)) {
                    Column(Modifier.weight(1f).tap { app.go(x.route) }) {
                        Strong(x.title, lines = 1)
                        Small(x.about, lines = 1)
                    }
                    MenuBtn(Strings.Common.moreFor(x.title), listOf(
                        if (x.position > 0) MenuItem(w.fromStart, "play") { goOn(x, 0.0) } else null,
                        if (x.stream.isNotEmpty()) MenuItem(Strings.Stream.another, "list") { stream(x, null) } else null,
                        MenuItem(w.markSeen, "check") { mark(x, true) },
                        if (x.type == MOVIE || x.streamed) MenuItem(w.forget, "x") { mark(x, false) } else null,
                    ), small = true)
                }
            }
        }
    }
}

// ------------------------------------------------------------ parts the player and the remote share

/** A list to pick one from, in the sheet or panel it is in. */
@Composable
fun <T> Choices(options: List<Triple<T, String, String?>>, value: T?, onPick: (T) -> Unit) = Column {
    options.forEach { (key, label, hint) ->
        Row(
            Modifier.fillMaxWidth().heightIn(min = Size.c2).tap(role = Role.RadioButton) { onPick(key) }.semantics { selected = key == value }.padding(horizontal = 4.dp, vertical = 8.dp),
            Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
        ) {
            if (key == value) Icon("check") else Box(Modifier.size(18.dp))
            Column(Modifier.weight(1f)) {
                Strong(label)
                if (!hint.isNullOrEmpty()) Small(hint)
            }
        }
    }
}

/** The tabs of the subtitles. */
enum class SubtitleTab(val label: String) { CHOOSE(w.choose), ADJUST(w.adjust), LOOKS(w.looks) }

/**
 * The choice of a subtitle and, beside it, how it looks: a file can have so many that nobody finds what is above or below
 * them. [tools] are the buttons to download one and to take out its tags, and [close] is a button beside the tabs.
 */
@Composable
fun Subtitles(p: Playback, value: Int, tab: SubtitleTab, onTab: (SubtitleTab) -> Unit, look: SubtitleLook, delay: Double, onDelay: (Double) -> Unit, onLook: (SubtitleLook) -> Unit, tools: @Composable () -> Unit, close: (@Composable () -> Unit)? = null, onPick: (Int) -> Unit) {
    if (p.subtitles.isEmpty()) { Txt(w.noSubtitles, color = colours.muted); tools(); return }
    Row(Modifier.fillMaxWidth().padding(top = if (close == null) 6.dp else 0.dp, bottom = if (close == null) 8.dp else 4.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        Seg(SubtitleTab.entries.map { it to it.label }, tab, Modifier.weight(1f), fill = true) { onTab(it) }
        close?.invoke()
    }
    if (tab == SubtitleTab.CHOOSE) { tools(); Choices(p.subtitleChoices, value, onPick) }
    else if (value >= 0 && !p.isText(value)) Txt(w.noLooks, color = colours.muted)
    else if (tab == SubtitleTab.ADJUST) SubtitleAdjust(look, if (value < 0) null else delay, onDelay, onLook)
    else SubtitleStyle(look, onLook)
}

/** The size and the place of subtitles, and the delay of the one that is on. The look is apart: together they don't fit on a phone that lies down. */
@Composable
private fun SubtitleAdjust(look: SubtitleLook, delay: Double?, onDelay: (Double) -> Unit, onChange: (SubtitleLook) -> Unit) = Column(Modifier.fillMaxWidth()) {
    Stepper(w.size, "${look.size}%", "minus" to w.smaller, "plus" to w.bigger, { onChange(look.smaller()) }) { onChange(look.bigger()) }
    Stepper(w.height, "${look.position}%", "down" to w.lower, "up" to w.higher, { onChange(look.lower()) }) { onChange(look.higher()) }
    if (delay == null) Row(Modifier.fillMaxWidth().heightIn(min = 40.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        Strong(w.delay, Modifier.weight(1f))
        Small(w.delayOff)
    } else Stepper(w.delay, delayText(delay), "minus" to w.earlier, "plus" to w.later, { onDelay(lessDelay(delay)) }) { onDelay(moreDelay(delay)) }
    Usual { onChange(look.copy(size = SubtitleLook().size, position = SubtitleLook().position)); if (delay != null && delay != 0.0) onDelay(0.0) }
}

/** The font, the colour and the rest of how subtitles look. */
@Composable
private fun SubtitleStyle(look: SubtitleLook, onChange: (SubtitleLook) -> Unit) = Column(Modifier.fillMaxWidth()) {
    SubtitleOption.entries.forEach { o ->
        Stepper(o.label, o.of(look).label, "left" to w.optionBefore(o.label), "right" to w.optionAfter(o.label), { onChange(o.step(look, -1)) }) { onChange(o.step(look, 1)) }
    }
    Usual { onChange(SubtitleLook(size = look.size, position = look.position)) }
}

@Composable
private fun Usual(onTap: () -> Unit) = LinkBtn(w.usual, color = LocalInk.current, size = Size.t2, onTap = onTap)

@Composable
private fun Stepper(label: String, value: String, less: Pair<String, String>, more: Pair<String, String>, onLess: () -> Unit, onMore: () -> Unit) =
    Row(Modifier.fillMaxWidth().heightIn(min = 40.dp), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
        Strong(label, Modifier.weight(1f))
        StepBtn(less, onLess)
        Txt(value, Modifier.widthIn(min = 84.dp), weight = FontWeight.SemiBold, align = TextAlign.Center)
        StepBtn(more, onMore)
    }

/** Without an edge and lower than other buttons, so that all lines fit. */
@Composable
private fun StepBtn(what: Pair<String, String>, onTap: () -> Unit) =
    BtnBox(Modifier.width(44.dp), Kind.PLAIN, height = Size.c1, padding = 0.dp, label = what.second, onTap = onTap) { Icon(what.first, 18.dp) }

/** What is in the file, what is sent and why that differs. [more] is about this screen alone. */
@Composable
fun PlaybackDetails(p: Playback, more: List<Pair<String, String>> = emptyList()) = Column {
    Txt(p.howSent, Modifier.padding(bottom = 8.dp))
    (p.detailRows + more.map { Triple(it.first, it.second, "") }).forEach { (name, text, becomes) ->
        Row(Modifier.padding(vertical = 5.dp), Arrangement.spacedBy(12.dp)) {
            Txt(name, Modifier.width(78.dp), Size.t2, FontWeight.SemiBold)
            Column(Modifier.weight(1f)) {
                Txt(text, size = Size.t2)
                if (becomes.isNotEmpty()) Txt(w.becomes(becomes), size = Size.t2, weight = FontWeight.SemiBold)
            }
        }
    }
}

/** A line to drag along, of 0 to 1. [ready] is how much of it is there already. */
@Composable
fun Slide(value: Float, label: String, modifier: Modifier = Modifier, ready: Float = 0f, done: Color = colours.blue, rest: Color = colours.line, readyColour: Color = rest, knob: Dp = 8.5.dp, knobColour: Color = done, enabled: Boolean = true, onHold: (Float) -> Unit, onDone: (Float) -> Unit) {
    val hold by rememberUpdatedState(onHold)
    val finish by rememberUpdatedState(onDone)
    Canvas(
        modifier.height(Size.c1).alpha(if (enabled) 1f else .45f).pointerInput(enabled) {
            if (!enabled) return@pointerInput
            awaitEachGesture {
                val edge = knob.toPx()
                fun at(x: Float) = ((x - edge) / (size.width - 2 * edge)).coerceIn(0f, 1f)
                val first = awaitFirstDown()
                var last = at(first.position.x)
                hold(last)
                while (true) {
                    val change = awaitPointerEvent().changes.firstOrNull { it.id == first.id } ?: break
                    if (!change.pressed) break
                    change.consume()
                    last = at(change.position.x)
                    hold(last)
                }
                finish(last)
            }
        }.semantics {
            contentDescription = label
            progressBarRangeInfo = ProgressBarRangeInfo(value, 0f..1f)
            if (enabled) setProgress { finish(it.coerceIn(0f, 1f)); true } else disabled()
        },
    ) {
        val edge = knob.toPx()
        val thick = 5.dp.toPx()
        val y = size.height / 2
        val x = edge + (size.width - 2 * edge) * value.coerceIn(0f, 1f)
        fun line(from: Float, to: Float, color: Color) { if (to > from) drawLine(color, Offset(from, y), Offset(to, y), thick, StrokeCap.Round) }
        line(thick / 2, size.width - thick / 2, rest)
        line(x, size.width * ready.coerceIn(0f, 1f) - thick / 2, readyColour)
        line(thick / 2, x, done)
        drawCircle(knobColour, edge, Offset(x, y))
    }
}

/** What a handle of [RangeSlide] is called, and what it says where it stands. */
class Handle(val label: String, val says: String)

/**
 * A line with two handles, on places of 0 to [last]. The handle nearest to the finger moves, once it goes sideways or is
 * lifted, so scrolling the page past it changes nothing. [onMove] gets the place and whether it is the right handle.
 */
@Composable
fun RangeSlide(from: Int, to: Int, last: Int, least: Handle, most: Handle, onMove: (Int, Boolean) -> Unit) {
    val c = colours
    val knob = 26.dp
    val move by rememberUpdatedState(onMove)
    val middle by rememberUpdatedState((from + to) / 2f)
    Box(
        Modifier.fillMaxWidth().height(Size.c2).pointerInput(last) {
            awaitEachGesture {
                val edge = knob.toPx() / 2
                fun at(x: Float) = (x - edge) / (size.width - 2 * edge) * last
                val first = awaitFirstDown()
                val right = at(first.position.x) >= middle
                val drag = awaitHorizontalTouchSlopOrCancellation(first.id) { change, _ -> change.consume() }
                if (drag != null) {
                    move(at(drag.position.x).roundToInt(), right)
                    horizontalDrag(drag.id) { it.consume(); move(at(it.position.x).roundToInt(), right) }
                } else {
                    val end = currentEvent.changes.firstOrNull { it.id == first.id }
                    if (end != null && !end.pressed && !end.isConsumed) move(at(end.position.x).roundToInt(), right)
                }
            }
        }.drawBehind {
            val edge = knob.toPx() / 2
            val thick = 6.dp.toPx()
            fun x(place: Int) = edge + (size.width - 2 * edge) * place / last
            drawLine(c.track, Offset(thick / 2, size.height / 2), Offset(size.width - thick / 2, size.height / 2), thick, StrokeCap.Round)
            drawLine(c.blue, Offset(x(from), size.height / 2), Offset(x(to), size.height / 2), thick)
        },
    ) {
        listOf(least to from, most to to).forEachIndexed { i, (handle, place) ->
            Box(
                Modifier.align(BiasAlignment(2f * place / last - 1, 0f)).size(knob).background(c.ground, CircleShape).padding(2.dp).background(c.blue, CircleShape).semantics {
                    contentDescription = handle.label
                    stateDescription = handle.says
                    progressBarRangeInfo = ProgressBarRangeInfo(place.toFloat(), 0f..last.toFloat(), last - 1)
                    setProgress { move(it.roundToInt(), i == 1); true }
                },
            )
        }
    }
}

/** The time line: where it is, the line, and how long it takes. */
@Composable
fun TimeLine(position: Double, duration: Double, buffered: Double = 0.0, onVideo: Boolean = false, onHold: (Boolean) -> Unit = {}, onSeek: (Double) -> Unit) {
    var held by remember { mutableStateOf<Float?>(null) }
    val all = duration.coerceAtLeast(1.0)
    val at = held ?: (position / all).toFloat()
    Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Txt(clock(at * all), size = Size.t2, weight = FontWeight.SemiBold)
        val white = Color.White
        Slide(
            at, w.position, Modifier.weight(1f), (buffered / all).toFloat(), if (onVideo) white else colours.blue, if (onVideo) white.copy(alpha = .25f) else colours.line, if (onVideo) white.copy(alpha = .5f) else colours.line,
            onHold = { held = it; onHold(true) },
        ) { held = null; onHold(false); onSeek(it * all) }
        Txt(clock(duration), size = Size.t2, weight = FontWeight.SemiBold)
    }
}

// ------------------------------------------------------------ on a TV

/** What can be done with a TV, phone or browser that plays. */
private class Control(val app: App, val cast: Cast, val now: Double) {
    private val tv = cast.device.id
    fun press(action: String, body: JsonObject = JsonObject(emptyMap())) = app.launch { app.client.post("/cast/$tv/$action", body) }
    fun toggle() = press(if (cast.isPaused) "play" else "pause")
    fun seek(position: Double) = press("seek", buildJsonObject { put("position", position.coerceAtLeast(0.0)) })
}

/** Counts on between two answers of the server. */
@Composable
private fun counting(cast: Cast): Double {
    var now by remember(cast) { mutableStateOf(cast.position) }
    LaunchedEffect(cast) {
        if (cast.state != "playing") return@LaunchedEffect
        val since = TimeSource.Monotonic.markNow()
        while (true) { delay(500); now = cast.position + since.elapsedNow().inWholeMilliseconds / 1000.0 }
    }
    val all = cast.play?.duration ?: 0.0
    return if (all > 0) minOf(now, all) else now
}

/** A bar for each device that plays something, on every page. */
@Composable
fun CastBars() = Column { tvs().steered(LocalApp.current.player.tv).forEach { cast -> key(cast.device.id) { CastBar(cast) } } }

@Composable
private fun CastBar(cast: Cast) {
    val app = LocalApp.current
    val c = colours
    val p = cast.play
    val now = counting(cast)
    val control = Control(app, cast, now)
    Ink(c.sideText) {
        Box(Modifier.fillMaxWidth().background(c.side).lineTop(c.sideLine)) {
            Row(Modifier.fillMaxWidth().heightIn(min = 66.dp).padding(start = 6.dp, end = 8.dp, top = 4.dp, bottom = 4.dp), Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
                Row(
                    Modifier.weight(1f).tap(label = w.remoteOf(cast.device.name)) { app.remote(cast.device.id) }.padding(horizontal = 6.dp, vertical = 4.dp),
                    Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
                ) {
                    if (!p?.poster.isNullOrEmpty()) Thumb(p.poster, width = 34.dp) else Icon("cast", 24.dp)
                    Column(Modifier.weight(1f)) {
                        Strong(p?.name ?: cast.device.name, lines = 1, leading = 1.35f)
                        Small(cast.stateText, color = if (cast.error.isEmpty()) c.sideMuted else c.yellow, lines = if (cast.error.isEmpty()) 1 else 3)
                    }
                }
                if (cast.isReady) IconBtn(if (cast.isPaused) "play" else "pause", if (cast.isPaused) w.play else w.pause, kind = Kind.PLAIN, size = 24.dp) { control.toggle() }
                IconBtn(if (cast.error.isEmpty()) "stop" else "x", w.stop, kind = Kind.PLAIN, size = 22.dp) { control.press("stop") }
            }
            if (p != null && p.duration > 0) Box(Modifier.fillMaxWidth((now / p.duration).toFloat().coerceIn(0f, 1f)).height(3.dp).background(c.track))
        }
    }
}

/** The whole remote of a TV, phone or browser. It closes when that stops. */
internal fun App.remote(tv: String, onClosed: () -> Unit = {}) = show(onClosed = onClosed) { sheet ->
    val state = tvs()
    val cast = state.casts.find { it.device.id == tv }
    LaunchedEffect(cast == null) { if (cast == null) { delay(500); sheet.close() } }
    if (cast != null) Remote(sheet, cast)
}

/** What is behind the row under the remote. */
private enum class RemotePart { SUBTITLES, QUALITY, DEVICES, DETAILS }

/** The remote is play and volume. The rest is behind the row under them, on a screen of its own. */
@Composable
private fun Remote(sheet: Sheet, cast: Cast) {
    val app = LocalApp.current
    val p = cast.play
    val now = counting(cast)
    val control = Control(app, cast, now)
    var part by remember { mutableStateOf<RemotePart?>(null) }
    var look by remember(p?.id) { mutableStateOf(p?.style ?: SubtitleLook()) }
    var delayed by remember(p?.id, p?.subtitle) { mutableStateOf<Double?>(null) } // until the TV has it
    var tab by remember { mutableStateOf(SubtitleTab.CHOOSE) }
    // Pressing a button a few times is one change for the TV.
    LaunchedEffect(look) { if (p != null && look != p.style) { delay(300); control.press("style", buildJsonObject { put("style", SeerJson.encodeToJsonElement(look)) }) } }
    LaunchedEffect(delayed) {
        val to = delayed
        if (p != null && to != null) { delay(300); control.press("delay", buildJsonObject { put("subtitle", p.subtitle); put("delay", to) }) }
    }
    if (!cast.isReady || p == null) {
        SheetFrame(sheet, p?.title ?: cast.device.name, p?.line) {
            if (cast.error.isNotEmpty()) ErrorBox(cast.error)
            else Txt(if (cast.allow) w.allowHint(cast.device.name) else w.startingNow, color = colours.muted)
        }
        return
    }
    val both = p.audioTracks.size > 1 // sound beside the quality
    val open = part
    if (open == null) {
        val to = app.mover.goesTo(PlaysAt(tv = cast.device.id))
        SheetFrame(sheet, p.title, p.line, under = {
            Row(Modifier.padding(top = 4.dp), Arrangement.spacedBy(6.dp), Alignment.CenterVertically) { Icon("casting", 16.dp, color = colours.muted); Small(if (to.isNotEmpty()) "${cast.device.name}. ${w.startsThere(to)}…" else if (cast.counting) cast.device.name else "${cast.device.name} · ${w.endsAt(app.format.clock(app.format.now() + (p.duration - now).seconds))}") }
        }, onTitle = p.route.takeIf { it.isNotEmpty() }?.let { w.goTo(p.title) to { sheet.close(); app.go(it) } }) {
            if (cast.error.isNotEmpty()) ErrorBox(cast.error)
            RemoteControls(sheet, cast, p, control)
            Row(Modifier.fillMaxWidth().padding(top = 16.dp).lineTop(colours.line).padding(top = 6.dp)) {
                Ink(colours.muted) {
                    if (p.subtitles.isNotEmpty() || (if (p.stream.isEmpty()) p.file != 0L && app.can(Permission.LIBRARY) else app.can(Permission.STREAM))) MoreBtn("subtitle", w.subtitles) { part = RemotePart.SUBTITLES }
                    MoreBtn("tune", if (p.stream.isEmpty()) w.quality else Strings.Stream.torrent) { part = RemotePart.QUALITY }
                    MoreBtn("devices", w.devices) { part = RemotePart.DEVICES }
                    MoreBtn("info", Strings.Common.details) { part = RemotePart.DETAILS }
                }
            }
        }
        return
    }
    val back = { part = null }
    app.platform.Back(app.sheets.lastOrNull() === sheet, back)
    val title = when (open) { RemotePart.SUBTITLES -> w.subtitles; RemotePart.QUALITY -> if (p.stream.isNotEmpty()) Strings.Stream.options else if (both) w.options else w.quality; RemotePart.DEVICES -> w.devices; RemotePart.DETAILS -> w.details }
    key(open) {
        SheetFrame(sheet, title, back = back) {
            when (open) {
                RemotePart.SUBTITLES -> Subtitles(p, p.subtitle, tab, { tab = it }, look, delayed ?: p.delayOf(p.subtitle), { delayed = it }, { look = it }, {
                    SubtitleTools(p, p.subtitles.find { it.index == p.subtitle }) { key, same -> control.press("subtitles", buildJsonObject { put("key", key); put("same", same) }) }
                }) { i ->
                    app.remember(Remembered.SUBTITLES, p.subtitles.find { it.index == i }?.lang.orEmpty())
                    control.press("tracks", buildJsonObject { put("subtitle", i) })
                }
                RemotePart.QUALITY -> {
                    if (p.stream.isNotEmpty()) TorrentLine(p.stream, if (!app.session.streams || !app.can(Permission.STREAM)) null else ({ status ->
                        status?.title?.let { app.anotherOn(cast.device.id, p.stream, it, back) }
                    }))
                    if (both) {
                        Part(w.sound)
                        Choices(p.soundChoices, p.audio) { control.press("tracks", buildJsonObject { put("audio", it) }) }
                    }
                    val sizes = p.stream.isEmpty() || p.qualities.size > 1 // a stream may only have what it is
                    if (sizes && (both || p.stream.isNotEmpty())) Part(w.quality)
                    if (sizes) Choices(p.qualityChoices, p.quality) { control.press("tracks", buildJsonObject { put("quality", it) }) }
                }
                RemotePart.DEVICES -> {
                    Devices(PlaysAt(tv = cast.device.id), onPick = back)
                    if (app.player.tv?.name == cast.device.name) Disconnect(sheet::close)
                }
                RemotePart.DETAILS -> PlaybackDetails(p, listOf(w.startedBy to cast.user))
            }
        }
    }
}

@Composable
private fun RemoteControls(sheet: Sheet, cast: Cast, p: Playback, control: Control) {
    val now = control.now
    // As high with a button as without one, so nothing moves when the intro is over.
    if (p.skips.isNotEmpty() || cast.counting) Row(Modifier.fillMaxWidth().heightIn(min = Size.c2), Arrangement.spacedBy(8.dp, Alignment.End), Alignment.CenterVertically) {
        if (cast.counting) Btn(w.notNow) { control.press("stay") }
        p.skipAt(now)?.let { skip ->
            Btn(if (skip.last) w.nextEpisode else skip.label, kind = Kind.SOLID, icon = "skip") { if (skip.last) control.press("next") else control.seek(skip.end) }
        }
    }
    TimeLine(now, p.duration) { control.seek(it) }
    Row(Modifier.fillMaxWidth().padding(top = 12.dp, bottom = 14.dp), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        RoundBtn("stop", w.stop, 32.dp) { sheet.close(); control.press("stop") }
        RoundBtn("back10", w.back10, 34.dp) { control.seek(now - 10) }
        RoundBtn(if (cast.isPaused) "play" else "pause", if (cast.isPaused) w.play else w.pause, 40.dp, 84.dp, Kind.PRIMARY) { control.toggle() }
        RoundBtn("on30", w.on30, 34.dp) { control.seek(now + 30) }
        val next = p.next
        // Also without a next one, so Stop has something opposite it and the row is even.
        RoundBtn("skip", if (next == null) w.noNext else w.next(next.title), 32.dp, enabled = next != null) { control.press("next") }
    }
    TVVolume(cast, control)
}

@Composable
private fun TVVolume(cast: Cast, control: Control) {
    var volume by remember { mutableStateOf<Float?>(null) } // until the TV has it
    val fixed = cast.fixedVolume // then it is still there, with why it does nothing
    val loud = volume.takeUnless { fixed } ?: cast.volume.toFloat()
    fun sound(to: Float) { volume = (to * 100).roundToInt().coerceIn(0, 100) / 100f }
    LaunchedEffect(volume) {
        val to = volume ?: return@LaunchedEffect
        delay(300)
        control.press("volume", buildJsonObject { put("volume", (to * 100).roundToInt() / 100.0) })
        delay(2_000) // the next answer of the server has it
        volume = null
    }
    Row(Modifier.fillMaxWidth(), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        BtnBox(kind = Kind.PLAIN, enabled = !fixed, padding = 0.dp, label = if (cast.muted) w.soundOn else w.soundOff, onTap = { control.press("mute", buildJsonObject { put("muted", !cast.muted) }) }) {
            Icon(if (cast.muted) "mute" else "volume", 20.dp)
            Strong(w.volume, Modifier.padding(end = 8.dp))
        }
        if (!fixed) Strong("${(loud * 100).roundToInt()}%")
    }
    Row(Modifier.fillMaxWidth().clip(rounded).background(colours.card), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
        RoundBtn("minus", w.quieter, 26.dp, enabled = !fixed) { sound(loud - .02f) }
        Slide(loud, w.volume, Modifier.weight(1f), enabled = !fixed, onHold = ::sound, onDone = ::sound)
        RoundBtn("plus", w.louder, 26.dp, enabled = !fixed) { sound(loud + .02f) }
    }
    if (fixed) Small(w.volumeFixed, Modifier.padding(top = 8.dp))
}

@Composable
private fun RoundBtn(icon: String, label: String, size: Dp, box: Dp = 60.dp, kind: Kind = Kind.PLAIN, enabled: Boolean = true, onTap: () -> Unit) =
    BtnBox(Modifier.width(box), kind, enabled, height = box, padding = 0.dp, label = label, onTap = onTap) { Icon(icon, size) }

/** One of the row under the remote. */
@Composable
private fun RowScope.MoreBtn(icon: String, word: String, onTap: () -> Unit) =
    BtnBox(Modifier.weight(1f), Kind.PLAIN, height = 60.dp, padding = 2.dp, label = word, onTap = onTap) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(icon, 22.dp)
            Txt(word, size = Size.t1, weight = FontWeight.SemiBold, leading = 1.2f, lines = 1)
        }
    }

/** The name of a part of a panel. */
@Composable
internal fun Part(text: String) = Head(text, Modifier.padding(top = 18.dp, bottom = 6.dp).semantics { heading() }, Size.h4)
