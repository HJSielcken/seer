package nl.sielcken.seer.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlin.time.Duration.Companion.minutes
import kotlin.time.TimeMark
import kotlin.time.TimeSource
import nl.sielcken.seer.core.model.HistoryLine
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.MediaPage
import nl.sielcken.seer.core.model.MovieCollection
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.PlayInfo
import nl.sielcken.seer.core.model.TmdbPage

private const val REST = 300L // ms a title has to be on the screen, so scrolling past loads nothing
private const val AT_ONCE = 2 // titles; what the page itself asks for comes first
private val fresh = 1.minutes // a page asks again when it opens anyway

/** The wide picture at the top of a title. */
fun heroPicture(path: String?) = tmdbPicture(path, "w780")

/** What can be played of a title, for who may. */
fun App.playPath(id: Long?): String? = id?.takeIf { can(Permission.WATCH) || can(Permission.CAST) }?.let { "/play/info/$it" }

/** Has the pages of the titles in view at hand: their texts and the pictures at the top, so a title opens complete. */
class Ahead internal constructor(private val app: App) {
    private val turns = Semaphore(AT_ONCE)
    private val loaded = mutableMapOf<String, TimeMark>()

    /** The answers are gone, or somebody else signs in. */
    fun forget() = loaded.clear()

    /** Loads what the page at [route] shows, unless it did a moment ago. */
    suspend fun load(route: String) {
        if (isFresh(route)) return
        turns.withPermit {
            if (isFresh(route)) return
            try {
                val parts = route.split('/')
                val (_, kind, id) = parts
                if (kind == "media") library(route, id.toLong()) else tmdb(route, id, parts[3].toLong())
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // The page itself says what is wrong.
            }
            loaded[route] = TimeSource.Monotonic.markNow()
        }
    }

    private fun isFresh(route: String) = loaded[route]?.let { it.elapsedNow() < fresh } == true

    private suspend fun library(route: String, id: Long) = coroutineScope {
        val play = async { plays(id) }
        val m = get<MediaPage>(route).media
        pictures(m.backdropPath, m.posterPath)
        val films = async { films(m.type, m.tmdbId) }
        val item = get<TmdbPage>("/tmdb/${m.type}/${m.tmdbId}").title
        if (m.backdropPath.isEmpty()) pictures(item?.backdrop_path, null)
        films.await()
        play.await()
    }

    private suspend fun tmdb(route: String, type: String, tmdbId: Long) = coroutineScope {
        val films = async { films(type, tmdbId) }
        val page = get<TmdbPage>(route)
        val m = page.library?.media
        pictures(m?.backdropPath?.ifEmpty { null } ?: page.title?.backdrop_path, m?.posterPath?.ifEmpty { null } ?: page.title?.poster_path)
        if (m != null && m.id > 0) {
            val play = async { plays(m.id) }
            get<MediaPage>("/media/${m.id}")
            play.await()
        }
        films.await()
    }

    /** What can't be played opens to manage, with its history. */
    private suspend fun plays(id: Long) {
        if (app.playPath(id)?.let { get<PlayInfo>(it) }?.next == null) get<List<HistoryLine>>(historyPath(mediaId = id))
    }

    /** The others of its collection; null when there are none. */
    private suspend fun films(type: String, tmdbId: Long) { if (type == MOVIE) get<MovieCollection?>("/collections/of/$tmdbId") }

    private fun pictures(hero: String?, poster: String?) = listOfNotNull(heroPicture(hero), tmdbPicture(poster)).forEach(app.platform::preload)

    private suspend inline fun <reified T> get(path: String): T {
        val client = app.client
        val before = client.kept<T?>(path)
        val change = client.changes.value
        val answer = client.get<T>(path)
        // The page itself may have a newer answer by now.
        if (change == client.changes.value && client.kept<T?>(path) === before) client.keep(path, answer)
        return answer
    }
}

/** Has the title at [route] ready once this has been on the screen for a moment. */
@Composable
fun LoadAhead(route: String) {
    val app = LocalApp.current
    LaunchedEffect(route) { delay(REST); app.ahead.load(route) }
}
