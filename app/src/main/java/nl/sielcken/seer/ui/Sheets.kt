package nl.sielcken.seer.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Strings

private val slide = CubicBezierEasing(.2f, .8f, .3f, 1f)

/** Draws the open sheets, the last one on top. Each comes up from the bottom and can be swiped down by its head. */
@Composable
fun Sheets(app: App) = app.sheets.toList().forEach { sheet -> key(sheet) { Over(app, sheet) } }

@Composable
private fun Over(app: App, sheet: Sheet) {
    val c = colours
    val at = remember { Animatable(0f) }
    LaunchedEffect(sheet.open) {
        if (sheet.open) at.animateTo(1f, tween(240, easing = slide))
        else {
            at.animateTo(0f, tween(200))
            app.sheets -= sheet
            sheet.onClosed()
        }
    }
    app.platform.Back(app.sheets.lastOrNull() === sheet) { if (!sheet.busy) sheet.close() }
    Box(
        Modifier.fillMaxSize().drawBehind { drawRect(c.shade, alpha = at.value) }
            .pointerInput(sheet) { detectTapGestures { if (!sheet.busy) sheet.close() } },
        Alignment.BottomCenter,
    ) {
        Box(
            Modifier.statusBarsPadding().padding(top = 24.dp).widthIn(max = 720.dp).fillMaxWidth()
                .graphicsLayer { translationY = size.height * (1 - at.value) + sheet.pulled }
                .clip(RoundedCornerShape(topStart = 8.dp, topEnd = 8.dp)).background(if (sheet.dark) c.side else c.ground)
                .pointerInput(sheet) { detectTapGestures { } }
                .windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime)),
        ) { Ink(if (sheet.dark) c.sideText else c.text) { sheet.content(sheet) } }
    }
}

private fun Modifier.swipeDown(sheet: Sheet) = pointerInput(sheet) {
    detectVerticalDragGestures(
        onDragEnd = { if (sheet.pulled > 72.dp.toPx() && !sheet.busy) sheet.close() else sheet.pulled = 0f },
        onDragCancel = { sheet.pulled = 0f },
    ) { change, by -> change.consume(); sheet.pulled = (sheet.pulled + by).coerceAtLeast(0f) }
}

/**
 * The inside of nearly every sheet: a title with what it is about, [tools] and a button to close it, a part that scrolls
 * and a [foot] that stays. [bar] stays under the head. With [fill] it is as tall as the screen allows. [scroll] off is
 * for a list that scrolls by itself. With [back] it shows a part of what was there, and [under] stands below [about].
 * [onTitle] is where the title leads to, with what it does in words.
 */
@Composable
fun SheetFrame(
    sheet: Sheet,
    title: String,
    about: String? = null,
    tools: @Composable RowScope.() -> Unit = {},
    bar: (@Composable ColumnScope.() -> Unit)? = null,
    foot: (@Composable ColumnScope.() -> Unit)? = null,
    fill: Boolean = false,
    scroll: Boolean = true,
    big: Boolean = false,
    back: (() -> Unit)? = null,
    under: (@Composable () -> Unit)? = null,
    onTitle: Pair<String, () -> Unit>? = null,
    content: @Composable ColumnScope.() -> Unit,
) = Column(if (fill) Modifier.fillMaxHeight() else Modifier) {
    Row(Modifier.fillMaxWidth().swipeDown(sheet).padding(start = if (back != null) 8.dp else 18.dp, top = 16.dp, end = 10.dp, bottom = 10.dp), Arrangement.spacedBy(if (back != null) 2.dp else 12.dp), if (back != null) Alignment.CenterVertically else Alignment.Top) {
        if (back != null) IconBtn("left", Strings.Common.back, kind = Kind.PLAIN, size = 22.dp, onTap = back)
        Column(Modifier.weight(1f)) {
            val head = (if (back != null) Modifier else Modifier.padding(top = 6.dp, bottom = 4.dp)).semantics { heading() }
            if (onTitle != null) Row(Modifier.tap(label = onTitle.first, onTap = onTitle.second), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
                Head(title, head.weight(1f, fill = false), Size.h3)
                Icon("right", 20.dp, color = colours.muted)
            } else Head(title, head, if (big) Size.h2 else Size.h3)
            if (!about.isNullOrEmpty()) Small(about)
            under?.invoke()
        }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            tools()
            IconBtn("x", Strings.Common.close, kind = Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
        }
    }
    if (bar != null) Column(Modifier.padding(horizontal = 18.dp).padding(bottom = 14.dp), Arrangement.spacedBy(10.dp), content = bar)
    Column(
        Modifier.weight(1f, fill).then(if (scroll) Modifier.verticalScroll(rememberScrollState()) else Modifier)
            .padding(horizontal = 18.dp).padding(bottom = 18.dp),
        content = content,
    )
    if (foot != null) Column(Modifier.fillMaxWidth().lineTop(colours.line).padding(horizontal = 18.dp).padding(top = 14.dp, bottom = 16.dp), Arrangement.spacedBy(10.dp), content = foot)
}

/** The buttons at the end of a sheet, side by side while they fit; the main one comes last. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SheetActions(modifier: Modifier = Modifier, top: Dp = 20.dp, content: @Composable RowScope.() -> Unit) =
    FlowRow(modifier.fillMaxWidth().padding(top = top), Arrangement.spacedBy(8.dp), Arrangement.spacedBy(8.dp)) { content() }

// ------------------------------------------------------------ menus

class MenuItem(val label: String, val icon: String? = null, val hint: String? = null, val danger: Boolean = false, val enabled: Boolean = true, val items: List<MenuItem> = emptyList(), val run: () -> Unit = {})

/** A row with [MenuItem.items] opens those in the same sheet, with a way back. [tools] are beside the title. */
fun App.menu(title: String, items: List<MenuItem>, tools: List<MenuItem> = emptyList()) = show { sheet ->
    var inside by remember { mutableStateOf<MenuItem?>(null) }
    val sub = inside
    if (sub != null) platform.Back(true) { inside = null }
    SheetFrame(sheet, sub?.label ?: title, tools = { if (sub == null) MenuTools(sheet, tools) }, back = if (sub != null) ({ inside = null }) else null) { MenuRows(sheet, sub?.items ?: items) { inside = it } }
}

@Composable
private fun MenuTools(sheet: Sheet, tools: List<MenuItem>) = tools.forEach { t -> IconBtn(t.icon.orEmpty(), t.label, kind = Kind.PLAIN, size = 20.dp) { sheet.close(); t.run() } }

@Composable
private fun MenuRows(sheet: Sheet, items: List<MenuItem>, onInside: (MenuItem) -> Unit = {}) {
    val c = colours
    items.forEach { item ->
        Ink(if (item.danger) c.bad else c.text) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = Size.c3).clip(rounded).tap(item.enabled) { if (item.items.isNotEmpty()) onInside(item) else { sheet.close(); item.run() } }.padding(vertical = 6.dp),
                Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
            ) {
                val color = if (item.enabled) LocalInk.current else c.muted
                if (item.icon != null) Icon(item.icon, color = color)
                Column(Modifier.weight(1f)) {
                    Strong(item.label, color = color)
                    if (item.hint != null) Small(item.hint)
                }
                if (item.items.isNotEmpty()) Icon("right")
            }
        }
    }
}

/** The menu of something in a list, which a long press opens. [head] is above the rows, with [tools] beside it. */
@Composable
fun ItemMenu(sheet: Sheet, items: List<MenuItem>, tools: List<MenuItem> = emptyList(), head: @Composable RowScope.() -> Unit) = Column {
    Row(
        Modifier.fillMaxWidth().swipeDown(sheet).lineBottom(colours.line).padding(start = 18.dp, top = 12.dp, end = 10.dp, bottom = 8.dp),
        Arrangement.spacedBy(4.dp), Alignment.CenterVertically,
    ) {
        head()
        MenuTools(sheet, tools)
        IconBtn("x", Strings.Common.close, kind = Kind.PLAIN) { sheet.close() }
    }
    Column(Modifier.weight(1f, false).verticalScroll(rememberScrollState()).padding(start = 18.dp, top = 6.dp, end = 18.dp, bottom = 18.dp)) { MenuRows(sheet, items) }
}

/** The ⋯ button with what you don't need all the time, or another [icon]. Without items there is no button. */
@Composable
fun MenuBtn(title: String, items: List<MenuItem?>, modifier: Modifier = Modifier, small: Boolean = false, enabled: Boolean = true, icon: String = "more", word: String? = null, tools: List<MenuItem> = emptyList()) {
    val app = LocalApp.current
    val list = items.filterNotNull()
    if (list.isEmpty()) return
    if (word != null) WordBtn(icon, word, title, enabled) { app.menu(title, list) }
    else IconBtn(icon, title, modifier, if (small) Kind.PLAIN else Kind.EDGE, 20.dp, enabled) { app.menu(title, list, tools) }
}

/** Picks one of [options]; the one in use has a tick. */
fun <T> App.pick(title: String, options: List<Triple<T, String, String?>>, value: T, about: String? = null, onPick: (T) -> Unit) = show { sheet ->
    SheetFrame(sheet, title, about) {
        options.forEachIndexed { i, (key, label, hint) -> PickRow(label, hint, key == value, i == 0) { sheet.close(); onPick(key) } }
    }
}

@Composable
fun PickRow(label: String, hint: String?, on: Boolean, first: Boolean, onTap: () -> Unit) = Row(
    Modifier.fillMaxWidth().then(if (first) Modifier else Modifier.lineTop(colours.line)).heightIn(min = Size.c3).tap(onTap = onTap).semantics { selected = on }.padding(vertical = 8.dp),
    Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
) {
    Column(Modifier.weight(1f)) {
        Txt(label, weight = FontWeight.Bold)
        if (!hint.isNullOrEmpty()) Small(hint)
    }
    if (on) Icon("check", 20.dp)
}

/** The web app's select: the choice in use in a field, and the others in a sheet. */
@Composable
fun <T> Select(label: String, options: List<Pair<T, String>>, value: T, modifier: Modifier = Modifier, onPanel: Boolean = false, enabled: Boolean = true, strong: Boolean = false, onPick: (T) -> Unit) {
    val app = LocalApp.current
    Row(
        modifier.fillMaxWidth().clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp)).background(if (onPanel) colours.ground else colours.card)
            .lineBottom(colours.edge, 2.dp).heightIn(min = 42.dp)
            .tap(enabled, label = label) { app.pick(label, options.map { Triple(it.first, it.second, null) }, value, onPick = onPick) }
            .padding(horizontal = 12.dp),
        Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
    ) {
        Txt(options.find { it.first == value }?.second.orEmpty(), Modifier.weight(1f), weight = if (strong) FontWeight.SemiBold else FontWeight.Normal, lines = 1)
        Icon("open", 16.dp)
    }
}

// ------------------------------------------------------------ toasts

/** For a bar at the bottom of a page: toasts stay above it. */
@Composable
internal fun Modifier.underToasts(): Modifier {
    val app = LocalApp.current
    DisposableEffect(app) { onDispose { app.barHeight = 0 } }
    return onSizeChanged { app.barHeight = it.height }
}

/** Short messages. They are wider than the page, so they don't line up with it. */
@Composable
fun Toasts(app: App, modifier: Modifier = Modifier) {
    val c = colours
    Column(modifier.padding(8.dp).widthIn(max = 520.dp), Arrangement.spacedBy(8.dp)) {
        app.toasts.toList().forEach { t ->
            key(t.key) {
                Ink(if (t.bad) c.bad else c.onSolid) {
                    Row(
                        Modifier.fillMaxWidth().shadow(8.dp, rounded).clip(rounded).background(if (t.bad) c.badSoft else c.solid)
                            .then(if (t.bad) Modifier.frame(c.bad) else Modifier).tap(role = null) { app.toasts -= t }
                            .padding(4.dp).semantics { liveRegion = LiveRegionMode.Polite },
                    ) {
                        // As far from the edge as the cross of the button.
                        Icon(if (t.bad) "warn" else "check", modifier = Modifier.padding(13.dp))
                        Txt(t.text, Modifier.weight(1f).padding(vertical = 11.dp), weight = FontWeight.SemiBold)
                        IconBtn("x", Strings.Common.close, kind = Kind.PLAIN) { app.toasts -= t }
                    }
                }
            }
        }
    }
}
