package nl.sielcken.seer.core.model

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull

private val w = Strings.Settings
private val f = Strings.Form
private val connection = listOf(f.url, f.username, f.password)

/** What sections of Settings stand under, in order. */
enum class SettingsGroup(val label: String) { DOWNLOADS(w.groupDownloads), WATCHING(w.groupWatching), PEOPLE(w.groupPeople), SEER(w.groupSeer) }

/** The sections of Settings, in order. [terms] are the names of the settings inside, to find them by. */
enum class SettingsSection(val key: String, val group: SettingsGroup, val label: String, val terms: List<String>) {
    QUALITY(
        "quality", SettingsGroup.DOWNLOADS, w.quality,
        listOf(
            f.movieResolutions, f.seriesResolutions, f.moviesMin, f.moviesMax, f.seriesMin, f.seriesMax, f.goodSize, f.languages, f.upgrades, f.minSeeders, f.preferX265,
            f.preferredWords, f.blockedWords, f.waitDigital, f.searchEvery, f.feedEvery,
        ),
    ),
    INDEXERS("indexers", SettingsGroup.DOWNLOADS, w.indexers, listOf("YTS", "EZTV", "The Pirate Bay", "LimeTorrents", "1337x", "RuTracker", f.solver, "Byparr", "Cloudflare", "Torznab", "Jackett", "Prowlarr", f.baseUrl)),
    QBITTORRENT("qbittorrent", SettingsGroup.DOWNLOADS, w.qbittorrent, connection + listOf(f.movieCategory, f.seriesCategory, f.moviesFolder, f.seriesFolder)),
    IMPORT("import", SettingsGroup.DOWNLOADS, w.importing, listOf(f.moviesLibrary, f.seriesLibrary, f.differentPaths, f.rename, f.removeAfter, f.strikes, f.keepFree, f.blockedExtensions)),
    SUBTITLES("subtitles", SettingsGroup.DOWNLOADS, w.subtitles, listOf(f.findAfter, f.subtitleLanguages, "SubVault", "YIFY Subtitles", f.openSubtitles, f.noHi, f.betterSubtitles)),
    JELLYFIN("jellyfin", SettingsGroup.WATCHING, w.jellyfin, listOf(f.url, f.apiKey, f.publicLinks, f.importNow)),
    PLAY("play", SettingsGroup.WATCHING, w.play, listOf("Chromecast", Strings.Users.castName, f.tvs, f.castOn, f.tvMissing, f.tvAddresses, f.castApp, f.streamsOn, f.streamsMore, f.streamsBuffer, f.streamsMost, f.streamsLimits, f.streamsPort)),
    USERS("users", SettingsGroup.PEOPLE, w.users, listOf(f.newUsersCan, f.weeklyLimit, f.allowed)),
    EMAIL("email", SettingsGroup.PEOPLE, w.email, listOf(f.emailOn, f.host, f.port, f.username, f.password, f.smtps, f.insecure, f.fromAddress, f.sendTestEmail)),
    WEBHOOKS("webhooks", SettingsGroup.PEOPLE, w.webhooks, listOf("Discord", "ntfy", "Gotify", "JSON", f.appToken, f.sendFor)),
    GENERAL("general", SettingsGroup.SEER, w.general, listOf(f.publicUrl, f.backup)),
    TMDB("tmdb", SettingsGroup.SEER, w.tmdb, listOf(f.tmdbKey, f.language, f.region)),
    ARR("arr", SettingsGroup.SEER, w.arr, listOf("Sonarr", "Radarr")),
    CLAUDE("claude", SettingsGroup.SEER, w.claude, listOf(f.claudeOn, "MCP", f.connectedApps, f.disconnect)),
    ;

    companion object {
        fun of(key: String): SettingsSection? = entries.find { it.key == key }

        /** The sections [words] could mean, each with the settings inside that match. */
        fun find(words: String): List<Pair<SettingsSection, List<String>>> {
            val q = words.trim()
            if (q.isEmpty()) return entries.map { it to emptyList() }
            return entries.map { s -> s to s.terms.filter { it.contains(q, true) } }.filter { (s, found) -> found.isNotEmpty() || s.label.contains(q, true) }
        }
    }
}

// The settings are what the server sends and gets back whole, so values are read by their path, such as tmdb.apiKey.

fun JsonElement?.at(path: String): JsonElement? = path.split('.').fold(this) { value, key ->
    when (value) { is JsonObject -> value[key]; is JsonArray -> key.toIntOrNull()?.let(value::getOrNull); else -> null }
}
fun JsonElement?.text(path: String): String = (at(path) as? JsonPrimitive)?.contentOrNull.orEmpty()
fun JsonElement?.on(path: String): Boolean = (at(path) as? JsonPrimitive)?.booleanOrNull ?: false
fun JsonElement?.number(path: String): Double = (at(path) as? JsonPrimitive)?.doubleOrNull ?: 0.0
fun JsonElement?.texts(path: String): List<String> = (at(path) as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }.orEmpty()
fun JsonElement?.items(path: String): List<JsonElement> = (at(path) as? JsonArray).orEmpty()

/** The same settings with another value at [path]. */
fun JsonElement?.with(path: String, value: JsonElement): JsonElement {
    val key = path.substringBefore('.')
    val rest = path.substringAfter('.', "")
    val i = key.toIntOrNull()
    if (i != null && this is JsonArray) return JsonArray(mapIndexed { at, old -> if (at == i) (if (rest.isEmpty()) value else old.with(rest, value)) else old })
    val old = this as? JsonObject ?: JsonObject(emptyMap())
    return JsonObject(old + (key to if (rest.isEmpty()) value else old[key].with(rest, value)))
}

/** What to say at a setting that is filled in in .env and so can't be changed here, or nothing. */
fun JsonElement?.fixed(path: String): String? = ((at("fromEnv") as? JsonObject)?.get(path) as? JsonPrimitive)?.contentOrNull?.let(w::fromEnv)

private fun JsonElement?.envList(path: String) = (at("listsFromEnv") as? JsonObject)?.get(path)

/** What .env puts in the list at [path], which can't be taken out here. */
fun JsonElement?.kept(path: String): List<String> = envList(path).texts("items")

/** What to say under a list with items from .env, or nothing. [name] is how an item is called. */
fun JsonElement?.keptBy(path: String, name: (String) -> String = { it }): String? =
    kept(path).ifEmpty { null }?.let { w.itemsFromEnv(it.joinToString(", ", transform = name), envList(path).text("name")) }

/** Nothing is the same as an empty value here: the server leaves those out. */
fun sameSetting(a: JsonElement?, b: JsonElement?) = (a ?: JsonNull) == (b ?: JsonNull)

/** How a section is doing. Only what seer tested is OK or BAD; what is on but untested is ON. */
enum class SectionState { OK, BAD, ON, OFF }

val SystemStatus?.failing: List<IndexerHealth> get() = this?.indexers.orEmpty().filter { it.status == "failing" }

fun SettingsSection.state(s: JsonElement, system: SystemStatus?): Pair<SectionState, String> {
    val check = system?.checks?.find { it.name == label }
    val checked = if (check == null) SectionState.OFF to w.checking else (if (check.ok) SectionState.OK else SectionState.BAD) to check.problem.ifEmpty { check.detail }
    fun switched(path: String, text: String) = if (s.on(path)) SectionState.ON to text else SectionState.OFF to w.off
    return when (this) {
        SettingsSection.GENERAL -> s.text("notify.seerUrl").let { if (it.isEmpty()) SectionState.OFF to w.noAddress else SectionState.ON to it }
        SettingsSection.QUALITY ->
            SectionState.ON to w.qualityState(s.texts("profile.resolutions").firstOrNull() ?: w.nothing, s.texts("profile.tvResolutions").firstOrNull() ?: w.theSame)
        SettingsSection.INDEXERS -> when {
            system == null -> SectionState.OFF to w.checking
            system.failing.isNotEmpty() -> SectionState.BAD to system.failing.joinToString(" ") { "${it.name}: ${it.trouble}" }
            system.indexers.isEmpty() -> SectionState.BAD to w.noneFinds
            else -> (if (system.indexers.all { it.status == "ok" }) SectionState.OK else SectionState.ON) to w.inUse(system.indexers.size)
        }
        SettingsSection.IMPORT -> {
            val broken = system?.disks?.find { it.error.isNotEmpty() }
            val full = system?.disks?.find { it.low }
            when {
                system == null -> SectionState.OFF to w.checking
                broken != null -> SectionState.BAD to "${broken.path}: ${broken.error}"
                full != null -> SectionState.BAD to w.diskFull(full.path)
                system.disks.isEmpty() -> SectionState.BAD to w.noFolders
                else -> SectionState.OK to s.text("paths.moviesLibrary").ifEmpty { w.noMovies } + ", " + s.text("paths.tvLibrary").ifEmpty { w.noSeries }
            }
        }
        SettingsSection.SUBTITLES -> if (s.on("subtitles.enabled")) checked else SectionState.OFF to w.off
        SettingsSection.PLAY -> SectionState.ON to if (s.on("play.cast")) w.playBoth else w.playOwn
        SettingsSection.USERS -> s.number("users.weeklyLimit").toInt().let { SectionState.ON to if (it > 0) w.weekly(Count.requests(it)) else w.noLimit }
        SettingsSection.EMAIL -> switched("notify.email.enabled", w.through(s.text("notify.email.host").ifEmpty { w.noServer }))
        SettingsSection.WEBHOOKS -> s.items("notify.webhooks").size.let { if (it > 0) SectionState.ON to w.setUp(it) else SectionState.OFF to w.none }
        SettingsSection.CLAUDE -> switched("mcp.enabled", w.on)
        SettingsSection.ARR -> SectionState.OFF to w.moveOver
        SettingsSection.QBITTORRENT, SettingsSection.JELLYFIN, SettingsSection.TMDB -> checked
    }
}

/** What a section can't do without, or nothing. */
fun SettingsSection.missing(s: JsonElement, system: SystemStatus?): String? = when (this) {
    SettingsSection.INDEXERS -> w.warnIndexers.takeIf { system != null && system.indexers.isEmpty() }
    SettingsSection.QBITTORRENT -> w.warnQbittorrent.takeIf { s.text("qbittorrent.url").isEmpty() }
    SettingsSection.IMPORT -> listOfNotNull(
        Strings.Count.movies.takeIf { s.text("paths.moviesLibrary").isEmpty() }, Strings.Types.series.lowercase().takeIf { s.text("paths.tvLibrary").isEmpty() },
    ).let { if (it.isEmpty()) null else w.warnFolder(listed(it)) }
    SettingsSection.JELLYFIN -> w.warnJellyfin.takeIf { s.text("jellyfin.url").isEmpty() }
    SettingsSection.TMDB -> w.warnTmdb.takeIf { s.text("tmdb.apiKey").isEmpty() }
    SettingsSection.EMAIL -> w.warnEmail.takeIf { s.on("notify.email.enabled") && s.text("notify.email.host").isEmpty() }
    else -> null
}

/** What can be downloaded, best first, with what each needs compared to 1080p (goodRatio in internal/release). */
val RESOLUTIONS = mapOf("2160p" to 3.0, "1080p" to 1.0, "720p" to .5, "576p" to .25, "480p" to .25)

/** Megabytes as gigabytes, without zeros at the end: 1500 is "1.5 GB". */
fun gigabytes(mb: Double, digits: Int = 1): String = fixed(mb / 1000, digits).let { if ('.' in it) it.trimEnd('0').trimEnd('.') else it } + " GB"
