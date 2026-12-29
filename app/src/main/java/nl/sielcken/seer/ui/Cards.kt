package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Found
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.stars
import nl.sielcken.seer.core.model.typeName
import nl.sielcken.seer.core.model.yearText

/** A poster with its title, year (or what [about] says), what more there is to say in [line], and how it is doing. */
@Composable
fun Card(poster: String, title: String, year: Int, type: String?, status: String, rating: Double, modifier: Modifier = Modifier, small: Boolean = false, about: String? = null, lines: Int = 2, line: String = "", onLong: (() -> Unit)? = null, onTap: () -> Unit) =
    Column(modifier.fillMaxWidth().tap(onLong = onLong, onTap = onTap), horizontalAlignment = Alignment.Start) {
        Poster(poster, title)
        Strong(title, Modifier.padding(top = 9.dp), lines = lines, leading = 1.25f)
        Row(Modifier.fillMaxWidth().padding(top = 2.dp, bottom = 6.dp), Arrangement.spacedBy(8.dp)) {
            Small(dotted(about ?: yearText(year), type?.let(::typeName).orEmpty()), Modifier.weight(1f), lines = 1)
            if (rating > 0) Small(stars(rating), lines = 1)
        }
        if (line.isNotEmpty()) Small(line, Modifier.offset(y = (-4).dp).padding(bottom = 2.dp), lines = 1)
        Badge(status, small = small, tight = small)
    }

@Composable
fun HitCard(r: Found, showType: Boolean = false, small: Boolean = false, rating: Boolean = true) {
    val app = LocalApp.current
    LoadAhead("/tmdb/${r.type}/${r.tmdbId}")
    Card(r.posterPath, r.title, r.year, r.type.takeIf { showType }, r.status, if (rating) r.voteAverage else 0.0, small = small, line = r.character) { app.go("/tmdb/${r.type}/${r.tmdbId}") }
}

@Composable
fun MediaCard(m: Media, showType: Boolean = false) {
    val app = LocalApp.current
    LoadAhead("/media/${m.id}")
    Card(m.posterPath, m.title, m.year, m.type.takeIf { showType }, m.status, m.rating, small = true) { app.go("/media/${m.id}") }
}

/**
 * Where the row called [name] is, kept with its page. What a list saves by itself is lost when the row is off the screen,
 * or in another place in the page by the time you come back.
 */
@Composable
fun rowState(name: String): LazyListState = LocalEntry.current?.rows?.getOrPut(name) { LazyListState() } ?: rememberLazyListState()

/** Cards in a row that scrolls sideways, past the margins of the page. Its [name] is its own on the page. */
@Composable
fun <T> Scroller(name: String, items: List<T>, width: Dp = 118.dp, content: @Composable (T) -> Unit) =
    LazyRow(Modifier.bleed(), rowState(name), contentPadding = PaddingValues(horizontal = Size.page), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        items(items) { Column(Modifier.width(width)) { content(it) } }
    }

/** A grid of three beside each other as rows of the page's own list, so a long one stays quick. */
fun <T> LazyListScope.grid(items: List<T>, columns: Int = 3, key: (T) -> Any, content: @Composable (T) -> Unit) =
    items(items.chunked(columns), { row -> key(row[0]) }) { row -> GridRow(row, columns, Modifier.padding(bottom = 18.dp)) { content(it) } }
