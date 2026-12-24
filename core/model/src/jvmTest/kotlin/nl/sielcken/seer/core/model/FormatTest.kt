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

    @Test fun `sizes and lengths`() {
        assertEquals("7.6 GB", bytes(8_200_000_000))
        assertEquals("1:52:12", clock(6732.0))
        assertEquals("0:09", clock(9.4))
    }
}
