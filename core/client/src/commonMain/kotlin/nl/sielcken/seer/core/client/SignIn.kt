package nl.sielcken.seer.core.client

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.SeerJson

/**
 * A QR code of seer: `<server>/open.html?pair=…` signs this phone in, `?approve=…` lets it sign a browser in. The page
 * hands them to the app as `seer://pair?server=…&code=…` and `seer://approve?server=…&code=…`.
 */
sealed interface PairingLink {
    val server: String

    data class Pair(override val server: String, val code: String) : PairingLink
    data class Approve(override val server: String, val id: String) : PairingLink

    companion object {
        private const val PAGE = "/open.html"
        private const val SCHEME = "seer://"
        private val token = Regex("[A-Za-z0-9_-]{16,100}")

        /** null for any other text. */
        fun parse(text: String): PairingLink? {
            val link = text.trim().substringBefore('#')
            val query = query(link)
            if (link.startsWith(SCHEME, ignoreCase = true)) {
                return link(query["server"], link.drop(SCHEME.length).substringBefore('?').trimEnd('/').lowercase(), query["code"])
            }
            val path = link.substringBefore('?')
            if (!path.endsWith(PAGE)) return null
            val kind = listOf("pair", "approve").firstOrNull { it in query } ?: return null
            return link(path.removeSuffix(PAGE), kind, query[kind])
        }

        private fun link(server: String?, kind: String, code: String?): PairingLink? {
            val base = server?.trimEnd('/')?.takeIf(::isWeb) ?: return null
            if (code == null || !token.matches(code)) return null
            return when (kind) {
                "pair" -> Pair(base, code)
                "approve" -> Approve(base, code)
                else -> null
            }
        }

        // An address with a name before an @ can pass for another server.
        private fun isWeb(url: String): Boolean =
            (url.startsWith("https://", true) || url.startsWith("http://", true)) &&
                url.substringAfter("://").let { it.isNotEmpty() && it.none { c -> c == '@' || c == '\\' || c.isWhitespace() } }

        private fun query(link: String): Map<String, String> =
            link.substringAfter('?', "").split('&').filter { it.isNotEmpty() }.associate {
                unescape(it.substringBefore('=')) to unescape(it.substringAfter('=', ""))
            }

        private fun unescape(text: String): String {
            if ('%' !in text) return text
            val bytes = mutableListOf<Byte>()
            var i = 0
            while (i < text.length) {
                val code = if (text[i] == '%' && i + 2 < text.length) text.substring(i + 1, i + 3).toIntOrNull(16) else null
                if (code != null) { bytes += code.toByte(); i += 3 } else { bytes += text[i].toString().encodeToByteArray().toList(); i++ }
            }
            return bytes.toByteArray().decodeToString()
        }
    }
}

/** The browser that asks to be signed in. */
@Serializable
data class BrowserOffer(val ip: String = "", val userAgent: String = "", val expires: String = "")

/** A code to enter in Jellyfin. */
@Serializable
data class JellyfinCode(val id: String = "", val code: String = "", val expires: String = "")

@Serializable
private data class Enabled(val enabled: Boolean = false)

/** How a code is doing: [state] is waiting, gone or approved. */
@Serializable
data class CodeState(val state: String = "")

suspend fun SeerClient.redeem(code: String) { post("/auth/pair/redeem", buildJsonObject { put("code", code) }) }
suspend fun SeerClient.browserOffer(id: String): BrowserOffer = get("/auth/offer/$id")
suspend fun SeerClient.approveBrowser(id: String) { post("/auth/offer/$id/approve") }

/** Whether Quick Connect is on in Jellyfin; false when nobody knows. */
suspend fun SeerClient.hasJellyfinCode(): Boolean =
    try { get("/auth/quickconnect", Enabled.serializer()).enabled } catch (e: ApiError) { false }

suspend fun SeerClient.jellyfinCode(): JellyfinCode =
    SeerJson.decodeFromJsonElement(JellyfinCode.serializer(), post("/auth/quickconnect"))

suspend fun SeerClient.collectJellyfinCode(id: String): String =
    SeerJson.decodeFromJsonElement(CodeState.serializer(), post("/auth/quickconnect/collect", buildJsonObject { put("id", id) })).state
