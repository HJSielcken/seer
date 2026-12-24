package nl.sielcken.seer.core.model

/** "nl" → "Dutch". A code nobody knows is shown as it is. */
expect fun languageName(code: String): String

/** The name of the language of a track, which can be unknown. */
fun trackLanguage(code: String): String = if (code.isEmpty() || code == "und") Strings.Subtitles.unknownLanguage else languageName(code)

/** The languages to look for subtitles in, next to the ones in Settings. */
val allLanguages: List<String> =
    ("ar bg bn bs ca cs da de el en es et eu fa fi fr gl he hi hr hu id is it ja ka ko lt lv mk ms nl no pl pt-br pt-pt ro ru sk sl sq sr sv ta te " +
        "th tl tr uk ur vi zh-cn zh-tw").split(' ')

fun sameLanguage(a: String, b: String) = a.substringBefore('-') == b.substringBefore('-')
