package nl.sielcken.seer.core.model

import kotlinx.datetime.LocalDate
import kotlinx.datetime.daysUntil

/** One title of Coming up: a release or an episode, a download, or both in one. */
data class ComingTitle(val date: LocalDate, val entry: CalendarEntry?, val download: Download?) {
    val mediaId: Long get() = entry?.mediaId ?: download?.mediaId ?: 0
    val title: String get() = entry?.title ?: download?.run { mediaTitle.ifEmpty { title } }.orEmpty()
    val poster: String get() = entry?.posterPath ?: download?.posterPath.orEmpty()
    val picture: String get() = (entry?.backdropPath ?: download?.backdropPath).orEmpty().ifEmpty { poster }
    val about: String get() = entry?.label ?: download?.run { episodeLabel.ifEmpty { dotted(yearText(mediaYear), typeName(mediaType)) } }.orEmpty()
}

/** The titles of one month: with a wide picture ([cards]), and as a line under those ([rows]). */
data class ComingMonth(val month: LocalDate, val weeks: Int, val cards: List<ComingTitle>, val rows: List<ComingTitle>)

/** What Home shows of what is to come, and how many downloads it leaves out. */
data class ComingUp(val months: List<ComingMonth>, val moreDownloads: Int)

private const val TITLES = 4
private const val DOWNLOADS = 2

/**
 * The next titles to come by month, however far away. A series is in it once, with its next episode, and what downloads
 * stands on the day it is ready. The web app's copy is web/src/coming-up.js.
 */
fun comingUp(entries: List<CalendarEntry>, downloads: List<Download>, format: Format): ComingUp {
    val today = format.today()
    val dated = entries.mapNotNull { e -> format.dateOf(e.date)?.takeIf { it >= today }?.let { ComingTitle(it, e, e.downloadIn(downloads)) } }
    // What comes today and downloads now is one card. What downloads before its day is only a download.
    val coming = dated.filter { it.download == null || it.date == today }.distinctBy { it.mediaId }
    val taken = coming.mapNotNull { it.download?.id }.toSet()
    val running = downloads.filter { it.id !in taken }
        .map { ComingTitle(format.finish(it)?.let { at -> format.dateOf("$at") } ?: today, null, it) }
        .sortedWith(compareBy({ it.date }, { it.download?.eta?.takeIf { eta -> eta > 0 } ?: Long.MAX_VALUE }))
    val shown = running.take(DOWNLOADS) + coming.take(TITLES)
    val first = coming.firstOrNull { it.download == null }?.date
    val cards = shown.filter { it.download != null } + coming.take(TITLES).filter { it.download == null && first != null && it.date.sameMonth(first) }.take(2)
    val months = shown.sortedBy { it.date }.groupBy { LocalDate(it.date.year, it.date.month, 1) }.map { (month, titles) ->
        val days = today.daysUntil(titles[0].date)
        val (wide, rows) = titles.partition { it in cards }
        ComingMonth(month, if (days < 14) 0 else (days + 3) / 7, wide, rows)
    }
    return ComingUp(months, running.size - running.take(DOWNLOADS).size)
}

private fun LocalDate.sameMonth(other: LocalDate) = year == other.year && month == other.month
