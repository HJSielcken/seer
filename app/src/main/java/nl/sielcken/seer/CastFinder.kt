package nl.sielcken.seer

import android.content.Context
import android.graphics.Color
import androidx.compose.runtime.mutableStateOf
import androidx.mediarouter.media.MediaRouteSelector
import androidx.mediarouter.media.MediaRouter
import com.google.android.gms.cast.CastDevice
import com.google.android.gms.cast.CastMediaControlIntent
import com.google.android.gms.cast.CastStatusCodes
import com.google.android.gms.cast.MediaLoadRequestData
import com.google.android.gms.cast.MediaSeekOptions
import com.google.android.gms.cast.MediaStatus
import com.google.android.gms.cast.TextTrackStyle
import com.google.android.gms.cast.framework.CastContext
import com.google.android.gms.cast.framework.CastOptions
import com.google.android.gms.cast.framework.CastSession
import com.google.android.gms.cast.framework.OptionsProvider
import com.google.android.gms.cast.framework.SessionManagerListener
import com.google.android.gms.cast.framework.SessionProvider
import com.google.android.gms.cast.framework.media.CastMediaOptions
import com.google.android.gms.cast.framework.media.RemoteMediaClient
import com.google.android.gms.common.api.PendingResult
import java.io.IOException
import java.util.concurrent.Executors
import kotlin.coroutines.resume
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import nl.sielcken.seer.ui.NearbyTV
import nl.sielcken.seer.ui.TVFinder
import nl.sielcken.seer.ui.TVLink
import nl.sielcken.seer.ui.TVStatus
import org.json.JSONObject

/** Google's player on the TV, for when seer has none of its own (web/tv). */
private const val RECEIVER = CastMediaControlIntent.DEFAULT_MEDIA_RECEIVER_APPLICATION_ID

/** Where seer's own player listens. */
private const val SPACE = "urn:x-cast:nl.sielcken.seer"

/** Named in the manifest: Google Cast asks it how to start. */
class CastSetup : OptionsProvider {
    override fun getCastOptions(context: Context): CastOptions = CastOptions.Builder().setReceiverApplicationId(RECEIVER).setStopReceiverApplicationWhenEndingSession(false)
        // The notification is seer's own (PlayingService.kt), the same as for a TV that the server casts to.
        .setCastMediaOptions(CastMediaOptions.Builder().setMediaSessionEnabled(false).setNotificationOptions(null).build()).build()
    override fun getAdditionalSessionProviders(context: Context): List<SessionProvider>? = null
}

/** Finds TVs with Google Cast and connects with them. Everything here runs on the main thread, as Google Cast wants. */
class CastFinder(private val context: Context) : TVFinder {
    override val nearby = mutableStateOf(emptyList<NearbyTV>())
    override val link = MutableStateFlow<TVLink?>(null)
    private val router by lazy { MediaRouter.getInstance(context) }
    private fun selectorOf(id: String) = MediaRouteSelector.Builder().addControlCategory(CastMediaControlIntent.categoryForCast(id)).build()
    private var selector = selectorOf(RECEIVER)

    override var player = ""
        set(value) {
            if (field == value) return
            field = value
            use(value.ifEmpty { RECEIVER })
        }

    /** Another player: the phone looks for the TVs that have it. What plays goes on. */
    private fun use(id: String) {
        val wasLooking = looking
        if (cast != null && wasLooking) router.removeCallback(found)
        selector = selectorOf(id)
        cast?.setReceiverApplicationId(id)
        if (wasLooking) look(true)
    }

    private var cast: CastContext? = null
    private var asked = false
    private var looking = false
    private var connecting: CompletableDeferred<CastSession?>? = null

    private val found = object : MediaRouter.Callback() {
        override fun onRouteAdded(router: MediaRouter, route: MediaRouter.RouteInfo) = list()
        override fun onRouteRemoved(router: MediaRouter, route: MediaRouter.RouteInfo) = list()
        override fun onRouteChanged(router: MediaRouter, route: MediaRouter.RouteInfo) = list()
    }

    private val sessions = object : SessionManagerListener<CastSession> {
        override fun onSessionStarted(session: CastSession, id: String) = use(session)
        override fun onSessionResumed(session: CastSession, wasSuspended: Boolean) = use(session)
        override fun onSessionEnded(session: CastSession, error: Int) = drop()
        override fun onSessionStartFailed(session: CastSession, error: Int) { connecting?.complete(null) }
        override fun onSessionResumeFailed(session: CastSession, error: Int) = drop()
        override fun onSessionStarting(session: CastSession) = Unit
        override fun onSessionEnding(session: CastSession) = Unit
        override fun onSessionResuming(session: CastSession, id: String) = Unit
        override fun onSessionSuspended(session: CastSession, reason: Int) = Unit
    }

    override fun look(on: Boolean) {
        looking = on
        if (on && !asked) {
            asked = true
            // Fails on a phone without Google's services, which then has only the TVs of the server.
            runCatching {
                CastContext.getSharedInstance(context, Executors.newSingleThreadExecutor()).addOnSuccessListener {
                    cast = it
                    if (player.isNotEmpty()) it.setReceiverApplicationId(player)
                    it.sessionManager.addSessionManagerListener(sessions, CastSession::class.java)
                    it.sessionManager.currentCastSession?.takeIf { s -> s.isConnected }?.let(::use)
                    look(looking)
                }
            }
        }
        if (cast == null) return
        if (on) { router.addCallback(selector, found, MediaRouter.CALLBACK_FLAG_REQUEST_DISCOVERY); list() } else router.removeCallback(found)
    }

    /** Those with a screen: a Chromecast Audio or a speaker can't show a video. */
    private fun routes() = router.routes.filter { !it.isDefault && it.matchesSelector(selector) }
        .mapNotNull { route -> CastDevice.getFromBundle(route.extras)?.takeIf { it.hasCapability(CastDevice.CAPABILITY_VIDEO_OUT) }?.let { route to it } }
    private fun list() { nearby.value = routes().map { (_, d) -> tvOf(d) }.distinctBy { it.id } }
    private fun tvOf(d: CastDevice) = NearbyTV(d.deviceId, d.friendlyName.orEmpty(), d.modelName.orEmpty(), hostOf(d))

    // Google says a TV always has an address, but it is null when that could not be read.
    @Suppress("UNNECESSARY_SAFE_CALL")
    private fun hostOf(d: CastDevice) = d.inetAddress?.hostAddress.orEmpty()

    override suspend fun connect(id: String): TVLink? {
        link.value?.takeIf { it.tv.id == id && !it.over.value }?.let { return it }
        val route = routes().find { (_, d) -> d.deviceId == id }?.first ?: return null
        val waiting = CompletableDeferred<CastSession?>().also { connecting = it }
        route.select()
        withTimeoutOrNull(20_000) { waiting.await() }
        connecting = null
        return link.value?.takeIf { it.tv.id == id }
    }

    override fun disconnect() { cast?.sessionManager?.endCurrentSession(true) }

    private fun use(session: CastSession) {
        val device = session.castDevice ?: return
        drop()
        link.value = CastLink(session, tvOf(device), hostOf(device))
        connecting?.complete(session)
    }

    private fun drop() { (link.value as? CastLink)?.close(); link.value = null }
}

/** One TV that plays for the app. */
private class CastLink(private val session: CastSession, override val tv: NearbyTV, override val host: String) : TVLink {
    override val status = MutableStateFlow(TVStatus())
    override val over = MutableStateFlow(false)
    private val media get() = session.remoteMediaClient
    override val player get() = session.applicationMetadata?.applicationId.orEmpty()
    override val said = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
    private val news = object : RemoteMediaClient.Callback() { override fun onStatusUpdated() = read() }
    private val places = RemoteMediaClient.ProgressListener { _, _ -> read() }
    private val sound = object : com.google.android.gms.cast.Cast.Listener() { override fun onVolumeChanged() = read() }

    init {
        media?.registerCallback(news)
        media?.addProgressListener(places, 1000)
        session.addCastListener(sound)
        // Only seer's own player has it, and only while there is a connection.
        runCatching { session.setMessageReceivedCallbacks(SPACE) { _, _, text -> runCatching { Json.parseToJsonElement(text).jsonObject }.onSuccess { said.tryEmit(it) } } }
        read()
    }

    fun close() {
        media?.unregisterCallback(news)
        media?.removeProgressListener(places)
        session.removeCastListener(sound)
        runCatching { session.removeMessageReceivedCallbacks(SPACE) }
        over.value = true
    }

    private fun read() {
        val now = media?.mediaStatus
        status.value = TVStatus(
            player = when (now?.playerState) {
                MediaStatus.PLAYER_STATE_PLAYING -> "PLAYING"
                MediaStatus.PLAYER_STATE_PAUSED -> "PAUSED"
                MediaStatus.PLAYER_STATE_BUFFERING -> "BUFFERING"
                MediaStatus.PLAYER_STATE_LOADING -> "LOADING"
                else -> "IDLE"
            },
            ended = when (now?.idleReason) {
                MediaStatus.IDLE_REASON_FINISHED -> "FINISHED"
                MediaStatus.IDLE_REASON_ERROR -> "ERROR"
                MediaStatus.IDLE_REASON_CANCELED -> "CANCELLED"
                MediaStatus.IDLE_REASON_INTERRUPTED -> "INTERRUPTED"
                else -> ""
            },
            position = (media?.approximateStreamPosition ?: 0) / 1000.0, content = now?.mediaInfo?.contentId.orEmpty(),
            volume = runCatching { session.volume }.getOrDefault(0.0).takeIf { it.isFinite() } ?: 0.0, muted = runCatching { session.isMute }.getOrDefault(false),
        )
    }

    override suspend fun send(message: JsonObject): String {
        val order = JSONObject(message.toString())
        val media = media ?: return "Not connected"
        return try {
            when (val type = order.optString("type")) {
                "LOAD" -> result(media.load(MediaLoadRequestData.fromJson(order)))
                "PLAY" -> result(media.play())
                "PAUSE" -> result(media.pause())
                "SEEK" -> result(media.seek(MediaSeekOptions.Builder().setPosition((order.getDouble("currentTime") * 1000).toLong()).build()))
                "EDIT_TRACKS_INFO" -> {
                    val style = order.optJSONObject("textTrackStyle")?.let { result(media.setTextTrackStyle(styleOf(it))) }.orEmpty()
                    val tracks = order.optJSONArray("activeTrackIds")?.let { ids -> result(media.setActiveMediaTracks(LongArray(ids.length()) { ids.getLong(it) })) }.orEmpty()
                    tracks.ifEmpty { style }
                }
                "SET_VOLUME" -> {
                    val volume = order.getJSONObject("volume")
                    if (volume.has("level")) session.volume = volume.getDouble("level")
                    if (volume.has("muted")) session.setMute(volume.getBoolean("muted"))
                    ""
                }
                "SEER" -> withTimeoutOrNull(10_000) {
                    suspendCancellableCoroutine { c -> session.sendMessage(SPACE, order.getJSONObject("message").toString()).setResultCallback { r -> c.resume(if (r.isSuccess) "" else CastStatusCodes.getStatusCodeString(r.statusCode)) } }
                } ?: "The TV did not answer"
                else -> "Unknown order $type"
            }
        } catch (e: IOException) {
            e.message ?: "Not connected"
        } catch (e: IllegalStateException) {
            e.message ?: "Not connected"
        }.also { read() }
    }

    /** Waits for what the TV says to it. */
    private suspend fun result(asked: PendingResult<RemoteMediaClient.MediaChannelResult>): String = withTimeoutOrNull(30_000) {
        suspendCancellableCoroutine { c -> asked.setResultCallback { r -> c.resume(if (r.status.isSuccess) "" else CastStatusCodes.getStatusCodeString(r.status.statusCode)) } }
    } ?: "The TV did not answer"

    private fun styleOf(j: JSONObject) = TextTrackStyle().apply {
        if (j.has("fontScale")) fontScale = j.getDouble("fontScale").toFloat()
        colour(j, "foregroundColor")?.let { foregroundColor = it }
        colour(j, "backgroundColor")?.let { backgroundColor = it }
        colour(j, "edgeColor")?.let { edgeColor = it }
        colour(j, "windowColor")?.let { windowColor = it }
        if (j.has("fontFamily")) setFontFamily(j.getString("fontFamily"))
        listOf("NONE", "OUTLINE", "DROP_SHADOW", "RAISED", "DEPRESSED").indexOf(j.optString("edgeType")).takeIf { it >= 0 }?.let { edgeType = it }
        listOf("SANS_SERIF", "MONOSPACED_SANS_SERIF", "SERIF", "MONOSPACED_SERIF", "CASUAL", "CURSIVE", "SMALL_CAPITALS").indexOf(j.optString("fontGenericFamily")).takeIf { it >= 0 }?.let { fontGenericFamily = it }
        listOf("NORMAL", "BOLD", "ITALIC", "BOLD_ITALIC").indexOf(j.optString("fontStyle")).takeIf { it >= 0 }?.let { fontStyle = it }
        listOf("NONE", "NORMAL", "ROUNDED_CORNERS").indexOf(j.optString("windowType")).takeIf { it >= 0 }?.let { windowType = it }
    }

    /** "#RRGGBBAA", where Android has the transparency first. */
    private fun colour(j: JSONObject, name: String): Int? = j.optString(name).takeIf { it.length == 9 }?.let { runCatching { Color.parseColor("#${it.takeLast(2)}${it.substring(1, 7)}") }.getOrNull() }
}
