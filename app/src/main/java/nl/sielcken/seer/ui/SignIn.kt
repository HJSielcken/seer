package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import nl.sielcken.seer.core.client.JellyfinCode
import nl.sielcken.seer.core.client.Unreachable
import nl.sielcken.seer.core.client.collectJellyfinCode
import nl.sielcken.seer.core.client.hasJellyfinCode
import nl.sielcken.seer.core.client.jellyfinCode
import nl.sielcken.seer.core.model.Strings

private val words = Strings.SignIn

/** The box every page before the app itself is in. */
@Composable
private fun Front(content: @Composable ColumnScope.() -> Unit) = Ink(colours.text) {
    Column(
        Modifier.fillMaxSize().systemBarsPadding().imePadding().verticalScroll(rememberScrollState()).padding(20.dp),
        Arrangement.Center, Alignment.CenterHorizontally,
    ) {
        Column(Modifier.widthIn(max = 380.dp).fillMaxWidth().clip(rounded).background(colours.ground).padding(30.dp), Arrangement.spacedBy(16.dp)) {
            Txt(Strings.App.name, Modifier.semantics { heading() }, Size.h1, FontWeight.ExtraBold, leading = 1f, family = LocalFonts.current.head)
            content()
        }
    }
}

/** The first start: which server. */
@Composable
fun AddressPage() {
    val app = LocalApp.current
    var address by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val go = {
        if (address.isNotBlank() && !busy) scope.launch {
            busy = true
            error = app.connect(address)
            busy = false
        }
    }
    Front {
        Labelled(words.address) {
            Field(address, { address = it }, placeholder = words.addressHint, keyboard = KeyboardType.Uri, action = ImeAction.Go, onAction = { go() }, label = words.address)
        }
        error?.let { ErrorBox(it) }
        Btn(if (busy) words.connecting else words.connect, Modifier.fillMaxWidth(), Kind.PRIMARY, enabled = address.isNotBlank() && !busy) { go() }
        OrScan()
    }
}

@Composable
private fun OrScan() = Column(Modifier.fillMaxWidth().lineTop(colours.line).padding(top = 14.dp), Arrangement.spacedBy(12.dp)) {
    val app = LocalApp.current
    Btn(words.scan, Modifier.fillMaxWidth(), small = true) { app.scan() }
    Small(words.scanHint)
}

@Composable
fun OfflinePage() {
    val app = LocalApp.current
    Front {
        Txt(Strings.App.cannotReach)
        Btn(Strings.App.tryAgain, Modifier.fillMaxWidth(), Kind.PRIMARY) { app.launch { app.load() } }
        LinkBtn(words.otherAddress) { app.otherAddress() }
    }
}

@Composable
fun SignInPage() {
    val app = LocalApp.current
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val submit = {
        if (name.isNotEmpty() && !busy) scope.launch {
            busy = true
            error = null
            try {
                app.client.signIn(name, password)
                app.load()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = problem(e)
            }
            busy = false
        }
    }
    Front {
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Txt(if (app.session.jellyfin) words.withJellyfin else words.title)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Small(app.client.base.substringAfter("://"), Modifier.weight(1f, false), lines = 1)
                LinkBtn(words.otherAddress, size = Size.t2) { app.otherAddress() }
            }
        }
        Labelled(words.user) { Field(name, { name = it }, action = ImeAction.Next, label = words.user, fill = ContentType.Username) }
        Labelled(words.password, hint = if (app.client.base.startsWith("http://", true)) words.plain else null) {
            Field(password, { password = it }, secret = true, action = ImeAction.Go, onAction = { submit() }, label = words.password, fill = ContentType.Password)
        }
        error?.let { ErrorBox(it) }
        Btn(if (busy) words.busy else words.submit, Modifier.fillMaxWidth(), Kind.PRIMARY, enabled = name.isNotEmpty() && !busy) { submit() }
        OtherWays()
    }
}

/** Scan a QR code of a browser that is signed in, or show a code to enter in Jellyfin and wait until that is done. */
@Composable
private fun OtherWays() {
    val app = LocalApp.current
    var quick by remember { mutableStateOf(false) }
    var asked by remember { mutableIntStateOf(0) } // counts the codes asked for
    var code by remember { mutableStateOf<JellyfinCode?>(null) }
    var gone by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(app.client) {
        if (app.session.jellyfin) quick = try { app.client.hasJellyfinCode() } catch (e: Unreachable) { false }
    }
    LaunchedEffect(asked) {
        if (asked == 0) return@LaunchedEffect
        code = null
        gone = false
        error = null
        try {
            val shown = app.client.jellyfinCode()
            code = shown
            while (true) {
                delay(2000)
                val state = try { app.client.collectJellyfinCode(shown.id) } catch (e: Unreachable) { delay(2000); continue }
                if (state == "gone") { gone = true; break }
                if (state == "approved") { app.load(); break }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            code = null
            error = problem(e)
        }
    }
    Column(Modifier.fillMaxWidth().lineTop(colours.line).padding(top = 14.dp), Arrangement.spacedBy(12.dp)) {
        Small(words.orWithout)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Btn(words.scan, Modifier.weight(1f), small = true, padding = 8.dp) { app.scan() }
            if (quick) Btn(words.withCode, Modifier.weight(1f), if (asked > 0) Kind.SOLID else Kind.EDGE, small = true, padding = 8.dp) { asked++ }
        }
        val shown = code
        when {
            error != null -> ErrorBox(error!!)
            asked == 0 -> Small(words.scanHint)
            gone -> {
                Txt(words.codeGone)
                LinkBtn(words.newCode) { asked++ }
            }
            shown == null -> Spinner()
            else -> {
                Txt(shown.code, size = Size.h1, weight = FontWeight.ExtraBold, leading = 1f, family = LocalFonts.current.head, spacing = .08.em)
                Small(words.codeHint, color = colours.text)
            }
        }
    }
}
