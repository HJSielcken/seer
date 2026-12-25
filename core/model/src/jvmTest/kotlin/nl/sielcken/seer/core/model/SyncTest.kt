package nl.sielcken.seer.core.model

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the web app has a copy of has to be the same there. */
class SyncTest {
    private val web = generateSequence(File("").absoluteFile) { it.parentFile }.first { File(it, "web/src/style.css").exists() }.resolve("web/src")

    private fun colour(css: String): Long {
        val hex = css.removePrefix("#")
        if (css.startsWith("#")) return 0xFF000000 or (if (hex.length == 3) hex.map { "$it$it" }.joinToString("") else hex).toLong(16)
        val (r, g, b, a) = Regex("""[\d.]+""").findAll(css).map { it.value.toDouble() }.toList()
        return (Math.round(a * 255) shl 24) or (r.toLong() shl 16) or (g.toLong() shl 8) or b.toLong()
    }

    /** The variables of the theme that starts with [start], by the name they have in [Colours]. */
    private fun theme(start: String): Map<String, String> {
        val block = web.resolve("style.css").readText().substringAfter("\n$start {").substringBefore("\n}")
        return Regex("""--([a-z-]+): (#[0-9a-f]+|rgb\([^)]+\));""").findAll(block)
            .associate { m -> m.groupValues[1].replace(Regex("-([a-z])")) { it.groupValues[1].uppercase() } to m.groupValues[2] }
    }

    private fun Colours.byName(): Map<String, Long> =
        Colours::class.java.declaredFields.filter { it.type == Long::class.javaPrimitiveType }.associate { it.isAccessible = true; it.name to it.getLong(this) }

    @Test fun `the colours are those of style css`() {
        listOf(":root" to Colours.Light, ":root[data-theme=dark]" to Colours.Dark).forEach { (start, colours) ->
            val css = theme(start)
            assertTrue(css.size > 20)
            assertEquals(css.mapValues { colour(it.value) }.toSortedMap(), colours.byName().toSortedMap())
        }
    }

    @Test fun `every page and theme has an icon`() {
        (Page.entries.map { it.icon } + ThemeChoice.entries.map { it.icon }).forEach { assertTrue(it, it in SeerIcons.all) }
    }

    @Test fun `the sections of settings are the same`() {
        val theirs = Regex("""\{ key: '(\w+)', group: '(\w+)'""").findAll(web.resolve("settings-sections.js").readText()).map { it.groupValues[1] to it.groupValues[2] }.toList()
        assertEquals(SettingsSection.entries.map { it.key to it.group.name.lowercase() }, theirs)
    }

    @Test fun `the size slider stops at the same sizes`() {
        val theirs = web.resolve("size-range.js").readText().substringAfter("stops = [").substringBefore("]")
        assertEquals(SizeRange.stops, Regex("""\d+""").findAll(theirs).map { it.value.toInt() }.toList())
    }

    @Test fun `the same is taken out of error reports`() {
        val theirs = Regex("""^  \[/(.+)/gi, '(.+)'],$""", RegexOption.MULTILINE).findAll(web.resolve("scrub.js").readText())
            .map { it.groupValues[1] to it.groupValues[2] }.toList()
        assertEquals(Scrub.rules, theirs)
    }
}
