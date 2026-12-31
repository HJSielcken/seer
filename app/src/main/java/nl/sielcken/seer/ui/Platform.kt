package nl.sielcken.seer.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.PlayDevice

/** What the pages need of the phone. Nothing else in this package knows Android, so it draws anywhere Compose does. */
interface Platform {
    /** A picture from the web; nothing is drawn while it loads or when it can't. */
    @Composable
    fun Picture(url: String, description: String?, modifier: Modifier, scale: ContentScale, align: Alignment)

    /** Gets a picture ahead, so [Picture] shows it at once. */
    fun preload(url: String)

    /** Runs [onBack] on the phone's own Back while [enabled]. */
    @Composable
    fun Back(enabled: Boolean, onBack: () -> Unit)

    /** Runs [onSpace] for space on a keyboard while [enabled], whichever button has the focus. */
    @Composable
    fun Space(enabled: Boolean, onSpace: () -> Unit)

    /** Whether the app is on the screen: only then it asks the server for news. */
    val visible: State<Boolean>

    val version: String

    /** The calls to the server at this address, with the session cookie kept between starts. */
    fun transport(server: String): HttpTransport

    fun open(url: String)
    fun copy(text: String)

    /** Lets the person choose a file, and gives its bytes; null when it is bigger than [limit]. */
    fun pickFile(limit: Int, onFile: (ByteArray?) -> Unit)

    /** Shows the camera, and gives the text of the QR code it sees; or what went wrong. */
    fun scan(onCode: (String) -> Unit, onError: (String) -> Unit)

    /** What this phone can play. */
    fun screen(): PlayDevice

    /** A player of videos of the server at [server], to be let go of with [Video.release]. */
    fun video(server: String): Video

    /** Casting from the phone itself. */
    val tvs: TVFinder

    /** While a video is on the screen it stays awake, lies on its side and has the whole of it. */
    fun watching(on: Boolean)

    /** Shows what plays outside the app too, with [controls] for its buttons; null when nothing does. */
    fun nowPlaying(now: NowPlaying?, controls: PlayingControls?)

    /** How bright the screen is while you watch, 0 to 1. Afterwards the phone decides again. */
    var brightness: Float

    /** How loud the phone plays, 0 to 1. */
    var volume: Float

    /** Where the server at this moment wants errors of the app reported; null for nowhere. Kept between starts. */
    fun reportTo(dsn: String?)

    /** Reports a mistake in the app that didn't end it. */
    fun report(e: Throwable)

    fun read(key: String): String?
    fun write(key: String, value: String?)
}

/** The phone's player: only the picture and the sound. What is over it is drawn by the page. Times are in seconds. */
interface Video {
    val state: State<VideoState>

    /** What went wrong, when it can't go on by itself. */
    val error: State<String?>

    fun load(url: String, type: String, position: Double)
    fun play()
    fun pause()
    fun seek(position: Double)
    fun release()

    /** Which of the 180 lines of the picture on the screen are not black, or null when there is none to look at. */
    suspend fun lines(): BooleanArray?

    /** The picture, whole or cut off so it covers all of its place when it has to [fill] that. */
    @Composable
    fun Picture(modifier: Modifier, fill: Boolean)
}

data class VideoState(
    val playing: Boolean = false, val waiting: Boolean = true, val ended: Boolean = false, val position: Double = 0.0, val buffered: Double = 0.0, val width: Int = 0, val height: Int = 0,
    val skipped: Int = 0, val shown: Int = 0,
)
