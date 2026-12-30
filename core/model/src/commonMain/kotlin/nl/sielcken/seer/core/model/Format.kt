@file:OptIn(ExperimentalTime::class)

package nl.sielcken.seer.core.model

import kotlin.math.abs
import kotlin.math.roundToLong
import kotlin.time.Clock
import kotlin.time.Duration.Companion.days
import kotlin.time.Duration.Companion.seconds
import kotlin.time.ExperimentalTime
import kotlin.time.Instant
import kotlinx.datetime.DateTimeUnit
import kotlinx.datetime.LocalDate
import kotlinx.datetime.LocalDateTime
import kotlinx.datetime.TimeZone
import kotlinx.datetime.isoDayNumber
import kotlinx.datetime.number
import kotlinx.datetime.plus
import kotlinx.datetime.toLocalDateTime

/** Dates, times, sizes and names as people read them, alike in the web app and here. The clock can be set, for tests. */
class Format(private val zone: TimeZone = TimeZone.currentSystemDefault(), private val clock: Clock = Clock.System) {
    private val words = Strings.Time
    private val months = words.months.split(',')
    private val weekdays = words.weekdays.split(',')

    fun now(): Instant = clock.now()
    fun today(): LocalDate = now().toLocalDateTime(zone).date

    fun instant(text: String?): Instant? = text?.takeIf { it.isNotEmpty() }?.let { runCatching { Instant.parse(it) }.getOrNull() }
    private fun local(at: Instant): LocalDateTime = at.toLocalDateTime(zone)
    fun dateOf(text: String?): LocalDate? = when {
        text.isNullOrEmpty() -> null
        text.length <= 10 -> runCatching { LocalDate.parse(text) }.getOrNull()
        else -> instant(text)?.let { local(it).date }
    }

    fun clock(at: Instant): String = local(at).let { "${pad(it.hour)}:${pad(it.minute)}" }
    fun clock(text: String?): String = instant(text)?.let(::clock).orEmpty()

    /** To the second, for the logs. */
    fun clockSeconds(text: String?): String = instant(text)?.let { "${clock(it)}:${pad(local(it).second)}" }.orEmpty()

    fun ago(text: String?): String {
        val at = instant(text) ?: return ""
        val s = (now() - at).inWholeSeconds
        return when {
            s < 60 -> words.justNow
            s < 3600 -> words.minutesAgo(s / 60)
            s < 86400 -> words.hoursAgo(s / 3600)
            s < 86400 * 7 -> words.daysAgo(s / 86400)
            else -> day(local(at).date)
        }
    }

    /** "23 December", with the year when it isn't this one. */
    fun day(date: LocalDate): String =
        "${date.day} ${months[date.month.number - 1]}" + if (date.year != today().year) " ${date.year}" else ""

    /** "23 December", whatever the year. */
    fun dayMonth(date: LocalDate): String = "${date.day} ${month(date)}"

    /** The same for a date (2026-12-23) or a moment as the server writes it. */
    fun day(text: String?): String {
        if (text.isNullOrEmpty()) return ""
        val date = runCatching { LocalDate.parse(text.take(10)) }.getOrNull() ?: return text
        return day(date)
    }

    /** A moment in full: "23 December, 14:03". */
    fun dateTime(text: String?): String = instant(text)?.let { words.moment(day(local(it).date), clock(it)) }.orEmpty()

    fun weekday(date: LocalDate): String = weekdays[date.dayOfWeek.isoDayNumber - 1]
    fun shortWeekday(date: LocalDate): String = weekday(date).take(3)
    fun month(date: LocalDate): String = months[date.month.number - 1]

    /** When a download is done, or null when nobody knows (qBittorrent says 100 days for "never"). */
    fun finish(d: Download): Instant? = if (d.eta in 1..<NEVER) now() + d.eta.seconds else null

    fun finishLabel(at: Instant): String {
        val date = local(at).date
        return when (date) {
            today() -> clock(at)
            today().plus(1, DateTimeUnit.DAY) -> words.tomorrow(clock(at))
            else -> "${shortWeekday(date)} ${date.day} ${clock(at)}"
        }
    }

    /** [finishLabel] inside a sentence: "at 23:01", "tomorrow at 00:15"; [around] writes "around" for "at". */
    fun finishAt(at: Instant, around: Boolean = false): String {
        val word = if (around) words.around else words.at
        val date = local(at).date
        return when (date) {
            today() -> "$word ${clock(at)}"
            today().plus(1, DateTimeUnit.DAY) -> words.tomorrowIn(word, clock(at))
            else -> words.onDay(weekday(date), word, clock(at))
        }
    }

    /** When a download is ready, or why nobody knows. */
    fun finishText(d: Download): String = when {
        d.status == "completed" -> Strings.Home.importing
        d.isPaused -> Strings.Home.paused
        else -> finish(d)?.let(::finishLabel)
            ?: if (d.inTrouble) Strings.Home.stuck
            else Strings.Home.waiting
    }

    /** [finishText] on a card that stands under [day]: just "10:40", or "Thu 03:03" when it is ready on another day. */
    fun finishText(d: Download, day: LocalDate): String {
        val at = finish(d)?.takeUnless { d.status == "completed" || d.isPaused } ?: return finishText(d)
        val date = local(at).date
        return if (date == day) clock(at) else "${shortWeekday(date)} ${clock(at)}"
    }

    /** Whether a date (or a moment) lies before [days] from now. */
    fun isPast(text: String?, days: Int = 0): Boolean =
        dateOf(text)?.let { it <= local(now() + days.days).date } ?: false

    companion object {
        private const val NEVER = 8_640_000L
        fun pad(n: Int) = n.toString().padStart(2, '0')
    }
}

fun episodeCode(season: Int, episode: Int? = null): String =
    "S${Format.pad(season)}" + if (episode != null && episode != 0) "E${Format.pad(episode)}" else ""

/** What is in a file: "The Wire S01E01 and S01E02", or the title of a movie. */
fun fileTitle(title: String, episodes: List<EpisodeKey>): String =
    if (episodes.isEmpty()) title else "$title ${episodes.joinToString(Strings.Common.and) { episodeCode(it.season, it.episode) }}"

fun seasonName(season: Int): String = if (season == 0) Strings.Title.specials else Strings.Title.season(season)

/** What a download contains: "S01E08" or "S01 (10 ep)". */
val Download.episodeLabel: String
    get() = when {
        season == null -> ""
        episodes.size == 1 -> episodeCode(season, episodes[0])
        else -> Strings.Downloads.packLabel(episodeCode(season), episodes.size)
    }

/** The download of just this: the first one, or another version of what is in the library already. */
fun CalendarEntry.downloadIn(downloads: List<Download>): Download? = downloads.firstOrNull { d ->
    d.mediaId == mediaId && when {
        kind != "episode" -> d.season == null
        episodes > 1 -> d.season == season && d.episodes.size > 1
        else -> d.season == season && d.episodes == listOf(episode)
    }
}

/** What the bar of [d] says: "64%", or "4K version 64%" when this is in the library already ("4K 64%" where there is little room). */
fun CalendarEntry.progressLabel(d: Download, short: Boolean = false): String {
    val pct = (d.progress * 100).toInt()
    val quality = qualityName(d.resolution)
    return when {
        !hasFile -> "$pct%"
        quality.isEmpty() -> if (short) Strings.Home.newVersionShort(pct) else Strings.Home.newVersion(pct)
        else -> if (short) Strings.Home.versionShort(quality, pct) else Strings.Home.version(quality, pct)
    }
}

/** "You have it in 1080p", while another version downloads. */
val CalendarEntry.haveLabel: String get() = if (resolution.isEmpty()) Strings.Home.have else Strings.Home.haveIn(qualityName(resolution))

private val doubleEpisode = Regex("s\\d+[ ._-]*e\\d+", RegexOption.IGNORE_CASE)

/** A whole season in one download, not a double episode. */
val Download.isPack: Boolean get() = season != null && episodes.size != 1 && !doubleEpisode.containsMatchIn(title)

/** The number of the episode in a download, or "1–6". */
val Download.episodeNumbers: String get() = numbers(episodes)

fun numbers(episodes: List<Int>): String {
    val e = episodes.sorted()
    return when {
        e.isEmpty() -> Strings.Downloads.all
        e.size == 1 -> e[0].toString()
        e.last() - e[0] == e.size - 1 -> "${e[0]}–${e.last()}"
        else -> e.joinToString(", ")
    }
}

val Download.isLive get() = status == "downloading" || status == "queued" || status == "completed"

/** The episodes that are on their way, as season and number. */
val List<Download>.coming: Set<Pair<Int, Int>> get() = filter { it.isLive }.flatMap { d -> d.episodes.map { (d.season ?: 0) to it } }.toSet()
val Download.isPaused get() = live?.state?.let { it == "pausedDL" || it == "stoppedDL" } ?: false
val Download.inTrouble
    get() = isLive && (strikes > 0 || error.isNotEmpty() || live?.state in setOf("error", "missingFiles", "stalledDL"))
val Download.isRunning get() = (status == "downloading" || status == "queued") && !isPaused && !inTrouble

fun qualityName(resolution: String): String = if (resolution == "2160p") "4K" else resolution

private val sources = mapOf(
    "bluray" to "Blu-ray", "webdl" to "WEB-DL", "webrip" to "WEBRip", "remux" to "Remux", "hdtv" to "HDTV", "dvd" to "DVD",
)

fun sourceName(source: String): String = sources[source] ?: source

/** "WEB-DL, x265". */
fun releaseKind(source: String, codec: String): String =
    listOf(sourceName(source), if (codec == "av1") "AV1" else codec).filter { it.isNotEmpty() }.joinToString(", ")

/** "1 download", "2 downloads"; the word and its plural come from [Strings.Count]. */
fun plural(n: Int, one: String, many: String): String = "${thousands(n)} ${if (n == 1) one else many}"

/** 1204 as "1,204". */
fun thousands(n: Int): String = n.toString().reversed().chunked(3).joinToString(",").reversed().replace("-,", "-")

/** Counts with the words of [Strings.Count]. */
object Count {
    private val w = Strings.Count
    fun downloads(n: Int) = plural(n, w.download, w.downloads)
    fun episodes(n: Int) = plural(n, w.episode, w.episodes)
    fun seasons(n: Int) = plural(n, w.season, w.seasons)
    fun files(n: Int) = plural(n, w.file, w.files)
    fun otherFiles(n: Int) = plural(n, w.otherFile, w.otherFiles)
    fun extraFiles(n: Int) = plural(n, w.extraFile, w.extraFiles)
    fun titles(n: Int) = plural(n, w.title, w.titles)
    fun movies(n: Int) = plural(n, w.movie, w.movies)
    fun seeders(n: Int) = plural(n, w.seeder, w.seeders)
    fun results(n: Int) = plural(n, w.result, w.results)
    fun problems(n: Int) = plural(n, w.problem, w.problems)
    fun requests(n: Int) = plural(n, w.request, w.requests)
    fun lines(n: Int) = plural(n, w.line, w.lines)
    fun votes(n: Int) = plural(n, w.vote, w.votes)
    fun others(n: Int) = plural(n, w.other, w.others)
    fun blockedDownloads(n: Int) = plural(n, w.blockedDownload, w.blockedDownloads)
}

/** "a", "a and b", "a, b and c". */
fun listed(items: List<String>): String = when (items.size) {
    0 -> ""
    1 -> items[0]
    else -> items.dropLast(1).joinToString(", ") + Strings.Common.and + items.last()
}

fun capital(text: String): String = text.replaceFirstChar { it.uppercase() }

/** 1536 → "2 KB", 1.5 GB → "1.5 GB"; nothing for 0. */
fun bytes(n: Long): String {
    if (n <= 0) return ""
    val units = listOf("B", "KB", "MB", "GB", "TB")
    var x = n.toDouble()
    var i = 0
    while (x >= 1024 && i < units.lastIndex) { x /= 1024; i++ }
    return "${if (i >= 3) fixed(x, 1) else fixed(x, 0)} ${units[i]}"
}

fun fixed(x: Double, digits: Int): String {
    if (digits == 0) return x.roundToLong().toString()
    var scale = 1L
    repeat(digits) { scale *= 10 }
    val all = (abs(x) * scale).roundToLong()
    return (if (x < 0 && all > 0) "-" else "") + "${all / scale}.${(all % scale).toString().padStart(digits, '0')}"
}

/** Seconds as "2 h 5 min". */
fun timeLeft(seconds: Long): String {
    if (seconds < 0) return "∞"
    if (seconds == 0L) return ""
    val h = seconds / 3600
    val m = seconds % 3600 / 60
    return if (h > 0) Strings.Time.hours(h, m) else Strings.Time.minutes(m)
}

/** Ranks text against every word typed; 0 is no match. */
fun match(query: String, label: String, words: String = ""): Int {
    val q = query.trim().lowercase()
    if (q.isEmpty()) return 1
    val l = label.lowercase()
    val all = "$l ${words.lowercase()}"
    if (!q.split(Regex("\\s+")).all { it in all }) return 0
    return if (l.startsWith(q)) 4 else if (q in l) 3 else 2
}

/** The titles you have by what you type, best match first. */
fun List<Media>.matching(query: String): List<Media> =
    if (query.isBlank()) emptyList()
    else map { match(query, it.title, it.originalTitle) to it }.filter { it.first > 0 }.sortedByDescending { it.first }.map { it.second }
