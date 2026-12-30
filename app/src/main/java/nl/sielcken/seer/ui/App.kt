package nl.sielcken.seer.ui

import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.KSerializer
import kotlinx.serialization.serializer
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.client.HttpTransport
import nl.sielcken.seer.core.client.Lists
import nl.sielcken.seer.core.client.PairingLink
import nl.sielcken.seer.core.client.SeerClient
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.client.approveBrowser
import nl.sielcken.seer.core.client.browserOffer
import nl.sielcken.seer.core.client.redeem
import nl.sielcken.seer.core.model.Format
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Session
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.ThemeChoice
import nl.sielcken.seer.core.model.User

/** What the app shows as a whole. */
enum class Stage { ADDRESS, LOADING, OFFLINE, SIGN_IN, IN }

/** A page that is open: its address is the one of the web app, such as /media/12. */
class Entry(val route: String) {
    val key = "page-${count++}"

    /** Where the rows of this page that scroll sideways are, by name, for as long as you can come back to it. */
    internal val rows = mutableMapOf<String, LazyListState>()

    /** The page of a title or a person: it belongs to the page you found it on. */
    val isTitle get() = listOf("/media/", "/tmdb/", "/person/").any { route.startsWith(it) }

    private companion object { var count = 0 }
}

/** Something over the page. While it is [busy] it can't be closed by the person. */
@Stable
class Sheet internal constructor(internal val app: App, internal val dark: Boolean, internal val onClosed: () -> Unit, internal val content: @Composable (Sheet) -> Unit) {
    var busy by mutableStateOf(false)
    internal var open by mutableStateOf(true)
    internal var pulled by mutableFloatStateOf(0f)

    /** It slides out first; then it is gone. */
    fun close() { open = false }
}

class Toast(val text: String, val bad: Boolean) { internal val key = Any() }

class Choice<T>(val label: String, val value: T, val kind: Kind = Kind.EDGE)

/** The page something is on. A sheet is on none. */
val LocalEntry = staticCompositionLocalOf<Entry?> { null }

val LocalApp = staticCompositionLocalOf<App> { error("No app") }

/** Everything the pages share: the server, who is signed in, the open pages and what is over them. */
@Stable
class App(val platform: Platform, val scope: CoroutineScope, val format: Format = Format()) {
    val casting = OwnCasting(this)
    val playing = PlayingNews(this)
    val player = ChosenPlayer(this)
    val ahead = Ahead(this)
    val mover = Mover(this)
    val streams = Streams(this)

    var stage by mutableStateOf(Stage.LOADING)
        private set
    var session by mutableStateOf(Session())
        private set
    var client by mutableStateOf(SeerClient("", Nowhere))
        private set
    var theme by mutableStateOf(ThemeChoice.entries.find { it.key == platform.read(THEME) } ?: ThemeChoice.SYSTEM)
        private set

    val pages = mutableStateListOf(Entry(Page.WEEK.path))
    val sheets = mutableStateListOf<Sheet>()
    val toasts = mutableStateListOf<Toast>()

    /** What was asked of downloads and isn't on the screen yet, by their id: "Pausing…". */
    val doing = mutableStateMapOf<Long, String>()

    /** How much of the bottom of the page a bar takes, such as the one that saves. Toasts stay above it. */
    internal var barHeight by mutableIntStateOf(0)

    /** Counts the taps on Search, which put the cursor in its field. */
    var searchTaps by mutableStateOf(0)

    val user: User get() = session.user ?: User()
    fun can(permission: String?) = user.can(permission)

    // ------------------------------------------------------------ the server

    fun start() {
        playing.start()
        val server = platform.read(SERVER)
        if (server == null) stage = Stage.ADDRESS else { use(server); scope.launch { load() } }
    }

    private fun use(server: String) {
        ahead.forget()
        client = SeerClient(server, platform.transport(server)).also { c ->
            c.onUnauthorized = { if (c === client && stage == Stage.IN) signedOut() }
        }
    }

    /** Keeps the address typed when there is a seer; otherwise says what is wrong. */
    suspend fun connect(typed: String): String? {
        val server = SeerClient.address(typed)
        val found = try { SeerClient.isSeer(server, platform.transport(server)) } catch (e: Unreachable) { false }
        if (!found) return Strings.SignIn.notSeer
        platform.write(SERVER, server)
        use(server)
        load()
        return null
    }

    fun otherAddress() {
        platform.write(SERVER, null)
        platform.reportTo(null)
        player.choose(null)
        stage = Stage.ADDRESS
    }

    /**
     * Asks the server who is signed in. Loading takes the page that asked for it (the address, signing in) off the
     * screen, which cancels what that page was doing: so this runs in the app's own scope, or it would never end.
     */
    suspend fun load() = scope.launch {
        if (stage != Stage.IN) stage = Stage.LOADING
        try {
            val now = client.session()
            session = now
            platform.reportTo(now.sentryDsn)
            if (now.user == null) signedOut() else stage = Stage.IN
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (isMistake(e)) platform.report(e)
            if (stage != Stage.IN) stage = Stage.OFFLINE
        }
    }.join()

    /** Permissions can change while the app is open. */
    suspend fun refreshSession() { if (stage == Stage.IN) load() }

    suspend fun signOut() {
        attempt { client.signOut() }
        signedOut()
    }

    private fun signedOut() {
        client.forget()
        ahead.forget()
        playing.signedOut()
        session = session.copy(user = null)
        pages.clear()
        pages += Entry(Page.WEEK.path)
        sheets.clear()
        stage = Stage.SIGN_IN
    }

    fun use(choice: ThemeChoice) {
        theme = choice
        platform.write(THEME, choice.key.takeIf { choice != ThemeChoice.SYSTEM })
    }

    // ------------------------------------------------------------ QR codes

    fun scan() = platform.scan(
        { text ->
            val link = PairingLink.parse(text)
            if (link == null) toast(Strings.SignIn.notOurs, true) else open(link)
        },
        { toast(Strings.SignIn.noScanner(it), true) },
    )

    /** A QR code always asks first: any page on the web can open such a link. */
    fun open(link: PairingLink) = scope.launch {
        if (stage == Stage.LOADING) withTimeoutOrNull(10_000) { while (stage == Stage.LOADING) delay(100) }
        when (link) {
            is PairingLink.Pair -> when {
                stage == Stage.IN -> toast(Strings.SignIn.already)
                ask(Strings.SignIn.serverSure, Strings.SignIn.serverSureText(link.server), Choice(Strings.SignIn.submit, true, Kind.PRIMARY)) == true -> {
                    val problem = connect(link.server)
                    if (problem != null) toast(problem, true)
                    else if (stage != Stage.IN && attempt { client.redeem(link.code) }) load()
                }
            }
            is PairingLink.Approve -> when {
                stage != Stage.IN -> toast(Strings.SignIn.firstSignIn, true)
                !link.server.equals(client.base, true) -> toast(Strings.SignIn.otherServer(link.server), true)
                else -> attempt {
                    val from = client.browserOffer(link.id)
                    val about = listOf(Strings.SignIn.browserSureText(user.name), if (from.ip.isEmpty()) "" else Strings.SignIn.browserFrom(from.ip), from.userAgent)
                    if (ask(Strings.SignIn.browserSure, about.filter { it.isNotEmpty() }.joinToString("\n\n"), Choice(Strings.SignIn.submit, true, Kind.PRIMARY)) == true) {
                        client.approveBrowser(link.id)
                        toast(Strings.SignIn.browserDone)
                    }
                }
            }
        }
    }

    // ------------------------------------------------------------ pages

    val page: Entry get() = pages.last()

    /** The page a title was opened from, for the tab that is lit. */
    val root: String get() = pages.lastOrNull { !it.isTitle }?.route ?: Page.SEARCH.path

    fun go(route: String) {
        val fixed = if (route.startsWith("#")) route.drop(1) else route
        if (Page.entries.any { it.path == fixed }) {
            if (fixed == Page.SEARCH.path) searchTaps++
            if (fixed == page.route) return
            // A page of the menu starts over: Back goes to Home and then leaves the app.
            while (pages.size > 1) pages.removeAt(pages.lastIndex)
            if (fixed != Page.WEEK.path) pages += Entry(fixed)
            else if (page.route != fixed) pages[0] = Entry(fixed)
        } else if (fixed != page.route) pages += Entry(fixed)
    }

    fun back() { if (pages.size > 1) pages.removeAt(pages.lastIndex) }

    /** Goes to a page in place of this one: the next episode doesn't lead back to the one before. */
    fun replace(route: String) { pages.removeAt(pages.lastIndex); pages += Entry(route) }

    // ------------------------------------------------------------ over the page

    fun show(dark: Boolean = false, onClosed: () -> Unit = {}, content: @Composable (Sheet) -> Unit) {
        sheets += Sheet(this, dark, onClosed, content)
    }

    /** Asks a question. The first choice is the main one; null means it was dismissed. */
    suspend fun <T : Any> ask(title: String, text: String? = null, vararg choices: Choice<T>): T? {
        val answer = CompletableDeferred<T?>()
        show(onClosed = { answer.complete(null) }) { sheet ->
            SheetFrame(sheet, title) {
                if (!text.isNullOrEmpty()) Txt(text)
                SheetActions {
                    Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN) { sheet.close() }
                    choices.reversed().forEach { c -> Btn(c.label, Modifier.weight(1f), c.kind) { answer.complete(c.value); sheet.close() } }
                }
            }
        }
        return answer.await()
    }

    /** Asks a question with a switch in it, which starts off. Whether that was on, or null when it was dismissed. */
    suspend fun askWith(title: String, text: String?, toggle: String, go: String, kind: Kind, hint: String? = null): Boolean? {
        val answer = CompletableDeferred<Boolean?>()
        show(onClosed = { answer.complete(null) }) { sheet ->
            var on by remember { mutableStateOf(false) }
            SheetFrame(sheet, title) {
                if (!text.isNullOrEmpty()) Txt(text)
                SwitchRow(toggle, on, hint = hint) { on = it }
                SheetActions {
                    Btn(Strings.Common.cancel, Modifier.weight(1f), Kind.PLAIN) { sheet.close() }
                    Btn(go, Modifier.weight(1f), kind) { answer.complete(on); sheet.close() }
                }
            }
        }
        return answer.await()
    }

    fun toast(text: String, bad: Boolean = false) {
        val t = Toast(text, bad)
        toasts += t
        scope.launch { delay(if (bad) 9000 else 4000); toasts -= t }
    }

    /** Runs [work], and says what went wrong. Returns whether it worked. */
    suspend fun attempt(work: suspend () -> Unit): Boolean = try {
        work()
        true
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        if (isMistake(e)) platform.report(e)
        toast(problem(e), true)
        false
    }

    /** Starts [work] that goes on when the page closes. */
    fun launch(work: suspend () -> Unit) { scope.launch { attempt(work) } }

    private companion object {
        const val SERVER = "server"
        const val THEME = "theme"
        val Nowhere = object : HttpTransport {
            override suspend fun send(method: String, url: String, body: String?) = throw Unreachable()
            override suspend fun stream(url: String, onLine: suspend (String) -> Unit) = throw Unreachable()
        }
    }
}

/** Whether [e] is a mistake in the app, and not the server or the network saying no. */
private fun isMistake(e: Throwable) = e !is ApiError && e !is Unreachable

/** What went wrong, for the person. */
fun problem(e: Throwable): String = when (e) {
    is ApiError -> e.message.orEmpty()
    is Unreachable -> Strings.App.cannotReach
    else -> e.message ?: Strings.App.cannotReach
}

// ------------------------------------------------------------ asking the server

/** An answer of the server as a page shows it: [data] stays while a newer one can't be had. */
@Stable
class Fetched<T : Any>(start: T?, private val onMistake: (Throwable) -> Unit = {}, private val load: suspend () -> T?) {
    var data by mutableStateOf(start)
        private set
    var error by mutableStateOf<String?>(null)
        private set

    val waiting get() = data == null && error == null

    suspend fun reload() {
        try {
            data = load()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (isMistake(e)) onMistake(e)
            error = problem(e)
        }
    }
}

/**
 * Loads [path], again after every change on the server from here, on coming back to the app, and [every] so many ms.
 *
 * - [keep] shows the previous answer while another path loads (filters, weeks)
 * - [fresh] never starts from an earlier answer, and only loads again when asked (forms, live searches)
 */
@Composable
fun <T : Any> fetch(path: String?, serializer: KSerializer<out T?>, every: Long = 0, keep: Boolean = false, fresh: Boolean = false): Fetched<T> {
    val app = LocalApp.current
    val client = app.client
    val last = remember(client) { arrayOfNulls<Any>(1) }
    val box = remember(client, path) {
        @Suppress("UNCHECKED_CAST")
        val before = last[0].takeIf { keep && path != null } as T?
        Fetched((if (fresh || path == null) null else client.kept<T>(path)) ?: before, app.platform::report) {
            client.get(path!!, serializer).also { if (!fresh) client.keep(path, it) }
        }
    }
    SideEffect { last[0] = box.data }
    val visible by app.platform.visible
    if (path != null) LaunchedEffect(box, visible, every, fresh) {
        if (!visible || (fresh && box.data != null)) return@LaunchedEffect
        while (true) {
            val seen = client.changes.value
            box.reload()
            if (fresh) return@LaunchedEffect
            if (every > 0) withTimeoutOrNull(every) { client.changes.first { it != seen } } else client.changes.first { it != seen }
        }
    }
    return box
}

@Composable
inline fun <reified T : Any> fetch(path: String?, every: Long = 0, keep: Boolean = false, fresh: Boolean = false): Fetched<T> =
    fetch(path, remember { serializer<T>() }, every, keep, fresh)

/** As [fetch], where the server may say null because there is nothing. That leaves [Fetched.data] null, without an error. */
@Composable
inline fun <reified T : Any> fetchOrNull(path: String?, every: Long = 0): Fetched<T> =
    fetch(path, remember { serializer<T?>() }, every)

@Composable
inline fun <reified T : Any> fetchList(path: String?, every: Long = 0, keep: Boolean = false): Fetched<List<T>> =
    fetch(path, remember { Lists(serializer<T>()) }, every, keep)
