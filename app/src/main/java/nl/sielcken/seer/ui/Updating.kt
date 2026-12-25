package nl.sielcken.seer.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Update

private val w = Strings.Update
private const val SEEN = "updateSeen"

@Composable
private fun update() = fetch<Update>("/update", 3_600_000).data

/** A new version of this app, until it is put away on this phone. */
@Composable
fun UpdateNotice() {
    val app = LocalApp.current
    val update = update() ?: return
    val news = update.news(app.user, app.platform.version) ?: return
    val apk = news.apk ?: return
    var seen by remember { mutableStateOf(app.platform.read(SEEN)) }
    if (seen == news.key) return
    Column(
        Modifier.fillMaxWidth().padding(top = 13.dp, bottom = 26.dp).clip(rounded).background(colours.card).lineStart(colours.blue, 6.dp)
            .padding(start = 20.dp, end = 16.dp, top = 14.dp, bottom = 14.dp),
    ) {
        Strong(news.title)
        Small(news.text, Modifier.padding(top = 2.dp))
        Flow(Modifier.padding(top = 12.dp)) {
            Btn(w.download, kind = Kind.PRIMARY) { app.platform.open(apk) }
            Btn(w.whatsNew) { app.platform.open(update.url) }
            Btn(w.notNow, kind = Kind.PLAIN) { app.platform.write(SEEN, news.key); seen = news.key }
        }
    }
}

/** The same in one line, which stays, and also for who can update the server. */
@Composable
fun UpdateLine() {
    val app = LocalApp.current
    val update = update() ?: return
    val news = update.news(app.user, app.platform.version) ?: return
    Column(Modifier.padding(top = 4.dp), Arrangement.spacedBy(2.dp)) {
        Strong(news.title)
        LinkBtn(if (news.apk != null) w.download else w.whatsNew) { app.platform.open(news.apk ?: update.url) }
    }
}
