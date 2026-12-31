package nl.sielcken.seer.screenshots

import android.app.Application
import android.view.KeyEvent
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.junit4.v2.createComposeRule
import nl.sielcken.seer.AndroidPlatform
import okhttp3.OkHttpClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** Space on a keyboard is for the player while it asks for it, and for what has the focus otherwise. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class SpaceTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun spaceIsForThePlayerOnlyWhileItAsks() {
        val platform = AndroidPlatform(RuntimeEnvironment.getApplication(), OkHttpClient())
        val enabled = mutableStateOf(true)
        var times = 0
        fun press(action: Int, code: Int = KeyEvent.KEYCODE_SPACE, repeat: Int = 0) = platform.onKey(KeyEvent(0, 0, action, code, repeat))
        compose.setContent { platform.Space(enabled.value) { times++ } }
        compose.waitForIdle()

        assertTrue(press(KeyEvent.ACTION_DOWN))
        assertTrue("holding it does nothing more", press(KeyEvent.ACTION_DOWN, repeat = 1))
        assertTrue("coming up it doesn't press the button either", press(KeyEvent.ACTION_UP))
        assertEquals(1, times)
        assertFalse("other keys go on", press(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_ENTER))

        enabled.value = false
        compose.waitForIdle()
        assertFalse("with a dialog over the player it types a space", press(KeyEvent.ACTION_DOWN))
        assertEquals(1, times)
    }
}
