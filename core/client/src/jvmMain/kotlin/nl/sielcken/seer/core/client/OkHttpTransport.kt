package nl.sielcken.seer.core.client

import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.Cookie
import okhttp3.CookieJar
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

/** Where the session cookie is kept between starts of the app. */
interface CookieStore {
    fun read(): String?
    fun write(cookie: String?)
}

/** Keeps the one cookie of seer's session, for the server it came from only. */
class SessionCookies(private val store: CookieStore, private val server: () -> HttpUrl?) : CookieJar {
    override fun loadForRequest(url: HttpUrl): List<Cookie> {
        val home = server() ?: return emptyList()
        if (home.host != url.host || home.port != url.port || home.scheme != url.scheme) return emptyList()
        return listOfNotNull(store.read()?.let { Cookie.parse(home, it) }?.takeIf { it.matches(url) && it.expiresAt > System.currentTimeMillis() })
    }

    override fun saveFromResponse(url: HttpUrl, cookies: List<Cookie>) {
        if (server()?.host != url.host) return
        val session = cookies.lastOrNull { it.name == NAME } ?: return
        store.write(if (session.expiresAt <= System.currentTimeMillis()) null else session.toString())
    }

    private companion object { const val NAME = "seer_session" }
}

class OkHttpTransport(private val client: OkHttpClient) : HttpTransport {
    // A search asks every site, and some take a minute to answer.
    private val patient = client.newBuilder().readTimeout(3, TimeUnit.MINUTES).build()

    override suspend fun send(method: String, url: String, body: String?): HttpAnswer = open(client, request(method, url, body)) {
        HttpAnswer(it.code, it.body?.string().orEmpty())
    }

    override suspend fun stream(url: String, onLine: suspend (String) -> Unit): HttpAnswer = open(patient, request("GET", url, null)) {
        if (!it.isSuccessful) return@open HttpAnswer(it.code, it.body?.string().orEmpty())
        val source = it.body?.source() ?: return@open HttpAnswer(it.code, "")
        while (true) onLine(source.readUtf8Line() ?: break)
        HttpAnswer(it.code, "")
    }

    private fun request(method: String, url: String, body: String?): Request {
        val at = url.toHttpUrlOrNull() ?: throw Unreachable()
        val sent = body?.toRequestBody(JSON) ?: if (method == "GET" || method == "DELETE") null else ByteArray(0).toRequestBody(null)
        return Request.Builder().url(at).method(method, sent).build()
    }

    /** Cancelling the coroutine cancels the call, so a page that closes doesn't wait for an answer. */
    private suspend fun <T> open(client: OkHttpClient, request: Request, use: suspend (okhttp3.Response) -> T): T = withContext(Dispatchers.IO) {
        val call = client.newCall(request)
        val watch = launch(start = CoroutineStart.UNDISPATCHED) { try { awaitCancellation() } finally { call.cancel() } }
        try {
            call.execute().use { use(it) }
        } catch (e: IOException) {
            if (!isActive) throw CancellationException("The call was cancelled", e)
            throw Unreachable(e)
        } finally {
            watch.cancel()
        }
    }

    private companion object { val JSON = "application/json; charset=utf-8".toMediaType() }
}
