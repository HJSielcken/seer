package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Favorites
import nl.sielcken.seer.core.model.LibraryFilter
import nl.sielcken.seer.core.model.LibrarySort
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.isPlayable
import nl.sielcken.seer.core.model.shown

private val w = Strings.Favorites

/** Marks a title as a favorite in Jellyfin, or takes that back, and says so. */
fun App.setFavorite(m: Media, on: Boolean) = launch {
    val path = "/favorites/${m.id}"
    if (on) client.put(path) else client.delete(path)
    toast(if (on) w.added(m.title) else w.removed(m.title))
}

/** The item of a menu about a favorite. Whether it is one isn't [known] at once. */
class FavoriteItem(val on: Boolean, val known: Boolean) {
    val label get() = if (on) w.remove else w.add
    val icon get() = if (on) "unheart" else "heart"
}

/** Null for what isn't in Jellyfin yet, or without an account there. */
@Composable
fun favoriteOf(m: Media?, playable: Boolean): FavoriteItem? {
    val favorites = fetch<Favorites>(if (m != null) "/favorites" else null)
    val on = m != null && favorites.data?.mediaIds.orEmpty().contains(m.id)
    return if (m != null && (playable || on) && (favorites.waiting || favorites.data?.own == true)) FavoriteItem(on, favorites.data != null) else null
}

/** The movies and series this person marked, here or in an app of Jellyfin. */
@Composable
fun FavoritesPage() {
    val app = LocalApp.current
    val favorites = fetch<Favorites>("/favorites", 60_000)
    val library = fetchList<Media>("/library", 15_000)
    var type by rememberSaveable { mutableStateOf("") }
    val liked = favorites.data
    val titles = library.data
    val all = remember(liked, titles) {
        if (liked == null || titles == null) null else titles.filter { it.id in liked.mediaIds }.shown(LibraryFilter(everything = true), "", LibrarySort.TITLE)
    }
    val error = favorites.error ?: library.error
    val items = all.orEmpty().filter { type.isEmpty() || it.type == type }
    PageList {
        item { PageHead(Page.FAVORITES.label, bottom = 14.dp, actions = if (canCast()) { { PlayerBtn() } } else null) }
        if (!all.isNullOrEmpty()) item {
            Seg(listOf("" to Strings.Common.all, MOVIE to Strings.Types.movies, SERIES to Strings.Types.series), type, Modifier.fillMaxWidth().padding(bottom = 20.dp), fill = true) { type = it }
        }
        error?.let { item { ErrorBox(it) } }
        if (all == null && error == null) item { SkeletonGrid(9) }
        if (all != null && items.isEmpty()) item {
            Txt(if (liked?.own != true) w.noAccount else if (all.isEmpty()) w.nothing else w.noneOfType, color = colours.muted)
        }
        grid(items, key = { it.id }) { m ->
            Card(m.posterPath, m.title, m.year, m.type, if (m.isPlayable) "" else m.status, 0.0, small = true, lines = 1, onLong = { app.libraryMenu(m, null) { app.change(listOf(m), it, {}, {}) } }) {
                app.go("/media/${m.id}")
            }
        }
    }
}
