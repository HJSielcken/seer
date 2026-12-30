package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlin.math.roundToLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.datetime.plus
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.CastState
import nl.sielcken.seer.core.model.Connection
import nl.sielcken.seer.core.model.NotifyInfo
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.PermissionInfo
import nl.sielcken.seer.core.model.Quality
import nl.sielcken.seer.core.model.RESOLUTIONS
import nl.sielcken.seer.core.model.SectionState
import nl.sielcken.seer.core.model.SettingsGroup
import nl.sielcken.seer.core.model.SettingsSection
import nl.sielcken.seer.core.model.SizeRange
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.SystemStatus
import nl.sielcken.seer.core.model.Transfer
import nl.sielcken.seer.core.model.allLanguages
import nl.sielcken.seer.core.model.at
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.failing
import nl.sielcken.seer.core.model.fixed
import nl.sielcken.seer.core.model.gigabytes
import nl.sielcken.seer.core.model.heading
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.kept
import nl.sielcken.seer.core.model.keptBy
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.languageName
import nl.sielcken.seer.core.model.limitsNow
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.number
import nl.sielcken.seer.core.model.on
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.sameSetting
import nl.sielcken.seer.core.model.shown
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.texts
import nl.sielcken.seer.core.model.with

private val w = Strings.Settings
private val f = Strings.Form

/** The settings as they are being changed, and as the server has them. They are saved all at once. */
@Stable
class Draft(first: JsonElement) {
    var now by mutableStateOf(first)
        private set
    var saved by mutableStateOf(first)
        private set
    val dirty get() = now != saved

    operator fun set(path: String, value: JsonElement) { now = now.with(path, value) }
    operator fun set(path: String, value: String) = set(path, JsonPrimitive(value))
    operator fun set(path: String, value: Boolean) = set(path, JsonPrimitive(value))
    operator fun set(path: String, value: List<String>) = set(path, textList(value))
    fun changed(path: String) = !sameSetting(now.at(path), saved.at(path))
    fun load(settings: JsonElement) { now = settings; saved = settings }
    fun undo() { now = saved }

    suspend fun save(app: App) = load(app.client.put("/settings", now))
}

/** An overview of how everything is doing, and the settings per section. All of them edit one draft. */
@Composable
fun SettingsPage(route: String) {
    val app = LocalApp.current
    val system = fetch<SystemStatus>("/system", 30_000)
    var draft by remember { mutableStateOf<Draft?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var key by rememberSaveable { mutableStateOf(route.substringBefore('?').removePrefix("/settings").trim('/')) }
    var words by rememberSaveable { mutableStateOf("") }
    var found by rememberSaveable { mutableStateOf(false) }
    val section = SettingsSection.of(key)
    val visible by app.platform.visible
    // Saving sends every setting, so don't start from what they were before the app was left. Never touches what is being changed.
    LaunchedEffect(visible) {
        if (!visible || draft?.dirty == true || busy) return@LaunchedEffect
        try {
            val settings = app.client.get<JsonElement>("/settings")
            val old = draft
            if (old == null) draft = Draft(settings) else if (!old.dirty) old.load(settings)
        } catch (e: CancellationException) { throw e } catch (e: Exception) { if (draft == null) error = problem(e) }
    }
    app.platform.Back(section != null) { key = ""; found = false }
    val d = draft
    // A section starts at its top, and going back returns to where you were in the overview.
    val overview = rememberLazyListState()
    val own = key(key) { rememberLazyListState() }
    // While the settings load the page is short, which would lose the place.
    val scroll = if (d == null) rememberLazyListState() else if (section == null) overview else own
    Box(Modifier.fillMaxSize()) {
        PageList(scroll) {
            item {
                PageHead(Page.SETTINGS.label, bottom = 8.dp)
                error?.let { ErrorBox(it) }
                if (d == null) { if (error == null) SkeletonRows(6); return@item }
                val hits = SettingsSection.find(words)
                SearchField(words, w.find, onAction = { hits.firstOrNull()?.let { key = it.first.key; words = ""; found = true } }) { words = it }
                if (words.isNotBlank()) Column(Modifier.padding(top = 12.dp, bottom = 28.dp)) {
                    hits.forEach { (s, terms) ->
                        Row(Modifier.fillMaxWidth().lineTop(colours.line).tap { key = s.key; words = ""; found = true }.padding(horizontal = 12.dp, vertical = 9.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) { Strong(s.label); if (terms.isNotEmpty()) Small(terms.take(3).joinToString(", ")) }
                            if (s.state(d.now, system.data).first == SectionState.BAD) Icon("warn")
                        }
                    }
                    if (hits.isEmpty()) Txt(w.notFound, color = colours.muted)
                }
                Select(w.section, listOf("" to w.overview) + SettingsSection.entries.map { it.key to it.label }, key, Modifier.padding(top = 12.dp, bottom = 22.dp), strong = true) {
                    if (it.isEmpty()) overview.requestScrollToItem(0)
                    key = it; found = false
                }
                Head(section?.label ?: w.overview, Modifier.padding(bottom = 14.dp).semantics { heading() }, Size.h2, FontWeight.ExtraBold)
                CompositionLocalProvider(LocalDraft provides d, LocalFound provides found) {
                    if (section == null) Overview(system.data) { key = it.key; found = false }
                    else key(section, found) { Warnings(section, system.data); Body(section) }
                }
                Spacer(Modifier.height(if (d.dirty) 80.dp else 0.dp))
            }
        }
        if (d?.dirty == true) Box(Modifier.align(Alignment.BottomCenter)) {
            SaveBar(busy, { d.undo() }) {
                app.launch { busy = true; try { d.save(app); app.toast(Strings.Common.settingsSaved); system.reload() } finally { busy = false } }
            }
        }
    }
}

private val LocalDraft = staticCompositionLocalOf<Draft> { error("No settings") }

/** Came here through Find a setting. That opens what is folded, as what was looked for may be in there. */
private val LocalFound = staticCompositionLocalOf { false }

@Composable
private fun Overview(system: SystemStatus?, onOpen: (SettingsSection) -> Unit) {
    val d = LocalDraft.current
    val c = colours
    SettingsGroup.entries.forEachIndexed { i, group ->
        Head(group.label, Modifier.padding(top = if (i == 0) 0.dp else 28.dp, bottom = 10.dp).semantics { heading() })
        SettingsSection.entries.filter { it.group == group }.forEach { s ->
            val (state, text) = s.state(d.now, system)
            val bad = state == SectionState.BAD
            Ink(if (bad) c.bad else c.text) {
                Row(Modifier.fillMaxWidth().lineTop(c.line).tap { onOpen(s) }.padding(vertical = 11.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                    Box(Modifier.width(22.dp), Alignment.Center) {
                        when (state) {
                            SectionState.OK -> Icon("check", 22.dp)
                            SectionState.BAD -> Icon("warn", 22.dp)
                            SectionState.ON -> Box(Modifier.size(10.dp).clip(CircleShape).background(c.muted))
                            SectionState.OFF -> Box(Modifier.size(12.dp, 3.dp).clip(rounded).background(c.muted))
                        }
                    }
                    Column(Modifier.weight(1f)) { Strong(s.label); if (text.isNotEmpty()) Small(text, color = if (bad) c.bad else c.muted) }
                    Icon("right")
                }
            }
        }
    }
}

/** What in a section needs a look. */
@Composable
private fun Warnings(section: SettingsSection, system: SystemStatus?) {
    val text = section.missing(LocalDraft.current.now, system)
    val failing = if (section == SettingsSection.INDEXERS) system.failing else emptyList()
    if (text == null && failing.isEmpty()) return
    Column(Modifier.padding(bottom = 28.dp), Arrangement.spacedBy(8.dp)) {
        if (text != null) Trouble { Txt(text) }
        failing.forEach { x ->
            Trouble {
                var open by remember { mutableStateOf(false) }
                Strong(x.name)
                Txt(x.trouble)
                LinkBtn(Strings.Common.details, icon = if (open) "open" else "right", color = colours.text, size = Size.t2) { open = !open }
                if (open) Txt(x.lastError, color = colours.muted, size = Size.t2, family = FontFamily.Monospace)
            }
        }
    }
}

@Composable
private fun Trouble(content: @Composable ColumnScope.() -> Unit) = Ink(colours.bad) {
    Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
        Icon("warn", modifier = Modifier.padding(top = 2.dp))
        Column(Modifier.weight(1f), content = content)
    }
}

// ------------------------------------------------------------ fields

@Composable
fun Group(title: String? = null, content: @Composable ColumnScope.() -> Unit) = Column(Modifier.fillMaxWidth().padding(bottom = 32.dp).lineTop(colours.edge, 2.dp).padding(top = 14.dp)) {
    if (title != null) Head(title, Modifier.padding(bottom = 14.dp).semantics { heading() })
    Column(verticalArrangement = Arrangement.spacedBy(20.dp), content = content)
}

/** A setting that is filled in in .env, which only shows what it is. */
@Composable
private fun Fixed(label: String, value: String, from: String) = Labelled(label, hint = from) {
    Txt(value)
}

@Composable
private fun TextSetting(path: String, label: String, placeholder: String = "", hint: String? = null, secret: Boolean = false, keyboard: KeyboardType = if (secret) KeyboardType.Password else KeyboardType.Text) {
    val d = LocalDraft.current
    d.saved.fixed(path)?.let { return Fixed(label, if (secret) "••••••••" else d.saved.text(path), it) }
    Labelled(label, hint = hint, changed = d.changed(path)) { Field(d.now.text(path), { d[path] = it }, placeholder = placeholder, secret = secret, keyboard = keyboard, label = label) }
}

@Composable
private fun NumberSetting(path: String, label: String, hint: String? = null, unit: String? = null) {
    val d = LocalDraft.current
    d.saved.fixed(path)?.let { return Fixed(label, listOfNotNull("${d.saved.number(path).toLong()}", unit).joinToString(" "), it) }
    Labelled(label, hint = hint, changed = d.changed(path)) {
        Field(
            "${d.now.number(path).toLong()}", { text ->
                val number = text.toDoubleOrNull() ?: if (text.isBlank()) 0.0 else return@Field
                if (number >= 0) d[path] = JsonPrimitive(number.roundToLong())
            }, number = true, keyboard = KeyboardType.Number, unit = unit, label = label,
        )
    }
}

/** Lines of [Fold] right under each other, inside a [Group] that keeps its parts apart. */
@Composable
private fun Folds(content: @Composable ColumnScope.() -> Unit) = Column(content = content)

/**
 * One line that opens to the settings inside, so a page starts short. [paths] are what it holds, to mark a change
 * inside; [on] is the path of its switch, if it has one.
 */
@Composable
private fun Fold(label: String, hint: String? = null, paths: List<String> = emptyList(), on: String? = null, start: Boolean = false, content: @Composable ColumnScope.() -> Unit) {
    val d = LocalDraft.current
    val found = LocalFound.current
    var open by rememberSaveable { mutableStateOf(found || start) }
    Column(Modifier.fillMaxWidth().lineTop(colours.line)) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
            Row(
                Modifier.weight(1f).tap { open = !open }.semantics { stateDescription = if (open) f.opened else f.closed }.heightIn(min = 60.dp).padding(vertical = 8.dp),
                Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Strong(label, Modifier.weight(1f, false))
                        if (paths.any(d::changed)) ChangedMark()
                    }
                    if (!hint.isNullOrEmpty()) Small(hint)
                }
                Icon(if (open) "open" else "right")
            }
            if (on != null) {
                val isOn = d.now.on(on)
                Box(Modifier.tap(role = Role.Switch) { d[on] = !isOn }.semantics { contentDescription = label; toggleableState = ToggleableState(isOn) }.heightIn(min = Size.c2), Alignment.Center) { SwitchMark(isOn, enabled = true) }
            }
        }
        if (open) Column(Modifier.padding(top = 8.dp, bottom = 22.dp), Arrangement.spacedBy(20.dp), content = content)
    }
}

/** The smallest and biggest size of one [kind] of title, as a line with two handles, with what that comes to for one of [minutes]. */
@Composable
private fun SizeSetting(kind: String, label: String, least: String, most: String, minutes: Int, what: String) {
    val d = LocalDraft.current
    val paths = listOf("profile.${kind}MinMBPerHour", "profile.${kind}MaxMBPerHour")
    val (min, max) = paths.map { d.now.number(it) }
    val from = SizeRange.place(min, false)
    val to = SizeRange.place(max, true)
    val per = minutes / 60.0
    fun move(place: Int, isMost: Boolean) {
        val next = SizeRange.limit(place, if (isMost) from else to, isMost)
        if (next != if (isMost) to else from) d[paths[if (isMost) 1 else 0]] = JsonPrimitive(SizeRange.size(next))
    }
    Labelled(label, hint = SizeRange.text(min * per, max * per)?.let { w.sizeFor(it, what) }, changed = paths.any(d::changed)) {
        Column {
            Txt(SizeRange.text(min, max, 2)?.let(f::perHour) ?: w.sizeNoLimit)
            RangeSlide(
                from, to, SizeRange.last,
                Handle(least, if (min > 0) f.perHour(gigabytes(min, 2)) else f.noMinimum), Handle(most, if (max > 0) f.perHour(gigabytes(max, 2)) else f.noMaximum), ::move,
            )
            Row { Small(f.noMinimum, Modifier.weight(1f)); Small(f.noMaximum) }
        }
    }
}

@Composable
private fun Toggle(path: String, label: String, hint: String? = null) {
    val d = LocalDraft.current
    val fixed = d.saved.fixed(path)
    SwitchRow(label, d.now.on(path), hint = fixed ?: hint, enabled = fixed == null, changed = d.changed(path)) { d[path] = it }
}

@Composable
private fun Pick(path: String, label: String, options: List<Pair<String, String>>) {
    val d = LocalDraft.current
    Labelled(label, changed = d.changed(path)) { Select(label, options, d.now.text(path).ifEmpty { options[0].first }) { d[path] = it } }
}

@Composable
private fun TagBtn(text: String, icon: String, label: String, dashed: Boolean = false, onTap: () -> Unit) {
    val c = colours
    val edge = Modifier.drawBehind {
        val line = 2.dp.toPx()
        drawRoundRect(
            c.muted, Offset(line / 2, line / 2), androidx.compose.ui.geometry.Size(size.width - line, size.height - line), CornerRadius(3.dp.toPx()),
            Stroke(line, pathEffect = PathEffect.dashPathEffect(floatArrayOf(6.dp.toPx(), 4.dp.toPx()))),
        )
    }
    Row(
        Modifier.heightIn(min = Size.c2).clip(rounded).then(if (dashed) edge else Modifier.background(c.card)).tap(label = label, onTap = onTap).padding(horizontal = 11.dp),
        Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
    ) {
        if (dashed) Icon(icon, 14.dp)
        Txt(text, weight = FontWeight.SemiBold)
        if (!dashed) Icon(icon, 14.dp)
    }
}

/** One item of a list, with a cross unless it has to stay. */
@Composable
private fun Tag(name: String, kept: Boolean, onRemove: () -> Unit) {
    if (!kept) return TagBtn(name, "x", w.removeValue(name), onTap = onRemove)
    Box(Modifier.heightIn(min = Size.c2).clip(rounded).background(colours.card).padding(horizontal = 11.dp), Alignment.Center) { Txt(name, weight = FontWeight.SemiBold) }
}

private fun hints(vararg of: String?) = of.filter { !it.isNullOrEmpty() }.joinToString("\n")

/** A list of words. Done or a comma adds one. */
@Composable
private fun Tags(path: String, label: String, hint: String? = null, placeholder: String = w.add) {
    val d = LocalDraft.current
    val list = d.now.texts(path)
    var text by remember { mutableStateOf("") }
    fun add(typed: String) {
        val more = typed.split(',').map { it.trim() }.filter { it.isNotEmpty() && it !in list }.distinct()
        if (more.isNotEmpty()) d[path] = list + more
        text = ""
    }
    val kept = d.saved.kept(path)
    Labelled(label, hint = hints(hint, d.saved.keptBy(path)), changed = d.changed(path)) {
        Flow(gap = 6.dp) {
            list.forEach { v -> Tag(v, v in kept) { d[path] = list - v } }
            Field(
                text, { if (it.endsWith(',')) add(it) else text = it }, Modifier.width(150.dp).onFocusChanged { if (!it.isFocused && text.isNotEmpty()) add(text) },
                placeholder, onAction = { add(text) }, label = w.addTo(label),
            )
        }
    }
}

/** Languages by name; the settings keep their codes. */
@Composable
private fun Languages(path: String, label: String, hint: String? = null, special: Map<String, String> = emptyMap()) {
    val app = LocalApp.current
    val d = LocalDraft.current
    val list = d.now.texts(path)
    fun name(code: String) = special[code] ?: languageName(code)
    val kept = d.saved.kept(path)
    Labelled(label, hint = hints(hint, d.saved.keptBy(path, ::name)), changed = d.changed(path)) {
        Flow(gap = 6.dp) {
            list.forEach { code -> Tag(name(code), code in kept) { d[path] = list - code } }
            TagBtn(w.addLanguage, "plus", w.addTo(label), dashed = true) {
                val rest = (special.keys + allLanguages.sortedBy(::name)).filter { it !in list }
                app.pick(w.addLanguage, rest.map { Triple(it, name(it), null) }, "") { d[path] = list + it }
            }
        }
    }
}

/** The allowed resolutions, best first. */
@Composable
private fun Ladder(path: String, label: String, hint: String) {
    val d = LocalDraft.current
    val c = colours
    val list = d.now.texts(path)
    fun move(i: Int, by: Int) { d[path] = list.toMutableList().apply { add(i + by, removeAt(i)) } }
    val kept = d.saved.kept(path)
    Labelled(label, hint = hints(hint, d.saved.keptBy(path)), changed = d.changed(path)) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            list.forEachIndexed { i, r ->
                Ink(if (i == 0) c.onSolid else c.text) {
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = Size.c3).clip(rounded).background(if (i == 0) c.solid else c.card).padding(start = 12.dp),
                        Arrangement.spacedBy(4.dp), Alignment.CenterVertically,
                    ) {
                        Head(r, Modifier.weight(1f), Size.h4, FontWeight.ExtraBold)
                        IconBtn("up", w.moveUp(r), kind = Kind.PLAIN, size = 16.dp, enabled = i > 0) { move(i, -1) }
                        IconBtn("down", w.moveDown(r), kind = Kind.PLAIN, size = 16.dp, enabled = i < list.lastIndex) { move(i, 1) }
                        IconBtn("x", f.notAllow(r), kind = Kind.PLAIN, size = 16.dp, enabled = r !in kept) { d[path] = list - r }
                    }
                }
            }
            val rest = RESOLUTIONS.keys - list.toSet()
            if (rest.isNotEmpty()) Flow(gap = 6.dp) { rest.forEach { r -> TagBtn(r, "plus", w.addTo(label), dashed = true) { d[path] = list + r } } }
        }
    }
}

/** One slider for every resolution, kept as the size of 1080p. */
@Composable
private fun GoodSize() {
    val path = "profile.goodMBPerHour"
    val d = LocalDraft.current
    val mb = d.now.number(path)
    val max = maxOf(10_000.0, mb)
    Labelled(f.goodSize, hint = if (mb > 0) f.smallerLower else null, changed = d.changed(path)) {
        val set = { part: Float -> d[path] = JsonPrimitive((part * max / 500).roundToLong() * 500) }
        Column {
            Txt(if (mb > 0) f.goodFrom(gigabytes(mb)) else w.off)
            Slide((mb / max).toFloat(), f.goodSize, Modifier.fillMaxWidth(), rest = colours.track, done = colours.track, knob = 13.dp, knobColour = colours.blue, onHold = set, onDone = set)
            Row { Small(w.off, Modifier.weight(1f)); Small(f.biggerFiles) }
        }
    }
    if (mb <= 0) return
    val used = (d.now.texts("profile.resolutions") + d.now.texts("profile.tvResolutions")).toSet()
    Fold(f.goodPer) { Column(Modifier.lineTop(colours.edge, 2.dp)) {
        RESOLUTIONS.filter { it.key in used }.forEach { (name, ratio) ->
            Row(Modifier.fillMaxWidth().lineBottom(colours.line).padding(vertical = 9.dp)) {
                Txt(name, Modifier.weight(1f))
                Column(horizontalAlignment = Alignment.End) { Txt(f.perHour(gigabytes(mb * ratio, 2))); Small(w.sizeFor(gigabytes(mb * ratio * 2), f.movieOf2)) }
            }
        }
    } }
}

/** Ticks in a list of keys. */
@Composable
private fun Ticks(path: String, label: String, options: List<Pair<String, String>>, hint: String? = null) {
    val d = LocalDraft.current
    val list = d.now.texts(path)
    Labelled(label, hint = hint, changed = d.changed(path)) {
        Flow(gap = 24.dp, down = 2.dp) {
            options.forEach { (key, name) ->
                val on = key in list
                Row(
                    Modifier.heightIn(min = Size.c1).tap(role = Role.Checkbox) { d[path] = if (on) list - key else list + key }.semantics { toggleableState = ToggleableState(on) },
                    Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
                ) { CheckMark(on); Strong(name) }
            }
        }
    }
}

// ------------------------------------------------------------ tests

private class Step(val name: String, val status: String, val detail: String)

/** Saves first, as the server tests what is saved, then lists every check with its result. */
@Composable
private fun Test(label: String = w.test, run: suspend (App) -> JsonElement) {
    val app = LocalApp.current
    val d = LocalDraft.current
    var steps by remember { mutableStateOf(emptyList<Step>()) }
    var busy by remember { mutableStateOf(false) }
    Column {
        Btn(if (busy) Strings.Common.working else if (d.dirty) w.saveAndTest(label.replaceFirstChar { it.lowercase() }) else label, enabled = !busy) {
            app.launch {
                busy = true
                steps = emptyList()
                try {
                    if (d.dirty) d.save(app)
                    val answer = run(app)
                    val ok = answer.on("ok")
                    steps = answer.items("steps").map { Step(it.text("name"), it.text("status"), it.text("detail")) }
                        .ifEmpty { listOf(Step(if (ok) w.works else w.failed, if (ok) "ok" else "fail", answer.text("message"))) }
                } catch (e: CancellationException) { throw e } catch (e: Exception) { steps = listOf(Step(w.failed, "fail", problem(e))) } finally { busy = false }
            }
        }
        if (steps.isNotEmpty()) Column(Modifier.padding(top = 10.dp).fillMaxWidth().clip(rounded).background(colours.card).padding(horizontal = 16.dp)) {
            steps.forEachIndexed { i, s ->
                Ink(if (s.status == "fail") colours.bad else colours.text) {
                    Row(Modifier.fillMaxWidth().then(if (i > 0) Modifier.lineTop(colours.line) else Modifier).padding(vertical = 11.dp), Arrangement.spacedBy(12.dp)) {
                        Icon(when (s.status) { "ok" -> "check"; "warn" -> "warn"; "fail" -> "x"; else -> "info" }, modifier = Modifier.padding(top = 2.dp), color = if (s.status == "warn") colours.bad else LocalInk.current)
                        Txt(emphasised("${s.name} ${s.detail}", s.name), Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

@Composable
private fun ServiceTest(service: String, label: String = w.test) = Test(label) { it.client.post("/settings/test/$service") }

@Composable
private fun NotifyTest(label: String, body: JsonObject) = Test(label) { app ->
    app.client.post("/notify/test", body)
    buildJsonObject { put("ok", true); put("message", w.sent) }
}

// ------------------------------------------------------------ sections

@Composable
private fun Body(section: SettingsSection) = when (section) {
    SettingsSection.GENERAL -> General()
    SettingsSection.QUALITY -> QualitySection()
    SettingsSection.INDEXERS -> Indexers()
    SettingsSection.QBITTORRENT -> QBittorrent()
    SettingsSection.IMPORT -> Importing()
    SettingsSection.JELLYFIN -> Jellyfin()
    SettingsSection.PLAY -> Playing()
    SettingsSection.ARR -> Arr()
    SettingsSection.SUBTITLES -> SubtitlesSection()
    SettingsSection.TMDB -> Tmdb()
    SettingsSection.USERS -> UsersSection()
    SettingsSection.EMAIL -> Email()
    SettingsSection.WEBHOOKS -> Webhooks()
    SettingsSection.CLAUDE -> Claude()
}

@Composable
private fun Arr() {
    val s = LocalDraft.current.now
    val movies = s.texts("profile.resolutions")
    ArrImport(movies, s.texts("profile.tvResolutions").ifEmpty { movies })
}

/** What only the browser can do. */
@Composable
private fun InBrowser(text: String, route: String) {
    val app = LocalApp.current
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Txt(text)
        Btn(f.openBrowser, icon = "link") { app.platform.open("${app.client.base}/#$route") }
    }
}

@Composable
private fun General() {
    Group(f.address) { TextSetting("notify.seerUrl", f.publicUrl, "https://seer.example.com", f.publicUrlHint, keyboard = KeyboardType.Uri) }
    if (LocalApp.current.can(Permission.ADMIN)) Group(f.backup) { InBrowser("${f.backupText} ${f.backupWeb}", "/settings/general") }
}

@Composable
private fun QualitySection() {
    val upgrades = LocalDraft.current.now.on("profile.upgrades")
    Group(f.resolution) {
        Ladder("profile.resolutions", f.movieResolutions, f.movieResolutionsHint)
        Ladder("profile.tvResolutions", f.seriesResolutions, f.seriesResolutionsHint)
    }
    Group(f.size) {
        SizeSetting("movie", f.movies, f.moviesMin, f.moviesMax, 120, f.movieOf2)
        SizeSetting("episode", f.series, f.seriesMin, f.seriesMax, 45, f.episodeOf45)
        GoodSize()
    }
    Group(f.language) { Languages("profile.languages", f.languages, f.languagesHint, linkedMapOf("original" to f.original, "multi" to f.multi)) }
    Group(f.better) {
        Toggle("profile.upgrades", f.upgrades, if (upgrades) f.upgradesOn else f.upgradesOff)
        if (upgrades) Pick("profile.upgradeUntil", f.upgradeUntil, listOf("webdl" to f.upgradeWebdl, "any" to f.upgradeAny, "bluray" to f.upgradeBluray, "remux" to f.upgradeRemux))
    }
    Group(f.more) { Folds {
        Fold(f.taste, f.tasteHint, listOf("minSeeders", "preferX265", "preferredWords", "blockedWords").map { "profile.$it" }) {
            NumberSetting("profile.minSeeders", f.minSeeders)
            Toggle("profile.preferX265", f.preferX265)
            Tags("profile.preferredWords", f.preferredWords)
            Tags("profile.blockedWords", f.blockedWords)
        }
        Fold(f.timing, f.timingHint, listOf("profile.waitForDigital", "profile.digitalFallbackDays", "searchIntervalMinutes", "feedIntervalMinutes")) {
            Toggle("profile.waitForDigital", f.waitDigital)
            NumberSetting("profile.digitalFallbackDays", f.fallbackDays, unit = f.daysAfter)
            NumberSetting("searchIntervalMinutes", f.searchEvery, unit = f.minutes)
            NumberSetting("feedIntervalMinutes", f.feedEvery, f.feedEveryHint, f.minutes)
        }
    } }
}

@Composable
private fun Site(key: String, name: String, hint: String, more: @Composable ColumnScope.() -> Unit = {}) = Fold(name, hint, listOf("indexers.$key"), "indexers.$key.enabled") {
    TextSetting("indexers.$key.baseUrl", f.baseUrl, keyboard = KeyboardType.Uri)
    more()
}

@Composable
private fun Indexers() {
    val app = LocalApp.current
    val d = LocalDraft.current
    Group(f.sites) { Folds {
        Site("yts", "YTS", f.movies)
        Site("eztv", "EZTV", f.series)
        Site("tpb", "The Pirate Bay", Strings.Types.both)
        Site("limetorrents", "LimeTorrents", Strings.Types.both)
        Site("1337x", "1337x", f.needsSolver)
        Site("rutracker", "RuTracker", f.needsSolverAccount) {
            TextSetting("indexers.rutracker.username", f.username)
            TextSetting("indexers.rutracker.password", f.password, secret = true)
        }
        Fold(f.solver, d.now.text("indexers.flareSolverrUrl").ifEmpty { f.notSet }, listOf("indexers.flareSolverrUrl")) {
            TextSetting("indexers.flareSolverrUrl", f.url, "http://flaresolverr:8191", f.solverHint, keyboard = KeyboardType.Uri)
        }
    } }
    Group(f.feeds) {
        val feeds = d.now.items("indexers.torznab")
        Txt(f.torznab, color = colours.muted)
        if (feeds.isNotEmpty()) Folds {
            feeds.forEachIndexed { i, feed ->
                val path = "indexers.torznab.$i"
                Fold(feed.text("name").ifEmpty { f.newFeed }, feed.text("url"), listOf(path), "$path.enabled", start = feed.text("url").isEmpty()) {
                    TextSetting("$path.name", f.name)
                    TextSetting("$path.url", f.torznabUrl, keyboard = KeyboardType.Uri)
                    TextSetting("$path.apiKey", f.apiKey, secret = true)
                    Btn(f.removeFeed, kind = Kind.DANGER, icon = "trash") { d["indexers.torznab"] = JsonArray(feeds.filterIndexed { j, _ -> j != i }) }
                }
            }
        }
        Btn(f.addFeed, icon = "plus") { d["indexers.torznab"] = JsonArray(feeds + buildJsonObject { put("name", ""); put("url", ""); put("apiKey", ""); put("enabled", true) }) }
    }
    Group(f.tryIt) {
        ServiceTest("indexers", f.testIndexers)
        LinkBtn(f.health) { app.go(Page.SYSTEM.path) }
    }
}

@Composable
private fun QBittorrent() {
    val folders = fetch<JsonObject>("/qbittorrent/paths").data
    Group(f.connection) {
        TextSetting("qbittorrent.url", f.url, "http://qbittorrent:8888", keyboard = KeyboardType.Uri)
        TextSetting("qbittorrent.username", f.username)
        TextSetting("qbittorrent.password", f.password, secret = true)
        ServiceTest("qbittorrent")
    }
    Group(f.more) {
        Fold(f.categories, f.categoriesHint, listOf("qbittorrent.movieCategory", "qbittorrent.tvCategory", "paths.moviesSavePath", "paths.tvSavePath")) {
            TextSetting("qbittorrent.movieCategory", f.movieCategory)
            TextSetting("qbittorrent.tvCategory", f.seriesCategory)
            TextSetting("paths.moviesSavePath", f.moviesFolder, folders.text("movies"))
            TextSetting("paths.tvSavePath", f.seriesFolder, folders.text("tv"))
        }
    }
}

@Composable
private fun Importing() {
    Group(f.libraryFolders) {
        TextSetting("paths.moviesLibrary", f.moviesLibrary, "/data/Movies")
        TextSetting("paths.tvLibrary", f.seriesLibrary, "/data/Series")
        ServiceTest("library", f.testFolders)
    }
    Group(f.afterDownload) {
        Toggle("import.renameFiles", f.rename)
        Toggle("import.removeAfterImport", f.removeAfter)
    }
    Group(f.more) { Folds {
        Fold(f.limits, f.safetyHint, listOf("import.strikeLimit", "import.minFreeGB", "import.blockedExtensions")) {
            NumberSetting("import.strikeLimit", f.strikes, f.strikesHint, f.checks)
            NumberSetting("import.minFreeGB", f.keepFree, f.keepFreeHint, "GB")
            Tags("import.blockedExtensions", f.blockedExtensions, placeholder = ".exe")
        }
        Fold(f.differentPaths, f.onlyIfDiffer, listOf("paths.downloadMap", "paths.jellyfinMap")) {
            TextSetting("paths.downloadMap.from", f.downloadsQbit)
            TextSetting("paths.downloadMap.to", f.sameSeer)
            TextSetting("paths.jellyfinMap.from", f.librarySeer, "/data")
            TextSetting("paths.jellyfinMap.to", f.sameJellyfin, "/media")
        }
    } }
}

@Composable
private fun Jellyfin() {
    val app = LocalApp.current
    val url = LocalDraft.current.now.text("jellyfin.url")
    Group(f.connection) {
        TextSetting("jellyfin.url", f.url, "http://jellyfin:8096", keyboard = KeyboardType.Uri)
        TextSetting("jellyfin.apiKey", f.apiKey, hint = f.apiKeyJellyfin, secret = true)
        ServiceTest("jellyfin")
    }
    Group(f.more) {
        Fold(f.otherAddress, LocalDraft.current.now.text("jellyfin.publicUrl").ifEmpty { f.otherAddressHint }, listOf("jellyfin.publicUrl")) {
            TextSetting("jellyfin.publicUrl", f.publicLinks, url.ifEmpty { "https://jellyfin.example.com" }, keyboard = KeyboardType.Uri)
        }
        Btn(f.importNow, icon = "refresh") { app.launch { app.importLibrary() } }
    }
}

@Composable
private fun Playing() {
    val d = LocalDraft.current
    val cast = fetch<CastState>(if (LocalApp.current.can(Permission.CAST)) "/cast" else null, 5_000).data
    val transfer = fetch<Transfer>(if (LocalApp.current.can(Permission.DOWNLOADS)) "/transfer" else null, 10_000).data
    Group(f.tvs) {
        Toggle("play.cast", f.castOn, f.castHint)
        if (d.now.on("play.cast") && cast != null) Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Strong(if (cast.devices.isEmpty()) f.noTV else f.found)
            cast.devices.forEach { tv ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon("cast"); Txt(tv.name, Modifier.weight(1f, false)); Small(tv.about)
                }
            }
            Small(if (d.dirty) f.saveToLook else f.looks)
        }
        if (d.now.on("play.cast")) Folds {
            Fold(f.tvMissing, paths = listOf("play.chromecasts")) { Tags("play.chromecasts", f.tvAddresses, f.tvAddressesHint, "192.168.1.20") }
            Fold(f.castApp, paths = listOf("play.castApp")) {
                TextSetting("play.castApp", f.castApp, cast?.app.orEmpty().ifEmpty { "1A2B3C4D" }, f.castAppHint(d.now.text("notify.seerUrl").ifEmpty { LocalApp.current.client.base }.trimEnd('/') + "/play/tv/"))
            }
        }
    }
    Group(f.streams) {
        Toggle("play.stream.enabled", f.streamsOn)
        if (d.now.on("play.stream.enabled")) Fold(f.streamsMore, paths = listOf("bufferMB", "streams", "qbittorrentLimits", "port").map { "play.stream.$it" }) {
            NumberSetting("play.stream.bufferMB", f.streamsBuffer, unit = "MB")
            NumberSetting("play.stream.streams", f.streamsMost)
            Toggle("play.stream.qbittorrentLimits", f.streamsLimits, transfer.limitsNow())
            NumberSetting("play.stream.port", f.streamsPort, f.streamsPortHint)
        }
    }
}

@Composable
private fun SubtitlesSection() {
    Group(f.whatYouWant) {
        Toggle("subtitles.enabled", f.findAfter)
        Toggle("subtitles.preferNonHI", f.noHi)
        Toggle("subtitles.upgrade", f.betterSubtitles)
        Languages("subtitles.languages", f.subtitleLanguages)
    }
    Group(f.subtitleSites) {
        Toggle("subtitles.subVault", "SubVault", f.series)
        Toggle("subtitles.yify", "YIFY Subtitles", f.movies)
        Fold(
            f.openSubtitles, if (LocalDraft.current.now.text("subtitles.openSubtitlesApiKey").isEmpty()) f.notSet else Strings.Types.both,
            listOf("ApiKey", "Username", "Password").map { "subtitles.openSubtitles$it" },
        ) {
            TextSetting("subtitles.openSubtitlesApiKey", f.apiKey, hint = f.openSubtitlesHint, secret = true)
            TextSetting("subtitles.openSubtitlesUsername", f.usernameOptional, hint = f.usernameOptionalHint)
            TextSetting("subtitles.openSubtitlesPassword", f.passwordOptional, secret = true)
        }
        ServiceTest("subtitles", f.testSubtitles)
    }
}

@Composable
private fun Tmdb() = Group(f.connection) {
    TextSetting("tmdb.apiKey", f.tmdbKey, hint = f.tmdbKeyHint, secret = true)
    TextSetting("tmdb.language", f.language, "en-US")
    TextSetting("tmdb.region", f.region, "NL", f.regionHint)
    ServiceTest("tmdb")
}

@Composable
private fun UsersSection() {
    val given = LocalDraft.current.now.texts("users.defaultPermissions")
    Group(f.newUsers) {
        Ticks("users.defaultPermissions", f.newUsersCan, PermissionInfo.entries.filter { it != PermissionInfo.ADMIN }.map { it.key to it.label })
        val warn = when { Permission.USERS in given -> f.newUsersWarnPermissions; Permission.SETTINGS in given -> f.newUsersWarnSettings; else -> null }
        if (warn != null) Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) { Icon("warn", 16.dp, Modifier.padding(top = 2.dp)); Small(warn, color = colours.text) }
        Tags("users.allowed", f.allowed, f.allowedHint, Strings.SignIn.user)
    }
    Group(f.limits) { NumberSetting("users.weeklyLimit", f.weeklyLimit, f.weeklyLimitHint) }
}

@Composable
private fun Email() {
    val app = LocalApp.current
    var to by rememberSaveable { mutableStateOf("") }
    Box(Modifier.padding(bottom = 28.dp)) { Toggle("notify.email.enabled", f.emailOn) }
    if (!LocalDraft.current.now.on("notify.email.enabled")) return
    Group(f.mailServer) {
        TextSetting("notify.email.host", f.host, "smtp.example.com", keyboard = KeyboardType.Uri)
        NumberSetting("notify.email.port", f.port, f.portHint)
        TextSetting("notify.email.username", f.username)
        TextSetting("notify.email.password", f.password, secret = true)
        Toggle("notify.email.smtps", f.smtps, f.smtpsHint)
        Toggle("notify.email.insecureSkipVerify", f.insecure, f.insecureHint)
        TextSetting("notify.email.from", f.fromAddress, "seer <noreply@example.com>")
    }
    if (app.can(Permission.USERS)) Column(Modifier.padding(bottom = 28.dp)) { Txt(f.emailWho); LinkBtn(Page.USERS.label) { app.go(Page.USERS.path) } }
    Group(f.tryIt) {
        Labelled(f.testEmailTo) { Field(to, { to = it }, placeholder = Strings.Notify.emailExample, keyboard = KeyboardType.Email, label = f.testEmailTo) }
        NotifyTest(f.sendTestEmail, buildJsonObject { put("kind", "email"); put("to", to) })
    }
}

@Composable
private fun Webhooks() {
    val d = LocalDraft.current
    val path = "notify.webhooks"
    val hooks = d.now.items(path)
    val urls = mapOf("discord" to "https://discord.com/api/webhooks/…", "ntfy" to "https://ntfy.sh/your-topic", "gotify" to "https://gotify.example.com/message")
    val formats = listOf("json" to "JSON", "discord" to "Discord", "ntfy" to "ntfy", "gotify" to "Gotify")
    Column(verticalArrangement = Arrangement.spacedBy(20.dp)) {
        if (hooks.isNotEmpty()) Folds {
            hooks.forEachIndexed { i, hook ->
                val format = hook.text("format")
                Fold(hook.text("name").ifEmpty { f.newWebhook }, formats.find { it.first == format }?.second, listOf("$path.$i"), start = hook.text("url").isEmpty()) {
                    TextSetting("$path.$i.name", f.name)
                    Pick("$path.$i.format", f.format, formats)
                    TextSetting("$path.$i.url", f.url, urls[format] ?: "https://…", keyboard = KeyboardType.Uri)
                    if (format == "ntfy" || format == "gotify") TextSetting("$path.$i.token", if (format == "gotify") f.appToken else f.accessToken, secret = true)
                    Ticks("$path.$i.events", f.sendFor, NotifyInfo.forWebhooks, f.sendForHint)
                    NotifyTest(f.sendTest, buildJsonObject { put("kind", "webhook"); put("index", i) })
                    Btn(f.removeWebhook, kind = Kind.DANGER, icon = "trash") { d[path] = JsonArray(hooks.filterIndexed { j, _ -> j != i }) }
                }
            }
        }
        Btn(f.addWebhook, icon = "plus") { d[path] = JsonArray(hooks + buildJsonObject { put("name", ""); put("url", ""); put("format", "discord"); put("events", textList(emptyList())) }) }
    }
}

@Composable
private fun Claude() {
    val app = LocalApp.current
    val d = LocalDraft.current
    Group {
        Toggle("mcp.enabled", f.claudeOn, f.claudeHint)
        if (d.saved.on("mcp.enabled")) {
            val url = d.now.text("notify.seerUrl").ifEmpty { app.client.base }.trimEnd('/') + "/mcp"
            Txt(f.claudeAddress)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                Txt(url, Modifier.weight(1f, false), Size.t2, family = FontFamily.Monospace)
                Btn(f.copy, small = true) { app.platform.copy(url); app.toast(f.copied) }
            }
            if (!url.startsWith("https://")) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { Icon("warn"); Small(f.claudeHttps, color = colours.text) }
        }
    }
    if (app.can(Permission.ADMIN)) Group(f.connectedApps) { Connections() }
}

@Composable
private fun Connections() {
    val app = LocalApp.current
    val list = fetchList<Connection>("/mcp/connections")
    list.error?.let { ErrorBox(it) }
    if (list.waiting) SkeletonRows(2)
    if (list.data?.isEmpty() == true) Txt(f.nothingConnected, color = colours.muted)
    list.data?.forEach { c ->
        Row(Modifier.fillMaxWidth().lineBottom(colours.line).padding(bottom = 12.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) { Strong(c.client); Small(f.connected(c.user, app.format.ago(c.createdAt), app.format.ago(c.usedAt))) }
            Btn(f.disconnect) {
                app.launch {
                    if (app.ask(f.disconnectSure(c.client), f.disconnectText(c.client, c.user), Choice(f.disconnect, true, Kind.DELETE)) == true) {
                        app.client.delete("/mcp/connections/${c.id}")
                        app.toast(f.disconnected(c.client))
                    }
                }
            }
        }
    }
}
