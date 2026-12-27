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

    /** The icons as the web app draws them. A circle is an arc in [SeerIcons]. */
    private fun webIcons(): Map<String, List<IconPart>> = Regex("""^  (\w+): (<.+>),$""", RegexOption.MULTILINE).findAll(web.resolve("icons.jsx").readText()).associate { icon ->
        icon.groupValues[1] to Regex("""<(\w+) ([^>]*?)/>""").findAll(icon.groupValues[2]).map { shape ->
            val has = Regex("""([\w-]+)="([^"]*)"""").findAll(shape.groupValues[2]).associate { it.groupValues[1] to it.groupValues[2] }
            fun n(name: String) = has.getValue(name).toBigDecimal()
            fun circle(r: java.math.BigDecimal, across: java.math.BigDecimal = r + r) = "M${n("cx") - r} ${n("cy")}a$r $r 0 1 0 ${across.stripTrailingZeros().toPlainString()} 0a$r $r 0 1 0 -${across.stripTrailingZeros().toPlainString()} 0z"
            IconPart(if (shape.groupValues[1] == "circle") circle(n("r")) else has.getValue("d"), has["fill"] == "currentColor", has["stroke-width"]?.toFloat() ?: 2f)
        }.toList()
    }

    @Test fun `the icons are drawn the same`() {
        assertEquals(SeerIcons.all.toSortedMap(), webIcons().toSortedMap())
        val css = web.resolve("style.css").readText()
        listOf("open", "check", "x").forEach { name -> assertTrue(name, "--$name: url(" in css && "d='${SeerIcons[name].single().path}'" in css) }
    }

    @Test fun `pages and history have the same icons`() {
        val pages = Regex("""\{ path: '([^']+)', .*?icon: '(\w+)'""").findAll(web.resolve("commands.js").readText()).associate { it.groupValues[1] to it.groupValues[2] }
        assertEquals(Page.entries.associate { it.path to it.icon }, pages)
        val kinds = Regex("""(\w+): \['[^']+', '(\w+)']""").findAll(web.resolve("history.jsx").readText().substringAfter("const kinds = {").substringBefore("\n};")).associate { it.groupValues[1] to it.groupValues[2] }
        assertEquals(HistoryKind.entries.associate { it.key to it.icon }, kinds)
    }

    @Test fun `the sections of settings are the same`() {
        val theirs = Regex("""\{ key: '(\w+)', group: '(\w+)'""").findAll(web.resolve("settings-sections.js").readText()).map { it.groupValues[1] to it.groupValues[2] }.toList()
        assertEquals(SettingsSection.entries.map { it.key to it.group.name.lowercase() }, theirs)
    }

    @Test fun `the size slider stops at the same sizes`() {
        val theirs = web.resolve("size-range.js").readText().substringAfter("stops = [").substringBefore("]")
        assertEquals(SizeRange.stops, Regex("""\d+""").findAll(theirs).map { it.value.toInt() }.toList())
    }

    @Test fun `a chosen TV is forgotten after as long`() {
        val theirs = Regex("""playerHours = (\d+);""").find(web.resolve("play-on.jsx").readText())
        assertEquals(ChosenTV.HOURS, theirs?.groupValues?.get(1)?.toInt())
    }

    @Test fun `a device has the same line`() {
        val js = web.resolve("device.js").readText()
        assertTrue(js.contains("kind === 'webos' ? word : on;"))
        assertTrue(js.contains("strings.play[kind] || strings.play.chromecast"))
    }

    @Test fun `subtitles look the same`() {
        val js = web.resolve("subtitle-look.js").readText()
        fun theirs(name: String) = Regex("""^  (\w+): \{ label: words\.\w+, (.+) },$""", RegexOption.MULTILINE).findAll(js.substringAfter("const $name = {").substringBefore("\n};"))
            .map { m -> m.groupValues[1] to Regex("""(\w+): (?:'#(\w+)'|([\d.]+))""").findAll(m.groupValues[2]).map { it.groupValues[2].ifEmpty { it.groupValues[3].toFloat().toString() } }.toList() }.toList()
        assertEquals(SubtitleFont.entries.map { it.key to listOf(it.scale.toString()) }, theirs("fonts"))
        assertEquals(SubtitleInk.entries.map { it.key to listOf(it.colour.toString(16).drop(2)) }, theirs("inks"))
        assertEquals(SubtitleOutline.entries.map { it.key to listOf(it.width.toString()) }, theirs("outlines"))
        assertEquals(SubtitleShadow.entries.map { it.key to listOf(it.x, it.y, it.blur, it.dark).map(Float::toString) }, theirs("shadows"))
        assertEquals(SubtitleBackground.entries.map { it.key to listOf(it.dark.toString()) }, theirs("backgrounds"))
        val usual = Regex("""(\w+): '(\w+)'""").findAll(js.substringAfter("usualLook = {").substringBefore("}")).map { it.groupValues[2] }.toList()
        assertEquals(SubtitleOption.entries.map { it.of(SubtitleLook()).key }, usual)
    }

    @Test fun `the choices of a look go around`() {
        SubtitleOption.entries.forEach { o ->
            val round = generateSequence(SubtitleLook()) { o.step(it, 1) }.take(o.choices.size + 1).toList()
            assertEquals(round.first(), round.last())
            assertEquals(o.choices.size, round.toSet().size)
            assertEquals(round[o.choices.size - 1], o.step(SubtitleLook(), -1))
        }
        assertEquals(SubtitleFont.STANDARD, SubtitleLook(font = "of a newer server").letters)
    }

    @Test fun `the same is taken out of error reports`() {
        val theirs = Regex("""^  \[/(.+)/gi, '(.+)'],$""", RegexOption.MULTILINE).findAll(web.resolve("scrub.js").readText())
            .map { it.groupValues[1] to it.groupValues[2] }.toList()
        assertEquals(Scrub.rules, theirs)
    }
}
