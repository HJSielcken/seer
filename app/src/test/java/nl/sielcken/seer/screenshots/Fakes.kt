package nl.sielcken.seer.screenshots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import java.net.URLDecoder
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.awaitCancellation
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.model.PlayDevice
import nl.sielcken.seer.ui.NearbyTV
import nl.sielcken.seer.ui.NowPlaying
import nl.sielcken.seer.ui.Platform
import nl.sielcken.seer.ui.PlayingControls
import nl.sielcken.seer.ui.TVFinder
import nl.sielcken.seer.ui.TVLink
import nl.sielcken.seer.ui.Video
import nl.sielcken.seer.ui.VideoState

private fun resource(name: String) = checkNotNull(object {}.javaClass.getResource("/fixtures/$name")) { name }.readText()

/** A server with invented titles: `fixtures/server.json` has its answers by path. */
class FakeServer(private val signedIn: Boolean, private val casting: Boolean, private val update: String? = null, private val noTV: Boolean = false, private val byTV: Boolean = false, private val fixed: Boolean = false, private val streaming: Boolean = false) : HttpTransport {
    private val answers = Json.parseToJsonElement(resource("server.json")).jsonObject

    override suspend fun send(method: String, url: String, body: String?): HttpAnswer {
        val full = URLDecoder.decode(url.substringAfter("/api"), "UTF-8")
        val path = full.substringBefore('?')
        if (path == "/auth/me" && !signedIn) return HttpAnswer(200, """{"user":null,"needLogin":true,"loginRequired":true,"jellyfin":true}""")
        if (path == "/update") return HttpAnswer(200, update ?: "{}")
        if (path == "/screens/open") awaitCancellation()
        if (noTV && path == "/cast") return HttpAnswer(200, """{"devices":[],"casts":[]}""")
        if (streaming && path == "/cast") return HttpAnswer(200, answers["/cast playing"].toString().let { it.substringBefore(""""play":""") + """"play":""" + answers["/play stream"] + "}]}" })
        if (fixed && path == "/cast") return HttpAnswer(200, answers["/cast playing"].toString().replace(""""state":"playing"""", """"state":"playing","fixedVolume":true""").replace(Regex(""""next":\{[^}]*\}"""), """"next":null""")) // and it is the last one
        if (byTV && path == "/cast") return HttpAnswer(200, answers["/cast playing"].toString().replace(""""state":"playing"""", """"state":"playing","byTV":true"""))
        if (path.endsWith(".vtt")) return HttpAnswer(200, resource("subtitles.vtt"))
        if (path == "/streams") return HttpAnswer(200, """{"id":"s1"}""")
        if (path == "/play" && body.orEmpty().contains("\"stream\":\"")) return HttpAnswer(200, answers["/play stream"].toString())
        if (path == "/streams/search" && "type=movie" in full) return HttpAnswer(200, answers["$path?type=movie"].toString())
        if (method != "GET" && path != "/play") return HttpAnswer(200, "{}")
        val answer = (if (casting && path == "/cast") answers["/cast playing"] else if (path == "/play" && body.orEmpty().contains("\"mediaId\":2")) answers[if (body.orEmpty().contains("\"episode\":1")) "/play intro" else "/play credits"] else null) ?: answers[full] ?: answers[path]
        return if (answer != null) HttpAnswer(200, answer.toString()) else HttpAnswer(404, """{"error":"$full is not in server.json"}""")
    }

    override suspend fun stream(url: String, onLine: suspend (String) -> Unit): HttpAnswer =
        send("GET", url).also { if (it.status == 200) onLine(it.body) }
}

/** A phone without a camera, a network or a video decoder. Pictures are plain colours, a different one for each. */
class FakePlatform(private val server: HttpTransport, private val kept: MutableMap<String, String>) : Platform {
    @Composable
    override fun Picture(url: String, description: String?, modifier: Modifier, scale: ContentScale, align: Alignment) {
        val hue = url.substringAfterLast('/').fold(7) { h, c -> (h * 31 + c.code) % 360 }
        Box(modifier.background(Color.hsl(hue.toFloat(), .35f, .42f)))
    }

    /** The pictures it was asked to get ahead. */
    val preloaded = mutableListOf<String>()
    override fun preload(url: String) { preloaded += url }

    @Composable
    override fun Back(enabled: Boolean, onBack: () -> Unit) {
        val now by rememberUpdatedState(onBack)
        DisposableEffect(enabled) {
            val back = { now() }
            if (enabled) backs += back
            onDispose { backs -= back }
        }
    }

    @Composable
    override fun Space(enabled: Boolean, onSpace: () -> Unit) = Unit

    /** What the Back button does: the last one there is goes first, as on a phone. */
    val backs = mutableListOf<() -> Unit>()

    override val visible = mutableStateOf(true)
    override val version = "0.1.0"
    override fun transport(server: String) = this.server
    override fun open(url: String) = Unit
    override fun copy(text: String) = Unit
    override fun pickFile(limit: Int, onFile: (ByteArray?) -> Unit) = Unit
    override fun scan(onCode: (String) -> Unit, onError: (String) -> Unit) = Unit
    override fun screen() = PlayDevice("Pixel 9", listOf("mp4"), listOf("h264"), listOf("aac"))
    override fun video(server: String): Video = FakeVideo()
    override fun watching(on: Boolean) = Unit

    /** Everything the phone was told that plays, with its buttons. */
    val told = mutableListOf<Pair<NowPlaying?, PlayingControls?>>()
    override fun nowPlaying(now: NowPlaying?, controls: PlayingControls?) { told += now to controls }
    override var brightness = .5f
    override var volume = .4f
    override fun reportTo(dsn: String?) = Unit
    override fun report(e: Throwable) = Unit
    override fun read(key: String) = kept[key]
    override fun write(key: String, value: String?) { if (value == null) kept.remove(key) else kept[key] = value }

    override val tvs = object : TVFinder {
        override val nearby = mutableStateOf(emptyList<NearbyTV>())
        override val link = MutableStateFlow<TVLink?>(null)
        override var player = ""
        override fun look(on: Boolean) = Unit
        override suspend fun connect(id: String): TVLink? = null
        override fun disconnect() = Unit
    }
}

private class FakeVideo : Video {
    override val state = mutableStateOf(VideoState(playing = true, waiting = false, position = 2415.0, buffered = 2600.0, width = 1920, height = 804, skipped = 3, shown = 4100))
    override val error = mutableStateOf<String?>(null)
    override fun load(url: String, type: String, position: Double) = Unit
    override fun play() = Unit
    override fun pause() = Unit
    override fun seek(position: Double) = Unit
    override fun release() = Unit
    override suspend fun lines(): BooleanArray? = null

    @Composable
    override fun Picture(modifier: Modifier, fill: Boolean) = Box(modifier, Alignment.Center) {
        Box((if (fill) Modifier.fillMaxSize() else Modifier.fillMaxWidth().aspectRatio(1920 / 804f)).background(Brush.verticalGradient(listOf(Color(0xFF24435C), Color(0xFF0D1B26)))))
    }
}
