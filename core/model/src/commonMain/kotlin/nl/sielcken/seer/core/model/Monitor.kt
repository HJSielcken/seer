package nl.sielcken.seer.core.model

/** What to download of a series, in the order both apps offer it. The keys are those of internal/core/monitor.go. */
enum class Monitor(val key: String, val label: String, val hint: String = "") {
    FUTURE("future", Strings.Monitor.future),
    ALL("all", Strings.Monitor.all, Strings.Monitor.allHint),
    MISSING("missing", Strings.Monitor.missing, Strings.Monitor.missingHint),
    FIRST("first", Strings.Monitor.first),
    LATEST("latest", Strings.Monitor.latest, Strings.Monitor.latestHint),
    /** What it was set to until it was switched off. */
    BEFORE("before", Strings.Monitor.before),
    SEASONS("seasons", Strings.Monitor.pickSeasons),
    ;

    companion object {
        fun of(key: String): Monitor? = entries.find { it.key == key }

        /** What a request can ask for. */
        val forRequest = listOf(FUTURE, ALL, FIRST, LATEST, SEASONS)

        /** What auto-download of several series at once can be set to: what doesn't depend on their seasons. */
        val forMany = listOf(FUTURE, ALL, MISSING, FIRST, LATEST)

        /** What auto-download can be set to; [before] when some seasons still have it on. */
        fun forSeries(before: Boolean) = entries.filter { it != BEFORE || before }

        /** Only a series that still runs has future episodes to ask for. */
        fun suggested(show: TmdbTitle): Monitor =
            if (show.next_episode_to_air != null || show.status in setOf("Returning Series", "In Production", "Planned", "Pilot")) FUTURE else ALL

        /** The sentence after a request. */
        fun requested(user: User, choice: Monitor? = null): String = Strings.Monitor.requested(
            when {
                !user.can(Permission.AUTO_APPROVE) -> Strings.Monitor.waits
                choice == FUTURE -> Strings.Monitor.airs
                else -> Strings.Monitor.searching
            },
        )

        fun seasons(list: List<Int>): String =
            if (list.size == 1) Strings.Monitor.season(list[0]) else Strings.Monitor.seasons(list.joinToString(", "))
    }
}

/** How many episodes seer starts looking for right away with this choice, without those that [downloads] already get. [today] is an ISO date. */
fun List<Episode>.toSearch(choice: Monitor, picked: List<Int>, today: String, downloads: List<Download>): Int {
    val coming = downloads.coming
    val aired = filter { it.season > 0 && it.airDate.isNotEmpty() && it.airDate <= today }
    val first = filter { it.season > 0 }.minOfOrNull { it.season }
    val latest = aired.maxOfOrNull { it.season }
    return aired.count { e ->
        !e.hasFile && (e.season to e.episode) !in coming && when (choice) {
            Monitor.BEFORE -> e.monitored
            Monitor.FUTURE -> e.airDate == today
            Monitor.FIRST -> e.season == first
            Monitor.LATEST -> e.season == latest
            Monitor.SEASONS -> e.season in picked
            else -> true
        }
    }
}
