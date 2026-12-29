package nl.sielcken.seer.core.model

/** One stroke or shape of an icon: SVG path data on a 24 by 24 grid. */
data class IconPart(val path: String, val filled: Boolean = false, val stroke: Float = 2f)

/** The icons of seer, the ones of web/src/icons.jsx. */
object SeerIcons {
    val all: Map<String, List<IconPart>> = mapOf(
        "home" to listOf(IconPart("M4 11l8-7 8 7v9h-5v-6H9v6H4z")),
        "cast" to listOf(IconPart("M3 9V5h18v14h-7M3 13a6 6 0 0 1 6 6M3 17a2 2 0 0 1 2 2"), IconPart("M3 19h.01", stroke = 3f)),
        "casting" to listOf(IconPart("M3 9V5h18v14h-7M3 13a6 6 0 0 1 6 6M3 17a2 2 0 0 1 2 2"), IconPart("M3 19h.01", stroke = 3f), IconPart("M6.5 8h11.5v8h-4.3a10.3 10.3 0 0 0-7.2-6.8z", filled = true)),
        "devices" to listOf(IconPart("M12 18H3V5h14v3M7 21h5"), IconPart("M15 11h6v10h-6zM18 18h.01")),
        "volume" to listOf(IconPart("M4 9v6h4l5 4V5L8 9zM16.5 9a4 4 0 0 1 0 6M19 6.5a8 8 0 0 1 0 11")),
        "mute" to listOf(IconPart("M4 9v6h4l5 4V5L8 9zM17 9.5l5 5M22 9.5l-5 5")),
        "full" to listOf(IconPart("M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5")),
        "small" to listOf(IconPart("M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5")),
        "skip" to listOf(IconPart("M5 5l10 7-10 7z", filled = true), IconPart("M19 5v14")),
        "back10" to listOf(IconPart("M4 12a8 8 0 1 0 3-6.2L4 8M4 3v5h5"), IconPart("M9 10.7l1.4-.9v5.4", stroke = 1.4f), IconPart("M14.3 9.8a1.4 1.4 0 0 1 1.4 1.4v2.6a1.4 1.4 0 0 1-2.8 0v-2.6a1.4 1.4 0 0 1 1.4-1.4z", stroke = 1.4f)),
        "on30" to listOf(IconPart("M20 12a8 8 0 1 1-3-6.2L20 8M20 3v5h-5"), IconPart("M8.3 10.3c.4-.4.9-.5 1.3-.5a1.25 1.25 0 0 1 0 2.5a1.4 1.4 0 0 1 0 2.9c-.5 0-1-.1-1.4-.5", stroke = 1.4f), IconPart("M14.3 9.8a1.4 1.4 0 0 1 1.4 1.4v2.6a1.4 1.4 0 0 1-2.8 0v-2.6a1.4 1.4 0 0 1 1.4-1.4z", stroke = 1.4f)),
        "stop" to listOf(IconPart("M6 6h12v12H6z", filled = true)),
        "fill" to listOf(IconPart("M3 5v14M21 5v14M7 12h10M9.5 9.5 7 12l2.5 2.5M14.5 9.5 17 12l-2.5 2.5")),
        "fit" to listOf(IconPart("M3 5v14M21 5v14M6 12h4M14 12h4M8 9.5l2.5 2.5L8 14.5M16 9.5 13.5 12l2.5 2.5")),
        "tune" to listOf(IconPart("M5 4v6M5 14v6M12 4v10M12 18v2M19 4v2M19 10v10M3 12h4M10 16h4M17 8h4")),
        "week" to listOf(IconPart("M4 6h16v14H4zM4 10h16M8 3v4M16 3v4")),
        "search" to listOf(
            IconPart("M4 11a7 7 0 1 0 14 0a7 7 0 1 0 -14 0z"),
            IconPart("m20 20-4-4"),
        ),
        "library" to listOf(IconPart("M5 4v16M10 4v16M15 5l4 15")),
        "activity" to listOf(IconPart("M12 4v12M6 11l6 6 6-6M5 21h14")),
        "requests" to listOf(IconPart("M4 5h16v11H9l-5 4zM12 8v5M9.5 10.5h5")),
        "calendar" to listOf(IconPart("M4 6h16v14H4zM4 10h16M8 3v4M16 3v4M8 14h.01M12 14h.01M16 14h.01M8 17h.01M12 17h.01")),
        "users" to listOf(
            IconPart("M5.5 8a3.5 3.5 0 1 0 7 0a3.5 3.5 0 1 0 -7 0z"),
            IconPart("M3 20c0-4 2.5-6 6-6s6 2 6 6M16 5a3.5 3.5 0 0 1 0 6.5M17.5 14.5c2.2.7 3.5 2.5 3.5 5.5"),
        ),
        "user" to listOf(
            IconPart("M8 8a4 4 0 1 0 8 0a4 4 0 1 0 -8 0z"),
            IconPart("M4 21c0-4.5 3-7 8-7s8 2.5 8 7"),
        ),
        "system" to listOf(IconPart("M3 12h4l3-7 4 14 3-7h4")),
        "settings" to listOf(
            IconPart("M4 7h10M18 7h2M4 17h2M10 17h10"),
            IconPart("M14 7a2 2 0 1 0 4 0a2 2 0 1 0 -4 0z"),
            IconPart("M6 17a2 2 0 1 0 4 0a2 2 0 1 0 -4 0z"),
        ),
        "play" to listOf(IconPart("M7 4l13 8-13 8z", filled = true)),
        "pause" to listOf(IconPart("M8 5v14M16 5v14")),
        "plus" to listOf(IconPart("M12 5v14M5 12h14")),
        "minus" to listOf(IconPart("M6 12h12")),
        "check" to listOf(IconPart("M5 13l5 5L20 7")),
        "more" to listOf(IconPart("M5 12h.01M12 12h.01M19 12h.01", stroke = 3.5f)),
        "warn" to listOf(IconPart("M12 4 2.5 20h19zM12 10v5M12 17.5v.01")),
        "x" to listOf(IconPart("M6 6l12 12M18 6 6 18")),
        "right" to listOf(IconPart("m9 5 7 7-7 7")),
        "open" to listOf(IconPart("m5 9 7 7 7-7")),
        "left" to listOf(IconPart("m15 5-7 7 7 7")),
        "up" to listOf(IconPart("M12 20V5M6 11l6-6 6 6")),
        "down" to listOf(IconPart("M12 4v15M6 13l6 6 6-6")),
        "top" to listOf(IconPart("M5 4h14M12 21V9M6 14l6-6 6 6")),
        "fast" to listOf(IconPart("M4 5l8 7-8 7zM12 5l8 7-8 7z")),
        "refresh" to listOf(IconPart("M20 11a8 8 0 0 0-14.5-4L3 9.5M3 4v5.5h5.5M4 13a8 8 0 0 0 14.5 4l2.5-2.5M21 20v-5.5h-5.5")),
        "trash" to listOf(IconPart("M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13")),
        "sun" to listOf(
            IconPart("M8 12a4 4 0 1 0 8 0a4 4 0 1 0 -8 0z"),
            IconPart("M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M19 5l-2 2M7 17l-2 2"),
        ),
        "moon" to listOf(IconPart("M20 14A8.5 8.5 0 0 1 10 4a8.5 8.5 0 1 0 10 10z")),
        "movie" to listOf(IconPart("M4 4h16v16H4zM8 4v16M16 4v16M4 9h4M4 15h4M16 9h4M16 15h4")),
        "clock" to listOf(IconPart("M12 3a9 9 0 1 0 0 18 9 9 0 1 0 0-18M12 7v5l3 2")),
        "screen" to listOf(IconPart("M3 5h18v12H3zM8 21h8M12 17v4")),
        "out" to listOf(IconPart("M10 4H4v16h6M15 8l4 4-4 4M19 12H9")),
        "terminal" to listOf(IconPart("M5 7l5 5-5 5M12 18h7")),
        "grid" to listOf(IconPart("M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z")),
        "select" to listOf(IconPart("M4 7l2 2 4-4M4 17l2 2 4-4M14 7h6M14 17h6")),
        "all" to listOf(IconPart("M4 4h16v16H4zM8 12l3 3 5-6")),
        "list" to listOf(IconPart("M4 6h16M4 12h16M4 18h16")),
        "eye" to listOf(
            IconPart("M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"),
            IconPart("M9 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0z"),
        ),
        "hide" to listOf(
            IconPart("M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"),
            IconPart("M9 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0z"),
            IconPart("M4 4l16 16"),
        ),
        "heart" to listOf(IconPart("M12 20.5S3 15 3 8.8A4.8 4.8 0 0 1 12 6.6 4.8 4.8 0 0 1 21 8.8C21 15 12 20.5 12 20.5z")),
        "unheart" to listOf(IconPart("M12 20.5S3 15 3 8.8A4.8 4.8 0 0 1 12 6.6 4.8 4.8 0 0 1 21 8.8C21 15 12 20.5 12 20.5zM4 4l16 16")),
        "info" to listOf(
            IconPart("M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0z"),
            IconPart("M12 11v6M12 7.5v.01"),
        ),
        "folder" to listOf(IconPart("M3 5h6l2 3h10v11H3z")),
        "link" to listOf(IconPart("M14 4h6v6M20 4l-9 9M18 14v6H4V6h6")),
        "subtitle" to listOf(IconPart("M3 5h18v14H3zM7 15h4M14 15h3")),
    )

    operator fun get(name: String): List<IconPart> = all.getValue(name)
}
