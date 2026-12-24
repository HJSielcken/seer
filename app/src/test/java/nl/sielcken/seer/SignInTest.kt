package nl.sielcken.seer

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import nl.sielcken.seer.core.client.HttpAnswer
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.screenshots.FakePlatform
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Stage
import org.junit.Assert.assertEquals
import org.junit.Test

class SignInTest {
    private var answer = CompletableDeferred<String>()
    private val server = object : HttpTransport {
        override suspend fun send(method: String, url: String, body: String?) = HttpAnswer(200, answer.await())
        override suspend fun stream(url: String, onLine: suspend (String) -> Unit) = HttpAnswer(200, "")
    }
    private val app = App(FakePlatform(server, mutableMapOf("server" to "http://seer")), CoroutineScope(SupervisorJob() + Dispatchers.Unconfined))

    /** Loading takes the page that asked for it off the screen, which cancels what that page was doing. */
    @Test
    fun goesOnWithoutThePageThatAsked() {
        app.start()
        answer.complete("""{"user":null,"loginRequired":true}""")
        assertEquals(Stage.SIGN_IN, app.stage)
        answer = CompletableDeferred()
        val page = CoroutineScope(Dispatchers.Unconfined)
        page.launch { app.load() }
        assertEquals(Stage.LOADING, app.stage)
        page.cancel()
        answer.complete("""{"user":{"id":"u1","name":"Sam"},"loginRequired":true}""")
        assertEquals(Stage.IN, app.stage)
    }

    @Test
    fun anAnswerItCannotReadIsNoEndlessLoading() {
        app.start()
        answer.complete("<html>")
        assertEquals(Stage.OFFLINE, app.stage)
    }
}
