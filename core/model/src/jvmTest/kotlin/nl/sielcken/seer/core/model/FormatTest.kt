package nl.sielcken.seer.core.model

import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.datetime.TimeZone
import org.junit.Assert.assertEquals
import org.junit.Test

class FormatTest {
    private val format = Format(TimeZone.of("Europe/Amsterdam"), object : Clock { override fun now() = Instant.parse("2026-12-24T09:12:00Z") })

    @Test fun `counts with a separator and the right word`() {
        assertEquals("1 file", Count.files(1))
        assertEquals("0 files", Count.files(0))
        assertEquals("1,204 lines", Count.lines(1204))
        assertEquals(listOf("999", "1,000", "1,234,567", "-100", "-1,000"), listOf(999, 1000, 1234567, -100, -1000).map(::thousands))
    }

    @Test fun `episodes as a code and as a range`() {
        assertEquals("S02E04", episodeCode(2, 4))
        assertEquals("Specials", seasonName(0))
        assertEquals("1", numbers(listOf(1)))
    }

    @Test fun `times are those of where the phone is`() {
        assertEquals("10:12", format.clock("2026-12-24T09:12:00Z"))
        assertEquals("5 min ago", format.ago("2026-12-24T09:07:00Z"))
        assertEquals("", format.clock(""))
        assertEquals("", format.clock("nonsense"))
    }

    @Test fun `a download is ready at a time, unless nobody knows`() {
        val d = Download(status = "downloading", live = Torrent(state = "downloading"), eta = 540)
        assertEquals("2026-12-24T09:21:00Z", format.finish(d).toString())
        assertEquals("10:21", format.finishText(d))
        assertEquals(null, format.finish(d.copy(eta = 8_640_000)))
    }

    @Test fun `a download goes with its card of the calendar`() {
        val movie = CalendarEntry(kind = "digital", mediaId = 1, hasFile = true)
        val better = Download(id = 1, mediaId = 1, resolution = "2160p", progress = .649)
        assertEquals(better, movie.downloadIn(listOf(better.copy(mediaId = 2), better)))
        assertEquals("4K version 64%", movie.progressLabel(better))
        assertEquals("New version 64%", movie.progressLabel(better.copy(resolution = "")))
        assertEquals("You have it already", movie.haveLabel)
        assertEquals("You have it in 1080p", movie.copy(resolution = "1080p").haveLabel)
        val first = movie.copy(hasFile = false)
        assertEquals(better, first.downloadIn(listOf(better)))
        assertEquals("64%", first.progressLabel(better))

        val episode = CalendarEntry(kind = "episode", mediaId = 1, season = 2, episode = 4, hasFile = true)
        val one = better.copy(season = 2, episodes = listOf(4))
        val pack = better.copy(season = 2, episodes = listOf(3, 4))
        assertEquals(one, episode.downloadIn(listOf(pack, one.copy(episodes = listOf(5)), one)))
        assertEquals(pack, episode.copy(episodes = 2).downloadIn(listOf(one, pack)))
    }

    @Test fun `the speed limits of qBittorrent`() {
        assertEquals("↓ 8 MB/s, ↑ 1.5 MB/s for all streams", Transfer(dl_rate_limit = 8 shl 20, up_rate_limit = 1536 shl 10).limitsNow())
        assertEquals("↓ no limit, ↑ 500 KB/s for all streams", Transfer(up_rate_limit = 500 shl 10).limitsNow())
        assertEquals("qBittorrent has no limits now", Transfer().limitsNow())
        assertEquals("For all streams together", null.limitsNow())
    }

    @Test fun `sizes and lengths`() {
        assertEquals("7.6 GB", bytes(8_200_000_000))
        assertEquals("1:52:12", clock(6732.0))
        assertEquals("0:09", clock(9.4))
    }
}
