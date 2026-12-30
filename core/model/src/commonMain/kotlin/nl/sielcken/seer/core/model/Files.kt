package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

@Serializable
data class EpisodeKey(val season: Int = 0, val episode: Int = 0)

@Serializable
data class ExtraFile(val path: String = "", val size: Long = 0)

@Serializable
data class ManagedFile(
    val id: Long = 0,
    val path: String = "",
    val release: String = "",
    val size: Long = 0,
    val episodes: List<EpisodeKey> = emptyList(),
    val extras: List<ExtraFile> = emptyList(),
    val missing: Boolean = false,
)

@Serializable
data class ManagedTorrent(
    val name: String = "",
    val size: Long = 0,
    val fileIds: List<Long> = emptyList(),
    val shared: Boolean = false,
)

/** The file Jellyfin has for a movie seer has no file of. */
@Serializable
data class JellyfinFile(
    val path: String = "",
    val id: Long = 0,
    val size: Long = 0,
    val tmdbId: Long = 0,
    val mediaId: Long = 0,
    val title: String = "",
    val year: Int = 0,
    val only: Boolean = false,
)

/** `/api/media/{id}/files`. */
@Serializable
data class ManagedFiles(
    val files: List<ManagedFile> = emptyList(),
    val unknown: List<EpisodeKey> = emptyList(),
    val torrents: List<ManagedTorrent> = emptyList(),
    val torrentError: String = "",
    val jellyfin: JellyfinFile? = null,
)

@Serializable
data class DeleteFiles(
    val files: List<Long> = emptyList(),
    val stopSeasons: List<Int> = emptyList(),
    val removeTitle: Boolean = false,
)

@Serializable
data class DeletedFiles(
    val deleted: Int = 0,
    val torrents: Int = 0,
    val removed: Boolean = false,
    val problems: List<String> = emptyList(),
)

@Serializable
data class MoveFile(val id: Long = 0, val name: String = "", val season: Int = 0, val episodes: List<Int> = emptyList())

@Serializable
data class Move(
    val type: String = MOVIE,
    val tmdbId: Long = 0,
    val files: List<MoveFile> = emptyList(),
    val replace: Boolean = false,
    val search: Boolean = false,
    val removeTitle: Boolean = false,
)

@Serializable
data class Moved(
    val mediaId: Long = 0,
    val moved: Int = 0,
    val removed: Boolean = false,
    val problems: List<String> = emptyList(),
)

@Serializable
data class TargetEpisode(
    val season: Int = 0,
    val episode: Int = 0,
    val title: String = "",
    val hasFile: Boolean = false,
)

@Serializable
data class MoveTarget(
    val mediaId: Long = 0,
    val hasFile: Boolean = false,
    val episodes: List<TargetEpisode> = emptyList(),
)

/** A subtitle track a file has: inside the video, or beside it. */
@Serializable
data class SubtitleItem(
    val key: String = "",
    val lang: String = "",
    val source: String = "",
    val name: String = "",
    val hi: Boolean = false,
    val forced: Boolean = false,
    val text: Boolean = false,
    val lines: Int = 0,
    val downloaded: Boolean = false,
    val loose: Boolean = false,
)

@Serializable
data class BlockedSubtitle(
    val hash: String = "",
    val lang: String = "",
    val name: String = "",
    val provider: String = "",
    val release: String = "",
)

@Serializable
data class SubtitlePart(val text: String = "", val removed: Boolean = false)

@Serializable
data class Cue(
    val start: String = "",
    val text: String = "",
    val clean: String? = null,
    val parts: List<SubtitlePart> = emptyList(),
    val kept: Boolean = false,
)

@Serializable
data class SubtitleView(
    val name: String = "",
    val reading: Boolean = false,
    val progress: Double = 0.0,
    val hi: Boolean = false,
    val tagged: Int = 0,
    val cleaned: Boolean = false,
    val edited: Boolean = false,
    val retimed: Int = 0,
    /** A track in a torrent that comes in: [cues] are those so far, and cleaning goes for the later ones too. */
    val live: Boolean = false,
    val cues: List<Cue> = emptyList(),
)

@Serializable
data class FoundSubtitle(
    val provider: String = "",
    val id: String = "",
    val release: String = "",
    val language: String = "",
    val hearingImpaired: Boolean = false,
    val hashMatch: Boolean = false,
    val rating: Double = 0.0,
    val votes: Int = 0,
    val downloads: Int = 0,
    val trusted: Boolean = false,
    val machineMade: Boolean = false,
    val uncertain: Boolean = false,
    val forced: Boolean = false,
    val pageUrl: String = "",
    val score: Double = 0.0,
    val blocked: Boolean = false,
    val source: String = "",
    val group: String = "",
)

@Serializable
data class SubtitleSearch(
    val subtitles: List<FoundSubtitle> = emptyList(),
    val errors: List<String> = emptyList(),
    val sites: Int = 0,
    val waiting: List<String> = emptyList(),
)

/** `/api/files/{id}/subtitles`. */
@Serializable
data class FileSubtitles(val items: List<SubtitleItem> = emptyList(), val blocked: List<BlockedSubtitle> = emptyList())
