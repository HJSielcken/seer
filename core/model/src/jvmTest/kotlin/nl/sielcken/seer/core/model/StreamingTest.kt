package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class StreamingTest {
    private val today = "2026-12-24"
    private fun episode(season: Int, number: Int, airs: String = "2026-12-01", file: Boolean = false) = Episode(season = season, episode = number, airDate = airs, hasFile = file)

    @Test fun `only an episode that is out and isn't here can be streamed`() {
        val all = listOf(episode(1, 1), episode(1, 2, file = true), episode(1, 3, today), episode(1, 4, "2026-12-25"), episode(1, 5, ""), episode(0, 1))
        assertEquals(listOf(1, 3), all.filter { it.isStreamable(today) }.map { it.episode })
    }

    @Test fun `the next one comes after what you watched last`() {
        val all = listOf(episode(1, 1), episode(1, 2, file = true), episode(1, 3), episode(2, 1))
        fun next(vararg played: WatchProgress) = nextToStream(all, played.toList(), today)?.let { it.season to it.episode }
        assertEquals(1 to 1, next())
        assertEquals(1 to 1, next(WatchProgress(1, 2))) // not started
        assertEquals(1 to 3, next(WatchProgress(1, 2, played = true), WatchProgress(1, 1, played = true)))
        assertEquals(2 to 1, next(WatchProgress(1, 3, played = true)))
        assertEquals(null, next(WatchProgress(2, 1, played = true)))
    }

    @Test fun `nothing to stream while the library has one to watch first`() {
        val all = listOf(episode(0, 1, file = true), episode(7, 10, file = true), episode(7, 11, file = true), episode(7, 12, file = true), episode(8, 1))
        fun next(vararg played: WatchProgress) = nextToStream(all, played.toList(), today)?.let { it.season to it.episode }
        assertEquals(null, next())
        assertEquals(null, next(WatchProgress(7, 11, position = 30.0)))
        assertEquals(null, next(WatchProgress(7, 11, played = true)))
        assertEquals(null, next(WatchProgress(7, 12, position = 30.0, played = true))) // watching it again
        assertEquals(8 to 1, next(WatchProgress(7, 12, played = true))) // also when you skipped some
    }

    @Test fun `a series that isn't in the library starts with its first episode`() {
        fun first(vararg seasons: SeasonSummary) = firstToStream(seasons.toList(), today)?.episode
        assertEquals(1, first(SeasonSummary(season_number = 0, air_date = "2020-01-01"), SeasonSummary(season_number = 1, air_date = today)))
        assertEquals(null, first(SeasonSummary(season_number = 1, air_date = "2027-01-01")))
        assertEquals(null, first(SeasonSummary(season_number = 1)))
    }

    @Test fun `a release says how big it is and how many have it`() {
        val pack = StreamOffer(size = 15L shl 30, fileSize = 2L shl 30, pack = true, seeders = 1)
        assertEquals("2.0 GB of a pack of 15.0 GB · 1 seeder", pack.sizeText)
        assertEquals("in a pack of 15.0 GB · 1 seeder", pack.copy(fileSize = 0).sizeText)
        assertEquals("15.0 GB · 2 seeders", pack.copy(pack = false, seeders = 2).sizeText)
        assertEquals(listOf(1L, 2L), listOf(StreamOffer(size = 2), StreamOffer(size = 9, fileSize = 1)).sortedWith(StreamSort.SMALLEST.order).map { if (it.fileSize > 0) it.fileSize else it.size })
    }

    @Test fun `how a stream does is one line`() {
        val s = StreamStatus(peers = 23, speed = 4_100_000, size = 4_300_000_000, ahead = 190_000_000, seconds = 6840.0)
        assertEquals("23 peers · 4 MB per second · 5 min ready", s.playText)
        assertEquals("1 peer · 0 KB per second", StreamStatus(peers = 1).playText)
        assertEquals(Strings.Stream.finding, StreamStatus().startText)
    }

    @Test fun `the player of a stream has a page of its own`() {
        assertEquals("/watch/stream/s1", streamRoute("s1"))
        assertEquals("/watch/stream/s1?at=0", streamRoute("s1", .0)) // from the start, and not where you were
        assertEquals("/watch/stream/s1?at=61", streamRoute("s1", 61.8))
        assertEquals("/watch/stream/s1?move=m", streamRoute("s1", 61.8, "m"))
    }
}
