package nl.sielcken.seer.core.model

import org.junit.Test
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue

class ArrTest {
    @Test
    fun `says what it found`() {
        val app = ArrApp("Radarr", MOVIE, titles = 1204, monitored = 900, known = 3, missing = 12, upcoming = 1, files = 1000, filesFound = 998, fileExample = "/a.mkv", blocked = 1, notFound = listOf("X"))
        val steps = ArrWords.found(app)
        assertEquals(listOf("1,204 movies", "12 missing", "998 of 1,000 files found on disk", "1 blocked download", "1 not on TMDB"), steps.map { it.strong })
        assertEquals("900 with auto-download on, 3 already in seer", steps[0].text)
        assertEquals("searched after the import. 1 more is not out yet", steps[1].text)
        assertTrue(steps[2].warn && "/a.mkv" in steps[2].text)
    }

    @Test
    fun `leaves out what there is none of`() {
        val steps = ArrWords.found(ArrApp("Sonarr", SERIES, titles = 1))
        assertEquals(listOf("1 series", "0 missing", "0 blocked downloads"), steps.map { it.strong })
        assertEquals("", steps[1].text)
    }

    @Test
    fun `says how an import ended`() {
        assertEquals("2 series and 1 movie are in your library", ArrWords.outcome(ArrStatus(finished = true, series = 2, movies = 1))[0].text)
        val stopped = ArrWords.outcome(ArrStatus(finished = true, done = 3, total = 9, error = "no answer"))[0]
        assertTrue(stopped.failed)
        assertEquals("The import stopped after 3 of 9", stopped.strong)
    }
}
