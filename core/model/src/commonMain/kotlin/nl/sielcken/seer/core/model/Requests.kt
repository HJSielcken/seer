package nl.sielcken.seer.core.model

private val w = Strings.Requests

private fun seasonList(list: List<Int>) = if (list.size == 1) w.seasonOne(list[0]) else w.seasonMany(list.joinToString(", "))

/** What of a series a request is about, or nothing when that is all of it. */
val SeerRequest.part: String get() = if (seasons.isNotEmpty()) seasonList(seasons) else Monitor.of(monitor)?.label?.lowercase().orEmpty()

/** It asks for everything there is. */
val SeerRequest.isWhole: Boolean get() = seasons.isEmpty() && monitor in setOf("", "all")

/**
 * Your own requests, and everyone's for who manages them. Once everything is there, there is nothing left to stop,
 * except for new episodes.
 */
fun SeerRequest.canWithdraw(user: User): Boolean = (user.can(Permission.REQUESTS) || userId == user.id) && (
    status == "pending" || (status == "approved" && media != null &&
        (media.status != "available" || (media.monitored && monitor.isNotEmpty() && monitor != Monitor.FIRST.key))))

/** The question before withdrawing: its title. */
val SeerRequest.withdrawQuestion: String
    get() = (media?.title ?: w.thisTitle).let { if (seasons.isEmpty()) w.withdrawSure(it) else w.withdrawPart(seasonList(seasons), it) }

enum class RequestFilter(val key: String, val label: String) {
    ALL("", Strings.Common.all), PENDING("pending", w.waiting), APPROVED("approved", w.approved), DECLINED("declined", w.declined), WITHDRAWN("withdrawn", w.withdrawn);

    /** What the page says when there is none. */
    val none: String get() = when (this) { ALL -> w.none; PENDING -> w.noneWaiting; APPROVED -> w.noneApproved; DECLINED -> w.noneDeclined; WITHDRAWN -> w.noneWithdrawn }
}

/** Who asked for it. */
val SeerRequest.by: String get() = requestedBy.ifEmpty { w.someone }

/** Whether better versions replace the files of a title; the web app's copy is `betterChoices` in `components.jsx`. */
enum class Better(val key: String, val label: String, val hint: String, val words: String) {
    SETTINGS("", Strings.Quality.asInSettings, Strings.Better.inSettingsHint, Strings.Better.wordsInSettings),
    ON("on", Strings.Better.on, Strings.Better.onHint, Strings.Better.wordsOn),
    OFF("off", Strings.Better.off, Strings.Better.offHint, Strings.Better.wordsOff);

    companion object { fun of(m: Media) = entries.find { it.key == m.upgrades } ?: SETTINGS }
}

/** The qualities a title can have, best first in each; empty follows Settings. */
object Quality {
    private val words = Strings.Quality
    val choices = listOf(listOf("2160p"), listOf("2160p", "1080p"), listOf("1080p"), listOf("1080p", "720p"), listOf("720p"), listOf("720p", "480p"))

    fun name(list: List<String>) = list.joinToString(words.then)
    fun label(list: List<String>) = when (list.size) { 0 -> words.asInSettings; 1 -> words.only(list[0]); else -> name(list) }
    fun asInSettings(now: List<String>) = if (now.isEmpty()) words.asInSettings else words.asInSettingsNow(name(now))

    /** With the one in use among them when it is one of its own. */
    fun with(current: List<String>) = if (current.isEmpty() || current in choices) choices else listOf(current) + choices
}
