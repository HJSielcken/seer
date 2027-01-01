package nl.sielcken.seer.ui

import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.Found
import nl.sielcken.seer.core.model.FoundPage
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.libraryFirst
import nl.sielcken.seer.core.model.stars
import nl.sielcken.seer.core.model.typeName
import nl.sielcken.seer.core.model.yearText

private val words = Strings.Search
private const val RECENT = "recentSearches"
private val names = ListSerializer(String.serializer())

private fun App.recentSearches(): List<String> =
    platform.read(RECENT)?.let { runCatching { SeerJson.decodeFromString(names, it) }.getOrNull() }.orEmpty()

private fun App.remember(search: String) {
    if (search.isNotEmpty()) platform.write(RECENT, SeerJson.encodeToString(names, (listOf(search) + (recentSearches() - search)).take(8)))
}

@Composable
fun SearchPage() {
    val app = LocalApp.current
    var typed by rememberSaveable(stateSaver = TextFieldValue.Saver) { mutableStateOf(TextFieldValue()) }
    var term by rememberSaveable { mutableStateOf("") }
    var type by rememberSaveable { mutableStateOf("") }
    var recent by remember { mutableStateOf(app.recentSearches()) }
    val field = remember { FocusRequester() }
    val focus = LocalFocusManager.current
    LaunchedEffect(typed.text) {
        if (typed.text.trim() == term) return@LaunchedEffect
        delay(350)
        term = typed.text.trim()
    }
    // Only a tap on Search opens the keyboard: coming back to results it would cover them.
    LaunchedEffect(app.searchTaps) {
        if (app.searchTaps == 0) return@LaunchedEffect
        app.searchTaps = 0
        typed = typed.copy(selection = TextRange(0, typed.text.length))
        field.requestFocus()
    }
    val found = fetch<FoundPage>(if (term.isEmpty()) null else "/discover/search?type=$type&q=${escaped(term)}", keep = true)
    val library = fetchList<Media>("/library", 60_000)
    val results = remember(library.data, found.data, found.waiting, term, type) {
        if (term.isEmpty()) emptyList() else libraryFirst(library.data.orEmpty().filter { type.isEmpty() || it.type == type }, term, if (found.waiting) null else found.data?.results.orEmpty())
    }
    val recommended = fetch<FoundPage>(if (term.isEmpty()) "/discover/recommended?type=$type" else null, keep = true)

    PageList {
        item("head") {
            PageTitle(Page.SEARCH.label, Modifier.padding(bottom = 10.dp))
            BigField(typed, { typed = it }, field) { focus.clearFocus() }
            Chips(listOf("" to Strings.Types.everything, MOVIE to Strings.Types.movies, SERIES to Strings.Types.series), type, Modifier.padding(vertical = 18.dp)) { type = it }
            found.error?.let { ErrorBox(it) }
        }
        if (term.isEmpty()) {
            if (recent.isNotEmpty()) item("recent") {
                Column(Modifier.padding(bottom = 26.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        SectionTitle(words.recent, Modifier.weight(1f))
                        Btn(Strings.Common.clear, kind = Kind.PLAIN) { app.platform.write(RECENT, null); recent = emptyList() }
                    }
                    recent.forEach { r ->
                        Row(Modifier.fillMaxWidth().lineBottom(colours.line).heightIn(min = Size.c3).tap { typed = TextFieldValue(r, TextRange(r.length)); term = r }, verticalAlignment = Alignment.CenterVertically) {
                            Txt(r, Modifier.weight(1f), lines = 1)
                            Icon("up")
                        }
                    }
                }
            }
            val list = recommended.data
            if (list == null || list.results.isNotEmpty()) {
                item("recommended") {
                    SectionTitle(if (list == null) "" else if (list.personal) words.recommended else words.popular, Modifier.padding(top = 12.dp, bottom = 14.dp))
                    recommended.error?.let { ErrorBox(it) }
                    if (recommended.waiting) GridRow(listOf(1, 2, 3), 3) { Poster(null, "") }
                }
                grid(list?.results.orEmpty(), key = { it.type + it.tmdbId }) { HitCard(it, showType = type.isEmpty(), small = true, rating = false) }
            }
        } else {
            if (found.waiting && results.isEmpty()) item("wait") { Spinner() }
            if (found.data != null && results.isEmpty()) item("none") { Txt(words.nothing(term), color = colours.muted) }
            items(results, { it.type + it.tmdbId }) { r -> Result(r) { app.remember(term); recent = app.recentSearches(); app.go("/tmdb/${r.type}/${r.tmdbId}") } }
        }
    }
}

@Composable
private fun Result(r: Found, onTap: () -> Unit) {
    LoadAhead("/tmdb/${r.type}/${r.tmdbId}")
    Row(Modifier.fillMaxWidth().lineBottom(colours.line).tap(onTap = onTap).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
        Thumb(r.posterPath)
        Column(Modifier.weight(1f)) {
            Strong(r.title)
            Small(dotted(typeName(r.type), yearText(r.year), stars(r.voteAverage)))
        }
        Badge(r.status)
    }
}

@Composable
private fun BigField(value: TextFieldValue, onValue: (TextFieldValue) -> Unit, focus: FocusRequester, onDone: () -> Unit) {
    val c = colours
    val touches = remember { MutableInteractionSource() }
    val focused by touches.collectIsFocusedAsState()
    val style = TextStyle(c.text, Size.h1, FontWeight.ExtraBold, fontFamily = LocalFonts.current.head)
    Row(Modifier.fillMaxWidth().lineBottom(if (focused) c.link else c.edge, 5.dp).padding(bottom = 8.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
        Icon("search", 26.dp, stroke = 2.4f)
        BasicTextField(
            value, onValue, Modifier.weight(1f).focusRequester(focus).semantics { contentDescription = words.label },
            textStyle = style, singleLine = true, cursorBrush = SolidColor(c.link), interactionSource = touches,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search), keyboardActions = KeyboardActions(onSearch = { onDone() }),
            decorationBox = { inner ->
                Box(Modifier.heightIn(min = Size.c3), Alignment.CenterStart) {
                    if (value.text.isEmpty()) Txt(words.placeholder, size = Size.h1, weight = FontWeight.ExtraBold, color = c.muted, lines = 1, leading = 1f, family = LocalFonts.current.head)
                    inner()
                }
            },
        )
        if (value.text.isNotEmpty()) IconBtn("x", words.clear, kind = Kind.PLAIN, size = 24.dp) { onValue(TextFieldValue()); focus.requestFocus() }
    }
}
