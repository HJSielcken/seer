package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class UpdateTest {
    private val admin = User(admin = true)
    private val member = User()
    private val found = Update("0.10.0", "https://example.com/new", "https://example.com/apk", "0.9.1")

    private fun key(update: Update, user: User, app: String) = update.news(user, app)?.key

    @Test fun `the server comes first, for who can update it`() {
        val behind = found.copy(server = true)
        assertEquals("server 0.10.0", key(behind, admin, "0.9.1"))
        assertEquals(null, key(behind, member, "0.9.1"))
    }

    @Test fun `an older app is offered the new one`() {
        assertEquals("app 0.10.0", key(found, member, "0.9.1"))
        listOf("0.10.0", "0.11.0", "1.0.0", "0.1.0-debug").forEach { assertEquals(it, null, key(found, admin, it)) }
        assertEquals(null, key(found.copy(apk = ""), member, "0.9.1"))
        assertEquals(null, key(Update(), admin, "0.9.1"))
    }
}
