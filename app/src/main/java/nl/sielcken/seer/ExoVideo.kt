package nl.sielcken.seer

import android.app.Activity
import android.content.Context
import android.content.pm.ActivityInfo
import android.graphics.Bitmap
import android.graphics.Color
import android.media.MediaCodecInfo.CodecProfileLevel
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.Display
import android.view.PixelCopy
import android.view.SurfaceView
import android.view.WindowManager
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.graphics.createBitmap
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.AudioCapabilities
import androidx.media3.exoplayer.mediacodec.MediaCodecUtil
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import kotlin.coroutines.resume
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import nl.sielcken.seer.core.model.BarFinder
import nl.sielcken.seer.core.model.PlayDevice
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.ui.Video
import nl.sielcken.seer.ui.VideoState
import okhttp3.OkHttpClient

/** Media3's ExoPlayer. It asks the server with the calls of the app, so with its session cookie. */
@OptIn(UnstableApi::class)
class ExoVideo(context: Context, http: OkHttpClient) : Video {
    override val state = mutableStateOf(VideoState())
    override val error = mutableStateOf<String?>(null)
    private val scope = CoroutineScope(Dispatchers.Main)
    private var view: SurfaceView? = null

    private val player = ExoPlayer.Builder(context, DefaultRenderersFactory(context).setEnableDecoderFallback(true))
        .setMediaSourceFactory(DefaultMediaSourceFactory(OkHttpDataSource.Factory(http)))
        .setLoadControl(DefaultLoadControl.Builder().setBufferDurationsMs(40_000, 90_000, 1_500, 3_000).setBackBuffer(20_000, true).build())
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
        .setHandleAudioBecomingNoisy(true)
        .setWakeMode(C.WAKE_MODE_NETWORK) // for the sound, with the screen off
        .build()

    init {
        // seer draws the subtitles itself, as in the web app.
        player.trackSelectionParameters = player.trackSelectionParameters.buildUpon().setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
        player.addListener(object : Player.Listener {
            override fun onEvents(player: Player, events: Player.Events) = read()
            override fun onPlayerError(e: PlaybackException) {
                val network = e.errorCode in PlaybackException.ERROR_CODE_IO_UNSPECIFIED until PlaybackException.ERROR_CODE_PARSING_CONTAINER_MALFORMED
                error.value = if (network) Strings.Play.stopped else Strings.Play.cannot
            }
        })
        // Smooth enough for text; the player itself doesn't tell its time.
        scope.launch { while (isActive) { if (player.isPlaying) read(); delay(100) } }
    }

    private fun read() {
        val counters = player.videoDecoderCounters
        state.value = VideoState(
            playing = player.playWhenReady && player.playbackState != Player.STATE_ENDED && player.playbackState != Player.STATE_IDLE,
            waiting = player.playbackState == Player.STATE_BUFFERING || (player.playbackState == Player.STATE_IDLE && player.playerError == null),
            ended = player.playbackState == Player.STATE_ENDED,
            position = player.currentPosition / 1000.0, buffered = player.bufferedPosition / 1000.0,
            width = (player.videoSize.width * player.videoSize.pixelWidthHeightRatio).toInt(), height = player.videoSize.height,
            skipped = counters?.droppedBufferCount ?: 0, shown = counters?.renderedOutputBufferCount ?: 0,
        )
    }

    override fun load(url: String, type: String, position: Double) {
        error.value = null
        player.setMediaItem(MediaItem.Builder().setUri(url).setMimeType(type.takeIf { "mpegurl" in it.lowercase() }?.let { MimeTypes.APPLICATION_M3U8 }).build(), (position * 1000).toLong())
        player.prepare()
    }

    override fun play() = player.play()
    override fun pause() = player.pause()
    override fun seek(position: Double) { player.seekTo((position * 1000).toLong()); read() }
    override fun release() { scope.cancel(); player.release() }

    override suspend fun lines(): BooleanArray? {
        val from = view?.takeIf { it.holder.surface.isValid } ?: return null
        val to = createBitmap(32, BarFinder.LINES)
        val done = suspendCancellableCoroutine { c ->
            runCatching { PixelCopy.request(from, to, { c.resume(it == PixelCopy.SUCCESS) }, Handler(Looper.getMainLooper())) }.onFailure { c.resume(false) }
        }
        return if (done) bright(to) else null
    }

    private fun bright(picture: Bitmap) = BooleanArray(picture.height) { y ->
        (0 until picture.width).any { x -> picture.getPixel(x, y).let { maxOf(Color.red(it), Color.green(it), Color.blue(it)) > 28 } }
    }

    @Composable
    override fun Picture(modifier: Modifier, fill: Boolean) = BoxWithConstraints(modifier, Alignment.Center) {
        val now by state
        val ratio = if (now.width > 0 && now.height > 0) now.width / now.height.toFloat() else 0f
        val shape = when {
            ratio == 0f -> Modifier.fillMaxSize()
            // As big as it takes to leave nothing black; the screen cuts off the rest.
            fill -> maxOf(maxWidth, maxHeight * ratio).let { Modifier.requiredSize(it, it / ratio) }
            else -> Modifier.aspectRatio(ratio)
        }
        // A SurfaceView, as only that shows HDR as it is.
        AndroidView({ SurfaceView(it).also { v -> view = v; player.setVideoSurfaceView(v) } }, shape, onRelease = { player.clearVideoSurfaceView(it); view = null })
    }
}

/** The name the phone has in its own settings, or else its model. */
private fun nameOf(context: Context): String =
    runCatching { Settings.Global.getString(context.contentResolver, Settings.Global.DEVICE_NAME) }.getOrNull()?.trim()?.ifEmpty { null } ?: Build.MODEL

/** What this phone can play, asked of its own decoders. */
@OptIn(UnstableApi::class)
fun deviceOf(context: Context): PlayDevice {
    fun decodes(type: String) = runCatching { MediaCodecUtil.getDecoderInfos(type, false, false).isNotEmpty() }.getOrDefault(false)
    val sound = AudioCapabilities.getCapabilities(context, AudioAttributes.DEFAULT, null, emptyList())
    fun hears(type: String, encoding: Int) = decodes(type) || sound.supportsEncoding(encoding)
    val hevc = runCatching { MediaCodecUtil.getDecoderInfos(MimeTypes.VIDEO_H265, false, false) }.getOrDefault(emptyList())
    val tall = hevc.ifEmpty { runCatching { MediaCodecUtil.getDecoderInfos(MimeTypes.VIDEO_H264, false, false) }.getOrDefault(emptyList()) }
    val display = context.getSystemService(android.hardware.display.DisplayManager::class.java).getDisplay(Display.DEFAULT_DISPLAY)
    @Suppress("DEPRECATION")
    val hdr = display?.hdrCapabilities?.supportedHdrTypes.orEmpty().toSet()
    return PlayDevice(
        name = nameOf(context),
        containers = listOf("mp4", "mkv", "webm"),
        video = listOf("h264" to MimeTypes.VIDEO_H264, "hevc" to MimeTypes.VIDEO_H265, "av1" to MimeTypes.VIDEO_AV1, "vp9" to MimeTypes.VIDEO_VP9, "vp8" to MimeTypes.VIDEO_VP8).filter { decodes(it.second) }.map { it.first },
        audio = listOf("aac", "mp3", "opus", "flac") + listOf(
            "ac3" to hears(MimeTypes.AUDIO_AC3, C.ENCODING_AC3), "eac3" to hears(MimeTypes.AUDIO_E_AC3, C.ENCODING_E_AC3),
            "dts" to hears(MimeTypes.AUDIO_DTS, C.ENCODING_DTS), "truehd" to hears(MimeTypes.AUDIO_TRUEHD, C.ENCODING_DOLBY_TRUEHD),
        ).filter { it.second }.map { it.first },
        hdr = Display.HdrCapabilities.HDR_TYPE_HDR10 in hdr && hevc.any { d -> d.profileLevels.any { it.profile == CodecProfileLevel.HEVCProfileMain10 || it.profile == CodecProfileLevel.HEVCProfileMain10HDR10 } },
        dolbyVision = Display.HdrCapabilities.HDR_TYPE_DOLBY_VISION in hdr && decodes(MimeTypes.VIDEO_DOLBY_VISION),
        // 0 is no limit.
        maxHeight = if (tall.any { it.isVideoSizeAndRateSupported(3840, 2160, 24.0) }) 0 else 1080,
        channels = maxOf(2, sound.maxChannelCount),
    )
}

private fun IntArray?.orEmpty() = this ?: IntArray(0)

/** While a video is on the screen: awake, without the phone's bars, and on its side. */
fun Activity.watching(on: Boolean) {
    val bars = WindowCompat.getInsetsController(window, window.decorView)
    bars.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
    if (on) {
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        bars.hide(WindowInsetsCompat.Type.systemBars())
    } else {
        window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        bars.show(WindowInsetsCompat.Type.systemBars())
    }
    requestedOrientation = if (on) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
    if (!on) window.attributes = window.attributes.apply { screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE }
    if (Build.VERSION.SDK_INT >= 28) window.attributes = window.attributes.apply {
        layoutInDisplayCutoutMode = if (on) WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES else WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_DEFAULT
    }
}
