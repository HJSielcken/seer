package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.datetime.DateTimeUnit
import kotlinx.datetime.LocalDate
import kotlinx.datetime.plus
import nl.sielcken.seer.core.model.CalendarEntry
import nl.sielcken.seer.core.model.Continuing
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.Entries
import nl.sielcken.seer.core.model.Found
import nl.sielcken.seer.core.model.HomeRow
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.downloadIn
import nl.sielcken.seer.core.model.episodeLabel
import nl.sielcken.seer.core.model.haveLabel
import nl.sielcken.seer.core.model.inTrouble
import nl.sielcken.seer.core.model.isPaused
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.progressLabel
import nl.sielcken.seer.core.model.stars
import nl.sielcken.seer.core.model.yearText

private val words = Strings.Home
private const val TYPE = "discoverType"
private const val FIRST = 10 // so many of the ranked titles show at first

private fun popularOf(type: String) = "/discover/home?type=$type"

/** This week: what lands when, then Discover: what is popular to request. */
@Composable
fun WeekPage() {
    val app = LocalApp.current
    val format = app.format
    val days = remember(format.today()) { List(7) { format.today().plus(it, DateTimeUnit.DAY) } }
    val busy = app.can(Permission.DOWNLOADS)
    val week = fetch<Entries>("/calendar?from=${days.first()}&to=${days.last()}", 60_000, keep = true)
    val downloads = fetchList<Download>(if (busy) "/downloads?status=downloading,queued" else null, 10_000)
    // Without a choice on this page it is what you looked at last.
    var type by rememberSaveable { mutableStateOf(app.platform.read(TYPE) ?: MOVIE) }
    val popular = fetchList<HomeRow>(popularOf(type), 300_000, keep = true)
    // The other type is at hand after it, with the posters you see first, so switching to it shows it at once.
    val other = fetchList<HomeRow>(if (popular.data == null) null else popularOf(if (type == MOVIE) SERIES else MOVIE), 300_000)
    LaunchedEffect(other.data) { other.data?.firstOrNull()?.results?.take(FIRST)?.forEach { r -> thumbPicture(r.posterPath)?.let(app.platform::preload) } }
    val going = fetchList<Continuing>(if (app.can(Permission.WATCH)) "/play/continue" else null, 60_000, keep = true)
    // Everything appears at once, unless something takes too long.
    var patient by remember { mutableStateOf(true) }
    LaunchedEffect(Unit) { delay(1200); patient = false }
    val ready = !patient || (!week.waiting && (!busy || !downloads.waiting))
    // What comes today and downloads now is one card.
    val coming = week.data?.entries.orEmpty().filter { it.date == "${days.first()}" }
        .mapNotNull { e -> e.downloadIn(downloads.data.orEmpty())?.let { e to it } }.toMap()
    val running = downloads.data.orEmpty().filter { it !in coming.values }.map { it to format.finish(it) }

    // The icon of the cast button is as far from the top as from the side.
    PageList(top = 5.dp) {
        item("update") { UpdateNotice() }
        item("continue") { if (!going.data.isNullOrEmpty()) ContinueWatching(going.data.orEmpty()) }
        // The button is at the top of the page, so beside what you were watching when there is something.
        val alone = going.data.isNullOrEmpty() && !(going.waiting && app.can(Permission.WATCH))
        item { PageHead(words.thisWeek, bottom = 2.dp, actions = if (alone) { { PlayerBtn() } } else null) }
        week.error?.let { item { ErrorBox(it) } }
        itemsIndexed(days, { _, day -> "$day" }) { i, day ->
            // Without a time to finish it belongs to today.
            val live = if (!ready) emptyList() else running
                .filter { (_, at) -> if (at == null) i == 0 else format.dateOf("$at") == day }.sortedBy { (_, at) -> at?.epochSeconds ?: Long.MAX_VALUE }.map { it.first }
            val entries = if (!ready) emptyList() else week.data?.entries.orEmpty().filter { it.date == "$day" }
            if (i == 0 || live.isNotEmpty() || entries.isNotEmpty()) Day(day, i == 0, live, entries, coming, ready, week.data != null)
        }
        if (!ready) return@PageList
        item("discover") {
            // The thick line of today under its title.
            Column(Modifier.padding(top = 49.dp, bottom = 12.dp).lineBottom(colours.edge, 6.dp)) {
                PageHead(words.discover, bottom = 8.dp) {
                    Seg(listOf(MOVIE to Strings.Types.movies, SERIES to Strings.Types.series), type) { type = it; app.platform.write(TYPE, it) }
                }
            }
        }
        popular.error?.let { item { ErrorBox(it) } }
        if (popular.waiting) item { SkeletonRows(FIRST, 66.dp, 10.dp) }
        popular.data?.forEachIndexed { i, row ->
            item(row.key) {
                Head(row.title, Modifier.padding(top = if (i == 0) 0.dp else 24.dp, bottom = 12.dp).semantics { heading() })
                if (i == 0) Ranked(row) else Scroller(row.key, row.results) { r -> HitCard(r) }
            }
        }
    }
}

@Composable
private fun Day(day: LocalDate, today: Boolean, live: List<Download>, entries: List<CalendarEntry>, coming: Map<CalendarEntry, Download>, ready: Boolean, known: Boolean) {
    val app = LocalApp.current
    val c = colours
    // Today comes in full; each day after it keeps to a few lines.
    val shown = if (today) entries else entries.take(if (live.isEmpty()) 2 else 1)
    val title: @Composable (Modifier) -> Unit = { modifier ->
        Txt(
            buildAnnotatedString {
                append(app.format.shortWeekday(day))
                withStyle(SpanStyle(c.muted)) { append(" ${day.day}") }
            },
            modifier.semantics { heading() }, Size.h4, FontWeight.Bold, leading = 1f, family = LocalFonts.current.head,
        )
    }
    val slots: @Composable () -> Unit = {
        live.take(4).forEachIndexed { j, d ->
            LoadAhead("/media/${d.mediaId}")
            val held = d.isPaused || (d.inTrouble && app.format.finish(d) == null)
            Slot(
                if (j < 2 || !today) d.posterPath else "", d.mediaTitle.ifEmpty { d.title },
                listOf(d.episodeLabel, "${(d.progress * 100).toInt()}%").filter { it.isNotEmpty() }.joinToString(", "),
                app.format.finishText(d).removePrefix(Strings.Time.tomorrow("")), today, live = true, held = held,
            ) { app.go("/media/${d.mediaId}") }
        }
        if (live.size > 4) LinkBtn(words.moreInDownloads(live.size - 4), size = Size.t2) { app.go("/downloads") }
        shown.forEach { e ->
            LoadAhead("/media/${e.mediaId}")
            Slot(e.posterPath, e.title, e.label, today = today, bar = coming[e]?.let { it to e.progressLabel(it) }, state = {
                if (e.hasFile && e in coming) Small(e.haveLabel, color = c.text) else if (e.hasFile) Badge("available") else if (!e.monitored && e !in coming) Small(Strings.Status.autoOff)
            }) { app.go("/media/${e.mediaId}") }
        }
        if (shown.size < entries.size) LinkBtn(words.moreInCalendar(entries.size - shown.size), size = Size.t2) { app.go("/calendar") }
    }
    if (today) Column(Modifier.fillMaxWidth().padding(bottom = 16.dp), Arrangement.spacedBy(10.dp)) {
        title(Modifier.fillMaxWidth().lineTop(c.edge, 6.dp).padding(top = 8.dp))
        slots()
        if (!ready) Skeleton(Modifier.fillMaxWidth().height(170.dp))
        else if (known && live.isEmpty() && entries.isEmpty()) Small(words.nothing)
    } else Row(Modifier.fillMaxWidth().lineTop(c.line).heightIn(min = 48.dp).padding(vertical = 4.dp)) {
        title(Modifier.width(82.dp).padding(top = 9.dp))
        Column(Modifier.weight(1f)) { slots() }
    }
}

/** A title of a day: a block today, a line on the days after it. Along the bottom is the [bar] of its download. */
@Composable
private fun Slot(
    poster: String, title: String, sub: String, time: String? = null, today: Boolean, live: Boolean = false, held: Boolean = false,
    bar: Pair<Download, String>? = null, state: @Composable () -> Unit = {}, onTap: () -> Unit,
) {
    val c = colours
    val bright = today && live && !held
    Ink(if (bright) c.onBlue else c.text) {
        Column(
            Modifier.fillMaxWidth()
                .then(if (today) Modifier.clip(rounded).background(if (bright) c.blue else c.card) else Modifier)
                .then(if (held && today) Modifier.frame(c.line) else Modifier).tap(onTap = onTap),
        ) {
            Row(
                Modifier.fillMaxWidth().then(if (today) Modifier.height(IntrinsicSize.Min) else Modifier),
                Arrangement.spacedBy(if (today) 0.dp else 14.dp), Alignment.CenterVertically,
            ) {
                if (poster.isNotEmpty()) {
                    if (today) Picture(tmdbPicture(poster), Modifier.width(56.dp).heightIn(min = 78.dp).fillMaxHeight(), align = BiasAlignment(0f, -.4f))
                    else Picture(tmdbPicture(poster), Modifier.padding(vertical = 6.dp).size(44.dp, 66.dp).clip(RoundedCornerShape(2.dp)), align = BiasAlignment(0f, -.4f))
                }
                Column(Modifier.weight(1f).then(if (today) Modifier.padding(horizontal = 11.dp, vertical = 10.dp) else Modifier.padding(vertical = 7.dp)), Arrangement.spacedBy(if (today) 4.dp else 1.dp)) {
                    Strong(title, leading = 1.25f)
                    if (sub.isNotEmpty()) Small(sub, color = if (bright) c.onBlue else c.muted)
                    state()
                }
                if (time != null) Head(time, Modifier.width(if (today) 106.dp else 76.dp).padding(end = if (today) 14.dp else 0.dp), if (today) Size.h3 else Size.h4, align = TextAlign.End)
            }
            bar?.let { (d, text) -> TrackOf(d, text = text, shape = RectangleShape) }
        }
    }
}

// ------------------------------------------------------------ discover

@Composable
private fun Ranked(row: HomeRow) {
    val app = LocalApp.current
    var all by rememberSaveable { mutableStateOf(false) }
    Column {
        (if (all) row.results else row.results.take(FIRST)).forEachIndexed { i, r -> RankedRow(i + 1, r) { app.go("/tmdb/${r.type}/${r.tmdbId}") } }
        if (row.results.size > FIRST) Btn(if (all) words.showFirst else words.showAll(row.results.size), Modifier.padding(top = 10.dp), Kind.PLAIN) { all = !all }
    }
}

@Composable
private fun RankedRow(rank: Int, r: Found, onTap: () -> Unit) {
    val app = LocalApp.current
    var busy by remember(r.tmdbId) { mutableStateOf(false) }
    LoadAhead("/tmdb/${r.type}/${r.tmdbId}")
    Row(Modifier.fillMaxWidth().lineTop(colours.line).padding(vertical = 10.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
        Head("$rank", Modifier.width(32.dp), Size.h2, FontWeight.ExtraBold, align = TextAlign.Center)
        Row(Modifier.weight(1f).tap(onTap = onTap), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
            Thumb(r.posterPath)
            Column(Modifier.weight(1f)) {
                Strong(r.title, leading = 1.25f)
                Small(dotted(yearText(r.year), stars(r.voteAverage)))
            }
        }
        if (r.status.isNotEmpty()) Badge(r.status)
        else if (app.can(Permission.REQUEST)) Btn(Strings.Title.request, icon = "plus", enabled = !busy) {
            if (r.type != MOVIE) app.requestSeries(r.tmdbId, r.title)
            else app.launch {
                busy = true
                try { app.requestMovie(r.tmdbId) } finally { busy = false }
            }
        }
    }
}
