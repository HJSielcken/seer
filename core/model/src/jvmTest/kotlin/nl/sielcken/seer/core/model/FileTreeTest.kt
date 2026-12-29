package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class FileTreeTest {
    private fun tree(vararg paths: String) = fileTree(paths.map { MediaFile(path = it, size = 10) })

    /** "Season 1(a.mkv, Extras(b.mkv))". */
    private fun FileFolder.text(): String = "$name(${(folders.map { it.text() } + here.map { it.path.substringAfterLast('/') }).joinToString()})"

    @Test fun `the folder they share is on top`() {
        val t = tree("/data/Series/The Wire/Season 10/a.mkv", "/data/Series/The Wire/Season 2/b.mkv", "/data/Series/The Wire/Season 2/c.mkv")
        assertEquals("/data/Series/The Wire", t.path)
        assertEquals(listOf("Season 2(b.mkv, c.mkv)", "Season 10(a.mkv)"), t.folders.map { it.text() })
        assertEquals(20, t.folders[0].size)
    }

    @Test fun `files in one folder need no folders`() {
        val t = tree("/data/Movies/Emma/Emma.mkv")
        assertEquals("/data/Movies/Emma", t.path)
        assertEquals(1, t.here.size)
        assertEquals(0, t.folders.size)
    }

    @Test fun `folders in folders`() {
        val t = tree("/s/A/Season 1/a.mkv", "/s/A/Season 1/Extras/b.mkv", "/s/A/Season 2/x/y/c.mkv", "/s/A/d.mkv")
        assertEquals("/s/A", t.path)
        assertEquals(listOf("Season 1(Extras(b.mkv), a.mkv)", "Season 2/x/y(c.mkv)"), t.folders.map { it.text() })
        assertEquals(listOf("/s/A/d.mkv"), t.here.map { it.path })
    }

    @Test fun `a name that starts the same is another folder`() {
        val t = tree("/s/Season 1/a.mkv", "/s/Season 10/b.mkv")
        assertEquals("/s", t.path)
        assertEquals(listOf("Season 1", "Season 10"), t.folders.map { it.name })
    }

    @Test fun `on two disks`() {
        val t = tree("/data/A/a.mkv", "/more/A/b.mkv")
        assertEquals("/", t.path)
        assertEquals(listOf("data/A", "more/A"), t.folders.map { it.name })
    }

    @Test fun `the page always has a folder to open`() {
        val alone = tree("/data/Movies/Emma/Emma.mkv").asRows()
        assertEquals("/data/Movies", alone.path)
        assertEquals(listOf("Emma(Emma.mkv)"), alone.folders.map { it.text() })
        assertEquals(0, alone.here.size)
        val two = tree("/s/Season 1/a.mkv", "/s/Season 2/b.mkv")
        assertEquals(two, two.asRows())
        assertEquals("/", tree("/Emma/Emma.mkv").asRows().path)
    }

    @Test fun `without files`() = assertEquals(0, tree().folders.size)
}
