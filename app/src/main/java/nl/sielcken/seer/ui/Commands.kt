package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.SettingsSection
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.ThemeChoice
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.key
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.match

private val w = Strings.Commands

/** Something to do from the list of commands, found by its [label] and its [words]. */
class Command(val group: String, val label: String, val icon: String, val words: String = "", val run: suspend () -> Unit)

suspend fun App.importLibrary() { client.post("/jellyfin/sync"); toast(w.importStarted) }

/** The same as the commands of the web app, in the same order; a new one goes in both (web/src/commands.js). */
private fun App.commands(): List<Command> = buildList {
    val d = Strings.Downloads
    fun open(label: String, icon: String, words: String, path: String) = add(Command(w.goTo, label, icon, words) { go(path) })
    fun act(label: String, icon: String, words: String = "", run: suspend () -> Unit) = add(Command(w.doIt, label, icon, words, run))
    suspend fun all(action: String, done: (String) -> String, failed: (Int, String) -> String) {
        val list = client.runningDownloads()
        val lost = client.eachDownload(list, action)
        if (list.isEmpty()) toast(d.noPaused) else if (lost > 0) toast(failed(lost, Count.downloads(list.size)), true) else toast(done(Count.downloads(list.size)))
    }
    Page.of(user).forEach { open(it.label, it.icon, it.words, it.path) }
    if (session.loginRequired) open(Strings.Pages.profile, "user", "profile email notifications ${user.name}", "/profile")
    open(Strings.Hidden.title, "hide", "blocklist hide unhide show again", "/profile/hidden")
    if (can(Permission.DOWNLOADS)) open(Strings.Pages.blocked, "x", "blocklist unblock", "/downloads/blocked")
    if (can(Permission.CAST)) act(Strings.Play.choosePlayer, "cast", "cast chromecast tv connect player") { choosePlayer() }
    if (can(Permission.DOWNLOADS)) {
        act(w.pauseAll, "pause") { all("pause", d::pausedN, d::notPaused) }
        act(w.resumeAll, "play") { all("resume", d::resumedN, d::notResumed) }
    }
    if (can(Permission.SETTINGS)) {
        act(w.importLibrary, "refresh", "sync scan") { importLibrary() }
        act(w.testIndexers, "system") { toast(w.testing); client.post("/indexers/test"); toast(w.tested) }
    }
    if (can(Permission.USERS)) act(w.importUsers, "users") { importUsers() }
    listOf(
        Triple(ThemeChoice.LIGHT, w.light, "colour appearance mode"), Triple(ThemeChoice.DARK, w.dark, "colour appearance mode night"), Triple(ThemeChoice.SYSTEM, w.system, "auto colour appearance mode"),
    ).forEach { (choice, label, words) -> add(Command(w.look, label, choice.icon, words) { use(choice) }) }
    if (can(Permission.SETTINGS)) SettingsSection.entries.forEach { s -> add(Command(w.settings, s.label, "settings", "settings ${s.terms.joinToString(" ")}") { go("/settings/${s.key}") }) }
    if (session.loginRequired) add(Command(w.account, Strings.Pages.signOut, "out", "log out logout") { askSignOut() })
}

suspend fun App.askSignOut() { if (ask(Strings.SignIn.sure, null, Choice(Strings.Pages.signOut, true, Kind.PRIMARY)) == true) signOut() }

/** Everything the app can do, in a list to search. */
fun App.showCommands() = show { sheet ->
    var words by remember { mutableStateOf("") }
    val all = remember { commands() }
    val q = words.trim()
    val list = if (q.isEmpty()) all else all.map { match(q, it.label, it.words) to it }.filter { it.first > 0 }.sortedByDescending { it.first }.map { it.second }
    fun run(c: Command) { sheet.close(); launch { c.run() } }
    SheetFrame(sheet, Strings.Pages.commands, bar = { SearchField(words, w.find, icon = "terminal", onAction = { list.firstOrNull()?.let(::run) }) { words = it } }, fill = true, scroll = false) {
        LazyColumn(Modifier.fillMaxSize()) {
            if (list.isEmpty()) item { Txt(w.nothing, Modifier.padding(vertical = 12.dp), color = colours.muted) }
            itemsIndexed(list) { i, c ->
                if (q.isEmpty() && c.group != list.getOrNull(i - 1)?.group) Txt(c.group, Modifier.padding(top = if (i == 0) 0.dp else 14.dp, bottom = 4.dp), Size.t2, FontWeight.SemiBold, colours.muted)
                Row(Modifier.fillMaxWidth().heightIn(min = Size.c3).clip(rounded).tap { run(c) }, Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                    Icon(c.icon)
                    Strong(c.label, Modifier.weight(1f))
                    if (q.isNotEmpty()) Small(c.group)
                }
            }
        }
    }
}
