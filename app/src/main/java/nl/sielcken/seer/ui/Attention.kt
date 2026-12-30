package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.Attention
import nl.sielcken.seer.core.model.BlockedRelease
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.dotted
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.part
import nl.sielcken.seer.core.model.partOf
import nl.sielcken.seer.core.model.why
import nl.sielcken.seer.core.model.yearText

/** Downloads that failed and that seer can't replace itself. */
@Composable
fun AttentionList() {
    val app = LocalApp.current
    val w = Strings.Attention
    val c = colours
    val list = fetchList<Attention>("/downloads/attention", 10_000).data.orEmpty()
    if (list.isEmpty()) return
    Column(Modifier.padding(bottom = 28.dp)) {
        Head(w.title, Modifier.fillMaxWidth().lineTop(c.edge, 2.dp).padding(top = 14.dp))
        list.forEach { a ->
            val part = partOf(a.season, a.episodes)
            Row(Modifier.fillMaxWidth().lineBottom(c.line).padding(vertical = 14.dp), Arrangement.spacedBy(14.dp)) {
                Thumb(a.posterPath)
                Column(Modifier.weight(1f)) {
                    Strong(a.title, Modifier.tap { app.go("/media/${a.mediaId}") })
                    if (part.isNotEmpty()) Small(part, color = LocalInk.current)
                    val why = when (a.why) { "nothing" -> w.nothing; "off" -> w.off; "space" -> w.space; else -> "" }
                    Txt(emphasised(listOf(w.failed, why).filter { it.isNotEmpty() }.joinToString(", "), w.failed), size = Size.t2, color = c.bad)
                    Row(Modifier.padding(top = 10.dp), Arrangement.spacedBy(8.dp)) {
                        if (app.can(Permission.LIBRARY)) Btn(Strings.Releases.title, kind = Kind.PRIMARY, small = true, size = Size.t2) { app.pickDownload(a.mediaId, a.title, a.season ?: 0, a.episodes.singleOrNull() ?: 0) }
                        Btn(w.dismiss, kind = Kind.PLAIN, small = true, size = Size.t2) { app.launch { app.client.post("/downloads/dismiss", buildJsonObject { put("ids", numberList(a.downloads)) }) } }
                    }
                }
            }
        }
    }
}

/** What seer won't download by itself, and why, by title. */
@Composable
fun BlockedPage() {
    val app = LocalApp.current
    val w = Strings.Blocked
    val blocked = fetchList<BlockedRelease>("/blocked", 30_000)
    var typed by rememberSaveable { mutableStateOf("") }
    val words = typed.trim()
    val list = blocked.data.orEmpty().filter { "${it.mediaTitle}\n${it.title}\n${it.reason}".contains(words, true) }.groupBy { it.mediaId }.values.toList()
    fun unblock(query: String, done: String) = app.launch { app.client.delete("/blocked?$query"); app.toast(done) }
    PageList {
        item {
            IconBtn("left", Strings.Common.backTo(Strings.Pages.downloads), Modifier.padding(bottom = 18.dp), size = 20.dp) { app.back() }
            PageHead(w.title)
            if (!blocked.data.isNullOrEmpty()) SearchField(typed, w.search, Modifier.padding(top = 14.dp)) { typed = it }
            blocked.error?.let { ErrorBox(it) }
            Box(Modifier.padding(top = 20.dp))
            if (blocked.waiting) SkeletonRows(5)
            if (blocked.data != null && list.isEmpty()) Txt(if (words.isEmpty()) w.nothing else Strings.Common.noFolder(words), color = colours.muted)
        }
        items(list, { it[0].mediaId }) { items ->
            val b = items[0]
            val title = b.mediaTitle.ifEmpty { w.gone }
            var chosen by rememberSaveable { mutableStateOf<Boolean?>(null) }
            val open = words.isNotEmpty() || (chosen ?: (list.size == 1))
            Row(Modifier.fillMaxWidth().then(if (items === list[0]) Modifier.lineTop(colours.edge, 2.dp) else Modifier.lineTop(colours.line)).padding(vertical = 12.dp), Arrangement.spacedBy(14.dp)) {
                Thumb(b.posterPath)
                Column(Modifier.weight(1f)) {
                    Row(Modifier.then(if (b.mediaId > 0) Modifier.tap { app.go("/media/${b.mediaId}") } else Modifier), Arrangement.spacedBy(6.dp)) {
                        Strong(title, Modifier.weight(1f, false))
                        Txt(yearText(b.mediaYear), color = colours.muted)
                    }
                    Drawer(Count.downloads(items.size), open, { chosen = !open }, small = true) {
                        items.forEach { x ->
                            Row(Modifier.fillMaxWidth().lineTop(colours.line).padding(vertical = 8.dp), Arrangement.spacedBy(14.dp), Alignment.CenterVertically) {
                                Column(Modifier.weight(1f)) {
                                    Txt(x.title.ifEmpty { x.name.ifEmpty { x.hash } })
                                    Small(dotted(x.reason, if (x.name.isEmpty()) "" else w.everyName, app.format.ago(x.createdAt)))
                                }
                                Btn(w.unblock) { unblock(if (x.only) "hash=${escaped(x.hash)}&media=${x.mediaId}" else if (x.hash.isNotEmpty()) "hash=${escaped(x.hash)}" else "name=${escaped(x.name)}", w.unblocked) }
                            }
                        }
                    }
                    if (items.size > 1 && words.isEmpty()) Btn(w.unblockAll, Modifier.fillMaxWidth().padding(top = 8.dp)) {
                        app.launch {
                            val n = Count.downloads(items.size)
                            if (app.ask(if (b.mediaId > 0) w.unblockAllOf(n, title) else w.unblockAllGone(n), null, Choice(w.unblockAll, true, Kind.PRIMARY)) == true) unblock("media=${b.mediaId}", w.unblockedAll(n))
                        }
                    }
                }
            }
        }
    }
}
