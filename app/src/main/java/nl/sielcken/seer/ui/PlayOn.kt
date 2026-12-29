package nl.sielcken.seer.ui

import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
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

/** Where Play plays: on this phone, or on the TV, phone or browser somebody chose with the button at the top right of Home. The same as `web/src/play-on.jsx`. */
class ChosenPlayer(private val app: App) {
    private var kept by mutableStateOf(read())

    /** What Play goes to, or null for this phone. */
    val tv: ChosenTV? get() = kept?.takeIf { app.can(if (it.screen != null) Permission.WATCH else Permission.CAST) }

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
    val screen = to?.screen
    if (screen != null) { player.choose(TV(to.id, to.name)); mover.send(screen, to.name, mediaId, season, episode, at) }
    else if (to != null) launch {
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
    val state = tvs()
    val devices = state.devices
    val chosen = player.tv
    val there = chosen?.among(devices)
    val screens = screens()
    // While the TV of this phone plays, the list has that go on somewhere else.
    val on = there?.let { tv -> state.casts.find { it.device.id == tv.id && it.error.isEmpty() }?.play }
    if (on != null) {
        SheetFrame(sheet, w.devices, listOf(on.title, on.line).filter { it.isNotEmpty() }.joinToString(" ")) {
            Devices(PlaysAt(tv = there.id), onPick = sheet::close)
            Disconnect(sheet::close)
        }
        return@show
    }
    val options = buildList {
        if (can(Permission.WATCH)) add(Triple("", w.thisDevice, w.android as String?))
        // One that isn't in the list now is still what Play goes to.
        if (chosen != null && there == null && screens.none { it.id == chosen.screen }) add(Triple(chosen.id, chosen.name, null))
        devices.forEach { add(Triple(it.id, it.name, state.about(it))) }
        screens.forEach { add(Triple(ChosenTV.SCREEN + it.id, it.name, it.about)) }
    }
    SheetFrame(sheet, w.choosePlayer) {
        Choices(options, (there?.id ?: chosen?.id).orEmpty()) { id ->
            val to = devices.find { it.id == id } ?: screens.find { ChosenTV.SCREEN + it.id == id }?.let { TV(id, it.name) } ?: chosen?.takeIf { it.id == id }?.let { TV(it.id, it.name) }
            sheet.close()
            player.choose(to)
            if (to != null && then != null) then()
            else if (to != null && state.casts.any { it.device.id == to.id }) remote(to.id)
            else toast(if (to != null) w.playsOnTV(to.name) else w.playsHere)
        }
        if (can(Permission.CAST) && !state.off && devices.isEmpty() && screens.isEmpty()) Txt(w.noTV, color = colours.muted)
        OpenThere()
    }
}

/** Whether somebody may play on a TV. It doesn't look for one: a button that comes and goes with the TV seems broken while the TV is off. */
@Composable
fun canCast(): Boolean = LocalApp.current.can(Permission.CAST) && !tvs().off

/** Whether there is something to choose: also phones and browsers. */
@Composable
private fun canChoose(): Boolean = canCast() || LocalApp.current.can(Permission.WATCH)

/** The button of the menu that asks where to play. [open] comes before the question. */
@Composable
fun PlayerRow(modifier: Modifier = Modifier, open: () -> Unit) {
    val app = LocalApp.current
    if (!canChoose()) return
    val tv = app.player.tv
    Row(
        modifier.fillMaxWidth().heightIn(min = Size.c3).clip(rounded).border(1.dp, colours.sideLine, rounded).tap { open(); app.choosePlayer() }.padding(horizontal = 12.dp),
        Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
    ) {
        Icon(if (tv != null) "casting" else "cast", 20.dp)
        Strong(label(tv), Modifier.weight(1f, false), lines = 1)
    }
}

private fun label(tv: ChosenTV?) = if (tv != null) w.connectedTo(tv.name) else w.choosePlayer

/** At the top right of Home, filled while Play goes to a TV. The icon itself ends where the page does. */
@Composable
fun PlayerBtn() {
    val app = LocalApp.current
    if (!canChoose()) return
    val tv = app.player.tv
    IconBtn(if (tv != null) "casting" else "cast", label(tv), Modifier.offset(x = 10.dp), Kind.PLAIN, 28.dp) { app.choosePlayer() }
}
