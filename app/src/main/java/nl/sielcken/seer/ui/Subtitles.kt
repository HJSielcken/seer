package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlin.io.encoding.Base64
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.datetime.plus
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.FileSubtitles
import nl.sielcken.seer.core.model.FoundSubtitle
import nl.sielcken.seer.core.model.MediaFile
import nl.sielcken.seer.core.model.MediaPage
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.PlayTrack
import nl.sielcken.seer.core.model.Playback
import nl.sielcken.seer.core.model.Provider
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.SubtitleItem
import nl.sielcken.seer.core.model.SubtitleSearch
import nl.sielcken.seer.core.model.SubtitleView
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.StreamStatus
import nl.sielcken.seer.core.model.allLanguages
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.doubt
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.languageName
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.madeFor
import nl.sielcken.seer.core.model.match
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.numbersText
import nl.sielcken.seer.core.model.opinions
import nl.sielcken.seer.core.model.plainSubtitle
import nl.sielcken.seer.core.model.releases
import nl.sielcken.seer.core.model.sameLanguage
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.trackLanguage

private val w = Strings.Subtitles

private fun subtitlePath(f: MediaFile, key: String, action: String = "") = "/files/${f.id}/subtitle${if (action.isEmpty()) "" else "/$action"}?key=${escaped(key)}"
private fun nameOf(lang: String) = trackLanguage(lang)

/**
 * Everything about the subtitles of a file: what is there, and what can be found. With [find] it opens on searching in that
 * language. With [onAdded] it closes once one is downloaded, and gives its key and language.
 */
fun App.subtitles(f: MediaFile, wanted: List<String>, canFind: Boolean, find: String? = null, onClosed: () -> Unit = {}, onAdded: ((String, String) -> Unit)? = null) =
    show(onClosed = onClosed) { sheet -> SubtitlesSheet(sheet, f, wanted, canFind, find, onAdded) }

/**
 * What the player and the remote of a TV can do about the subtitles of the file that plays: download another, and take out
 * what is for the hearing-impaired. Of a torrent that comes in you can only add one, and it is gone with the stream. [onChanged] has the screen look again which subtitles there are: with the key of the one
 * to show, and whether that is the one that was on. [onOpen] and [onClosed] are for around the sheets.
 */
@Composable
fun SubtitleTools(p: Playback, track: PlayTrack?, onOpen: () -> Unit = {}, onClosed: () -> Unit = {}, onChanged: (key: String, same: Boolean) -> Unit) {
    val app = LocalApp.current
    if (p.stream.isNotEmpty()) {
        if (app.can(Permission.STREAM)) Row(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
            Btn(Strings.Releases.download, Modifier.weight(1f), icon = "activity") {
                app.launch {
                    val s = app.client.get<StreamStatus>("/streams/${p.stream}")
                    onOpen()
                    val f = MediaFile(episode = p.episode.takeIf { it > 0 }, path = s.file, stream = p.stream)
                    app.subtitles(f, s.subtitleLanguages, s.canFindSubtitles, s.subtitleLanguages.firstOrNull() ?: "en", onClosed) { key, _ -> onChanged(key, false) }
                }
            }
        }
        return
    }
    if (p.file == 0L || !app.can(Permission.LIBRARY)) return
    fun open(then: (MediaPage, MediaFile) -> Unit) = app.launch {
        val detail = app.client.get<MediaPage>("/media/${p.mediaId}")
        val file = detail.files.find { it.id == p.file }
        if (file == null) app.toast(Strings.Play.fileGone, true) else { onOpen(); then(detail, file) }
    }
    fun tags(f: MediaFile, key: String, lang: String) = app.viewSubtitle(f, key, lang, onClosed) { onChanged(it, true) }
    Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), Arrangement.spacedBy(8.dp)) {
        Btn(Strings.Releases.download, Modifier.weight(1f), icon = "activity") {
            open { detail, f ->
                val wanted = detail.subtitleLanguages
                val find = wanted.find { f.subtitles[it].let { s -> s.isNullOrEmpty() || s == "missing" } } ?: wanted.firstOrNull() ?: "en"
                var added: Pair<String, String>? = null
                app.subtitles(f, wanted, detail.canFindSubtitles, find, {
                    val now = added
                    if (now == null) { onChanged("", false); onClosed() } // something may have changed under Manage
                    else app.launch {
                        val (key, lang) = now
                        // With hearing-impaired tags, show them right away.
                        val view = runCatching { app.client.get<SubtitleView>(subtitlePath(f, key)) }.getOrNull()
                        if (view != null && view.hi && !view.cleaned) tags(f, key, lang) else onClosed()
                    }
                }) { key, lang -> added = key to lang; onChanged(key, false) }
            }
        }
        if (track != null && track.tags.isNotEmpty()) Btn(if (track.tags == "out") w.restore else w.removeTags, Modifier.weight(1f)) { open { _, f -> tags(f, track.key, track.lang) } }
    }
}

@Composable
private fun SubtitlesSheet(sheet: Sheet, f: MediaFile, wanted: List<String>, canFind: Boolean, find: String?, onAdded: ((String, String) -> Unit)?) {
    val app = LocalApp.current
    var searching by remember { mutableStateOf(false) } // with other words
    var tab by remember { mutableStateOf(if (find != null) "search" else "manage") }
    val missing = wanted.find { f.subtitles[it].let { s -> s.isNullOrEmpty() || s == "missing" } }
    var lang by remember { mutableStateOf(find ?: missing ?: wanted.firstOrNull() ?: "en") }
    var typed by remember { mutableStateOf("") }
    var words by remember { mutableStateOf("") }
    val found = search<SubtitleSearch>(if (tab == "search" && canFind) "${f.base}/subtitles/$lang" + (if (words.isEmpty()) "" else "?q=${escaped(words)}") else null) { it.waiting.isEmpty() }
    val data = found.data
    val failed = data?.errors.orEmpty().map { it.substringBefore(": ") }
    fun words(text: String) { typed = text; words = text; searching = false }
    SheetFrame(
        sheet, w.title, f.path.substringAfterLast('/'), fill = true,
        tools = { if (tab == "search" && canFind) Btn(Strings.Releases.search, kind = Kind.PLAIN, icon = "search", padding = 10.dp) { searching = !searching } },
        bar = {
            if (f.stream.isEmpty()) Seg(listOf("manage" to w.manage, "search" to w.search), tab, Modifier.fillMaxWidth(), fill = true) { tab = it; searching = false }
            if (tab == "search" && canFind) {
                if (searching) OtherWords(typed, "", { typed = it }) { words(typed.trim()) } else if (words.isNotEmpty()) ResultsFor(words) { words("") }
                val language: @Composable RowScope.() -> Unit = { LanguagePick(lang, wanted) { lang = it } }
                if (data != null && data.sites > 0 && found.error == null) SearchStatus(data.sites, data.waiting, failed, language) else StatusBar(w.language, end = language)
            }
        },
        foot = if (tab == "manage" || f.stream.isNotEmpty()) ({
            Btn(w.addOwn, Modifier.fillMaxWidth(), icon = "plus", enabled = !sheet.busy) {
                app.addSubtitle(f, wanted) { key, lang -> if (f.stream.isNotEmpty()) { sheet.close(); onAdded?.invoke(key, lang) } }
            }
        }) else null,
    ) {
        if (tab == "manage") ManageTab(sheet, f, wanted)
        else if (!canFind) {
            Txt(w.noSite)
            if (app.can(Permission.SETTINGS)) LinkBtn(w.turnOn) { sheet.close(); app.go("/settings/subtitles") } else Txt(w.askAdmin)
        } else SearchTab(sheet, f, found, lang, words, { searching = true }) { key, tagged ->
            if (onAdded != null) { sheet.close(); onAdded(key, lang) } else { tab = "manage"; if (tagged) app.viewSubtitle(f, key, lang) }
        }
    }
}

@Composable
private fun LanguagePick(value: String, wanted: List<String>, onPick: (String) -> Unit) {
    val app = LocalApp.current
    Row(Modifier.heightIn(min = 36.dp).tap(label = w.language) { app.pick(w.language, languages(wanted).map { Triple(it.first, it.second, null) }, value, onPick = onPick) }, Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
        Strong(languageName(value))
        Icon("open", 16.dp)
    }
}

/** Yours first, then all others by name. */
private fun languages(wanted: List<String>) = (wanted + (allLanguages - wanted.toSet()).sortedBy { languageName(it) }).map { it to languageName(it) }

fun App.addSubtitle(f: MediaFile, wanted: List<String>, onAdded: (key: String, lang: String) -> Unit = { _, _ -> }) = show { sheet ->
    var lang by remember { mutableStateOf(wanted.firstOrNull() ?: "en") }
    SheetFrame(sheet, w.addOwn) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
            Txt(w.language, weight = FontWeight.SemiBold)
            Select(w.language, languages(wanted), lang, Modifier.weight(1f), strong = true) { lang = it }
        }
        SheetActions {
            Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
            Btn(w.chooseFile, Modifier.weight(1f), Kind.PRIMARY, enabled = !sheet.busy) {
                platform.pickFile(5_000_000) { bytes ->
                    if (bytes == null) toast(w.tooBig, true)
                    else this@addSubtitle.launch {
                        sheet.busy = true
                        try {
                            val answer = client.post("${f.base}/subtitles/$lang/upload", buildJsonObject { put("data", Base64.encode(bytes)) })
                            toast(w.added(languageName(lang)))
                            sheet.close()
                            onAdded(answer.jsonObject["key"]?.jsonPrimitive?.contentOrNull.orEmpty(), lang)
                        } finally { sheet.busy = false }
                    }
                }
            }
        }
    }
}

// ------------------------------------------------------------ what a file has

@Composable
private fun ManageTab(sheet: Sheet, f: MediaFile, wanted: List<String>) {
    val app = LocalApp.current
    val answer = fetch<FileSubtitles>("/files/${f.id}/subtitles")
    var showOthers by remember { mutableStateOf<Boolean?>(null) }
    var showBlocked by remember { mutableStateOf(false) }
    answer.error?.let { ErrorBox(it) }
    if (answer.waiting) Spinner()
    val data = answer.data ?: return
    fun remove(s: SubtitleItem) = app.launch {
        val title = if (s.lang.isEmpty()) w.deleteSure else w.deleteSureIn(nameOf(s.lang))
        val delete = Strings.Common.delete
        val block = (if (s.downloaded) app.askWith(title, s.name, w.blockToo, delete, Kind.DELETE) else app.ask(title, s.name, Choice(delete, false, Kind.DELETE))) ?: return@launch
        app.client.delete(subtitlePath(f, s.key) + if (block) "&block=1" else "")
        app.toast(if (block) w.deletedBlocked else w.deleted)
    }
    val (yours, others) = data.items.partition { s -> s.lang.isEmpty() || wanted.isEmpty() || wanted.any { sameLanguage(it, s.lang) } }
    val row: @Composable (SubtitleItem) -> Unit = { s ->
        Row(Modifier.fillMaxWidth().lineTop(colours.line).heightIn(min = 62.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).tap(s.text) { app.viewSubtitle(f, s.key, s.lang) }.padding(vertical = 8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Strong(nameOf(s.lang), Modifier.weight(1f, false))
                    if (s.hi) Tag(w.hi, small = true)
                    if (s.forced) Tag(w.forced, small = true)
                }
                Small(s.line(f.path))
                if (s.loose) Small(w.loose)
            }
            if (s.source != "embedded") IconBtn("trash", Strings.Common.delete, kind = Kind.PLAIN, enabled = !sheet.busy) { remove(s) }
            if (s.text) Icon("right")
        }
    }
    if (data.items.isEmpty()) Txt(w.none, color = colours.muted)
    if (yours.isNotEmpty() && others.isNotEmpty()) Small(w.yours, Modifier.padding(vertical = 12.dp))
    yours.forEach { row(it) }
    if (others.isNotEmpty()) {
        if (yours.isEmpty()) Txt(w.noneYours, color = colours.muted)
        val open = showOthers ?: yours.isEmpty()
        Fold(w.inOthers(others.size), open, { showOthers = !open }) { others.forEach { row(it) } }
    }
    if (data.blocked.isNotEmpty()) Fold(w.blockedN(data.blocked.size), showBlocked, { showBlocked = !showBlocked }) {
        data.blocked.forEach { b ->
            Row(Modifier.fillMaxWidth().lineTop(colours.line).padding(vertical = 10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { Strong(nameOf(b.lang)); Small(dotted(b.provider, b.release.ifEmpty { b.name })) }
                Btn(Strings.Blocked.unblock) { app.launch { app.client.delete(subtitlePath(f, b.hash, "block")); app.toast(w.unblocked) } }
            }
        }
    }
}

// ------------------------------------------------------------ what can be found

@Composable
private fun SearchTab(sheet: Sheet, f: MediaFile, found: Searched<SubtitleSearch>, lang: String, words: String, onOtherWords: () -> Unit, onDone: (key: String, tagged: Boolean) -> Unit) {
    val app = LocalApp.current
    var mostDownloads by remember { mutableStateOf(false) }
    var opened by remember(lang, words) { mutableStateOf("") }
    var getting by remember { mutableStateOf<String?>(null) }
    var showUnfit by remember(lang, words) { mutableStateOf(false) }
    val name = languageName(lang)
    fun choose(s: FoundSubtitle) = app.launch {
        getting = s.key
        try {
            val key = app.client.post("${f.base}/subtitles/$lang", SeerJson.encodeToJsonElement(s)).jsonObject["key"]?.jsonPrimitive?.contentOrNull.orEmpty()
            app.toast(w.added(name))
            // With hearing-impaired tags, show them right away.
            val view = if (f.stream.isNotEmpty()) null else runCatching { app.client.get<SubtitleView>(subtitlePath(f, key)) }.getOrNull()
            onDone(key, view != null && (view.hi || view.cleaned))
        } finally { getting = null }
    }
    val data = found.data
    val movie = f.episode == null
    val (fit, unfit) = data?.subtitles.orEmpty().partition { it.doubt(movie).isEmpty() }
    val best = fit.firstOrNull()
    val others = fit.drop(1).let { l -> if (mostDownloads) l.sortedByDescending { it.downloads } else l }
    val done = data != null && (data.waiting.isEmpty() || found.error != null)
    val get: @Composable (FoundSubtitle) -> Unit = { s ->
        Btn(if (getting == s.key) w.getting else Strings.Releases.download, Modifier.fillMaxWidth(), Kind.PRIMARY, "activity", getting == null && !sheet.busy) { choose(s) }
    }
    val row: @Composable (FoundSubtitle) -> Unit = { s ->
        val doubt = s.doubt(movie)
        OfferRow(if (s.uncertain) "?" else "${s.score.toInt()}%", opened == s.key, doubt.isNotEmpty(), { opened = if (opened == s.key) "" else s.key }, {
            MadeFor(s, if (doubt.isEmpty()) LocalInk.current else colours.muted)
            Small(dotted(s.provider, s.numbersText))
            if (doubt.isNotEmpty()) Small(doubt, color = colours.bad)
        }) {
            Column {
                s.releases.forEach { Small(it) }
                if (s.opinions.isNotEmpty()) Small(s.opinions)
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) { Small(Strings.Releases.from); SiteLink(s.provider, s.pageUrl) }
            }
            get(s)
        }
    }
    found.error?.let { ErrorBox(it) }
    if (found.waiting) Waiting(if (words.isEmpty()) Strings.Common.searching else Strings.Releases.searchingFor(words))
    if (done) WentWrong(data.errors)
    if (best != null) BestBox {
        var all by remember(best.key) { mutableStateOf(false) }
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
            Head(w.match(best.score.toInt()), Modifier.weight(1f))
            Tag(Strings.Releases.bestMatch, tone = Tone.READY)
        }
        Column {
            MadeFor(best)
            Provider(best)
        }
        Column {
            (if (all) best.releases else best.releases.take(1)).forEach { Small(it) }
            if (best.releases.size > 1 && !all) LinkBtn(w.andMore(best.releases.size - 1), size = Size.t2) { all = true }
        }
        get(best)
    }
    if (others.isNotEmpty()) {
        SortHead(w.more(others.size), listOf(false to Strings.Releases.bestFirst, true to w.mostDownloads), mostDownloads) { mostDownloads = it }
        others.forEach { row(it) }
    }
    if (data != null && best == null) BestBox {
        Head(if (!done) w.nothingYet else if (unfit.isNotEmpty()) w.nothingSure else if (words.isNotEmpty()) Strings.Releases.nothingFor(words) else w.nothingIn(name))
        if (!done) Txt(Strings.Releases.showsUp, color = colours.muted)
        if (done && words.isNotEmpty() && unfit.isEmpty()) Txt(Strings.Releases.fewerWords, color = colours.muted)
        if (done) Btn(Strings.Releases.otherWords, Modifier.fillMaxWidth(), icon = "search", onTap = onOtherWords)
    }
    if (unfit.isNotEmpty()) {
        val only = done && best == null
        Fold(w.mayNotFit(unfit.size), showUnfit != only, { showUnfit = !showUnfit }) { unfit.forEach { row(it) } }
    }
}

/** The site it is from, as a link in the line about it. */
@Composable
private fun Provider(s: FoundSubtitle) {
    val app = LocalApp.current
    val rest = dotted(s.numbersText, s.opinions)
    val link = SpanStyle(colours.link, fontWeight = FontWeight.SemiBold, textDecoration = TextDecoration.Underline)
    Txt(
        buildAnnotatedString {
            if (s.pageUrl.isEmpty()) append(s.provider) else withStyle(link) { append(s.provider) }
            if (rest.isNotEmpty()) append(" · $rest")
        },
        if (s.pageUrl.isEmpty()) Modifier else Modifier.tap { app.platform.open(s.pageUrl) }, Size.t2, color = colours.muted,
    )
}

@Composable
private fun MadeFor(s: FoundSubtitle, color: Color = LocalInk.current) = Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
    Strong(s.madeFor, Modifier.weight(1f, false), color)
    if (s.hearingImpaired) Tag(w.hi, small = true)
    if (s.forced) Tag(w.forced, small = true)
}

// ------------------------------------------------------------ what one says

/**
 * The lines with tags struck out and what is left of them, and the switch between the original and the cleaned or edited version.
 * [onChanged] gets the key of the cleaned one, or nothing for the original.
 */
fun App.viewSubtitle(f: MediaFile, key: String, lang: String, onClosed: () -> Unit = {}, onChanged: (String) -> Unit = {}) = show(onClosed = onClosed) { sheet ->
    val answer = fetch<SubtitleView>(subtitlePath(f, key), fresh = true)
    var keep by remember { mutableStateOf(emptyList<Int>()) } // lines to leave as they are
    var changes by remember { mutableStateOf(true) }
    val data = answer.data
    LaunchedEffect(data) { if (data?.reading == true) { delay(1000); answer.reload() } }
    val ready = data != null && !data.reading
    fun change(what: String, done: String) = launch {
        sheet.busy = true
        try {
            val now = client.post(subtitlePath(f, key, what), buildJsonObject { put("keep", numberList(keep)) })
            toast(done)
            onChanged((now as? JsonObject)?.get("key")?.jsonPrimitive?.contentOrNull.orEmpty())
            sheet.close()
        } finally { sheet.busy = false }
    }
    val cues = if (!ready) emptyList() else data.cues.withIndex().filter { !changes || data.tagged == 0 || it.value.parts.isNotEmpty() }
    SheetFrame(
        sheet, if (lang.isEmpty()) w.title else w.of(languageName(lang)), data?.name?.ifEmpty { null } ?: f.path.substringAfterLast('/'), fill = true, scroll = false,
        bar = if (!ready) null else ({
            Txt(data.line + if (data.tagged == 0 || data.cleaned) "" else " " + if (keep.isEmpty()) w.untick else w.keeping(keep.size))
            if (data.tagged > 0) SwitchRow(w.onlyChanges, changes) { changes = it }
        }),
        foot = if (!ready || data.tagged == 0 && !data.edited) null else ({
            if (data.cleaned) Btn(w.restore, Modifier.fillMaxWidth(), enabled = !sheet.busy) { change("restore", w.restored) }
            else Btn(w.removeTags, Modifier.fillMaxWidth(), Kind.PRIMARY, enabled = !sheet.busy && keep.size < data.tagged) { change("clean", w.tagsRemoved) }
        }),
    ) {
        answer.error?.let { ErrorBox(it) }
        if (answer.waiting) Spinner()
        if (data?.reading == true) Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterHorizontally) {
            Spinner()
            Txt(if (data.progress > 0) w.readingPct((data.progress * 100).toInt()) else w.reading, color = colours.muted)
        }
        LazyColumn {
            items(cues, { it.index }) { (i, c) ->
                val tick = c.parts.isNotEmpty() && data?.cleaned == false
                Column(Modifier.fillMaxWidth().lineTop(colours.line).then(if (tick) Modifier.tap(role = Role.Checkbox) { keep = if (i in keep) keep - i else keep + i } else Modifier).padding(vertical = 9.dp), Arrangement.spacedBy(2.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        if (tick) CheckMark(i !in keep)
                        Small(c.start.substringBefore(','), lines = 1)
                    }
                    if (c.parts.isEmpty() || i in keep) Txt(plainSubtitle(c.text))
                    else {
                        val gone = SpanStyle(colours.bad, background = colours.badSoft, textDecoration = TextDecoration.LineThrough)
                        if (c.text.isNotEmpty()) Txt(buildAnnotatedString { c.parts.forEach { p -> if (p.removed) withStyle(gone) { append(plainSubtitle(p.text)) } else append(plainSubtitle(p.text)) } })
                        val left = plainSubtitle(c.clean.orEmpty())
                        Txt(left.ifEmpty { w.nothingLeft }, Modifier.lineStart(colours.blue, 3.dp).padding(start = 13.dp), color = if (left.isEmpty()) colours.muted else LocalInk.current)
                    }
                }
            }
        }
    }
}
