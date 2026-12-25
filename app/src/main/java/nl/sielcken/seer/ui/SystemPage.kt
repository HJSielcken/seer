package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first
import kotlinx.datetime.minus
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.model.Check
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Disk
import nl.sielcken.seer.core.model.IndexerHealth
import nl.sielcken.seer.core.model.LogLine
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.SystemStatus
import nl.sielcken.seer.core.model.Watching
import nl.sielcken.seer.core.model.about
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.failing
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.text

private val w = Strings.System

@Composable
fun SystemPage(route: String) {
    val app = LocalApp.current
    val format = app.format
    val status = fetch<SystemStatus>("/system", 30_000)
    var problems by rememberSaveable { mutableStateOf(param(route, "logs") == "problems") }
    val logs = fetchList<LogLine>("/system/logs" + if (problems) "?level=problems" else "", 10_000, keep = true)
    var testing by remember { mutableStateOf(false) }
    val s = status.data
    PageList {
        if (s == null) {
            item { PageHead(Page.SYSTEM.label); status.error?.let { ErrorBox(it) }; if (status.waiting) SkeletonRows(6) }
            return@PageList
        }
        item {
            val n = { key: String -> s.counts[key] ?: 0 }
            PageHead(
                Page.SYSTEM.label,
                (if (s.problems > 0) w.problems(Count.problems(s.problems)) else w.works) + "\n" + w.counts(Count.movies(n("movie")), n("tv"), n("missing"), Count.requests(n("pendingRequests"))),
            )
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) { s.checks.forEach { CheckCard(it) } }
        }
        item { PlayingNow() }
        item {
            Row(Modifier.fillMaxWidth().padding(top = 40.dp, bottom = 14.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                SectionTitle(w.indexers, Modifier.weight(1f))
                Btn(if (testing) w.testing else w.testAll, enabled = !testing) {
                    // What went wrong shows in the list.
                    app.launch { testing = true; try { app.client.post("/indexers/test") } catch (_: ApiError) { } finally { testing = false }; status.reload() }
                }
            }
            Column(Modifier.clip(rounded).background(colours.card)) { s.indexers.forEachIndexed { i, x -> IndexerRow(x, i == 0) } }
        }
        item {
            SectionTitle(w.storage, Modifier.padding(top = 40.dp, bottom = 14.dp))
            s.disks.forEach { DiskRow(it) }
        }
        item {
            SectionTitle(w.about, Modifier.padding(top = 24.dp, bottom = 14.dp))
            Txt(w.aboutText(s.version, s.go, format.dateTime(s.started), bytes(s.dbSize)))
            Txt(w.appVersion(app.platform.version), Modifier.padding(top = 4.dp))
            UpdateLine()
        }
        item {
            Row(Modifier.fillMaxWidth().padding(top = 40.dp, bottom = 14.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                SectionTitle(w.logs, Modifier.weight(1f))
                SwitchRow(w.onlyProblems, problems, Modifier.width(170.dp)) { problems = it }
            }
            Column(Modifier.fillMaxWidth().heightIn(max = 460.dp).clip(rounded).background(colours.card).verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 14.dp)) {
                logs.data?.forEach { LogText(it) }
                if (logs.data?.isEmpty() == true) Txt(w.noLogs, color = colours.muted)
            }
        }
    }
}

@Composable
private fun CheckCard(x: Check) = Ink(if (x.ok) colours.text else colours.bad) {
    Column(Modifier.fillMaxWidth().clip(rounded).background(if (x.ok) colours.card else colours.badSoft).padding(horizontal = 16.dp, vertical = 14.dp)) {
        Row(Modifier.padding(bottom = 4.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) { Icon(if (x.ok) "check" else "warn"); Strong(x.name) }
        listOf(x.detail, x.problem).filter { it.isNotEmpty() }.forEach { Small(it, color = LocalInk.current) }
    }
}

/** One line while it works. What is wrong is under it, only as long as it is. */
@Composable
private fun IndexerRow(x: IndexerHealth, first: Boolean) {
    val c = colours
    val format = LocalApp.current.format
    val failing = x.status == "failing"
    var open by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().then(if (first) Modifier else Modifier.lineTop(c.line)).padding(horizontal = 16.dp, vertical = 12.dp), Arrangement.spacedBy(4.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(if (failing) "warn" else if (x.status == "ok") "check" else "minus", color = if (failing) c.bad else c.text)
            Strong(x.name, Modifier.weight(1f), if (failing) c.bad else c.text)
            Small(
                if (failing) w.failing(format.ago(x.lastErrorAt)) else if (x.status == "ok") w.lastResults(Count.results(x.lastResults), format.ago(x.lastOk)) else w.notUsed,
                color = if (failing) c.bad else c.muted, lines = 1,
            )
        }
        if (failing) Column(Modifier.padding(start = 28.dp)) {
            Small(x.trouble, color = c.text)
            LinkBtn(Strings.Common.details, icon = if (open) "open" else "right", color = c.muted, size = Size.t2) { open = !open }
            if (open) Small(x.lastError)
        }
    }
}

@Composable
private fun DiskRow(d: Disk) = Column(Modifier.fillMaxWidth().padding(bottom = 16.dp), Arrangement.spacedBy(4.dp)) {
    val text = d.error.ifEmpty { w.free(bytes(d.free).ifEmpty { "0 B" }, bytes(d.total)) }
    Txt(
        buildAnnotatedString {
            withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(d.path) }
            withStyle(SpanStyle(if (d.error.isEmpty()) colours.muted else colours.bad)) { append(" $text") }
        },
    )
    if (d.low) Small(w.low(bytes(d.minFree)), color = colours.bad)
    if (d.error.isEmpty() && d.total > 0) Progress(1 - d.free.toDouble() / d.total)
}

@Composable
private fun LogText(l: LogLine) {
    val c = colours
    val tone = when (l.level.lowercase()) { "warn", "error" -> c.bad; "info" -> c.link; else -> c.text }
    Txt(
        buildAnnotatedString {
            withStyle(SpanStyle(c.muted)) { append(LocalApp.current.format.clockSeconds(l.time)) }
            withStyle(SpanStyle(tone, fontWeight = FontWeight.Bold)) { append(" ${l.level} ") }
            append(l.message)
            withStyle(SpanStyle(c.muted)) { append(" ${l.attrs}") }
        }, size = Size.t1, family = FontFamily.Monospace, leading = 1.6f,
    )
}

/** Who watches what, on which screen. */
@Composable
private fun PlayingNow() {
    val app = LocalApp.current
    val p = Strings.Play
    val list = fetchList<Watching>("/playing", 5_000).data.orEmpty()
    if (list.isEmpty()) return
    SectionTitle(p.now, Modifier.padding(top = 40.dp, bottom = 14.dp))
    Column(Modifier.lineTop(colours.edge, 2.dp)) {
        list.forEach { x ->
            Row(Modifier.fillMaxWidth().lineBottom(colours.line).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                Icon(if (x.tv.isEmpty()) "screen" else "cast", 22.dp)
                Column(Modifier.weight(1f).tap { app.go("/media/${x.mediaId}") }) {
                    Strong("${x.user}: ${x.title} ${x.line}".trim())
                    Small(x.about)
                }
                Btn(p.stop, small = true) {
                    app.launch { if (app.ask(p.stopSure(x.title, x.user), null, Choice(p.stop, true, Kind.PRIMARY)) == true) app.client.delete("/playing/${x.id}") }
                }
            }
        }
    }
}
