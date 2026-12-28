package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

private val w = Strings.Upgrades

/** A title of which files aren't as good as its quality asks for. [on] says that better versions may replace them. */
@Serializable
data class Upgradable(
    val id: Long = 0,
    val type: String = MOVIE,
    val title: String = "",
    val year: Int = 0,
    val posterPath: String = "",
    val on: Boolean = false,
    val resolution: String = "",
    val source: String = "",
    val episodes: Int = 0,
    val wantResolution: String = "",
    val wantSource: String = "",
)

/** The titles to upgrade from now on, and those to leave alone. */
@Serializable
data class ChangeUpgrades(val on: List<Long> = emptyList(), val off: List<Long> = emptyList())

private fun quality(resolution: String, source: String) = listOf(qualityName(resolution), sourceName(source)).filter { it.isNotEmpty() }.joinToString(" ")

/** What it has, and what seer looks for. */
val Upgradable.line: String
    get() = quality(wantResolution, wantSource).let { if (type == SERIES) w.seriesLine(Count.episodes(episodes), it) else w.movieLine(quality(resolution, source), it) }
