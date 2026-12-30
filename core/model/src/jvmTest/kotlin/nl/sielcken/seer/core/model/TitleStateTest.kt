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

    @Test fun `with streaming, what the library lacks is listed too`() {
        assertEquals(listOf(1, 2, 3, 4), state.shownSeasons(play, streamed = true))
        assertEquals(listOf(1, 2, 3), state.shown(2, play, streamed = true).map { it.episode })
        assertEquals("3 episodes, 1 watched", state.watchLine(2, play, streamed = true))
        assertEquals(2, state.openSeason(play, false, streamed = true))
    }

    @Test fun `an episode finds the files it is in`() {
        val eps = listOf(episode(1, 1, true), episode(1, 2, true), episode(1, 3, false))
        val double = MediaFile(id = 1, season = 1, episode = 1, episodes = listOf(EpisodeKey(1, 1), EpisodeKey(1, 2)))
        val other = MediaFile(id = 2, season = 1, episode = 1, episodes = listOf(EpisodeKey(1, 1)))
        val state = TitleState(MediaPage(Media(id = 1, type = SERIES), eps, files = listOf(double, other)), "2026-12-24")
        assertEquals(listOf(listOf(double, other), listOf(double), emptyList()), eps.map(state::files))
        assertEquals("Show S01E01 and S01E02", fileTitle("Show", double.episodes))
        assertEquals("Movie", fileTitle("Movie", emptyList()))
    }

    @Test fun `to manage, everything is`() {
        assertEquals(listOf(1, 2, 3, 4), state.shownSeasons(null))
        assertEquals(3, state.shown(2, null).size)
        assertEquals(4, state.openSeason(play, true))
    }

    @Test fun `the next episode is one that isn't here yet`() {
        val show = TmdbTitle(next_episode_to_air = NextEpisode("2026-12-25", 1, 1))
        fun eps(here: Boolean) = listOf("2026-12-25", "2026-12-25", "2027-01-03", "2027-01-10")
            .mapIndexed { i, day -> Episode(season = 1, episode = i + 1, airDate = day, hasFile = here && i < 2) }
        fun next(show: TmdbTitle, episodes: List<Episode>, today: String = "2026-12-25") = show.nextToCome(episodes, today)?.let { it.episode_number to it.air_date }
        assertEquals(3 to "2027-01-03", next(show, eps(here = true)))
        assertEquals(1 to "2026-12-25", next(show, eps(here = false)))
        assertEquals(1 to "2026-12-25", next(show, emptyList()))
        assertEquals(3 to "2027-01-03", next(show, eps(here = false), "2026-12-26"))
        assertEquals(null, next(show, emptyList(), "2026-12-26"))
    }

    @Test fun `the status and what more there is are one line`() {
        val format = Format()
        fun status(m: Media) = TitleState(MediaPage(m), "2026-12-24").status(format)
        assertEquals("Ready, 2 of 2 episodes", status(Media(id = 1, type = SERIES, status = "available", monitored = true, episodeFiles = 2, episodeCount = 2)))
        assertEquals("Ready", status(Media(id = 1, type = MOVIE, status = "available", monitored = true)))
        assertEquals("Ready · auto-download off", status(Media(id = 1, type = MOVIE, status = "available")))
        assertEquals("Not downloaded", status(Media(id = 1, type = MOVIE, status = "unmonitored")))
    }

    @Test fun `without anything here, one card says how it is doing`() {
        val format = Format()
        val none = MissingSearch(outcomes = listOf(Outcome()))
        fun card(status: String, search: MissingSearch? = null, releases: ReleaseDates? = null, manages: Boolean = true) =
            TitleState(MediaPage(Media(id = 1, type = MOVIE, status = status, monitored = status != "unmonitored"), search = search, releases = releases), "2026-12-24").standing(format, manages)
        assertEquals(Standing("No release found"), card("notfound", none))
        assertEquals(Standing("Nothing found", "No answer from YTS."), card("notfound", MissingSearch(outcomes = listOf(Outcome(failed = listOf("YTS"))))))
        assertEquals("Nothing fits your settings", card("notfound", MissingSearch(outcomes = listOf(Outcome(found = 2, reasons = listOf(WhyCount("cam/telesync", 2))))))?.title)
        assertEquals("Not out yet", card("waiting", releases = ReleaseDates(searchFrom = "2027-03-05", estimated = true))?.title)
        assertEquals(true, card("wanted", MissingSearch(busy = true))?.busy)
        assertEquals(Standing("Not downloaded", "Pick a download yourself, or turn on Auto-download."), card("unmonitored"))
        assertEquals(Standing("Not downloaded"), card("unmonitored", manages = false))
        assertEquals(null, card("available"))
        val series = MediaPage(Media(id = 1, type = SERIES, status = "notfound", monitored = true), listOf(episode(1, 1, false), episode(1, 2, false)), search = MissingSearch(outcomes = listOf(Outcome(season = 1, episodes = listOf(1, 2)))))
        assertEquals(Standing("No release found", "2 episodes are out."), TitleState(series, "2026-12-24").standing(format, true))
    }
}
