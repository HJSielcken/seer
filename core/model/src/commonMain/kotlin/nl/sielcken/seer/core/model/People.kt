package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

@Serializable
data class User(
    val id: String = "",
    val name: String = "",
    val admin: Boolean = false,
    val jellyfinAdmin: Boolean = false,
    val disabled: Boolean = false,
    val gone: Boolean = false,
    val permissions: List<String> = emptyList(),
    val email: String = "",
    val notifyEvents: List<String> = emptyList(),
    val notifyAll: Boolean = false,
    val autoApprove: Boolean = false,
    val createdAt: String = "",
    val lastSeen: String? = null,
) {
    /** Mirrors the server's permission check. */
    fun can(permission: String?) =
        permission == null || admin || permission in permissions || Permission.ADMIN in permissions
}

object Permission {
    const val ADMIN = "admin"
    const val REQUEST = "request"
    const val AUTO_APPROVE = "auto_approve"
    const val REQUESTS = "manage_requests"
    const val LIBRARY = "manage_library"
    const val DOWNLOADS = "manage_downloads"
    const val SETTINGS = "manage_settings"
    const val USERS = "manage_users"
    const val WATCH = "watch"
    const val CAST = "cast"
    const val STREAM = "stream"
}

/** `/api/auth/me`. Without a login (SEER_NO_LOGIN) loginRequired is false. Errors are reported to [sentryDsn], if the server has one. [streams] is whether it streams torrents. */
@Serializable
data class Session(val user: User? = null, val loginRequired: Boolean = true, val jellyfin: Boolean = true, val sentryDsn: String? = null, val streams: Boolean = false)

@Serializable
data class SeerRequest(
    val id: Long = 0,
    val mediaId: Long = 0,
    val seasons: List<Int> = emptyList(),
    val monitor: String = "",
    val requestedBy: String = "",
    val userId: String = "",
    val status: String = "",
    val decidedBy: String = "",
    val reason: String = "",
    val createdAt: String = "",
    val media: Media? = null,
)

/** What withdrawing a request would do. */
@Serializable
data class Withdrawal(
    val stops: Boolean = false,
    val seasons: List<Int> = emptyList(),
    val others: List<String> = emptyList(),
    val downloads: Int = 0,
)

@Serializable
data class Problem(
    val id: Long = 0,
    val mediaId: Long = 0,
    val season: Int? = null,
    val episode: Int? = null,
    val kind: String = "",
    val text: String = "",
    val userId: String = "",
    val userName: String = "",
    val tell: Boolean = false,
    val status: String = "",
    val answer: String = "",
    val answeredBy: String = "",
    val answeredAt: String? = null,
    val createdAt: String = "",
    val media: Media? = null,
)

/** A title Clean up suggests, or one somebody kept. */
@Serializable
data class Suggestion(
    val media: Media = Media(),
    val reason: String = "",
    val files: Int = 0,
    val size: Long = 0,
    val lastWatched: String? = null,
    val since: String? = null,
    val watchedBy: List<String> = emptyList(),
    val waiting: List<String> = emptyList(),
    val keptBy: String = "",
)

@Serializable
data class Check(val name: String = "", val ok: Boolean = false, val detail: String = "", val problem: String = "")

@Serializable
data class Disk(
    val path: String = "",
    val free: Long = 0,
    val total: Long = 0,
    val error: String = "",
    val low: Boolean = false,
    val minFree: Long = 0,
)

@Serializable
data class IndexerHealth(
    val name: String = "",
    val movies: Boolean = false,
    val tv: Boolean = false,
    val lastOk: String? = null,
    val lastError: String = "",
    val lastErrorAt: String? = null,
    val trouble: String = "",
    val lastResults: Int = 0,
    val lastDuration: String = "",
    val status: String = "",
)

@Serializable
data class SystemStatus(
    val version: String = "",
    val go: String = "",
    val started: String = "",
    val dbSize: Long = 0,
    val checks: List<Check> = emptyList(),
    val indexers: List<IndexerHealth> = emptyList(),
    val disks: List<Disk> = emptyList(),
    val counts: Map<String, Int> = emptyMap(),
    val problems: Int = 0,
)

@Serializable
data class LogLine(val time: String = "", val level: String = "", val message: String = "", val attrs: String = "")

/** An app connected through the MCP server. */
@Serializable
data class Connection(
    val id: Long = 0,
    val user: String = "",
    val client: String = "",
    val createdAt: String = "",
    val usedAt: String = "",
)

typealias SettingsJson = JsonObject
