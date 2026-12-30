package nl.sielcken.seer.core.model

private val w = Strings.Play

/** What a device plays with. The server knows them by [key]. */
enum class DeviceKind(val key: String, val word: String) {
    ANDROID("android", w.android), BROWSER("browser", w.browser), DESKTOP("desktop", w.desktop), WEBOS("webos", w.webos), CHROMECAST("chromecast", w.chromecast);

    companion object { fun of(key: String) = entries.find { it.key == key } ?: CHROMECAST }
}

/** What a device plays with, and [on] what: "Browser on harmen-pc". The same as `deviceLine` in `web/src/device.js`. */
fun deviceLine(kind: DeviceKind, on: String = ""): String = when {
    on.isEmpty() -> kind.word
    !on.contains(kind.word, ignoreCase = true) -> w.kindOn(kind.word, on)
    kind == DeviceKind.WEBOS -> kind.word // "webOS TV" says no more, "Chromecast Ultra" does
    else -> on
}
