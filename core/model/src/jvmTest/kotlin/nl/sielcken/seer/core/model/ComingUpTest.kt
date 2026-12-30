package nl.sielcken.seer.core.model

import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.datetime.TimeZone
import org.junit.Assert.assertEquals
import org.junit.Test

class ComingUpTest {
    private val format = Format(TimeZone.of("Europe/Amsterdam"), object : Clock { override fun now() = Instant.parse("2026-12-30T09:00:00Z") })
    private fun episode(date: String, id: Long, number: Int = 1, hasFile: Boolean = false) =
        CalendarEntry(date, "episode", id, SERIES, "Series $id", season = 1, episode = number, hasFile = hasFile)
    private fun movie(date: String, id: Long) = CalendarEntry(date, "digital", id, title = "Movie $id")
    private fun download(id: Long, media: Long, eta: Long, episode: Int? = null) =
        Download(id, media, season = episode?.let { 1 }, episodes = listOfNotNull(episode), status = "downloading", eta = eta, live = Torrent(state = "downloading"))
    private fun up(entries: List<CalendarEntry>, downloads: List<Download> = emptyList()) = comingUp(entries, downloads, format)

    @Test fun `titles by month, with a month of nothing left out`() {
        val months = up(listOf(episode("2027-01-03", 1), episode("2027-01-03", 2), movie("2027-03-03", 3), movie("2027-03-18", 4), movie("2027-04-01", 5))).months
        assertEquals(listOf("2027-01-01" to 0, "2027-03-01" to 9), months.map { "${it.month}" to it.weeks })
        assertEquals(listOf(listOf(1L, 2L), listOf(3L, 4L)), months.map { m -> (m.cards + m.rows).map { it.mediaId } })
        assertEquals(listOf(2, 0), months.map { it.cards.size })
    }

    @Test fun `the same month a year later is another month`() {
        assertEquals(listOf("2026-12-01", "2027-12-01"), up(listOf(movie("2026-12-31", 1), movie("2027-12-29", 2))).months.map { "${it.month}" })
    }

    @Test fun `a series is in it once, with its next episode`() {
        val month = up(listOf(episode("2027-01-03", 1, 3), episode("2027-01-10", 1, 4), episode("2027-01-17", 1, 5))).months.single()
        assertEquals(listOf("S01E03"), month.cards.map { it.about })
        assertEquals(0, month.rows.size)
    }

    @Test fun `what comes today and downloads is one card`() {
        val card = up(listOf(episode("2026-12-30", 1, 3)), listOf(download(7, 1, 600, 3))).months.single().cards.single()
        assertEquals(3, card.entry?.episode)
        assertEquals(7L, card.download?.id)
        assertEquals("10:10", format.finishText(card.download!!, card.date))
    }

    @Test fun `a download stands on the day it is ready, before what comes that day`() {
        val coming = up(listOf(episode("2026-12-31", 1, 4), movie("2027-01-05", 2)), listOf(download(7, 1, 86_400, 3), download(8, 2, 600)))
        // The movie isn't in it a second time, on the day it comes out.
        assertEquals(listOf(8L, 7L, null), coming.months.single().cards.map { it.download?.id })
        assertEquals("10:00", format.finishText(coming.months[0].cards[1].download!!, coming.months[0].cards[1].date))
        assertEquals("Thu 10:00", format.finishText(coming.months[0].cards[1].download!!, format.today()))
    }

    @Test fun `many downloads leave room for what comes`() {
        val coming = up(listOf(movie("2027-01-05", 9)), (1L..5L).map { download(it, it, it * 60) })
        assertEquals(3, coming.moreDownloads)
        assertEquals(listOf(2, 1), coming.months.map { it.cards.size })
    }
}
