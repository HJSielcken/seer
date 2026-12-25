package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.serializer
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.listed
import nl.sielcken.seer.core.model.state
import nl.sielcken.seer.core.model.text

/** A search that answers in parts: with every site that is done, the results so far. */
@Stable
class Searched<T : Any> {
    var data by mutableStateOf<T?>(null)
    var error by mutableStateOf<String?>(null)
    val waiting get() = data == null && error == null
}

/** Searches [path]. [isDone] tells whether every site has answered; an answer that breaks off before that is an error. */
@Composable
inline fun <reified T : Any> search(path: String?, crossinline isDone: (T) -> Boolean): Searched<T> {
    val client = LocalApp.current.client
    val state = remember(client, path) { Searched<T>() }
    if (path != null) LaunchedEffect(state) {
        try {
            client.stream(path, serializer<T>()) { state.data = it }
            if (state.data?.let { isDone(it) } != true) state.error = Strings.App.connectionLost
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            state.error = if (state.data != null) Strings.App.connectionLost else problem(e)
        }
    }
    return state
}

/** Which sites a search still waits for, or how many answered. */
@Composable
fun SearchStatus(sites: Int, waiting: List<String>, failed: List<String>, end: (@Composable RowScope.() -> Unit)? = null) {
    val w = Strings.Releases
    StatusBar(
        when {
            waiting.isNotEmpty() -> w.stillSearching(listed(waiting))
            failed.isNotEmpty() -> w.noAnswer(listed(failed))
            sites == 1 -> w.oneSite
            else -> w.allSites(sites)
        },
        { if (waiting.isNotEmpty()) Spinner(size = 18.dp, width = 3.dp) else Icon(if (failed.isNotEmpty()) "warn" else "check") }, end,
    )
}

@Composable
fun StatusBar(text: String, mark: (@Composable () -> Unit)? = null, end: (@Composable RowScope.() -> Unit)? = null) = Row(
    Modifier.fillMaxWidth().heightIn(min = Size.c2).clip(rounded).background(colours.card).padding(horizontal = 12.dp, vertical = 6.dp),
    Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
) {
    mark?.invoke()
    Small(text, Modifier.weight(1f), LocalInk.current)
    end?.invoke(this)
}

/** The field to search with other words, that opens from the search button of a sheet. */
@Composable
fun OtherWords(value: String, placeholder: String, onValue: (String) -> Unit, onSearch: () -> Unit) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Txt(Strings.Releases.otherWords, size = Size.t2, weight = FontWeight.SemiBold)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Field(value, onValue, Modifier.weight(1f).focusRequester(focus), placeholder, action = ImeAction.Search, onAction = onSearch)
            Btn(Strings.Releases.search, onTap = onSearch)
        }
    }
}

@Composable
fun ResultsFor(words: String, onClear: () -> Unit) = Row(
    Modifier.fillMaxWidth().heightIn(min = Size.c2).clip(rounded).background(colours.card).padding(horizontal = 12.dp, vertical = 4.dp),
    Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
) {
    Txt(emphasised(Strings.Releases.resultsFor(words), words), Modifier.weight(1f))
    LinkBtn(Strings.Common.clear, onTap = onClear)
}

@Composable
fun Waiting(text: String) = Column(Modifier.fillMaxWidth().padding(top = 90.dp), Arrangement.spacedBy(16.dp), Alignment.CenterHorizontally) {
    Spinner()
    Txt(text, color = colours.muted, align = TextAlign.Center)
}

/** What went wrong at some sites, folded away. */
@Composable
fun WentWrong(errors: List<String>) {
    var open by remember { mutableStateOf(false) }
    if (errors.isNotEmpty()) Column(Modifier.padding(bottom = 12.dp)) {
        Row(Modifier.fillMaxWidth().heightIn(min = 32.dp).tap { open = !open }, Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
            Icon(if (open) "open" else "right", 14.dp, color = colours.muted)
            Small(Strings.Releases.wentWrong)
        }
        if (open) errors.forEach { Small(it) }
    }
}

/** Part of a sentence in bold. */
@Composable
fun emphasised(text: String, vararg parts: String): AnnotatedString = buildAnnotatedString {
    append(text)
    parts.forEach { p -> text.indexOf(p).takeIf { it >= 0 && p.isNotEmpty() }?.let { addStyle(SpanStyle(fontWeight = FontWeight.SemiBold), it, it + p.length) } }
}

/** A row in the results: what it is in large, the rest beside it, and more under it when it is open. */
@Composable
fun OfferRow(big: String, open: Boolean, unfit: Boolean, onToggle: () -> Unit, main: @Composable ColumnScope.() -> Unit, more: @Composable ColumnScope.() -> Unit) = Column(Modifier.lineTop(colours.line)) {
    Row(Modifier.fillMaxWidth().heightIn(min = 62.dp).tap(onTap = onToggle).padding(vertical = 8.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Head(big, Modifier.width(58.dp), Size.h4, color = if (unfit) colours.muted else LocalInk.current)
        Column(Modifier.weight(1f), content = main)
        Icon(if (open) "open" else "right")
    }
    if (open) Column(Modifier.padding(top = 4.dp, bottom = 16.dp), Arrangement.spacedBy(12.dp), content = more)
}

/** The best result, or what to do when there is none. */
@Composable
fun BestBox(content: @Composable ColumnScope.() -> Unit) =
    Column(Modifier.fillMaxWidth().clip(rounded).background(colours.card).padding(16.dp), Arrangement.spacedBy(12.dp), content = content)

/** The part of a list that opens when you tap its name. */
@Composable
fun Fold(label: String, open: Boolean, onToggle: (() -> Unit)?, content: @Composable ColumnScope.() -> Unit) = Column(Modifier.padding(top = 14.dp).lineTop(colours.edge, 2.dp)) {
    Row(Modifier.fillMaxWidth().heightIn(min = Size.c3).tap(onToggle != null) { onToggle?.invoke() }, Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        Strong(label, Modifier.weight(1f))
        if (onToggle != null) Icon(if (open) "open" else "right")
    }
    if (open) content()
}

/** The line above the other results, with how they are sorted. */
@Composable
fun <T> SortHead(text: String, options: List<Pair<T, String>>, value: T, onPick: (T) -> Unit) {
    val app = LocalApp.current
    Row(Modifier.fillMaxWidth().padding(top = 6.dp).heightIn(min = Size.c3), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Small(text, Modifier.weight(1f))
        Row(
            Modifier.heightIn(min = Size.c2).tap { app.pick(Strings.Common.sort, options.map { Triple(it.first, it.second, null) }, value, onPick = onPick) },
            Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
        ) {
            Strong(options.find { it.first == value }?.second.orEmpty())
            Icon("open", 16.dp)
        }
    }
}

/** The name of a site, and the way to the page there. */
@Composable
fun SiteLink(name: String, url: String) {
    val app = LocalApp.current
    if (url.isEmpty()) Small(name) else Row(Modifier.heightIn(min = 32.dp).tap { app.platform.open(url) }, Arrangement.spacedBy(5.dp), Alignment.CenterVertically) {
        Txt(AnnotatedString(name, SpanStyle(textDecoration = TextDecoration.Underline)), weight = FontWeight.SemiBold, color = colours.link, lines = 1)
        Icon("link", 14.dp, color = colours.link)
    }
}
