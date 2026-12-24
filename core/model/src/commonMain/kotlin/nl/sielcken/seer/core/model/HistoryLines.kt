package nl.sielcken.seer.core.model

private val w = Strings.History

/** What can happen, with its icon. */
enum class HistoryKind(val key: String, val label: String, val icon: String, val bad: Boolean = false, val many: String = "") {
    REQUESTED("requested", w.requested, "plus"),
    APPROVED("approved", w.approved, "check"),
    DECLINED("declined", w.declined, "x", bad = true),
    WITHDRAWN("withdrawn", w.withdrawn, "x"),
    GRABBED("grabbed", w.grabbed, "activity", many = w.manyGrabbed),
    IMPORTED("imported", w.imported, "play"),
    UPGRADED("upgraded", w.upgraded, "up", many = w.manyUpgraded),
    SUBTITLE("subtitle", w.subtitle, "subtitle"),
    FAILED("failed", w.failed, "warn", bad = true, many = w.manyFailed),
    REMOVED("removed", w.removed, "trash", many = w.manyRemoved),
    CANCELLED("cancelled", w.cancelled, "x", many = w.manyCancelled),
    DELETED("deleted", w.deleted, "trash"),
    WAITING("waiting", w.waiting, "warn"),
    MOVED("moved", w.moved, "out"),
    BROKEN("broken", w.broken, "warn", bad = true),
    SOLVED("solved", w.solved, "check"),
    PROBLEM("problem", w.problem, "warn"),
    ANSWERED("answered", w.answered, "check"),
    ;

    companion object { fun of(key: String) = entries.find { it.key == key } }
}

enum class HistoryFilter(val label: String, val kinds: String) {
    ALL(Strings.Common.all, ""),
    REQUESTS(w.filterRequests, "requested,approved,declined,withdrawn"),
    DOWNLOADS(w.filterDownloads, "grabbed"),
    READY(w.filterReady, "imported,upgraded,subtitle"),
    FAILED(w.filterFailed, "failed,removed,cancelled,waiting"),
}

val HistoryLine.label: String get() = HistoryKind.of(kind)?.label ?: kind
val HistoryLine.icon: String get() = HistoryKind.of(kind)?.icon ?: "info"
val HistoryLine.isBad: Boolean get() = HistoryKind.of(kind)?.bad == true
val HistoryLine.shownTitle: String get() = title.replace(Regex(" \\(\\d{4}\\)$"), "")

/** "Season 27, episode 15", or nothing for a movie. */
fun partOf(season: Int?, episodes: List<Int>): String = when {
    season == null -> ""
    episodes.isEmpty() -> seasonName(season)
    else -> "${seasonName(season)}, ${episodeWords(episodes)}"
}
fun episodeWords(episodes: List<Int>): String = "${if (episodes.size > 1) Strings.Count.episodes else Strings.Count.episode} ${numbers(episodes)}"
val HistoryRelease.part: String get() = partOf(season, episodes)

/** "1080p Blu-ray, x265". */
val HistoryRelease.qualityText: String
    get() = listOf(qualityName(resolution), releaseKind(source, codec)).filter { it.isNotEmpty() }.joinToString(if (source.isNotEmpty()) " " else ", ")

/** The heading of a step: "Season 2, episode 4 ready", or "Download started · Season 2". */
val HistoryLine.heading: String
    get() {
        val part = release?.part.orEmpty()
        val end = when (HistoryKind.of(kind)) {
            HistoryKind.GRABBED -> w.endedStarted
            HistoryKind.IMPORTED -> w.endedImported
            HistoryKind.FAILED -> w.endedFailed
            HistoryKind.CANCELLED -> w.endedCancelled
            else -> ""
        }
        return if (part.isNotEmpty() && end.isNotEmpty()) "$part $end" else dotted(label, part)
    }

/** The line under it. */
val HistoryLine.about: String
    get() {
        val r = release ?: return detail
        return dotted(r.qualityText, if (kind != "grabbed") bytes(download?.size ?: 0) else "", if (kind != "failed") r.note else "")
    }

/** The events of each day, put together by title at the place of the newest. What isn't about a title goes by its name. */
fun byDay(events: List<HistoryLine>, format: Format): List<Pair<kotlinx.datetime.LocalDate, List<List<HistoryLine>>>> =
    events.mapNotNull { e -> format.dateOf(e.at)?.let { it to e } }.groupBy({ it.first }, { it.second })
        .map { (day, list) -> day to list.groupBy { if (it.mediaId != 0L) "${it.mediaId}" else it.title }.values.toList() }

/** What says most of a day: a subtitle only counts when there is nothing else. */
fun mainOf(events: List<HistoryLine>): HistoryLine = events.firstOrNull { it.kind != "subtitle" } ?: events[0]

/** The last thing that happened that day, counted when it happened more than once, and what it was about. */
fun summary(events: List<HistoryLine>): Pair<String, String> {
    val last = mainOf(events)
    val release = last.release ?: return last.label to last.detail
    val same = events.filter { it.kind == last.kind }.mapNotNull { it.release }
    if (same.size == 1) {
        val quality = listOf(qualityName(release.resolution), if (release.season == null) sourceName(release.source) else "").filter { it.isNotEmpty() }.joinToString(" ")
        return last.label to dotted(release.part, if (last.kind == "failed") release.note else quality)
    }
    val seasons = same.mapNotNull { it.season }.distinct().sorted()
    val where = if (seasons.size == 1) seasonName(seasons[0]) else listed(seasons.map { if (it == 0) Strings.Downloads.specials else "S$it" })
    if (last.kind == "imported") {
        val known = same.all { it.episodes.isNotEmpty() }
        return (if (known) w.episodesReady(Count.episodes(same.flatMap { r -> r.episodes.map { r.season to it } }.distinct().size)) else last.label) to where
    }
    return "${same.size} ${HistoryKind.of(last.kind)?.many.orEmpty()}".trim() to where
}
