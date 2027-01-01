package nl.sielcken.seer.core.model

// Finds titles by what you type. The web app's copy is web/src/find.js, and FindTest runs the same searches through both.

/** Takes letters and their accents apart (Unicode's NFD). */
internal expect fun apart(text: String): String

private val letters = mapOf('ß' to "ss", 'æ' to "ae", 'œ' to "oe", 'ø' to "o", 'ł' to "l", 'đ' to "d", 'ð' to "d", 'þ' to "th", 'ı' to "i")
private val marks = Regex("[\\u0300-\\u036f'’‘`´]")
private val between = Regex("[^\\p{L}\\p{N}\\p{M}]+")
private val number = Regex("\\p{N}")

/** Small letters without accents, and one space for whatever is between the words: "Spider-Man" is "spider man". */
internal fun plain(text: String): String =
    apart(text.lowercase()).replace(marks, "").map { letters[it] ?: it.toString() }.joinToString("").replace("&", " and ").replace(between, " ").trim()

private fun split(text: String) = text.split(' ').filter { it.isNotEmpty() }

/** Whether words beside each other are this one when written together, as in "spiderman". */
private fun joined(title: List<String>, word: String) = title.indices.any { i ->
    var all = ""
    var j = i
    while (j < title.size && all.length < word.length) all += title[j++]
    all == word
}

/** A word of one or two letters is in nearly every title, so it has to start a word there. */
private fun has(title: List<String>, word: String) =
    if (word.length < 3) title.any { it.startsWith(word) } else title.any { word in it } || joined(title, word)

/** How well a title fits what you typed: 4 starts with it, 3 has it, 2 has every word of it, 0 doesn't fit. */
fun fits(typed: String, title: String, other: String = ""): Int {
    val q = plain(typed)
    if (q.isEmpty()) return if (typed.trim().lowercase() in "$title\n$other".lowercase()) 3 else 0
    val a = plain(title)
    val b = plain(other)
    if (a.startsWith(q)) return 4
    if (q in a || q in b) return 3
    val words = split("$a $b")
    val all = split(q)
    return if (all.all { has(words, it) } || joined(words, all.joinToString(""))) 2 else 0
}

/** How many typos a word may have. Another number is another title, not a typo. */
private fun allowed(word: String) = if (word.length < 4 || number.containsMatchIn(word)) 0 else if (word.length < 8) 1 else 2

/** Letters that are wrong, missing, too many or swapped. From five letters on the start of a word will do, as you may still be typing it. */
private fun typos(word: String, other: String): Int {
    var before = IntArray(0)
    var last = IntArray(other.length + 1) { it }
    for (i in 1..word.length) {
        val row = IntArray(other.length + 1)
        row[0] = i
        for (j in 1..other.length) {
            row[j] = minOf(last[j] + 1, row[j - 1] + 1, last[j - 1] + if (word[i - 1] == other[j - 1]) 0 else 1)
            if (i > 1 && j > 1 && word[i - 1] == other[j - 2] && word[i - 2] == other[j - 1]) row[j] = minOf(row[j], before[j - 2] + 1)
        }
        before = last
        last = row
    }
    return if (word.length < 5) last[other.length] else last.min()
}

/** The typos in what you typed if this is the title you meant, or null when it can't be. */
private fun off(typed: String, title: String, other: String): Int? {
    val words = split("${plain(title)} ${plain(other)}")
    val near = words + words.zipWithNext { a, b -> a + b }
    return split(plain(typed)).filter { !has(words, it) }.sumOf { w -> near.minOfOrNull { typos(w, it) }?.takeIf { it <= allowed(w) } ?: return null }
}

/** The titles that fit, in the order they come in. Only when none does, those that are the fewest typos away. */
fun List<Media>.findTitles(typed: String, guess: Boolean = true): List<Media> {
    val sure = filter { fits(typed, it.title, it.originalTitle) > 0 }
    if (sure.isNotEmpty() || !guess || plain(typed).isEmpty()) return sure
    val near = mapNotNull { m -> off(typed, m.title, m.originalTitle)?.let { it to m } }
    val least = near.minOfOrNull { it.first }
    return near.filter { it.first == least }.map { it.second }
}

/**
 * The titles you have by what you type, best match first. What TMDB found tells whether it can be a typo: when that has
 * a title spelled like this, you mean that one. So there is no guessing while [waiting] for it.
 */
fun List<Media>.matching(typed: String, found: List<Found> = emptyList(), waiting: Boolean = false): List<Media> =
    if (typed.isBlank()) emptyList()
    else findTitles(typed, !waiting && found.none { fits(typed, it.title) > 0 }).sortedByDescending { fits(typed, it.title, it.originalTitle) }
