package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

/** What qBittorrent says of a download right now. */
@Serializable
data class Torrent(
    val hash: String = "",
    val name: String = "",
    val state: String = "",
    val progress: Double = 0.0,
    val size: Long = 0,
    val dlspeed: Long = 0,
    val upspeed: Long = 0,
    val eta: Long = 0,
    val num_seeds: Int = 0,
    val num_leechs: Int = 0,
    val ratio: Double = 0.0,
    val downloaded: Long = 0,
    val force_start: Boolean = false,
    val priority: Int = 0,
    val category: String = "",
    val save_path: String = "",
    val content_path: String = "",
    val added_on: Long = 0,
)

@Serializable
data class Download(
    val id: Long = 0,
    val mediaId: Long = 0,
    val season: Int? = null,
    val episodes: List<Int> = emptyList(),
    val title: String = "",
    val indexer: String = "",
    val infoHash: String = "",
    val size: Long = 0,
    val resolution: String = "",
    val score: Int = 0,
    val status: String = "",
    val progress: Double = 0.0,
    val eta: Long = 0,
    val savePath: String = "",
    val contentPath: String = "",
    val error: String = "",
    val addedAt: String = "",
    val updatedAt: String = "",
    val strikes: Int = 0,
    val upgrade: Boolean = false,
    val mediaTitle: String = "",
    val mediaType: String = "",
    val posterPath: String = "",
    val backdropPath: String = "",
    val mediaYear: Int = 0,
    val tmdbId: Long = 0,
    val auto: Boolean = false,
    val live: Torrent? = null,
)

@Serializable
data class TorrentFile(
    val name: String = "",
    val size: Long = 0,
    val progress: Double = 0.0,
    val priority: Int = 0,
    val availability: Double = 0.0,
    val kind: String = "",
    val episodes: List<Int> = emptyList(),
    /** In the library already, while the rest downloads. */
    val ready: Boolean = false,
)

@Serializable
data class Transfer(
    val dl_info_speed: Long = 0,
    val up_info_speed: Long = 0,
    val dl_rate_limit: Long = 0,
    val up_rate_limit: Long = 0,
    val connection_status: String = "",
)

/** A title whose download failed while nothing replaced it. */
@Serializable
data class Attention(
    val mediaId: Long = 0,
    val title: String = "",
    val posterPath: String = "",
    val season: Int? = null,
    val episodes: List<Int> = emptyList(),
    val downloads: List<Long> = emptyList(),
    val why: String = "",
)

@Serializable
data class BlockedRelease(
    val hash: String = "",
    val name: String = "",
    val title: String = "",
    val reason: String = "",
    val createdAt: String = "",
    val mediaId: Long = 0,
    val mediaTitle: String = "",
    val mediaYear: Int = 0,
    val posterPath: String = "",
    val only: Boolean = false,
)

@Serializable
data class HistoryRelease(
    val name: String = "",
    val season: Int? = null,
    val episodes: List<Int> = emptyList(),
    val resolution: String = "",
    val source: String = "",
    val codec: String = "",
    val note: String = "",
)

@Serializable
data class HistoryFile(val name: String = "", val size: Long = 0)

@Serializable
data class HistoryDownload(
    val id: Long = 0,
    val indexer: String = "",
    val infoHash: String = "",
    val size: Long = 0,
    val status: String = "",
    val error: String = "",
    val addedAt: String = "",
    val updatedAt: String = "",
    val files: List<HistoryFile> = emptyList(),
    val blocked: Boolean = false,
)

@Serializable
data class HistoryLine(
    val id: Long = 0,
    val at: String = "",
    val kind: String = "",
    val mediaId: Long = 0,
    val title: String = "",
    val detail: String = "",
    val posterPath: String = "",
    val release: HistoryRelease? = null,
    val download: HistoryDownload? = null,
)

/** Another site that has the same release. */
@Serializable
data class Place(val indexer: String = "", val infoUrl: String = "")

/** What the server read from the name of a release. */
@Serializable
data class ReleaseInfo(
    val title: String = "",
    val year: Int = 0,
    val resolution: String = "",
    val source: String = "",
    val codec: String = "",
    val seasons: List<Int> = emptyList(),
    val episodes: List<Int> = emptyList(),
    val languages: List<String> = emptyList(),
    val multi: Boolean = false,
    val dubbed: Boolean = false,
)

@Serializable
data class Release(
    val title: String = "",
    val indexer: String = "",
    val infoHash: String = "",
    val magnet: String = "",
    val torrentUrl: String = "",
    val pageUrl: String = "",
    val infoUrl: String = "",
    val also: List<Place> = emptyList(),
    val size: Long = 0,
    val seeders: Int = 0,
    val leechers: Int = 0,
    val imdbId: String = "",
    val resolution: String = "",
    val season: Int = 0,
    val episode: Int = 0,
    val info: ReleaseInfo = ReleaseInfo(),
    val score: Int = 0,
    val mbPerHour: Int = 0,
    val rejected: List<String> = emptyList(),
)

/** One line of a search that answers in parts: the results so far, and the sites still asked. */
@Serializable
data class ReleaseSearch(
    val releases: List<Release> = emptyList(),
    val errors: List<String> = emptyList(),
    val sites: Int = 0,
    val waiting: List<String> = emptyList(),
    /** How many files are in the way of a new one. */
    val current: Int = 0,
)
