package nl.sielcken.seer.core.model

private val w = Strings.Library

/** What the library can be narrowed down to; the same words as the filters in the address of the web app. */
enum class LibraryStatus(val key: String, val label: String, val fits: (Media) -> Boolean) {
    MISSING("missing", w.missing, { it.status in setOf("wanted", "notfound", "space") || (it.status == "partial" && it.monitored) }),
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

/** What to look for in the quality of a title: [SETTINGS], [OWN] or one quality by its [key], as the web app has it in its address. */
object QualityFilter {
    const val SETTINGS = "settings"
    const val OWN = "own"

    fun key(list: List<String>) = list.joinToString(",")
    fun fits(quality: String, m: Media) = when (quality) {
        "" -> true
        SETTINGS -> m.resolutions.isEmpty()
        OWN -> m.resolutions.isNotEmpty()
        else -> key(m.resolutions) == quality
    }

    /** The key of [Better] in the address, where [SETTINGS] is as in Settings and empty is any. */
    fun better(key: String) = Better.entries.find { it.key.ifEmpty { SETTINGS } == key }

    fun words(quality: String) = when (quality) {
        SETTINGS -> w.qualityAsInSettings
        OWN -> w.qualityOwn
        else -> Quality.label(quality.split(","))
    }

    /** What there is to pick from: the qualities the titles have, and [now]. */
    fun choices(items: List<Media>, now: String): List<Pair<String, String>> =
        listOf("" to w.any, SETTINGS to Strings.Quality.asInSettings, OWN to Strings.Quality.notAsInSettings) +
            (items.map { key(it.resolutions) } + now).filter { it.isNotEmpty() && it != SETTINGS && it != OWN }.distinct().sortedDescending().map { it to words(it) }
}

/** Whether there is something to play. A series counts as soon as one of its episodes is there. */
val Media.isPlayable get() = hasFile || episodeFiles > 0

data class LibraryFilter(
    val type: String = "",
    val status: LibraryStatus? = null,
    val genre: String = "",
    val from: Int? = null,
    val to: Int? = null,
    /** Whether auto-download is on, or null for any. */
    val auto: Boolean? = null,
    val onlyMissingSubtitles: Boolean = false,
    /** Also the titles there is nothing to play of. */
    val everything: Boolean = false,
    /** One of [QualityFilter]'s, or empty for any. */
    val quality: String = "",
    val better: Better? = null,
) {
    /** On unless everything or a status is asked for: a status is about what isn't there yet. */
    val onlyPlayable get() = !everything && status == null

    fun withOnlyPlayable(on: Boolean) = if (on) copy(everything = false, status = null) else copy(everything = true)

    /** Without anything chosen, apart from [everything], which has a switch of its own on the page. */
    val cleared get() = LibraryFilter(everything = everything)

    fun fits(m: Media): Boolean = (!onlyPlayable || m.isPlayable) && (type.isEmpty() || m.type == type) && (status == null || status.fits(m)) &&
        (genre.isEmpty() || genre in m.genres) && (from == null || m.year >= from) && (to == null || m.year in 1..to) &&
        (auto == null || m.monitored == auto) && (!onlyMissingSubtitles || m.missingSubtitles) && QualityFilter.fits(quality, m) && (better == null || Better.of(m) == better)

    /** What is chosen besides the type, which has a switch of its own on the page. */
    val more: List<String>
        get() = listOfNotNull(
            status?.label, genre.ifEmpty { null }, if (quality.isEmpty()) null else QualityFilter.words(quality), better?.words,
            auto?.let { if (it) Strings.Status.autoOn else Strings.Status.autoOff },
            when {
                from != null && to != null -> if (from == to) "$from" else w.years(from, to)
                from != null -> w.from(from)
                to != null -> w.until(to)
                else -> null
            },
            if (onlyMissingSubtitles) w.missingSubtitles else null,
        )

    /** Everything chosen, in words. */
    val words: List<String> get() = listOfNotNull(if (type.isEmpty()) null else if (type == SERIES) Strings.Types.series else Strings.Types.movies) + more
}

/** The titles that fit, in order. [words] are looked for in all titles, so a typo is only guessed at when nothing has them, also not behind the filter. */
fun List<Media>.shown(filter: LibraryFilter, words: String, sort: LibrarySort): List<Media> {
    val list = (if (words.isBlank()) this else findTitles(words)).filter(filter::fits)
    return if (sort.order == null) list else list.sortedWith(sort.order)
}
