package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.Cancelling
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.DownloadFilter
import nl.sielcken.seer.core.model.HistoryFilter
import nl.sielcken.seer.core.model.HistoryLine
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Phase
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TorrentFile
import nl.sielcken.seer.core.model.Transfer
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.episodeLabel
import nl.sielcken.seer.core.model.episodeNumbers
import nl.sielcken.seer.core.model.episodeWords
import nl.sielcken.seer.core.model.fixed
import nl.sielcken.seer.core.model.grouped
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.inTrouble
import nl.sielcken.seer.core.model.isPack
import nl.sielcken.seer.core.model.isPaused
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.numbers
import nl.sielcken.seer.core.model.phase
import nl.sielcken.seer.core.model.seasonName
import nl.sielcken.seer.core.model.seasonsText
import nl.sielcken.seer.core.model.sizeOr0
import nl.sielcken.seer.core.model.sortFiles
import nl.sielcken.seer.core.model.speed
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.stateLabel
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.timeLeft

private val w = Strings.Downloads

// ------------------------------------------------------------ doing something to them

/** Does [work] to the downloads with these [ids]. They say [words] until [reload] has what came of it. */
private fun App.act(ids: List<Long>, words: String, reload: suspend () -> Unit, work: suspend () -> Unit) {
    if (ids.any { it in doing }) return
    ids.forEach { doing[it] = words }
    launch {
        try {
            work()
            reload()
        } finally { ids.forEach(doing::remove) }
    }
}

/** Pauses or resumes many at once, without [ids] all of them, and tells how that went. */
suspend fun App.pauseDownloads(resume: Boolean, ids: List<Long> = emptyList()) {
    val n = client.pauseDownloads(resume, ids)
    toast(if (n == 0) w.noPaused else if (resume) w.resumedN(Count.downloads(n)) else w.pausedN(Count.downloads(n)))
}

private fun App.pauseMany(list: List<Download>, resume: Boolean, reload: suspend () -> Unit) {
    val ids = list.map { it.id }.filter { it !in doing }
    if (ids.isNotEmpty()) act(ids, if (resume) w.resuming else w.pausing, reload) { pauseDownloads(resume, ids) }
}

/** What all of these are doing; null as long as one has nothing to wait for. */
private fun App.doingAll(list: List<Download>): String? = list.map { doing[it.id] }.distinct().singleOrNull()

// ------------------------------------------------------------ asking to cancel

fun App.cancel(what: Cancelling) = show { sheet ->
    val s = Strings.Cancel
    var another by remember { mutableStateOf(false) }
    SheetFrame(sheet, what.title, what.about) {
        if (what.note.isNotEmpty()) Txt(what.note, Modifier.padding(bottom = 6.dp))
        if (what.asks) {
            CheckRow(what.notAgain, !another, radio = true) { another = false }
            CheckRow(what.another, another, radio = true) { another = true }
        }
        SheetActions {
            Btn(s.keep, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
            Btn(if (sheet.busy) s.busy else what.go, Modifier.weight(1f), Kind.DELETE, busy = sheet.busy) {
                sheet.busy = true
                this@cancel.launch {
                    try {
                        val answer = client.post("/downloads/cancel", buildJsonObject {
                            put("ids", numberList(what.items.map { it.id }))
                            put("another", what.asks && another)
                        })
                        val n = answer.jsonObject["cancelled"]?.jsonPrimitive?.intOrNull ?: what.items.size
                        toast(s.done(Count.downloads(n)))
                        sheet.close()
                    } finally { sheet.busy = false }
                }
            }
        }
    }
}

// ------------------------------------------------------------ the bar

/** How far something is, with [text] at the left and when it is ready at the right. Without an end the bar is grey. */
@Composable
fun Track(
    pct: Int, ends: Boolean, label: String, name: String, modifier: Modifier = Modifier, low: Boolean = false,
    text: String = "$pct%", shape: Shape = rounded,
) {
    val c = colours
    Box(
        modifier.fillMaxWidth().height(if (low) 34.dp else 46.dp).clip(shape).background(if (ends) c.track else c.card)
            .semantics { contentDescription = "$name, $pct%, $label" },
        Alignment.CenterStart,
    ) {
        Box(Modifier.fillMaxHeight().fillMaxWidth((pct / 100f).coerceIn(0f, 1f)).background(if (ends) c.blue else c.track))
        if (!ends) Box(Modifier.matchParentSize().frame(c.line))
        Txt(
            text, Modifier.padding(start = 8.dp).clip(RoundedCornerShape(2.dp)).background(if (ends) c.blue else c.solid).padding(horizontal = 6.dp, vertical = 3.dp),
            weight = FontWeight.Bold, color = if (ends) c.onBlue else c.onSolid, leading = 1.2f, lines = 1,
        )
        Head(
            label,
            Modifier.align(Alignment.CenterEnd).padding(end = if (low) 5.dp else 8.dp).clip(RoundedCornerShape(2.dp)).background(if (ends) c.card else Color.Transparent)
                .padding(start = if (low) 7.dp else 9.dp, end = if (low) 7.dp else 9.dp, top = 4.dp, bottom = 5.dp),
            if (low || !ends) Size.h4 else Size.h3, lines = 1, color = c.text,
        )
    }
}

@Composable
fun TrackOf(d: Download, modifier: Modifier = Modifier, low: Boolean = false, text: String? = null, shape: Shape = rounded) {
    val format = LocalApp.current.format
    Track((d.progress * 100).toInt(), !d.isPaused && format.finish(d) != null, format.finishText(d), "${d.mediaTitle.ifEmpty { d.title }} ${d.episodeLabel}", modifier, low, text ?: "${(d.progress * 100).toInt()}%", shape)
}

// ------------------------------------------------------------ what is in one

@Composable
private fun FileRow(f: TorrentFile, first: Boolean) {
    val skipped = f.priority == 0
    val scarce = f.availability >= 0 && f.availability < 1 && f.progress < 1
    Column(Modifier.then(if (first) Modifier else Modifier.lineTop(colours.line)).padding(top = if (first) 0.dp else 8.dp, bottom = 8.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            val name = f.name.substringAfterLast('/')
            Txt(
                if (skipped) AnnotatedString(name, SpanStyle(textDecoration = TextDecoration.LineThrough)) else AnnotatedString(name),
                Modifier.weight(1f), Size.t2, color = if (skipped) colours.muted else LocalInk.current,
            )
            Small(sizeOr0(f.size), lines = 1)
            Box(Modifier.width(34.dp), Alignment.TopEnd) {
                if (!skipped) if (f.progress >= 1) Icon("check", 16.dp, label = w.downloaded) else Txt("${(f.progress * 100).toInt()}%", size = Size.t2, weight = FontWeight.SemiBold, lines = 1)
            }
        }
        val kind = when (f.kind) { "sample" -> if (skipped) w.sampleSkipped else w.sample; "blocked" -> w.blockedFile; else -> "" }
        Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            if (kind.isNotEmpty()) Small(kind, color = if (f.kind == "blocked") colours.bad else colours.muted)
            if (skipped) { if (f.kind != "sample") Small(w.notDownloading) } else if (scarce) Small(w.available((f.availability * 100).toInt()))
        }
        if (!skipped && f.progress < 1) Progress(f.progress, Modifier.padding(top = 6.dp))
    }
}

/** What is in a download. [rest] leaves the episodes out, where they stand below already. */
@Composable
private fun TorrentFiles(d: Download, rest: Boolean) {
    val files = fetchList<TorrentFile>("/downloads/${d.id}/files", 3000)
    var more by remember { mutableStateOf(false) }
    val list = files.data
    when {
        list == null -> files.error?.let { Small(w.filesUnavailable(it)) } ?: Spinner()
        list.isEmpty() -> Small(w.waitingFiles)
        else -> {
            val sorted = sortFiles(d.mediaType == MOVIE, list)
            val others = sorted.more.flatMap { it.second }
            sorted.main.filter { !rest || it.episodes.isEmpty() }.forEachIndexed { i, f -> FileRow(f, i == 0) }
            if (others.isNotEmpty()) Drawer("${if (sorted.main.isEmpty()) Count.files(others.size) else Count.otherFiles(others.size)}, ${sizeOr0(others.sumOf { it.size })}", more, { more = !more }, small = true) {
                sorted.more.forEach { (folder, inside) ->
                    if (folder.isNotEmpty()) Small(folder, Modifier.padding(top = 10.dp, bottom = 4.dp), weight = FontWeight.SemiBold)
                    inside.forEachIndexed { i, f -> FileRow(f, i == 0) }
                }
            }
        }
    }
}

@Composable
private fun TorrentDetails(d: Download, rest: Boolean) = Column(Modifier.padding(top = 6.dp, bottom = 8.dp).fillMaxWidth().clip(rounded).background(colours.card).padding(horizontal = 18.dp, vertical = 16.dp)) {
    var open by remember { mutableStateOf(false) }
    val format = LocalApp.current.format
    val t = d.live
    TorrentFiles(d, rest)
    Drawer(w.technical, open, { open = !open }, small = true) {
        Facts(
            listOf(w.indexer to d.indexer, w.score to "${d.score}") +
                (if (t == null) emptyList() else listOf(
                    w.seedersPeers to "${t.num_seeds}${Strings.Common.and}${t.num_leechs}", w.ratio to fixed(t.ratio, 2),
                    w.downloaded to w.ofSize(sizeOr0(t.downloaded), bytes(t.size)), w.upload to speed(t.upspeed),
                )) + listOf(w.added to format.dateTime(d.addedAt), w.updated to format.dateTime(d.updatedAt)) +
                (if (t == null) emptyList() else listOf(w.category to t.category, w.state to t.state)) +
                listOf(w.savePath to d.savePath.ifEmpty { t?.save_path.orEmpty() }, w.contentPath to d.contentPath.ifEmpty { t?.content_path.orEmpty() }, w.infoHash to d.infoHash),
        )
    }
}

// ------------------------------------------------------------ one download

/** Everything about one download and what can be done with it. In a group ([inGroup]) it leaves out what its row says. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DownloadItem(d: Download, compact: Boolean = false, inGroup: Boolean = false, reload: suspend () -> Unit) {
    val app = LocalApp.current
    val c = colours
    var open by remember(d.id) { mutableStateOf(false) }
    val doing = app.doing[d.id]
    fun act(action: String, words: String, done: String? = null) = app.act(listOf(d.id), words, reload) {
        app.client.post("/downloads/${d.id}/$action")
        done?.let { app.toast(it) }
    }
    val t = d.live
    val active = d.status == "downloading" || d.status == "queued"
    val ends = app.format.finish(d) != null
    val trouble = d.inTrouble && !inGroup
    // The bar says it all while it just downloads; the line names other states.
    val plain = active && t?.state == "downloading" && !d.inTrouble
    val frame = when {
        inGroup -> Modifier.padding(bottom = 6.dp)
        trouble -> Modifier.lineTop(c.bad, 6.dp).padding(top = 13.dp, bottom = 12.dp)
        else -> Modifier.lineTop(c.line).padding(top = 18.dp, bottom = 12.dp)
    }
    Column(Modifier.fillMaxWidth().then(frame)) {
        if (!compact && !inGroup) Row(Modifier.fillMaxWidth().padding(bottom = 12.dp).tap { app.go("/media/${d.mediaId}") }, Arrangement.spacedBy(14.dp)) {
            Thumb(d.posterPath)
            Column(Modifier.weight(1f)) {
                Strong(d.mediaTitle.ifEmpty { w.unknownTitle })
                if (d.season != null) Small(d.episodeLabel, color = LocalInk.current)
            }
        }
        if (!inGroup) TrackOf(d, Modifier.padding(bottom = 10.dp))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(24.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (compact && d.season != null) Small(d.episodeLabel, weight = FontWeight.SemiBold, color = LocalInk.current)
            if (!plain || !ends) Small(d.stateLabel, weight = FontWeight.SemiBold, color = LocalInk.current)
            if (active && !d.isPaused && ends) Small(w.left(timeLeft(d.eta)))
            if (active && t != null && t.dlspeed > 0) Small(w.down(speed(t.dlspeed)))
            if (d.size > 0) Small(bytes(d.size))
            if (active && t != null) Small(Count.seeders(t.num_seeds))
        }
        if (d.error.isNotEmpty()) ErrorLine(d.error)
        Row(Modifier.fillMaxWidth().heightIn(min = 32.dp).tap { open = !open }, Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
            Icon(if (open) "open" else "right", 14.dp, color = c.muted)
            Small(d.title, Modifier.weight(1f), lines = if (open) Int.MAX_VALUE else 1)
        }
        if (open) TorrentDetails(d, inGroup && d.isPack)
        Row(Modifier.fillMaxWidth().padding(top = 2.dp).bleed(7.dp), Arrangement.spacedBy(2.dp), Alignment.CenterVertically) {
            if (doing != null) Control("", doing, busy = true) {}
            else if (d.status == "completed") Control("down", w.importNow) { act("import", w.importing) }
            else if (active) if (d.isPaused) Control("play", w.resume) { act("resume", w.resuming) } else Control("pause", w.pause) { act("pause", w.pausing) }
            Box(Modifier.weight(1f))
            if (!inGroup) Control("x", w.cancel, true) { app.cancel(Cancelling.one(d)) }
            MenuBtn(
                Strings.Common.moreFor(d.mediaTitle.ifEmpty { d.title }),
                listOf(
                    if (app.can(Permission.LIBRARY)) MenuItem(w.move, "out") { app.moveDownload(d) } else null,
                    if (!active) null else if (t?.force_start == true) MenuItem(w.unforce, "fast") { act("unforce", w.unforcing) } else MenuItem(w.force, "fast", w.forceHint) { act("force", w.forcing) },
                    if (active) MenuItem(w.top, "top") { act("top", w.topping, w.topped) } else null,
                    if (active) MenuItem(w.peers, "refresh") { act("reannounce", w.findingPeers, w.askedPeers) } else null,
                    MenuItem(w.check, "check") { act("recheck", w.startingCheck, w.checkStarted) },
                ),
                small = true, enabled = doing == null,
            )
        }
    }
}

@Composable
private fun ErrorLine(text: String) = Row(Modifier.padding(top = 6.dp), Arrangement.spacedBy(8.dp)) {
    Icon("warn", 16.dp, Modifier.padding(top = 2.dp), colours.bad)
    Small(text, Modifier.weight(1f), colours.bad, weight = FontWeight.SemiBold)
}

@Composable
private fun Control(icon: String, label: String, danger: Boolean = false, busy: Boolean = false, onTap: () -> Unit) = BtnBox(kind = if (danger) Kind.PLAIN_DANGER else Kind.PLAIN, height = Size.c1, padding = 7.dp, busy = busy, onTap = onTap) {
    if (busy) SmallSpinner(16.dp) else Icon(icon, 16.dp)
    Txt(label, size = Size.t2, weight = FontWeight.SemiBold, lines = 1)
}

// ------------------------------------------------------------ a series

@Composable
private fun phases(items: List<Download>): AnnotatedString {
    val format = LocalApp.current.format
    val bad = colours.bad
    val counts = items.groupingBy { it.phase(format) }.eachCount()
    return buildAnnotatedString {
        Phase.entries.filter { it in counts }.forEachIndexed { i, p ->
            if (i > 0) append(", ")
            if (p.bad) withStyle(SpanStyle(bad)) { append(p.count(counts.getValue(p))) } else append(p.count(counts.getValue(p)))
        }
    }
}

/** How far each episode of a season pack is. They are files of one download, so there is nothing to do to one alone. */
@Composable
private fun PackEpisodes(d: Download) {
    val answer = fetchList<TorrentFile>("/downloads/${d.id}/files", 3000)
    val files = answer.data.orEmpty().filter { it.episodes.isNotEmpty() }.sortedBy { it.episodes[0] }
    val error = answer.error
    if (files.isEmpty()) {
        Small(if (error != null) w.episodesUnavailable(error) else if (answer.data == null) w.loadingEpisodes else if (answer.data!!.isEmpty()) w.waitingFiles else w.unknownEpisodes)
        return
    }
    files.forEach { f ->
        val state = when {
            f.ready -> Strings.Status.available
            f.progress >= 1 -> w.stateDownloaded
            f.priority == 0 -> w.skipped
            d.isPaused -> w.paused
            f.progress > 0 -> w.stateDownloading
            else -> Strings.Home.waiting
        }
        Row(Modifier.fillMaxWidth().lineTop(colours.line).heightIn(min = Size.c2).padding(vertical = 5.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
            Head(numbers(f.episodes), Modifier.widthIn(min = 34.dp), weight = FontWeight.ExtraBold)
            Track((f.progress * 100).toInt(), f.ready || state == w.stateDownloaded || state == w.stateDownloading, state, episodeWords(f.episodes), Modifier.weight(1f), low = true)
        }
    }
    val without = d.episodes - files.flatMap { it.episodes }.toSet()
    if (without.isNotEmpty()) Small(w.noFileFor(episodeWords(without)))
}

@Composable
private fun EpisodeRow(d: Download, reload: suspend () -> Unit) {
    val app = LocalApp.current
    var open by remember(d.id) { mutableStateOf(false) }
    Column(Modifier.lineTop(colours.line)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Row(Modifier.weight(1f).heightIn(min = Size.c2).tap { open = !open }.padding(vertical = 5.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                Head(d.episodeNumbers, Modifier.widthIn(min = 34.dp), weight = FontWeight.ExtraBold)
                TrackOf(d, Modifier.weight(1f), low = true)
            }
            IconBtn("x", "${w.cancel} ${episodeWords(d.episodes)}", kind = Kind.PLAIN_DANGER) { app.cancel(Cancelling.one(d)) }
        }
        if (open) DownloadItem(d, inGroup = true, reload = reload)
        if (open && d.isPack) PackEpisodes(d)
    }
}

@Composable
private fun SeasonDownloads(season: Int, items: List<Download>, only: Boolean, first: Boolean, reload: suspend () -> Unit) {
    val app = LocalApp.current
    var open by rememberSaveable(items[0].mediaId, season) { mutableStateOf(false) }
    val pack = items.singleOrNull()?.takeIf { it.isPack }
    Column(if (first) Modifier else Modifier.lineTop(colours.line)) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
            Row(Modifier.weight(1f).heightIn(min = 60.dp).tap { open = !open }.padding(vertical = 6.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                Icon(if (open) "open" else "right", 16.dp)
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Head(seasonName(season), size = Size.h4)
                    val text = if (pack == null) phases(items) else buildAnnotatedString {
                        append(if (pack.episodes.isEmpty()) w.seasonPack else w.packEpisodes(Count.episodes(pack.episodes.size)))
                        append(", ")
                        val end = if (pack.isPaused) null else app.format.finish(pack)
                        if (end != null) append(w.readyAt(app.format.finishAt(end))) else append(phases(items))
                    }
                    Txt(text, size = Size.t2, color = colours.muted)
                }
            }
            if (!only) Control("x", w.cancel, true) { app.cancel(Cancelling.season(items, season)) }
        }
        if (!open && pack != null && pack.error.isNotEmpty()) ErrorLine(pack.error)
        if (open) Column(Modifier.padding(start = 26.dp, bottom = 10.dp)) {
            if (pack != null) { DownloadItem(pack, inGroup = true, reload = reload); PackEpisodes(pack) }
            else items.sortedWith(compareBy({ it.episodes.firstOrNull() ?: 0 }, { -it.id })).forEach { EpisodeRow(it, reload) }
        }
    }
}

/** Every download of one series, with what you do to all of them in its head. */
@Composable
private fun SeriesDownloads(items: List<Download>, reload: suspend () -> Unit) {
    val app = LocalApp.current
    val format = app.format
    val d = items[0]
    val seasons = items.map { it.season ?: 0 }.distinct().sortedDescending()
    val size = items.sumOf { it.size }
    val active = items.filter { it.status != "completed" }
    val running = active.filter { !it.isPaused }
    val ends = running.mapNotNull { format.finish(it) }.sorted()
    val label = if (ends.isEmpty()) (if (running.isNotEmpty() || active.isEmpty()) format.finishText(running.firstOrNull() ?: d) else w.paused)
        else format.finishLabel(ends[0]).let { if (active.size > 1) w.next(it) else it }
    val done = if (size > 0) items.sumOf { it.progress * it.size } / size else items.sumOf { it.progress } / items.size
    Column(Modifier.fillMaxWidth().lineTop(colours.line).padding(top = 18.dp, bottom = 12.dp)) {
        Row(Modifier.fillMaxWidth().padding(bottom = 12.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
            Row(Modifier.weight(1f).tap { app.go("/media/${d.mediaId}") }, Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                Thumb(d.posterPath)
                Column {
                    Strong(d.mediaTitle)
                    Small(listOf(seasonsText(seasons), if (items.size > 1) Count.downloads(items.size) else "", bytes(size)).filter { it.isNotEmpty() }.joinToString(", "))
                }
            }
            Row {
                val doing = app.doingAll(running.ifEmpty { active })
                if (active.isNotEmpty()) IconBtn(if (running.isEmpty()) "play" else "pause", doing ?: if (running.isEmpty()) w.resumeAll else w.pauseAll, kind = Kind.PLAIN, busy = doing != null) {
                    app.pauseMany(running.ifEmpty { active }, running.isEmpty(), reload)
                }
                IconBtn("x", w.cancel, kind = Kind.PLAIN_DANGER) { app.cancel(Cancelling.all(items)) }
            }
        }
        Track((done * 100).toInt(), ends.isNotEmpty(), label, d.mediaTitle, Modifier.padding(bottom = 10.dp))
        seasons.forEachIndexed { i, s -> SeasonDownloads(s, items.filter { (it.season ?: 0) == s }, seasons.size == 1, i == 0, reload) }
    }
}

@Composable
fun DownloadGroup(items: List<Download>, reload: suspend () -> Unit) =
    if (items.size > 1 || items[0].isPack) SeriesDownloads(items, reload) else DownloadItem(items[0], reload = reload)

// ------------------------------------------------------------ the page

@Composable
fun DownloadsPage(route: String) {
    val app = LocalApp.current
    val format = app.format
    val downloads = fetchList<Download>("/downloads?status=queued,downloading,completed", 3000)
    val transfer = fetch<Transfer>("/transfer", 3000)
    var filter by rememberSaveable { mutableStateOf(DownloadFilter.ALL) }
    var showHistory by rememberSaveable { mutableStateOf("history=" in route) }
    var kind by rememberSaveable { mutableStateOf(HistoryFilter.ALL) }
    var limit by rememberSaveable { mutableStateOf(100) }
    val history = fetchList<HistoryLine>(if (showHistory) historyPath(kind, limit) else null, 15_000, keep = true)
    val list = downloads.data?.sortedBy { format.finish(it)?.toEpochMilliseconds() ?: Long.MAX_VALUE }
    val counts = DownloadFilter.entries.associateWith { f -> list.orEmpty().count(f.fits) }
    // A view that emptied itself goes back to all.
    val view = if (counts.getValue(filter) > 0) filter else DownloadFilter.ALL
    PageList {
        item {
            PageHead(Page.DOWNLOADS.label, if (list != null && list.isEmpty()) w.nothing else null)
            Btn(Strings.Blocked.title, Modifier.padding(bottom = 16.dp)) { app.go("/downloads/blocked") }
        }
        item {
            transfer.data?.takeIf { it.connection_status.isNotEmpty() }?.let { t ->
                val near = list.orEmpty().filter { !it.isPaused }.mapNotNull { format.finish(it) }.filter { (it - format.now()).inWholeHours < 24 }
                Column(Modifier.padding(bottom = 16.dp)) {
                    val down = w.down(speed(t.dl_info_speed))
                    val up = w.up(speed(t.up_info_speed))
                    Txt(emphasised(down + (if (t.dl_rate_limit > 0) w.limit(speed(t.dl_rate_limit)) else "") + w.across(Count.downloads(counts.getValue(DownloadFilter.RUNNING))), down))
                    Txt(emphasised(up + if (t.up_rate_limit > 0) w.limit(speed(t.up_rate_limit)) else "", up))
                    if (t.connection_status == "disconnected") Txt(w.noConnection, color = colours.bad)
                    if (near.size > 1) format.finishAt(near.max()).let { Txt(emphasised(w.lastReady(it), it)) }
                }
            }
            val active = list.orEmpty().filter { it.status != "completed" }
            if (active.isNotEmpty()) {
                val resume = active.all { it.isPaused }
                val todo = active.filter { resume || !it.isPaused }
                val doing = app.doingAll(todo)
                Btn(doing ?: if (resume) w.resumeAll else w.pauseAll, Modifier.padding(bottom = 16.dp), icon = if (resume) "play" else "pause", busy = doing != null) { app.pauseMany(todo, resume, downloads::reload) }
            }
            if (list.orEmpty().size > 1) Chips(DownloadFilter.entries.map { it to it.label }, view, Modifier.padding(bottom = 20.dp), counts) { filter = it }
        }
        item {
            downloads.error?.let { ErrorBox(it) }
            if (downloads.waiting) SkeletonRows(5, 120.dp)
        }
        if (list != null) item { AttentionList() }
        items(grouped(list.orEmpty().filter(view.fits)), { "d${it[0].id}" }) { DownloadGroup(it, downloads::reload) }
        if (!downloads.waiting) {
            item { Drawer(Strings.Title.history, showHistory, { showHistory = !showHistory }) {} }
            if (showHistory) historyList(history, kind, { kind = it }, limit) { limit += 100 }
        }
    }
}
