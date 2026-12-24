package nl.sielcken.seer.ui

//imports
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.CleanupFilter
import nl.sielcken.seer.core.model.MediaPage
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Suggestion
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.isLive
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.waitingText
import nl.sielcken.seer.core.model.why
import nl.sielcken.seer.core.model.yearText


private val w = Strings.Cleanup

/** Titles that could go. It only suggests; Manage files deletes. */
@Composable
fun CleanupPage(route: String) {
    val app = LocalApp.current
    val suggestions = fetchList<Suggestion>("/cleanup")
    var show by rememberSaveable { mutableStateOf(CleanupFilter.entries.find { it.name.equals(param(route, "show"), true) } ?: CleanupFilter.ALL) }
    var busy by remember { mutableStateOf(false) }
    val all = suggestions.data
    val list = all.orEmpty().filter(show.fits)
    val size = list.sumOf { it.size }
    PageList {
        item {
            PageHead(Page.CLEANUP.label, if (size > 0) w.couldFree(bytes(size)) else null)
            Chips(CleanupFilter.entries.map { it to it.label }, show, counts = if (all == null) emptyMap() else CleanupFilter.entries.associateWith { f -> all.count(f.fits) }) { show = it }
            Btn(if (busy) w.checking else w.again, Modifier.padding(top = 14.dp, bottom = 20.dp), icon = "refresh", enabled = !busy) {
                app.launch { busy = true; try { app.client.list<Suggestion>("/cleanup?refresh=1"); suggestions.reload() } finally { busy = false } }
            }
            suggestions.error?.let { ErrorBox(it) }
            if (suggestions.waiting) SkeletonRows(6)
            if (all != null && list.isEmpty()) Txt(if (show == CleanupFilter.KEPT) w.noneKept else w.none, color = colours.muted)
            if (list.isNotEmpty()) Box(Modifier.fillMaxWidth().lineTop(colours.edge, 2.dp))
        }
        items(list, { it.media.id }) { SuggestionRow(it) }
    }
}

@Composable
private fun SuggestionRow(s: Suggestion) {
    val app = LocalApp.current
    val m = s.media
    Column(Modifier.fillMaxWidth().lineBottom(colours.line).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
            Thumb(m.posterPath)
            Column(Modifier.weight(1f)) {
                Txt(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(m.title) }
                        withStyle(SpanStyle(colours.muted)) { append(" ${yearText(m.year)}") }
                    }, Modifier.tap { app.go("/media/${m.id}") },
                )
                Small(s.why(app.format))
                if (s.waitingText.isNotEmpty()) Row(Modifier.padding(top = 2.dp), Arrangement.spacedBy(6.dp)) { Icon("warn", 16.dp, Modifier.padding(top = 2.dp)); Small(s.waitingText, color = colours.text) }
                if (s.files == 0) Small(w.jellyfinOnly)
            }
            if (s.size > 0) Head(bytes(s.size), size = Size.h3, lines = 1)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (s.files > 0) Btn(Strings.Title.manageFiles, Modifier.weight(1f), Kind.DANGER, "trash") {
                app.launch { val page = app.client.get<MediaPage>("/media/${m.id}"); app.manageFiles(page.media, page.episodes, page.downloads.count { it.isLive }) }
            }
            val kept = s.keptBy.isNotEmpty()
            Btn(if (kept) w.suggestAgain else w.keep, Modifier.weight(1f)) {
                app.launch {
                    if (kept) app.client.delete("/cleanup/${m.id}/keep") else app.client.put("/cleanup/${m.id}/keep")
                    app.toast(if (kept) w.again2(m.title) else w.isKept(m.title))
                }
            }
        }
    }
}
