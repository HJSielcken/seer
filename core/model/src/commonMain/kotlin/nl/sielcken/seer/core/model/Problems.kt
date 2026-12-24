package nl.sielcken.seer.core.model

private val w = Strings.Problems

enum class ProblemKind(val key: String, val label: String) {
    AUDIO("audio", w.audio), SUBTITLES("subtitles", w.subtitles), VIDEO("video", w.video), OTHER("other", w.other);

    companion object { fun name(key: String) = entries.find { it.key == key }?.label ?: key }
}

val Problem.isOpen get() = status == "open"
val Problem.where: String get() = season?.let { episodeCode(it, episode) }.orEmpty()

/** "Movie S01E02 · Wrong audio". */
val Problem.about: String get() = dotted(listOf(media?.title.orEmpty(), where).filter { it.isNotEmpty() }.joinToString(" "), ProblemKind.name(kind))

enum class ProblemFilter(val label: String, val none: String, val fits: (Problem, User) -> Boolean) {
    OPEN(w.open, w.noneOpen, { p, _ -> p.isOpen }),
    SOLVED(w.solved, w.noneSolved, { p, _ -> p.status == "solved" }),
    MINE(w.byMe, w.none, { p, u -> p.userId == u.id }),
    ALL(Strings.Common.all, w.none, { _, _ -> true }),
}
