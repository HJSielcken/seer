package nl.sielcken.seer

import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.LaunchedEffect
import nl.sielcken.seer.core.client.PairingLink
import nl.sielcken.seer.core.model.ThemeChoice
import nl.sielcken.seer.ui.Seer
import nl.sielcken.seer.ui.Stage

class MainActivity : ComponentActivity() {
    private val seer get() = application as SeerApplication
    private val picker = registerForActivityResult(ActivityResultContracts.GetContent()) { seer.platform.onPicked(it) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val app = seer.app
        seer.platform.attach(this)
        seer.platform.openPicker = { picker.launch("*/*") }
        if (savedInstanceState == null) open(intent)
        setContent {
            val dark = app.theme == ThemeChoice.DARK || (app.theme == ThemeChoice.SYSTEM && isSystemInDarkTheme())
            // The bar with the pages is dark in both themes, and so is everything before signing in.
            LaunchedEffect(dark, app.stage) {
                val top = if (dark || app.stage != Stage.IN) SystemBarStyle.dark(Color.TRANSPARENT) else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                enableEdgeToEdge(top, SystemBarStyle.dark(Color.TRANSPARENT))
            }
            Seer(app, seerFonts)
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        open(intent)
    }

    // Before Compose, which would press the button that has the focus.
    override fun dispatchKeyEvent(event: KeyEvent) = seer.platform.onKey(event) || super.dispatchKeyEvent(event)

    override fun onStart() { super.onStart(); seer.platform.visible.value = true }
    override fun onStop() { seer.platform.visible.value = false; super.onStop() }

    private fun open(intent: Intent) {
        if (intent.action == OPEN_REMOTE) seer.app.playing.openRemote()
        intent.dataString?.let(PairingLink::parse)?.let { seer.app.open(it) }
    }
}
