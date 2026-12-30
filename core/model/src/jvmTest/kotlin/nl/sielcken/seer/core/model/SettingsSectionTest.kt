package nl.sielcken.seer.core.model

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SettingsSectionTest {
    @Test fun `changes one setting and leaves the rest`() {
        val before = buildJsonObject { }.with("a.b.c", JsonPrimitive("x")).with("a.d", JsonPrimitive(2))
        val after = before.with("a.b.c", JsonPrimitive("y"))
        assertEquals("x", before.text("a.b.c"))
        assertEquals("y", after.text("a.b.c"))
        assertEquals(2.0, after.number("a.d"), .0)
        assertEquals(setOf("b", "d"), after.at("a")!!.jsonObject.keys)
    }

    @Test fun `what isn't there reads as empty`() {
        val s = buildJsonObject { }
        assertEquals("", s.text("a.b"))
        assertFalse(s.on("a"))
        assertTrue(s.texts("a").isEmpty() && s.items("a.b").isEmpty())
        assertTrue(sameSetting(s.at("a"), null))
    }

    @Test fun `what is filled in in env can't be changed here`() {
        val s = buildJsonObject { put("fromEnv", buildJsonObject { put("tmdb.apiKey", JsonPrimitive("SEER_TMDB_API_KEY")) }) }
        assertTrue("SEER_TMDB_API_KEY" in s.fixed("tmdb.apiKey")!!)
        assertEquals(null, s.fixed("tmdb.region"))
        assertEquals(null, buildJsonObject { }.fixed("tmdb.apiKey")) // an older server
    }

    @Test fun `items from env stay in a list`() {
        val list = buildJsonObject { put("name", JsonPrimitive("SEER_CHROMECASTS")); put("items", JsonArray(listOf(JsonPrimitive("10.0.0.2")))) }
        val s = buildJsonObject { put("listsFromEnv", buildJsonObject { put("play.chromecasts", list) }) }
        assertEquals(listOf("10.0.0.2"), s.kept("play.chromecasts"))
        assertEquals("tv 10.0.0.2: set by SEER_CHROMECASTS in .env", s.keptBy("play.chromecasts") { "tv $it" })
        assertEquals(null, s.keptBy("subtitles.languages"))
    }

    @Test fun `finds a section by a word in it`() {
        assertEquals(SettingsSection.QBITTORRENT, SettingsSection.find("qbittorrent").first().first)
        assertTrue(SettingsSection.find("no such setting at all").isEmpty())
        SettingsSection.entries.forEach { assertEquals(it, SettingsSection.of(it.key)) }
    }
}
