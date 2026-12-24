package nl.sielcken.seer.core.model

private val w = Strings.Move

/** A file on its way to another title. [id] or [name] tells the server which one. */
class Movable(val path: String, val release: String = "", val id: Long = 0, val name: String = "") {
    val base get() = path.substringAfterLast('/')
}

/** The title files come from or go to. */
data class MovePlace(val type: String, val tmdbId: Long, val title: String, val year: Int) {
    val named get() = if (year > 0) "$title ($year)" else title
}

/** Where a file goes in a series. */
data class EpisodePlace(val season: Int, val episodes: List<Int>) {
    val keys get() = episodes.map { EpisodeKey(season, it) }
}

/** Reads what the name of a file says. */
object FileNames {
    private val ending = Regex("\\.(mkv|mp4|avi|m4v|m?2?ts|webm|mov|wmv|mpe?g)$", RegexOption.IGNORE_CASE)
    private val rest = Regex("[ (\\[-]+(s\\d{1,2}( ?-? ?e\\d+|\\b)|\\d{1,2}x\\d{2}|(19|20)\\d\\d\\b|2160p|1080[pi]|720p|480p|season \\d)", RegexOption.IGNORE_CASE)
    private val year = Regex("\\b(19|20)\\d\\d\\b")
    private val full = Regex("s(\\d{1,2})[ ._-]?e(\\d{1,3})(?:-?e(\\d{1,3}))?", RegexOption.IGNORE_CASE)
    private val short = Regex("\\b(\\d{1,2})x(\\d{2,3})\\b")

    /** The title and year of a release name. */
    fun guess(name: String): Pair<String, Int> {
        val words = name.replace(ending, "").replace(Regex("^\\[[^\\]]*\\]"), "").replace(Regex("[._]+"), " ")
        val at = rest.find(words)?.range?.first ?: -1
        return (if (at > 0) words.take(at) else words).trim() to (year.find(words.drop(1))?.value?.toInt() ?: 0)
    }

    /** The season and episodes of a file name. */
    fun episodes(path: String): EpisodePlace? {
        val m = path.substringAfterLast('/').let { full.find(it) ?: short.find(it) }?.groupValues ?: return null
        val first = m[2].toInt()
        val last = m.getOrNull(3)?.toIntOrNull() ?: first
        return EpisodePlace(m[1].toInt(), (first..maxOf(first, last)).toList())
    }
}

/** "season 2", "season 2, episode 5" or "3 episodes". */
fun placeText(keys: List<EpisodeKey>, whole: Boolean = false): String {
    val season = keys.map { it.season }.distinct().singleOrNull() ?: return Count.episodes(keys.size)
    return if (whole) seasonName(season).lowercase() else partOf(season, keys.map { it.episode }).lowercase()
}

/** "S2 E5. Title" of a file whose episode is known. */
fun EpisodePlace.label(target: MoveTarget): String {
    val title = target.episodes.find { it.season == season && it.episode == episodes[0] }?.title.orEmpty()
    return (if (season > 0) "S$season E${numbers(episodes)}" else w.special(numbers(episodes))) + ". " + title
}
