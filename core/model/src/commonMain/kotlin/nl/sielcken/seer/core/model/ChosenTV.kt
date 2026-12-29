package nl.sielcken.seer.core.model

import kotlin.time.Instant
import kotlinx.serialization.Serializable

/**
 * The TV that Play goes to, or a phone or browser that has seer open, chosen [at] a moment in milliseconds. Somebody who comes back the next day shouldn't start
 * something on the TV by accident, so it is forgotten [HOURS] after it was chosen or used. The web app's side is
 * `web/src/play-on.jsx`.
 */
@Serializable
data class ChosenTV(val id: String, val name: String, val at: Long) {
    fun isFresh(now: Instant) = now.toEpochMilliseconds() - at < HOURS * 3_600_000L

    /** The id of the phone or browser in the list of [OpenScreen]s, or null for a TV. */
    val screen get() = if (id.startsWith(SCREEN)) id.removePrefix(SCREEN) else null

    /** This TV among [devices]. It can have another id by now: one that only the phone finds has one of seer's for as long as it plays. */
    fun among(devices: List<TV>) = if (screen != null) null else devices.find { it.id == id } ?: devices.find { it.name.equals(name, ignoreCase = true) }

    companion object { 
        const val HOURS = 6
        const val SCREEN = "screen:"
    }
}
