package nl.sielcken.seer.ui

import kotlinx.coroutines.launch
import androidx.compose.foundation.layout.only
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.isActive
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TV
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.on
import nl.sielcken.seer.core.model.with

/** A TV the phone found itself. */
data class NearbyTV(val id: String, val name: String, val model: String, val host: String = "")

/** What a TV says of itself, as seer wants to hear it. Times are in seconds, the volume is 0 to 1. */
@Serializable
data class TVStatus(val player: String = "IDLE", val ended: String = "", val position: Double = 0.0, val content: String = "", val volume: Double = 0.0, val muted: Boolean = false)

/** The phone's connection with one TV. */
interface TVLink {
    val tv: NearbyTV

    /** The address of the TV in its network. */
    val host: String
    val status: StateFlow<TVStatus>
    val over: StateFlow<Boolean>

    /** The ID of the player that runs on the TV. */
    val player: String get() = ""

    /** What seer's own player on the TV says to seer. */
    val said: Flow<JsonObject> get() = emptyFlow()

    /** Does what seer asks, a message of Google Cast's media channel. Answers what went wrong, or nothing. */
    suspend fun send(message: JsonObject): String
}

/** Finding TVs, and connecting with one. A phone without Google's services finds none. */
interface TVFinder {
    val nearby: State<List<NearbyTV>>

    /** The ID of seer's own player for the TV, as Google knows it. Empty is Google's player. */
    var player: String

    /** The connection there is: made by [connect], or still there from before the app was closed. */
    val link: StateFlow<TVLink?>

    /** Looks only while somebody can see the list. */
    fun look(on: Boolean)
    suspend fun connect(id: String): TVLink?
    fun disconnect()
}

internal const val OWN = "own:"

/** The ID of an LG TV with seer's app that seer knows no Google Cast of. */
private const val LG = "lg-"

/** What somebody can play on: the server's TVs, and those only the phone finds. When both find one the server casts, as that goes on without the app. A TV is
 * in the list once: an LG TV with seer's app is a Chromecast too, and only the phone may know what that is called. */
internal fun CastState.with(nearby: List<NearbyTV>): List<TV> {
    fun same(tv: TV, near: NearbyTV) = tv.id.replace("-", "") == near.id.replace("-", "") || tv.name.equals(near.name, ignoreCase = true) || tv.host.isNotEmpty() && tv.host == near.host
    val named = devices.map { tv -> nearby.takeIf { tv.id.startsWith(LG) }?.find { same(tv, it) }?.let { tv.copy(name = it.name, model = tv.model.ifEmpty { it.model }) } ?: tv }
    return named + nearby.filterNot { near -> devices.any { same(it, near) } }.map { TV(OWN + it.id, it.name, it.model, it.host) }
}

/**
 * Casting from the phone itself. seer decides what happens, as with a TV it reaches on its own; the phone only passes
 * its orders to the TV and says how the TV is doing. So the bar and the remote are the same for both.
 */
class OwnCasting(private val app: App) {
    private var running: Job? = null
    private val finder get() = app.platform.tvs

    /** Starts a title on a TV: [wish] is what `/api/cast` takes, without the TV. */
    suspend fun start(tv: String, wish: JsonObject) {
        if (!tv.startsWith(OWN)) { app.client.post("/cast", JsonObject(wish + ("device" to JsonPrimitive(tv)))); return }
        val link = finder.connect(tv.removePrefix(OWN)) ?: throw ApiError(0, Strings.Play.noConnection)
        val answer = app.client.post("/cast/links", JsonObject(wish + buildJsonObject { put("name", link.tv.name); put("model", link.tv.model); put("host", link.host); put("address", app.client.base); put("app", link.player) }))
        val key = answer.jsonObject["key"]?.jsonPrimitive?.contentOrNull ?: return
        app.platform.write(KEY, key)
        follow(link, key)
    }

    /** Goes on with a TV from before the app was closed. */
    fun resume(link: TVLink) {
        val key = app.platform.read(KEY) ?: return
        if (running?.isActive != true) follow(link, key)
    }

    private fun follow(link: TVLink, key: String) {
        running?.cancel()
        running = app.scope.launch {
            val telling = launch { tell(link, key) }
            try { orders(link, key) } finally { telling.cancel() }
            app.platform.write(KEY, null)
            app.client.changed()
        }
    }

    /** Waits for seer's orders until it is over. */
    private suspend fun orders(link: TVLink, key: String) {
        var after = 0L
        while (!link.over.value) {
            try {
                val list = app.client.get<Orders>("/cast/links/$key?after=$after").orders
                list.forEach { order ->
                    val error = if (order.message["type"]?.jsonPrimitive?.contentOrNull == "STOP") { finder.disconnect(); "" } else link.send(order.message)
                    after = order.id
                    app.client.quiet("POST", "/cast/links/$key", buildJsonObject { put("done", order.id); put("error", error); put("status", SeerJson.encodeToJsonElement(link.status.value)) })
                }
                if (list.isNotEmpty()) app.client.changed()
            } catch (e: ApiError) {
                if (e.status == 404) return // over; the TV is somebody else's now
                delay(3000)
            } catch (e: CancellationException) { throw e } catch (e: Exception) { delay(3000) }
        }
    }

    /** Says how the TV is doing at every change, and every few seconds. */
    private suspend fun tell(link: TVLink, key: String) = coroutineScope {
        // Nothing that goes wrong here may end the app, also not in writing the message.
        suspend fun say(body: () -> JsonObject) { try { app.client.quiet("POST", "/cast/links/$key", body()) } catch (e: CancellationException) { throw e } catch (e: Exception) { /* the next time */ } }
        suspend fun status() = say { buildJsonObject { put("status", SeerJson.encodeToJsonElement(link.status.value)) } }
        launch { while (true) { delay(BEAT); status() } }
        launch { link.over.first { it }; say { buildJsonObject { put("gone", true) } } }
        launch { link.said.collect { m -> say { buildJsonObject { put("said", m) } } } }
        // The place moves all the time, which is no news.
        launch { link.status.map { it.copy(position = 0.0) }.distinctUntilChanged().drop(1).collect { status() } }
        Unit
    }

    @Serializable
    private data class Orders(val orders: List<Order> = emptyList())

    @Serializable
    private data class Order(val id: Long, val message: JsonObject)

    private companion object {
        const val KEY = "castKey"

        /** While the TV loads, nothing asks for orders, and seer thinks the app is gone after 8 seconds of silence (`awayAfter`). */
        const val BEAT = 4_000L
    }
}
