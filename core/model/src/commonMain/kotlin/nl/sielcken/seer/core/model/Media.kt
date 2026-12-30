package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** How every answer of the server is read: fields the app doesn't know are skipped, a null list is an empty one. */
val SeerJson = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
    encodeDefaults = true
    explicitNulls = false
}

/** What the server calls the two kinds of titles. */
const val MOVIE = "movie"
const val SERIES = "tv"

@Serializable
data class Links(val tmdb: String = "", val imdb: String = "", val jellyfin: String = "")

/** A title of the library, with what the list pages know about it. */
@Serializable
data class Media(
    val id: Long = 0,
    val type: String = MOVIE,
    val tmdbId: Long = 0,
    val title: String = "",
    val originalTitle: String = "",
    val originalLanguage: String = "",
    val runtime: Int = 0,
    val year: Int = 0,
    val overview: String = "",
    val posterPath: String = "",
    val backdropPath: String = "",
    val releaseDate: String = "",
    val monitored: Boolean = false,
    val hasFile: Boolean = false,
    val jellyfinId: String = "",
    val addedAt: String = "",
    val resolutions: List<String> = emptyList(),
    /** Whether better versions replace its files: the key of a [Better]. */
    val upgrades: String = "",
    val newEpisodes: String = "",
    val status: String = "",
    val episodeCount: Int = 0,
    val episodeFiles: Int = 0,
    val downloading: Int = 0,
    val links: Links = Links(),
    val genres: List<String> = emptyList(),
    val rating: Double = 0.0,
    val size: Long = 0,
    val missingSubtitles: Boolean = false,
)

@Serializable
data class Episode(
    val id: Long = 0,
    val mediaId: Long = 0,
    val season: Int = 0,
    val episode: Int = 0,
    val title: String = "",
    val airDate: String = "",
    val monitored: Boolean = false,
    val hasFile: Boolean = false,
    val runtime: Int = 0,
    /** The quality it is wanted in; empty follows its season. */
    val resolutions: List<String> = emptyList(),
)

/** What a search or a row of TMDB gives; with mediaId and status when it is in the library. */
@Serializable
data class Found(
    val type: String = MOVIE,
    val tmdbId: Long = 0,
    val title: String = "",
    val year: Int = 0,
    val overview: String = "",
    val posterPath: String = "",
    val backdropPath: String = "",
    val voteAverage: Double = 0.0,
    val mediaId: Long = 0,
    val status: String = "",
    val releaseDate: String = "",
    val requested: Boolean = false,
    /** Who somebody plays in it, on their own page. */
    val character: String = "",
)

@Serializable
data class FoundPage(val results: List<Found> = emptyList(), val totalPages: Int = 0, val personal: Boolean = false)

/** What somebody marked as a favorite, which Jellyfin keeps. Without [own] they have no account there. */
@Serializable
data class Favorites(val own: Boolean = false, val mediaIds: List<Long> = emptyList())

/** A title somebody hid for themselves. It may not be in the library. */
@Serializable
data class HiddenTitle(
    val type: String = MOVIE,
    val tmdbId: Long = 0,
    val title: String = "",
    val year: Int = 0,
    val posterPath: String = "",
    val hiddenAt: String = "",
)

@Serializable
data class HomeRow(val key: String = "", val title: String = "", val results: List<Found> = emptyList())

@Serializable
data class MediaFile(
    val id: Long = 0,
    val mediaId: Long = 0,
    val season: Int? = null,
    val episode: Int? = null,
    /** Every episode in it. A double episode has two. */
    val episodes: List<EpisodeKey> = emptyList(),
    val path: String = "",
    val size: Long = 0,
    val release: String = "",
    val resolution: String = "",
    val addedAt: String = "",
    val subtitles: Map<String, String> = emptyMap(),
    val subsCheckedAt: String? = null,
    val found: Boolean = false,
    /** The torrent that comes in, when it is the video of one and not a file of the library. */
    val stream: String = "",
) {
    /** Where its subtitles are. */
    val base get() = if (stream.isEmpty()) "/files/$id" else "/streams/$stream"
}

@Serializable
data class ReleaseDates(
    val cinema: String = "",
    val digital: String = "",
    val physical: String = "",
    val searchFrom: String = "",
    val estimated: Boolean = false,
)

@Serializable
data class WhyCount(val reason: String = "", val count: Int = 0)

@Serializable
data class Outcome(
    val season: Int = 0,
    val episodes: List<Int> = emptyList(),
    val found: Int = 0,
    val reasons: List<WhyCount> = emptyList(),
    val failed: List<String> = emptyList(),
)

@Serializable
data class MissingSearch(
    val busy: Boolean = false,
    val space: Boolean = false,
    val next: String? = null,
    val outcomes: List<Outcome> = emptyList(),
)

/** `/api/media/{id}`: a title of the library with everything its page shows. */
@Serializable
data class MediaPage(
    val media: Media = Media(),
    val episodes: List<Episode> = emptyList(),
    val downloads: List<Download> = emptyList(),
    val files: List<MediaFile> = emptyList(),
    val releases: ReleaseDates? = null,
    val search: MissingSearch? = null,
    val defaultResolutions: List<String> = emptyList(),
    /** The quality of the seasons that have their own; the others follow the series. */
    val seasonResolutions: Map<Int, List<String>> = emptyMap(),
    val subtitleLanguages: List<String> = emptyList(),
    val canFindSubtitles: Boolean = false,
)

@Serializable
data class Genre(val name: String = "")

@Serializable
data class CastMember(val id: Long = 0, val name: String = "", val character: String = "", val profile_path: String? = null)

@Serializable
data class Provider(val provider_name: String = "", val logo_path: String? = null)

@Serializable
data class Providers(val link: String = "", val flatrate: List<Provider> = emptyList())

/** Somebody who worked on a title. */
@Serializable
data class PersonRef(val id: Long = 0, val name: String = "")

@Serializable
data class Rich(
    val cast: List<CastMember> = emptyList(),
    val directedBy: List<PersonRef> = emptyList(),
    val trailer: String = "",
    val providers: Providers? = null,
    val certification: String = "",
    val recommendations: List<Found> = emptyList(),
    val similar: List<Found> = emptyList(),
)

@Serializable
data class CollectionRef(val id: Long = 0, val name: String = "")

@Serializable
data class SeasonSummary(
    val season_number: Int = 0,
    val name: String = "",
    val episode_count: Int = 0,
    val air_date: String? = null,
)

@Serializable
data class NextEpisode(
    val air_date: String? = null,
    val season_number: Int = 0,
    val episode_number: Int = 0,
    val name: String = "",
)

/** What TMDB says of a movie or a series: one shape for both, as the page shows them alike. */
@Serializable
data class ExternalIds(val imdb_id: String = "")

@Serializable
data class TmdbTitle(
    val id: Long = 0,
    val title: String = "",
    val name: String = "",
    val original_title: String = "",
    val original_name: String = "",
    val original_language: String = "",
    val overview: String = "",
    val tagline: String = "",
    val release_date: String? = null,
    val first_air_date: String? = null,
    val runtime: Int = 0,
    val episode_run_time: List<Int> = emptyList(),
    val poster_path: String? = null,
    val backdrop_path: String? = null,
    val status: String = "",
    val imdb_id: String = "",
    val external_ids: ExternalIds = ExternalIds(),
    val vote_average: Double = 0.0,
    val vote_count: Int = 0,
    val genres: List<Genre> = emptyList(),
    val networks: List<Genre> = emptyList(),
    val number_of_seasons: Int = 0,
    val number_of_episodes: Int = 0,
    val seasons: List<SeasonSummary> = emptyList(),
    val next_episode_to_air: NextEpisode? = null,
    val belongs_to_collection: CollectionRef? = null,
    val rich: Rich = Rich(),
    val digitalRelease: String = "",
    val physicalRelease: String = "",
) {
    val shownTitle get() = title.ifEmpty { name }
    val date get() = (release_date ?: first_air_date).orEmpty()
}

@Serializable
data class InLibrary(val media: Media = Media(), val episodes: List<Episode> = emptyList())

/** `/api/tmdb/{movie|tv}/{id}`. */
@Serializable
data class TmdbPage(val movie: TmdbTitle? = null, val show: TmdbTitle? = null, val library: InLibrary? = null) {
    val title get() = movie ?: show
}

@Serializable
data class CollectionFollow(val tmdbId: Long = 0, val name: String = "", val followedBy: String = "")

/** `/api/collections/of/{id}`: the movies made with this one. */
@Serializable
data class MovieCollection(
    val id: Long = 0,
    val name: String = "",
    val parts: List<Found> = emptyList(),
    val followed: Boolean = false,
    val followedBy: String = "",
)

@Serializable
data class CalendarEntry(
    val date: String = "",
    val kind: String = "",
    val mediaId: Long = 0,
    val mediaType: String = MOVIE,
    val title: String = "",
    val season: Int = 0,
    val episode: Int = 0,
    val episodes: Int = 0,
    val episodeTitle: String = "",
    val posterPath: String = "",
    val backdropPath: String = "",
    val hasFile: Boolean = false,
    val resolution: String = "",
    val monitored: Boolean = false,
)

@Serializable
data class Entries(val entries: List<CalendarEntry> = emptyList())
