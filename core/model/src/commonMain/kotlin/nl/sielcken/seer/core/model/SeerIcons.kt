package nl.sielcken.seer.core.model

/** One stroke or shape of an icon: SVG path data on a 24 by 24 grid. */
data class IconPart(val path: String, val filled: Boolean = false, val stroke: Float = 2f)

/** The icons of seer, the ones of web/src/icons.jsx. */
object SeerIcons {
    val all: Map<String, List<IconPart>> = mapOf(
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
        "screen" to listOf(IconPart("M3 5h18v12H3zM8 21h8M12 17v4")),
        "out" to listOf(IconPart("M10 4H4v16h6M15 8l4 4-4 4M19 12H9")),
        "terminal" to listOf(IconPart("M5 7l5 5-5 5M12 18h7")),
        "grid" to listOf(IconPart("M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z")),
        "list" to listOf(IconPart("M4 6h16M4 12h16M4 18h16")),
        "eye" to listOf(
            IconPart("M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"),
            IconPart("M9 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0z"),
        ),
        "info" to listOf(
            IconPart("M3 12a9 9 0 1 0 18 0a9 9 0 1 0 -18 0z"),
            IconPart("M12 11v6M12 7.5v.01"),
        ),
        "link" to listOf(IconPart("M14 4h6v6M20 4l-9 9M18 14v6H4V6h6")),
        "subtitle" to listOf(IconPart("M3 5h18v14H3zM7 15h4M14 15h3")),
    )

    operator fun get(name: String): List<IconPart> = all.getValue(name)
}
