package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Download
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Problem
import nl.sielcken.seer.core.model.SeerRequest
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.ThemeChoice
import nl.sielcken.seer.core.model.isLive

/** The whole app: what is on the screen in every stage, with the sheets and toasts over it. */
@Composable
fun Seer(app: App, fonts: Fonts) {
    val dark = when (app.theme) {
        ThemeChoice.SYSTEM -> isSystemInDarkTheme()
        ThemeChoice.LIGHT -> false
        ThemeChoice.DARK -> true
    }
    val palette = if (dark) Palette.Dark else Palette.Light
    CompositionLocalProvider(LocalApp provides app, LocalPalette provides palette, LocalFonts provides fonts, LocalInk provides palette.text) {
        Box(Modifier.fillMaxSize().background(if (app.stage == Stage.IN) palette.ground else palette.side)) {
            when (app.stage) {
                Stage.LOADING -> Box(Modifier.fillMaxSize().background(palette.ground), Alignment.Center) { Spinner() }
                Stage.ADDRESS -> AddressPage()
                Stage.OFFLINE -> OfflinePage()
                Stage.SIGN_IN -> SignInPage()
                Stage.IN -> Pages(app)
            }
            Sheets(app)
            if (!app.toastsLow) Toasts(app, Modifier.align(Alignment.TopCenter).statusBarsPadding())
        }
    }
    val visible by app.platform.visible
    LaunchedEffect(visible) { if (visible) app.refreshSession() }
}

@Composable
private fun Pages(app: App) {
    val typing = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    val saved = rememberSaveableStateHolder()
    val entry = app.page
    app.platform.Back(app.sheets.isEmpty() && app.pages.size > 1) { app.back() }
    // TVs the phone finds itself are asked for while the app is on the screen.
    val visible by app.platform.visible
    val casts = app.can(Permission.CAST)
    LaunchedEffect(visible) { if (visible) app.player.refresh() }
    LaunchedEffect(visible, casts) { app.platform.tvs.look(visible && casts) }
    LaunchedEffect(casts) { if (casts) app.platform.tvs.link.collect { if (it != null) app.casting.resume(it) } }
    // While the app is on the screen, a video can come here from another device.
    val watches = app.can(Permission.WATCH)
    LaunchedEffect(visible, watches, app.client) { if (visible && watches) app.mover.listen() }
    val stream = entry.route.substringBefore('?').removePrefix("/watch/stream/").takeIf { it.length < entry.route.substringBefore('?').length && '/' !in it }
    val watching = if (stream != null) listOf(0L, 0L, 0L) else entry.route.substringBefore('?').split('/').filter { it.isNotEmpty() }.takeIf { it.size == 4 && it[0] == "watch" }?.drop(1)?.map { it.toLongOrNull() ?: 0 }
    if (watching != null && app.can(Permission.WATCH)) {
        key(entry.key) { PlayerPage(watching[0], watching[1].toInt(), watching[2].toInt(), param(entry.route, "at").toDoubleOrNull(), param(entry.route, "move").ifEmpty { null }, stream) }
        return
    }
    Column(Modifier.fillMaxSize().imePadding()) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            saved.SaveableStateProvider(entry.key) { CompositionLocalProvider(LocalEntry provides entry) { Screen(entry.route) } }
            // The page scrolls under the clock and the battery, so those keep a ground of their own.
            Box(Modifier.fillMaxWidth().statusBarGround())
            if (app.toastsLow) Toasts(app, Modifier.align(Alignment.BottomCenter).padding(bottom = with(LocalDensity.current) { app.barHeight.toDp() }))
        }
        if (!typing) { CastBars(); TabBar(app) }
    }
}

/** Whether toasts are above the menu. Over a sheet, which is at the bottom itself, and where there is no menu they are at the top. */
private val App.toastsLow get() = stage == Stage.IN && !page.route.startsWith("/watch/") && sheets.none { it.open }

@Composable
private fun Modifier.statusBarGround(): Modifier =
    heightIn(min = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()).background(colours.ground.copy(alpha = .9f))

/** The page at an address of the web app. */
@Composable
private fun Screen(route: String) {
    val app = LocalApp.current
    val path = route.substringBefore('?')
    val parts = path.split('/').filter { it.isNotEmpty() }
    when {
        path == Page.WEEK.path -> WeekPage()
        path == Page.SEARCH.path -> SearchPage()
        path == "/profile" -> ProfilePage()
        path == "/profile/hidden" -> HiddenPage()
        path == Page.USERS.path && app.can(Permission.USERS) -> UsersPage()
        parts.size == 2 && parts[0] == "users" && app.can(Permission.USERS) -> UserPage(parts[1])
        path == Page.DOWNLOADS.path && app.can(Permission.DOWNLOADS) -> DownloadsPage(route)
        path == "/downloads/blocked" && app.can(Permission.DOWNLOADS) -> BlockedPage()
        path == Page.PROBLEMS.path -> ProblemsPage()
        path == Page.LIBRARY.path -> LibraryPage(route)
        path == Page.FAVORITES.path -> FavoritesPage()
        path == Page.CALENDAR.path -> CalendarPage(route)
        path == Page.REQUESTS.path -> RequestsPage(route)
        path == Page.CLEANUP.path && app.can(Permission.LIBRARY) -> CleanupPage(route)
        path == Page.SYSTEM.path && app.can(Permission.SETTINGS) -> SystemPage(route)
        parts.firstOrNull() == "settings" && app.can(Permission.SETTINGS) -> SettingsPage(route)
        parts.size == 2 && parts[0] == "media" -> TitlePage(parts[1].toLongOrNull(), null, null)
        parts.size == 3 && parts[0] == "tmdb" -> TitlePage(null, parts[1], parts[2].toLongOrNull())
        parts.size == 2 && parts[0] == "person" -> PersonPage(parts[1].toLongOrNull(), param(route, "show"))
        else -> InBrowser(parts.firstOrNull().orEmpty(), route)
    }
}

/** A page's own frame: a list that scrolls, with the margins of the web app on a phone. */
@Composable
fun PageList(state: LazyListState = rememberLazyListState(), top: Dp = 24.dp, gap: Dp = 0.dp, content: LazyListScope.() -> Unit) {
    val under = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    LazyColumn(
        Modifier.fillMaxSize(), state, PaddingValues(start = Size.page, end = Size.page, top = top + if (top > 0.dp) under else 0.dp, bottom = 40.dp),
        verticalArrangement = Arrangement.spacedBy(gap), content = content,
    )
}

// ------------------------------------------------------------ the pages, below

/** How much waits behind a page: the number, and whether it is quiet. */
private class Waiting(val requests: Int, val problems: Int, val downloads: Int) {
    fun of(page: Page) = when (page) {
        Page.REQUESTS -> requests
        Page.PROBLEMS -> problems
        Page.DOWNLOADS -> downloads
        else -> 0
    }
}

private fun lit(route: String, page: Page) =
    if (page == Page.WEEK) route.substringBefore('?') == page.path else route.startsWith(page.path)

@Composable
private fun TabBar(app: App) {
    val c = colours
    val requests = fetchList<SeerRequest>(if (app.can(Permission.REQUESTS)) "/requests?status=pending" else null, 60_000)
    val downloads = fetchList<Download>(if (app.can(Permission.DOWNLOADS)) "/downloads?status=downloading,queued" else null, 5_000)
    val problems = fetchList<Problem>(if (app.can(Permission.LIBRARY)) "/problems?status=open" else null, 60_000)
    val waiting = Waiting(requests.data?.size ?: 0, problems.data?.size ?: 0, downloads.data?.count { it.isLive } ?: 0)
    val route = if (app.page.isTitle) app.root else app.page.route
    val more = Page.more(app.user)
    Row(Modifier.fillMaxWidth().background(c.side).lineTop(c.sideLine).navigationBarsPadding().padding(start = 6.dp, end = 6.dp, top = 6.dp, bottom = 8.dp)) {
        Page.tabs(app.user).forEach { page ->
            Tab(page.icon, page.label, lit(route, page), waiting.of(page), page == Page.DOWNLOADS, Modifier.weight(1f)) { app.go(page.path) }
        }
        Tab("more", Strings.Pages.more, more.any { lit(route, it) } || route.startsWith("/profile"), more.sumOf { waiting.of(it) }, false, Modifier.weight(1f)) {
            app.show(dark = true) { sheet -> MoreSheet(app, sheet, more, waiting, route) }
        }
    }
}

@Composable
private fun Tab(icon: String, label: String, on: Boolean, count: Int, quiet: Boolean, modifier: Modifier, onTap: () -> Unit) {
    val c = colours
    Ink(if (on) c.sideText else c.sideMuted) {
        Box(modifier.heightIn(min = Size.c3).then(if (on) Modifier.lineTop(c.sideText, 3.dp) else Modifier.padding(top = 3.dp)).tap(onTap = onTap).semantics { selected = on }, Alignment.Center) {
            Column(Modifier.padding(bottom = 3.dp), Arrangement.spacedBy(4.dp), Alignment.CenterHorizontally) {
                Icon(icon, 20.dp)
                Txt(label, size = Size.t1, weight = FontWeight.SemiBold, lines = 1)
            }
            CountMark(count, Modifier.align(Alignment.TopCenter).offset(x = 18.dp, y = (-1).dp), quiet, small = true)
        }
    }
}

@Composable
private fun MoreSheet(app: App, sheet: Sheet, pages: List<Page>, waiting: Waiting, route: String) = SheetFrame(sheet, Strings.Pages.more, big = true) {
    val c = colours
    pages.forEach { page -> MoreRow(page.icon, page.label, lit(route, page), waiting.of(page)) { sheet.close(); app.go(page.path) } }
    MoreRow("terminal", Strings.Pages.commands, false, 0) { sheet.close(); app.showCommands() }
    ThemeSwitch(app, Modifier.padding(top = 16.dp))
    PlayerRow(Modifier.padding(top = 8.dp)) { sheet.close() }
    if (app.session.loginRequired) Row(Modifier.padding(top = 8.dp), Arrangement.spacedBy(4.dp)) {
        Box(Modifier.weight(1f)) { MoreRow("user", app.user.name, route.startsWith("/profile"), 0) { sheet.close(); app.go("/profile") } }
        Box(
            Modifier.heightIn(min = Size.c3).widthIn(min = 44.dp).clip(rounded)
                .tap(label = Strings.Pages.signOut) { app.launch { app.askSignOut() } }.semantics { contentDescription = Strings.Pages.signOut },
            Alignment.Center,
        ) { Icon("out", color = c.sideText) }
    }
}

@Composable
private fun MoreRow(icon: String, label: String, on: Boolean, count: Int, onTap: () -> Unit) {
    val c = colours
    Row(
        Modifier.fillMaxWidth().padding(vertical = 1.dp).heightIn(min = Size.c3).clip(rounded)
            .then(if (on) Modifier.background(c.sideHover).lineStart(c.sideText, 4.dp) else Modifier).tap(onTap = onTap).semantics { selected = on }
            .padding(horizontal = 12.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Icon(icon, 20.dp)
        Strong(label, Modifier.weight(1f), lines = 1)
        CountMark(count)
    }
}

@Composable
private fun ThemeSwitch(app: App, modifier: Modifier = Modifier) {
    val c = colours
    Row(modifier.fillMaxWidth().clip(rounded).border(1.dp, c.sideLine, rounded).padding(1.dp)) {
        ThemeChoice.entries.forEach { choice ->
            val on = app.theme == choice
            Box(
                Modifier.weight(1f).heightIn(min = Size.c3).background(if (on) c.sideText else c.side).tap(label = choice.label) { app.use(choice) }
                    .semantics { selected = on; contentDescription = choice.label },
                Alignment.Center,
            ) { Icon(choice.icon, color = if (on) c.side else c.sideMuted) }
        }
    }
}

/** A page the app doesn't have (yet), and the way to it. */
@Composable
private fun InBrowser(name: String, route: String) {
    val app = LocalApp.current
    PageList {
        item { PageHead(Page.entries.find { it.path == "/$name" }?.label ?: Strings.App.name) }
        item { Btn(Strings.Form.openBrowser, icon = "link") { app.platform.open("${app.client.base}/#$route") } }
    }
}
