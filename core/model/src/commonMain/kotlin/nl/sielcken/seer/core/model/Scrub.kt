package nl.sielcken.seer.core.model

/** Takes secrets out of a text before it goes to Sentry. The web app's copy is `web/src/scrub.js`. */
object Scrub {
    internal val rules: List<Pair<String, String>> = listOf(
        // Trackers in it can have a personal key.
        """magnet:[^\s"'<>]+""" to "magnet:[hidden]",
        // What couldn't be read is a part of an answer of the server, in the words of Kotlin and of a browser.
        """JSON input:[\s\S]*""" to "JSON input: [hidden]",
        """(Unexpected [^,]*,)[\s\S]*(is not valid JSON)""" to "$1 [hidden] $2",
        // Every value in the query of an address: also what people search for.
        """([?&][^=\s&#"'<>]+=)[^\s&#"'<>]+""" to "$1[hidden]",
        """([\w.-]*(?:api[_-]?key|token|password|passwd|passkey|authkey|secret|cookie|session)["']?\s*[=:]\s*["']?)[^\s&"'<>,;]+""" to "$1[hidden]",
        """\b((?:bearer|basic)\s+)[\w.~+/=-]+""" to "$1[hidden]",
        // A name and password in an address.
        """(:[/][/])[^/\s@"'<>]+@""" to "$1[hidden]@",
        // Sessions, sign-in codes and what is after /play/ are long and random.
        """\b(?=[a-z_-]*[0-9])[a-z0-9_-]{20,}""" to "[hidden]",
    )
    private val looks = rules.map { (look, put) -> Regex(look, RegexOption.IGNORE_CASE) to put }

    fun text(text: String): String = looks.fold(text) { t, (look, put) -> look.replace(t, put) }
}
