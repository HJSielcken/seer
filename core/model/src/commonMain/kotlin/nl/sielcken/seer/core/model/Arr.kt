package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

/** Where Sonarr or Radarr runs. */
@Serializable
data class ArrSource(val url: String = "", val apiKey: String = "") {
    val filled get() = url.isNotBlank() && apiKey.isNotBlank()
}

@Serializable
data class ArrSources(val sonarr: ArrSource = ArrSource(), val radarr: ArrSource = ArrSource())

/** A quality profile that titles use, and what seer would make of it. */
@Serializable
data class ArrProfile(
    val key: String = "",
    val name: String = "",
    val titles: Int = 0,
    val suggested: List<String> = emptyList(),
)

@Serializable
data class ArrApp(
    val app: String = "",
    val type: String = "",
    val titles: Int = 0,
    val monitored: Int = 0,
    val known: Int = 0,
    val missing: Int = 0,
    val upcoming: Int = 0,
    val files: Int = 0,
    val filesFound: Int = 0,
    val fileExample: String = "",
    val blocked: Int = 0,
    val notFound: List<String> = emptyList(),
    val profiles: List<ArrProfile> = emptyList(),
)

@Serializable
data class ArrPreview(val id: String = "", val apps: List<ArrApp> = emptyList()) {
    val titles get() = apps.sumOf { it.titles }
    /** Whether there is anything to import. */
    val any get() = titles > 0 || apps.any { it.blocked > 0 }
}

@Serializable
data class ArrProblem(val title: String = "", val reason: String = "")

/** How the import goes, or how the last one went. */
@Serializable
data class ArrStatus(
    val running: Boolean = false,
    val finished: Boolean = false,
    val done: Int = 0,
    val total: Int = 0,
    val current: String = "",
    val series: Int = 0,
    val movies: Int = 0,
    val files: Int = 0,
    val requests: Int = 0,
    val blocked: Int = 0,
    val problems: List<ArrProblem> = emptyList(),
    val error: String = "",
)

/** A line of a list with an icon: [strong] stands out, [text] follows it. */
data class Step(val icon: String, val strong: String, val text: String = "", val warn: Boolean = false, val failed: Boolean = false)

/** The words of the import from Sonarr and Radarr, the same as `web/src/arr.jsx`. */
object ArrWords {
    private val w = Strings.Arr

    private fun titles(type: String, n: Int) = if (type == SERIES) w.series(thousands(n)) else Count.movies(n)

    fun usedBy(app: ArrApp, profile: ArrProfile) = w.usedBy(titles(app.type, profile.titles))

    /** What was found in one of the two. */
    fun found(app: ArrApp): List<Step> = buildList {
        val known = if (app.known > 0) ", " + w.known(thousands(app.known)) else ""
        add(Step("check", titles(app.type, app.titles), w.monitored(thousands(app.monitored)) + known))
        val later = when (app.upcoming) { 0 -> ""; 1 -> w.upcomingOne; else -> w.upcomingMore(thousands(app.upcoming)) }
        add(Step("search", w.missing(thousands(app.missing)), listOf(if (app.missing > 0) w.searched else "", later).filter { it.isNotEmpty() }.joinToString(". ")))
        val lost = app.files - app.filesFound
        if (app.files > 0) add(
            if (lost > 0) Step("warn", w.foundSome(thousands(app.filesFound), Count.files(app.files)), w.lost(app.fileExample), warn = true)
            else Step("check", w.found(Count.files(app.files)), w.foundAll),
        )
        add(Step("info", if (app.blocked == 1) w.blocked("1") else w.blockedMore(thousands(app.blocked))))
        if (app.notFound.isNotEmpty()) add(Step("warn", w.notFound(thousands(app.notFound.size)), w.leftOut, warn = true))
    }

    val before = listOf(Step("warn", w.stopFirst, w.stopWhy, warn = true), Step("info", w.already, w.alreadyWhy))

    fun outcome(st: ArrStatus): List<Step> = listOf(
        if (st.error.isNotEmpty()) Step("x", w.stopped(thousands(st.done), thousands(st.total)), "${st.error}. ${w.again}", failed = true)
        else Step("check", w.finished, w.inLibrary(w.series(thousands(st.series)), Count.movies(st.movies))),
        Step("check", if (st.requests == 1) w.newRequest("1") else w.newRequests(thousands(st.requests)), w.requestsFor),
        Step("check", w.filesAdded(Count.files(st.files)), w.andBlocked(Count.downloads(st.blocked))),
    )

    fun problems(st: ArrStatus): List<Step> = st.problems.map { Step("warn", it.title, it.reason, warn = true) }
}
