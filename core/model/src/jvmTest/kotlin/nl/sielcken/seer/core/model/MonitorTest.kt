package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class MonitorTest {
    private val today = "2026-12-25"
    private val episodes = listOf(
        Episode(season = 1, episode = 1, airDate = today),
        Episode(season = 1, episode = 2, airDate = today),
        Episode(season = 1, episode = 3, airDate = "2027-01-01"),
    )

    private fun count(choice: Monitor, vararg downloads: Download) = episodes.toSearch(choice, listOf(1), today, downloads.toList())

    @Test fun `what is downloading is not searched for`() {
        val choices = listOf(Monitor.FUTURE, Monitor.ALL, Monitor.MISSING, Monitor.FIRST, Monitor.LATEST, Monitor.SEASONS)
        for (choice in choices) {
            assertEquals(2, count(choice))
            assertEquals(1, count(choice, Download(season = 1, episodes = listOf(1), status = "downloading")))
            assertEquals(0, count(choice, Download(season = 1, episodes = listOf(1), status = "completed"), Download(season = 1, episodes = listOf(2), status = "queued")))
        }
    }

    @Test fun `a failed download and one of another season don't count`() {
        assertEquals(2, count(Monitor.FUTURE, Download(season = 1, episodes = listOf(1), status = "failed"), Download(season = 2, episodes = listOf(2), status = "downloading")))
    }
}
