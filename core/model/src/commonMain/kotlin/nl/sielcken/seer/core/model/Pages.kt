package nl.sielcken.seer.core.model

/** The pages of seer, in the order both apps list them. [icon] names a drawing of [SeerIcons]. */
enum class Page(val path: String, val label: String, val icon: String, val words: String, val permission: String? = null) {
    WEEK("/", Strings.Pages.week, "week", "home discover popular"),
    SEARCH("/search", Strings.Pages.search, "search", "find request"),
    LIBRARY("/library", Strings.Pages.library, "library", "movies series missing searching"),
    REQUESTS("/requests", Strings.Pages.requests, "requests", "approve decline"),
    PROBLEMS("/problems", Strings.Pages.problems, "warn", "report audio subtitles video broken"),
    CALENDAR("/calendar", Strings.Pages.calendar, "calendar", "upcoming episodes releases"),
    DOWNLOADS("/downloads", Strings.Pages.downloads, "activity", "activity torrents history queue", Permission.DOWNLOADS),
    CLEANUP("/cleanup", Strings.Pages.cleanup, "trash", "disk space watched delete old unused", Permission.LIBRARY),
    USERS("/users", Strings.Pages.users, "users", "people permissions", Permission.USERS),
    SYSTEM("/system", Strings.Pages.system, "system", "status logs indexers storage health", Permission.SETTINGS),
    SETTINGS("/settings", Strings.Pages.settings, "settings", "preferences options", Permission.SETTINGS),
    ;

    companion object {
        /** What somebody may open. */
        fun of(user: User): List<Page> = entries.filter { user.can(it.permission) }

        /** The four beside More on a phone. */
        fun tabs(user: User): List<Page> =
            listOf(WEEK, SEARCH, LIBRARY, if (user.can(Permission.DOWNLOADS)) DOWNLOADS else REQUESTS)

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
