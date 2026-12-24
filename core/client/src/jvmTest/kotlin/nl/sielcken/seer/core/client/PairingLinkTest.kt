package nl.sielcken.seer.core.client

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PairingLinkTest {
    private val code = "abcDEF0123456789_-xyz"

    @Test fun `reads the QR codes of the web app`() {
        assertEquals(PairingLink.Pair("https://seer.example.com", code), PairingLink.parse("https://seer.example.com/open.html?pair=$code"))
        assertEquals(PairingLink.Approve("http://nas:8484/tv", code), PairingLink.parse(" http://nas:8484/tv/open.html?approve=$code#x "))
    }

    @Test fun `reads what the page hands to the app`() {
        assertEquals(PairingLink.Pair("https://seer.example.com", code), PairingLink.parse("seer://pair?server=https%3A%2F%2Fseer.example.com&code=$code"))
        assertEquals(PairingLink.Approve("https://seer.example.com", code), PairingLink.parse("seer://approve?server=https%3A%2F%2Fseer.example.com%2F&code=$code"))
    }

    @Test fun `turns down anything else`() {
        listOf(
            "", "hello", "https://seer.example.com/", "https://seer.example.com/open.html", "https://seer.example.com/open.html?pair=short",
            "ftp://seer.example.com/open.html?pair=$code", "https://seer.example.com@evil.example/open.html?pair=$code",
            "seer://pair?server=javascript:1&code=$code", "seer://other?server=https%3A%2F%2Fa.b&code=$code", "https://a.b/open.html?pair=$code%2F..",
        ).forEach { assertNull(it, PairingLink.parse(it)) }
    }
}
