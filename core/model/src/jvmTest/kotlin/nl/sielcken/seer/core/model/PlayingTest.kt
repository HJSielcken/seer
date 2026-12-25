package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlayingTest {
    @Test fun `subtitles keep out of the black bars`() {
        val look = SubtitleLook(position = 6)
        assertEquals(6.0, look.place(10.0, Bars()), .001)
        assertEquals(13.0, look.copy(position = 0).place(10.0, Bars(12.0, 12.0)), .001)
        // The height is a part of the picture, so it is the same between bars as without.
        assertEquals(12 + 6 * .76, look.place(10.0, Bars(12.0, 12.0)), .001)
        assertEquals(12 + 20 * .76, look.copy(position = 20).place(10.0, Bars(12.0, 12.0)), .001)
        assertEquals(20, look.at(12 + 20 * .76, Bars(12.0, 12.0)).position)
        assertEquals(20, look.copy(avoidBars = false).at(20.0, Bars(12.0, 12.0)).position)
        // Off, they stand in the bar when they fit, and never halfway.
        val free = look.copy(avoidBars = false)
        assertEquals(2.0, free.place(10.0, Bars(12.0, 12.0)), .001)
        assertEquals(13.0, free.place(20.0, Bars(12.0, 12.0)), .001)
        // Nor above the picture.
        assertEquals(77.0, look.copy(position = 90).place(10.0, Bars(12.0, 12.0)), .001)
    }

    @Test fun `the look stays within what can be read`() {
        assertEquals(300, generateSequence(SubtitleLook()) { it.bigger() }.elementAt(50).size)
        assertEquals(50, generateSequence(SubtitleLook()) { it.smaller() }.elementAt(50).size)
        assertEquals(0, generateSequence(SubtitleLook()) { it.lower() }.elementAt(50).position)
    }

    @Test fun `a delay goes in quarters of a second`() {
        assertEquals("0 s", delayText(0.0))
        assertEquals("+0.25 s", delayText(moreDelay(0.0)))
        assertEquals("\u22121 s", delayText(lessDelay(-.75)))
        assertEquals("0 s", delayText(lessDelay(.25)))
        assertEquals(60.0, moreDelay(60.0), 0.0)
        assertEquals(-60.0, lessDelay(-60.0), 0.0)
    }

    @Test fun `a delay is of one subtitle`() {
        val p = Playback(subtitles = listOf(PlayTrack(3), PlayTrack(4))).withDelay(4, 1.5)
        assertEquals(0.0, p.delayOf(3), 0.0)
        assertEquals(1.5, p.delayOf(4), 0.0)
        assertEquals(0.0, p.delayOf(-1), 0.0)
    }

    @Test fun `it names the device that the file is repacked for`() {
        val p = Playback(converts = "container", resolution = "1080p", on = "Living room")
        assertEquals("Repacked for Living room. Picture and sound stay the original, 1080p.", p.howSent)
        assertEquals("Repacked for this screen. Picture and sound stay the original, 1080p.", p.copy(on = "").howSent)
    }

    @Test fun `a wide film has bars on a screen, and its own come on top`() {
        assertEquals(Bars(12.5, 12.5), screenBars(1600.0, 1200.0, 1600, 900, Bars()))
        assertEquals(Bars(10.0, 0.0), screenBars(1600.0, 900.0, 1600, 900, Bars(10.0, 0.0)))
        assertEquals(Bars(), screenBars(0.0, 0.0, 0, 0, Bars()))
    }

    @Test fun `filling the screen cuts off the bars first`() {
        // 16:9 on a screen of 20:9 is a quarter too high.
        val bars = screenBars(2000.0, 900.0, 1600, 900, Bars(12.0, 4.0), fill = true)
        assertEquals(2.5, bars.top, .001)
        assertEquals(0.0, bars.bottom, .001)
        // A wide film loses its sides.
        assertEquals(Bars(), screenBars(1600.0, 900.0, 2400, 1000, Bars(), fill = true))
    }

    @Test fun `offers to skip the intro, and the credits when something follows`() {
        val p = Playback(next = PlayNext(1, 2), skips = listOf(PlaySkip("intro", 60.0, 150.0), PlaySkip("credits", 1700.0, 1795.0, last = true)))
        assertNull(p.skipAt(59.0))
        assertEquals("intro", p.skipAt(60.0)?.type)
        assertNull(p.skipAt(149.5))
        assertEquals(true, p.skipAt(1750.0)?.last)
        assertNull(p.copy(next = null).skipAt(1750.0))
    }

    @Test fun `reads subtitles`() {
        val cues = readCues("WEBVTT\r\n\r\n1\r\n00:00:01.500 --> 00:00:03.000 line:90%\r\nOne\r\nTwo\r\n\r\n01:02.000 --> 01:03.000\r\n<i>Three</i>")
        assertEquals(listOf("One\nTwo", "<i>Three</i>"), cues.map { it.text })
        assertEquals(listOf(1.5, 62.0), cues.map { it.from })
    }

    @Test fun `reads what is slanted, and drops other tags`() {
        val parts = cueParts("<font color=red>A &amp; <i>B</i></font> &lt;C&gt;")
        assertEquals("A & B <C>", parts.joinToString("") { it.text })
        assertEquals(listOf("B"), parts.filter { it.italic }.map { it.text })
    }

    @Test fun `finds bars after a few bright pictures`() {
        val finder = BarFinder()
        val film = BooleanArray(BarFinder.LINES) { it in 22 until 158 }
        assertNull(finder.look(BooleanArray(BarFinder.LINES)))
        repeat(5) { assertNull(finder.look(film)) }
        val bars = finder.look(film)!!
        assertEquals(12.2, bars.top, .1)
        assertEquals(12.2, bars.bottom, .1)
    }
}
