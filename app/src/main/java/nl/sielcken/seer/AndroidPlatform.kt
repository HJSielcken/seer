package nl.sielcken.seer

import android.app.Activity
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.media.AudioManager
import android.net.Uri
import android.provider.Settings
import android.view.KeyEvent
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.core.content.edit
import coil3.SingletonImageLoader
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.lang.ref.WeakReference
import java.util.concurrent.TimeUnit
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import nl.sielcken.seer.core.client.CookieStore
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.client.OkHttpTransport
import nl.sielcken.seer.core.client.SessionCookies
import nl.sielcken.seer.core.model.PlayDevice
import nl.sielcken.seer.ui.Fonts
import nl.sielcken.seer.ui.NowPlaying
import nl.sielcken.seer.ui.Platform
import nl.sielcken.seer.ui.PlayingControls
import nl.sielcken.seer.ui.TVFinder
import nl.sielcken.seer.ui.Video
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient

val seerFonts = Fonts(
    FontFamily(
        Font(R.font.barlow_condensed_semibold, FontWeight.SemiBold), Font(R.font.barlow_condensed_bold, FontWeight.Bold),
        Font(R.font.barlow_condensed_extrabold, FontWeight.ExtraBold),
    ),
    FontFamily(Font(R.font.inter_regular), Font(R.font.inter_semibold, FontWeight.SemiBold), Font(R.font.inter_bold, FontWeight.Bold)),
    FontFamily(Font(R.font.nunito_semibold, FontWeight.SemiBold)), FontFamily(Font(R.font.source_serif_semibold, FontWeight.SemiBold)), FontFamily(Font(R.font.jetbrains_mono_semibold, FontWeight.SemiBold)),
)

/** What the pages need of the phone. [MainActivity] attaches itself while it exists. */
class AndroidPlatform(private val context: Context, private val http: OkHttpClient) : Platform {
    private val kept = context.getSharedPreferences("seer", Context.MODE_PRIVATE)
    private var activity = WeakReference<Activity>(null)
    private var picked: Pair<Int, (ByteArray?) -> Unit>? = null
    internal var openPicker: () -> Unit = {}

    override val visible = mutableStateOf(false)
    override val version: String = BuildConfig.VERSION_NAME

    fun attach(to: Activity) { activity = WeakReference(to) }

    @Composable
    override fun Picture(url: String, description: String?, modifier: Modifier, scale: ContentScale, align: Alignment) =
        AsyncImage(url, description, modifier, contentScale = scale, alignment = align)

    override fun preload(url: String) { SingletonImageLoader.get(context).enqueue(ImageRequest.Builder(context).data(url).build()) }

    @Composable
    override fun Back(enabled: Boolean, onBack: () -> Unit) = BackHandler(enabled, onBack)

    private var onSpace: (() -> Unit)? = null

    @Composable
    override fun Space(enabled: Boolean, onSpace: () -> Unit) {
        val now by rememberUpdatedState(onSpace)
        DisposableEffect(enabled) {
            val space = { now() }
            if (enabled) this@AndroidPlatform.onSpace = space
            onDispose { if (this@AndroidPlatform.onSpace === space) this@AndroidPlatform.onSpace = null }
        }
    }

    /** Whether space was for [Space]. Also when it comes up, as that is what presses a button. */
    fun onKey(event: KeyEvent): Boolean {
        val does = onSpace?.takeIf { event.keyCode == KeyEvent.KEYCODE_SPACE && event.hasNoModifiers() } ?: return false
        if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) does()
        return true
    }

    /** The calls to the server at [server], with its session cookie. */
    private fun client(server: String): OkHttpClient {
        val home = server.toHttpUrlOrNull()
        val key = "cookie $server"
        val store = object : CookieStore {
            override fun read() = kept.getString(key, null)
            override fun write(cookie: String?) = kept.edit { if (cookie == null) remove(key) else putString(key, cookie) }
        }
        return http.newBuilder().cookieJar(SessionCookies(store) { home }).build()
    }

    override fun transport(server: String): HttpTransport = OkHttpTransport(client(server))

    // Jellyfin can take a while before the first piece of a conversion is there.
    override fun video(server: String): Video = ExoVideo(context, client(server).newBuilder().readTimeout(120, TimeUnit.SECONDS).callTimeout(0, TimeUnit.SECONDS).build())

    override val tvs: TVFinder = CastFinder(context)

    override fun screen(): PlayDevice = deviceOf(activity.get() ?: context)

    val playing by lazy { PlayingNotification(context) }
    override fun nowPlaying(now: NowPlaying?, controls: PlayingControls?) = playing.show(now, controls)

    override fun watching(on: Boolean) { activity.get()?.watching(on) }

    // Before you change it, it is what the phone says, which some phones count differently.
    override var brightness: Float
        get() = activity.get()?.window?.attributes?.screenBrightness?.takeIf { it >= 0 }
            ?: (Settings.System.getInt(context.contentResolver, Settings.System.SCREEN_BRIGHTNESS, 128) / 255f).coerceIn(0f, 1f)
        set(value) { activity.get()?.window?.run { attributes = attributes.apply { screenBrightness = value.coerceIn(.01f, 1f) } } } // 0 can turn it off

    private val audio get() = context.getSystemService(AudioManager::class.java)
    override var volume: Float
        get() = audio.getStreamVolume(AudioManager.STREAM_MUSIC) / audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC).toFloat()
        set(value) { runCatching { audio.setStreamVolume(AudioManager.STREAM_MUSIC, (value * audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC)).roundToInt(), 0) } }

    override fun open(url: String) {
        // Only pages: an address from outside must not start something else on the phone.
        val uri = Uri.parse(url)
        if (uri.scheme != "https" && uri.scheme != "http") return
        runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, uri).addCategory(Intent.CATEGORY_BROWSABLE).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
    }

    override fun copy(text: String) =
        context.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("seer", text))

    override fun pickFile(limit: Int, onFile: (ByteArray?) -> Unit) {
        picked = limit to onFile
        openPicker()
    }

    internal fun onPicked(uri: Uri?) {
        val (limit, onFile) = picked ?: return
        picked = null
        if (uri == null) return
        CoroutineScope(Dispatchers.Main).launch {
            onFile(withContext(Dispatchers.IO) { readAtMost(uri, limit) })
        }
    }

    private fun readAtMost(uri: Uri, limit: Int): ByteArray? = try {
        context.contentResolver.openInputStream(uri)?.use { it.readUpTo(limit + 1) }?.takeIf { it.size <= limit }
    } catch (e: IOException) {
        null
    }

    private fun InputStream.readUpTo(n: Int): ByteArray {
        val out = ByteArrayOutputStream()
        val part = ByteArray(64 * 1024)
        while (out.size() < n) {
            val got = read(part, 0, minOf(part.size, n - out.size()))
            if (got < 0) break
            out.write(part, 0, got)
        }
        return out.toByteArray()
    }

    /** Google's scanner shows the camera itself, so the app needs no permission for it. */
    override fun scan(onCode: (String) -> Unit, onError: (String) -> Unit) {
        val on = activity.get() ?: return
        val options = GmsBarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build()
        GmsBarcodeScanning.getClient(on, options).startScan()
            .addOnSuccessListener { onCode(it.rawValue.orEmpty()) }
            .addOnFailureListener { onError(it.message.orEmpty()) }
    }

    override fun reportTo(dsn: String?) = CrashReports.sendTo(context, dsn)
    override fun report(e: Throwable) = CrashReports.report(e)

    override fun read(key: String): String? = kept.getString("app $key", null)
    override fun write(key: String, value: String?) = kept.edit { if (value == null) remove("app $key") else putString("app $key", value) }
}
