package nl.sielcken.seer.core.client

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.serialization.KSerializer
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.serializer
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Session
import nl.sielcken.seer.core.model.Strings

/**
 * seer's API at [base] (https://seer.example.com). Paths are those of the server, without `/api`.
 *
 * [changes] counts what this device changed on the server: everything on screen loads again after each, and an answer
 * asked for before the latest one may be out of date.
 */
class SeerClient(val base: String, private val http: HttpTransport) {
    private val counted = MutableStateFlow(0)
    val changes: StateFlow<Int> = counted.asStateFlow()

    /** Called when the server no longer knows the session. */
    var onUnauthorized: () -> Unit = {}

    /** The last answer per path, so a page you return to starts with it and refreshes behind it. */
    private val kept = mutableMapOf<String, Any?>()

    @Suppress("UNCHECKED_CAST")
    fun <T> kept(path: String): T? = kept[path] as T?
    fun keep(path: String, answer: Any?) { kept[path] = answer }
    fun forget() { kept.clear(); counted.update { it + 1 } }

    suspend fun <T> get(path: String, serializer: KSerializer<T>): T = read(call("GET", path, null), serializer)
    suspend inline fun <reified T> get(path: String): T = get(path, serializer<T>())

    /** A list, where the server may say null for an empty one. */
    suspend inline fun <reified T : Any> list(path: String): List<T> = get(path, Lists(serializer<T>()))

    suspend fun send(method: String, path: String, body: JsonElement? = null): JsonElement {
        try {
            val text = call(method, path, body)
            return if (text.isBlank()) JsonNull else SeerJson.parseToJsonElement(text)
        } finally {
            if (!path.startsWith("/auth/")) counted.update { it + 1 }
        }
    }

    /** What a player says all the time, which changes nothing that is on another page. */
    suspend fun quiet(method: String, path: String, body: JsonElement): JsonElement = call(method, path, body).let { if (it.isBlank()) JsonNull else SeerJson.parseToJsonElement(it) }

    /** Has every page load again, after something that [quiet] did. */
    fun changed() = counted.update { it + 1 }

    /** A text of the server at an [address] it gave, which starts with /. */
    suspend fun text(address: String): String = http.send("GET", base + address).also { check(address, it) }.body

    suspend fun post(path: String, body: JsonElement = JsonObject(emptyMap())) = send("POST", path, body)
    suspend fun put(path: String, body: JsonElement = JsonObject(emptyMap())) = send("PUT", path, body)
    suspend fun patch(path: String, body: JsonElement) = send("PATCH", path, body)
    suspend fun delete(path: String) = send("DELETE", path)

    /** Follows an answer in parts: [on] gets every line, read as T. */
    suspend fun <T> stream(path: String, serializer: KSerializer<T>, on: suspend (T) -> Unit) {
        val answer = http.stream(url(path)) { line -> if (line.isNotBlank()) on(SeerJson.decodeFromString(serializer, line)) }
        check(path, answer)
    }

    suspend fun session(): Session = get("/auth/me")

    suspend fun signIn(name: String, password: String) {
        post("/auth/login", buildJsonObject { put("username", name); put("password", password) })
    }

    suspend fun signOut() {
        post("/auth/logout")
        forget()
    }

    /** Pauses or resumes the downloads with these [ids] in one go, or without any all that aren't finished. Returns how many. */
    suspend fun pauseDownloads(resume: Boolean, ids: List<Long> = emptyList()): Int =
        post("/downloads/${if (resume) "resume" else "pause"}", buildJsonObject { putJsonArray("ids") { ids.forEach { add(it) } } })
            .jsonObject["changed"]?.jsonPrimitive?.intOrNull ?: 0

    private fun url(path: String) = "$base/api$path"

    private suspend fun call(method: String, path: String, body: JsonElement?): String {
        val answer = http.send(method, url(path), body?.toString())
        check(path, answer)
        return answer.body
    }

    private fun check(path: String, answer: HttpAnswer) {
        if (answer.status == 401 && !path.startsWith("/auth/")) onUnauthorized()
        if (answer.status in 200..299) return
        val said = runCatching {
            SeerJson.parseToJsonElement(answer.body).jsonObject["error"]?.jsonPrimitive?.contentOrNull
        }.getOrNull()
        throw ApiError(answer.status, said ?: Strings.App.failed(answer.status))
    }

    private fun <T> read(text: String, serializer: KSerializer<T>): T =
        SeerJson.decodeFromString(serializer, text.ifBlank { "null" })

    companion object {
        /** An address as a person types it: "seer.example.com/" is https://seer.example.com. */
        fun address(typed: String): String {
            val text = typed.trim().trimEnd('/')
            return if (text.isEmpty() || "://" in text) text else "https://$text"
        }

        /** Only a server with this answer is a seer. */
        suspend fun isSeer(base: String, http: HttpTransport): Boolean {
            val answer = http.send("GET", "$base/api/auth/me")
            return answer.status == 200 && runCatching {
                "loginRequired" in SeerJson.parseToJsonElement(answer.body).jsonObject
            }.getOrDefault(false)
        }
    }
}

/** Reads null as an empty list. */
class Lists<T : Any>(item: KSerializer<T>) : KSerializer<List<T>> {
    private val list = ListSerializer(item)
    override val descriptor = list.descriptor
    override fun serialize(encoder: kotlinx.serialization.encoding.Encoder, value: List<T>) = list.serialize(encoder, value)

    @OptIn(kotlinx.serialization.ExperimentalSerializationApi::class)
    override fun deserialize(decoder: kotlinx.serialization.encoding.Decoder): List<T> =
        if (decoder.decodeNotNullMark()) list.deserialize(decoder) else { decoder.decodeNull(); emptyList() }
}

/** Text as one value in the query of an address. */
fun escaped(text: String): String = buildString {
    text.encodeToByteArray().forEach { b ->
        val c = b.toInt().toChar()
        if (b >= 0 && (c.isLetterOrDigit() || c in "-_.~")) append(c)
        else append('%').append(((b.toInt() and 0xff) or 0x100).toString(16).drop(1).uppercase())
    }
}
