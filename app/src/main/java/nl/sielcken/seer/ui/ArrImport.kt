package nl.sielcken.seer.ui

import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.ArrApp
import nl.sielcken.seer.core.model.ArrPreview
import nl.sielcken.seer.core.model.ArrSource
import nl.sielcken.seer.core.model.ArrSources
import nl.sielcken.seer.core.model.ArrStatus
import nl.sielcken.seer.core.model.ArrWords
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Quality
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Step
import nl.sielcken.seer.core.model.Strings

private val w = Strings.Arr
private val f = Strings.Form

/** Settings, Sonarr and Radarr: a one-time import with a preview, as `web/src/arr.jsx`. */
@Composable
fun ArrImport(movies: List<String>, series: List<String>) {
    val app = LocalApp.current
    var ticks by remember { mutableIntStateOf(0) }
    val import = fetch<ArrStatus>("/arr/import", every = if (ticks > 0) 1000 else 0, fresh = true)
    var sources by remember { mutableStateOf(ArrSources()) }
    var preview by remember { mutableStateOf<ArrPreview?>(null) }
    val qualities = remember { mutableStateMapOf<String, List<String>>() }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var again by remember { mutableStateOf(false) }

    fun run(work: suspend () -> Unit) = app.launch {
        busy = true
        error = null
        try { work() } catch (e: CancellationException) { throw e } catch (e: Exception) { error = problem(e) } finally { busy = false }
    }

    val st = import.data
    LaunchedEffect(st?.running) { ticks = if (st?.running == true) 1 else 0 }
    val found = preview
    when {
        st == null -> import.error?.let { ErrorBox(it) } ?: SkeletonRows(3)
        st.running -> {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                StrongThen(w.importing(minOf(st.done + 1, st.total).toString(), st.total.toString()), st.current)
                Progress(if (st.total > 0) st.done.toDouble() / st.total else 0.0)
                Txt(w.leave, color = colours.muted)
                import.error?.let { ErrorBox(it) }
            }
        }
        st.finished && !again -> Outcome(st) { again = true }
        found != null -> {
            found.apps.forEach { a -> Found(a, qualities, if (a.type == SERIES) series else movies) }
            Steps(ArrWords.before)
            error?.let { ErrorBox(it) }
            Buttons {
                Btn(if (busy) w.starting else w.import(Count.titles(found.titles)), kind = Kind.PRIMARY, enabled = !busy && found.any) {
                    run {
                        app.client.post("/arr/import", buildJsonObject {
                            put("id", found.id)
                            put("qualities", JsonObject(qualities.mapValues { (_, list) -> JsonArray(list.map(::JsonPrimitive)) }))
                        })
                        preview = null
                        again = false
                        sources = ArrSources()
                        import.reload()
                    }
                }
                Btn(Strings.Common.back, enabled = !busy) { preview = null; error = null }
            }
        }
        else -> {
            Txt(f.arr, Modifier.padding(bottom = 14.dp))
            Source("Sonarr", "http://sonarr:8989", sources.sonarr) { sources = sources.copy(sonarr = it) }
            Source("Radarr", "http://radarr:7878", sources.radarr) { sources = sources.copy(radarr = it) }
            Txt(w.leaveEmpty, Modifier.padding(bottom = 14.dp), color = colours.muted)
            error?.let { ErrorBox(it) }
            Btn(if (busy) w.reading else w.preview, kind = Kind.PRIMARY, enabled = !busy && (sources.sonarr.filled || sources.radarr.filled)) {
                run {
                    val answer = app.client.quiet("POST", "/arr/preview", SeerJson.encodeToJsonElement(sources))
                    val looked = SeerJson.decodeFromJsonElement<ArrPreview>(answer)
                    qualities.clear()
                    looked.apps.forEach { a -> a.profiles.forEach { qualities[it.key] = it.suggested } }
                    preview = looked
                }
            }
        }
    }
}

@Composable
private fun Source(name: String, example: String, now: ArrSource, onChange: (ArrSource) -> Unit) = Group(name) {
    Labelled(f.url) { Field(now.url, { onChange(now.copy(url = it)) }, placeholder = example, keyboard = KeyboardType.Uri, label = "$name ${f.url}") }
    Labelled(f.apiKey, hint = w.apiKeyHint(name)) { Field(now.apiKey, { onChange(now.copy(apiKey = it)) }, secret = true, label = "$name ${f.apiKey}") }
}

@Composable
private fun Found(found: ArrApp, qualities: MutableMap<String, List<String>>, defaults: List<String>) = Group(found.app) {
    Column {
        Steps(ArrWords.found(found))
        if (found.notFound.isNotEmpty()) {
            var open by remember { mutableStateOf(false) }
            Drawer(w.notFoundTitle, open, { open = !open }, small = true) { found.notFound.forEach { Small(it, Modifier.padding(vertical = 3.dp), color = colours.text) } }
        }
    }
    if (found.profiles.isNotEmpty()) Head(Strings.Quality.title)
    found.profiles.forEach { p ->
        val now = qualities[p.key].orEmpty()
        Labelled(p.name, hint = ArrWords.usedBy(found, p)) {
            Select(p.name, listOf(emptyList<String>() to Quality.asInSettings(defaults)) + Quality.with(now).map { it to Quality.label(it) }, now) { qualities[p.key] = it }
        }
    }
}

@Composable
private fun Outcome(st: ArrStatus, onAgain: () -> Unit) {
    val app = LocalApp.current
    Steps(ArrWords.outcome(st))
    if (st.problems.isNotEmpty()) {
        Head(w.problems, Modifier.padding(top = 20.dp))
        Steps(ArrWords.problems(st))
    }
    Buttons {
        Btn(w.openLibrary, kind = Kind.PRIMARY) { app.go("/library") }
        Btn(w.importAgain, onTap = onAgain)
    }
}

@Composable
private fun Buttons(content: @Composable () -> Unit) = Flow(Modifier.padding(top = 20.dp), 10.dp) { content() }

/** Lines with an icon on a card. */
@Composable
private fun Steps(steps: List<Step>) = Column(Modifier.fillMaxWidth().padding(top = 4.dp).clip(rounded).background(colours.card).padding(horizontal = 16.dp)) {
    steps.forEachIndexed { i, s ->
        Ink(if (s.failed) colours.bad else colours.text) {
            Row(Modifier.fillMaxWidth().then(if (i > 0) Modifier.lineTop(colours.line) else Modifier).padding(vertical = 11.dp), Arrangement.spacedBy(12.dp)) {
                Ink(if (s.warn || s.failed) colours.bad else colours.text) { Icon(s.icon) }
                StrongThen(s.strong, s.text, Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun StrongThen(strong: String, text: String, modifier: Modifier = Modifier) = Txt(
    buildAnnotatedString {
        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(strong) }
        if (text.isNotEmpty()) append(" $text")
    }, modifier,
)
