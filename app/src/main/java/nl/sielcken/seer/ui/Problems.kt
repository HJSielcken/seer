package nl.sielcken.seer.ui

//imports
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.Episode
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Problem
import nl.sielcken.seer.core.model.ProblemFilter
import nl.sielcken.seer.core.model.ProblemKind
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.isOpen
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.seasonName
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.where

private val w = Strings.Problems

/** A field for a short text to somebody else. */
@Composable
fun NoteField(label: String, value: String, placeholder: String, onValue: (String) -> Unit) =
    Labelled(label, Modifier.padding(top = 14.dp, bottom = 10.dp)) { Field(value, { onValue(it.take(1000)) }, placeholder = placeholder, lines = 3, label = label) }

/** What somebody wrote, behind a line. */
@Composable
fun Note(text: String, mine: Boolean = false) = Txt(text, Modifier.padding(top = 8.dp).lineStart(if (mine) colours.blue else colours.line, 3.dp).padding(start = 13.dp))

fun App.reportProblem(media: Media, episodes: List<Episode>) = show { sheet ->
    var kind by remember { mutableStateOf<ProblemKind?>(null) }
    var season by remember { mutableStateOf<Int?>(null) }
    var episode by remember { mutableStateOf<Int?>(null) }
    var text by remember { mutableStateOf("") }
    var tell by remember { mutableStateOf(true) }
    val have = episodes.filter { it.hasFile }
    val seasons = have.map { it.season }.distinct().sortedWith(compareBy({ it == 0 }, { it }))
    SheetFrame(
        sheet, w.report, media.title,
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
                Btn(if (sheet.busy) w.sending else w.reportGo, Modifier.weight(1f), Kind.PRIMARY, enabled = !sheet.busy && kind != null && (kind != ProblemKind.OTHER || text.isNotBlank())) {
                    sheet.busy = true
                    this@reportProblem.launch {
                        try {
                            client.post("/problems", buildJsonObject {
                                put("mediaId", media.id); put("kind", kind?.key); put("text", text); put("tell", tell); put("season", season); put("episode", episode)
                            })
                            toast(w.reported)
                            sheet.close()
                        } finally { sheet.busy = false }
                    }
                }
            }
        },
    ) {
        if (seasons.isNotEmpty()) Column(Modifier.padding(bottom = 8.dp), Arrangement.spacedBy(12.dp)) {
            Labelled(w.season) { Select(w.season, listOf<Pair<Int?, String>>(null to w.wholeSeries) + seasons.map { it to seasonName(it) }, season) { season = it; episode = null } }
            Labelled(w.episode) {
                Select(w.episode, listOf<Pair<Int?, String>>(null to w.allEpisodes) + have.filter { it.season == season }.map { it.episode to "${it.episode}. ${it.title}" }, episode, enabled = season != null) { episode = it }
            }
        }
        ProblemKind.entries.forEach { k -> CheckRow(k.label, kind == k, radio = true) { kind = k } }
        NoteField(if (kind == ProblemKind.OTHER) w.whatHappens else w.whatHappensOptional, text, w.example) { text = it }
        SwitchRow(w.notify, tell) { tell = it }
    }
}

private fun App.answer(p: Problem) = show { sheet ->
    var text by remember { mutableStateOf(p.answer) }
    fun send(solved: Boolean) {
        sheet.busy = true
        launch {
            try {
                client.post("/problems/${p.id}/answer", buildJsonObject { put("answer", text); put("solved", solved) })
                toast(if (solved) w.solvedToast else w.answerSaved)
                sheet.close()
            } finally { sheet.busy = false }
        }
    }
    SheetFrame(
        sheet, w.answerTo(p.userName), p.about,
        foot = {
            SheetActions(top = 0.dp) {
                Btn(w.sendAnswer, Modifier.weight(1f), enabled = !sheet.busy && text.isNotBlank()) { send(false) }
                Btn(w.markSolved, Modifier.weight(1f), Kind.PRIMARY, "check", !sheet.busy) { send(true) }
            }
        },
    ) {
        if (p.text.isNotEmpty()) Note(p.text)
        NoteField(w.answer, text, w.answerExample) { text = it }
    }
}

/** The open problems of one title, and your own that were answered lately. */
@Composable
fun TitleProblems(mediaId: Long) {
    val app = LocalApp.current
    val list = fetchList<Problem>("/problems?media=$mediaId", 60_000).data.orEmpty()
        .filter { it.isOpen || (it.userId == app.user.id && !app.format.isPast(it.answeredAt, -14)) }
    if (list.isEmpty()) return
    SectionTitle(Strings.Pages.problems, Modifier.padding(top = 40.dp, bottom = 14.dp))
    Column(Modifier.lineTop(colours.edge, 2.dp)) { list.forEach { ProblemRow(it, false) } }
}

@Composable
private fun ProblemRow(p: Problem, titled: Boolean) {
    val app = LocalApp.current
    val manage = app.can(Permission.LIBRARY)
    val mine = p.userId == app.user.id
    val solved = !p.isOpen
    Column(Modifier.fillMaxWidth().lineBottom(colours.line).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            if (titled) Thumb(p.media?.posterPath)
            Column(Modifier.weight(1f)) {
                val kind = dotted(p.where, ProblemKind.name(p.kind))
                if (titled) Txt(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(p.media?.title.orEmpty()) }
                        withStyle(SpanStyle(colours.muted)) { append(" $kind") }
                    }, Modifier.tap { app.go("/media/${p.mediaId}") },
                ) else Txt(kind)
                val who = if (mine) w.you else p.userName
                Txt(emphasised("${w.reportedBy(who)} · ${app.format.ago(p.createdAt)}", who), size = Size.t2, color = colours.muted)
                if (p.text.isNotEmpty()) Note(p.text)
                if (p.answer.isNotEmpty() || solved) Column(Modifier.padding(top = 10.dp)) {
                    Small("${if (solved) w.solvedBy(p.answeredBy) else w.answeredBy(p.answeredBy)} · ${app.format.ago(p.answeredAt)}")
                    if (p.answer.isNotEmpty()) Note(p.answer, true)
                }
                Tag(if (solved) w.solved else w.open, Modifier.padding(top = 6.dp), if (solved) Tone.READY else Tone.BAD)
            }
        }
        val takeBack = mine && !solved
        if (manage || takeBack) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (manage && !solved) Btn(w.answer, Modifier.weight(1f), Kind.PRIMARY) { app.answer(p) }
            if (manage && solved) Btn(w.openAgain, Modifier.weight(1f)) {
                app.launch { app.client.post("/problems/${p.id}/answer", buildJsonObject { put("answer", p.answer); put("solved", false) }); app.toast(w.openedAgain) }
            }
            if (takeBack) Btn(w.takeBack, Modifier.weight(1f), Kind.DANGER) {
                app.launch {
                    if (app.ask(w.takeBackSure, p.about, Choice(w.takeBack, true, Kind.DELETE)) == true) { app.client.delete("/problems/${p.id}"); app.toast(w.takenBack) }
                }
            }
        }
    }
}

@Composable
fun ProblemsPage() {
    val app = LocalApp.current
    val manage = app.can(Permission.LIBRARY)
    val problems = fetchList<Problem>("/problems", 30_000)
    var filter by rememberSaveable { mutableStateOf(ProblemFilter.OPEN) }
    val all = problems.data.orEmpty()
    val list = all.filter { filter.fits(it, app.user) }
    PageList {
        item {
            PageHead(if (manage) Page.PROBLEMS.label else w.mine)
            val filters = ProblemFilter.entries.filter { manage || it != ProblemFilter.MINE }
            Chips(filters.map { it to it.label }, filter, Modifier.padding(bottom = 20.dp), if (problems.data == null) emptyMap() else filters.associateWith { f -> all.count { f.fits(it, app.user) } }) { filter = it }
            problems.error?.let { ErrorBox(it) }
            if (problems.waiting) SkeletonRows(5)
            if (problems.data != null && list.isEmpty()) Txt(filter.none, color = colours.muted)
            if (list.isNotEmpty()) Box(Modifier.fillMaxWidth().lineTop(colours.edge, 2.dp))
        }
        items(list, { it.id }) { ProblemRow(it, true) }
    }
}
