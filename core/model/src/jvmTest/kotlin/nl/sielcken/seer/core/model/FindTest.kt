package nl.sielcken.seer.core.model

import java.io.File
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assume.assumeTrue
import org.junit.Test

class FindTest {
    private val library = listOf(
        "MasterChef Australia", "Amélie", "Spider-Man: Far from Home", "Ocean's Eleven", "WALL·E", "June", "The Godfather", "The Rock", "1917",
        "Superman", "Up", "Mission: Impossible", "Fast & Furious", "Smørrebrød", "S.W.A.T.", "***", "Вий",
    ).mapIndexed { i, title -> Media(id = i + 1L, title = title, originalTitle = if (title == "Amélie") "Le Fabuleux Destin d'Amélie Poulain" else title) }

    private val searches = mapOf(
        // Accents, punctuation, spaces and the order of the words don't count.
        "australia master" to listOf("MasterChef Australia"),
        "master chef" to listOf("MasterChef Australia"),
        " AMELIE " to listOf("Amélie"),
        "destin amelie" to listOf("Amélie"),
        "spiderman" to listOf("Spider-Man: Far from Home"),
        "spiderman far" to listOf("Spider-Man: Far from Home"),
        "oceans 11" to emptyList(),
        "oceans" to listOf("Ocean's Eleven"),
        "walle" to listOf("WALL·E"),
        "fast and furious" to listOf("Fast & Furious"),
        "smorrebrod" to listOf("Smørrebrød"),
        "swat" to listOf("S.W.A.T."),
        "s.w.a.t" to listOf("S.W.A.T."),
        "вий" to listOf("Вий"),
        "*" to listOf("***"),
        // What fits exactly leaves no room for guesses.
        "up" to listOf("Superman", "Up"),
        "the r" to listOf("The Rock"),
        // Typos.
        "mastrchef" to listOf("MasterChef Australia"),
        "mastrch" to listOf("MasterChef Australia"),
        "masterhcef austrlia" to listOf("MasterChef Australia"),
        "spidermna" to listOf("Spider-Man: Far from Home"),
        "spiderm" to listOf("Spider-Man: Far from Home"),
        "mision imposible" to listOf("Mission: Impossible"),
        "godfahter" to listOf("The Godfather"),
        "dune" to listOf("June"),
        // Too short, a number, or too far off.
        "ip" to emptyList(),
        "1918" to emptyList(),
        "mxstxrchxf" to emptyList(),
    )

    @Test fun `finds titles`() = searches.forEach { (typed, titles) -> assertEquals(typed, titles, library.findTitles(typed).map { it.title }) }

    @Test fun `the best match comes first`() = assertEquals(listOf("Up", "Superman"), library.matching("up").map { it.title })

    @Test fun `no guess when TMDB has a title spelled like that`() {
        assertEquals(emptyList<Media>(), library.matching("dune", listOf(Found(title = "Dune: Part Two"))))
        assertEquals(emptyList<Media>(), library.matching("dune", waiting = true))
        assertEquals(listOf("June"), library.matching("dune", listOf(Found(title = "Dynasty"))).map { it.title })
        assertEquals(listOf("The Rock"), library.matching("rock", waiting = true).map { it.title })
    }

    /** Runs the web app's copy, where there is Node. */
    @Test fun `the web app finds the same`() {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }.map { File(it, "web/src/find.js") }.first { it.exists() }
        val script = """
            import { findTitles, inLibrary } from ${Json.encodeToString(file.toURI().toString())};
            const library = ${Json.encodeToString(library.map { mapOf("title" to it.title, "originalTitle" to it.originalTitle) })};
            const names = (l) => l.map((m) => m.title);
            console.log(JSON.stringify([
              ...${Json.encodeToString(searches.keys.toList())}.map((q) => names(findTitles(library, q))),
              names(inLibrary(library, 'up')), names(inLibrary(library, 'dune', [{ title: 'Dune: Part Two' }])), names(inLibrary(library, 'dune', [], true)),
              names(inLibrary(library, 'dune', [{ title: 'Dynasty' }])), names(inLibrary(library, 'rock', [], true)),
            ]));
        """.trimIndent()
        val node = runCatching { ProcessBuilder("node", "--input-type=module", "-").redirectErrorStream(true).start() }.getOrNull()
        assumeTrue("Node isn't installed", node != null)
        node!!.outputStream.use { it.write(script.toByteArray()) }
        val said = node.inputStream.bufferedReader().readText()
        assertEquals(said, 0, node.waitFor())
        assertEquals(searches.values + listOf(listOf("Up", "Superman"), emptyList(), emptyList(), listOf("June"), listOf("The Rock")), Json.decodeFromString<List<List<String>>>(said))
    }
}
