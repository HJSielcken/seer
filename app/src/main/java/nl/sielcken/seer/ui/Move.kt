package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.EpisodeKey
import nl.sielcken.seer.core.model.EpisodePlace
import nl.sielcken.seer.core.model.FileNames
import nl.sielcken.seer.core.model.FoundPage
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.Movable
import nl.sielcken.seer.core.model.Move
import nl.sielcken.seer.core.model.MoveFile
import nl.sielcken.seer.core.model.MovePlace
import nl.sielcken.seer.core.model.MoveTarget
import nl.sielcken.seer.core.model.Moved
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Status
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.TorrentFile
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.at
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.capital
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.libraryFirst
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.match
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.placeText
import nl.sielcken.seer.core.model.places
import nl.sielcken.seer.core.model.seasonName
import nl.sielcken.seer.core.model.typeName
import nl.sielcken.seer.core.model.yearText

private val w = Strings.Move

/**
 * Moving files, or a running download, to the title they really are.
 *
 * - [keeps] whether [from] keeps a file, so there is nothing to search again
 * - [here] the title a movie file goes to, when that is known already. Then it asks whether [from] goes, instead of
 *   whether to search for it again
 * - [running] they belong to a download that isn't in the library yet
 * - [lose] the episodes [from] loses; [whole] when those are a whole season
 */
class MoveQuestion(
    val from: MovePlace, val files: List<Movable>, val post: String, val keeps: Boolean = false, val here: MovePlace? = null, val running: Boolean = false,
    val lose: List<EpisodeKey> = emptyList(), val whole: Boolean = false,
)

fun App.moveTo(q: MoveQuestion) = show { sheet -> MoveSheet(sheet, q) }

fun App.moveDownload(d: Download) = show { sheet ->
    val files = fetchList<TorrentFile>("/downloads/${d.id}/files")
    val list = files.data
    if (list == null) SheetFrame(sheet, w.which, d.title) { files.error?.let { ErrorBox(it) } ?: Spinner(Modifier.align(Alignment.CenterHorizontally)) }
    else {
        val question = remember {
            val videos = list.filter { it.kind == "video" }.map { Movable(it.name, d.title, name = it.name) }
            // Without a list yet it can only be a movie, which needs none.
            MoveQuestion(
                MovePlace(d.mediaType, d.tmdbId, d.mediaTitle, d.mediaYear), videos.ifEmpty { listOf(Movable(d.title, d.title)) }, "/downloads/${d.id}/move",
                keeps = d.upgrade, running = true, lose = d.episodes.map { EpisodeKey(d.season ?: 0, it) }, whole = d.episodes.size > 1,
            )
        }
        MoveSheet(sheet, question)
    }
}

private enum class MoveStep { TITLE, EPISODES, FILE, CONFIRM }

@Composable
private fun MoveSheet(sheet: Sheet, q: MoveQuestion) {
    val app = LocalApp.current
    var step by remember { mutableStateOf(if (q.here != null) MoveStep.CONFIRM else MoveStep.TITLE) }
    var to by remember { mutableStateOf(q.here) }
    var target by remember { mutableStateOf<MoveTarget?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var places by remember { mutableStateOf(emptyMap<String, EpisodePlace>()) }
    var file by remember { mutableStateOf<Movable?>(null) } // whose episode is being chosen
    var keepBoth by remember { mutableStateOf(false) }
    var searchAgain by remember { mutableStateOf(true) }
    var removing by remember { mutableStateOf(false) }

    LaunchedEffect(to) {
        val t = to ?: return@LaunchedEffect
        target = null; error = null
        try {
            val answer = app.client.get<MoveTarget>("/library/target?type=${t.type}&tmdbId=${t.tmdbId}")
            val there = answer.episodes.map { EpisodeKey(it.season, it.episode) }.toSet()
            places = q.files.mapNotNull { f -> FileNames.episodes(f.path)?.takeIf { there.containsAll(it.keys) }?.let { f.path to it } }.toMap()
            target = answer
        } catch (e: CancellationException) { throw e } catch (e: Exception) { error = problem(e) }
    }

    val place = to
    if (step == MoveStep.TITLE || place == null) {
        PickTitle(sheet, q) { to = it; step = if (it.type == SERIES) MoveStep.EPISODES else MoveStep.CONFIRM }
        return
    }
    val one = q.files.size == 1
    val tv = place.type == SERIES
    val chosen = if (tv) q.files.filter { it.path in places } else q.files
    val keys = if (tv) chosen.flatMap { places.getValue(it.path).keys } else emptyList()
    val twice = keys.distinct().size != keys.size
    val t = target
    val about = if (one) q.files[0].base else Count.files(q.files.size)

    if (step != MoveStep.CONFIRM) {
        val single = one || step == MoveStep.FILE
        val current = if (one) q.files[0] else file
        SheetFrame(
            sheet, if (single) w.whichEpisode else w.match, if (step == MoveStep.FILE) file?.base else if (one) "${place.named}. $about" else place.named, fill = true,
            foot = {
                if (step == MoveStep.FILE) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Btn(if (q.running) w.dontUse else w.leave, Modifier.weight(1f), Kind.PLAIN) { file?.let { places = places - it.path }; step = MoveStep.EPISODES }
                    Btn(Strings.Common.done, Modifier.weight(1f), Kind.PRIMARY) { step = MoveStep.EPISODES }
                } else {
                    Strong(if (twice) w.twoSame else if (one) (places[q.files[0].path]?.let { capital(placeText(it.keys)) } ?: Strings.Files.nothingChosen) else w.matched(chosen.size, q.files.size))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Btn(Strings.Common.back, Modifier.weight(1f), Kind.PLAIN) { step = MoveStep.TITLE }
                        Btn(Strings.Common.next, Modifier.weight(1f), Kind.PRIMARY, enabled = chosen.isNotEmpty() && !twice) { step = MoveStep.CONFIRM }
                    }
                }
            },
        ) {
            error?.let { ErrorBox(it) }
            if (t == null) { if (error == null) Spinner(Modifier.align(Alignment.CenterHorizontally)) }
            else if (single && current != null) PickEpisode(t, places[current.path]) { places = places + (current.path to it) }
            else q.files.forEach { f ->
                val at = places[f.path]
                MoveRow({ file = f; step = MoveStep.FILE }) {
                    Column(Modifier.weight(1f)) {
                        Strong(at?.label(t) ?: if (q.running) w.notUsed else w.stays, color = if (at == null) colours.muted else LocalInk.current)
                        Small(f.base)
                    }
                    Icon("right")
                }
            }
        }
        return
    }

    val same = tv && q.from.type == SERIES && q.from.tmdbId == place.tmdbId
    // In the same series, what moves away doesn't stand in the way.
    val taken = t != null && if (tv) t.episodes.any { e -> EpisodeKey(e.season, e.episode).let { e.hasFile && it in keys && !(same && it in q.lose) } } else t.hasFile
    val lost = if (same) q.lose - keys.toSet() else q.lose
    val missing = q.here == null && !q.keeps && (q.from.type == MOVIE || lost.isNotEmpty())
    // Two movies can have the same name and year.
    val old = if (q.from.named == place.named) w.otherOne(q.from.named) else q.from.named
    fun move() = app.launch {
        sheet.busy = true
        try {
            val body = Move(
                place.type, place.tmdbId, (if (tv) chosen else q.files.take(1)).map { f -> MoveFile(f.id, f.name, places[f.path]?.season ?: 0, places[f.path]?.episodes.orEmpty()) },
                taken && !keepBoth, missing && searchAgain, removing,
            )
            val r = SeerJson.decodeFromJsonElement<Moved>(app.client.post(q.post, SeerJson.encodeToJsonElement(body)))
            if (r.problems.isNotEmpty()) app.toast(r.problems.joinToString(" "), true)
            val done = if (q.running) w.downloadMoved(place.named) else if (one) w.fileMoved(place.named) else w.filesMoved(Count.files(r.moved), place.named)
            app.toast(if (r.removed) w.movedAndGone(done, old) else done)
            if (r.removed) app.client.forget()
            sheet.close()
        } finally { sheet.busy = false }
    }
    SheetFrame(sheet, w.to(if (tv) "${place.named}, ${placeText(keys)}" else place.named), about) {
        error?.let { ErrorBox(it) }
        if (t == null && error == null) Spinner(Modifier.align(Alignment.CenterHorizontally))
        if (taken) {
            Txt(if (!tv) w.hasOne(place.named) else if (keys.size > 1) w.hasSome(place.named) else w.hasEpisode(place.named), Modifier.padding(bottom = 10.dp))
            SwitchRow(if (keys.size > 1) w.keepAll else w.keepBoth, keepBoth, Modifier.lineTop(colours.line).padding(vertical = 8.dp), if (keys.size > 1) w.ifOffMany else w.ifOffOne) { keepBoth = it }
        }
        if (t != null && missing) SwitchRow(w.searchAgain(if (q.from.type == MOVIE) old else "${q.from.named}, ${placeText(lost, q.whole && lost.size == q.lose.size)}"), searchAgain, Modifier.lineTop(colours.line).padding(top = 8.dp)) { searchAgain = it }
        if (t != null && q.here != null && !q.keeps) SwitchRow(w.removeOld(old), removing, Modifier.lineTop(colours.line).padding(top = 8.dp)) { removing = it }
        SheetActions {
            Btn(if (q.here != null) Strings.Common.cancel else Strings.Common.back, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) {
                if (q.here != null) sheet.close() else step = if (tv) MoveStep.EPISODES else MoveStep.TITLE
            }
            Btn(if (sheet.busy) w.moving else if (q.running) w.moveDownload else if (one) w.moveFile else w.moveFiles(Count.files(chosen.size)), Modifier.weight(1f), Kind.PRIMARY, enabled = !sheet.busy && t != null) { move() }
        }
    }
}

@Composable
private fun MoveRow(onTap: () -> Unit, enabled: Boolean = true, content: @Composable RowScope.() -> Unit) = Row(
    Modifier.fillMaxWidth().lineTop(colours.line).heightIn(min = 64.dp).alpha(if (enabled) 1f else .45f).tap(enabled, onTap = onTap).padding(vertical = 10.dp),
    Arrangement.spacedBy(14.dp), Alignment.CenterVertically, content = content,
)

@Composable
private fun PickTitle(sheet: Sheet, q: MoveQuestion, onPick: (MovePlace) -> Unit) {
    val single = q.files.size == 1 || q.running
    val known = remember { q.files[0].let { FileNames.guess(it.release.ifEmpty { it.base }) } }
    var typed by remember { mutableStateOf(known.first) }
    var term by remember { mutableStateOf(known.first) }
    LaunchedEffect(typed) { delay(350); term = typed.trim() }
    val answer = fetch<FoundPage>(if (term.isEmpty()) null else "/discover/search?hidden=1&q=${escaped(term)}", keep = true)
    val library = fetchList<Media>("/library?hidden=1")
    val found = if (term.isEmpty()) emptyList() else libraryFirst(library.data.orEmpty(), term, if (answer.waiting) null else answer.data?.results.orEmpty()).filter { single || it.type == SERIES }
    // The year in the file name tells titles with the same name apart.
    val results = found.sortedByDescending { known.second != 0 && it.year == known.second }
    SheetFrame(
        sheet, w.which, if (q.files.size == 1) q.files[0].base else Count.files(q.files.size), fill = true,
        bar = { SearchField(typed, if (single) Strings.Search.placeholder else Strings.Types.series) { typed = it } },
    ) {
        answer.error?.let { ErrorBox(it) }
        if (term.isNotEmpty() && results.isEmpty()) if (answer.waiting) Spinner(Modifier.align(Alignment.CenterHorizontally)) else if (answer.error == null) Txt(Strings.Search.nothing(term), color = colours.muted)
        results.forEach { r ->
            val here = r.type == MOVIE && q.from.type == MOVIE && r.tmdbId == q.from.tmdbId
            MoveRow({ onPick(MovePlace(r.type, r.tmdbId, r.title, r.year)) }, !here) {
                Thumb(r.posterPath)
                Column(Modifier.weight(1f)) {
                    Strong(r.title)
                    Small(listOf(typeName(r.type), yearText(r.year)).filter { it.isNotEmpty() }.joinToString(", ") + if (here) ". ${w.hasFile}" else "")
                }
                if (!here) { if (r.status.isEmpty()) Tag(w.notInLibrary) else Badge(r.status); Icon("right") }
            }
        }
    }
}

/** Chooses the episode of one file. */
@Composable
private fun PickEpisode(target: MoveTarget, at: EpisodePlace?, onPick: (EpisodePlace) -> Unit) {
    val seasons = remember(target) { target.episodes.map { it.season }.distinct().sortedWith(compareBy({ it == 0 }, { it })) }
    var season by remember { mutableStateOf(at?.season ?: seasons.firstOrNull() ?: 0) }
    Box(Modifier.padding(bottom = 14.dp)) {
        if (seasons.size > 4) Select(w.season, seasons.map { it to seasonName(it) }, season) { season = it }
        else Seg(seasons.map { it to seasonName(it) }, season, Modifier.fillMaxWidth(), fill = true) { season = it }
    }
    target.episodes.filter { it.season == season }.forEach { e ->
        Row(
            Modifier.fillMaxWidth().lineTop(colours.line).tap(role = Role.RadioButton) { onPick(EpisodePlace(season, listOf(e.episode))) }.padding(vertical = 10.dp),
            Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
        ) {
            RadioMark(at?.season == season && e.episode in at.episodes)
            Head("${e.episode}", Modifier.widthIn(min = 24.dp), weight = FontWeight.ExtraBold)
            Strong(e.title, Modifier.weight(1f))
            if (e.hasFile) Tag(Strings.Status.available, tone = Tone.READY)
        }
    }
}
