package nl.sielcken.seer.ui

//imports
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.RequestFilter
import nl.sielcken.seer.core.model.SeerRequest
import nl.sielcken.seer.core.model.Status
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.canWithdraw
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.shown
import nl.sielcken.seer.core.model.text
import nl.sielcken.seer.core.model.yearText


private val w = Strings.Requests

/** The link in an email about a request, `/requests?approve=12`. It only opens the question, as mail programs follow links too. */
private suspend fun App.decide(route: String) {
    val approve = param(route, "approve").toLongOrNull()
    val id = approve ?: param(route, "decline").toLongOrNull() ?: return
    if (!can(Permission.REQUESTS)) return toast(w.cannotApprove, true)
    val r = client.list<SeerRequest>("/requests").find { it.id == id }
    if (r == null || r.status != "pending") return toast(if (r == null || r.decidedBy.isEmpty()) w.notWaiting else w.alreadyDecided(r.status, r.decidedBy), true)
    if (approve == null) return declineRequest(r)
    val title = (r.media?.title ?: w.thisTitle).let { t -> r.media?.year?.takeIf { it > 0 }?.let { "$t ($it)" } ?: t }
    if (ask(w.approveSure(title), dotted(w.by(r.by), r.part, format.ago(r.createdAt)), Choice(w.approve, true, Kind.PRIMARY)) != true) return
    client.post("/requests/$id/approve")
    toast(w.approvedToast(title))
}

/** Asks why, which the person who asked for it gets to see. */
private fun App.declineRequest(r: SeerRequest) = show { sheet ->
    var reason by remember { mutableStateOf("") }
    SheetFrame(
        sheet, w.declineSure(r.media?.title ?: w.thisRequest), w.by(r.by),
        foot = {
            SheetActions(top = 0.dp) {
                Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN, enabled = !sheet.busy) { sheet.close() }
                Btn(w.decline, Modifier.weight(1f), Kind.DELETE, enabled = !sheet.busy) {
                    sheet.busy = true
                    launch { try { client.post("/requests/${r.id}/decline", buildJsonObject { put("reason", reason) }); sheet.close() } finally { sheet.busy = false } }
                }
            }
        },
    ) { NoteField(w.reason, reason, w.willSee(r.requestedBy.ifEmpty { w.they })) { reason = it } }
}

@Composable
fun RequestsPage(route: String) {
    val app = LocalApp.current
    val approver = app.can(Permission.REQUESTS)
    var filter by rememberSaveable { mutableStateOf(RequestFilter.entries.find { it.key == param(route, "show") } ?: RequestFilter.ALL) }
    var who by rememberSaveable { mutableStateOf(param(route, "by")) }
    var words by rememberSaveable { mutableStateOf("") }
    val requests = fetchList<SeerRequest>("/requests", 15_000)
    var asked by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(Unit) { if (!asked) { asked = true; app.attempt { app.decide(route) } } }

    val all = requests.data
    fun ofFilter(f: RequestFilter) = all.orEmpty().filter { f == RequestFilter.ALL || it.status == f.key }
    val q = words.trim()
    val shown = ofFilter(filter).filter { (who.isEmpty() || it.by == who) && (q.isEmpty() || it.media?.title.orEmpty().contains(q, true) || it.by.contains(q, true)) }
    val people = all.orEmpty().map { it.by }.distinct().sortedBy { it.lowercase() }
    // What waits for you comes first, apart from the rest.
    val mine = if (approver && filter != RequestFilter.PENDING) shown.filter { it.status == "pending" } else emptyList()
    val rest = if (mine.isEmpty()) shown else shown - mine.toSet()
    PageList {
        item {
            PageHead(if (approver) Page.REQUESTS.label else w.mine, bottom = 12.dp)
            SearchField(words, if (approver) w.search else Strings.Library.searchTitle, Modifier.padding(bottom = 18.dp)) { words = it }
            Chips(RequestFilter.entries.map { it to it.label }, filter, counts = if (all == null) emptyMap() else RequestFilter.entries.associateWith { ofFilter(it).size }) { filter = it }
            if (approver && (people.size > 1 || who.isNotEmpty())) Chips(
                listOf("" to w.everyone) + people.map { it to it }, who, Modifier.padding(top = 10.dp),
                mapOf("" to ofFilter(filter).size) + people.associateWith { p -> ofFilter(filter).count { it.by == p } },
            ) { who = it }
            Spacer(Modifier.height(20.dp))
            requests.error?.let { ErrorBox(it) }
            if (requests.waiting) SkeletonRows(6)
            if (all != null && shown.isEmpty()) {
                Txt(if (q.isNotEmpty()) Strings.Common.noFolder(q) else if (who.isNotEmpty()) w.noneFrom(who) else filter.none, color = colours.muted)
                LinkBtn(w.find) { app.go(Page.SEARCH.path) }
            }
        }
        if (mine.isNotEmpty()) {
            item("mine") { GroupHead(w.forYou, true) }
            items(mine, { it.id }) { RequestRow(it) }
        }
        if (rest.isNotEmpty()) {
            item("rest") { if (mine.isNotEmpty()) GroupHead(w.earlier, false) else Box(Modifier.fillMaxWidth().lineTop(colours.edge, 2.dp)) }
            items(rest, { it.id }) { RequestRow(it) }
        }
    }
}

@Composable
private fun GroupHead(text: String, first: Boolean) = Box(Modifier.fillMaxWidth().padding(top = if (first) 0.dp else 40.dp)) {
    SectionTitle(text, Modifier.fillMaxWidth().padding(bottom = 14.dp))
    Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().lineTop(colours.edge, 2.dp))
}

@Composable
private fun RequestRow(r: SeerRequest) {
    val app = LocalApp.current
    val m = r.media ?: Media()
    val decide = app.can(Permission.REQUESTS) && r.status == "pending"
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().lineBottom(colours.line).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
            Thumb(m.posterPath)
            Column(Modifier.weight(1f)) {
                Txt(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(m.title.ifEmpty { w.removedTitle }) }
                        withStyle(SpanStyle(colours.muted)) { append(" ${yearText(m.year)}") }
                    }, Modifier.tap { app.go(if (r.mediaId > 0) "/media/${r.mediaId}" else "/tmdb/${m.type}/${m.tmdbId}") },
                )
                val decided = if (r.decidedBy.isNotEmpty() && r.status != "pending") w.decided(r.status, r.decidedBy) else ""
                Txt(emphasised(dotted(w.by(r.by), r.part, app.format.ago(r.createdAt), decided), r.by), size = Size.t2, color = colours.muted)
                if (r.reason.isNotEmpty()) Note(r.reason)
                Flow(Modifier.padding(top = 6.dp)) {
                    if (r.status == "approved" && r.media != null) Badge(m.status) else RequestTag(r.status)
                    if (r.mediaId == 0L) Small(w.gone)
                }
            }
            if (!decide && r.canWithdraw(app.user)) MenuBtn(w.moreFor(m.title), listOf(MenuItem(Strings.Title.withdraw, "x", danger = true) { app.withdraw(r) }), small = true)
        }
        if (decide) Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Btn(w.approve, Modifier.weight(1f), Kind.PRIMARY, "check", !busy) {
                app.launch { busy = true; try { app.client.post("/requests/${r.id}/approve") } finally { busy = false } }
            }
            Btn(w.decline, Modifier.weight(1f), Kind.DANGER, enabled = !busy) { app.declineRequest(r) }
        }
    }
}

@Composable
private fun RequestTag(status: String) = when (status) {
    "pending" -> Tag(Strings.Status.pending)
    "declined" -> Tag(w.declined, tone = Tone.BAD)
    "approved" -> Tag(w.approved, tone = Tone.READY)
    else -> Tag(w.withdrawn)
}
