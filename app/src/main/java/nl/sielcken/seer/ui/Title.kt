package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredHeight
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.BiasAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.datetime.plus
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.Better
import nl.sielcken.seer.core.model.ACTING
import nl.sielcken.seer.core.model.CastMember
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.DIRECTING
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.Episode
import nl.sielcken.seer.core.model.EpisodeState
import nl.sielcken.seer.core.model.HiddenTitle
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.ManagedFiles
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.MediaPage
import nl.sielcken.seer.core.model.Monitor
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.PersonRef
import nl.sielcken.seer.core.model.PlayInfo
import nl.sielcken.seer.core.model.Providers
import nl.sielcken.seer.core.model.Quality
import nl.sielcken.seer.core.model.ReleaseDates
import nl.sielcken.seer.core.model.SeerRequest
import nl.sielcken.seer.core.model.Status
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TitleAction
import nl.sielcken.seer.core.model.TitleState
import nl.sielcken.seer.core.model.TmdbPage
import nl.sielcken.seer.core.model.TmdbTitle
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.Withdrawal
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.at
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.canWithdraw
import nl.sielcken.seer.core.model.clock
import nl.sielcken.seer.core.model.episodeCode
import nl.sielcken.seer.core.model.facts
import nl.sielcken.seer.core.model.fileTitle
import nl.sielcken.seer.core.model.firstToStream
import nl.sielcken.seer.core.model.heading
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.isPlayable
import nl.sielcken.seer.core.model.isStreamable
import nl.sielcken.seer.core.model.isWhole
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.listed
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.nextToCome
import nl.sielcken.seer.core.model.nextToStream
import nl.sielcken.seer.core.model.number
import nl.sielcken.seer.core.model.on
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.personRoute
import nl.sielcken.seer.core.model.releases
import nl.sielcken.seer.core.model.seasonName
import nl.sielcken.seer.core.model.shownTitle
import nl.sielcken.seer.core.model.stars
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.summary
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.with
import nl.sielcken.seer.core.model.withdrawQuestion

private val w = Strings.Title

/**
 * The page of a movie or series: what seer does with it and has of it, then everything TMDB knows about it. One half
 * doesn't wait for the other, and the library half works without TMDB.
 */
@Composable
fun TitlePage(mediaId: Long?, type: String?, tmdbId: Long?) {
    val app = LocalApp.current
    // The last answer may tell already, so a page that is at hand is complete at once.
    var known by rememberSaveable { mutableStateOf(mediaId ?: app.client.kept<TmdbPage>("/tmdb/$type/$tmdbId")?.library?.media?.id?.takeIf { it > 0 }) }
    val library = fetch<MediaPage>(known?.let { "/media/$it" }, 5000)
    val m = library.data?.media
    val kind = type ?: m?.type
    val number = tmdbId ?: m?.tmdbId
    val tmdb = fetch<TmdbPage>(if (kind != null && number != null) "/tmdb/$kind/$number" else null, 30_000)
    // Without TMDB's answer the library itself tells whether the title is in it.
    val lost = tmdb.error != null && tmdb.data == null && known == null
    val all = fetchList<Media>(if (lost) "/library?hidden=1" else null)
    val found = tmdb.data?.let { it.library?.media?.id } ?: all.data?.find { it.type == kind && it.tmdbId == number }?.id
    LaunchedEffect(found) { if (found != null && found > 0) known = found }

    val item = tmdb.data?.title
    val error = if (known != null) library.error else if (lost && !all.waiting) tmdb.error else null
    val waiting = if (known != null || found != null) library.data == null else tmdb.data == null
    // The page appears complete, so it waits for all three, but not for long. It starts in the view it stays in: to watch
    // what can be played, else to manage.
    val play = fetch<PlayInfo>(app.playPath(known), 30_000)
    var patience by remember { mutableStateOf(2) }
    LaunchedEffect(Unit) { delay(1200); patience = 1; delay(2800); patience = 0 }
    val has = library.data?.media?.isPlayable == true
    var shown by remember { mutableStateOf(false) }
    val more = !shown && (tmdb.waiting && patience == 2 || app.playPath(known) != null && play.waiting && patience > (if (has) 0 else 1))
    when {
        error != null && library.data == null && item == null -> PageList { item { BackBtn(mediaId != null); ErrorBox(error) } }
        waiting || more || kind == null || number == null -> TitleSkeleton()
        else -> {
            LaunchedEffect(Unit) { shown = true }
            TitleContent(library.data, item, play.data, kind, number, tmdb.error, mediaId != null, library::reload)
        }
    }
}

@Composable
fun BackBtn(library: Boolean, modifier: Modifier = Modifier) {
    val app = LocalApp.current
    val before = app.pages.getOrNull(app.pages.size - 2)
    val page = before?.takeIf { !it.isTitle }?.let { b -> Page.entries.lastOrNull { if (it == Page.WEEK) b.route.substringBefore('?') == it.path else b.route.startsWith(it.path) } }
        ?: if (before == null) (if (library) Page.LIBRARY else Page.SEARCH) else null
    IconBtn("left", page?.let { Strings.Common.backTo(it.label) } ?: Strings.Common.back, modifier.background(colours.ground, rounded), size = 20.dp) {
        if (before == null && page != null) app.go(page.path) else app.back()
    }
}

@Composable
fun TitleSkeleton() = PageList {
    item {
        Row(Modifier.padding(top = 60.dp), Arrangement.spacedBy(16.dp), Alignment.Bottom) {
            Skeleton(Modifier.size(112.dp, 168.dp))
            Skeleton(Modifier.fillMaxWidth().height(40.dp))
        }
        Box(Modifier.height(18.dp))
        SkeletonRows(4, 20.dp)
    }
}

/** A button or a row of the menu. */
private class TitleButton(val what: TitleAction, val label: String, val hint: String? = null, val lead: Boolean = what.lead, val enabled: Boolean = true, val items: List<MenuItem> = emptyList(), val run: () -> Unit = {})

@Composable
private fun TitleContent(data: MediaPage?, item: TmdbTitle?, play: PlayInfo?, type: String, tmdbId: Long, tmdbError: String?, opened: Boolean, reload: suspend () -> Unit) {
    val app = LocalApp.current
    val client = app.client
    val format = app.format
    val c = colours
    val movie = type == MOVIE
    val m = data?.media
    val id = m?.id ?: 0
    val title = m?.title?.ifEmpty { null } ?: item?.shownTitle.orEmpty()
    val manage = app.can(Permission.LIBRARY)
    val canRequest = app.can(Permission.REQUEST)
    val today = format.today().toString()
    val state = remember(data, today) { data?.let { TitleState(it, today) } }
    var busy by remember { mutableStateOf(false) }
    val openSeasons = remember { mutableStateMapOf<Int, Boolean>() }

    val waiting = fetchList<SeerRequest>(if (canRequest) "/requests?status=pending" else null, 15_000).data.orEmpty()
    val own = fetchList<SeerRequest>(if (canRequest) "/requests?user=${escaped(app.user.id)}" else null, 15_000).data.orEmpty()
        .filter { it.media?.type == type && it.media?.tmdbId == tmdbId && it.canWithdraw(app.user) }
    // Null until it is known.
    val hidden = fetchList<HiddenTitle>("/hidden").data?.any { it.type == type && it.tmdbId == tmdbId }
    val favorite = favoriteOf(m, state?.hasFiles == true)
    // What can be played, and where you are in it.
    val canWatch = app.can(Permission.WATCH)
    val next = play?.next
    val watching = next != null && (canWatch || canCast())
    // Who manages the library has two views of it: to watch, and to manage.
    var view by rememberSaveable { mutableStateOf(if (play?.next != null) "watch" else "manage") }
    val split = watching && manage
    val toWatch = watching && (!split || view != "manage")
    val toManage = !toWatch
    val manages = manage && toManage
    // What the library lacks can be streamed. The player comes back here for another torrent.
    val streams = app.streams.can
    fun stream(e: Episode?, at: Double? = null) = app.stream(type, tmdbId, id, title, e?.season ?: 0, e?.episode ?: 0, at)
    val viewer = Viewer(id, play.takeIf { toWatch }, canWatch, toManage, data?.subtitleLanguages.orEmpty(), data?.canFindSubtitles == true, if (streams) ({ stream(it) }) else null)
    LaunchedEffect(app.streams.asked) { app.streams.take(type, tmdbId)?.let { (of, at) -> stream(Episode(season = of.season, episode = of.episode), at) } }

    val pending = waiting.filter { m != null && it.mediaId == id }
    // Jellyfin has this movie, but seer lists no file: ask where it is.
    val lost = manage && movie && m?.hasFile == true && data.files.isEmpty()
    // Which files are gone, and what only Jellyfin knows of.
    val found = fetch<ManagedFiles>(if (lost || manages && state?.hasFiles == true) "/media/$id/files" else null).data
    val theirs = found?.jellyfin.takeIf { lost }
    var picked by remember { mutableStateOf<Set<Long>?>(null) } // the files that are selected
    // Those that are moved or deleted are no longer, and without any left it is over.
    LaunchedEffect(data?.files) { picked = picked?.let { ids -> ids.filterTo(mutableSetOf()) { id -> data?.files.orEmpty().any { it.id == id } }.takeIf { ids.isEmpty() || it.isNotEmpty() } } }
    LaunchedEffect(toManage) { if (!toManage) picked = null }
    app.platform.Back(picked != null) { picked = null }

    fun act(work: suspend () -> String?) = app.launch { busy = true; try { work()?.let { app.toast(it) } } finally { busy = false } }
    fun monitor() {
        if (m == null) return
        if (!movie && !m.monitored) app.monitorSeries(m, data.episodes, data.downloads)
        else act { client.patch("/media/$id", buildJsonObject { put("monitored", !m.monitored) }); null }
    }
    fun requestSeason(season: Int) = act {
        client.post("/requests", buildJsonObject { put("type", type); put("tmdbId", tmdbId); put("seasons", numberList(listOf(season))) })
        Monitor.requested(app.user)
    }
    val pickMovie = { app.pickDownload(id, title) }
    val moviePick = movie && state != null && state.isMissing && data?.search?.busy != true && data?.search?.space != true && (state.outcome(0)?.found ?: 0) > 0

    val actions = buildList {
        if (toWatch) {
            val p = Strings.Play
            val part = if (movie) "" else episodeCode(next.season, next.episode)
            val from = if (next.position > 0) p.from(clock(next.position)) else null
            add(TitleButton(TitleAction.PLAY, if (next.position > 0) (if (movie) p.resume else p.resumePart(part)) else if (movie) p.play else p.playPart(part), from) { app.play(id, next.season, next.episode) })
            if (next.position > 0) add(TitleButton(TitleAction.RESTART, p.fromStart) { app.play(id, next.season, next.episode, 0.0) })
            if (canWatch && play.own) add(
                if (play.allSeen) TitleButton(TitleAction.UNSEEN, p.markUnseen) { viewer.mark(app, false) }
                else TitleButton(TitleAction.SEEN, if (movie) p.markSeen else p.markAllSeen) { viewer.mark(app, true) },
            )
        }
        if (toWatch || !split) m?.links?.jellyfin?.takeIf { it.isNotEmpty() }?.let { url -> add(TitleButton(TitleAction.JELLYFIN, w.openInJellyfin, lead = !watching) { app.platform.open(url) }) }
        if (app.can(Permission.REQUESTS) && pending.isNotEmpty()) add(TitleButton(TitleAction.REVIEW, if (pending.size > 1) w.reviewRequests else w.reviewRequest) { app.go("/requests?show=pending") })
        if (canRequest && !(m != null && manage) && (state?.hasMore(item) ?: true) && own.none { it.isWhole }) {
            add(TitleButton(TitleAction.REQUEST, if (m?.monitored == true || own.isNotEmpty()) w.requestMore else w.request) { if (movie) act { app.requestMovie(tmdbId); null } else app.requestSeries(tmdbId, title) })
        }
        val toStream = if (!streams || movie) null else if (m != null) nextToStream(data.episodes, play?.items.orEmpty(), today) else firstToStream(item?.seasons.orEmpty(), today)
        if (streams && (toWatch || !split) && (toStream != null || movie && next == null && m?.hasFile != true)) {
            add(TitleButton(TitleAction.STREAM, if (toStream == null) Strings.Stream.title else Strings.Stream.part(episodeCode(toStream.season, toStream.episode))) { stream(toStream) })
        }
        if (m != null && manages && state?.canSearch == true) add(TitleButton(TitleAction.SEARCH, w.downloadNow, enabled = !state.searching) { act { client.post("/media/$id/search"); w.searchingFor(title) } })
        if (m != null && manages) add(TitleButton(TitleAction.AUTO, w.autoDownload) { monitor() })
        if (m != null && manages && movie && !moviePick) add(TitleButton(TitleAction.PICK, w.pick) { pickMovie() })
        if (m == null && manage) add(TitleButton(TitleAction.ADD, w.addToLibrary) { act { client.post("/library", buildJsonObject { put("type", type); put("tmdbId", tmdbId) }); w.added(title) } })
        if (toWatch || !split) item?.rich?.trailer?.takeIf { it.isNotEmpty() }?.let { key -> add(TitleButton(TitleAction.TRAILER, w.trailer) { app.platform.open("https://www.youtube.com/watch?v=$key") }) }
        if (m != null && manages) add(TitleButton(TitleAction.QUALITY, Strings.Quality.title, if (m.resolutions.isEmpty()) Quality.asInSettings(data.defaultResolutions) else Quality.name(m.resolutions)) { app.pickQuality(m.title, "/media/$id", m.resolutions, data.defaultResolutions, Strings.Quality::now) })
        if (m != null && manages) add(TitleButton(TitleAction.BETTER, Strings.Better.title, Better.of(m).label) { app.pickBetter(m) })
        // Usually one file. With more versions of the movie, the size tells them apart.
        if (m != null && manage && movie) app.subtitleItems(data.files, data.subtitleLanguages, data.canFindSubtitles).forEach { add(TitleButton(TitleAction.SUBTITLES, it.label, it.hint, items = it.items)) }
        if (m != null && manage && movie) data.files.forEach { f -> add(TitleButton(TitleAction.DETAILS, Strings.FileDetails.title, if (data.files.size > 1) bytes(f.size) else null) { app.fileDetails(f.id, title) }) }
        if (m != null && state?.hasFiles == true) add(TitleButton(TitleAction.REPORT, w.report) { app.reportProblem(m, data.episodes) })
        if (favorite?.known == true && m != null) add(TitleButton(if (favorite.on) TitleAction.UNFAVORITE else TitleAction.FAVORITE, favorite.label) { app.setFavorite(m, !favorite.on) })
        if (hidden != null) add(TitleButton(if (hidden) TitleAction.UNHIDE else TitleAction.HIDE, if (hidden) Strings.Hidden.unhide else Strings.Hidden.hide) { app.setHidden(type, tmdbId, title, !hidden) })
        if (m == null || !manage) own.forEach { r -> add(TitleButton(TitleAction.WITHDRAW, if (own.size > 1 && r.part.isNotEmpty()) w.withdrawPart(r.part) else w.withdraw) { app.withdraw(r) }) }
        if (m != null && manages) add(TitleButton(TitleAction.REMOVE, w.remove) { app.removeTitle(m, state?.active?.size ?: 0) })
    }

    val about: @Composable () -> Unit = {
        if (item != null) TitleFacts(item, movie, data?.releases, data?.episodes.orEmpty()) else data?.releases?.let { Dates(it.cinema, it.digital, it.physical) }
        Streaming(item?.rich?.providers)
        val tmdbUrl = m?.links?.tmdb?.ifEmpty { null } ?: "https://www.themoviedb.org/$type/$tmdbId"
        val imdb = m?.links?.imdb?.ifEmpty { null } ?: (item?.imdb_id?.ifEmpty { null } ?: item?.external_ids?.imdb_id?.ifEmpty { null })?.let { "https://www.imdb.com/title/$it/" }
        MoreOn(tmdbUrl, imdb.orEmpty(), Modifier.padding(top = if (item?.rich?.providers?.flatrate.isNullOrEmpty()) 14.dp else 0.dp, bottom = 10.dp))
    }

    val backdrop = m?.backdropPath?.ifEmpty { null } ?: item?.backdrop_path
    val bar = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    Column(Modifier.fillMaxSize()) {
        Box(Modifier.weight(1f)) { PageList(top = 0.dp) {
            item {
                Column(Modifier.padding(top = bar)) {
                    if (!backdrop.isNullOrEmpty()) Box(Modifier.fillMaxWidth()) {
                        Picture(heroPicture(backdrop), Modifier.bleed().fillMaxWidth().height(180.dp), align = BiasAlignment(0f, -.5f))
                        BackBtn(opened, Modifier.padding(top = 18.dp))
                        if (split) ViewSwitch(toWatch, Modifier.align(Alignment.TopEnd).padding(top = 18.dp)) { view = it }
                    } else Row(Modifier.fillMaxWidth().padding(top = 24.dp), Arrangement.SpaceBetween) {
                        BackBtn(opened)
                        if (split) ViewSwitch(toWatch) { view = it }
                    }
                    Row(Modifier.padding(top = 18.dp), Arrangement.spacedBy(16.dp), Alignment.Bottom) {
                        val up = if (backdrop.isNullOrEmpty()) 0.dp else 60.dp
                        Box(Modifier.width(112.dp).height(168.dp - up)) { Poster(m?.posterPath?.ifEmpty { null } ?: item?.poster_path, title, Modifier.requiredHeight(168.dp).offset(y = -up / 2)) }
                        val year = m?.year?.takeIf { it > 0 }?.toString() ?: item?.date.orEmpty().take(4)
                        Txt(
                            buildAnnotatedString {
                                append(title)
                                if (year.isNotEmpty()) { append(" "); withStyle(SpanStyle(c.muted, Size.h2 * .5f, FontWeight.SemiBold)) { append(year) } }
                            },
                            Modifier.weight(1f).padding(bottom = 9.dp).semantics { heading() }, Size.h2, FontWeight.ExtraBold, leading = 1f, family = LocalFonts.current.head, spacing = (-.01).em,
                        )
                    }
                    Column(Modifier.padding(top = 16.dp), Arrangement.spacedBy(16.dp)) {
                        if (state != null) { if (toManage || m?.status != "available") Strong(state.status(format), color = if (m?.status == "declined") c.bad else LocalInk.current) }
                        else item?.tagline?.takeIf { it.isNotEmpty() }?.let { Txt(it, size = Size.t4, color = c.muted) }
                        if (movie && state?.isMissing == true) MissingBox(data?.search, state.outcome(0), if (manage) pickMovie else null)
                        if (toWatch && (next.position > 0 || play.allSeen)) Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                            if (next.position > 0) WatchedPart(next.part, Modifier.weight(1f, false).widthIn(max = 200.dp), 6.dp)
                            val name = if (movie) "" else listOf(episodeCode(next.season, next.episode), data?.episodes?.find { it.season == next.season && it.episode == next.episode }?.title.orEmpty()).filter { it.isNotEmpty() }.joinToString(" ")
                            Strong(if (next.position > 0) listOf(name, next.left).filter { it.isNotEmpty() }.joinToString(", ") else Strings.Play.youWatched, Modifier.weight(1f, false))
                        }
                        (item?.overview?.ifEmpty { null } ?: m?.overview).takeIf { !it.isNullOrEmpty() }?.let { Txt(it) }
                        TitleButtons(actions, title, movie, m?.monitored == true, busy)
                        if (m == null) Column { about() }
                    }
                }
            }
            if (m != null && toManage) item { TitleProblems(id) }
            if (state != null && app.can(Permission.DOWNLOADS) && state.active.isNotEmpty()) {
                item { SectionTitle(w.downloading, Modifier.padding(top = 40.dp, bottom = 14.dp)) }
                items(state.active, { "d${it.id}" }) { DownloadItem(it, compact = true, reload = reload) }
            }
            if (m == null) {
                val seasons = item?.seasons.orEmpty().filter { it.season_number > 0 }
                if (!movie && seasons.isNotEmpty()) item {
                    SectionTitle(w.seasons, Modifier.padding(top = 40.dp, bottom = 14.dp))
                    if (streams) StreamSeasons(tmdbId, seasons) { stream(it) }
                    else seasons.forEach { s ->
                        Row(Modifier.fillMaxWidth().lineTop(c.line).padding(vertical = 10.dp), Arrangement.spacedBy(12.dp)) {
                            Strong(s.name.ifEmpty { seasonName(s.season_number) }, Modifier.weight(1f))
                            Small(listOf(Count.episodes(s.episode_count), s.air_date.orEmpty().take(4)).filter { it.isNotEmpty() }.joinToString(", "))
                        }
                    }
                }
            }
            // To watch, only what can be played or streamed is listed. The rest is under Manage, or behind Request.
            val seasons = state?.shownSeasons(viewer.play, streams).orEmpty()
            if (state != null && seasons.isNotEmpty()) {
                item { SectionTitle(w.seasons, Modifier.padding(top = 40.dp, bottom = 14.dp)) }
                seasons.forEach { s ->
                    val open = openSeasons[s] ?: (s == state.openSeason(play, toManage, streams))
                    val asked = pending.any { it.isWhole || s in it.seasons }
                    val whole = pending.any { it.isWhole }
                    item(key = "s$s") { SeasonHead(data!!.media, state, s, open, viewer, if (asked) (if (whole) null else true) else false, { requestSeason(s) }) { openSeasons[s] = !open } }
                    if (open) {
                        if (toManage && state.isMissing(s)) item(key = "m$s") {
                            val pick = { app.pickDownload(id, title, s, state.outcome(s)?.episodes?.singleOrNull() ?: 0) }
                            Box(Modifier.padding(bottom = 14.dp)) { MissingBox(data!!.search, state.outcome(s), if (manage) pick else null) }
                        }
                        items(state.shown(s, viewer.play, streams), { "e${it.id}" }) { EpisodeLine(data!!.media, state, it, viewer) }
                    }
                }
            }
            if (m != null) item {
                val files = data.files
                val canManage = manage && state?.hasFiles == true || manage && files.isNotEmpty()
                if (toManage && (files.isNotEmpty() || canManage)) {
                    SectionTitle(w.files, Modifier.padding(top = 40.dp, bottom = 14.dp))
                    Column {
                        if (theirs != null) JellyfinFileRow(theirs) { app.moveHere(m, theirs) }
                        if (files.isNotEmpty()) TitleFiles(m, files, found, data.subtitleLanguages, data.canFindSubtitles, manage, picked, { picked = it }) { app.deleteFiles(m, data.episodes, state?.active?.size ?: 0, it) }
                        else if (theirs == null && found != null) Txt(Strings.Files.cantFind(title))
                    }
                }
                if (toManage) {
                    SectionTitle(w.history, Modifier.padding(top = 40.dp, bottom = 14.dp))
                    Column { TitleHistory(id) }
                }
                SectionTitle(w.about, Modifier.padding(top = 40.dp, bottom = 14.dp))
                about()
            }
            item {
                if (item == null && tmdbError != null) Txt(w.unavailable(tmdbError), color = c.muted)
                if (movie) CollectionPart(tmdbId)
                val rich = item?.rich
                if (!rich?.cast.isNullOrEmpty()) { SectionTitle(w.cast, Modifier.padding(top = 40.dp, bottom = 14.dp)); Scroller("cast", rich.cast) { Person(it) } }
                listOf(w.recommended to rich?.recommendations.orEmpty(), w.similar to rich?.similar.orEmpty()).forEach { (name, list) ->
                    if (list.isNotEmpty()) {
                        SectionTitle(name, Modifier.padding(top = 40.dp, bottom = 14.dp))
                        Scroller(name, list) { HitCard(if (it.type.isEmpty()) it.copy(type = type) else it) }
                    }
                }
            }
        } }
        picked?.takeIf { toManage && m != null }?.let { ids ->
            val chosen = data?.files.orEmpty().filter { it.id in ids }
            FilesBar(chosen, data?.files.orEmpty().size, chosen.any { it.id in found.gone }, { picked = data?.files.orEmpty().map { it.id }.toSet() }, { picked = emptySet() }, { picked = null }, { app.moveFiles(m!!, data.files, chosen) }) { app.deleteFiles(m!!, data.episodes, state?.active?.size ?: 0, chosen) }
        }
    }
}

// ------------------------------------------------------------ buttons

@Composable
private fun TitleButtons(actions: List<TitleButton>, title: String, movie: Boolean, monitored: Boolean, busy: Boolean) {
    val lead = actions.filter { it.lead }
    val menu = actions.filter { !it.lead }.map { MenuItem(it.label, it.what.icon, it.hint, it.what.danger, items = it.items, run = it.run) }
    val big = lead.firstOrNull()?.takeIf { !it.what.calm && it.what != TitleAction.AUTO }
    val stream = lead.find { it.what == TitleAction.STREAM } // as wide as the first button, but not blue
    val rest = lead - listOfNotNull(big, stream).toSet()
    val auto = rest.indexOfFirst { it.what == TitleAction.AUTO }
    // Of a movie, Auto-download is where Play is and Pick download where Trailer is.
    val rows = if (movie && auto >= 0 && auto < rest.lastIndex) listOf(rest.take(auto), listOf(rest[auto]), rest.drop(auto + 1)).filter { it.isNotEmpty() } else if (rest.isEmpty() && menu.isNotEmpty()) listOf(emptyList()) else rest.chunked(3)
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (big != null) Btn(big.label, Modifier.fillMaxWidth(), Kind.PRIMARY, big.what.icon, !busy && big.enabled, onTap = big.run)
        if (stream != null) Btn(stream.label, Modifier.fillMaxWidth(), icon = stream.what.icon, enabled = !busy && stream.enabled, onTap = stream.run)
        rows.forEachIndexed { i, row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { a ->
                    if (a.what == TitleAction.AUTO) BtnBox(
                        Modifier.weight(1.4f).semantics { toggleableState = ToggleableState(monitored) }, enabled = !busy, padding = 6.dp, onTap = a.run,
                    ) { Txt(a.label, weight = FontWeight.SemiBold, lines = 1); SwitchMark(monitored, small = true) }
                    else Btn(a.label, Modifier.weight(1f), icon = a.what.icon, enabled = !busy && a.enabled, padding = 6.dp, onTap = a.run)
                }
                if (i == rows.lastIndex) MenuBtn(Strings.Common.moreFor(title), menu)
            }
        }
    }
}

/** Of a title, a season or an episode, at [path]. Without its [own] quality it [follows] what is above it, which [now] says. */
private fun App.pickQuality(about: String, path: String, own: List<String>, follows: List<String>, now: (String) -> String) = pick(
    Strings.Quality.title,
    listOf(Triple(emptyList<String>(), Strings.Quality.asInSettings, if (follows.isEmpty()) null else now(Quality.name(follows)))) +
        Quality.with(own).map { Triple(it, Quality.label(it), null) },
    own, about,
) { choice ->
    launch {
        client.patch(path, buildJsonObject { put("resolutions", JsonArray(choice.map { JsonPrimitive(it) })) })
        toast(Strings.Quality.saved)
    }
}

private fun App.qualityItem(about: String, path: String, own: List<String>, follows: List<String>, now: (String) -> String) =
    MenuItem(Strings.Quality.title, "settings", if (own.isEmpty()) Quality.asInSettings(follows) else Quality.name(own)) { pickQuality(about, path, own, follows, now) }

private fun App.pickBetter(m: Media) = pick(Strings.Better.title, Better.entries.map { Triple(it, it.label, it.hint) }, Better.of(m), m.title) { choice ->
    launch {
        client.patch("/media/${m.id}", buildJsonObject { put("upgrades", choice.key) })
        toast(Strings.Better.saved)
    }
}

private fun App.monitorSeries(m: Media, episodes: List<Episode>, downloads: List<Download>) = monitorSeries(m.title, episodes, downloads) { choice, seasons ->
    client.patch("/media/${m.id}", buildJsonObject {
        put("monitored", true)
        if (choice == Monitor.SEASONS) put("seasons", numberList(seasons)) else if (choice != Monitor.BEFORE) put("monitor", choice.key)
    })
}

/** What removing does: [text], and which downloads it cancels. */
internal fun removeAbout(text: String, downloads: Int) = if (downloads > 0) "$text ${w.removeCancels(Count.downloads(downloads))}" else text

private fun App.removeTitle(m: Media, downloads: Int) = launch {
    if (ask(w.removeSure(m.title), removeAbout(w.removeText, downloads), Choice(Strings.Common.remove, true, Kind.DELETE)) == true) {
        client.delete("/media/${m.id}")
        client.forget()
        go("/library")
    }
}

/** Asks first, telling what it does. */
fun App.withdraw(r: SeerRequest) = launch {
    val s = Strings.Requests
    val plan = client.get<Withdrawal>("/requests/${r.id}/withdraw")
    val others = if (plan.others.isEmpty()) null else s.goesOn(listed(plan.others))
    val cancelToo = (if (plan.downloads > 0) askWith(r.withdrawQuestion, others, s.cancelToo(Count.downloads(plan.downloads)), s.withdraw, Kind.DELETE)
        else ask(r.withdrawQuestion, others, Choice(s.withdraw, false, Kind.DELETE))) ?: return@launch
    client.post("/requests/${r.id}/withdraw" + if (cancelToo) "?deleteDownloads=1" else "")
    toast(s.withdrawnToast)
}

// ------------------------------------------------------------ seasons

@Composable
private fun ViewSwitch(watch: Boolean, modifier: Modifier = Modifier, onPick: (String) -> Unit) =
    Seg(listOf("watch" to Strings.Pages.watch, "manage" to Strings.Pages.manage), if (watch) "watch" else "manage", modifier.background(colours.ground, rounded), icons = listOf("play", "settings"), onPick = onPick)

/** What somebody can do with the episodes: watch them ([play]), stream what isn't here ([stream]), or manage them. */
private class Viewer(val id: Long, val play: PlayInfo?, val canWatch: Boolean, val manages: Boolean, val languages: List<String>, val canFind: Boolean, val stream: ((Episode) -> Unit)?) {
    fun mark(app: App, seen: Boolean, season: Int? = null, episode: Int? = null) = app.launch { app.markWatched(id, seen, season, episode) }
}

/** [asked] is whether it waits for approval; null when the whole series does, which the top of the page says. */
@Composable
private fun SeasonHead(m: Media, state: TitleState, season: Int, open: Boolean, viewer: Viewer, asked: Boolean?, onRequest: () -> Unit, onToggle: () -> Unit) {
    val app = LocalApp.current
    val play = viewer.play
    val manage = app.can(Permission.LIBRARY)
    val eps = state.of(season)
    val on = eps.any { state.isOn(it) }
    val gettable = season > 0 && eps.any { !it.hasFile && !state.isOn(it) }
    val waits = asked != false
    fun monitor(yes: Boolean) = app.launch { app.client.patch("/media/${m.id}/seasons/$season", buildJsonObject { put("monitored", yes) }) }
    SectionRow(open, seasonName(season), if (viewer.manages) state.line(season) else state.watchLine(season, play, viewer.stream != null), onToggle, beside = {
            if (!waits) state.label(season)?.takeIf { viewer.manages || it != EpisodeState.HAVE }?.let { Tag(it.label, tone = it.tone) }
    }) {
        if (asked == true) Tag(Strings.Status.pending)
        if (!waits && !manage && app.can(Permission.REQUEST) && gettable) Btn(w.request, icon = "plus", padding = 12.dp) { onRequest() }
        val items = if (viewer.manages) {
            if (!manage) emptyList() else listOf(
                // seer doesn't look for specials.
                if (season > 0 && (!on || gettable)) MenuItem(if (on) w.autoAll else w.turnOn, "activity") { monitor(true) } else null,
                if (on) MenuItem(w.turnOff, "activity") { monitor(false) } else null,
                MenuItem(w.pick, "list") { app.pickDownload(m.id, m.title, season) },
                app.qualityItem("${m.title}, ${seasonName(season)}", "/media/${m.id}/seasons/$season", state.ownQuality(season), state.seriesQuality, Strings.Quality::nowSeries),
            )
        } else {
            val mine = eps.mapNotNull { play?.of(it) }
            val done = mine.all { it.isSeen }
            if (mine.isEmpty() || play?.own != true || !viewer.canWatch) emptyList()
            else listOf(MenuItem(if (done) Strings.Play.markUnseen else Strings.Play.markSeen, if (done) "x" else "check") { viewer.mark(app, !done, season) })
        }
        if (items.isNotEmpty()) MenuBtn(Strings.Common.moreFor(seasonName(season)), items, small = true)
    }
}

/** Plays the episode it is of, in the place of its number. */
@Composable
internal fun PlayMark(label: String, onTap: () -> Unit) =
    Box(Modifier.size(34.dp, Size.c2).tap(label = label, onTap = onTap), Alignment.CenterStart) { Icon("play", 20.dp, color = colours.link) }

@Composable
private fun EpisodeLine(m: Media, state: TitleState, e: Episode, viewer: Viewer) {
    val app = LocalApp.current
    val how = state.of(e)
    val quiet = how == EpisodeState.FUTURE || how == EpisodeState.SKIPPED || how == EpisodeState.TBA
    val on = state.isOn(e)
    val at = viewer.play?.of(e)
    val name = e.title.ifEmpty { w.episode(e.episode) }
    val playable = at != null
    val stream = viewer.stream?.takeIf { !playable && e.isStreamable(app.format.today().toString()) }?.let { { it(e) } }
    val streamed = stream.takeIf { !viewer.manages || !app.can(Permission.LIBRARY) } // who manages has it in the menu
    val ink = if (quiet) colours.muted else LocalInk.current
    val p = Strings.Play
    fun monitor(yes: Boolean) = app.launch { app.client.patch("/media/${m.id}/episodes/${e.id}", buildJsonObject { put("monitored", yes) }) }
    fun watch(from: Double? = null) = app.play(m.id, e.season, e.episode, from)
    Row(Modifier.fillMaxWidth().lineTop(colours.line).heightIn(min = 62.dp).padding(vertical = 8.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
        if (playable) PlayMark(p.playPart("${episodeCode(e.season, e.episode)} $name")) { watch() }
        else if (streamed != null) PlayMark(Strings.Stream.part("${episodeCode(e.season, e.episode)} $name"), streamed)
        else Head("${e.episode}", Modifier.widthIn(min = 34.dp), weight = FontWeight.ExtraBold, color = ink)
        Column(Modifier.weight(1f)) {
            Strong(if (playable || streamed != null) "${e.episode}. $name" else name, color = ink)
            Small((if (e.airDate.isEmpty()) w.noAirDate else app.format.day(e.airDate)) + if (at != null && at.position > 0) ", ${at.left}" else "")
            if (at != null && at.position > 0) WatchedPart(at.part, Modifier.padding(top = 5.dp).widthIn(max = 220.dp))
        }
        if (at?.isSeen == true) Icon("check", 16.dp, color = colours.muted, label = p.seen)
        if (streamed != null && !viewer.manages) Tag(Strings.Stream.title, Modifier.tap(onTap = streamed))
        else if (how != EpisodeState.SKIPPED && (viewer.manages || how != EpisodeState.HAVE)) Tag(how.label, tone = how.tone)
        // Usually one file. With more versions of an episode, the size tells them apart.
        val files = if (app.can(Permission.LIBRARY)) state.files(e) else emptyList()
        val ofFiles = app.subtitleItems(files, viewer.languages, viewer.canFind) + files.map { f -> MenuItem(Strings.FileDetails.title, "info", if (files.size > 1) bytes(f.size) else null) { app.fileDetails(f.id, fileTitle(m.title, f.episodes)) } }
        val toStream = stream?.let { MenuItem(Strings.Stream.title, "play", Strings.Stream.hint, run = it) }
        val items = if (viewer.manages) {
            if (!app.can(Permission.LIBRARY)) emptyList() else listOf(
                if (e.season > 0 && !e.hasFile && !on) MenuItem(w.turnOn, "activity") { monitor(true) } else null,
                if (on) MenuItem(w.turnOff, "activity") { monitor(false) } else null,
                MenuItem(w.pick, "list") { app.pickDownload(m.id, m.title, e.season, e.episode) },
                toStream,
                app.qualityItem("${m.title}, ${episodeCode(e.season, e.episode)}", "/media/${m.id}/episodes/${e.id}", e.resolutions, state.seasonQuality(e.season), Strings.Quality::nowSeason),
            )
        } else if (at == null) listOfNotNull(toStream) else listOf(
            MenuItem(p.play, "play", if (at.position > 0) p.from(clock(at.position)) else null) { watch() },
            if (at.position > 0) MenuItem(p.fromStart, "play") { watch(0.0) } else null,
            if (viewer.canWatch && viewer.play.own) MenuItem(if (at.played) p.markUnseen else p.markSeen, if (at.played) "x" else "check") { viewer.mark(app, !at.played, e.season, e.episode) } else null,
        )
        MenuBtn(Strings.Common.moreFor(w.episode(e.episode)), items + ofFiles, small = true)
    }
}

// ------------------------------------------------------------ what TMDB knows

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TitleFacts(t: TmdbTitle, movie: Boolean, dates: ReleaseDates?, episodes: List<Episode>) {
    val format = LocalApp.current.format
    val r = t.rich
    val time = Strings.Time
    val facts = listOf(
        if (t.vote_average > 0) "${stars(t.vote_average)} (${t.vote_count})" else "",
        r.certification,
        if (t.runtime > 0) time.hours(t.runtime / 60, t.runtime % 60) else "",
        t.episode_run_time.firstOrNull()?.takeIf { it > 0 }?.let { w.perEpisode(it) }.orEmpty(),
        if (t.number_of_seasons > 0) "${Count.seasons(t.number_of_seasons)}, ${Count.episodes(t.number_of_episodes)}" else "",
        t.status,
        t.networks.joinToString(", ") { it.name },
        if (t.original_language.isEmpty() || t.original_language == "en") "" else w.language(t.original_language),
    ).filter { it.isNotEmpty() }
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(18.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            facts.forEach { Strong(it) }
            if (r.directedBy.isNotEmpty()) Directors(r.directedBy)
        }
        if (t.genres.isNotEmpty()) Txt(t.genres.joinToString(", ") { it.name })
        if (movie) if (dates != null) Dates(dates.cinema, dates.digital, dates.physical) else Dates(t.release_date.orEmpty(), t.digitalRelease, t.physicalRelease)
        val today = format.today().toString()
        t.nextToCome(episodes, today)?.let {
            val code = episodeCode(it.season_number, it.episode_number)
            Txt(if (it.air_date == today) w.nextEpisodeToday(code) else w.nextEpisode(code, format.day(it.air_date)))
        }
    }
}

/** Who made it, each a link to their page. */
@Composable
private fun Directors(list: List<PersonRef>) {
    val app = LocalApp.current
    val look = TextLinkStyles(SpanStyle(colours.link, textDecoration = TextDecoration.Underline))
    val (before, after) = w.directedBy("\n").split("\n")
    Txt(
        buildAnnotatedString {
            append(before)
            list.forEachIndexed { i, d ->
                if (i > 0) append(", ")
                withLink(LinkAnnotation.Clickable("director", look) { app.go(personRoute(d.id, DIRECTING)) }) { append(d.name) }
            }
            append(after)
        },
        weight = FontWeight.Bold, leading = 1.3f,
    )
}

/** When a movie is in cinemas, online and on disc. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Dates(cinema: String, digital: String, disc: String) {
    val format = LocalApp.current.format
    FlowRow(horizontalArrangement = Arrangement.spacedBy(32.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        listOf(w.inCinemas to cinema, w.digital to digital, w.disc to disc).forEach { (name, date) ->
            Column {
                Small(name)
                if (date.isEmpty()) Txt(w.noDate, color = colours.muted) else Strong(format.day(date))
            }
        }
    }
}

/** The pages of a title or a person on other sites, as one more fact. */
@Composable
fun MoreOn(tmdb: String, imdb: String, modifier: Modifier = Modifier) {
    Column(modifier) {
        Small(w.moreOn)
        Row(horizontalArrangement = Arrangement.spacedBy(18.dp)) {
            PageLink("TMDB", tmdb)
            if (imdb.isNotEmpty()) PageLink("IMDb", imdb)
        }
    }
}

/** A page on another site, written as the other facts about it. */
@Composable
private fun PageLink(name: String, url: String) {
    val app = LocalApp.current
    Row(Modifier.heightIn(min = 32.dp).tap { app.platform.open(url) }, Arrangement.spacedBy(5.dp), Alignment.CenterVertically) {
        Strong(name)
        Icon("link", 14.dp, color = colours.muted)
    }
}

/** Where a title can be streamed. Renting and buying are left out. */
@Composable
private fun Streaming(p: Providers?) {
    if (p == null || p.flatrate.isEmpty()) return
    Flow(Modifier.padding(vertical = 16.dp)) {
        Txt(w.stream, Modifier.padding(top = 9.dp), Size.t2, FontWeight.SemiBold)
        p.flatrate.forEach { Picture(tmdbPicture(it.logo_path, "w92"), Modifier.size(38.dp).clip(rounded), it.provider_name) }
    }
}

@Composable
private fun Person(p: CastMember) {
    val app = LocalApp.current
    Column(Modifier.tap { app.go(personRoute(p.id, ACTING)) }, Arrangement.spacedBy(2.dp)) {
        val shape = Modifier.fillMaxWidth().height(140.dp).clip(rounded)
        if (!p.profile_path.isNullOrEmpty()) Picture(tmdbPicture(p.profile_path, "w185"), shape)
        else Box(shape.background(colours.sunk), Alignment.Center) { Head(p.name.take(1), size = Size.h1, color = colours.muted) }
        Txt(p.name, Modifier.padding(top = 6.dp), Size.t2, FontWeight.SemiBold)
        Small(p.character)
    }
}
