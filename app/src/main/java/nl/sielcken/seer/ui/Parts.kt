package nl.sielcken.seer.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.composed
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size as Area
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import nl.sielcken.seer.core.model.SeerIcons
import nl.sielcken.seer.core.model.Status
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone

val rounded = RoundedCornerShape(Size.round)

// ------------------------------------------------------------ touch

/** Something to tap: it darkens a little while it is pressed. */
@OptIn(ExperimentalFoundationApi::class)
fun Modifier.tap(enabled: Boolean = true, role: Role? = Role.Button, label: String? = null, onLong: (() -> Unit)? = null, onTap: () -> Unit): Modifier = composed {
    val touches = remember { MutableInteractionSource() }
    val pressed by touches.collectIsPressedAsState()
    val ink = LocalInk.current
    drawWithContent {
        drawContent()
        if (pressed) drawRect(ink.copy(alpha = .1f))
    }.then(
        if (onLong == null) Modifier.clickable(touches, null, enabled, label, role, onTap)
        else Modifier.combinedClickable(touches, null, enabled, label, role, onLongClick = onLong, onClick = onTap),
    )
}

/** Lets a part of a page reach past its side margins, to the edges of the screen. */
fun Modifier.bleed(by: Dp = Size.page): Modifier = layout { measurable, constraints ->
    val extra = by.roundToPx()
    val wide = measurable.measure(constraints.copy(minWidth = constraints.maxWidth + 2 * extra, maxWidth = constraints.maxWidth + 2 * extra))
    layout(constraints.maxWidth, wide.height) { wide.place(-extra, 0) }
}

/** A line above or below, as the borders of the web app. */
fun Modifier.lineTop(color: Color, width: Dp = 1.dp): Modifier =
    drawBehind { drawRect(color, size = Area(size.width, width.toPx())) }.padding(top = width)

fun Modifier.lineBottom(color: Color, width: Dp = 1.dp): Modifier =
    drawBehind { drawRect(color, Offset(0f, size.height - width.toPx()), Area(size.width, width.toPx())) }.padding(bottom = width)

fun Modifier.lineStart(color: Color, width: Dp): Modifier =
    drawBehind { drawRect(color, size = Area(width.toPx(), size.height)) }

/** A border inside, as the web app's inset shadows. */
fun Modifier.frame(color: Color, width: Dp = 2.dp): Modifier = border(width, color, rounded)

// ------------------------------------------------------------ icons

@Composable
fun Icon(name: String, size: Dp = 18.dp, modifier: Modifier = Modifier, color: Color = LocalInk.current, label: String? = null, stroke: Float? = null) {
    val parts = remember(name) { SeerIcons[name].map { it to PathParser().parsePathString(it.path).toPath() } }
    Canvas(modifier.size(size).then(if (label != null) Modifier.semantics { contentDescription = label } else Modifier)) {
        scale(this.size.width / 24f, Offset.Zero) {
            parts.forEach { (part, path) ->
                if (part.filled) drawPath(path, color)
                drawPath(path, color, style = Stroke(stroke ?: part.stroke, cap = StrokeCap.Round, join = StrokeJoin.Round))
            }
        }
    }
}

// ------------------------------------------------------------ buttons

enum class Kind { EDGE, PRIMARY, SOLID, DANGER, DELETE, PLAIN, PLAIN_DANGER }

@Composable
fun Btn(
    text: String,
    modifier: Modifier = Modifier,
    kind: Kind = Kind.EDGE,
    icon: String? = null,
    enabled: Boolean = true,
    small: Boolean = false,
    padding: Dp = if (small) 12.dp else 16.dp,
    lines: Int = 2,
    size: TextUnit = Size.t3,
    busy: Boolean = false,
    onTap: () -> Unit,
) = BtnBox(modifier, kind, enabled, if (small) Size.c1 else Size.c2, padding, busy = busy, onTap = onTap) {
    if (busy) SmallSpinner(16.dp) else if (icon != null) Icon(icon, 16.dp)
    if (text.isNotEmpty()) Txt(text, Modifier.weight(1f, false), size, FontWeight.SemiBold, leading = 1.2f, align = TextAlign.Center, lines = lines)
}

/** With [busy] it can't be tapped, as what it does is being done; the content says so. */
@Composable
fun BtnBox(
    modifier: Modifier = Modifier,
    kind: Kind = Kind.EDGE,
    enabled: Boolean = true,
    height: Dp = Size.c2,
    padding: Dp = 16.dp,
    label: String? = null,
    busy: Boolean = false,
    onTap: () -> Unit,
    content: @Composable RowScope.() -> Unit,
) {
    val c = colours
    val (fill, border, ink) = when (kind) {
        Kind.EDGE -> Triple(Color.Transparent, c.edge, LocalInk.current)
        Kind.PRIMARY -> Triple(c.blue, c.blue, c.onBlue)
        Kind.SOLID -> Triple(c.solid, c.solid, c.onSolid)
        Kind.DANGER -> Triple(Color.Transparent, c.bad, c.bad)
        Kind.DELETE -> Triple(c.bad, c.bad, c.ground)
        Kind.PLAIN -> Triple(Color.Transparent, Color.Transparent, LocalInk.current)
        Kind.PLAIN_DANGER -> Triple(Color.Transparent, Color.Transparent, c.bad)
    }
    Ink(ink) {
        Row(
            modifier
                .alpha(if (enabled) 1f else .45f)
                .heightIn(min = height)
                .clip(rounded)
                .background(fill)
                .border(2.dp, border, rounded)
                .tap(enabled && !busy, label = label, onTap = onTap)
                .then(if (label != null) Modifier.semantics { contentDescription = label } else Modifier)
                .padding(horizontal = padding, vertical = 2.dp),
            Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
            Alignment.CenterVertically,
            content,
        )
    }
}

/** A square button with only an icon. */
@Composable
fun IconBtn(icon: String, label: String, modifier: Modifier = Modifier, kind: Kind = Kind.EDGE, size: Dp = 18.dp, enabled: Boolean = true, busy: Boolean = false, onTap: () -> Unit) =
    BtnBox(modifier.width(44.dp), kind, enabled, padding = 0.dp, label = label, busy = busy, onTap = onTap) { if (busy) SmallSpinner(size) else Icon(icon, size) }

/** An icon with a word under it, as in the bar with the pages. [label] says more to who can't see it. */
@Composable
fun WordBtn(icon: String, word: String, label: String = word, enabled: Boolean = true, onTap: () -> Unit) =
    BtnBox(Modifier, Kind.PLAIN, enabled, padding = 6.dp, label = label, onTap = onTap) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(icon, 20.dp)
            Txt(word, size = Size.t1, weight = FontWeight.SemiBold, leading = 1.2f, lines = 1)
        }
    }

/** A button that looks like a link. */
@Composable
fun LinkBtn(text: String, modifier: Modifier = Modifier, icon: String? = null, color: Color = colours.link, size: TextUnit = Size.t3, enabled: Boolean = true, onTap: () -> Unit) =
    Row(modifier.heightIn(min = 32.dp).tap(enabled, onTap = onTap), Arrangement.spacedBy(5.dp), Alignment.CenterVertically) {
        if (icon != null) Icon(icon, 15.dp, color = color)
        Txt(text, Modifier.weight(1f, false), size, FontWeight.SemiBold, color, leading = 1.2f)
    }

/** One choice of a few, side by side. */
@Composable
fun <T> Seg(options: List<Pair<T, String>>, value: T, modifier: Modifier = Modifier, fill: Boolean = false, counts: Map<T, Int> = emptyMap(), icons: List<String> = emptyList(), onPick: (T) -> Unit) {
    val c = colours
    Row(modifier.clip(rounded).border(2.dp, c.edge, rounded).padding(2.dp)) {
        options.forEachIndexed { i, (key, label) ->
            val on = key == value
            Ink(if (on) c.onSolid else LocalInk.current) {
                Row(
                    Modifier.then(if (fill) Modifier.weight(label.length + 4f) else Modifier.weight(1f, false))
                        .heightIn(min = 40.dp).background(if (on) c.solid else Color.Transparent)
                        .tap(role = Role.RadioButton) { if (!on) onPick(key) }.semantics { selected = on }.padding(horizontal = if (fill) 4.dp else 12.dp),
                    Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
                ) {
                    icons.getOrNull(i)?.let { Icon(it, 16.dp) }
                    Txt(label, weight = FontWeight.SemiBold, leading = 1.2f, lines = 1)
                    counts[key]?.let { Txt("$it", Modifier.alpha(.75f), weight = FontWeight.Bold, lines = 1) }
                }
            }
        }
    }
}

/** Icons to choose from, such as posters or a list. */
@Composable
fun <T> IconSeg(options: List<Triple<T, String, String>>, value: T, modifier: Modifier = Modifier, onPick: (T) -> Unit) {
    val c = colours
    Row(modifier.clip(rounded).border(2.dp, c.edge, rounded).padding(2.dp)) {
        options.forEach { (key, icon, label) ->
            val on = key == value
            Ink(if (on) c.onSolid else LocalInk.current) {
                Box(
                    Modifier.size(38.dp, 40.dp).background(if (on) c.solid else Color.Transparent)
                        .tap(role = Role.RadioButton, label = label) { onPick(key) }.semantics { selected = on; contentDescription = label },
                    Alignment.Center,
                ) { Icon(icon, 20.dp) }
            }
        }
    }
}

/** The filters of a page: one row that scrolls sideways past the edges. */
@Composable
fun <T> Chips(options: List<Pair<T, String>>, value: T, modifier: Modifier = Modifier, counts: Map<T, Int> = emptyMap(), onPick: (T) -> Unit) {
    val c = colours
    androidx.compose.foundation.lazy.LazyRow(
        modifier.bleed(), rowState(options.joinToString { it.second }), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = Size.page),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        items(options.size) { i ->
            val (key, label) = options[i]
            val on = key == value
            Ink(if (on) c.onSolid else LocalInk.current) {
                Row(
                    Modifier.heightIn(min = Size.c1).clip(rounded).background(if (on) c.solid else Color.Transparent)
                        .border(1.dp, if (on) c.solid else c.edge, rounded)
                        .tap(role = Role.RadioButton) { onPick(key) }.semantics { selected = on }.padding(horizontal = 12.dp),
                    Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
                ) {
                    Txt(label, weight = FontWeight.SemiBold, lines = 1)
                    counts[key]?.let { Txt("$it", Modifier.alpha(.75f), weight = FontWeight.Bold, lines = 1) }
                }
            }
        }
    }
}

// ------------------------------------------------------------ marks

@Composable
fun Tag(text: String, modifier: Modifier = Modifier, tone: Tone = Tone.PLAIN, small: Boolean = false, tight: Boolean = false) {
    val c = colours
    val (fill, ink) = when (tone) {
        Tone.READY -> c.yellow to c.onYellow
        Tone.BUSY -> c.blue to c.onBlue
        Tone.SEARCHING -> c.blueSoft to c.link
        Tone.BAD -> c.badSoft to c.bad
        Tone.PLAIN -> c.sunk to c.text
        Tone.QUIET -> c.sunk to c.muted
    }
    Txt(
        text, modifier.clip(RoundedCornerShape(2.dp)).background(fill).padding(horizontal = if (tight) 5.dp else if (small) 6.dp else 8.dp, vertical = if (small) 2.dp else 3.dp),
        if (tight) 11.sp else if (small) Size.t1 else Size.t2, FontWeight.SemiBold, ink, 1, 1.4f,
    )
}

@Composable
fun Badge(status: String, modifier: Modifier = Modifier, small: Boolean = false, tight: Boolean = false) {
    if (status.isEmpty()) return
    val known = Status.of(status)
    Tag(known?.label ?: status, modifier, known?.tone ?: Tone.PLAIN, small, tight)
}

/** A number on a tab or a row. */
@Composable
fun CountMark(n: Int, modifier: Modifier = Modifier, quiet: Boolean = false, small: Boolean = false) {
    if (n <= 0) return
    val c = colours
    Txt(
        "$n", modifier.clip(rounded).background(if (quiet) c.sideLine else c.blue).defaultMinSize(minWidth = if (small) 18.dp else 22.dp)
            .padding(horizontal = if (small) 4.dp else 6.dp, vertical = if (small) 0.dp else 1.dp),
        if (small) Size.t1 else Size.t2, FontWeight.Bold, c.onBlue, 1, align = TextAlign.Center,
    )
}

@Composable
fun Progress(part: Double, modifier: Modifier = Modifier, color: Color = colours.blue) {
    val c = colours
    Box(modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(2.dp)).background(c.line)) {
        Box(Modifier.fillMaxHeight().fillMaxWidth(part.coerceIn(0.0, 1.0).toFloat()).background(color))
    }
}

@Composable
fun Spinner(modifier: Modifier = Modifier, size: Dp = 34.dp, width: Dp = 4.dp, color: Color = colours.blue) {
    val ring = colours.line
    val turn by rememberInfiniteTransition().animateFloat(0f, 360f, infiniteRepeatable(tween(800, easing = LinearEasing)))
    Canvas(modifier.size(size).semantics { contentDescription = Strings.App.loading }) {
        val stroke = Stroke(width.toPx())
        val inset = width.toPx() / 2
        val area = Area(this.size.width - 2 * inset, this.size.height - 2 * inset)
        drawArc(ring, 0f, 360f, false, Offset(inset, inset), area, style = stroke)
        drawArc(color, turn - 135f, 90f, false, Offset(inset, inset), area, style = stroke)
    }
}

/** In a button, in the place of its icon and in the colour of its text. */
@Composable
fun SmallSpinner(size: Dp) = Spinner(size = size, width = 2.dp, color = LocalInk.current)

/** The place something takes while it loads. */
@Composable
fun Skeleton(modifier: Modifier = Modifier) = Box(modifier.clip(rounded).background(colours.sunk))

@Composable
fun SkeletonRows(n: Int, height: Dp = 56.dp, gap: Dp = 12.dp) =
    Column(verticalArrangement = Arrangement.spacedBy(gap)) { repeat(n) { Skeleton(Modifier.fillMaxWidth().height(height)) } }

@Composable
fun ErrorBox(text: String, modifier: Modifier = Modifier) {
    val c = colours
    Txt(
        text, modifier.fillMaxWidth().padding(vertical = 14.dp).clip(rounded).background(c.badSoft).lineStart(c.bad, 6.dp)
            .padding(start = 20.dp, end = 14.dp, top = 12.dp, bottom = 12.dp),
        weight = FontWeight.SemiBold, color = c.bad,
    )
}

// ------------------------------------------------------------ pictures

/** TMDB's pictures, by the path the server gives. */
fun tmdbPicture(path: String?, size: String = "w342"): String? = path?.takeIf { it.isNotEmpty() }?.let { "https://image.tmdb.org/t/p/$size$it" }

/** The picture of a [Thumb]. */
fun thumbPicture(path: String?) = tmdbPicture(path, "w92")

@Composable
fun Picture(url: String?, modifier: Modifier = Modifier, description: String? = null, scale: ContentScale = ContentScale.Crop, align: Alignment = Alignment.Center) =
    Box(modifier.background(colours.sunk)) {
        if (url != null) LocalApp.current.platform.Picture(url, description, Modifier.matchParentSize(), scale, align)
    }

@Composable
fun Poster(path: String?, title: String, modifier: Modifier = Modifier, size: String = "w342") {
    val url = tmdbPicture(path, size)
    val shape = modifier.fillMaxWidth().aspectRatio(2 / 3f).clip(rounded)
    if (url != null) Picture(url, shape, title)
    else Box(shape.background(colours.sunk).padding(12.dp), Alignment.BottomStart) { Head(title, size = Size.h4, color = colours.muted) }
}

@Composable
fun Thumb(path: String?, modifier: Modifier = Modifier, width: Dp = 44.dp) =
    Picture(thumbPicture(path), modifier.width(width).aspectRatio(2 / 3f).clip(RoundedCornerShape(2.dp)))

// ------------------------------------------------------------ fields

@Composable
fun Field(
    value: String,
    onValue: (String) -> Unit,
    modifier: Modifier = Modifier,
    placeholder: String = "",
    secret: Boolean = false,
    number: Boolean = false,
    keyboard: KeyboardType = if (number) KeyboardType.Number else if (secret) KeyboardType.Password else KeyboardType.Text,
    action: ImeAction = ImeAction.Done,
    onAction: (() -> Unit)? = null,
    lines: Int = 1,
    onPanel: Boolean = false,
    label: String? = null,
    unit: String? = null,
    enabled: Boolean = true,
    fill: ContentType? = null, // what a password manager may fill in
) {
    val c = colours
    val style = TextStyle(c.text, Size.t3, fontFamily = LocalFonts.current.body)
    BasicTextField(
        value, onValue,
        modifier.fillMaxWidth().then(if (label != null) Modifier.semantics { contentDescription = label } else Modifier)
            .then(if (fill != null) Modifier.semantics { contentType = fill } else Modifier),
        enabled = enabled,
        textStyle = style, singleLine = lines == 1, minLines = lines, cursorBrush = SolidColor(c.link),
        keyboardOptions = KeyboardOptions(keyboardType = keyboard, imeAction = if (lines > 1) ImeAction.Default else action),
        keyboardActions = KeyboardActions(onAny = { if (onAction != null) onAction() else defaultKeyboardAction(action) }),
        visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
        decorationBox = { inner ->
            Row(
                Modifier.clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp)).background(if (onPanel) c.ground else c.card).lineBottom(c.edge, 2.dp)
                    .heightIn(min = 42.dp).padding(horizontal = 12.dp, vertical = if (lines > 1) 10.dp else 0.dp),
                Arrangement.spacedBy(8.dp), if (lines > 1) Alignment.Top else Alignment.CenterVertically,
            ) {
                Box(Modifier.weight(1f)) {
                    if (value.isEmpty()) Txt(placeholder, color = c.muted, lines = lines, leading = 1.2f)
                    inner()
                }
                if (unit != null) Txt(unit, color = c.muted)
            }
        },
    )
}

/** A field with its name above it and a word of explanation below. */
@Composable
fun Labelled(label: String, modifier: Modifier = Modifier, hint: String? = null, changed: Boolean = false, content: @Composable () -> Unit) =
    Column(modifier.fillMaxWidth()) {
        Row(Modifier.padding(bottom = 6.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            Strong(label, Modifier.weight(1f, false))
            if (changed) ChangedMark()
        }
        content()
        if (!hint.isNullOrEmpty()) Small(hint, Modifier.padding(top = 5.dp))
    }

@Composable
fun ChangedMark() = Txt(
    Strings.Settings.changed, Modifier.clip(RoundedCornerShape(2.dp)).background(colours.solid).padding(horizontal = 6.dp, vertical = 1.dp),
    Size.t1, FontWeight.SemiBold, colours.onSolid, 1,
)

@Composable
fun CheckMark(on: Boolean, partly: Boolean = false, enabled: Boolean = true) {
    val c = colours
    val shape = rounded
    Box(
        Modifier.alpha(if (enabled) 1f else .55f).size(24.dp).clip(shape).background(if (on) c.blue else c.card).border(2.dp, if (on) c.blue else c.edge, shape),
        Alignment.Center,
    ) {
        if (on) Icon("check", 20.dp, color = c.onBlue, stroke = 3f)
        else if (partly) Box(Modifier.size(12.dp, 3.dp).background(c.text))
    }
}

@Composable
fun RadioMark(on: Boolean) = Box(
    Modifier.size(24.dp).clip(CircleShape).background(colours.card).border(if (on) 7.dp else 2.dp, if (on) colours.blue else colours.edge, CircleShape),
)

@Composable
fun SwitchMark(on: Boolean, small: Boolean = false, enabled: Boolean = true) {
    val c = colours
    val knob = if (small) 14.dp else 20.dp
    Box(
        Modifier.alpha(if (enabled) 1f else .55f).requiredSize(if (small) 38.dp else 54.dp, if (small) 22.dp else 30.dp).clip(rounded)
            .background(if (on) c.blue else if (small) Color.Transparent else c.card).border(2.dp, if (on) c.blue else c.edge, rounded).padding(if (small) 4.dp else 5.dp),
        if (on) Alignment.CenterEnd else Alignment.CenterStart,
    ) { Box(Modifier.size(knob).clip(RoundedCornerShape(2.dp)).background(if (on) c.onBlue else c.edge)) }
}

/** A line to tick, with an explanation under it. */
@Composable
fun CheckRow(
    text: String,
    on: Boolean,
    modifier: Modifier = Modifier,
    hint: String? = null,
    enabled: Boolean = true,
    partly: Boolean = false,
    line: Boolean = false,
    radio: Boolean = false,
    end: (@Composable () -> Unit)? = null,
    onChange: (Boolean) -> Unit,
) = Row(
    modifier.fillMaxWidth().then(if (line) Modifier.lineTop(colours.line) else Modifier)
        .tap(enabled, if (radio) Role.RadioButton else Role.Checkbox) { onChange(if (radio) true else !on) }
        .semantics { if (radio) selected = on else toggleableState = if (partly) ToggleableState.Indeterminate else ToggleableState(on) }
        .heightIn(min = if (line) 48.dp else if (radio) 44.dp else Size.c1).padding(vertical = if (line) 12.dp else if (hint != null) 10.dp else 6.dp),
    Arrangement.spacedBy(14.dp), if (hint != null) Alignment.Top else Alignment.CenterVertically,
) {
    if (radio) RadioMark(on) else CheckMark(on, partly, enabled)
    Column(Modifier.weight(1f)) {
        Strong(text, color = if (enabled) LocalInk.current else colours.muted)
        if (!hint.isNullOrEmpty()) Small(hint)
    }
    end?.invoke()
}

@Composable
fun SwitchRow(text: String, on: Boolean, modifier: Modifier = Modifier, hint: String? = null, enabled: Boolean = true, changed: Boolean = false, gap: Dp = 18.dp, onChange: (Boolean) -> Unit) = Row(
    modifier.fillMaxWidth().tap(enabled, Role.Switch) { onChange(!on) }
        .semantics { toggleableState = ToggleableState(on) }.heightIn(min = Size.c2).padding(vertical = 4.dp),
    Arrangement.spacedBy(gap), Alignment.CenterVertically,
) {
    Column(Modifier.weight(1f)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Strong(text, Modifier.weight(1f, false))
            if (changed) ChangedMark()
        }
        if (!hint.isNullOrEmpty()) Small(hint)
    }
    SwitchMark(on, enabled = enabled)
}

// ------------------------------------------------------------ parts of a page

@Composable
fun PageTitle(text: String, modifier: Modifier = Modifier) =
    // The letters stand a little lower in their line here than in a browser.
    Txt(text, modifier.offset(y = (-5).dp).semantics { heading() }, Size.h1, FontWeight.ExtraBold, leading = .95f, family = LocalFonts.current.head)

@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier) = Head(text, modifier.semantics { heading() }, Size.h2)

/** The title of a page with its buttons beside it, and a sentence under both. */
@Composable
fun PageHead(title: String, lead: String? = null, bottom: Dp = 10.dp, actions: (@Composable RowScope.() -> Unit)? = null) = Column(Modifier.fillMaxWidth().padding(bottom = bottom)) {
    Row(Modifier.fillMaxWidth().heightIn(min = if (actions == null) 0.dp else 44.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        PageTitle(title, Modifier.weight(1f))
        actions?.invoke(this)
    }
    if (!lead.isNullOrEmpty()) Txt(lead, Modifier.padding(top = 4.dp))
}

/** A heading that opens and closes what is under it. */
@Composable
fun Drawer(title: String, open: Boolean, onToggle: () -> Unit, modifier: Modifier = Modifier, small: Boolean = false, end: (@Composable () -> Unit)? = null, content: @Composable ColumnScope.() -> Unit) =
    Column(modifier.fillMaxWidth().padding(top = if (small) 10.dp else 32.dp).lineTop(if (small) colours.line else colours.edge, if (small) 1.dp else 2.dp).padding(bottom = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Row(
                Modifier.weight(1f).heightIn(min = if (small) Size.c2 else Size.c3).tap(onTap = onToggle)
                    .semantics { stateDescription = if (open) "open" else "closed"; heading() },
                Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
            ) {
                Icon(if (open) "open" else "right", if (small) 14.dp else 18.dp)
                if (small) Strong(title) else Head(title)
            }
            end?.invoke()
        }
        if (open) content()
    }

/**
 * A row of a title's page that opens: a season, a folder or a day. [line] says what is in it. [beside] is part of what
 * you tap, and [start] and [end] aren't.
 */
@Composable
fun SectionRow(
    open: Boolean, title: String, line: String, onToggle: () -> Unit, onLong: (() -> Unit)? = null, thin: Boolean = false, tint: Color? = null,
    start: (@Composable () -> Unit)? = null, beside: (@Composable () -> Unit)? = null, end: (@Composable RowScope.() -> Unit)? = null,
) = Row(Modifier.fillMaxWidth().lineTop(if (thin) colours.line else colours.edge, if (thin) 1.dp else 2.dp).padding(vertical = 4.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
    start?.invoke()
    Row(
        Modifier.weight(1f).heightIn(min = Size.c3).tap(onLong = onLong, onTap = onToggle).semantics { stateDescription = if (open) "open" else "closed" }.padding(vertical = 6.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Icon(if (open) "open" else "right")
        Column(Modifier.weight(1f)) {
            Head(title)
            Small(line, Modifier.padding(top = 2.dp), color = tint ?: colours.muted)
        }
        beside?.invoke()
    }
    end?.invoke(this)
}

/** Two columns of a name and what it is. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun Facts(items: List<Pair<String, String>>, modifier: Modifier = Modifier) = Column(modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
    val shown = items.filter { it.second.isNotEmpty() }
    var i = 0
    while (i < shown.size) {
        // A long one gets the whole width.
        val pair = if (shown[i].second.length <= 28 && i + 1 < shown.size && shown[i + 1].second.length <= 28) shown.subList(i, i + 2) else shown.subList(i, i + 1)
        Row(horizontalArrangement = Arrangement.spacedBy(20.dp)) {
            pair.forEach { (name, text) ->
                Column(Modifier.weight(1f)) {
                    Small(name)
                    Txt(text, size = Size.t2)
                }
            }
            if (pair.size == 1 && pair[0].second.length <= 28) Spacer(Modifier.weight(1f))
        }
        i += pair.size
    }
}

@Composable
fun Panel(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) =
    Column(modifier.fillMaxWidth().clip(rounded).background(colours.card).padding(18.dp), content = content)

/** A row of cards in a grid: [columns] beside each other, the last row filled up with nothing. */
@Composable
fun <T> GridRow(items: List<T>, columns: Int, modifier: Modifier = Modifier, gap: Dp = 10.dp, content: @Composable (T) -> Unit) =
    Row(modifier.fillMaxWidth(), Arrangement.spacedBy(gap)) {
        items.forEach { Box(Modifier.weight(1f)) { content(it) } }
        repeat(columns - items.size) { Spacer(Modifier.weight(1f)) }
    }

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun Flow(modifier: Modifier = Modifier, gap: Dp = 8.dp, down: Dp = gap, content: @Composable () -> Unit) =
    FlowRow(modifier, Arrangement.spacedBy(gap), Arrangement.spacedBy(down)) { content() }

/** A field to search in what is on the page, with a cross to empty it. */
@Composable
fun SearchField(value: String, placeholder: String, modifier: Modifier = Modifier, onPanel: Boolean = false, icon: String? = null, onAction: (() -> Unit)? = null, onValue: (String) -> Unit) = Box(modifier.fillMaxWidth(), Alignment.CenterStart) {
    val c = colours
    BasicTextField(
        value, onValue, Modifier.fillMaxWidth().semantics { contentDescription = placeholder },
        textStyle = TextStyle(c.text, Size.t3, fontFamily = LocalFonts.current.body), singleLine = true, cursorBrush = SolidColor(c.link),
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search), keyboardActions = KeyboardActions(onAny = { if (onAction != null) onAction() else defaultKeyboardAction(ImeAction.Done) }),
        decorationBox = { inner ->
            Row(
                Modifier.clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp)).background(if (onPanel) c.ground else c.card).lineBottom(c.edge, 2.dp)
                    .heightIn(min = 42.dp).padding(start = 12.dp, end = 46.dp),
                Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
            ) {
                if (icon != null) Icon(icon, stroke = 2.4f)
                Box(Modifier.weight(1f)) {
                    if (value.isEmpty()) Txt(placeholder, color = c.muted, lines = 1, leading = 1.2f)
                    inner()
                }
            }
        },
    )
    if (value.isNotEmpty()) Box(Modifier.align(Alignment.CenterEnd)) { IconBtn("x", Strings.Common.clear, kind = Kind.PLAIN) { onValue("") } }
}
