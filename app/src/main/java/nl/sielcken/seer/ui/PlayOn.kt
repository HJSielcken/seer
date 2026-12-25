package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.ChosenTV
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.TV
import nl.sielcken.seer.core.model.watchRoute

private val w = Strings.Play

/** Where Play plays: on this phone, or on the TV somebody chose with the button at the top right of a page. The same as `web/src/play-on.jsx`. */
class ChosenPlayer(private val app: App) {
    private var kept by mutableStateOf(read())

    /** The TV that Play goes to, or null for this phone. */
    val tv: ChosenTV? get() = kept.takeIf { app.can(Permission.CAST) }

    private fun read() = app.platform.read(KEY)?.let { runCatching { SeerJson.decodeFromString<ChosenTV>(it) }.getOrNull() }?.takeIf { it.isFresh(app.format.now()) }

    /** Forgets a TV of too long ago. Only when somebody comes back to the app, so the button always shows what Play does. */
    fun refresh() { kept = read() }

    fun choose(to: TV?) {
        kept = to?.let { ChosenTV(it.id, it.name, app.format.now().toEpochMilliseconds()) }
        app.platform.write(KEY, kept?.let { SeerJson.encodeToString(it) })
    }

    private companion object { const val KEY = "player" }
}

/** Starts a movie or an episode on the chosen player: where you left off, or [at] a number of seconds. Who may only play on a TV chooses one first. */
fun App.play(mediaId: Long, season: Int, episode: Int, at: Double? = null) {
    val to = player.tv
    if (to != null) launch {
        castTo(TV(to.id, to.name)) {
            put("mediaId", mediaId); put("season", season); put("episode", episode)
            if (at != null) put("position", at)
            remembered(Remembered.SOUND)?.let { put("audioLang", it) }
            remembered(Remembered.SUBTITLES)?.let { put("subtitleLang", it) }
            remembered(Remembered.QUALITY)?.let { put("quality", it) }
        }
    }
    else if (can(Permission.WATCH)) go(watchRoute(mediaId, season, episode, at))
    else choosePlayer { play(mediaId, season, episode, at) }
}

/** Plays something on a TV, which Play goes to from then on. [wish] is what `/api/cast` takes, without the TV. */
internal suspend fun App.castTo(to: TV, wish: JsonObjectBuilder.() -> Unit) {
    val devices = client.get<CastState>("/cast").with(platform.tvs.nearby.value)
    val now = ChosenTV(to.id, to.name, 0).among(devices) ?: to
    casting.start(now.id, JsonObject(buildJsonObject(wish)))
    player.choose(TV(to.id, now.name))
    toast(w.playingOn(now.name))
}

/** Asks where to play. [then] runs once a TV is chosen. */
fun App.choosePlayer(then: (() -> Unit)? = null) = show { sheet ->
    val devices = tvs().devices
    val chosen = player.tv
    val there = chosen?.among(devices)
    val options = buildList {
        if (can(Permission.WATCH)) add(Triple("", w.thisDevice, null as String?))
        // One that isn't in the list now is still what Play goes to.
        if (chosen != null && there == null) add(Triple(chosen.id, chosen.name, null))
        devices.forEach { add(Triple(it.id, it.name, it.model)) }
    }
    SheetFrame(sheet, w.playOn) {
        Choices(options, (there?.id ?: chosen?.id).orEmpty()) { id ->
            val to = devices.find { it.id == id } ?: chosen?.takeIf { it.id == id }?.let { TV(it.id, it.name) }
            sheet.close()
            player.choose(to)
            if (to != null && then != null) then() else toast(if (to != null) w.playsOnTV(to.name) else w.playsHere)
        }
        if (devices.isEmpty()) Txt(w.noTV, color = colours.muted)
    }
}

/** Whether there can be a TV to play on. */
@Composable
fun canCast(): Boolean {
    val app = LocalApp.current
    return app.can(Permission.CAST) && (tvs().devices.isNotEmpty() || app.player.tv != null)
}

/**
 * At the top right of the pages you play from, filled while Play goes to a TV. It is [big] on Home, where it stands alone
 * in the corner, and only has a border on a picture ([banner]). Without one the icon itself ends where the page does.
 */
@Composable
fun PlayerBtn(big: Boolean = false, banner: Boolean = false) {
    val app = LocalApp.current
    if (!canCast()) return
    val tv = app.player.tv
    val place = if (banner) Modifier.background(colours.ground, rounded) else Modifier.offset(x = if (big) 10.dp else 12.dp)
    BtnBox(place.width(44.dp), if (banner) Kind.EDGE else Kind.PLAIN, padding = 0.dp, label = if (tv != null) w.playsOnTV(tv.name) else w.choosePlayer, onTap = { app.choosePlayer() }) {
        Icon(if (tv != null) "casting" else "cast", if (big) 28.dp else 24.dp)
    }
}
