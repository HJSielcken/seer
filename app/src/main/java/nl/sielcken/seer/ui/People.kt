package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.escaped
import nl.sielcken.seer.core.model.NotifyInfo
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.PermissionInfo
import nl.sielcken.seer.core.model.Session
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Tone
import nl.sielcken.seer.core.model.User
import nl.sielcken.seer.core.model.UserFilter

private val words = Strings.Users

fun textList(texts: List<String>) = JsonArray(texts.map { JsonPrimitive(it) })
private fun flip(list: List<String>, key: String) = if (key in list) list - key else list + key

// ------------------------------------------------------------ parts of both forms

@Composable
private fun UserHead(u: User) {
    val local = u.id == "local"
    val kind = (if (local) words.fallback else words.account) + (if (u.jellyfinAdmin && !local) words.administrator else "") +
        (if (u.gone) words.goneLower else if (u.disabled) words.disabledLower else "")
    PageHead(u.name, kind + "\n" + if (u.lastSeen == null) words.never else words.lastSeen(LocalApp.current.format.ago(u.lastSeen)), bottom = 20.dp)
}

@Composable
private fun Options(options: List<Triple<String, String, String>>, checked: (String) -> Boolean, enabled: (String) -> Boolean = { true }, onFlip: (String) -> Unit) =
    Column(Modifier.padding(vertical = 10.dp)) {
        options.forEach { (key, label, hint) -> CheckRow(label, checked(key), hint = hint.ifEmpty { null }, enabled = enabled(key), line = true) { onFlip(key) } }
    }

/** What of [now] is written to the server as the notifications of somebody. */
private fun JsonObjectBuilder.preferences(now: User) {
    put("email", now.email)
    put("notifyEvents", textList(now.notifyEvents))
    put("notifyAll", now.notifyAll)
}

@Composable
private fun Notifications(u: User, me: Boolean, onChange: (User) -> Unit) = Panel(Modifier.padding(vertical = 18.dp)) {
    val n = Strings.Notify
    SectionTitle(n.title, Modifier.padding(bottom = 14.dp))
    Labelled(n.email, hint = n.emailHint) {
        Field(u.email, { onChange(u.copy(email = it)) }, placeholder = n.emailExample, keyboard = KeyboardType.Email, onPanel = true, label = n.email)
    }
    Options(NotifyInfo.of(u).map { Triple(it.key, it.label, it.hint) }, { it in u.notifyEvents }) { onChange(u.copy(notifyEvents = flip(u.notifyEvents, it))) }
    val all = !me || listOf(Permission.REQUESTS, Permission.DOWNLOADS).any { u.can(it) }
    if (all) SwitchRow(if (me) n.alsoMine else n.alsoTheirs, u.notifyAll) { onChange(u.copy(notifyAll = it)) }
}

/** Shows up at the bottom while there is something to save. */
@Composable
fun SaveBar(busy: Boolean, onUndo: () -> Unit, onSave: () -> Unit) {
    val c = colours
    Ink(c.sideText) {
        Row(
            Modifier.underToasts().fillMaxWidth().padding(horizontal = Size.page, vertical = 12.dp).clip(rounded).background(c.side).frame(c.sideLine, 1.dp)
                .padding(horizontal = 14.dp, vertical = 12.dp),
            Arrangement.spacedBy(10.dp, Alignment.End), Alignment.CenterVertically,
        ) {
            BtnBox(enabled = !busy, onTap = onUndo) { Txt(Strings.Common.undo, weight = FontWeight.SemiBold) }
            Btn(if (busy) Strings.Common.saving else Strings.Common.save, kind = Kind.PRIMARY, enabled = !busy, onTap = onSave)
        }
    }
}

/** A page with a form: what is changed is kept in a draft until it is saved. */
@Composable
private fun <T : Any> Form(draft: T?, busy: Boolean, onUndo: () -> Unit, onSave: () -> Unit, content: @Composable () -> Unit) = Box(Modifier.fillMaxSize()) {
    PageList { item { Column(Modifier.padding(bottom = 60.dp)) { content() } } }
    if (draft != null) Box(Modifier.align(Alignment.BottomCenter)) { SaveBar(busy, onUndo, onSave) }
}

// ------------------------------------------------------------ my settings

@Composable
fun ProfilePage() {
    val app = LocalApp.current
    val page = fetch<Session>("/auth/me", fresh = true)
    var draft by remember { mutableStateOf<User?>(null) }
    var busy by remember { mutableStateOf(false) }
    val u = draft ?: page.data?.user
    Form(draft, busy, { draft = null }, {
        app.launch {
            busy = true
            try {
                app.client.patch("/me", buildJsonObject { preferences(u!!) })
                page.reload()
                draft = null
                app.refreshSession()
                app.toast(Strings.Common.settingsSaved)
            } finally { busy = false }
        }
    }) {
        page.error?.takeIf { u == null }?.let { ErrorBox(it) }
        if (u == null) { if (page.waiting) SkeletonRows(5) } else {
            UserHead(u)
            Notifications(u, me = true) { draft = it }
            HiddenPanel()
            if (page.data?.loginRequired == true) Panel(Modifier.padding(bottom = 18.dp)) {
                SectionTitle(Strings.SignIn.signInBrowser, Modifier.padding(bottom = 14.dp))
                Txt(Strings.SignIn.signInBrowserHint, Modifier.padding(bottom = 12.dp))
                Btn(Strings.SignIn.scan, icon = "screen") { app.scan() }
            }
            Small(Strings.System.appVersion(app.platform.version))
            UpdateLine()
        }
    }
}

// ------------------------------------------------------------ users

@Composable
fun UsersPage() {
    val app = LocalApp.current
    val users = fetchList<User>("/users", 60_000)
    var show by rememberSaveable { mutableStateOf(UserFilter.EVERYONE) }
    var busy by remember { mutableStateOf(false) }
    val all = users.data
    val list = all.orEmpty().filter(show.fits)
    PageList {
        item { PageHead(Page.USERS.label) }
        item {
            Chips(UserFilter.entries.map { it to it.label }, show, counts = if (all == null) emptyMap() else UserFilter.entries.associateWith { f -> all.count(f.fits) }) { show = it }
            Flow(Modifier.padding(top = 14.dp, bottom = 22.dp)) {
                Btn(if (busy) words.importing else words.import, icon = "refresh", enabled = !busy) {
                    app.launch { busy = true; try { app.importUsers() } finally { busy = false } }
                }
                if (app.can(Permission.SETTINGS)) Btn(words.newUsers) { app.go("/settings/users") }
            }
        }
        users.error?.let { item { ErrorBox(it) } }
        if (users.waiting) item { SkeletonRows(6) }
        if (all != null && list.isEmpty()) item { Txt(words.nobody, color = colours.muted) }
        items(list, { it.id }) { u -> UserRow(u, u === list.first()) { app.go("/users/${escaped(u.id)}") } }
    }
}

suspend fun App.importUsers() {
    val n = client.post("/users/import").jsonObject["users"]?.jsonPrimitive?.int ?: 0
    toast(Strings.Users.imported(n))
}

@Composable
private fun UserRow(u: User, first: Boolean, onTap: () -> Unit) = Row(
    Modifier.fillMaxWidth().then(if (first) Modifier.lineTop(colours.edge, 2.dp) else Modifier).lineBottom(colours.line).tap(onTap = onTap).padding(vertical = 12.dp),
    Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
) {
    Box(Modifier.size(44.dp).clip(rounded).background(colours.solid), Alignment.Center) { Head(u.name.take(1).ifEmpty { "?" }.uppercase(), weight = FontWeight.ExtraBold, color = colours.onSolid) }
    Column(Modifier.weight(1f)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Strong(u.name, Modifier.weight(1f, false), lines = 1)
            if (u.gone) Tag(words.gone, tone = Tone.BAD, small = true)
            else if (u.disabled) Tag(words.disabled, tone = Tone.BAD, small = true)
        }
        Small(PermissionInfo.summary(u) + if (u.email.isEmpty()) "" else " · ${u.email}")
    }
    Small(if (u.lastSeen == null) words.neverLower else LocalApp.current.format.ago(u.lastSeen))
    Icon("right")
}

@Composable
fun UserPage(id: String) {
    val app = LocalApp.current
    val path = "/users/$id"
    val page = fetch<User>(path, fresh = true)
    var draft by remember { mutableStateOf<User?>(null) }
    var busy by remember { mutableStateOf(false) }
    val saved = page.data
    val u = draft ?: saved
    Form(draft, busy, { draft = null }, {
        app.launch {
            busy = true
            try {
                app.client.patch(path, buildJsonObject {
                    if (u!!.permissions != saved?.permissions) put("permissions", textList(u.permissions))
                    if (u.copy(permissions = saved?.permissions.orEmpty()) != saved) { preferences(u); put("hasPrefs", true) }
                })
                page.reload()
                draft = null
                app.toast(Strings.Common.settingsSaved)
            } finally { busy = false }
        }
    }) {
        IconBtn("left", Strings.Common.backTo(Page.USERS.label), Modifier.padding(bottom = 18.dp), size = 20.dp) { app.back() }
        page.error?.takeIf { u == null }?.let { ErrorBox(it) }
        if (u == null || saved == null) { if (page.waiting) SkeletonRows(5); return@Form }
        UserHead(saved)
        // Without admin you can't change admins or yourself, nor give what you don't have.
        val locked = !app.user.admin && (saved.admin || saved.id == app.user.id)
        val admin = saved.jellyfinAdmin || Permission.ADMIN in u.permissions
        Panel {
            SectionTitle(words.permissions, Modifier.padding(bottom = 14.dp))
            if (saved.jellyfinAdmin) Small(words.alwaysAdmin)
            Options(
                PermissionInfo.entries.map { Triple(it.key, it.label, it.hint) },
                { if (it == Permission.ADMIN) admin else admin || it in u.permissions },
                { !((saved.jellyfinAdmin && it == Permission.ADMIN) || (it != Permission.ADMIN && admin) || locked || !app.can(it)) },
            ) { draft = u.copy(permissions = flip(u.permissions, it)) }
        }
        Notifications(u, me = false) { draft = it }
        if (saved.id != app.user.id) Panel {
            SectionTitle(words.remove, Modifier.padding(bottom = 14.dp))
            Txt(if (saved.gone) words.removeGone else words.removeText, Modifier.padding(bottom = 12.dp))
            Btn(words.removeGo, kind = Kind.DANGER, icon = "trash") {
                app.launch {
                    if (app.ask(words.removeSure(saved.name), words.requestsStay, Choice(Strings.Common.remove, true, Kind.DELETE)) == true) {
                        app.client.delete(path)
                        app.back()
                    }
                }
            }
        }
    }
}
