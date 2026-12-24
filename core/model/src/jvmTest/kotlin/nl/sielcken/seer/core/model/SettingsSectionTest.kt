package nl.sielcken.seer.core.model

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

    @Test fun `finds a section by a word in it`() {
        assertEquals(SettingsSection.QBITTORRENT, SettingsSection.find("qbittorrent").first().first)
        assertTrue(SettingsSection.find("no such setting at all").isEmpty())
        SettingsSection.entries.forEach { assertEquals(it, SettingsSection.of(it.key)) }
    }
}
