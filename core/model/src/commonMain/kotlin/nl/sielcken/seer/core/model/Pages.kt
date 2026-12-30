package nl.sielcken.seer.core.model

/** The pages of seer, in the order both apps list them. [icon] names a drawing of [SeerIcons]. */
enum class Page(val path: String, val label: String, val icon: String, val words: String, val permission: String? = null, val manage: Boolean = false) {
    WEEK("/", Strings.Pages.week, "home", "continue watching coming up this week discover popular"),
    LIBRARY("/library", Strings.Pages.library, "library", "movies series missing searching"),
    FAVORITES("/favorites", Strings.Pages.favorites, "heart", "favourites liked loved starred"),
    SEARCH("/search", Strings.Pages.search, "search", "find request"),
    CALENDAR("/calendar", Strings.Pages.calendar, "calendar", "upcoming episodes releases"),

    // From here on it is about getting and keeping things.
    REQUESTS("/requests", Strings.Pages.requests, "requests", "approve decline", manage = true),
    PROBLEMS("/problems", Strings.Pages.problems, "warn", "report audio subtitles video broken", manage = true),
    DOWNLOADS("/downloads", Strings.Pages.downloads, "activity", "activity torrents history queue", Permission.DOWNLOADS, true),
    CLEANUP("/cleanup", Strings.Pages.cleanup, "trash", "disk space watched delete old unused", Permission.LIBRARY, true),
    USERS("/users", Strings.Pages.users, "users", "people permissions", Permission.USERS, true),
    SYSTEM("/system", Strings.Pages.system, "system", "status logs indexers storage health", Permission.SETTINGS, true),
    SETTINGS("/settings", Strings.Pages.settings, "settings", "preferences options", Permission.SETTINGS, true),
    ;

    companion object {
        /** What somebody may open. */
        fun of(user: User): List<Page> = entries.filter { user.can(it.permission) }

        /** Whether somebody has pages in both groups, which then have a heading: to watch, and to manage. */
        fun managers(user: User) = user.can(Permission.LIBRARY) || user.can(Permission.SETTINGS) || user.can(Permission.DOWNLOADS)

        /** The four beside More on a phone. */
        fun tabs(user: User): List<Page> =
            listOf(WEEK, LIBRARY, SEARCH, if (user.can(Permission.DOWNLOADS)) DOWNLOADS else REQUESTS)

        /** What is behind More. */
        fun more(user: User): List<Page> = of(user) - tabs(user).toSet()
    }
}

/** The colours of a badge: yellow, blue, soft blue, red, plain or muted. */
enum class Tone { READY, BUSY, SEARCHING, BAD, PLAIN, QUIET }

/** How a title or an episode is doing, in one word. */
enum class Status(val key: String, val label: String, val tone: Tone) {
    AVAILABLE("available", Strings.Status.available, Tone.READY),
    PARTIAL("partial", Strings.Status.partial, Tone.PLAIN),
    DOWNLOADING("downloading", Strings.Status.downloading, Tone.BUSY),
    WANTED("wanted", Strings.Status.wanted, Tone.SEARCHING),
    NOT_FOUND("notfound", Strings.Status.notfound, Tone.PLAIN),
    SPACE("space", Strings.Status.space, Tone.PLAIN),
    WAITING("waiting", Strings.Status.waiting, Tone.QUIET),
    UNMONITORED("unmonitored", Strings.Status.unmonitored, Tone.QUIET),
    PENDING("pending", Strings.Status.pending, Tone.PLAIN),
    DECLINED("declined", Strings.Status.declined, Tone.BAD),
    ;

    companion object {
        fun of(key: String): Status? = entries.find { it.key == key }
    }
}

enum class ThemeChoice(val key: String, val label: String, val icon: String) {
    SYSTEM("system", Strings.Pages.themeSystem, "screen"),
    LIGHT("light", Strings.Pages.themeLight, "sun"),
    DARK("dark", Strings.Pages.themeDark, "moon"),
}
