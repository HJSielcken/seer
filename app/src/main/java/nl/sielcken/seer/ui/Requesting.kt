package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.Episode
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Monitor
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.SeasonSummary
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TmdbPage
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.seasonName
import nl.sielcken.seer.core.model.toSearch

private val words = Strings.Monitor

fun numberList(numbers: List<Number>) = JsonArray(numbers.map { JsonPrimitive(it) })

suspend fun App.requestMovie(tmdbId: Long) {
    client.post("/requests", buildJsonObject { put("type", MOVIE); put("tmdbId", tmdbId); put("seasons", numberList(emptyList())) })
    toast(Monitor.requested(user))
}

/** Asks what to request of a series, and requests it. */
fun App.requestSeries(tmdbId: Long, title: String) = show { sheet ->
    val page = fetch<TmdbPage>("/tmdb/tv/$tmdbId")
    val show = page.data?.show
    var chosen by remember { mutableStateOf<Monitor?>(null) }
    var picked by remember { mutableStateOf(emptyList<Int>()) }
    val choice = chosen ?: show?.let(Monitor::suggested) ?: Monitor.FUTURE
    val bySeason = choice == Monitor.SEASONS
    SheetFrame(
        sheet, words.which(title),
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
                Btn(if (sheet.busy) Strings.Common.working else Strings.Title.request, Modifier.weight(1f), Kind.PRIMARY, enabled = !sheet.busy && show != null && (!bySeason || picked.isNotEmpty())) {
                    sheet.busy = true
                    launch {
                        try {
                            client.post("/requests", buildJsonObject {
                                put("type", SERIES)
                                put("tmdbId", tmdbId)
                                put("seasons", numberList(if (bySeason) picked else emptyList()))
                                put("monitor", if (bySeason) "" else choice.key)
                            })
                            sheet.close()
                            toast(Monitor.requested(user, choice))
                        } finally { sheet.busy = false }
                    }
                }
            }
        },
    ) {
        page.error?.takeIf { show == null }?.let { ErrorBox(it) }
        if (page.waiting) Spinner()
        if (show != null) {
            MonitorOptions(Monitor.forRequest.map { it to it.hint }, choice) { chosen = it }
            if (bySeason) SeasonList(show.seasons.filter { it.season_number > 0 }, page.data?.library?.episodes.orEmpty(), picked) { picked = toggled(picked, it) }
        }
    }
}

/** Asks what to download of a series when its auto-download is switched on. [onChoose] gets a choice, or the seasons. */
fun App.monitorSeries(title: String, episodes: List<Episode>, downloads: List<Download>, onChoose: suspend (Monitor, List<Int>) -> Unit) = show { sheet ->
    var choice by remember { mutableStateOf(Monitor.FUTURE) }
    var picked by remember { mutableStateOf(emptyList<Int>()) }
    val today = format.today().toString()
    val before = episodes.filter { it.monitored && it.season > 0 }.map { it.season }.distinct()
    val options = Monitor.forSeries(before.isNotEmpty()).map { m ->
        val n = if (m == Monitor.SEASONS) 0 else episodes.toSearch(m, emptyList(), today, downloads)
        m to dotted(if (m == Monitor.BEFORE) Monitor.seasons(before) else m.hint, if (n > 0) words.toSearch(n) else "")
    }
    SheetFrame(
        sheet, words.which(title),
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
                Btn(words.turnOn, Modifier.weight(1f), Kind.PRIMARY, enabled = !sheet.busy && (choice != Monitor.SEASONS || picked.isNotEmpty())) {
                    sheet.busy = true
                    launch { try { onChoose(choice, picked); sheet.close() } finally { sheet.busy = false } }
                }
            }
        },
    ) {
        MonitorOptions(options, choice) { choice = it }
        if (choice == Monitor.SEASONS) {
            val seasons = remember(episodes) {
                episodes.filter { it.season > 0 }.groupBy { it.season }.toList().sortedBy { it.first }.map { (n, list) ->
                    SeasonSummary(n, seasonName(n), list.size, list.firstOrNull { it.airDate.isNotEmpty() }?.airDate)
                }
            }
            SeasonList(seasons, emptyList(), picked) { picked = toggled(picked, it) }
        }
    }
}

private fun toggled(list: List<Int>, n: Int) = if (n in list) list - n else (list + n).sorted()

@Composable
private fun MonitorOptions(options: List<Pair<Monitor, String>>, value: Monitor, onPick: (Monitor) -> Unit) = Column {
    options.forEach { (m, hint) -> CheckRow(m.label, m == value, hint = hint.ifEmpty { null }, radio = true) { onPick(m) } }
}

/** Seasons to tick. The ones that have auto-download on say so. */
@Composable
private fun SeasonList(seasons: List<SeasonSummary>, episodes: List<Episode>, picked: List<Int>, onToggle: (Int) -> Unit) {
    val on = remember(episodes) { episodes.filter { it.monitored }.mapTo(mutableSetOf()) { it.season } }
    Column(Modifier.padding(start = 38.dp, top = 6.dp)) {
        seasons.forEach { s ->
            CheckRow(
                s.name.ifEmpty { seasonName(s.season_number) }, s.season_number in picked, line = true,
                hint = listOf(Count.episodes(s.episode_count), s.air_date.orEmpty().take(4)).filter { it.isNotEmpty() }.joinToString(", "),
                end = if (s.season_number in on) ({ Tag(Strings.Status.autoOn, small = true) }) else null,
            ) { onToggle(s.season_number) }
        }
    }
}
