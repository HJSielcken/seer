package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.MissingSearch
import nl.sielcken.seer.core.model.Outcome
import nl.sielcken.seer.core.model.Reasons
import nl.sielcken.seer.core.model.Release
import nl.sielcken.seer.core.model.ReleaseSearch
import nl.sielcken.seer.core.model.ReleaseSort
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Standing
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.capital
import nl.sielcken.seer.core.model.episodeCode
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.listed
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.places
import nl.sielcken.seer.core.model.quality
import nl.sielcken.seer.core.model.releases
import nl.sielcken.seer.core.model.shown
import nl.sielcken.seer.core.model.sizeText
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.summary
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.with

private val w = Strings.Releases

/** Pick download: what the indexers have for a movie, season or episode. */
fun App.pickDownload(mediaId: Long, title: String, season: Int = 0, episode: Int = 0) = show { sheet -> PickDownload(sheet, mediaId, title, season, episode) }

@Composable
private fun PickDownload(sheet: Sheet, mediaId: Long, title: String, season: Int, episode: Int) {
    val app = LocalApp.current
    var text by remember { mutableStateOf("") }
    var words by remember { mutableStateOf("") }
    var other by remember { mutableStateOf("") } // one of its other titles, searched with instead
    var suggest by remember { mutableStateOf(false) }
    var moreTitles by remember { mutableStateOf(false) }
    var searching by remember { mutableStateOf(false) }
    var only by remember { mutableStateOf("") }
    var sort by remember { mutableStateOf(ReleaseSort.SCORE) }
    var opened by remember { mutableStateOf("") }
    var showUnfit by remember { mutableStateOf(false) }

    val query = listOf(
        if (season > 0 || episode > 0) "season=$season&episode=$episode" else "", if (words.isNotEmpty()) "q=${escaped(words)}" else "",
        if (other.isNotEmpty()) "title=${escaped(other)}" else "",
    ).filter { it.isNotEmpty() }.joinToString("&")
    val found = search<ReleaseSearch>("/media/$mediaId/releases" + if (query.isEmpty()) "" else "?$query") { it.waiting.isEmpty() }
    val alternate = fetchList<String>("/media/$mediaId/titles")

    fun search(typed: String, with: String = "") {
        text = typed; words = typed; other = with
        searching = false; suggest = false; moreTitles = false; only = ""; opened = ""; showUnfit = false
    }
    val data = found.data
    fun grab(r: Release) = app.launch {
        val has = data?.current ?: 0
        val unfit = if (r.rejected.isEmpty()) null else w.doesNotFit(Reasons.of(r.rejected))
        val replace = when {
            has > 0 -> {
                val m = Strings.Move
                app.askWith(w.thisVersion, unfit, if (has > 1) m.keepAll else m.keepBoth, w.download, Kind.PRIMARY, if (has > 1) m.ifOffMany else m.ifOffOne)?.not()
            }
            unfit != null -> app.ask(w.anyway, unfit, Choice(w.anywayYes, false, Kind.PRIMARY))
            else -> false
        } ?: return@launch
        sheet.busy = true
        try {
            app.client.post("/media/$mediaId/grab", buildJsonObject {
                put("release", SeerJson.encodeToJsonElement(r))
                put("season", season)
                put("episode", episode)
                put("replace", replace)
            })
            app.toast(w.started)
            sheet.close()
        } finally { sheet.busy = false }
    }

    val all = data?.releases.orEmpty()
    val (fit, unfit) = all.partition { it.rejected.isEmpty() }
    val qualities = fit.map { it.quality }.distinct()
    val shown = if (only.isEmpty()) fit else fit.filter { it.quality == only }
    val best = shown.firstOrNull()
    val others = shown.drop(1).sortedWith(sort.order)
    val failed = data?.errors.orEmpty().map { it.substringBefore(": ") }.distinct()
    val asked = words.ifEmpty { other }
    val titles = alternate.data.orEmpty() - other
    val waiting = data?.waiting.orEmpty()
    val done = data != null && (waiting.isEmpty() || found.error != null)
    val nothing = done && fit.isEmpty()
    val part = if (episode > 0) episodeCode(season, episode) else ""

    SheetFrame(
        sheet, w.title, if (part.isNotEmpty()) w.part(title, part) else if (season > 0) w.season(title, season) else title, fill = true,
        tools = { Btn(w.search, kind = Kind.PLAIN, icon = "search", padding = 10.dp) { searching = !searching } },
        bar = {
            if (searching) {
                OtherWords(text, "$title 1080p", { text = it }) { search(text.trim()) }
                if (titles.isNotEmpty()) Column {
                    Row(Modifier.fillMaxWidth().heightIn(min = 44.dp).tap { suggest = !suggest }, Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
                        Strong(w.alternate(titles.size), Modifier.weight(1f))
                        Icon(if (suggest) "open" else "right")
                    }
                    if (suggest) Column(Modifier.heightIn(max = 260.dp).verticalScroll(rememberScrollState())) {
                        titles.forEach { t ->
                            Row(Modifier.fillMaxWidth().lineTop(colours.line).heightIn(min = 44.dp).tap { search("", t) }.padding(vertical = 8.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                                Icon("search", 16.dp)
                                Txt(t, Modifier.weight(1f))
                            }
                        }
                    }
                }
            } else if (asked.isNotEmpty()) ResultsFor(asked) { search("") }
            if (qualities.size > 1) Chips(listOf("" to Strings.Common.all) + qualities.map { it to it }, only, counts = mapOf("" to fit.size) + fit.groupingBy { it.quality }.eachCount()) { only = it; opened = "" }
            if (data != null && data.sites > 0 && found.error == null) SearchStatus(data.sites, waiting, failed)
        },
    ) {
        found.error?.let { ErrorBox(it) }
        if (found.waiting) Waiting(if (asked.isEmpty()) Strings.Common.searching else w.searchingFor(asked))
        if (done) WentWrong(data.errors)
        if (best != null) BestBox {
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                Head(best.quality, Modifier.weight(1f))
                Tag(if (only.isEmpty()) w.bestMatch else w.bestIn(only), tone = Tone.READY)
            }
            Column {
                Strong(best.kind)
                Small(best.sizeText)
                Sites(best)
            }
            Small(best.title)
            Get(sheet) { grab(best) }
        }
        val row: @Composable (Release) -> Unit = { r ->
            OfferRow(r.quality.ifEmpty { "?" }, opened == r.key, r.rejected.isNotEmpty(), { opened = if (opened == r.key) "" else r.key }, {
                Strong(r.kind, color = if (r.rejected.isEmpty()) LocalInk.current else colours.muted)
                Small(r.sizeText)
                if (r.rejected.isNotEmpty()) Small(capital(Reasons.of(r.rejected)), color = colours.bad)
            }) {
                Column {
                    Small(r.title)
                    Sites(r, w.from)
                }
                Get(sheet) { grab(r) }
            }
        }
        if (others.isNotEmpty()) {
            SortHead(if (others.size == 1) w.moreFits(others.size) else w.moreFit(others.size), ReleaseSort.entries.map { it to it.label }, sort) { sort = it }
            others.forEach { row(it) }
        }
        if (data != null && !done && fit.isEmpty()) BestBox {
            Head(w.nothingYet, size = Size.h3)
            Txt(w.showsUp, color = colours.muted)
        }
        if (nothing) BestBox {
            Head(if (unfit.isNotEmpty()) w.nothingFits else if (asked.isNotEmpty()) w.nothingFor(asked) else w.noIndexer)
            if (unfit.isEmpty() && words.isNotEmpty()) Txt(w.fewerWords, color = colours.muted)
            if (unfit.isEmpty() && !searching) Btn(w.otherWords, Modifier.fillMaxWidth(), icon = "search") { searching = true }
            if (titles.isNotEmpty() && !searching) {
                Small(w.alternateSearch)
                (if (moreTitles || titles.size <= 3) titles else titles.take(3)).forEach { t -> Btn(t, Modifier.fillMaxWidth(), icon = "search") { search("", t) } }
                if (titles.size > 3 && !moreTitles) LinkBtn(w.moreTitles) { moreTitles = true }
            }
        }
        if (unfit.isNotEmpty()) Fold(if (unfit.size == 1) w.unfitOne(unfit.size) else w.unfitMany(unfit.size), showUnfit || nothing, if (nothing) null else ({ showUnfit = !showUnfit })) {
            unfit.forEach { row(it) }
        }
    }
}

@Composable
private fun Get(sheet: Sheet, onTap: () -> Unit) = Btn(w.download, Modifier.fillMaxWidth(), Kind.PRIMARY, "activity", !sheet.busy, onTap = onTap)

@Composable
private fun Sites(r: Release, lead: String = "") = Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
    if (lead.isNotEmpty()) Small(lead)
    r.places.forEach { SiteLink(it.indexer, it.infoUrl) }
}

/** How a title is doing of which nothing is here yet, in the place of its status. */
@Composable
fun StandingCard(standing: Standing) = NoteBox {
    if (standing.busy) Busy(standing.title, standing.text) else {
        Head(standing.title, size = Size.h4)
        if (standing.text.isNotEmpty()) Txt(standing.text)
    }
}

@Composable
private fun NoteBox(content: @Composable ColumnScope.() -> Unit) = Column(
    Modifier.fillMaxWidth().clip(rounded).background(colours.card).lineStart(colours.link, 4.dp).padding(start = 18.dp, top = 14.dp, end = 14.dp, bottom = 14.dp),
    Arrangement.spacedBy(4.dp), content = content,
)

@Composable
private fun Busy(title: String, text: String) = Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
    Spinner(size = 24.dp, width = 3.dp)
    Column { Strong(title); Small(text) }
}

/** What came of the search for what is missing of a season: why there is nothing yet. */
@Composable
fun MissingBox(state: MissingSearch?, outcome: Outcome?, onPick: (() -> Unit)?) {
    val m = Strings.Missing
    val c = colours
    if (state == null || (!state.busy && !state.space && outcome == null)) return
    NoteBox {
        if (state.busy) Busy(m.searching, m.takes)
        else if (state.space) {
            Head(m.noSpace, size = Size.h4)
            Txt(m.noSpaceText, color = c.muted)
        } else if (outcome != null) {
            Head(if (outcome.found > 0) m.nothingFits else if (outcome.failed.isNotEmpty()) m.nothingFound else m.noSite, size = Size.h4)
            if (outcome.found > 0) Txt(Reasons.summary(outcome)) else if (outcome.failed.isNotEmpty()) Txt(m.noAnswer(listed(outcome.failed)))
            if (outcome.found > 0 && onPick != null) Btn(w.title, Modifier.fillMaxWidth().padding(top = 10.dp), Kind.PRIMARY, "list", onTap = onPick)
        }
    }
}
