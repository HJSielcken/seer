package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class LibraryFilterTest {
    private val lantern = Media(id = 1, type = MOVIE, title = "The Salt Lantern", originalTitle = "Zoutlicht", year = 2026, genres = listOf("Drama"), monitored = true, hasFile = true, status = "available")
    private val station = Media(id = 2, type = SERIES, title = "Tidewater Station", year = 2024, genres = listOf("Mystery"), missingSubtitles = true, episodeFiles = 3, status = "partial")
    private val unknown = Media(id = 3, type = MOVIE, title = "Undated", monitored = true, status = "wanted")

    private fun ids(filter: LibraryFilter = LibraryFilter(everything = true), words: String = "") =
        listOf(lantern, station, unknown).shown(filter, words, LibrarySort.entries[0]).map { it.id.toInt() }.sorted()

    @Test fun `finds a title by either of its names`() {
        assertEquals(listOf(1, 2, 3), ids())
        assertEquals(listOf(1), ids(words = " zout "))
        assertEquals(listOf(2), ids(words = "WATER"))
        assertEquals(emptyList<Int>(), ids(words = "nothing"))
    }

    @Test fun `filters add up`() {
        assertEquals(listOf(1, 3), ids(LibraryFilter(type = MOVIE, everything = true)))
        assertEquals(listOf(1), ids(LibraryFilter(type = MOVIE, genre = "Drama")))
        assertEquals(listOf(2), ids(LibraryFilter(onlyOff = true, onlyMissingSubtitles = true)))
    }

    @Test fun `only shows what can be played, unless asked for more`() {
        assertEquals(listOf(1, 2), ids(LibraryFilter()))
        assertEquals(listOf(1, 2, 3), ids(LibraryFilter().withOnlyPlayable(false)))
        val missing = LibraryFilter(status = LibraryStatus.MISSING)
        assertEquals(listOf(3), ids(missing))
        assertEquals(LibraryFilter(), missing.withOnlyPlayable(true))
        assertEquals(LibraryFilter(everything = true), LibraryFilter(genre = "Drama", everything = true).cleared)
    }

    @Test fun `a title without a year is in no span of years`() {
        assertEquals(listOf(1, 2), ids(LibraryFilter(from = 2024, everything = true)))
        assertEquals(listOf(2), ids(LibraryFilter(to = 2025)))
    }

    @Test fun `says what is chosen`() {
        assertEquals(emptyList<String>(), LibraryFilter().words)
        assertEquals(listOf("Movies", "Drama", "2024"), LibraryFilter(type = MOVIE, genre = "Drama", from = 2024, to = 2024).words)
        assertEquals(1, LibraryFilter(type = MOVIE, genre = "Drama").more.size)
    }
}
