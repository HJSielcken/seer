package nl.sielcken.seer.core.model

import kotlin.math.abs
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

private val w = Strings.Play

// ------------------------------------------------------------ where you are

/** Where somebody is in a movie or an episode. */
@Serializable
data class WatchProgress(val season: Int = 0, val episode: Int = 0, val position: Double = 0.0, val duration: Double = 0.0, val played: Boolean = false) {
    /** Starting something you saw again makes it unseen until you finish it. */
    val isSeen get() = played && position == 0.0
    val part get() = if (duration > 0) position / duration else 0.0
    val left get() = timeLeft(position, duration)
}

/** `/api/play/info/{id}`: what of a title can be played, and with what to go on. */
@Serializable
data class PlayInfo(val items: List<WatchProgress> = emptyList(), val next: WatchProgress? = null, val own: Boolean = false) {
    fun of(e: Episode) = items.find { it.season == e.season && it.episode == e.episode }
    val allSeen get() = items.isNotEmpty() && items.all { it.isSeen }

    /** How many of these episodes you saw, or nothing. */
    fun watched(episodes: List<Episode>): String {
        val n = episodes.count { of(it)?.isSeen == true }
        return if (n == 0) "" else if (n == episodes.size) w.allSeen else w.someSeen(n)
    }
}

/** What to go on with, on Home. */
@Serializable
data class Continuing(
    val mediaId: Long, val type: String, val season: Int = 0, val episode: Int = 0, val title: String = "", val line: String = "",
    val poster: String = "", val backdrop: String = "", val position: Double = 0.0, val duration: Double = 0.0,
    val tmdbId: Long = 0,
    /** It is a torrent that you stream. [stream] is the release to go on with, or empty when you have to choose one. */
    val streamed: Boolean = false, val stream: String = "",
) {
    /** The page of the title. */
    val route get() = if (mediaId > 0) "/media/$mediaId" else "/tmdb/$type/$tmdbId"
    val part get() = if (duration > 0) position / duration else 0.0
    val about get() = listOf(line, if (position > 0) timeLeft(position, duration) else if (type == MOVIE) "" else w.nextEpisode).filter { it.isNotEmpty() }.joinToString(", ")
}

/** "1 h 12 min left". */
fun timeLeft(position: Double, duration: Double): String {
    val m = max(1, ((duration - position) / 60).roundToInt())
    return w.left(if (m < 60) Strings.Time.minutes(m) else if (m % 60 == 0) w.hoursOnly(m / 60) else Strings.Time.hours(m / 60, m % 60))
}

/** "1:02:03", or "2:03" within the first hour. */
fun clock(seconds: Double): String {
    val s = max(0.0, floor(seconds)).toInt()
    fun two(n: Int) = n.toString().padStart(2, '0')
    return if (s >= 3600) "${s / 3600}:${two(s % 3600 / 60)}:${two(s % 60)}" else "${s / 60}:${two(s % 60)}"
}

/** The page of the player: the same address as in the web app. [move] is what brings the video from another device, see [Moving]. */
fun watchRoute(mediaId: Long, season: Int, episode: Int, at: Double? = null, move: String? = null) =
    "/watch/$mediaId/$season/$episode" + if (move != null) "?move=$move" else if (at == null) "" else "?at=${at.toInt()}"

// ------------------------------------------------------------ a playback

/** What a screen can play. */
@Serializable
data class PlayDevice(
    val name: String, val containers: List<String>, val video: List<String>, val audio: List<String>, val hdr: Boolean = false, val dolbyVision: Boolean = false, val maxHeight: Int = 0, val channels: Int = 0,
    /** The picture of a stream has to be converted, as it could not be shown. */
    val redraw: Boolean = false,
)

@Serializable
data class PlayWish(
    val mediaId: Long, val season: Int, val episode: Int, val device: PlayDevice, val audio: Int? = null, val subtitle: Int? = null, val audioLang: String? = null, val subtitleLang: String? = null,
    val quality: String? = null, val position: Double? = null, val paused: Boolean = false, val app: Boolean = true,
    /** The [Moving] that brings it here from another device. */
    val move: String? = null,
    /** The playback this one takes the place of, as with another quality. */
    val instead: String? = null,
    /** How seer knows this phone among the others, which can steer it. */
    val here: String? = null,
    /** A torrent that comes in, in place of something of the library. */
    val stream: String? = null,
)

@Serializable
data class PlayTrack(
    val index: Int, val name: String = "", val lang: String = "", val forced: Boolean = false, val image: Boolean = false, val url: String = "", val delay: Double = 0.0,
    /** What a subtitle is called among those of the file, see [SubtitleItem]. */
    val key: String = "",
    /** Whether what is for the hearing-impaired can be taken out ("in", or "maybe" when nobody read it yet) or put back ("out"). */
    val tags: String = "",
    /** What the server calls a file beside the video, better than Jellyfin's name. */
    @SerialName("label") val given: String = "",
    /** Where a subtitle comes from, as in [SubtitleItem]. */
    val source: String = "",
    /** It is in a torrent that comes in, so there is more of it later: read it again now and then. */
    val live: Boolean = false,
) {
    /** The language, and what the file calls it when that says more. */
    val label: String get() {
        if (given.isNotEmpty()) return given
        val language = if (lang.isEmpty()) "" else languageName(lang)
        return if (language.isNotEmpty() && !name.lowercase().contains(language.lowercase())) "$language, $name" else name
    }

    /** Tells subtitles in the same language apart. Of a track in the video nobody knows whether it is for the hearing-impaired without reading it all. */
    val hint: String get() = if (image) w.image else listOf(subtitleSource(source), if (tags == "in" && source.isNotEmpty() && source != "embedded") w.hearing else "").filter { it.isNotEmpty() }.joinToString(", ")
}

/** The subtitles of a playback after one was added or changed, and which of them to show. */
@Serializable
data class PlaySubtitles(val subtitle: Int = -1, val subtitles: List<PlayTrack> = emptyList())

@Serializable
data class PlayNext(val season: Int = 0, val episode: Int = 0, val title: String = "")

/** The black bars in the video itself, in percent of its height. */
@Serializable
data class Bars(val top: Double = 0.0, val bottom: Double = 0.0)

@Serializable
data class MediaFormat(val container: String = "", val video: String = "", val audio: String = "", val bitrate: Long = 0)

@Serializable
data class PlayReason(val code: String = "", val text: String = "")

@Serializable
data class PlayDetails(val file: MediaFormat = MediaFormat(), val sent: MediaFormat = MediaFormat(), val reasons: List<PlayReason> = emptyList())

/** The intro, a recap or the credits. [last] are credits with nothing after them. */
@Serializable
data class PlaySkip(val type: String = "", val start: Double = 0.0, val end: Double = 0.0, val last: Boolean = false) {
    val label get() = when (type) { "intro" -> w.skipIntro; "recap" -> w.skipRecap; else -> w.skipCredits }
}

@Serializable
data class Playback(
    val id: String = "", val mediaId: Long = 0, val season: Int = 0, val episode: Int = 0, val title: String = "", val line: String = "", val poster: String = "", val on: String = "", val url: String = "", val type: String = "",
    val direct: Boolean = false, val converts: String = "", val width: Int = 0, val height: Int = 0, val resolution: String = "", val hdr: Boolean = false, val duration: Double = 0.0, val position: Double = 0.0,
    val audio: Int = -1, val audioTracks: List<PlayTrack> = emptyList(), val subtitle: Int = -1, val subtitles: List<PlayTrack> = emptyList(), val quality: String = "original", val qualities: List<String> = emptyList(),
    val next: PlayNext? = null, val details: PlayDetails = PlayDetails(), val bars: Bars = Bars(), val style: SubtitleLook = SubtitleLook(), val skips: List<PlaySkip> = emptyList(),
    /** The torrent that comes in, when it is one and not a file of the library. */
    val stream: String = "",
    /** What a stream is of, which may not be in the library. */
    val titleType: String = "", val tmdbId: Long = 0,
    /** seer's own number of the file, or 0 when it doesn't have it. */
    val file: Long = 0,
) {
    val name get() = "$title $line".trim()

    /** The page of what plays: that of the library, or the one of Search for a stream of something the library lacks. The web app's is `titlePage`. */
    val route get() = if (mediaId > 0) "/media/$mediaId" else if (tmdbId > 0) "/tmdb/$titleType/$tmdbId" else ""

    /** What happens to the video on its way. */
    val howSent: String get() {
        val from = listOf(resolution, if (hdr) "HDR" else "").filter { it.isNotEmpty() }.joinToString(" ")
        val device = on.ifEmpty { w.thisScreen }
        return when (converts) {
            "" -> w.asItIs(from)
            "container" -> w.repackaged(device, from)
            "sound" -> w.soundConverted(from)
            else -> w.converted(device, from)
        }
    }

    /** What is in the file and, where that differs, what is sent; with why. Each has a name, what is in the file and what it becomes. */
    val detailRows: List<Triple<String, String, String>> get() {
        val (file, sent) = details
        fun both(name: String, a: String, b: String) = Triple(name, a, if (a == b) "" else b)
        return listOf(
            Triple(w.why, details.reasons.map { it.text }.distinct().joinToString("\n") { "$it." }, ""),
            both(w.picture, file.video, sent.video), both(w.sound, file.audio, sent.audio), both(w.file, file.container, sent.container),
            both(w.bitRate, bitRate(file.bitrate), bitRate(sent.bitrate)),
        ).filter { it.second.isNotEmpty() }
    }

    val subtitleChoices: List<Triple<Int, String, String?>> get() = listOf(Triple(-1, w.off, null)) + subtitles.map { Triple(it.index, it.label, it.hint) }
    val soundChoices get() = audioTracks.map { Triple(it.index, it.label, null as String?) }
    val qualityChoices get() = qualities.map { Triple(it, playQuality(it), if (it == "original") w.originalHint else null) }

    /** What can be skipped at [position]. The last credits only make way for a next episode. */
    fun skipAt(position: Double) = skips.find { position >= it.start && position < it.end - 1 && (!it.last || next != null) }

    /** How many seconds later the text of [track] comes, or earlier when it is below zero. */
    fun delayOf(track: Int) = subtitles.find { it.index == track }?.delay ?: 0.0
    fun withDelay(track: Int, delay: Double) = copy(subtitles = subtitles.map { if (it.index == track) it.copy(delay = delay) else it })

    /** Whether [track] is one of the texts that seer's own players draw, with the size and the place you chose. */
    fun isText(track: Int) = track >= 0 && subtitles.find { it.index == track }?.image == false
}

fun playQuality(key: String) = when (key) { "1080p" -> w.q1080; "720p" -> w.q720; "480p" -> w.q480; else -> w.original }

// ------------------------------------------------------------ subtitles

/** How big subtitles are and how far from the bottom of the picture, in percent, and what the letters look like. */
@Serializable
data class SubtitleLook(
    val size: Int = 100, val position: Int = 6,
    // The names of a choice of SubtitleOption. One that this app doesn't know is drawn as usual.
    val font: String = SubtitleFont.STANDARD.key, val colour: String = SubtitleInk.WHITE.key, val outline: String = SubtitleOutline.NORMAL.key,
    val shadow: String = SubtitleShadow.SOFT.key, val background: String = SubtitleBackground.NONE.key,
) {
    fun bigger() = copy(size = minOf(300, size + 10))
    fun smaller() = copy(size = maxOf(50, size - 10))
    fun higher() = copy(position = minOf(90, position + 2))
    fun lower() = copy(position = maxOf(0, position - 2))

    /** Has the text start this far from the bottom of the screen, for dragging it. */
    fun at(place: Double, bars: Bars) = copy(position = ((place - bars.bottom) / (100 - bars.top - bars.bottom) * 100).roundToInt().coerceIn(0, 90))

    /**
     * How far the bottom of a text of this [height] is from the bottom of the screen, everything in percent of the
     * screen. The position is a part of the picture, and the text stays inside it. The server does the same for a TV
     * (`Style.place`).
     */
    fun place(height: Double, bars: Bars): Double {
        val gap = 1.0
        val top = 100 - bars.top
        var at = bars.bottom + position * (top - bars.bottom) / 100
        if (bars.bottom > gap) at = max(at, bars.bottom + gap)
        if (at + height > top) at = top - height - if (bars.top > gap) gap else 0.0
        return max(at, 0.0)
    }
}

/**
 * A delay is in seconds and belongs to one subtitle of one file. Below zero the text comes earlier. The server keeps to
 * the same steps (`cleanDelay` in internal/play).
 */
const val DELAY_STEP = .1
private const val DELAY_MOST = 60.0

fun moreDelay(delay: Double) = cleanDelay(delay + DELAY_STEP)
fun lessDelay(delay: Double) = cleanDelay(delay - DELAY_STEP)
private fun cleanDelay(delay: Double) = ((delay * 10).roundToInt() / 10.0).coerceIn(-DELAY_MOST, DELAY_MOST) // .1 + .2 is a bit more than .3

/** "+0.3 s", or "0 s" for none. */
fun delayText(delay: Double): String {
    val sign = if (delay > 0) "+" else if (delay < 0) "\u2212" else ""
    return w.seconds(sign + abs(delay).toString().removeSuffix(".0"))
}

/**
 * The bars on a screen: around the video, which is fitted in it, and in the video itself. A video that has to [fill] the
 * screen loses what sticks out, bars first.
 */
fun screenBars(width: Double, height: Double, videoWidth: Int, videoHeight: Int, own: Bars, fill: Boolean = false): Bars {
    if (width <= 0 || height <= 0 || videoWidth <= 0) return Bars()
    val fitted = width * videoHeight / videoWidth / height
    val part = if (fill) maxOf(1.0, fitted) else minOf(1.0, fitted)
    val around = (1 - part) / 2 * 100
    return Bars(max(0.0, around + own.top * part), max(0.0, around + own.bottom * part))
}

/** How much of the height of the screen a swipe takes to go from dark to bright, or from silent to loud. */
const val SWIPE_PART = .7f

class VideoCue(val from: Double, val to: Double, val text: String)

/** The texts of a WebVTT file. */
fun readCues(vtt: String): List<VideoCue> = vtt.replace("\r\n", "\n").replace('\r', '\n').split("\n\n").mapNotNull { block ->
    val lines = block.split('\n')
    val at = lines.indexOfFirst { "-->" in it }
    val times = if (at < 0) null else cueTimes.find(lines[at])
    times?.let { VideoCue(cueSeconds(it.groupValues[1]), cueSeconds(it.groupValues[2]), lines.drop(at + 1).joinToString("\n")) }
}

private val cueTimes = Regex("""([\d:.]+)\s+-->\s+([\d:.]+)""")
private fun cueSeconds(t: String) = t.split(':').fold(0.0) { n, x -> n * 60 + (x.toDoubleOrNull() ?: 0.0) }

/** A piece of a cue, which only knows bold, italics and underline. */
class CuePart(val text: String, val bold: Boolean, val italic: Boolean, val underline: Boolean)

private val cueTag = Regex("<(/?)([a-zA-Z]*)[^>]*>")
private val entities = mapOf("&lt;" to "<", "&gt;" to ">", "&nbsp;" to "\u00a0", "&lrm;" to "", "&rlm;" to "", "&amp;" to "&")

fun cueParts(text: String): List<CuePart> {
    val open = mutableListOf<String>()
    val parts = mutableListOf<CuePart>()
    fun add(t: String) {
        if (t.isNotEmpty()) parts += CuePart(entities.entries.fold(t) { s, (from, to) -> s.replace(from, to) }, "b" in open, "i" in open, "u" in open)
    }
    var at = 0
    cueTag.findAll(text).forEach { m ->
        add(text.substring(at, m.range.first))
        at = m.range.last + 1
        val name = m.groupValues[2].lowercase()
        if (m.groupValues[1].isEmpty()) open += name else open.remove(name)
    }
    add(text.substring(at))
    return parts
}

/**
 * Looks for black bars in the video itself, from which of the 180 lines of a small picture of it are [bright]. One
 * picture can be dark, so it takes the least it saw in a number of pictures that aren't.
 */
class BarFinder {
    private var seen = 0
    private var top = LINES
    private var bottom = LINES

    fun look(bright: BooleanArray): Bars? {
        val a = bright.indexOfFirst { it }.let { if (it < 0) LINES / 2 else minOf(it, LINES / 2) }
        val b = bright.reversedArray().indexOfFirst { it }.let { if (it < 0) LINES / 2 else minOf(it, LINES / 2) }
        if (a + b > 110) return null // too dark to tell
        top = minOf(top, a)
        bottom = minOf(bottom, b)
        // A strip of a line or two is an uneven edge, not a bar.
        return if (++seen < 6) null else Bars(if (top > 4) top / 1.8 else 0.0, if (bottom > 4) bottom / 1.8 else 0.0)
    }

    companion object { const val LINES = 180 }
}

// ------------------------------------------------------------ on a TV

@Serializable
data class TV(
    val id: String, val name: String = "", val model: String = "",
    /** Its address in the network, by which a TV that the phone found too is known. */
    val host: String = "",
    val kind: String = "",
) {
    /** What stands under its name. */
    val about get() = deviceLine(DeviceKind.of(kind), model.takeIf { it != name }.orEmpty())
}

@Serializable
data class Cast(
    val device: TV, val state: String = "", val position: Double = 0.0, val volume: Double = 0.0, val muted: Boolean = false, val user: String = "", val error: String = "", val play: Playback? = null,
    /** seer's own player counts down to the next episode on the TV. */
    val counting: Boolean = false,
    /** The TV can't change its volume, as with an amplifier behind it. */
    val fixedVolume: Boolean = false,
    /** The TV asks whether seer may open its app there. */
    val allow: Boolean = false,
    /** Somebody started it on the TV itself, or it plays on a phone or browser. Only who is connected with that device sees it, see [CastState.steered]. */
    val byTV: Boolean = false,
) {
    val isReady get() = state != "loading" && error.isEmpty() && play != null
    val isPaused get() = state == "paused"
    val stateText get() = error.ifEmpty { when (state) { "loading" -> if (allow) w.allow(device.name) else w.starting(device.name); "buffering" -> w.loading(device.name); "paused" -> w.paused(device.name); else -> w.on(device.name) } }
}

/** `/api/cast`. [app] is the ID of seer's own player for the TV, or nothing for Google's. [off] is when the settings don't allow TVs. */
@Serializable
data class CastState(val devices: List<TV> = emptyList(), val casts: List<Cast> = emptyList(), val app: String = "", val off: Boolean = false) {
    /** What to show a bar for: everything that somebody sent to a TV, and what somebody watches on the TV, phone or browser itself when that is the [chosen] one. */
    fun steered(chosen: ChosenTV?) = casts.filter { !it.byTV || chosen != null && it.device.id == (if (chosen.screen != null) chosen.id else chosen.among(devices)?.id) }

    /** What stands under a TV: what plays with it, and what is on it now. The same as `aboutTV` in `web/src/play-on.jsx`. */
    fun about(tv: TV): String {
        val on = casts.find { it.device.id == tv.id && it.play != null && it.error.isEmpty() } ?: return tv.about
        val title = on.play!!.name
        return "${tv.about}\n${if (on.isPaused) w.pausedNow(title) else w.playsNow(title)}"
    }
}

// ------------------------------------------------------------ on another device

/** A phone or browser of the same person that has seer open. */
@Serializable
data class OpenScreen(val id: String, val name: String = "", val kind: String = "", val title: String = "", val paused: Boolean = false) {
    /** What stands under its name in the list of devices. */
    val about get() = listOfNotNull(DeviceKind.of(kind).word, title.takeIf { it.isNotEmpty() }?.let { if (paused) w.pausedNow(it) else w.playsNow(it) }).joinToString("\n")
}

/**
 * How a video goes to another device. The old one pauses at once, and stops when the new one really plays. The device that asks for it with
 * no TV or phone to go to starts it itself, with what is in here. The web app's side is `web/src/devices.jsx`.
 */
@Serializable
data class Moving(
    val id: String, val state: String = WAITING, val error: String = "", val to: String = "", val mediaId: Long = 0, val season: Int = 0, val episode: Int = 0, val position: Double = 0.0, val audio: Int = -1, val subtitle: Int = -1,
    /** A torrent that comes in, or nothing. */
    val stream: String = "",
) {
    companion object {
        const val WAITING = "waiting"

        /** The browser there wants somebody to press Play first. */
        const val TAP = "tap"
        const val DONE = "done"
        const val FAILED = "failed"
    }
}

/** Who watches what, for whoever may change the settings. */
@Serializable
data class Watching(
    val id: String, val user: String = "", val tv: String = "", val mediaId: Long = 0, val title: String = "", val line: String = "", val position: Double = 0.0, val duration: Double = 0.0,
    val paused: Boolean = false, val converts: String = "", val quality: String = "", val app: Boolean = false,
    val kind: String = "", val on: String = "",
    /** It is this phone. */
    val here: Boolean = false,
) {
    val about: String get() {
        val how = when (converts) { "container" -> w.shortRepackaged; "sound" -> w.shortSound; "picture" -> w.shortConverted; else -> w.shortAsIs }
        // An older server only tells the TV, and whether it is the app.
        val by = if (kind.isNotEmpty()) DeviceKind.of(kind) else if (tv.isNotEmpty()) DeviceKind.CHROMECAST else if (app) DeviceKind.ANDROID else DeviceKind.BROWSER
        val where = deviceLine(by, if (here) "" else on.ifEmpty { tv })
        return "$where, ${if (paused) w.pausedAt(clock(position), clock(duration)) else w.at(clock(position), clock(duration))}. $quality, $how."
    }
}
