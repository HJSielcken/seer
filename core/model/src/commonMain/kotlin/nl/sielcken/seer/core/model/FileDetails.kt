package nl.sielcken.seer.core.model

import kotlin.math.roundToInt
import kotlin.math.roundToLong
import kotlinx.serialization.Serializable

@Serializable
data class VideoTrack(
    val codec: String = "",
    val profile: String = "",
    val width: Int = 0,
    val height: Int = 0,
    val range: String = "",
    val bitDepth: Int = 0,
    val frameRate: Double = 0.0,
    val bitRate: Long = 0,
)

@Serializable
data class SoundTrack(
    val language: String = "",
    val title: String = "",
    val codec: String = "",
    val channels: String = "",
    val sampleRate: Int = 0,
    val bitRate: Long = 0,
    val default: Boolean = false,
)

@Serializable
data class SubtitleTrack(
    val language: String = "",
    val title: String = "",
    val codec: String = "",
    val default: Boolean = false,
    val forced: Boolean = false,
    val hi: Boolean = false,
    val external: Boolean = false,
    val picture: Boolean = false,
)

/** `/api/files/{id}/details`: what is in a video file, as Jellyfin read it. Unknown is 0 or empty. */
@Serializable
data class FileDetails(
    val id: Long = 0,
    val path: String = "",
    val size: Long = 0,
    val release: String = "",
    val addedAt: String = "",
    /** Why there is nothing about the tracks, as a sentence. */
    val problem: String = "",
    val container: String = "",
    val duration: Double = 0.0,
    val bitRate: Long = 0,
    val video: List<VideoTrack> = emptyList(),
    val audio: List<SoundTrack> = emptyList(),
    val subtitles: List<SubtitleTrack> = emptyList(),
)

private val w = Strings.FileDetails
private fun commas(vararg parts: String) = parts.filter { it.isNotEmpty() }.joinToString(", ")

/** Bits per second as "8.2 Mb/s", or nothing when unknown. */
fun bitRate(bits: Long): String = if (bits <= 0) "" else if (bits < 1_000_000) "${(bits / 1000.0).roundToInt()} kb/s" else "${fixed(bits / 1e6, 1)} Mb/s"

/** Seconds as "2 h 50 min". */
fun playTime(seconds: Double): String {
    if (seconds <= 0) return ""
    val m = (seconds / 60).roundToInt()
    return if (m == 0) "${seconds.roundToInt()} s"
    else listOf(if (m >= 60) "${m / 60} h" else "", if (m % 60 > 0) "${m % 60} min" else "").filter { it.isNotEmpty() }.joinToString(" ")
}

/** 23.976 stays so, 25.0 is "25". */
private fun rate(value: Double): String {
    val thousands = (value * 1000).roundToLong()
    return "${thousands / 1000}.${(thousands % 1000).toString().padStart(3, '0')}".trimEnd('0').trimEnd('.')
}

val VideoTrack.facts: List<Pair<String, String>>
    get() = listOf(
        w.codec to listOf(codec, profile).filter { it.isNotEmpty() }.joinToString(" "),
        w.pictureSize to if (width > 0) "$width × $height" else "",
        w.colours to commas(range, if (bitDepth > 0) w.bits(bitDepth) else ""),
        w.frameRate to if (frameRate > 0) w.perSecond(rate(frameRate)) else "",
        w.bitRate to bitRate(bitRate),
    )

val SoundTrack.line: String get() = commas(codec, channels, bitRate(bitRate), if (default) w.default else "")
val SubtitleTrack.line: String
    get() = commas(
        if (picture) w.pictures(codec) else codec, if (forced) w.forced else "", if (hi) w.hi else "", if (external) w.external else "", if (default) w.default else "",
    )

fun FileDetails.facts(format: Format): List<Pair<String, String>> = listOf(
    w.container to container.substringBefore(',').uppercase(),
    w.size to bytes(size),
    w.length to playTime(duration),
    w.totalBitRate to bitRate(bitRate),
    w.added to format.dateTime(addedAt),
    w.release to release,
    w.location to path,
)
