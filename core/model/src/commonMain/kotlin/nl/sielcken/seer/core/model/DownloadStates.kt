package nl.sielcken.seer.core.model

private val w = Strings.Downloads
private const val MB = 1L shl 20

fun speed(bytes: Long): String = "${bytes(bytes).ifEmpty { "0 B" }}/s"

/** The speed limits qBittorrent keeps to now, for under the switch that has streams keep to them too. */
fun Transfer?.limitsNow(): String {
    val f = Strings.Form
    if (this == null) return f.streamsLimitsHint
    if (dl_rate_limit <= 0 && up_rate_limit <= 0) return f.streamsLimitsNone
    fun limit(n: Long) = when {
        n <= 0 -> f.noSpeedLimit
        n < MB -> speed(n)
        else -> fixed(n / MB.toDouble(), 1).removeSuffix(".0") + " MB/s"
    }
    return f.streamsLimitsNow(limit(dl_rate_limit), limit(up_rate_limit))
}

fun sizeOr0(bytes: Long): String = bytes(bytes).ifEmpty { "0 B" }

private val states = mapOf(
    "downloading" to w.stateDownloading, "forcedDL" to w.stateForced, "metaDL" to w.stateMetadata, "forcedMetaDL" to w.stateMetadata,
    "stalledDL" to w.stateStalled, "queuedDL" to w.stateQueued, "pausedDL" to w.statePaused, "stoppedDL" to w.statePaused,
    "checkingDL" to w.stateChecking, "checkingResumeData" to w.stateChecking, "moving" to w.stateMoving, "uploading" to w.stateSeeding,
    "stalledUP" to w.stateSeeding, "pausedUP" to w.stateDone, "stoppedUP" to w.stateDone, "queuedUP" to w.stateDone, "forcedUP" to w.stateSeeding,
    "error" to w.stateError, "missingFiles" to w.stateMissing,
)

/** What qBittorrent is doing with it, in a word. */
val Download.stateLabel: String
    get() = live?.state?.let { states[it] ?: it }?.ifEmpty { null }
        ?: when (status) { "queued" -> w.stateQueued; "downloading" -> w.stateDownloading; "completed" -> w.stateDownloaded; else -> status }

/** How the downloads of a series are doing, counted in this order. */
enum class Phase(val count: (Any) -> String, val bad: Boolean = false) {
    DOWNLOADING(w::phaseDownloading), IMPORTING(w::phaseImporting), WAITING(w::phaseWaiting), PAUSED(w::phasePaused),
    STUCK(w::phaseStuck, true),
}

fun Download.phase(format: Format): Phase = when {
    status == "completed" -> Phase.IMPORTING
    isPaused -> Phase.PAUSED
    inTrouble -> Phase.STUCK
    format.finish(this) != null || live?.state == "downloading" || live?.state == "forcedDL" -> Phase.DOWNLOADING
    else -> Phase.WAITING
}

enum class DownloadFilter(val label: String, val fits: (Download) -> Boolean) {
    ALL(Strings.Common.all, { true }),
    RUNNING(w.running, { it.isRunning }),
    PAUSED(w.paused, { it.isPaused }),
    TROUBLE(w.stuck, { it.inTrouble }),
}

/**
 * The downloads of a series together, at the place of the first. A movie, or a series with one download, stays by
 * itself, but a season pack opens to its episodes like the rest.
 */
fun grouped(items: List<Download>): List<List<Download>> =
    items.groupBy { if (it.mediaType == SERIES && it.season != null) "m${it.mediaId}" else "d${it.id}" }.values.toList()

/** "Seasons 1 to 3 and specials". */
fun seasonsText(seasons: List<Int>): String {
    val n = seasons.filter { it > 0 }.sorted()
    val text = when {
        n.isEmpty() -> ""
        n.size == 1 -> seasonName(n[0])
        n.size > 2 && n.last() - n[0] == n.size - 1 -> w.seasonsTo(n[0], n.last())
        else -> w.seasonsAnd(if (n.size == 2) listed(n.map { "$it" }) else n.joinToString(", "))
    }
    return listOf(text, if (0 in seasons) w.specials else "").filter { it.isNotEmpty() }.joinToString(Strings.Common.and)
}

/** The files of a download: [main] is what goes in the library (with what is blocked), [more] the rest by folder. */
class SortedFiles(val main: List<TorrentFile>, val more: List<Pair<String, List<TorrentFile>>>)

/** Names lose the folder that everything is in. */
fun sortFiles(movie: Boolean, files: List<TorrentFile>): SortedFiles {
    val top = files.firstOrNull()?.name?.substringBefore('/').orEmpty() + "/"
    val all = if (files.all { it.name.startsWith(top) }) files.map { it.copy(name = it.name.drop(top.length)) } else files
    val videos = all.filter { it.kind == "video" }.sortedByDescending { it.size }
    val episodes = videos.filter { it.episodes.isNotEmpty() }.sortedBy { it.episodes[0] }
    val main = all.filter { it.kind == "blocked" } + if (movie) videos.take(1) else episodes.ifEmpty { videos }
    val more = (all - main.toSet()).groupBy { it.name.substringBeforeLast('/', "") }
        .map { (folder, list) -> folder to list.sortedWith(compareBy(naturally) { it.name }) }
        .sortedWith(compareBy<Pair<String, List<TorrentFile>>> { it.first.isEmpty() }.thenBy(naturally) { it.first })
    return SortedFiles(main, more)
}

/** "E2" before "E10". */
internal val naturally = Comparator<String> { a, b ->
    val parts = Regex("\\d+|\\D+")
    val x = parts.findAll(a.lowercase()).map { it.value }.toList()
    val y = parts.findAll(b.lowercase()).map { it.value }.toList()
    for (i in 0 until minOf(x.size, y.size)) {
        val n = x[i].toLongOrNull()
        val m = y[i].toLongOrNull()
        val c = if (n != null && m != null) n.compareTo(m) else x[i].compareTo(y[i])
        if (c != 0) return@Comparator c
    }
    x.size - y.size
}
