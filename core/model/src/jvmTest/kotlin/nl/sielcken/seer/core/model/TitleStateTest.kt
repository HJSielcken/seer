package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class TitleStateTest {
    private fun episode(season: Int, number: Int, file: Boolean) =
        Episode(id = season * 100L + number, season = season, episode = number, airDate = "2020-01-01", hasFile = file, monitored = true)

    private val state = TitleState(
        MediaPage(Media(id = 1, type = SERIES, monitored = true), listOf(episode(1, 1, false), episode(2, 1, true), episode(2, 2, true), episode(2, 3, false), episode(3, 1, true), episode(4, 1, false))),
        "2026-12-24",
    )
    private val play = PlayInfo(listOf(WatchProgress(2, 1, played = true), WatchProgress(2, 2), WatchProgress(3, 1)), WatchProgress(2, 2))

    @Test fun `to watch, only what can be played is listed`() {
        assertEquals(listOf(2, 3), state.shownSeasons(play))
        assertEquals(listOf(1, 2), state.shown(2, play).map { it.episode })
        assertEquals("2 episodes, 1 watched", state.watchLine(2, play))
        assertEquals(2, state.openSeason(play, false))
    }

    @Test fun `to manage, everything is`() {
        assertEquals(listOf(1, 2, 3, 4), state.shownSeasons(null))
        assertEquals(3, state.shown(2, null).size)
        assertEquals(4, state.openSeason(play, true))
    }
}
