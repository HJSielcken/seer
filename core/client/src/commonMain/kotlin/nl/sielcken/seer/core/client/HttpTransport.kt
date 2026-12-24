package nl.sielcken.seer.core.client

class HttpAnswer(val status: Int, val body: String)

/** Speaks HTTP for [SeerClient], and keeps the session cookie. A server that can't be reached throws [Unreachable]. */
interface HttpTransport {
    suspend fun send(method: String, url: String, body: String? = null): HttpAnswer

    /** Hands over each line of an answer that comes in parts. The answer returned has a body only when it isn't 2xx. */
    suspend fun stream(url: String, onLine: suspend (String) -> Unit): HttpAnswer
}

class Unreachable(cause: Throwable? = null) : Exception("The server can't be reached", cause)

/** What the server says went wrong, as a sentence for the person. */
class ApiError(val status: Int, message: String) : Exception(message)
