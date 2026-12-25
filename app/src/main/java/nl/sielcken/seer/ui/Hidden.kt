package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.HiddenTitle
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.typeName
import nl.sielcken.seer.core.model.yearText

private val w = Strings.Hidden

/** Hides a title for this person alone, or shows it again, and says so. */
fun App.setHidden(type: String, tmdbId: Long, title: String, on: Boolean) = launch {
    val path = "/hidden/$type/$tmdbId"
    if (on) client.put(path) else client.delete(path)
    toast(if (on) w.done(title) else w.shown(title))
}

/** The part of My settings that leads to [HiddenPage]. */
@Composable
fun HiddenPanel() {
    val app = LocalApp.current
    Panel(Modifier.padding(bottom = 18.dp)) {
        SectionTitle(w.title, Modifier.padding(bottom = 14.dp))
        Txt(w.about, Modifier.padding(bottom = 12.dp))
        Btn(w.manage) { app.go("/profile/hidden") }
    }
}

/** What this person hid, to show it again. */
@Composable
fun HiddenPage() {
    val app = LocalApp.current
    val hidden = fetchList<HiddenTitle>("/hidden")
    val list = hidden.data.orEmpty()
    PageList {
        item {
            IconBtn("left", Strings.Common.backTo(Strings.Pages.profile), Modifier.padding(bottom = 18.dp), size = 20.dp) { app.back() }
            PageHead(w.title, w.about, bottom = 20.dp)
            hidden.error?.let { ErrorBox(it) }
            if (hidden.waiting) SkeletonRows(5)
            if (hidden.data != null && list.isEmpty()) Txt(w.nothing, color = colours.muted)
            if (list.isNotEmpty()) Box(Modifier.fillMaxWidth().lineTop(colours.edge, 2.dp))
        }
        items(list, { it.type + it.tmdbId }) { HiddenRow(it) }
    }
}

@Composable
private fun HiddenRow(h: HiddenTitle) {
    val app = LocalApp.current
    Column(Modifier.fillMaxWidth().lineBottom(colours.line).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
            Thumb(h.posterPath)
            Column(Modifier.weight(1f)) {
                Txt(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(h.title) }
                        withStyle(SpanStyle(colours.muted)) { append(" ${yearText(h.year)}") }
                    }, Modifier.tap { app.go("/tmdb/${h.type}/${h.tmdbId}") },
                )
                Small(dotted(typeName(h.type), w.since(app.format.ago(h.hiddenAt))))
            }
        }
        Btn(w.unhide, Modifier.fillMaxWidth()) { app.setHidden(h.type, h.tmdbId, h.title, false) }
    }
}
