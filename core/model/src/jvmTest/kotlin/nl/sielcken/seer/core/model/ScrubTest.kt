package nl.sielcken.seer.core.model

import org.junit.Assert.assertEquals
import org.junit.Test

class ScrubTest {
    private val token = "0123456789abcdef".repeat(4)

    private fun check(text: String, clean: String) = assertEquals(clean, Scrub.text(text))

    @Test fun `secrets go`() {
        check("https://seer.example.com/play/$token/main.m3u8", "https://seer.example.com/play/[hidden]/main.m3u8")
        check("GET /api/auth/offer/$token", "GET /api/auth/offer/[hidden]")
        check("https://seer.example.com/#/search?q=dune&page=2", "https://seer.example.com/#/search?q=[hidden]&page=[hidden]")
        check("http://me:hunter2@tracker.example.org/x", "http://[hidden]@tracker.example.org/x")
        check("no magnet:?xt=urn:btih:abc&tr=http://t/key here", "no magnet:[hidden] here")
        check("""{"password":"hunter2","name":"sam"}""", """{"password":"[hidden]","name":"sam"}""")
        check("Cookie: seer_session=abc", "Cookie: [hidden]")
        check("Authorization: Bearer abc.def", "Authorization: Bearer [hidden]")
        check("Unexpected JSON token at offset 4: no\nJSON input: {\"key\":\"abc\"}", "Unexpected JSON token at offset 4: no\nJSON input: [hidden]")
        check("""Unexpected token 'x', ..."key":"abc"... is not valid JSON""", "Unexpected token 'x', [hidden] is not valid JSON")
    }

    @Test fun `the rest stays`() {
        listOf(
            "Cannot read properties of undefined (reading 'title')", "https://seer.example.com/#/media/12", "/api/downloads",
            "nl.sielcken.seer.ui.AVeryLongNameOfAClassWithoutDigits", "NullPointerException: Parameter specified as non-null is null",
        ).forEach { check(it, it) }
    }
}
