package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.v2.createComposeRule
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.seerFonts
import nl.sielcken.seer.ui.App
import nl.sielcken.seer.ui.Seer
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** A password manager is told which field is which. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class FillTest {
    @get:Rule
    val compose = createComposeRule()

    @Test fun `a password manager knows the username and the password`() {
        val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
        val app = App(FakePlatform(FakeServer(false, false), mutableMapOf("server" to "https://seer.example.com")), scope, Format())
        app.start()
        compose.setContent { Seer(app, seerFonts) }
        compose.waitForIdle()
        for ((label, type) in listOf(Strings.SignIn.user to ContentType.Username, Strings.SignIn.password to ContentType.Password)) {
            compose.onNode(hasContentDescription(label) and hasSetTextAction()).assert(SemanticsMatcher.expectValue(SemanticsProperties.ContentType, type))
        }
        scope.cancel()
    }
}
