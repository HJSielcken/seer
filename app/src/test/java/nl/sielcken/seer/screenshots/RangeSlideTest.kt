package nl.sielcken.seer.screenshots

import android.app.Application
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.TouchInjectionScope
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.ui.Handle
import nl.sielcken.seer.ui.RangeSlide
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** A finger on the slider with two handles. It needs Robolectric, so it runs with the screenshots. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class RangeSlideTest {
    @get:Rule
    val compose = createComposeRule()

    private var range by mutableStateOf(2 to 8)

    @Before
    fun show() = compose.setContent {
        Box(Modifier.width(300.dp).testTag("slider")) {
            RangeSlide(range.first, range.second, 10, Handle("least", ""), Handle("most", "")) { place, most -> range = if (most) range.first to place else place to range.second }
        }
    }

    private fun touch(what: TouchInjectionScope.() -> Unit) {
        compose.onNodeWithTag("slider").performTouchInput(what)
        compose.waitForIdle()
    }

    private fun TouchInjectionScope.at(place: Int): Offset { val edge = 13.dp.toPx(); return Offset(edge + (width - 2 * edge) * place / 10, centerY) }

    private fun TouchInjectionScope.drag(from: Offset, to: Offset) { down(from); for (i in 1..10) moveTo(from + (to - from) * (i / 10f)); up() }

    @Test fun `drags either handle`() {
        touch { drag(at(2), at(4)) }
        assertEquals(4 to 8, range)
        touch { drag(at(8), at(10)) }
        assertEquals(4 to 10, range)
    }

    @Test fun `a tap moves the nearest handle`() {
        touch { down(at(6)); up() }
        assertEquals(2 to 6, range)
    }

    @Test fun `a handle held past the other stays the same handle`() {
        touch { drag(at(8), at(1)) }
        assertEquals(2 to 1, range) // the page keeps them apart, with SizeRange.limit
    }
}
