package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.github.takahirom.roborazzi.ExperimentalRoborazziApi
import com.github.takahirom.roborazzi.RobolectricDeviceQualifiers
import com.github.takahirom.roborazzi.captureScreenRoboImage
import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.datetime.TimeZone
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.core.model.ChosenTV
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.ThemeChoice
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

private const val TITLE = "The Salt Lantern"

/** Before the name of what is pressed long instead of tapped. */
private const val HOLD = "hold: "

/** Before the name of what is on the page more than once, to tap the first. */
private const val FIRST = "first: "

/** What to draw: the page at [route], after tapping what is called [taps], one after the other. */
data class Shot(
    val name: String, val route: String, val taps: List<String> = emptyList(), val dark: Boolean = false, val tall: Int = 0,
    val signedIn: Boolean = true, val casting: Boolean = false, val wide: Boolean = false, val update: String? = null, val onTV: Boolean = false, val noTV: Boolean = false, val byTV: Boolean = false, val fixed: Boolean = false, val streaming: Boolean = false,
) {
    override fun toString() = name
}

private fun shot(name: String, route: String, vararg taps: String, dark: Boolean = false, tall: Int = 0) = Shot(name, route, taps.toList(), dark, tall)

/** The player, which always lies on its side. */
private fun player(name: String, vararg taps: String) = Shot(name, "/watch/1/0/0", taps.toList(), dark = true, wide = true)

/**
 * Draws every screen, drawer and menu of the app with invented titles: ./gradlew recordRoborazziDebug -Pscreenshots.
 * The pictures land in app/build/outputs/roborazzi. A new screen gets a line in [shots].
 */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = RobolectricDeviceQualifiers.Pixel7, application = Application::class)
@OptIn(ExperimentalRoborazziApi::class)
class ScreenshotTest(private val shot: Shot) {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun draw() {
        if (shot.tall > 0) RuntimeEnvironment.setQualifiers("+h${shot.tall}dp")
        if (shot.wide) RuntimeEnvironment.setQualifiers("+w891dp-h411dp-land")
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val clock = object : Clock { override fun now() = Instant.parse("2026-12-24T09:12:00Z") }
        val platform = FakePlatform(FakeServer(shot.signedIn, shot.casting, shot.update, shot.noTV, shot.byTV, shot.fixed, shot.streaming), mutableMapOf("server" to "https://seer.example.com"))
        if (shot.onTV) platform.write("player", SeerJson.encodeToString(ChosenTV("tv1", "Living room", clock.now().toEpochMilliseconds())))
        val app = App(platform, scope, Format(TimeZone.of("Europe/Amsterdam"), clock))
        app.use(if (shot.dark) ThemeChoice.DARK else ThemeChoice.LIGHT)
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        settle()
        if (shot.route != "/") { compose.runOnUiThread { app.go(shot.route) }; settle() }
        shot.taps.forEach { name ->
            val called = name.removePrefix(HOLD).removePrefix(FIRST)
            val nodes = compose.onAllNodes(hasText(called) or hasContentDescription(called), useUnmergedTree = true)
            val node = if (name.startsWith(FIRST)) nodes.onFirst() else nodes.onLast()
            if (name.startsWith(HOLD)) node.performTouchInput { longClick() } else node.performClick()
            settle()
        }
        captureScreenRoboImage("build/outputs/roborazzi/${shot.name}.png")
        scope.cancel()
    }

    // Answers come at once, but what slides in or fades takes a moment.
    private fun settle() = repeat(3) { compose.mainClock.advanceTimeBy(400); compose.waitForIdle() }

    companion object {
        private val manage = Strings.Pages.manage
        private val more = Strings.Common.moreFor(TITLE)
        private val files = "The Salt Lantern (2026)"
        private val FILE_MENU = Strings.Common.moreFor("The Salt Lantern (2026) 1080p.mkv")
        private val SUBS = Strings.Subtitles.title

        private val shots = listOf(
            Shot("01-sign-in", "/", signedIn = false),
            shot("02-home", "/"), shot("02-home-dark", "/", dark = true), shot("02-home-tall", "/", dark = true, tall = 1700),
            Shot("19-system-update", "/system", tall = 2300, update = """{"version":"0.2.0","url":"https://example.com","apk":"https://example.com/apk","current":"0.1.0","server":true}"""),
            Shot("02-home-update-app", "/", update = """{"version":"0.2.0","url":"https://example.com","apk":"https://example.com/apk","current":"0.2.0"}"""),
            Shot("03-home-casting", "/", casting = true),
            Shot("04-tv-remote", "/", listOf(Strings.Play.on("Living room")), casting = true),
            Shot("04-tv-remote-dark", "/", listOf(Strings.Play.on("Living room")), casting = true, dark = true),
            Shot("04-tv-remote-volume-fixed", "/", listOf(Strings.Play.on("Living room")), casting = true, fixed = true),
            Shot("04-tv-remote-stream", "/", listOf(Strings.Play.on("Living room")), casting = true, streaming = true, dark = true),
            Shot("04-tv-remote-torrent", "/", listOf(Strings.Play.on("Living room"), Strings.Stream.torrent), casting = true, streaming = true, dark = true),
            Shot("04-tv-remote-torrents", "/", listOf(Strings.Play.on("Living room"), Strings.Stream.torrent, Strings.Stream.change), casting = true, streaming = true, dark = true),
            Shot("04-tv-remote-subtitles", "/", listOf(Strings.Play.on("Living room"), Strings.Play.subtitles), casting = true),
            Shot("04-tv-remote-devices", "/", listOf(Strings.Play.on("Living room"), Strings.Play.devices), casting = true, onTV = true),
            Shot("04-tv-remote-quality", "/", listOf(Strings.Play.on("Living room"), Strings.Play.quality), casting = true),
            shot("05-search", "/search"),
            shot("06-library", "/library"), shot("06-library-everything", "/library?show=all"), shot("06-library-filter", "/library", Strings.Library.filter),
            shot("06-library-menu", "/library", HOLD + TITLE), shot("06-library-select", "/library", HOLD + TITLE, Strings.Library.select, "The Cartographers", dark = true),
            shot("06-library-better", "/library", HOLD + TITLE, Strings.Better.title),
            shot("06-library-select-more", "/library", HOLD + TITLE, Strings.Library.select, Strings.Title.autoDownload),
            shot("06-favorites", "/favorites"), shot("06-favorites-menu", "/favorites", HOLD + TITLE, dark = true),
            shot("07-downloads", "/downloads", tall = 1500), shot("07-downloads-cancel", "/downloads", Strings.Downloads.cancel, tall = 2000),
            shot("08-history", "/downloads?history=1", tall = 2700), shot("09-blocked", "/downloads/blocked"),
            shot("10-more", "/", Strings.Pages.more), shot("11-commands", "/", Strings.Pages.more, Strings.Pages.commands, dark = true),
            shot("12-calendar", "/calendar"), shot("13-requests", "/requests"), shot("14-problems", "/problems"),
            shot("15-cleanup", "/cleanup", dark = true), shot("16-users", "/users"), shot("17-user", "/users/u2", tall = 1500),
            shot("18-profile", "/profile", tall = 1500), shot("18-hidden", "/profile/hidden"), shot("19-system", "/system", tall = 2300),
            shot("20-movie", "/media/1", tall = 1800), shot("20-movie-dark", "/media/1", dark = true),
            shot("21-movie-manage", "/media/1", manage, files, tall = 1300), shot("21-movie-history", "/media/1", manage, Strings.Time.yesterday, tall = 1300), shot("22-movie-menu", "/media/1", more),
            shot("23-movie-manage-menu", "/media/1", manage, more), shot("24-report", "/media/1", more, Strings.Title.report),
            shot("25-file-menu", "/media/1", manage, files, FILE_MENU),
            shot("25-move-file", "/media/1", manage, files, FILE_MENU, Strings.Files.moveMenu, "North of Quiet", dark = true),
            shot("26-file-details", "/media/1", manage, files, FILE_MENU, Strings.Common.details, tall = 1300),
            shot("26-file-delete", "/media/1", manage, files, FILE_MENU, Strings.Files.deleteMenu),
            shot("27-subtitles", "/media/1", manage, files, FILE_MENU, SUBS, Strings.Subtitles.manage), shot("27-subtitles-menu", "/media/1", manage, files, FILE_MENU, SUBS), shot("28-subtitles-search", "/media/1", manage, files, FILE_MENU, SUBS, Strings.Subtitles.search, tall = 1000),
            shot("27-movie-menu", "/media/1", Strings.Common.moreFor("The Salt Lantern")),
            shot("28-subtitles-delete", "/media/1", manage, files, FILE_MENU, SUBS, Strings.Subtitles.manage, Strings.Common.delete),
            shot("29-nothing-here", "/media/8", tall = 1000), shot("29-nothing-here-searching", "/media/4", tall = 1000),
            shot("29-pick-download", "/media/4", Strings.Title.pick, tall = 1000),
            shot("30-series", "/media/2", dark = true, tall = 2000), shot("31-series-manage", "/media/2", manage, tall = 2000),
            shot("31-series-files", "/media/2", manage, "Season 01", tall = 2700),
            shot("31-series-files-select", "/media/2", manage, "Season 01", HOLD + "Tidewater Station S01E01.mkv", "Tidewater Station S01E02.mkv", dark = true, tall = 2700),
            shot("31-series-episode-menu", "/media/2", Strings.Common.moreFor(Strings.Title.episode(2)), dark = true, tall = 2000),
            shot("31-series-episode-manage", "/media/2", manage, Strings.Common.moreFor(Strings.Title.episode(2)), dark = true, tall = 2000),
            shot("31-series-season-manage", "/media/2", manage, Strings.Common.moreFor("Season 2"), tall = 2000),
            shot("31-series-season-quality", "/media/2", manage, Strings.Common.moreFor("Season 1"), Strings.Quality.title, tall = 2000),
            shot("31-series-episode-quality", "/media/2", manage, Strings.Common.moreFor(Strings.Title.episode(2)), Strings.Quality.title, dark = true, tall = 2000),
            shot("31-series-episode-details", "/media/2", manage, Strings.Common.moreFor(Strings.Title.episode(2)), Strings.FileDetails.title, tall = 2000),
            shot("32-not-in-library", "/tmdb/movie/105", tall = 1300),
            shot("33-play-on", "/", Strings.Play.choosePlayer), Shot("33-home-on-tv", "/", onTV = true), shot("33-play-on-chosen", "/", Strings.Play.choosePlayer, "Living room", dark = true), Shot("33-play-on-chosen-casting", "/", listOf(Strings.Play.choosePlayer, "Living room"), casting = true), Shot("33-play-on-tv-plays", "/", listOf(Strings.Play.choosePlayer), byTV = true), Shot("33-play-on-tv-connect", "/", listOf(Strings.Play.choosePlayer, "Living room"), byTV = true), Shot("33-play-on-no-tv", "/", listOf(Strings.Play.choosePlayer), noTV = true), Shot("33-more-on-tv", "/", listOf(Strings.Pages.more), onTV = true), player("33-player-devices", Strings.Play.devices), Shot("33-player-devices-standing", "/watch/1/0/0", listOf(Strings.Play.devices), dark = true), Shot("33-devices", "/", listOf(Strings.Play.connectedTo("Living room")), casting = true, onTV = true), Shot("33-devices-sure", "/", listOf(Strings.Play.connectedTo("Living room"), "Pixel Tablet"), casting = true, onTV = true),
            shot("34-actor", "/person/301?show=acting", tall = 1300), shot("34-director", "/person/300?show=directing", dark = true, tall = 1300),
            shot("34-actor-from-title", "/media/1", "Mara Ellison", tall = 1800), shot("34-director-from-title", "/media/1", "Directed by Helena Voss, Ida Lund", tall = 1800),
            player("40-player"), player("41-player-filled", Strings.Play.fill), player("42-player-subtitles", Strings.Play.subtitles),
            player("42-player-subtitles-off", Strings.Play.subtitles, Strings.Play.off, Strings.Play.adjust), player("42-player-subtitles-size", Strings.Play.subtitles, Strings.Play.adjust),
            player("42-player-subtitles-look", Strings.Play.subtitles, Strings.Play.looks, *listOf(Strings.Play.font, Strings.Play.font, Strings.Play.font, Strings.Play.colour, Strings.Play.colour).map(Strings.Play::optionAfter).toTypedArray()),
            player("42-player-subtitles-tags", Strings.Play.subtitles, Strings.Subtitles.removeTags), player("42-player-subtitles-download", Strings.Play.subtitles, Strings.Releases.download),
            player("43-player-options", Strings.Play.options), player("44-player-details", Strings.Play.details),
            Shot("45-player-intro", "/watch/2/2/1", dark = true, wide = true), Shot("46-player-next", "/watch/2/2/2", dark = true, wide = true),
            shot("47-stream", "/tmdb/movie/105", FIRST + Strings.Stream.title, tall = 1100), shot("47-stream-unfit", "/tmdb/movie/105", FIRST + Strings.Stream.title, Strings.Stream.unfitOne(1), dark = true, tall = 1300),
            Shot("47-stream-on-tv", "/tmdb/movie/105", listOf(FIRST + Strings.Stream.title), onTV = true), shot("47-stream-series", "/tmdb/tv/203", "Season 1", tall = 1800),
            shot("47-stream-episode", "/media/2", Strings.Stream.part("S02E04"), dark = true), shot("47-stream-episode-menu", "/media/2", Strings.Common.moreFor(Strings.Title.episode(4)), tall = 2000),
            Shot("48-stream-starts", "/watch/stream/s2", dark = true, wide = true), Shot("48-stream-plays", "/watch/stream/s1", dark = true, wide = true), Shot("48-stream-options", "/watch/stream/s1", listOf(Strings.Stream.options), dark = true, wide = true), Shot("48-stream-subtitles", "/watch/stream/s1", listOf(Strings.Play.subtitles), dark = true, wide = true),
            Shot("48-stream-subtitles-search", "/watch/stream/s1", listOf(Strings.Play.subtitles, Strings.Releases.download), dark = true),
            Shot("48-stream-subtitles-tags", "/watch/stream/s1", listOf(Strings.Play.subtitles, Strings.Subtitles.removeTags), dark = true),
            Shot("48-stream-torrent", "/watch/stream/s1", listOf(Strings.Stream.torrent), dark = true, wide = true),
            shot("50-settings", "/settings", tall = 1500), shot("52-settings-streams", "/settings/play", Strings.Form.streamsMore, tall = 1900), shot("52-settings-indexer-open", "/settings/indexers", Strings.Form.needsSolverAccount, dark = true, tall = 1500),
        ) + listOf("quality", "indexers", "qbittorrent", "import", "jellyfin", "play", "subtitles", "tmdb", "users", "email", "webhooks", "arr", "claude")
            .map { shot("51-settings-$it", "/settings/$it", tall = 1500) }

        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun all() = shots.map { arrayOf<Any>(it) }
    }
}
