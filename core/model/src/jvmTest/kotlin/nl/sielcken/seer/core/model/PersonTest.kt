package nl.sielcken.seer.core.model

import kotlin.time.Clock
import kotlin.time.Instant
import kotlinx.datetime.TimeZone
import org.junit.Assert.assertEquals
import org.junit.Test

class PersonTest {
    private val format = Format(TimeZone.UTC, object : Clock { override fun now() = Instant.parse("2026-12-24T09:12:00Z") })

    @Test fun `the age stands with the last date`() {
        val born = "1951-02-03"
        assertEquals(listOf("Born" to "3 February 1951 (75)", "Place of birth" to "Bergen"), Person(birthday = born, age = 75, birthplace = "Bergen").facts(format))
        assertEquals(listOf("Born" to "3 February 1951", "Died" to "19 November (75)"), Person(birthday = born, deathday = "2026-11-19", age = 75).facts(format))
        assertEquals(emptyList<Pair<String, String>>(), Person(name = "Helena Voss").facts(format))
    }

    @Test fun `what somebody does has a name`() =
        assertEquals(listOf("Actor", "Director", "Writing"), listOf("Acting", "Directing", "Writing").map { Person(knownFor = it).job })
}
