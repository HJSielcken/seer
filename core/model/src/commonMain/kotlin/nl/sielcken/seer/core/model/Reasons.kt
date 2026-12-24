package nl.sielcken.seer.core.model

/**
 * The server's reasons to turn down a release (internal/release and internal/core), as people say them. Those not
 * listed read well as they are.
 */
object Reasons {
    private val r = Strings.Releases
    private val m = Strings.Missing
    private val resolution = Regex("^resolution (\\S+) not allowed$")
    private val word = Regex("^blocked word: (.+)$")

    private val words = mapOf(
        "different IMDb id" to r.otherTitle, "title does not match" to r.otherTitle, "wrong year" to r.otherYear,
        "no year in name" to r.noYear, "movie collection" to r.collection, "no season or episode in name" to r.noEpisode,
        "wrong season" to r.otherSeason, "contains other seasons" to r.otherSeasons, "single episode, wanted season pack" to r.oneEpisode,
        "wrong episode" to r.otherEpisode, "looks like an episode" to r.looksEpisode, "cam/telesync" to r.cam,
        "unknown resolution" to r.unknownQuality, "not enough seeders" to r.fewSeeders, "no info hash" to r.untracked,
        "blocklisted" to r.blocked, "blocklisted by name" to r.blocked, "moved to another title before" to r.moved,
    )

    /** As they follow a number: "3 with too few seeders". */
    private val phrases = mapOf(
        "cam/telesync" to m.cam, "not enough seeders" to m.fewSeeders, "unknown resolution" to m.unknownQuality,
        "movie collection" to m.otherMovies, "contains other seasons" to m.otherSeasons, "no year in name" to m.noYear,
        "no info hash" to m.untracked, "has episodes you have" to m.haveEpisodes, "whole season" to m.wholeSeason,
        "blocklisted" to m.blocked, "blocklisted by name" to m.blocked, "moved to another title before" to m.moved,
    )

    private fun quality(reason: String) = resolution.find(reason)?.let { qualityName(it.groupValues[1]) }
    fun inWords(reason: String): String = quality(reason)?.let { r.notAllowed(it) } ?: words[reason] ?: reason
    private fun phrase(reason: String): String =
        quality(reason)?.let { m.inQuality(it) } ?: word.find(reason)?.let { m.withWord(it.groupValues[1]) } ?: phrases[reason] ?: reason

    fun of(rejected: List<String>): String = rejected.map(::inWords).distinct().joinToString(", ")

    /** "10 found: 7 filmed in a cinema, 3 dubbed in Ukrainian." */
    fun summary(outcome: Outcome): String {
        val counts = outcome.reasons.groupBy { phrase(it.reason) }.map { (text, list) -> text to list.sumOf { it.count } }
        val found = outcome.found
        if (counts.size == 1) return m.foundAll(found, if (found == 1) "" else if (found == 2) m.both else m.all, counts[0].first)
        val shown = counts.take(if (counts.size > 3) 2 else 3)
        val rest = found - shown.sumOf { it.second }
        return m.found(found, shown.joinToString(", ") { "${it.second} ${it.first}" } + if (rest > 0) Strings.Common.and + Count.others(rest) else "")
    }
}

/** "4K", or what the name of a release says. */
val Release.quality: String get() = qualityName(info.resolution)
val Release.kind: String get() = releaseKind(info.source, info.codec).ifEmpty { Strings.Releases.unknownKind }

/** "4.1 GB · 2.0 GB per hour · 12 seeders". */
val Release.sizeText: String
    get() = dotted(bytes(size), if (mbPerHour > 0) Strings.Releases.perHour(fixed(mbPerHour / 1000.0, 1)) else "", Count.seeders(seeders))

/** The same when another site turns out to have it too, so a row stays open. */
val Release.key: String get() = infoHash.ifEmpty { "$indexer $title" }
val Release.places: List<Place> get() = listOf(Place(indexer, infoUrl)) + also

enum class ReleaseSort(val label: String, val order: Comparator<Release>) {
    SCORE(Strings.Releases.bestFirst, compareByDescending { it.score }),
    SEEDERS(Strings.Releases.mostSeeders, compareByDescending { it.seeders }),
    SIZE(Strings.Releases.largest, compareByDescending { it.size }),
}
