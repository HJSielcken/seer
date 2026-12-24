package nl.sielcken.seer.core.model

private val w = Strings.Library

/** What the library can be narrowed down to; the same words as the filters in the address of the web app. */
enum class LibraryStatus(val key: String, val label: String, val fits: (Media) -> Boolean) {
    MISSING("missing", Strings.Status.notfound, { it.status in setOf("wanted", "notfound", "space") || (it.status == "partial" && it.monitored) }),
    WAITING("waiting", Strings.Status.waiting, { it.status == "waiting" }),
    DOWNLOADING("downloading", Strings.Status.downloading, { it.status == "downloading" }),
    READY("ready", Strings.Status.available, { it.status == "available" }),
    PARTIAL("partial", Strings.Status.partial, { it.status == "partial" }),
    OFF("off", Strings.Status.unmonitored, { it.status == "unmonitored" }),
}

private val byTitle = compareBy<Media> { it.title.lowercase() }

/** NEWEST is the order the library comes in. */
enum class LibrarySort(val key: String, val label: String, val order: Comparator<Media>?) {
    NEWEST("added", w.newest, null),
    TITLE("title", w.byTitle, byTitle),
    YEAR("year", w.byYear, compareByDescending<Media> { it.year }.then(byTitle)),
    RATING("rating", w.byRating, compareByDescending<Media> { it.rating }.then(byTitle)),
    SIZE("size", w.bySize, compareByDescending<Media> { it.size }.then(byTitle)),
}

/** Whether there is something to play. A series counts as soon as one of its episodes is there. */
val Media.isPlayable get() = hasFile || episodeFiles > 0

data class LibraryFilter(
    val type: String = "",
    val status: LibraryStatus? = null,
    val genre: String = "",
    val from: Int? = null,
    val to: Int? = null,
    val onlyOff: Boolean = false,
    val onlyMissingSubtitles: Boolean = false,
    /** Also the titles there is nothing to play of. */
    val everything: Boolean = false,
) {
    /** On unless everything or a status is asked for: a status is about what isn't there yet. */
    val onlyPlayable get() = !everything && status == null

    fun withOnlyPlayable(on: Boolean) = if (on) copy(everything = false, status = null) else copy(everything = true)

    /** Without anything chosen, apart from [everything], which has a switch of its own on the page. */
    val cleared get() = LibraryFilter(everything = everything)

    fun fits(m: Media): Boolean = (!onlyPlayable || m.isPlayable) && (type.isEmpty() || m.type == type) && (status == null || status.fits(m)) &&
        (genre.isEmpty() || genre in m.genres) && (from == null || m.year >= from) && (to == null || m.year in 1..to) &&
        (!onlyOff || !m.monitored) && (!onlyMissingSubtitles || m.missingSubtitles)

    /** What is chosen besides the type, which has a switch of its own on the page. */
    val more: List<String>
        get() = listOfNotNull(
            status?.label, genre.ifEmpty { null },
            when {
                from != null && to != null -> if (from == to) "$from" else w.years(from, to)
                from != null -> w.from(from)
                to != null -> w.until(to)
                else -> null
            },
            if (onlyOff) Strings.Status.autoOff else null,
            if (onlyMissingSubtitles) w.missingSubtitles else null,
        )

    /** Everything chosen, in words. */
    val words: List<String> get() = listOfNotNull(if (type.isEmpty()) null else if (type == SERIES) Strings.Types.series else Strings.Types.movies) + more
}

/** The titles that fit, in order. [words] are looked for in the titles. */
fun List<Media>.shown(filter: LibraryFilter, words: String, sort: LibrarySort): List<Media> {
    val q = words.trim()
    val list = filter { filter.fits(it) && (q.isEmpty() || it.title.contains(q, true) || it.originalTitle.contains(q, true)) }
    return if (sort.order == null) list else list.sortedWith(sort.order)
}
