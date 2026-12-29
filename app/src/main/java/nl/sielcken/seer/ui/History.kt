package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.datetime.LocalDate
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.core.model.HistoryDownload
import nl.sielcken.seer.core.model.HistoryFilter
import nl.sielcken.seer.core.model.HistoryLine
import nl.sielcken.seer.core.model.HistoryRelease
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.at
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.byDay
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.capital
import nl.sielcken.seer.core.model.clock
import nl.sielcken.seer.core.model.heading
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.isBad
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.mainOf
import nl.sielcken.seer.core.model.shownTitle
import nl.sielcken.seer.core.model.summary
import nl.sielcken.seer.core.model.text

private val w = Strings.History

fun historyPath(kind: HistoryFilter = HistoryFilter.ALL, limit: Int = 100, mediaId: Long = 0) =
    "/history?limit=$limit" + (if (kind.kinds.isEmpty()) "" else "&kind=${escaped(kind.kinds)}") + if (mediaId > 0) "&media=$mediaId" else ""

private fun Format.dayName(date: LocalDate): String = when ((today().toEpochDays() - date.toEpochDays()).toInt()) {
    0 -> Strings.Time.today
    1 -> Strings.Time.yesterday
    else -> "${weekday(date)} ${day(date)}"
}

@Composable
private fun DayHead(date: LocalDate) =
    Head(LocalApp.current.format.dayName(date), Modifier.fillMaxWidth().padding(top = 26.dp).lineBottom(colours.edge, 2.dp).padding(bottom = 10.dp), Size.h4)

/** Everything that happened, one row per title for each day, as part of a page's list. */
fun LazyListScope.historyList(history: Fetched<List<HistoryLine>>, kind: HistoryFilter, onKind: (HistoryFilter) -> Unit, limit: Int, onMore: () -> Unit) {
    item { Chips(HistoryFilter.entries.map { it to it.label }, kind, Modifier.padding(top = 6.dp), onPick = onKind) }
    item {
        history.error?.let { ErrorBox(it) }
        if (history.waiting) Spinner(Modifier.padding(vertical = 20.dp))
    }
    val events = history.data ?: return
    if (events.isEmpty()) item { Txt(w.nothing, Modifier.padding(top = 16.dp), color = colours.muted) }
    item { HistoryDays(events) }
    if (events.size >= limit) item { Btn(w.showMore, Modifier.fillMaxWidth().padding(top = 16.dp), onTap = onMore) }
}

@Composable
private fun HistoryDays(events: List<HistoryLine>) {
    val format = LocalApp.current.format
    val days = remember(events) { byDay(events, format) }
    Column { days.forEach { (date, titles) -> DayHead(date); titles.forEach { TitleRow(it) } } }
}

private const val FEW_DAYS = 3

/** What happened to one title, a row for each day. It starts with the last few. */
@Composable
fun TitleHistory(mediaId: Long) {
    var limit by remember { mutableStateOf(100) }
    var all by rememberSaveable { mutableStateOf(false) }
    val history = fetchList<HistoryLine>(historyPath(limit = limit, mediaId = mediaId), 15_000, keep = true)
    val format = LocalApp.current.format
    history.error?.let { ErrorBox(it) }
    if (history.waiting) Spinner()
    val events = history.data ?: return
    if (events.isEmpty()) Txt(w.nothing, color = colours.muted)
    val days = remember(events) { byDay(events, format) }
    (if (all) days else days.take(FEW_DAYS)).forEach { (date, titles) -> key(date) { DayRow(date, titles.flatten()) } }
    val older = events.size >= limit
    if (older || !all && days.size > FEW_DAYS) Btn(w.showMore, Modifier.fillMaxWidth().padding(top = 16.dp)) { if (all) limit += 100 else all = true }
}

/** The last thing that happened that day, and opened its steps. */
@Composable
private fun DayRow(date: LocalDate, events: List<HistoryLine>) {
    var open by rememberSaveable { mutableStateOf(false) }
    val (what, more) = summary(events)
    SectionRow(open, LocalApp.current.format.dayName(date), listOf(what, more).filter { it.isNotEmpty() }.joinToString(" · "), { open = !open }, tint = if (mainOf(events).isBad) colours.bad else null)
    if (open) Column(Modifier.padding(bottom = 8.dp)) { Steps(events, false) }
}

@Composable
private fun TitleRow(events: List<HistoryLine>) {
    val app = LocalApp.current
    val c = colours
    val last = events[0]
    var open by rememberSaveable(last.id) { mutableStateOf(false) }
    val (what, more) = summary(events)
    val poster = events.firstOrNull { it.posterPath.isNotEmpty() }?.posterPath
    val main = mainOf(events)
    val stuck = main.release?.takeIf { main.kind == "failed" && last.mediaId > 0 && app.can(Permission.LIBRARY) }
    Column(Modifier.lineBottom(c.line)) {
        Row(Modifier.fillMaxWidth().tap { open = !open }.padding(vertical = 10.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
            if (poster != null) Thumb(poster)
            else Box(Modifier.size(44.dp, 66.dp).clip(RoundedCornerShape(2.dp)).background(c.sunk), Alignment.Center) { Icon(last.icon, 20.dp, color = c.muted) }
            Column(Modifier.weight(1f)) {
                Strong(last.shownTitle.ifEmpty { last.label }, leading = 1.25f)
                Txt(
                    buildAnnotatedString {
                        withStyle(SpanStyle(if (main.isBad) c.bad else c.text, fontWeight = FontWeight.SemiBold)) { append(what) }
                        if (more.isNotEmpty()) append(" · $more")
                    },
                    Modifier.padding(top = 3.dp), Size.t2, color = c.muted, lines = 1,
                )
            }
            Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Small(app.format.clock(last.at), lines = 1)
                Icon(if (open) "open" else "right", 16.dp, color = c.muted)
            }
        }
        if (open) {
            Steps(events, events.size == 1)
            if (last.mediaId > 0) Row(Modifier.padding(start = 58.dp, top = 4.dp, bottom = 14.dp), Arrangement.spacedBy(8.dp)) {
                if (stuck != null) Btn(Strings.Releases.title, kind = Kind.PRIMARY, small = true) { app.pickDownload(last.mediaId, last.shownTitle, stuck.season ?: 0, stuck.episodes.singleOrNull() ?: 0) }
                Btn(w.openTitle, small = true) { app.go("/media/${last.mediaId}") }
            }
        }
    }
}

@Composable
private fun Steps(events: List<HistoryLine>, open: Boolean) = Column { events.forEach { Step(it, open) } }

/** One event. One about a release opens to its details. */
@Composable
private fun Step(e: HistoryLine, first: Boolean) {
    val c = colours
    val format = LocalApp.current.format
    var open by rememberSaveable(e.id) { mutableStateOf(first) }
    val r = e.release
    Box(Modifier.fillMaxWidth().drawBehind { drawRect(c.line, Offset(21.dp.toPx(), 0f), androidx.compose.ui.geometry.Size(2.dp.toPx(), size.height)) }) {
        Box(Modifier.offset(9.dp, 7.dp).size(26.dp).clip(CircleShape).background(c.sunk), Alignment.Center) { Icon(e.icon, 14.dp, color = if (e.isBad) c.bad else c.link) }
        Column(Modifier.padding(start = 58.dp, top = 8.dp, bottom = 8.dp)) {
            Row(Modifier.fillMaxWidth().then(if (r != null) Modifier.tap { open = !open } else Modifier).padding(end = if (r == null) 24.dp else 0.dp), Arrangement.spacedBy(8.dp)) {
                Column(Modifier.weight(1f)) {
                    Txt(e.heading)
                    if (e.about.isNotEmpty()) Small(e.about)
                    if (e.kind == "failed" && !r?.note.isNullOrEmpty()) Small(capital(r.note), color = c.bad)
                }
                Small(format.clock(e.at), Modifier.padding(top = 1.dp), lines = 1)
                if (r != null) Icon(if (open) "open" else "right", 16.dp, Modifier.padding(top = 3.dp), c.muted)
            }
            if (open && r != null) StepDetails(r, e.download)
        }
    }
}

@Composable
private fun StepDetails(r: HistoryRelease, d: HistoryDownload?) = Column(Modifier.padding(top = 6.dp, bottom = 4.dp, end = 4.dp)) {
    val t = Strings.Downloads
    val format = LocalApp.current.format
    var files by remember { mutableStateOf(false) }
    var open by remember { mutableStateOf(false) }
    Small(r.name, Modifier.padding(bottom = 6.dp))
    if (d == null) return@Column
    if (d.blocked) Small(w.blocked, Modifier.padding(bottom = 6.dp))
    val list: @Composable () -> Unit = {
        d.files.forEach { f ->
            Row(Modifier.fillMaxWidth().padding(vertical = 3.dp), Arrangement.spacedBy(12.dp)) { Small(f.name, Modifier.weight(1f)); Small(bytes(f.size), lines = 1) }
        }
    }
    if (d.files.size > 3) Drawer("${w.filesInLibrary} (${d.files.size})", files, { files = !files }, small = true) { list() }
    else if (d.files.isNotEmpty()) {
        Txt(if (d.files.size > 1) w.filesInLibrary else w.fileInLibrary, Modifier.padding(top = 10.dp), Size.t2, FontWeight.SemiBold)
        list()
    }
    Drawer(t.technical, open, { open = !open }, small = true) {
        Facts(listOf(t.indexer to d.indexer, t.size to bytes(d.size), t.added to format.dateTime(d.addedAt), t.infoHash to d.infoHash), Modifier.padding(top = 4.dp, bottom = 8.dp))
    }
}
