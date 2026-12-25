package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SizeRangeTest {
    @Test fun `every place keeps its size`() {
        for (place in 1 until SizeRange.last) assertEquals(place, SizeRange.place(SizeRange.size(place).toDouble(), most = place % 2 == 0))
    }

    @Test fun `no limit is at the ends`() {
        assertEquals(0, SizeRange.place(.0, most = false))
        assertEquals(SizeRange.last, SizeRange.place(.0, most = true))
        assertEquals(0, SizeRange.size(0))
        assertEquals(0, SizeRange.size(SizeRange.last))
    }

    @Test fun `a size of its own stands on the nearest stop`() {
        assertEquals(1, SizeRange.place(3.0, most = false))
        assertEquals(1000, SizeRange.size(SizeRange.place(1100.0, most = true)))
        assertEquals(SizeRange.last - 1, SizeRange.place(500_000.0, most = true))
    }

    @Test fun `the handles stay apart`() {
        assertEquals(4, SizeRange.limit(9, other = 5, most = false))
        assertEquals(6, SizeRange.limit(2, other = 5, most = true))
        assertEquals(0, SizeRange.limit(3, other = 0, most = false))
        assertEquals(SizeRange.last, SizeRange.limit(0, other = SizeRange.last, most = true))
    }

    @Test fun `says what the limits are`() {
        assertEquals("0.25 GB to 25 GB", SizeRange.text(250.0, 25_000.0, 2))
        assertEquals("At least 0.5 GB", SizeRange.text(500.0, .0))
        assertEquals("At most 8 GB", SizeRange.text(.0, 8000.0))
        assertNull(SizeRange.text(.0, .0))
    }
}
