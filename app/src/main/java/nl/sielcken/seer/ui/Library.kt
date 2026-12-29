package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Better
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.LibraryFilter
import nl.sielcken.seer.core.model.LibrarySort
import nl.sielcken.seer.core.model.LibraryStatus
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.QualityFilter
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.extra
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.shown
import nl.sielcken.seer.core.model.stars
import nl.sielcken.seer.core.model.typeName
import nl.sielcken.seer.core.model.yearText

private val w = Strings.Library
private const val VIEW = "libraryView"

/** Whether auto-download is on, as the address has it. */
private val AUTO = mapOf("on" to true, "off" to false)

/** The value of [name] in the query of an address of the app. */
fun param(route: String, name: String): String =
    route.substringAfter('?', "").split('&').firstOrNull { it.startsWith("$name=") }?.substringAfter('=').orEmpty()

private fun filterOf(route: String) = LibraryFilter(
    param(route, "type"), LibraryStatus.entries.find { it.key == param(route, "status") }, param(route, "genre"), param(route, "from").toIntOrNull(), param(route, "to").toIntOrNull(),
    AUTO[param(route, "monitor")], param(route, "subtitles").isNotEmpty(), param(route, "show").isNotEmpty(), param(route, "quality"),
    QualityFilter.better(param(route, "better")),
)

@Composable
fun LibraryPage(route: String) {
    val app = LocalApp.current
    val library = fetchList<Media>("/library", 15_000)
    val filterState = rememberSaveable(stateSaver = filterSaver) { mutableStateOf(filterOf(route)) }
    var filter by filterState
    var sort by rememberSaveable { mutableStateOf(LibrarySort.entries.find { it.key == param(route, "sort") } ?: LibrarySort.NEWEST) }
    var words by rememberSaveable { mutableStateOf("") }
    var list by remember { mutableStateOf(app.platform.read(VIEW) == "list") }
    // Ids while selecting titles, else null.
    var picked by remember { mutableStateOf<Set<Long>?>(null) }
    var step by remember { mutableStateOf("") }
    val all = library.data
    val items = remember(all, filter, words, sort) { all.orEmpty().shown(filter, words, sort) }
    app.platform.Back(picked != null && step.isEmpty()) { picked = null }
    fun toggle(m: Media) { val ids = picked.orEmpty(); picked = if (m.id in ids) ids - m.id else ids + m.id }
    fun tap(m: Media) = if (picked == null) app.go("/media/${m.id}") else toggle(m)
    // What a change failed for stays selected.
    fun change(titles: List<Media>, how: Change) = app.change(titles, how, { step = it }) { failed -> if (picked != null) picked = failed.ifEmpty { null } }
    // A long press opens the menu of a title; while selecting it selects one more.
    fun hold(m: Media) = if (picked != null) toggle(m) else app.libraryMenu(m, { picked = setOf(m.id) }) { change(listOf(m), it) }

    Column(Modifier.fillMaxSize()) {
        Box(Modifier.weight(1f)) {
            PageList {
                item {
                    HeadRow {
                        PageTitle(Page.LIBRARY.label, Modifier.weight(1f))
                        IconSeg(listOf(Triple(false, "grid", w.posters), Triple(true, "list", w.list)), list) { list = it; app.platform.write(VIEW, if (it) "list" else null) }
                    }
                }
                item {
                    HeadRow { third ->
                        SearchField(words, w.searchTitle, Modifier.weight(1f)) { words = it }
                        BtnBox(Modifier.width(third), enabled = all != null, padding = 0.dp, onTap = { app.filterLibrary(all.orEmpty(), filter) { filter = it } }) {
                            Txt(w.filter, weight = FontWeight.SemiBold, lines = 1)
                            if (filter.more.isNotEmpty()) CountMark(filter.more.size)
                        }
                    }
                }
                item {
                    HeadRow { third ->
                        Seg(listOf("" to Strings.Common.all, MOVIE to Strings.Types.movies, SERIES to Strings.Types.series), filter.type, Modifier.weight(1f), fill = true) { filter = filter.copy(type = it) }
                        Select(w.sortBy, LibrarySort.entries.map { it to it.label }, sort, Modifier.width(third)) { sort = it }
                    }
                }
                item {
                    Row(Modifier.fillMaxWidth().padding(bottom = 12.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                        Txt(if (all != null) Count.titles(items.size) else "", Modifier.weight(1f), color = colours.muted, lines = 1)
                        SwitchRow(w.onlyPlayable, filter.onlyPlayable, Modifier.width(IntrinsicSize.Max), gap = 10.dp) { filter = filter.withOnlyPlayable(it) }
                    }
                }
                if (filter.more.isNotEmpty()) item {
                    Row(Modifier.fillMaxWidth().padding(bottom = 16.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
                        Txt(dotted(*filter.words.toTypedArray()), Modifier.weight(1f, false))
                        LinkBtn(w.clearFilters) { filter = filter.cleared }
                    }
                }
                library.error?.let { item { ErrorBox(it) } }
                if (library.waiting) item { if (list) SkeletonRows(9, 68.dp, 8.dp) else SkeletonGrid(9) }
                if (all != null && items.isEmpty()) item { Txt(if (all.isEmpty()) w.empty else if (filter.onlyPlayable) w.noPlayable else w.noMatch, color = colours.muted) }
                if (list) items(items, { it.id }) { m -> LibraryRow(m, sort, !filter.onlyPlayable, picked?.contains(m.id), { hold(m) }) { tap(m) } }
                else grid(items, key = { it.id }) { m -> LibraryCard(m, sort, !filter.onlyPlayable, picked?.contains(m.id), { hold(m) }) { tap(m) } }
            }
        }
        // Only what is on screen counts, so a filter never hides what you change.
        picked?.let { ids ->
            val titles = items.filter { it.id in ids }
            BulkBar(titles, items.size, step, { picked = items.mapTo(mutableSetOf()) { it.id } }, { picked = emptySet() }, { picked = null }) { change(titles, it) }
        }
    }
}

private val filterSaver = listSaver<LibraryFilter, Any>(
    { listOf(it.type, it.status?.key.orEmpty(), it.genre, it.from ?: 0, it.to ?: 0, it.auto?.toString().orEmpty(), it.onlyMissingSubtitles, it.everything, it.quality, it.better?.name.orEmpty()) },
    { l -> LibraryFilter(l[0] as String, LibraryStatus.entries.find { it.key == l[1] }, l[2] as String, (l[3] as Int).takeIf { it > 0 }, (l[4] as Int).takeIf { it > 0 }, (l[5] as String).toBooleanStrictOrNull(), l[6] as Boolean, l[7] as Boolean, l[8] as String, Better.entries.find { it.name == l[9] }) },
)

/** A row of the page's head, which gets the width of one of the three posters below it, so both line up. */
@Composable
private fun HeadRow(content: @Composable RowScope.(third: Dp) -> Unit) = BoxWithConstraints(Modifier.fillMaxWidth().padding(bottom = 10.dp)) {
    val third = (maxWidth - 20.dp) / 3
    Row(Modifier.fillMaxWidth().heightIn(min = 44.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) { content(third) }
}

/** Posters that are on their way. */
@Composable
fun SkeletonGrid(n: Int) = Column(verticalArrangement = Arrangement.spacedBy(18.dp)) {
    repeat(n / 3) { GridRow(listOf(1, 2, 3), 3) { Skeleton(Modifier.fillMaxWidth().aspectRatio(2 / 3f)) } }
}

@Composable
private fun LibraryCard(m: Media, sort: LibrarySort, status: Boolean, picked: Boolean?, onLong: () -> Unit, onTap: () -> Unit) = Box {
    LoadAhead("/media/${m.id}")
    val rating = sort == LibrarySort.RATING
    Card(
        m.posterPath, m.title, m.year, m.type.takeIf { !rating }, if (status) m.status else "", if (rating) m.rating else 0.0, small = true,
        about = if (sort == LibrarySort.SIZE && m.size > 0) bytes(m.size) else null, lines = 1, onLong = onLong, onTap = onTap,
    )
    if (picked == true) Box(Modifier.fillMaxWidth().aspectRatio(2 / 3f).frame(colours.blue, 4.dp))
    if (picked != null) Box(Modifier.padding(8.dp).semantics { selected = picked; contentDescription = m.title }) { CheckMark(picked) }
}

@Composable
private fun LibraryRow(m: Media, sort: LibrarySort, status: Boolean, picked: Boolean?, onLong: () -> Unit, onTap: () -> Unit) = Row(
    Modifier.fillMaxWidth().lineBottom(colours.line).heightIn(min = 68.dp).tap(onLong = onLong, onTap = onTap).padding(vertical = 6.dp),
    Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
) {
    LoadAhead("/media/${m.id}")
    if (picked != null) CheckMark(picked)
    Thumb(m.posterPath, width = 36.dp)
    Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
        Txt(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(m.title) }
                withStyle(SpanStyle(colours.muted)) { append(" ${yearText(m.year)}") }
            }, lines = 1,
        )
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
            Small(typeName(m.type), lines = 1)
            if (m.type == SERIES) Small(if (m.episodeCount > 0) w.episodes(m.episodeFiles, m.episodeCount) else w.noneYet, lines = 1)
            val extra = when (sort) { LibrarySort.RATING -> stars(m.rating); LibrarySort.SIZE -> bytes(m.size); LibrarySort.NEWEST -> LocalApp.current.format.day(m.addedAt); else -> "" }
            if (extra.isNotEmpty()) Small(extra, lines = 1)
            Spacer(Modifier.weight(1f))
            if (status) Badge(m.status, small = true)
        }
    }
}

// ------------------------------------------------------------ the filter

private fun App.filterLibrary(items: List<Media>, now: LibraryFilter, onApply: (LibraryFilter) -> Unit) = show { sheet ->
    var f by remember { mutableStateOf(now) }
    val genres = remember(items) { (items.flatMap { it.genres } + now.genre).filter { it.isNotEmpty() }.distinct().sorted() }
    val years = remember(items) { (items.map { it.year } + listOfNotNull(now.from, now.to)).filter { it > 0 }.distinct().sortedDescending() }
    val qualities = remember(items) { QualityFilter.choices(items, now.quality) }
    val anyYear = listOf<Pair<Int?, String>>(null to w.any) + years.map { it to "$it" }
    SheetFrame(
        sheet, w.filter,
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.clear, Modifier.weight(1f), Kind.PLAIN, enabled = f.words.isNotEmpty()) { f = f.cleared }
                Btn(w.showTitles(Count.titles(items.count(f::fits))), Modifier.weight(1f), Kind.PRIMARY) { onApply(f); sheet.close() }
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Labelled(Strings.Types.label) { Select(Strings.Types.label, listOf("" to Strings.Types.both, MOVIE to Strings.Types.movies, SERIES to Strings.Types.series), f.type) { f = f.copy(type = it) } }
            Labelled(w.status) { Select(w.status, listOf<Pair<LibraryStatus?, String>>(null to w.any) + LibraryStatus.entries.map { it to it.label }, f.status) { f = f.copy(status = it) } }
            Labelled(w.genre) { Select(w.genre, listOf("" to w.any) + genres.map { it to it }, f.genre) { f = f.copy(genre = it) } }
            Labelled(Strings.Quality.title) { Select(Strings.Quality.title, qualities, f.quality) { f = f.copy(quality = it) } }
            Labelled(Strings.Better.title) { Select(Strings.Better.title, listOf<Pair<Better?, String>>(null to w.any) + Better.entries.map { it to it.label }, f.better) { f = f.copy(better = it) } }
            Labelled(Strings.Title.autoDownload) { Select(Strings.Title.autoDownload, listOf(null to w.any, true to Strings.Better.on, false to Strings.Better.off), f.auto) { f = f.copy(auto = it) } }
            Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Labelled(w.fromYear, Modifier.weight(1f)) { Select(w.fromYear, anyYear, f.from) { f = f.copy(from = it) } }
                Labelled(w.untilYear, Modifier.weight(1f)) { Select(w.untilYear, anyYear, f.to) { f = f.copy(to = it) } }
            }
            SwitchRow(w.onlySubtitles, f.onlyMissingSubtitles) { f = f.copy(onlyMissingSubtitles = it) }
        }
    }
}
