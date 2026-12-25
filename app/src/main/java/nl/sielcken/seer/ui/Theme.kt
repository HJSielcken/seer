package nl.sielcken.seer.ui

import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import nl.sielcken.seer.core.model.Colours
import nl.sielcken.seer.core.model.SubtitleFont

/** The colours of the theme in use. */
class Palette(c: Colours) {
    val ground = Color(c.ground)
    val card = Color(c.card)
    val sunk = Color(c.sunk)
    val text = Color(c.text)
    val muted = Color(c.muted)
    val line = Color(c.line)
    val edge = Color(c.edge)
    val solid = Color(c.solid)
    val onSolid = Color(c.onSolid)
    val blue = Color(c.blue)
    val onBlue = Color(c.onBlue)
    val link = Color(c.link)
    val blueSoft = Color(c.blueSoft)
    val track = Color(c.track)
    val yellow = Color(c.yellow)
    val onYellow = Color(c.onYellow)
    val bad = Color(c.bad)
    val badSoft = Color(c.badSoft)
    val side = Color(c.side)
    val sideLine = Color(c.sideLine)
    val sideText = Color(c.sideText)
    val sideMuted = Color(c.sideMuted)
    val sideHover = Color(c.sideHover)
    val shade = Color(c.shade)

    companion object {
        val Light = Palette(Colours.Light)
        val Dark = Palette(Colours.Dark)
    }
}

/** The two typefaces: a narrow one for headings and big numbers, and one for text. The others are for subtitles. */
class Fonts(val head: FontFamily, val body: FontFamily, val rounded: FontFamily = body, val serif: FontFamily = FontFamily.Serif, val typewriter: FontFamily = FontFamily.Monospace) {
    fun of(font: SubtitleFont) = when (font) {
        SubtitleFont.STANDARD -> body
        SubtitleFont.NARROW -> head
        SubtitleFont.ROUNDED -> rounded
        SubtitleFont.SERIF -> serif
        SubtitleFont.TYPEWRITER -> typewriter
    }
}

val LocalPalette = staticCompositionLocalOf { Palette.Light }
val LocalFonts = staticCompositionLocalOf { Fonts(FontFamily.SansSerif, FontFamily.SansSerif) }

/** The colour of text and icons, changed by what is around them. */
val LocalInk = compositionLocalOf { Color.Black }

val colours: Palette @Composable get() = LocalPalette.current

@Composable
fun Ink(color: Color, content: @Composable () -> Unit) = CompositionLocalProvider(LocalInk provides color, content = content)

/** The only sizes: four for text, four for headings, and three heights of buttons, fields and rows. */
object Size {
    val t1 = 12.sp
    val t2 = 13.5.sp
    val t3 = 15.sp
    val t4 = 17.sp
    val h1 = 40.sp
    val h2 = 30.sp
    val h3 = 24.sp
    val h4 = 20.sp
    val c1 = 40.dp
    val c2 = 44.dp
    val c3 = 52.dp
    val page = 18.dp
    val round = 3.dp
}

private val centred = LineHeightStyle(LineHeightStyle.Alignment.Center, LineHeightStyle.Trim.None)

/** Text in the ink around it. */
@Composable
fun Txt(
    text: String,
    modifier: Modifier = Modifier,
    size: TextUnit = Size.t3,
    weight: FontWeight = FontWeight.Normal,
    color: Color = LocalInk.current,
    lines: Int = Int.MAX_VALUE,
    leading: Float = 1.45f,
    align: TextAlign = TextAlign.Start,
    family: FontFamily = LocalFonts.current.body,
    spacing: TextUnit = TextUnit.Unspecified,
) = Txt(AnnotatedString(text), modifier, size, weight, color, lines, leading, align, family, spacing)

@Composable
fun Txt(
    text: AnnotatedString,
    modifier: Modifier = Modifier,
    size: TextUnit = Size.t3,
    weight: FontWeight = FontWeight.Normal,
    color: Color = LocalInk.current,
    lines: Int = Int.MAX_VALUE,
    leading: Float = 1.45f,
    align: TextAlign = TextAlign.Start,
    family: FontFamily = LocalFonts.current.body,
    spacing: TextUnit = TextUnit.Unspecified,
    onLayout: ((TextLayoutResult) -> Unit)? = null,
) = BasicText(
    text, modifier,
    TextStyle(color, size, weight, fontFamily = family, letterSpacing = spacing, lineHeight = leading.em, lineHeightStyle = centred, textAlign = align),
    overflow = if (lines == Int.MAX_VALUE) TextOverflow.Clip else TextOverflow.Ellipsis,
    maxLines = lines,
    // A long name is cut anywhere, not only at a space.
    softWrap = lines > 1,
    onTextLayout = onLayout,
)

/** Small and quiet: the second line of nearly everything. */
@Composable
fun Small(text: String, modifier: Modifier = Modifier, color: Color = colours.muted, lines: Int = Int.MAX_VALUE, weight: FontWeight = FontWeight.Normal) =
    Txt(text, modifier, Size.t2, weight, color, lines)

@Composable
fun Strong(text: String, modifier: Modifier = Modifier, color: Color = LocalInk.current, lines: Int = Int.MAX_VALUE, size: TextUnit = Size.t3, leading: Float = 1.3f) =
    Txt(text, modifier, size, FontWeight.Bold, color, lines, leading)

/** A heading or a big number, in the narrow typeface. */
@Composable
fun Head(
    text: String,
    modifier: Modifier = Modifier,
    size: TextUnit = Size.h3,
    weight: FontWeight = FontWeight.Bold,
    color: Color = LocalInk.current,
    lines: Int = Int.MAX_VALUE,
    align: TextAlign = TextAlign.Start,
) = Txt(text, modifier, size, weight, color, lines, 1f, align, LocalFonts.current.head, (-.01).em)
