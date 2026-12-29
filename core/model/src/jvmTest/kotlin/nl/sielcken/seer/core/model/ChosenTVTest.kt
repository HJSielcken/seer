package nl.sielcken.seer.core.model

import kotlin.time.Duration.Companion.hours
import kotlin.time.Duration.Companion.minutes
import kotlin.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ChosenTVTest {
    private val evening = Instant.parse("2026-12-25T20:00:00Z")
    private val tv = ChosenTV("own:1", "Living room", evening.toEpochMilliseconds())

    @Test fun `it is forgotten after some hours`() {
        assertTrue(tv.isFresh(evening + 5.hours + 59.minutes))
        assertFalse(tv.isFresh(evening + 6.hours))
    }

    @Test fun `it is found by its id, and else by its name`() {
        val bedroom = TV("2", "Bedroom")
        assertEquals("own:1", tv.among(listOf(TV("3", "Living room"), TV("own:1", "Renamed")))?.id)
        assertEquals("link-3", tv.among(listOf(bedroom, TV("link-3", "Living Room")))?.id)
        assertNull(tv.among(listOf(bedroom)))
        val browser = ChosenTV("screen:b1", "Bedroom", 0)
        assertEquals("b1", browser.screen)
        assertNull("a browser is no TV, also with the same name", browser.among(listOf(bedroom)))
    }
}
