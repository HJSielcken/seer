package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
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
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.FileFolder
import nl.sielcken.seer.core.model.ManagedFiles
import nl.sielcken.seer.core.model.Media
import nl.sielcken.seer.core.model.MediaFile
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.asRows
import nl.sielcken.seer.core.model.bytes
import nl.sielcken.seer.core.model.episodeCode
import nl.sielcken.seer.core.model.fileTitle
import nl.sielcken.seer.core.model.fileTree
import nl.sielcken.seer.core.model.sizeOr0

private val w = Strings.Files

private val MediaFile.name get() = path.substringAfterLast('/')
private val MediaFile.shortName get() = episodes.joinToString(Strings.Common.and) { episodeCode(it.season, it.episode) }.ifEmpty { name }
private fun MediaFile.has(language: String) = !subtitles[language].isNullOrEmpty() && subtitles[language] != "missing"
private fun summary(files: List<MediaFile>) = w.whatIsIn(Count.files(files.size), sizeOr0(files.sumOf { it.size }))

/** For each file a row with what you can do with its subtitles. With more versions of a movie or an episode, the size tells them apart. */
fun App.subtitleItems(files: List<MediaFile>, wanted: List<String>, canFind: Boolean) = files.map { f ->
    val s = Strings.Subtitles
    val missing = wanted.firstOrNull { !f.has(it) }
    MenuItem(s.title, "subtitle", if (files.size > 1) bytes(f.size) else null, items = listOf(
        MenuItem(s.manage, "subtitle") { subtitles(f, wanted, canFind) },
        MenuItem(s.search, "search") { subtitles(f, wanted, canFind, missing ?: wanted.firstOrNull() ?: "en") },
        MenuItem(s.addOwn, "plus") { addSubtitle(f, wanted) },
    ))
}

/** The files that are no longer on the disk. */
val ManagedFiles?.gone: Set<Long> get() = this?.files.orEmpty().filter { it.missing }.map { it.id }.toSet()

/** What the rows of the list share. */
private class FileList(val picked: Set<Long>?, val manage: Boolean, val wanted: List<String>, val gone: Set<Long>, val toggle: (List<MediaFile>) -> Unit, val menu: (List<MediaFile>) -> List<MenuItem>, val fileMenu: (MediaFile) -> List<MenuItem>) {
    /** What is beside the title of a menu. */
    fun tools(files: List<MediaFile>) = listOf(MenuItem(w.select, "select") { toggle(files) })
}

/**
 * The files of a title on its page, in the folders that they are in. What you can do with a file or a folder is in its
 * menu. A long press selects it, and then [FilesBar] moves or deletes what you select together. [found] is what seer sees
 * on the disk, once that is known.
 */
@Composable
fun TitleFiles(media: Media, files: List<MediaFile>, found: ManagedFiles?, wanted: List<String>, canFind: Boolean, manage: Boolean, picked: Set<Long>?, onPick: (Set<Long>) -> Unit, onDelete: (List<MediaFile>) -> Unit) {
    val app = LocalApp.current
    val shared = remember(files) { fileTree(files) }
    val tree = remember(shared) { shared.asRows() }
    val alone = tree !== shared // the one folder has the menu
    val gone = found.gone
    fun toggle(list: List<MediaFile>) { val own = list.map { it.id }.toSet(); val now = picked.orEmpty(); onPick(if (now.containsAll(own)) now - own else now + own) }
    fun menu(list: List<MediaFile>) = listOfNotNull(
        if (list.none { it.id in gone }) MenuItem(w.moveMenu, "out") { app.moveFiles(media, files, list) } else null,
        MenuItem(w.deleteMenu, "trash", danger = true) { onDelete(list) },
    )
    fun fileMenu(f: MediaFile): List<MenuItem> {
        if (f.id in gone) return menu(listOf(f))
        return app.subtitleItems(listOf(f), wanted, canFind) + listOf(
            MenuItem(Strings.Common.details, "info") { app.fileDetails(f.id, fileTitle(media.title, f.episodes)) },
        ) + menu(listOf(f))
    }
    val list = FileList(picked, manage, wanted, gone, ::toggle, ::menu, ::fileMenu)

    Row(Modifier.fillMaxWidth().lineTop(colours.edge, 2.dp).heightIn(min = Size.c3), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        if (!alone) PickBox(list, files, tree.path)
        Icon("folder", 16.dp, color = colours.muted)
        Small(tree.path, Modifier.weight(1f))
        if (manage && picked == null && !alone) MenuBtn(Strings.Common.moreFor(tree.path.substringAfterLast('/').ifEmpty { tree.path }), menu(files), small = true, tools = list.tools(files))
    }
    tree.folders.forEachIndexed { i, d -> key(d.path) { TopFolder(list, d, i == 0) } }
    tree.here.forEach { key(it.id) { FileLine(list, it, false) } }
    val unknown = found?.unknown.orEmpty()
    if (unknown.isNotEmpty()) {
        val some = unknown.take(6).joinToString(", ") { episodeCode(it.season, it.episode) }
        Small(w.unknown(if (unknown.size > 6) "$some ${Strings.Subtitles.andMore(unknown.size - 6)}" else some), Modifier.padding(top = 14.dp))
    }
}

@Composable
private fun PickBox(list: FileList, files: List<MediaFile>, name: String) {
    val picked = list.picked ?: return
    val n = files.count { it.id in picked }
    val label = "${w.select} $name"
    Box(Modifier.padding(end = 6.dp).tap(role = Role.Checkbox, label = label) { list.toggle(files) }.semantics { contentDescription = label }) { CheckMark(n == files.size, n > 0) }
}

/** A folder at the top looks as a season does. [first] is right under the path. */
@Composable
private fun TopFolder(list: FileList, d: FileFolder, first: Boolean) {
    var open by rememberSaveable { mutableStateOf(false) }
    SectionRow(open, d.name, summary(d.files), { open = !open }, if (list.manage) ({ list.toggle(d.files) }) else null, thin = first, start = if (list.picked == null) null else ({ PickBox(list, d.files, d.name) })) {
        if (list.manage && list.picked == null) MenuBtn(Strings.Common.moreFor(d.name), list.menu(d.files), small = true, tools = list.tools(d.files))
    }
    if (open) Column(Modifier.padding(bottom = 14.dp)) {
        d.folders.forEach { key(it.path) { Folder(list, it, false) } }
        d.here.forEach { key(it.id) { FileLine(list, it, false) } }
    }
}

/** [first] is the first in the folder above, which has no line over it. */
@Composable
private fun Folder(list: FileList, d: FileFolder, first: Boolean) {
    var open by rememberSaveable { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().then(if (first) Modifier else Modifier.lineTop(colours.line))) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            PickBox(list, d.files, d.name)
            Row(
                Modifier.weight(1f).heightIn(min = Size.c3).tap(onLong = if (list.manage) ({ list.toggle(d.files) }) else null) { open = !open }
                    .semantics { stateDescription = if (open) "open" else "closed" },
                Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
            ) {
                Icon(if (open) "open" else "right", 16.dp)
                Icon("folder", 20.dp)
                Txt(d.name, Modifier.weight(1f), weight = FontWeight.SemiBold)
                Small(summary(d.files), lines = 1)
            }
            if (list.manage && list.picked == null) MenuBtn(Strings.Common.moreFor(d.name), list.menu(d.files), small = true, tools = list.tools(d.files))
        }
        if (open) Column(Modifier.padding(start = 7.dp, bottom = 10.dp).lineStart(colours.line, 2.dp).padding(start = 20.dp)) {
            d.folders.forEachIndexed { i, x -> key(x.path) { Folder(list, x, i == 0) } }
            d.here.forEachIndexed { i, f -> key(f.id) { FileLine(list, f, i == 0 && d.folders.isEmpty()) } }
        }
    }
}

/** A file and which of your languages it has subtitles in. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FileLine(list: FileList, f: MediaFile, first: Boolean) {
    val checked = list.wanted.any { !f.subtitles[it].isNullOrEmpty() }
    val pick = { list.toggle(listOf(f)) }
    val touch = if (!list.manage) Modifier else if (list.picked != null) Modifier.tap(role = Role.Checkbox, onTap = pick) else Modifier.tap(role = null, onLong = pick) {}
    Row(Modifier.fillMaxWidth().then(if (first) Modifier else Modifier.lineTop(colours.line)).then(touch).heightIn(min = 62.dp).padding(vertical = 8.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        PickBox(list, listOf(f), f.shortName)
        Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
            PathText(f.name)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Small(if (f.id in list.gone) w.goneFromDisk else bytes(f.size))
                if (checked) list.wanted.forEach { l ->
                    if (f.has(l)) Small(l.uppercase(), weight = FontWeight.SemiBold)
                    else Small(Strings.Title.subtitleMissing(l.uppercase()), color = colours.bad, weight = FontWeight.SemiBold)
                } else if (list.wanted.isNotEmpty()) Small(Strings.Title.notChecked)
            }
        }
        if (list.manage && list.picked == null) MenuBtn(Strings.Common.moreFor(f.shortName), list.fileMenu(f), small = true, tools = list.tools(listOf(f)))
    }
}

/** How much is selected, and what can be done with it, as [BulkBar] of the library. */
@Composable
fun FilesBar(chosen: List<MediaFile>, total: Int, gone: Boolean, onAll: () -> Unit, onNone: () -> Unit, onStop: () -> Unit, onMove: () -> Unit, onDelete: () -> Unit) {
    val c = colours
    Ink(c.sideText) {
        Row(
            Modifier.underToasts().fillMaxWidth().padding(horizontal = Size.page, vertical = 8.dp).clip(rounded).background(c.side).frame(c.sideLine, 1.dp).padding(horizontal = 8.dp, vertical = 6.dp),
            Arrangement.spacedBy(2.dp), Alignment.CenterVertically,
        ) {
            IconBtn("x", w.stopSelecting, kind = Kind.PLAIN, size = 20.dp, onTap = onStop)
            Strong(if (chosen.isEmpty()) w.nothingChosen else summary(chosen), Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite }, lines = 1)
            if (chosen.size < total) WordBtn("all", Strings.Common.all, w.selectAll, onTap = onAll) else WordBtn("select", Strings.Common.none, w.selectNone, onTap = onNone)
            WordBtn("out", w.move, enabled = chosen.isNotEmpty() && !gone, onTap = onMove)
            WordBtn("trash", Strings.Common.delete, enabled = chosen.isNotEmpty(), onTap = onDelete)
        }
    }
}
