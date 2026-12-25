package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

/** `/api/update`: the latest release of seer. [server] means the server, which runs [current], is older. */
@Serializable
data class Update(val version: String = "", val url: String = "", val apk: String = "", val current: String = "", val server: Boolean = false) {
    /** What there is to update, for [user] of the app [app]. The app waits for the server, as they are released together. */
    fun news(user: User, app: String): UpdateNews? = when {
        server -> if (user.can(Permission.SETTINGS)) UpdateNews("server $version", Strings.Update.server(version), "", null) else null
        apk.isNotEmpty() && older(app, version) -> UpdateNews("app $version", Strings.Update.app(version), Strings.Update.appText(app), apk)
        else -> null
    }

    companion object {
        /** Only of releases: a debug build is installed beside them. */
        internal fun older(a: String, b: String): Boolean {
            val (x, y) = listOf(a, b).map { v -> v.split('.').map { it.toIntOrNull() ?: return false }.also { if (it.size != 3) return false } }
            return x.zip(y).firstOrNull { it.first != it.second }?.let { it.first < it.second } ?: false
        }
    }
}

/** With an [apk] it is a notice on Home, until that is put away: then the next one has another [key]. Without, it is only a line under System. */
data class UpdateNews(val key: String, val title: String, val text: String, val apk: String?)
