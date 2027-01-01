package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

// Watching a torrent while it comes in, without a download (`internal/stream`). The web app's copy is `web/src/streaming.js`.

private val w = Strings.Stream

/** A release that can be streamed, from `/api/streams/search`. Those that play on the device come first, the best of them first. */
@Serializable
data class StreamOffer(
    val id: String = "", val title: String = "", val indexer: String = "", val infoUrl: String = "", val also: List<Place> = emptyList(), val seeders: Int = 0,
    /** Of the torrent. */
    val size: Long = 0,
    /** About, of what you watch; 0 when it isn't known. */
    val fileSize: Long = 0,
    /** It has other episodes too. */
    val pack: Boolean = false,
    val info: ReleaseInfo = ReleaseInfo(),
    /** So few people have it that the video may stop at times. */
    val few: Boolean = false,
    /** Why the device most likely can't play it, or nothing. */
    val unfit: String = "",
    /** What seer has to convert for the device: nothing, "container", "sound" or "picture". */
    val converts: String = "",
    /** Converting that may go slower than it plays, as the server has no graphics chip for it. */
    val slow: Boolean = false,
) {
    val mayFail get() = unfit.isNotEmpty() || slow || few
    val redraws get() = converts == "picture"

    /** How it plays on the device. */
    val playsHow get() = when {
        unfit.isNotEmpty() -> unfit
        slow -> w.slow
        few -> w.few
        else -> when (converts) { "container" -> w.fitsContainer; "sound" -> w.fitsSound; "picture" -> w.fitsPicture; else -> w.fits }
    }

    val quality get() = qualityName(info.resolution)
    val kind get() = releaseKind(info.source, info.codec).ifEmpty { Strings.Releases.unknownKind }
    val places get() = listOf(Place(indexer, infoUrl)) + also

    /** "1.2 GB of a pack of 9.8 GB · 84 seeders". */
    val sizeText: String
        get() = dotted(if (!pack) bytes(size) else if (fileSize > 0) w.ofPack(bytes(fileSize), bytes(size)) else w.aPack(bytes(size)), Count.seeders(seeders))
}

/** One line of a search that answers in parts, as [ReleaseSearch]. */
@Serializable
data class StreamSearch(val releases: List<StreamOffer> = emptyList(), val errors: List<String> = emptyList(), val sites: Int = 0, val waiting: List<String> = emptyList())

enum class StreamSort(val label: String, val order: Comparator<StreamOffer>) {
    BEST(Strings.Releases.bestFirst, Comparator { _, _ -> 0 }), // the server puts the best first
    SEEDERS(Strings.Releases.mostSeeders, compareByDescending { it.seeders }),
    SMALLEST(w.smallest, compareBy { if (it.fileSize > 0) it.fileSize else it.size }),
}

/** What a stream is of. */
@Serializable
data class StreamTitle(val mediaId: Long = 0, val type: String = MOVIE, val tmdbId: Long = 0, val title: String = "", val season: Int = 0, val episode: Int = 0, val line: String = "")

/** `/api/streams/{id}`: how it does. */
@Serializable
data class StreamStatus(
    val state: String = "", val error: String = "", val peers: Int = 0, val speed: Long = 0, val size: Long = 0,
    /** How much of it is in memory from where you watch. */
    val ahead: Long = 0,
    /** It takes so long that another torrent is a better idea. */
    val late: Boolean = false,
    val release: String = "", val title: StreamTitle = StreamTitle(), val seconds: Double = 0.0,
    /** The name of the video, and what it takes to search subtitles for it. */
    val file: String = "", val subtitleLanguages: List<String> = emptyList(), val canFindSubtitles: Boolean = false,
) {
    val isReady get() = state == "ready"
    val isFailed get() = state == "failed"

    /** "23 peers · 4 MB per second". */
    val speedText get() = w.speed(plural(peers, Strings.Count.peer, Strings.Count.peers), bytes(speed).ifEmpty { "0 KB" })

    /** What you see until there is enough of it. */
    val startText get() = if (peers > 0) speedText else w.finding

    /** With how much can be watched already: "23 peers · 4 MB per second · 5 min ready". */
    val playText: String get() {
        val time = playTime(if (size > 0) ahead.toDouble() / size * seconds else 0.0)
        return dotted(speedText, if (time.isEmpty()) "" else w.ready(time))
    }
}

/** An episode that is out and that the library lacks. [today] is an ISO date. */
fun Episode.isStreamable(today: String) = !hasFile && season > 0 && airDate.isNotEmpty() && airDate <= today

/**
 * The first one of those after what you watched last, but only when it is the next one to watch: not while the library
 * has one before it that you haven't seen to the end. [played] has what of the series you watched, as in [PlayInfo].
 */
fun nextToStream(episodes: List<Episode>, played: List<WatchProgress>, today: String): Episode? {
    val order = compareBy<Pair<Int, Int>>({ it.first }, { it.second })
    val last = played.filter { it.played || it.position > 0 }.map { it.season to it.episode }.maxWithOrNull(order) ?: (0 to 0)
    val seen = played.filter { it.isSeen }.map { it.season to it.episode }.toSet()
    val first = episodes.filter { it.isStreamable(today) && order.compare(it.season to it.episode, last) > 0 }.minWithOrNull(compareBy({ it.season }, { it.episode })) ?: return null
    val waits = episodes.any {
        val at = it.season to it.episode
        it.hasFile && it.season > 0 && order.compare(at, last) >= 0 && order.compare(at, first.season to first.episode) < 0 && at !in seen
    }
    return if (waits) null else first
}

/** For a series that isn't in the library, of which only the seasons are known. */
fun firstToStream(seasons: List<SeasonSummary>, today: String): Episode? =
    if (seasons.any { s -> s.season_number == 1 && s.air_date.orEmpty().let { it.isNotEmpty() && it <= today } }) Episode(season = 1, episode = 1) else null

/** The page of the player for a stream, as [watchRoute]. */
fun streamRoute(id: String, at: Double? = null, move: String? = null) = "/watch/stream/$id" + if (move != null) "?move=$move" else if (at == null) "" else "?at=${at.toInt()}"
