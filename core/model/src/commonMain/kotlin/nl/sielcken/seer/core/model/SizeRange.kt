package nl.sielcken.seer.core.model

import kotlin.math.abs

/**
 * The smallest and biggest size of a download, in MB per hour, as two handles on one line. A handle stands on a place:
 * a number in [stops], which are closer together for small sizes. The first place is no minimum and the one after the
 * last stop is no maximum. The settings keep 0 for both. The web app's copy is web/src/size-range.js.
 */
object SizeRange {
    val stops = listOf(
        0, 50, 100, 150, 200, 250, 300, 400, 500, 750, 1000, 1250, 1500, 2000, 2500, 3000, 4000, 5000, 6000, 7000, 8000, 10000, 12000, 15000, 20000, 25000, 30000, 40000, 50000, 60000, 80000,
    )
    val last = stops.size

    /** Where the handle of [mb] stands. A size between two stops stands on the nearest, and is kept until it is moved. */
    fun place(mb: Double, most: Boolean): Int = when {
        mb <= 0 -> if (most) last else 0
        else -> (1 until last).minBy { abs(stops[it] - mb) }
    }

    fun size(place: Int): Int = stops.getOrElse(place) { 0 }

    /** Where a handle may go: the two never pass or touch. [other] is the place of the other one. */
    fun limit(place: Int, other: Int, most: Boolean): Int = if (most) place.coerceIn(minOf(other + 1, last), last) else place.coerceIn(0, maxOf(other - 1, 0))

    /** "0.25 GB to 25 GB", or null without a limit. */
    fun text(min: Double, max: Double, digits: Int = 1): String? = when {
        min > 0 && max > 0 -> Strings.Form.sizeBetween(gigabytes(min, digits), gigabytes(max, digits))
        min > 0 -> Strings.Form.sizeFrom(gigabytes(min, digits))
        max > 0 -> Strings.Form.sizeUpTo(gigabytes(max, digits))
        else -> null
    }
}
