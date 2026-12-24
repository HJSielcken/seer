package nl.sielcken.seer.core.model

private val w = Strings.Cleanup

enum class CleanupFilter(val label: String, val fits: (Suggestion) -> Boolean) {
    ALL(w.all, { it.keptBy.isEmpty() }),
    WATCHED(w.watched, { it.keptBy.isEmpty() && it.reason == "watched" }),
    UNUSED(w.unused, { it.keptBy.isEmpty() && it.reason == "unused" }),
    KEPT(w.kept, { it.keptBy.isNotEmpty() }),
}

/** Why it could go, and who kept it. */
fun Suggestion.why(format: Format): String {
    val last = lastWatched?.let(format::day)
    val why = when {
        reason == "watched" -> listed(watchedBy).let { if (last == null) w.watchedBy(it) else w.watchedByLast(it, last) }
        last != null -> w.lastWatched(last)
        else -> w.nobody(format.day(since))
    }
    return if (keptBy.isEmpty()) why else "$why ${w.keptBy(keptBy)}"
}

/** Who asked for it and didn't watch it yet. */
val Suggestion.waitingText: String get() = when (waiting.size) { 0 -> ""; 1 -> w.requestedOne(waiting[0]); else -> w.requestedMany(listed(waiting)) }
