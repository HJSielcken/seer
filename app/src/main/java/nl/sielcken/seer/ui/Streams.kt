package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlin.time.TimeSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Episode
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SeasonSummary
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.StreamOffer
import nl.sielcken.seer.core.model.StreamSearch
import nl.sielcken.seer.core.model.StreamSort
import nl.sielcken.seer.core.model.StreamStatus
import nl.sielcken.seer.core.model.StreamTitle
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.episodeCode
import nl.sielcken.seer.core.model.isStreamable
import nl.sielcken.seer.core.model.seasonName

private val w = Strings.Stream
private val r = Strings.Releases

/** The id for a TV that only this phone finds: seer doesn't know what it plays (`AnyCast` in `internal/play`). */
private const val ANY_TV = "chrome"

/**
 * Watching a torrent while it comes in, without a download (`internal/stream`). You choose one in a sheet, and from then on it
 * plays as anything else, on any device. The same as `web/src/streams.jsx`.
 */
@Stable
class Streams(private val app: App) {
    /** Whether somebody may, and the server does. */
    val can get() = app.session.streams && app.can(Permission.STREAM) && (app.can(Permission.WATCH) || app.can(Permission.CAST))

    /** What the page of a title should choose another torrent for, and from which second to go on. */
    internal var asked by mutableStateOf<Pair<StreamTitle, Double?>?>(null)
        private set
    internal var from = "" // the page behind the player, when it is that of a title

    /** Gives the page of a title what is [asked] of it, once. */
    internal fun take(type: String, tmdbId: Long) = asked?.takeIf { it.first.type == type && it.first.tmdbId == tmdbId }?.also { asked = null }

    /** Leaves the player for the choice of a torrent. */
    internal fun another(title: StreamTitle?, at: Double?) {
        asked = title?.let { it to at }
        if (title == null || app.pages.getOrNull(app.pages.size - 2)?.route == from) app.back() else app.replace("/tmdb/${title.type}/${title.tmdbId}")
    }

    /** Ends one that nobody watches. */
    internal fun drop(id: String) { app.scope.launch { runCatching { app.client.quiet("DELETE", "/streams/$id", JsonObject(emptyMap())) } } }

    internal suspend fun open(release: String, instead: String? = null) =
        app.client.quiet("POST", "/streams", buildJsonObject { put("id", release); instead?.let { put("instead", it) } }).jsonObject.getValue("id").jsonPrimitive.content

    /** Asks how a stream does until it can play, and [tells] it meanwhile. */
    internal suspend fun untilReady(id: String, tells: (StreamStatus) -> Unit) {
        var since = TimeSource.Monotonic.markNow()
        while (true) {
            try {
                val now = app.client.get<StreamStatus>("/streams/$id")
                since = TimeSource.Monotonic.markNow()
                if (now.isFailed) throw ApiError(0, now.error)
                tells(now)
                if (now.isReady) return
            } catch (e: Unreachable) { if (since.elapsedNow().inWholeSeconds > 30) throw e } // the network can be away for a moment
            delay(1_000)
        }
    }
}

// ------------------------------------------------------------ one that starts

/** What you see until there is enough of it. */
@Composable
internal fun StreamStarts(status: StreamStatus?, modifier: Modifier = Modifier, onOther: () -> Unit) =
    Column(modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 40.dp), Arrangement.spacedBy(10.dp), Alignment.CenterHorizontally) {
        Spinner(Modifier.padding(bottom = 16.dp))
        Strong(w.starting)
        Small(status?.startText ?: w.finding, color = LocalInk.current)
        if (status?.late == true) Txt(w.late, size = Size.t2, align = TextAlign.Center)
        Btn(w.another, Modifier.padding(top = 10.dp), onTap = onOther)
    }

/** In the options of the player and on the remote: how the torrent does, and another one. */
@Composable
internal fun TorrentLine(id: String, onOther: ((StreamStatus?) -> Unit)?) {
    val app = LocalApp.current
    var status by remember { mutableStateOf<StreamStatus?>(null) }
    LaunchedEffect(id) {
        while (true) {
            try { status = app.client.get<StreamStatus>("/streams/$id") } catch (e: CancellationException) { throw e } catch (e: Exception) { /* the next time */ }
            delay(2_000)
        }
    }
    Row(Modifier.fillMaxWidth().padding(top = 4.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Txt(status?.release.orEmpty())
            Small(status?.playText.orEmpty())
        }
        if (onOther != null) Btn(w.change) { onOther(status) }
    }
}

// ------------------------------------------------------------ choosing one

/**
 * The choice of a torrent for a movie, or for an episode, to play from a second on, or else from where you were. [begin] is
 * the release to go on with at once: you only choose when that doesn't work.
 */
fun App.stream(type: String, tmdbId: Long, mediaId: Long, title: String, season: Int, episode: Int, at: Double? = null, begin: String? = null) =
    show { sheet -> StreamPicker(sheet, type, tmdbId, mediaId, title, season, episode, at, begin = begin) }

/** Another torrent for what plays on a device: the old one plays until the new one can, and then it goes on with that. */
internal fun App.anotherOn(device: String, stream: String, of: StreamTitle, onDone: () -> Unit) =
    show { sheet -> StreamPicker(sheet, of.type, of.tmdbId, of.mediaId, of.title, of.season, of.episode, null, Instead(device, stream, onDone)) }

private class Instead(val device: String, val stream: String, val onDone: () -> Unit)

@Composable
private fun StreamPicker(sheet: Sheet, type: String, tmdbId: Long, mediaId: Long, title: String, season: Int, episode: Int, at: Double?, instead: Instead? = null, begin: String? = null) {
    val app = LocalApp.current
    val scope = rememberCoroutineScope()
    var only by remember { mutableStateOf("") }
    var sort by remember { mutableStateOf(StreamSort.BEST) }
    var opened by remember { mutableStateOf("") }
    var showUnfit by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    // For another device it starts here.
    var starting by remember { mutableStateOf<String?>(null) }
    var status by remember { mutableStateOf<StreamStatus?>(null) }
    var begins by remember { mutableStateOf(begin != null) }
    var looks by remember { mutableStateOf(begin == null) }
    var job by remember { mutableStateOf<Job?>(null) }
    DisposableEffect(Unit) { onDispose { starting?.let(app.streams::drop) } }

    val to = app.player.tv
    val tvs = tvs()
    val loaded = fetch<CastState>(app.castPath).run { data != null || error != null }
    val elsewhere = to != null || !app.can(Permission.WATCH)
    val device = remember { escaped(SeerJson.encodeToString(app.platform.screen())) }
    val there = if (to?.screen != null) to.id else to?.among(tvs.devices)?.id?.takeIf { !it.startsWith(OWN) } ?: ANY_TV
    val query = listOfNotNull(
        "type=$type&tmdbId=$tmdbId", if (mediaId > 0) "mediaId=$mediaId" else null, if (episode > 0) "season=$season&episode=$episode" else null,
        if (instead != null) "on=${escaped(instead.device)}" else if (elsewhere) "on=${escaped(there)}" else "app=true&device=$device",
    ).joinToString("&")
    val known = instead != null || to == null || to.screen != null || loaded // which TV that is
    val found = search<StreamSearch>(if (known && looks) "/streams/search?$query" else null) { it.waiting.isEmpty() }

    fun start(release: String) {
        if (busy) return
        if (instead == null && elsewhere && to == null) { app.choosePlayer(); return }
        error = null
        busy = true
        job = scope.launch {
            try {
                val id = app.streams.open(release, instead?.stream)
                if (instead == null && !elsewhere) {
                    app.streams.from = app.page.route.takeIf { it.startsWith("/tmdb/") || it.startsWith("/media/") }.orEmpty()
                    app.playStream(id, at)
                    sheet.close()
                    return@launch
                }
                status = null
                starting = id
                app.streams.untilReady(id) { status = it }
                if (instead == null) app.playStream(id, at)
                else {
                    app.client.post("/cast/${escaped(instead.device)}/torrent", buildJsonObject { put("stream", id) })
                    instead.onDone()
                }
                starting = null
                sheet.close()
            } catch (e: CancellationException) { throw e } catch (e: Exception) {
                error = problem(e)
                starting?.let(app.streams::drop)
                starting = null
                busy = false
                begins = false
                looks = true
            }
        }
    }
    fun other() { job?.cancel(); starting?.let(app.streams::drop); starting = null; busy = false; begins = false; looks = true }
    LaunchedEffect(Unit) { if (begin != null) start(begin) }

    val data = found.data
    val (fit, unfit) = data?.releases.orEmpty().partition { it.unfit.isEmpty() }
    val qualities = fit.map { it.quality }.filter { it.isNotEmpty() }.distinct()
    val shown = if (only.isEmpty()) fit else fit.filter { it.quality == only }
    val best = shown.firstOrNull()
    val others = shown.drop(1).sortedWith(sort.order)
    val waiting = data?.waiting.orEmpty()
    val failed = data?.errors.orEmpty().map { it.substringBefore(": ") }.distinct()
    val done = data != null && (waiting.isEmpty() || found.error != null)
    val none = done && fit.isEmpty()

    SheetFrame(
        sheet, w.title, if (episode > 0) "$title, ${episodeCode(season, episode)}" else title, fill = true,
        bar = {
            if (instead == null) Row(
                Modifier.fillMaxWidth().heightIn(min = 56.dp).clip(rounded).background(colours.sunk).tap(starting == null && !begins) { app.choosePlayer() }.padding(horizontal = 16.dp, vertical = 8.dp),
                Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
            ) {
                Icon(if (to != null) "casting" else "devices", 20.dp)
                Column(Modifier.weight(1f)) {
                    Small(w.playsOn)
                    Strong(to?.name ?: if (elsewhere) w.chooseDevice else Strings.Play.thisDevice)
                }
                Txt(w.change, color = colours.link)
            }
            if (starting == null && !begins) {
                if (qualities.size > 1) Chips(listOf("" to Strings.Common.all) + qualities.map { it to it }, only, counts = mapOf("" to fit.size) + fit.groupingBy { it.quality }.eachCount()) { only = it; opened = "" }
                if (data != null && data.sites > 0 && found.error == null) SearchStatus(data.sites, waiting, failed)
            }
        },
    ) {
        if (starting != null || begins) { StreamStarts(status) { other() }; return@SheetFrame }
        (found.error ?: error)?.let { ErrorBox(it) }
        if (found.waiting) Waiting(Strings.Common.searching)
        if (done) WentWrong(data.errors)
        if (best != null) BestBox {
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                Head(best.quality.ifEmpty { "?" }, Modifier.weight(1f))
                Tag(if (only.isEmpty()) w.best else w.bestIn(only), tone = Tone.READY)
            }
            Column {
                Strong(best.kind)
                Small(best.sizeText)
                Sites(best)
                Fit(best)
            }
            Small(best.title)
            Go(best, !busy) { start(best.id) }
        }
        val row: @Composable (StreamOffer) -> Unit = { o ->
            OfferRow(o.quality.ifEmpty { "?" }, opened == o.id, o.unfit.isNotEmpty(), { opened = if (opened == o.id) "" else o.id }, {
                Strong(o.kind, color = if (o.unfit.isEmpty()) LocalInk.current else colours.muted)
                Small(o.sizeText)
                if (o.mayFail || o.redraws) Fit(o)
            }) {
                Column {
                    Small(o.title)
                    Sites(o, r.from)
                }
                Go(o, !busy) { start(o.id) }
            }
        }
        if (others.isNotEmpty()) {
            SortHead(if (others.size == 1) w.morePlays(others.size) else w.morePlay(others.size), StreamSort.entries.map { it to it.label }, sort) { sort = it }
            others.forEach { row(it) }
        }
        if (data != null && !done && fit.isEmpty()) BestBox {
            Head(w.nothingYet, size = Size.h3)
            Txt(r.showsUp, color = colours.muted)
        }
        if (none) BestBox {
            Head(if (unfit.isNotEmpty()) w.nothingFits else w.nothing, size = Size.h3)
            Txt(if (unfit.isNotEmpty()) w.otherDevice else w.nothingText, color = colours.muted)
        }
        if (unfit.isNotEmpty()) Fold(if (unfit.size == 1) w.unfitOne(unfit.size) else w.unfitMany(unfit.size), showUnfit || none, if (none) null else ({ showUnfit = !showUnfit })) {
            Small(w.unfitText, Modifier.padding(bottom = 10.dp))
            unfit.forEach { row(it) }
        }
    }
}

@Composable
private fun Go(o: StreamOffer, enabled: Boolean, onTap: () -> Unit) = Btn(if (o.unfit.isEmpty()) w.title else w.tryIt, Modifier.fillMaxWidth(), Kind.PRIMARY, "play", enabled, onTap = onTap)

/** Whether it plays, and what may go wrong. */
@Composable
private fun Fit(o: StreamOffer) = Row(Modifier.padding(top = 3.dp), Arrangement.spacedBy(6.dp)) {
    val bad = o.mayFail
    val ink = if (bad) colours.muted else LocalInk.current
    Icon(if (bad) "warn" else "check", 16.dp, Modifier.padding(top = 2.dp), ink)
    Txt(o.playsHow, size = Size.t2, weight = FontWeight.Medium, color = ink)
}

@Composable
private fun Sites(o: StreamOffer, lead: String = "") = Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
    if (lead.isNotEmpty()) Small(lead)
    o.places.forEach { SiteLink(it.indexer, it.infoUrl) }
}

// ------------------------------------------------------------ a series that isn't in the library

/** Its seasons, which open to their episodes. */
@Composable
internal fun StreamSeasons(tmdbId: Long, seasons: List<SeasonSummary>, onPick: (Episode) -> Unit) = Column {
    val open = remember { mutableStateMapOf<Int, Boolean>() }
    seasons.forEach { s ->
        val n = s.season_number
        val shown = open[n] ?: (seasons.size == 1)
        SectionRow(shown, s.name.ifEmpty { seasonName(n) }, listOf(Count.episodes(s.episode_count), s.air_date.orEmpty().take(4)).filter { it.isNotEmpty() }.joinToString(", "), { open[n] = !shown })
        if (shown) StreamEpisodes("/tmdb/tv/$tmdbId/season/$n", onPick)
    }
}

@Composable
private fun StreamEpisodes(path: String, onPick: (Episode) -> Unit) {
    val format = LocalApp.current.format
    val today = format.today().toString()
    val found = fetchList<Episode>(path)
    val list = found.data
    if (list == null) { if (found.error != null) ErrorBox(found.error!!) else Spinner(Modifier.padding(20.dp)); return }
    list.forEach { e ->
        val name = e.title.ifEmpty { Strings.Title.episode(e.episode) }
        val can = e.isStreamable(today)
        val ink = if (can) LocalInk.current else colours.muted
        Row(Modifier.fillMaxWidth().lineTop(colours.line).heightIn(min = 62.dp).padding(vertical = 8.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
            if (can) PlayMark(w.part("${episodeCode(e.season, e.episode)} $name")) { onPick(e) }
            else Head("${e.episode}", Modifier.widthIn(min = 34.dp), weight = FontWeight.ExtraBold, color = ink)
            Column(Modifier.weight(1f)) {
                Strong(if (can) "${e.episode}. $name" else name, color = ink)
                Small(if (e.airDate.isEmpty()) Strings.Title.noAirDate else format.day(e.airDate))
            }
            if (can) Tag(w.title, Modifier.tap { onPick(e) })
        }
    }
}
