package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.model.Better
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.MediaPage
import nl.sielcken.seer.core.model.Monitor
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.PlayInfo
import nl.sielcken.seer.core.model.Quality
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TitleState
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.episodeCode
import nl.sielcken.seer.core.model.isPlayable
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.typeName
import nl.sielcken.seer.core.model.yearText

private val w = Strings.Library

/** What can be changed of one or several titles. */
enum class Change { ON, OFF, QUALITY, BETTER, REMOVE }

/** Names one title, and counts several. */
private fun named(titles: List<Media>) = titles.singleOrNull()?.title ?: Count.titles(titles.size)

/** The menu of one title, in the order of the page of a title. [onSelect] starts a selection with it, where there is one. */
fun App.libraryMenu(m: Media, onSelect: (() -> Unit)?, onChange: (Change) -> Unit) = show { sheet ->
    val p = Strings.Play
    val t = Strings.Title
    val manage = can(Permission.LIBRARY)
    val canWatch = can(Permission.WATCH)
    val watchable = m.isPlayable && (canWatch || canCast())
    val info = fetch<PlayInfo>(if (watchable) "/play/info/${m.id}" else null)
    val page = fetch<MediaPage>(if (manage || m.isPlayable) "/media/${m.id}" else null)
    val state = page.data?.let { TitleState(it, format.today().toString()) }
    // Until the page of the title is there, how it is doing tells what can be missing.
    val searchable = state?.canSearch ?: (page.error == null && m.monitored && m.status in setOf("wanted", "notfound", "space", "partial"))
    val favorite = favoriteOf(m, m.isPlayable)
    val play = info.data
    val next = play?.next
    val wait = watchable && play == null && info.error == null
    val movie = m.type == MOVIE
    val items = buildList {
        if (wait || next != null) {
            add(MenuItem(if ((next?.position ?: 0.0) > 0) p.resume else p.play, "play", if (movie) null else next?.let { episodeCode(it.season, it.episode) } ?: "…", enabled = !wait) {
                if (next != null) play(m.id, next.season, next.episode)
            })
            if (next != null && next.position > 0) add(MenuItem(p.fromStart, "play") { play(m.id, next.season, next.episode, 0.0) })
            if (canWatch && (wait || play?.own == true)) {
                val seen = play?.allSeen == true
                add(MenuItem(if (seen) p.markUnseen else if (movie) p.markSeen else p.markAllSeen, if (seen) "x" else "check", enabled = !wait) {
                    launch { markWatched(m.id, !seen); toast(if (seen) p.markedUnseen else p.markedSeen) }
                })
            }
        }
        if (m.links.jellyfin.isNotEmpty()) add(MenuItem(t.openInJellyfin, "link") { platform.open(m.links.jellyfin) })
        if (manage) {
            add(MenuItem(if (m.monitored) t.turnOff else t.turnOn, "activity") { onChange(if (m.monitored) Change.OFF else Change.ON) })
            if (movie) add(MenuItem(t.pick, "list") { pickDownload(m.id, m.title) })
            if (searchable) add(MenuItem(t.downloadNow, "search", enabled = state != null) { launch { client.post("/media/${m.id}/search"); toast(t.searchingFor(m.title)) } })
            add(MenuItem(Strings.Quality.title, "settings", if (m.resolutions.isEmpty()) Strings.Quality.asInSettings else Quality.name(m.resolutions)) { onChange(Change.QUALITY) })
            add(MenuItem(Strings.Better.title, "up", Better.of(m).label) { onChange(Change.BETTER) })
        }
        if (m.isPlayable) add(MenuItem(t.report, "warn", enabled = page.data != null) { page.data?.let { reportProblem(m, it.episodes) } })
        if (favorite != null) add(MenuItem(favorite.label, favorite.icon, enabled = favorite.known) { setFavorite(m, !favorite.on) })
        add(MenuItem(Strings.Hidden.hide, "hide") { setHidden(m.type, m.tmdbId, m.title, true) })
        if (manage) add(MenuItem(t.remove, "trash", danger = true) { onChange(Change.REMOVE) })
    }
    ItemMenu(sheet, items, if (manage && onSelect != null) listOf(MenuItem(w.select, "select", run = onSelect)) else emptyList()) {
        Row(Modifier.weight(1f).clip(rounded).tap { sheet.close(); go("/media/${m.id}") }, Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Thumb(m.posterPath)
            Column(Modifier.weight(1f)) {
                Strong(m.title, lines = 1)
                Small(dotted(yearText(m.year), typeName(m.type)), lines = 1)
            }
        }
    }
}

/** Changes [titles], asking first where needed. [onStep] gets how far it is, and [onDone] the ones it failed for. */
fun App.change(titles: List<Media>, how: Change, onStep: (String) -> Unit, onDone: (Set<Long>) -> Unit) {
    // One after the other, so the server isn't asked everything at once.
    fun run(done: (String) -> String, act: suspend (Media) -> Unit) = launch {
        val failed = mutableListOf<Pair<Media, String>>()
        titles.forEachIndexed { i, m ->
            onStep(w.step(i + 1, titles.size))
            try { act(m) } catch (e: ApiError) { failed += m to e.message.orEmpty().trimEnd('.') } catch (e: java.io.IOException) { failed += m to problem(e).trimEnd('.') }
        }
        onStep("")
        val worked = titles - failed.map { it.first }.toSet()
        if (worked.isNotEmpty()) toast(done(named(worked)))
        if (failed.isNotEmpty()) toast(w.failed(failed.joinToString(", ") { (m, why) -> "${m.title} ($why)" }), true)
        onDone(failed.mapTo(mutableSetOf()) { it.first.id })
    }
    fun patch(done: (String) -> String, body: JsonObjectBuilder.(Media) -> Unit) = run(done) { m -> client.patch("/media/${m.id}", buildJsonObject { body(m) }) }
    fun turnOn(choice: Monitor?) = patch(w::autoOn) { m -> put("monitored", true); if (m.type == SERIES && choice != null) put("monitor", choice.key) }

    when (how) {
        Change.ON -> if (titles.any { it.type == SERIES }) monitorMany(titles, ::turnOn) else turnOn(null)
        Change.OFF -> patch(w::autoOff) { put("monitored", false) }
        Change.QUALITY -> qualityOfMany(titles) { list -> patch(w::qualityChanged) { put("resolutions", textList(list)) } }
        Change.BETTER -> betterOfMany(titles) { choice -> patch(w::betterChanged) { put("upgrades", choice.key) } }
        Change.REMOVE -> launch {
            val names = titles.take(8).joinToString(", ") { it.title }.let { if (titles.size > 8) w.andMore(it, titles.size - 8) else it }
            val about = if (titles.size == 1) Strings.Title.removeText else w.removeText(names)
            if (ask(w.removeSome(named(titles)), removeAbout(about, titles.sumOf { it.downloading }), Choice(Strings.Common.remove, true, Kind.DELETE)) == true) run(w::removed) { m -> client.delete("/media/${m.id}") }
        }
    }
}

/** How many titles are selected and what can be done with them, in the order of the menu of one title. [step] is how far a change is. */
@Composable
fun BulkBar(titles: List<Media>, total: Int, step: String, onAll: () -> Unit, onNone: () -> Unit, onStop: () -> Unit, onChange: (Change) -> Unit) {
    val c = colours
    val still = step.isEmpty()
    val ready = titles.isNotEmpty() && still
    Ink(c.sideText) {
        Row(
            Modifier.underToasts().fillMaxWidth().padding(horizontal = Size.page, vertical = 8.dp).clip(rounded).background(c.side).frame(c.sideLine, 1.dp).padding(horizontal = 8.dp, vertical = 6.dp),
            Arrangement.spacedBy(2.dp), Alignment.CenterVertically,
        ) {
            IconBtn("x", w.stopSelecting, kind = Kind.PLAIN, size = 20.dp, enabled = still, onTap = onStop)
            val said = step.ifEmpty { if (titles.isEmpty()) w.noneChosen else w.chosen(titles.size) }
            Strong(step.ifEmpty { "${titles.size}" }, Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite; contentDescription = said }, lines = 1)
            if (!still) return@Row
            if (titles.size < total) WordBtn("all", Strings.Common.all, w.selectAll, onTap = onAll) else WordBtn("select", Strings.Common.none, w.selectNone, ready, onNone)
            MenuBtn(Strings.Title.autoDownload, listOf(
                MenuItem(Strings.Title.turnOn, "activity") { onChange(Change.ON) },
                MenuItem(Strings.Title.turnOff, "activity") { onChange(Change.OFF) },
            ), enabled = ready, icon = "activity", word = Strings.Title.autoDownload)
            MenuBtn(Strings.Quality.short, listOf(
                MenuItem(Strings.Quality.title, "settings") { onChange(Change.QUALITY) },
                MenuItem(Strings.Better.title, "up") { onChange(Change.BETTER) },
            ), enabled = ready, icon = "settings", word = Strings.Quality.short)
            WordBtn("trash", Strings.Common.remove, enabled = ready) { onChange(Change.REMOVE) }
        }
    }
}

private fun App.monitorMany(titles: List<Media>, onChoose: (Monitor) -> Unit) = show { sheet ->
    var choice by remember { mutableStateOf(Monitor.FUTURE) }
    val series = titles.count { it.type == SERIES }
    SheetFrame(
        sheet, w.turnOnFor(named(titles)),
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN) { sheet.close() }
                Btn(w.turnOn, Modifier.weight(1f), Kind.PRIMARY) { sheet.close(); onChoose(choice) }
            }
        },
    ) {
        if (series > 0) {
            if (titles.size > 1) Txt(w.whichEpisodes(series), Modifier.padding(bottom = 8.dp))
            Monitor.forMany.forEach { m -> CheckRow(m.label, m == choice, hint = m.hint.ifEmpty { null }, radio = true) { choice = m } }
        }
    }
}

private fun App.qualityOfMany(titles: List<Media>, onChoose: (List<String>) -> Unit) = show { sheet ->
    // Movies and series follow a list of their own in Settings. A title of each says which.
    @Composable fun of(type: String): String {
        val id = titles.firstOrNull { it.type == type }?.id
        return Quality.name(fetch<MediaPage>(id?.let { "/media/$it" }).data?.defaultResolutions.orEmpty())
    }
    val movies = of(MOVIE)
    val series = of(SERIES)
    val now = when {
        movies.isEmpty() && series.isEmpty() -> null
        movies.isNotEmpty() && series.isNotEmpty() && movies != series -> w.qualityBoth(movies, series)
        else -> w.qualityNow(movies.ifEmpty { series })
    }
    val set = titles.singleOrNull()?.resolutions.orEmpty()
    var choice by remember { mutableStateOf(set) }
    SheetFrame(
        sheet, Strings.Quality.title, w.filesStay(named(titles)),
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN) { sheet.close() }
                Btn(Strings.Common.save, Modifier.weight(1f), Kind.PRIMARY) { sheet.close(); onChoose(choice) }
            }
        },
    ) {
        PickRow(Strings.Quality.asInSettings, now, choice.isEmpty(), true) { choice = emptyList() }
        Quality.with(set).forEach { q -> PickRow(Quality.label(q), null, choice == q, false) { choice = q } }
    }
}

private fun App.betterOfMany(titles: List<Media>, onChoose: (Better) -> Unit) = show { sheet ->
    var choice by remember { mutableStateOf(titles.singleOrNull()?.let(Better::of) ?: Better.SETTINGS) }
    SheetFrame(
        sheet, Strings.Better.title, named(titles),
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN) { sheet.close() }
                Btn(Strings.Common.save, Modifier.weight(1f), Kind.PRIMARY) { sheet.close(); onChoose(choice) }
            }
        },
    ) {
        Better.entries.forEach { b -> PickRow(b.label, b.hint, choice == b, b == Better.SETTINGS) { choice = b } }
    }
}
