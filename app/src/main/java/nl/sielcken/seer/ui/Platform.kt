package nl.sielcken.seer.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import nl.sielcken.seer.core.client.HttpTransport

/** What the pages need of the phone. Nothing else in this package knows Android, so it draws anywhere Compose does. */
interface Platform {
    /** A picture from the web; nothing is drawn while it loads or when it can't. */
    @Composable
    fun Picture(url: String, description: String?, modifier: Modifier, scale: ContentScale, align: Alignment)

    /** Runs [onBack] on the phone's own Back while [enabled]. */
    @Composable
    fun Back(enabled: Boolean, onBack: () -> Unit)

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

    fun read(key: String): String?
    fun write(key: String, value: String?)
}
