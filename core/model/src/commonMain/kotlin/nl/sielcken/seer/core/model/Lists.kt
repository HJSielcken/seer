package nl.sielcken.seer.core.model

/** What the calendar says of an episode or a release. */
val CalendarEntry.label: String
    get() = when {
        kind == "episode" && episodes > 1 -> Strings.Calendar.episodes(episodeCode(season), episodes)
        kind == "episode" -> listOf(episodeCode(season, episode), episodeTitle).filter { it.isNotEmpty() }.joinToString(" · ")
        kind == "digital" -> Strings.Home.digital
        else -> Strings.Home.cinema
    }

fun typeName(type: String): String = if (type == SERIES) Strings.Types.series else Strings.Types.movie

/** "★ 8.1", or nothing without a score. */
fun stars(value: Double): String = if (value > 0) "★ ${fixed(value, 1)}" else ""

/** "2021 · Movie". */
fun dotted(vararg parts: String): String = parts.filter { it.isNotEmpty() }.joinToString(" · ")
fun yearText(year: Int): String = if (year > 0) "$year" else ""

/**
 * The results of a search with what you have first. Titles of the library don't wait for TMDB, which also knows other
 * names of what you have. [found] is null while there is no answer yet.
 */
fun libraryFirst(library: List<Media>, words: String, found: List<Found>?): List<Found> {
    val status = library.associate { (it.type to it.tmdbId) to it.status }
    val mine = library.matching(words, found.orEmpty(), waiting = found == null).take(10).map {
        Found(it.type, it.tmdbId, it.title, it.year, it.overview, it.posterPath, it.backdropPath, it.rating, it.id, it.status)
    }
    val shown = mine.mapTo(mutableSetOf()) { it.type to it.tmdbId }
    val rest = found.orEmpty().filter { (it.type to it.tmdbId) !in shown }
    return mine + rest.sortedBy { (it.type to it.tmdbId) !in status }
}
