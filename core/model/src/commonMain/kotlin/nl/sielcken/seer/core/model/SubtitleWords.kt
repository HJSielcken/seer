package nl.sielcken.seer.core.model

private val w = Strings.Subtitles
private val markup = Regex("</?[a-z][^>\\n]*>|\\{\\\\[^}\\n]*\\}", RegexOption.IGNORE_CASE)

/** Formatting like <i> only distracts here. */
fun plainSubtitle(text: String): String = text.replace(markup, "")

private val empty = Regex("handler|^(subtitles?|text|forced|hi|sdh|cc)$", RegexOption.IGNORE_CASE)
private val marks = Regex("^(forced|foreign|hi|sdh|cc|cleaned|edited|default)$", RegexOption.IGNORE_CASE)
private val code = Regex("^[a-z]{2,3}(-[a-z]{2,4})?$", RegexOption.IGNORE_CASE)

/** What its name adds: of a file the label between the name of the video and the language, of a track its title. */
fun SubtitleItem.extra(videoPath: String): String {
    if (loose) return name
    if (source == "embedded") return if (empty.containsMatchIn(name) || name.equals(languageName(lang.ifEmpty { "und" }), true)) "" else name
    val video = videoPath.substringAfterLast('/').substringBeforeLast('.')
    val words = name.drop(video.length).split('.').drop(1).dropLast(1)
    return words.filter { !marks.matches(it) && !it.equals(lang, true) && !code.matches(it) }.joinToString(" ")
}

/** Where a subtitle comes from. */
fun subtitleSource(source: String): String =
    when (source) { "embedded" -> w.embedded; "sidecar" -> w.sidecar; "torrent" -> w.fromTorrent; "downloaded" -> w.downloaded; "cleaned" -> w.tagsRemoved.trimEnd('.'); "edited" -> w.edited; else -> source }

fun SubtitleItem.line(videoPath: String): String = dotted(
    subtitleSource(source),
    extra(videoPath), if (lines > 0) Count.lines(lines) else "", if (!text) w.images else "",
)

val SubtitleView.line: String
    get() = when {
        edited -> w.changed(tagged, Count.lines(cues.size)) + if (retimed > 0) " " + w.retimed(Count.lines(retimed)) else ""
        tagged == 0 -> if (!live) w.noTags else if (cleaned) w.tagsRemoved else w.noTagsYet
        cleaned -> w.cleaned(tagged, Count.lines(cues.size))
        tagged == 1 -> w.oneTag(tagged, Count.lines(cues.size))
        else -> w.tags(tagged, Count.lines(cues.size))
    }

val FoundSubtitle.key: String get() = "$provider $id"
val FoundSubtitle.releases: List<String> get() = release.split('\n').filter { it.isNotEmpty() }
val FoundSubtitle.sourceText: String get() = sourceName(source)

/** What it is for, in short. The full names show when it is open. */
val FoundSubtitle.madeFor: String
    get() {
        val names = releases
        fun with(text: String) = listOf(sourceText, text).filter { it.isNotEmpty() }.joinToString(", ")
        return when {
            names.size > 1 -> with(w.forReleases(names.size))
            group.isNotEmpty() -> with(group)
            names.size == 1 && names[0].length <= 30 -> names[0]
            else -> sourceText.ifEmpty { names.firstOrNull() ?: w.unknownRelease }
        }
    }
val FoundSubtitle.numbersText: String get() = dotted(if (hashMatch) w.madeFor else "", if (downloads > 0) Count.downloads(downloads) else "")
val FoundSubtitle.opinions: String
    get() = dotted(if (trusted) w.trusted else "", if (rating > 0) stars(rating) + (if (votes > 0) " (${Count.votes(votes)})" else "") else "")

/** Why it may not fit, or nothing. */
fun FoundSubtitle.doubt(movie: Boolean): String = listOf(
    if (uncertain) (if (movie) w.otherMovie else w.otherEpisode) else "", if (machineMade) w.machine else "", if (blocked) w.blocked else "",
).filter { it.isNotEmpty() }.joinToString(". ")
