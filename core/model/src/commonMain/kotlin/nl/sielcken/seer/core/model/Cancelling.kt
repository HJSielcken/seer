package nl.sielcken.seer.core.model

private val w = Strings.Cancel

/** Cancelling downloads: one, a season or a whole series. seer would look for the same again, so the question is what happens next. */
class Cancelling(val items: List<Download>, val title: String, val about: String = "") {
    private val pack = items.size == 1 && items[0].isPack
    private val episodes = items.flatMap { d -> d.episodes.map { d.season to it } }.distinct().size

    /** Only what is downloaded automatically is looked for again. */
    val asks = items.any { it.auto }
    val note = if (pack && episodes > 1) w.allInOne(episodes) else ""
    val notAgain = w.notAgain(
        when {
            items[0].mediaType == MOVIE -> w.thisMovie
            episodes == 1 -> w.thisEpisode
            episodes > 1 -> w.theseEpisodes(episodes)
            else -> w.someEpisodes
        },
    )
    val another = if (items.size > 1) w.others else w.another
    val go = if (items.size > 1) w.goMany(items.size) else if (pack) w.goPack else w.go

    companion object {
        /** "2 downloads", or "1 season pack". */
        fun counted(items: List<Download>) = if (items.size == 1 && items[0].isPack) Strings.Downloads.onePack else Count.downloads(items.size)

        fun one(d: Download): Cancelling {
            val season = d.season ?: return Cancelling(listOf(d), w.one(d.mediaTitle.ifEmpty { w.thisDownload }))
            val name = seasonName(season).lowercase()
            return if (d.isPack) Cancelling(listOf(d), w.one(name), "${d.mediaTitle}, ${Strings.Downloads.onePack}")
            else Cancelling(listOf(d), w.one(episodeWords(d.episodes)), "${d.mediaTitle}, $name")
        }

        fun season(items: List<Download>, season: Int) =
            Cancelling(items, w.one(seasonName(season).lowercase()), "${items[0].mediaTitle}, ${counted(items)}")

        fun all(items: List<Download>) = if (items.size == 1) one(items[0])
            else Cancelling(items, w.allOf(items[0].mediaTitle), "${seasonsText(items.mapNotNull { it.season }.distinct())}, ${Count.downloads(items.size)}")
    }
}
