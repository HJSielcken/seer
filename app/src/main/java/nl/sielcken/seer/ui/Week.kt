package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.itemsIndexed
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
import androidx.compose.ui.text.AnnotatedString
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
import nl.sielcken.seer.core.model.ComingMonth
import nl.sielcken.seer.core.model.ComingTitle
import nl.sielcken.seer.core.model.Continuing
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.Entries
import nl.sielcken.seer.core.model.Found
import nl.sielcken.seer.core.model.HomeRow
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.comingUp
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.haveLabel
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.progressLabel
import nl.sielcken.seer.core.model.stars
import nl.sielcken.seer.core.model.yearText

private val words = Strings.Home
private const val TYPE = "discoverType"
private const val AHEAD = 365 // days
private const val FIRST = 10 // so many of the ranked titles show at first

private fun popularOf(type: String) = "/discover/home?type=$type"

/** Coming up: the next titles by month, then Discover: what is popular to request. */
@Composable
fun WeekPage() {
    val app = LocalApp.current
    val format = app.format
    val today = format.today()
    val busy = app.can(Permission.DOWNLOADS)
    val calendar = fetch<Entries>("/calendar?from=$today&to=${today.plus(AHEAD, DateTimeUnit.DAY)}", 60_000, keep = true)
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
    val ready = !patient || (!calendar.waiting && (!busy || !downloads.waiting))
    val coming = comingUp(calendar.data?.entries.orEmpty(), downloads.data.orEmpty(), format)

    // The icon of the cast button is as far from the top as from the side.
    PageList(top = 5.dp) {
        item("update") { UpdateNotice() }
        item("continue") { if (!going.data.isNullOrEmpty()) ContinueWatching(going.data.orEmpty()) }
        // The button is at the top of the page, so beside what you were watching when there is something.
        val alone = going.data.isNullOrEmpty() && !(going.waiting && app.can(Permission.WATCH))
        item { PageHead(words.comingUp, bottom = 2.dp, actions = if (alone) { { PlayerBtn() } } else null) }
        calendar.error?.let { item { ErrorBox(it) } }
        if (!ready) item("waiting") {
            Row(Modifier.fillMaxWidth().lineTop(colours.edge, 6.dp).padding(top = 51.dp), Arrangement.spacedBy(12.dp)) {
                repeat(2) { Skeleton(Modifier.weight(1f).height(230.dp)) }
            }
        }
        if (!ready) return@PageList
        itemsIndexed(coming.months, { _, m -> "${m.month}" }) { i, month -> MonthOf(month, Modifier.padding(top = if (i == 0) 0.dp else 26.dp)) }
        if (coming.months.isEmpty() && calendar.data != null) item("nothing") { Small(words.nothing) }
        if (coming.moreDownloads > 0) item("more") { LinkBtn(words.moreInDownloads(coming.moreDownloads), Modifier.padding(top = 10.dp), size = Size.t2) { app.go("/downloads") } }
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
private fun MonthOf(m: ComingMonth, modifier: Modifier) = Column(modifier.fillMaxWidth().lineTop(colours.edge, 6.dp).padding(top = 10.dp)) {
    Row(Modifier.fillMaxWidth().padding(bottom = 14.dp), Arrangement.SpaceBetween, Alignment.Bottom) {
        Head(LocalApp.current.format.month(m.month), Modifier.semantics { heading() })
        if (m.weeks > 0) Txt(words.inWeeks(m.weeks), color = colours.muted, leading = 1.2f)
    }
    // An odd one out is as wide as the page.
    val odd = m.cards.size % 2
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        m.cards.take(odd).forEach { ComingCard(it, half = false) }
        m.cards.drop(odd).chunked(2).forEach { two ->
            Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), Arrangement.spacedBy(12.dp)) { two.forEach { ComingCard(it, half = true, Modifier.weight(1f).fillMaxHeight()) } }
        }
    }
    m.rows.forEachIndexed { i, x -> ComingRow(x, first = i == 0 && m.cards.isEmpty()) }
}

/** "Sun 3", or "Today". */
@Composable
private fun DayOf(day: LocalDate) {
    val format = LocalApp.current.format
    val muted = colours.muted
    Txt(
        if (day == format.today()) AnnotatedString(Strings.Time.today) else buildAnnotatedString {
            append(format.shortWeekday(day))
            withStyle(SpanStyle(muted)) { append(" ${day.day}") }
        },
        size = Size.h4, weight = FontWeight.Bold, leading = 1f, family = LocalFonts.current.head,
    )
}

@Composable
private fun StateOf(e: CalendarEntry, downloads: Boolean) {
    if (e.hasFile && downloads) Small(e.haveLabel, color = colours.text) else if (e.hasFile) Badge("available") else if (!e.monitored && !downloads) Small(Strings.Status.autoOff)
}

/** A title with its picture, and along the bottom how far its download is. In [half] the width there is only room for a small time in the bar. */
@Composable
private fun ComingCard(x: ComingTitle, half: Boolean, modifier: Modifier = Modifier) {
    val app = LocalApp.current
    LoadAhead("/media/${x.mediaId}")
    Column(modifier.tap { app.go("/media/${x.mediaId}") }, Arrangement.spacedBy(10.dp)) {
        DayOf(x.date)
        Column(Modifier.fillMaxWidth().then(if (half) Modifier.weight(1f) else Modifier).clip(rounded).background(colours.card)) {
            Picture(tmdbPicture(x.picture, "w780"), Modifier.fillMaxWidth().aspectRatio(if (half) 16 / 9f else 21 / 9f), align = BiasAlignment(0f, -.6f))
            Column(Modifier.padding(start = 11.dp, end = 11.dp, top = 10.dp, bottom = 13.dp), Arrangement.spacedBy(4.dp)) {
                Strong(x.title, leading = 1.25f)
                if (x.about.isNotEmpty()) Small(x.about)
                x.entry?.let { StateOf(it, x.download != null) }
            }
            x.download?.let { d ->
                if (half) Spacer(Modifier.weight(1f))
                TrackOf(d, Modifier.height(46.dp), low = half, text = x.entry?.progressLabel(d, short = true), label = app.format.finishText(d, x.date), shape = RectangleShape)
            }
        }
    }
}

@Composable
private fun ComingRow(x: ComingTitle, first: Boolean) {
    val app = LocalApp.current
    LoadAhead("/media/${x.mediaId}")
    Row(
        Modifier.fillMaxWidth().tap { app.go("/media/${x.mediaId}") }.lineBottom(colours.line).padding(top = if (first) 0.dp else 10.dp, bottom = 10.dp),
        Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
    ) {
        Thumb(x.poster)
        Column(Modifier.weight(1f)) {
            Strong(x.title, leading = 1.25f)
            Small(x.about)
            x.entry?.let { StateOf(it, false) }
        }
        DayOf(x.date)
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
