package nl.sielcken.seer.core.model

/** How an episode or a season is doing on the page of its series. */
enum class EpisodeState(val label: String, val tone: Tone) {
    HAVE(Strings.Status.available, Tone.READY),
    DOWNLOADING(Strings.Status.downloading, Tone.BUSY),
    FUTURE(Strings.Status.future, Tone.QUIET),
    TBA(Strings.Status.tba, Tone.QUIET),
    SEARCHING(Strings.Status.wanted, Tone.SEARCHING),
    NOT_FOUND(Strings.Status.notfound, Tone.PLAIN),
    SKIPPED(Strings.Status.unmonitored, Tone.QUIET),
    PARTIAL(Strings.Status.partial, Tone.PLAIN),
}

/** What the card at the top of a title says while nothing of it is here: what it is waiting for, and what happens next. */
data class Standing(val title: String, val text: String = "", val busy: Boolean = false)

/** What follows from what the server says of a title: the states of its episodes and what is missing. [today] is an ISO date. */
class TitleState(private val page: MediaPage, private val today: String) {
    val media = page.media
    val episodes = page.episodes
    private val movie = media.type == MOVIE
    val active = page.downloads.filter { it.isLive }
    private val downloading = page.downloads.coming
    val searching = page.search?.busy == true

    /** The files with an episode in them: none, one, or more versions of it. */
    fun files(e: Episode) = page.files.filter { f -> f.episodes.any { it.season == e.season && it.episode == e.episode } }

    /** The quality a season has of its own, or none; without one it has that of the series ([seriesQuality]), as an episode has that of its season. */
    fun ownQuality(season: Int) = page.seasonResolutions[season].orEmpty()
    val seriesQuality get() = media.resolutions.ifEmpty { page.defaultResolutions }
    fun seasonQuality(season: Int) = ownQuality(season).ifEmpty { seriesQuality }

    /** Specials come last. */
    val seasons: List<Int> = episodes.map { it.season }.distinct().sortedWith(compareBy({ it == 0 }, { it }))
    fun of(season: Int) = episodes.filter { it.season == season }

    /** What the page lists: to watch, only what [play] can play or what can be [streamed], and everything without [play]. */
    fun shown(season: Int, play: PlayInfo?, streamed: Boolean = false) = of(season).filter { play == null || play.of(it) != null || streamed && it.isStreamable(today) }
    fun shownSeasons(play: PlayInfo?, streamed: Boolean = false) = seasons.filter { shown(it, play, streamed).isNotEmpty() }

    private fun plain(e: Episode): EpisodeState = when {
        e.hasFile -> EpisodeState.HAVE
        (e.season to e.episode) in downloading -> EpisodeState.DOWNLOADING
        e.airDate.isEmpty() -> EpisodeState.TBA
        e.airDate > today -> EpisodeState.FUTURE
        isOn(e) -> EpisodeState.SEARCHING
        else -> EpisodeState.SKIPPED
    }

    fun of(e: Episode): EpisodeState = plain(e).let {
        if (it == EpisodeState.SEARCHING && !searching && outcome(e.season)?.episodes?.contains(e.episode) == true) EpisodeState.NOT_FOUND else it
    }

    /** A series that is off keeps what its seasons were set to, but does nothing with it. */
    fun isOn(e: Episode) = media.monitored && e.monitored

    fun outcome(season: Int): Outcome? = page.search?.outcomes?.find { it.season == season }

    fun isMissing(season: Int) = season > 0 && of(season).any { plain(it) == EpisodeState.SEARCHING }
    val isMissing get() = if (movie) media.status in setOf("wanted", "notfound", "space") else seasons.any { isMissing(it) }

    /** What is going on in a season, else what you have of what is out. What nobody asked for has no label. */
    fun label(season: Int): EpisodeState? {
        val states = of(season).map { of(it) }
        return when {
            EpisodeState.DOWNLOADING in states -> EpisodeState.DOWNLOADING
            EpisodeState.SEARCHING in states -> EpisodeState.SEARCHING
            EpisodeState.NOT_FOUND in states -> EpisodeState.NOT_FOUND
            EpisodeState.HAVE in states -> if (EpisodeState.SKIPPED in states) EpisodeState.PARTIAL else EpisodeState.HAVE
            EpisodeState.SKIPPED in states -> null
            EpisodeState.FUTURE in states -> EpisodeState.FUTURE
            else -> EpisodeState.TBA
        }
    }

    /** "10 episodes, 3 watched", of the ones that are listed. */
    fun watchLine(season: Int, play: PlayInfo?, streamed: Boolean = false): String {
        val eps = shown(season, play, streamed)
        val seen = play?.watched(eps).orEmpty()
        return Count.episodes(eps.size) + if (seen.isEmpty()) "" else ", $seen"
    }

    /** "8 of 10 · 2 not out yet · auto-download on". */
    fun line(season: Int): String {
        val eps = of(season)
        val unaired = eps.count { it.airDate.isEmpty() || it.airDate > today }
        val on = eps.count(::isOn)
        val w = Strings.Title
        return w.seasonState(eps.count { it.hasFile }, eps.size) + (if (unaired > 0) w.notOutYet(unaired) else "") +
            if (on > 0 && eps.any { !it.hasFile && !isOn(it) }) w.autoOnFor(on) else if (on > 0) w.autoOn else w.autoOff
    }

    /** Until somebody chooses, the season you are watching is open. To manage, one with something going on comes first. */
    fun openSeason(play: PlayInfo?, manages: Boolean, streamed: Boolean = false): Int? =
        seasons.takeIf { manages }?.lastOrNull { s -> of(s).any { plain(it) in setOf(EpisodeState.DOWNLOADING, EpisodeState.SEARCHING) } }
            ?: play?.takeIf { p -> p.items.any { it.played || it.position > 0 } }?.next?.season ?: shownSeasons(play.takeIf { !manages }, streamed).singleOrNull()

    /** How it is doing, in the place where Watch says how far you are: "Ready, 2 of 2 episodes". */
    fun status(format: Format): String {
        val status = Status.of(media.status)?.label ?: media.status
        val more = summary(format).replaceFirstChar { it.lowercase() }
        val leftAlone = !media.monitored && media.status !in setOf("unmonitored", "pending", "declined")
        return (if (more.isEmpty()) status else Strings.Title.statusLine(status, more)) + if (leftAlone) Strings.Title.autoOff else ""
    }

    /** What the status and the seasons don't say, or nothing. */
    fun summary(format: Format): String {
        val w = Strings.Title
        if (media.status == "pending" || media.status == "declined") return ""
        val next = active.mapNotNull { format.finish(it) }.minOrNull()
        val dates = page.releases
        if (movie) return when {
            active.isNotEmpty() -> next?.let { w.readyAt(format.finishAt(it, around = true)) }.orEmpty()
            media.status == "available" || !media.monitored || dates == null || dates.searchFrom.isEmpty() -> ""
            dates.estimated -> w.searchStartsLatest(format.day(dates.searchFrom))
            else -> w.searchStarts(format.day(dates.searchFrom))
        }
        return listOf(
            if (media.episodeFiles > 0 || (media.monitored && media.episodeCount > 0)) w.have(media.episodeFiles, Count.episodes(media.episodeCount)) else "",
            next?.let { w.nextReadyAt(format.finishAt(it)) }.orEmpty(),
        ).filter { it.isNotEmpty() }.joinToString(" · ").replaceFirstChar { it.uppercase() }
    }

    /** The same card for every title of which nothing is here or on its way, in place of [status]. Of any other title there is none. [manages] is who can do something about it. */
    fun standing(format: Format, manages: Boolean): Standing? {
        val m = Strings.Missing
        if (media.status !in setOf("wanted", "notfound", "space", "waiting", "unmonitored") || hasFiles || media.episodeFiles > 0 || active.isNotEmpty()) return null
        val search = page.search
        val from = page.releases?.searchFrom.orEmpty()
        return when {
            media.status == "unmonitored" -> Standing(m.notDownloaded, if (manages) m.pickOrTurnOn else "")
            media.status == "waiting" -> Standing(Strings.Status.future, if (from.isEmpty()) "" else if (page.releases?.estimated == true) m.searchStartsLatest(format.day(from)) else m.searchStarts(format.day(from)))
            search?.busy == true -> Standing(m.searching, m.takes, busy = true)
            search?.space == true || media.status == "space" -> Standing(m.noSpace, m.noSpaceText)
            else -> {
                val outcomes = if (movie) listOfNotNull(outcome(0)) else search?.outcomes.orEmpty().filter { isMissing(it.season) }
                val found = outcomes.sumOf { it.found }
                val failed = outcomes.flatMap { it.failed }.distinct()
                val out = if (movie) 0 else episodes.count { it.season > 0 && plain(it) == EpisodeState.SEARCHING }
                Standing(
                    if (outcomes.isEmpty()) Status.of(media.status)?.label ?: media.status else if (found > 0) m.nothingFits else if (failed.isNotEmpty()) m.nothingFound else m.noSite,
                    listOf(
                        if (movie && found > 0) Reasons.summary(outcomes.first()) else if (found == 0 && failed.isNotEmpty()) m.noAnswer(listed(failed)) else "",
                        if (out == 1) m.oneOut else if (out > 1) m.episodesOut(out) else "",
                        format.instant(search?.next)?.let { m.looksAgain(format.finishAt(it)) }.orEmpty(),
                    ).filter { it.isNotEmpty() }.joinToString(" "),
                )
            }
        }
    }

    /** There is anything here to have a problem with, or to delete. */
    val hasFiles get() = media.hasFile || episodes.any { it.hasFile }

    /** Searching now only looks for what is missing. */
    val canSearch get() = if (movie) media.monitored && media.status != "available" && active.isEmpty() && page.releases?.searchFrom.isNullOrEmpty() else isMissing

    /** There is more to ask for than what is here or looked for. */
    fun hasMore(title: TmdbTitle?): Boolean = when {
        movie -> !media.monitored && media.status != "available"
        !media.monitored || episodes.any { it.season > 0 && !it.hasFile && !it.monitored } -> true
        else -> (title?.next_episode_to_air != null || title?.status == "Returning Series") && media.newEpisodes != "episodes"
    }
}

/** The next episode to come out, of a series with these [episodes] in the library. TMDB goes on naming one on the day it comes out, also when it is already here. */
fun TmdbTitle.nextToCome(episodes: List<Episode>, today: String): NextEpisode? {
    val here = episodes.filter { it.hasFile }.map { it.season to it.episode }.toSet()
    val theirs = next_episode_to_air?.takeIf { it.air_date.orEmpty() >= today && (it.season_number to it.episode_number) !in here }
    return theirs ?: episodes.filter { it.season > 0 && !it.hasFile && it.airDate >= today }
        .minWithOrNull(compareBy({ it.airDate }, { it.season }, { it.episode }))
        ?.let { NextEpisode(it.airDate, it.season, it.episode, it.title) }
}

/** What can be done with a title, in the order both apps offer it. The [lead] ones are buttons, the first the big one; the rest is in the menu. */
enum class TitleAction(val icon: String, val lead: Boolean = false, val calm: Boolean = false, val danger: Boolean = false) {
    PLAY("play", lead = true),
    RESTART("play"),
    SEEN("check"),
    UNSEEN("x"),
    JELLYFIN("link", lead = true),
    REVIEW("requests", lead = true),
    REQUEST("plus", lead = true),
    STREAM("play", lead = true),
    AUTO("activity", lead = true),
    PICK("list", lead = true, calm = true),
    ADD("library", lead = true, calm = true),
    TRAILER("play", lead = true, calm = true),
    QUALITY("settings"),
    BETTER("up"),
    SUBTITLES("subtitle"),
    DETAILS("info"),
    REPORT("warn"),
    FAVORITE("heart"),
    UNFAVORITE("unheart"),
    HIDE("hide"),
    UNHIDE("eye"),
    WITHDRAW("x", danger = true),
    REMOVE("trash", danger = true),
}
