package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlayingTest {
    @Test fun `tells what is in a subtitle that still comes in`() {
        assertEquals(Strings.Subtitles.noTags, SubtitleView().line)
        assertEquals(Strings.Subtitles.noTagsYet, SubtitleView(live = true).line)
        assertEquals(Strings.Subtitles.tagsRemoved, SubtitleView(live = true, cleaned = true).line)
        // Nobody knows whether there are tags in a file that wasn't read yet.
        assertEquals(Strings.Subtitles.fromTorrent, PlayTrack(1, source = "torrent", tags = "maybe").hint)
    }

    @Test fun `subtitles keep out of the black bars`() {
        val look = SubtitleLook(position = 6)
        assertEquals(6.0, look.place(10.0, Bars()), .001)
        assertEquals(13.0, look.copy(position = 0).place(10.0, Bars(12.0, 12.0)), .001)
        // The height is a part of the picture, so it is the same between bars as without.
        assertEquals(12 + 6 * .76, look.place(10.0, Bars(12.0, 12.0)), .001)
        assertEquals(12 + 20 * .76, look.copy(position = 20).place(10.0, Bars(12.0, 12.0)), .001)
        assertEquals(20, look.at(12 + 20 * .76, Bars(12.0, 12.0)).position)
        // Never above the picture.
        assertEquals(77.0, look.copy(position = 90).place(10.0, Bars(12.0, 12.0)), .001)
    }

    @Test fun `the look stays within what can be read`() {
        assertEquals(300, generateSequence(SubtitleLook()) { it.bigger() }.elementAt(50).size)
        assertEquals(50, generateSequence(SubtitleLook()) { it.smaller() }.elementAt(50).size)
        assertEquals(0, generateSequence(SubtitleLook()) { it.lower() }.elementAt(50).position)
    }

    @Test fun `a delay goes in tenths of a second`() {
        assertEquals("0 s", delayText(0.0))
        assertEquals("+0.3 s", delayText(moreDelay(moreDelay(moreDelay(0.0)))))
        assertEquals("\u22121 s", delayText(lessDelay(-.9)))
        assertEquals("0 s", delayText(lessDelay(.1)))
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

    @Test fun `a device says what it plays with, and on what`() {
        assertEquals("Android", deviceLine(DeviceKind.ANDROID))
        assertEquals("Browser on harmen-pc", deviceLine(DeviceKind.BROWSER, "harmen-pc"))
        assertEquals("Desktop app", deviceLine(DeviceKind.of("desktop")))
        fun tv(kind: String, model: String) = TV("1", "Living room", model, kind = kind).about
        assertEquals("webOS on OLED55C34LA", tv("webos", "OLED55C34LA"))
        assertEquals("webOS", tv("webos", "webOS TV"))
        assertEquals("webOS", tv("webos", ""))
        assertEquals("Chromecast on Google TV Streamer", tv("chromecast", "Google TV Streamer"))
        assertEquals("Chromecast Ultra", tv("chromecast", "Chromecast Ultra"))
        assertEquals("a TV without a model has its name there", "Chromecast", tv("", "Living room"))
    }

    @Test fun `playing now names every device but this one`() {
        val x = Watching("1", kind = "browser", on = "harmen-pc", quality = "1080p")
        assertEquals("Browser on harmen-pc, at 0:00 of 0:00. 1080p, as it is.", x.about)
        assertEquals("Browser, at 0:00 of 0:00. 1080p, as it is.", x.copy(here = true).about)
        assertEquals("an older server", "Chromecast on Living room", Watching("1", tv = "Living room").about.substringBefore(","))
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
