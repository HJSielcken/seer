package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.DeleteFiles
import nl.sielcken.seer.core.model.DeletedFiles
import nl.sielcken.seer.core.model.Episode
import nl.sielcken.seer.core.model.EpisodeKey
import nl.sielcken.seer.core.model.FileDetails
import nl.sielcken.seer.core.model.JellyfinFile
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.ManagedFile
import nl.sielcken.seer.core.model.ManagedFiles
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.MediaFile
import nl.sielcken.seer.core.model.Movable
import nl.sielcken.seer.core.model.MovePlace
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.episodeCode
import nl.sielcken.seer.core.model.facts
import nl.sielcken.seer.core.model.fileTitle
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.on
import nl.sielcken.seer.core.model.seasonName
import nl.sielcken.seer.core.model.sizeOr0
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.trackLanguage

private val w = Strings.Files

private val ManagedFile.name get() = path.substringAfterLast('/')
private val ManagedFile.season get() = episodes.firstOrNull()?.season ?: 0
private val ManagedFile.whole get() = size + extras.sumOf { it.size }

/** The file Jellyfin has for a movie without files in seer: under another title, from where [onMove] brings it here, or out of reach. */
@Composable
fun JellyfinFileRow(f: JellyfinFile, onOpen: () -> Unit = {}, onMove: () -> Unit) = Column(Modifier.lineTop(colours.line).padding(vertical = 12.dp), Arrangement.spacedBy(8.dp)) {
    val app = LocalApp.current
    PathText(f.path)
    if (f.mediaId == 0L) { Small(w.jellyfinLost, color = LocalInk.current); return@Column }
    val title = if (f.year > 0) "${f.title} (${f.year})" else f.title
    Txt(emphasised(w.listedUnder(bytes(f.size), title), title), Modifier.tap { onOpen(); app.go("/media/${f.mediaId}") }, Size.t2)
    Btn(w.moveHere, icon = "down", onTap = onMove)
}

@Composable
fun PathText(path: String) = Txt(path, size = Size.t2, family = FontFamily.Monospace)

/** Brings the file of a movie here from the title it is at. */
fun App.moveHere(media: Media, f: JellyfinFile) = moveTo(
    MoveQuestion(MovePlace(MOVIE, f.tmdbId, f.title, f.year), listOf(Movable(f.path, id = f.id)), "/media/${f.mediaId}/files/move", keeps = !f.only, here = MovePlace(MOVIE, media.tmdbId, media.title, media.year)),
)

/** Choose files of a title, and move them to another, delete them from disk, or see what is in them. */
fun App.manageFiles(media: Media, episodes: List<Episode>, downloads: Int) = show { sheet -> ManageFiles(sheet, media, episodes, downloads, null) }

/** Asks whether to delete files that were chosen in the list on the title's page. */
fun App.deleteFiles(media: Media, episodes: List<Episode>, downloads: Int, files: List<MediaFile>) = show { sheet -> ManageFiles(sheet, media, episodes, downloads, files.map { it.id }.toSet()) }

/** Asks which title [chosen] files really are of, and moves them there. */
fun App.moveFiles(media: Media, all: List<MediaFile>, chosen: List<MediaFile>) = move(media, all.size, (all - chosen.toSet()).flatMap { it.episodes }, chosen.flatMap { it.episodes }, chosen.map { Movable(it.path, it.release, it.id) })

/** [kept] are the episodes of the files that stay: another version of the same movie or episodes stays. */
private fun App.move(media: Media, all: Int, kept: List<EpisodeKey>, lost: List<EpisodeKey>, chosen: List<Movable>) = moveTo(
    MoveQuestion(
        MovePlace(media.type, media.tmdbId, media.title, media.year), chosen, "/media/${media.id}/files/move",
        keeps = media.type == MOVIE && chosen.size < all, lose = lost.distinct() - kept.toSet(),
    ),
)

@Composable
private fun ManageFiles(sheet: Sheet, media: Media, episodes: List<Episode>, downloads: Int, doomed: Set<Long>?) {
    val app = LocalApp.current
    val movie = media.type == MOVIE
    val answer = fetch<ManagedFiles>("/media/${media.id}/files", fresh = true)
    val data = answer.data
    val files = data?.files.orEmpty()
    var picked by remember { mutableStateOf(doomed) }
    val opened = remember { mutableStateMapOf<Int, Boolean>() }
    var confirming by remember { mutableStateOf(doomed != null) }
    var stop by remember { mutableStateOf(emptySet<Int>()) }
    var removeTitle by remember { mutableStateOf(false) }

    // A movie with one file leaves nothing to choose.
    val ids = picked ?: if (movie && files.size == 1) setOf(files[0].id) else emptySet()
    val chosen = files.filter { it.id in ids }
    fun toggle(list: List<ManagedFile>) { val own = list.map { it.id }.toSet(); picked = if (ids.containsAll(own)) ids - own else ids + own }
    val seasons = files.map { it.season }.distinct().sortedWith(compareBy({ it == 0 }, { it }))
    val everything = files.isNotEmpty() && chosen.size == files.size && data?.unknown.isNullOrEmpty()
    val dropping = everything && removeTitle
    // Torrents hold the same data. The server decides by the same rule.
    val torrents = data?.torrents.orEmpty().filter { t -> t.fileIds.any { it in ids } }
    val (going, staying) = torrents.partition { !it.shared && ids.containsAll(it.fileIds) }
    // Seasons that lose all their files, while auto-download is on for other episodes.
    val rest = if (movie) emptyList() else seasons.filter { s -> files.filter { it.season == s }.all { it.id in ids } }
        .map { s -> s to episodes.count { it.season == s && it.monitored && !it.hasFile } }.filter { it.second > 0 }

    fun delete() = app.launch {
        sheet.busy = true
        try {
            val body = DeleteFiles(ids.toList(), if (dropping) emptyList() else stop.filter { s -> rest.any { it.first == s } }, dropping)
            val r = SeerJson.decodeFromJsonElement<DeletedFiles>(app.client.post("/media/${media.id}/files/delete", SeerJson.encodeToJsonElement(body)))
            if (r.problems.isNotEmpty()) app.toast(r.problems.joinToString(" "), true)
            if (r.deleted > 0) app.toast(if (r.removed) w.deletedTitle(Count.files(r.deleted), media.title) else w.deleted(Count.files(r.deleted)))
            sheet.close()
            if (r.removed) { app.client.forget(); app.go("/library") }
        } finally { sheet.busy = false }
    }
    fun move() {
        sheet.close()
        app.move(media, files.size, files.filter { it.id !in ids }.flatMap { it.episodes }, chosen.flatMap { it.episodes }, chosen.map { Movable(it.path, it.release, it.id) })
    }

    val row: @Composable (ManagedFile) -> Unit = { f ->
        val e = f.episodes.firstOrNull()
        val label = if (movie || e == null) f.name else {
            val title = episodes.find { it.season == e.season && it.episode == e.episode }?.title.orEmpty().ifEmpty { f.name }
            "${f.episodes.joinToString(Strings.Common.and) { "${it.episode}" }}. $title"
        }
        Row(Modifier.fillMaxWidth().lineTop(colours.line), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
            Row(Modifier.weight(1f).tap(role = Role.Checkbox) { toggle(listOf(f)) }.padding(vertical = 10.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                CheckMark(f.id in ids)
                Column(Modifier.weight(1f)) {
                    Strong(label)
                    if (f.missing) Small(w.goneFromDisk) else if (!movie && f.extras.isNotEmpty()) Small(w.withExtras(Count.extraFiles(f.extras.size)))
                }
                if (!f.missing) Small(bytes(f.size), lines = 1)
            }
            if (!f.missing) Box(
                Modifier.size(44.dp).offset(x = 12.dp).tap(label = Strings.FileDetails.of(label)) {
                    app.fileDetails(f.id, fileTitle(media.title, f.episodes))
                }.semantics { contentDescription = Strings.FileDetails.of(label) },
                Alignment.Center,
            ) { Icon("info", 20.dp, color = colours.muted, stroke = 1.5f) }
        }
    }

    SheetFrame(
        sheet, if (confirming) w.deleteSure(Count.files(if (data == null) ids.size else chosen.size)) else Strings.Title.manageFiles, if (confirming) w.cantUndo(media.title) else media.title,
        foot = if (files.isEmpty()) null else ({
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Strong(if (chosen.isEmpty()) w.nothingChosen else "${Count.files(chosen.size)}, ${sizeOr0(chosen.sumOf { it.whole })}", Modifier.weight(1f), size = Size.t2)
                if (confirming) {
                    Btn(if (doomed != null) Strings.Common.cancel else Strings.Common.back, enabled = !sheet.busy) { if (doomed != null) sheet.close() else confirming = false }
                    Btn(if (sheet.busy) w.deleting else w.deleteFiles(Count.files(chosen.size)), kind = Kind.DELETE, enabled = !sheet.busy && chosen.isNotEmpty()) { delete() }
                } else {
                    Btn(w.moveMenu, icon = "out", enabled = chosen.isNotEmpty() && chosen.none { it.missing }) { move() }
                    Btn(w.deleteMenu, kind = Kind.DANGER, icon = "trash", enabled = chosen.isNotEmpty()) { confirming = true }
                }
            }
        }),
    ) {
        answer.error?.let { ErrorBox(it) }
        if (answer.waiting) Spinner(Modifier.align(Alignment.CenterHorizontally))
        if (data == null) return@SheetFrame
        data.jellyfin?.let { f -> JellyfinFileRow(f, { sheet.close() }) { sheet.close(); app.moveHere(media, f) } }
        if (files.isEmpty() && data.jellyfin == null) Txt(w.cantFind(media.title))
        when {
            confirming -> {
                if (!dropping) Txt(if (movie) w.autoOffMovie else w.autoOffEpisodes, Modifier.padding(bottom = 10.dp))
                going.forEach { Txt(w.alsoTorrent(it.name), Modifier.padding(bottom = 10.dp)) }
                staying.forEach { Warn(if (it.shared) w.torrentMayStay(it.name) else w.torrentStays(it.name)) }
                if (data.torrentError.isNotEmpty()) Warn(w.noTorrents)
                if (everything) CheckRow(if (downloads > 0) w.alsoRemoveCancel(media.title, Count.downloads(downloads)) else w.alsoRemove(media.title), removeTitle) { removeTitle = it }
                if (!dropping) rest.forEach { (s, n) -> CheckRow(w.alsoStop(seasonName(s).lowercase(), Count.episodes(n)), s in stop) { on -> stop = if (on) stop + s else stop - s } }
                Column(Modifier.padding(top = 14.dp)) {
                    chosen.forEach { f ->
                        DoomedRow(f.name, if (f.missing) w.goneFromDisk else bytes(f.size))
                        f.extras.forEach { DoomedRow(it.path.substringAfterLast('/'), bytes(it.size)) }
                    }
                }
            }
            movie -> files.forEach { row(it) }
            files.isNotEmpty() -> {
                Row(Modifier.fillMaxWidth().tap(role = Role.Checkbox) { toggle(files) }.padding(vertical = 10.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                    CheckMark(chosen.size == files.size, chosen.isNotEmpty())
                    Strong(w.wholeSeries, Modifier.weight(1f))
                    Small(bytes(files.sumOf { it.whole }), lines = 1)
                }
                seasons.forEach { s ->
                    val list = files.filter { it.season == s }
                    val n = list.count { it.id in ids }
                    val open = opened[s] ?: (seasons.size == 1)
                    Row(Modifier.fillMaxWidth().lineTop(colours.edge, 2.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                        Box(Modifier.tap(role = Role.Checkbox, label = w.allOf(seasonName(s))) { toggle(list) }.semantics { contentDescription = w.allOf(seasonName(s)) }) { CheckMark(n == list.size, n > 0) }
                        Row(Modifier.weight(1f).heightIn(min = Size.c3).tap { opened[s] = !open }.padding(vertical = 6.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
                            Head(seasonName(s), size = Size.h4)
                            Small(if (n > 0) w.chosen(n, Count.files(list.size)) else Count.files(list.size), Modifier.weight(1f))
                            Small(bytes(list.sumOf { it.whole }), lines = 1)
                            Icon(if (open) "open" else "right")
                        }
                    }
                    if (open) Column(Modifier.padding(start = 38.dp)) { list.forEach { row(it) } }
                }
            }
        }
        if (!confirming && files.isNotEmpty() && data.unknown.isNotEmpty()) {
            val some = data.unknown.take(6).joinToString(", ") { episodeCode(it.season, it.episode) }
            Small(w.unknown(if (data.unknown.size > 6) "$some ${Strings.Subtitles.andMore(data.unknown.size - 6)}" else some), Modifier.padding(top = 14.dp))
        }
    }
}

@Composable
private fun DoomedRow(name: String, size: String) = Row(Modifier.fillMaxWidth().lineTop(colours.line).padding(vertical = 8.dp), Arrangement.spacedBy(14.dp)) {
    Txt(name, Modifier.weight(1f))
    Small(size, lines = 1)
}

@Composable
fun Warn(text: String, modifier: Modifier = Modifier) = Row(modifier.padding(bottom = 10.dp), Arrangement.spacedBy(10.dp)) {
    Icon("warn", 18.dp, Modifier.padding(top = 2.dp))
    Txt(text, Modifier.weight(1f))
}

// ------------------------------------------------------------ what is in a file

fun App.fileDetails(id: Long, title: String) = show { sheet ->
    val f = Strings.FileDetails
    val answer = fetch<FileDetails>("/files/$id/details", fresh = true)
    SheetFrame(sheet, f.title, title) {
        answer.error?.let { ErrorBox(it) }
        if (answer.waiting) Spinner(Modifier.align(Alignment.CenterHorizontally))
        val d = answer.data ?: return@SheetFrame
        if (d.problem.isNotEmpty()) Txt(d.problem)
        d.video.forEachIndexed { i, v -> Part(f.video, i == 0); Facts(v.facts) }
        if (d.problem.isEmpty()) {
            Part(f.sound, d.video.isEmpty())
            Tracks(f.noSound, d.audio.map { Triple(trackLanguage(it.language), it.title, it.line) })
            Part(f.subtitles)
            Tracks(f.noSubtitles, d.subtitles.map { Triple(trackLanguage(it.language), it.title, it.line) })
        }
        Part(f.file)
        Facts(d.facts(format))
    }
}

@Composable
private fun Part(title: String, first: Boolean = false) = Head(title, Modifier.padding(top = if (first) 0.dp else 22.dp, bottom = 8.dp), Size.h4)

/** The sound or the subtitles: the language, and what it is under it. */
@Composable
private fun Tracks(none: String, list: List<Triple<String, String, String>>) {
    if (list.isEmpty()) Txt(none, color = colours.muted)
    list.forEachIndexed { i, (language, title, line) ->
        Column(Modifier.fillMaxWidth().then(if (i > 0) Modifier.lineTop(colours.line).padding(top = 8.dp) else Modifier).padding(bottom = 8.dp)) {
            Txt(buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(language) }
                if (title.isNotEmpty()) withStyle(SpanStyle(colours.muted)) { append(" $title") }
            })
            if (line.isNotEmpty()) Small(line, color = LocalInk.current)
        }
    }
}
