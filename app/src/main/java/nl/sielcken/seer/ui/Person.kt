package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import nl.sielcken.seer.core.model.Person
import nl.sielcken.seer.core.model.Strings

private val w = Strings.Person

/** The page of an actor or director: who they are, and the movies and series they act in or direct. [show] is which of the two comes first. */
@Composable
fun PersonPage(id: Long?, show: String) {
    val format = LocalApp.current.format
    val answer = fetch<Person>(id?.let { "/tmdb/person/$it" })
    var role by rememberSaveable { mutableStateOf(show) }
    val p = answer.data
    val error = answer.error
    if (p == null) {
        if (error != null) PageList { item { BackBtn(false); ErrorBox(error) } } else TitleSkeleton()
        return
    }
    val work = p.work.find { it.role == role } ?: p.work.firstOrNull()
    PageList {
        item("head") {
            BackBtn(false)
            Row(Modifier.padding(top = 18.dp), Arrangement.spacedBy(16.dp), Alignment.Bottom) {
                Box(Modifier.width(112.dp)) { Poster(p.profilePath, p.name) }
                Txt(p.name, Modifier.weight(1f).padding(bottom = 9.dp).semantics { heading() }, Size.h2, FontWeight.ExtraBold, leading = 1f, family = LocalFonts.current.head, spacing = (-.01).em)
            }
            Column(Modifier.padding(top = 16.dp), Arrangement.spacedBy(16.dp)) {
                if (p.job.isNotEmpty()) Txt(p.job, size = Size.t4, color = colours.muted)
                val facts = p.facts(format)
                if (facts.isNotEmpty()) Flow(gap = 32.dp, down = 10.dp) { facts.forEach { (name, what) -> Column { Small(name); Strong(what) } } }
                if (p.biography.isNotEmpty()) Biography(p.biography)
                Row(horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                    SiteLink("TMDB", p.links.tmdb)
                    if (p.links.imdb.isNotEmpty()) SiteLink("IMDb", p.links.imdb)
                }
            }
            if (work == null) Txt(w.nothing(p.name), Modifier.padding(top = 26.dp), color = colours.muted)
            else if (p.work.size == 1) SectionTitle(work.label, Modifier.padding(top = 40.dp, bottom = 14.dp))
            else Chips(p.work.map { it.role to it.label }, work.role, Modifier.padding(top = 40.dp, bottom = 18.dp), p.work.associate { it.role to it.titles.size }) { role = it }
        }
        grid(work?.titles.orEmpty(), key = { it.type + it.tmdbId }) { HitCard(it, showType = true, small = true, rating = false) }
    }
}

/** The start of a long text, with the rest behind a button. */
@Composable
private fun Biography(text: String) {
    var long by remember(text) { mutableStateOf(false) }
    var open by rememberSaveable { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth()) {
        Txt(AnnotatedString(text), lines = if (open) Int.MAX_VALUE else 5, onLayout = { if (!open) long = it.hasVisualOverflow })
        if (long) LinkBtn(if (open) w.readLess else w.readMore) { open = !open }
    }
}
