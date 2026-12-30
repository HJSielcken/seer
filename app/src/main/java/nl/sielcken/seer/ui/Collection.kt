package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.map
import kotlinx.datetime.plus
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import nl.sielcken.seer.core.client.ApiError
import nl.sielcken.seer.core.model.Count
import nl.sielcken.seer.core.model.Found
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.Monitor
import nl.sielcken.seer.core.model.MovieCollection
import nl.sielcken.seer.core.model.Permission
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.icon
import nl.sielcken.seer.core.model.kind
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.missing
import nl.sielcken.seer.core.model.on
import nl.sielcken.seer.core.model.yearText

private val w = Strings.Collection

/** The collection a movie belongs to: what you have, what is missing, and following it. Most movies have none. */
@Composable
fun CollectionPart(movieId: Long) {
    val app = LocalApp.current
    val c = fetchOrNull<MovieCollection>("/collections/of/$movieId", 60_000).data ?: return
    if (c.parts.isEmpty()) return
    val missing = c.parts.filter { !it.requested && it.status in setOf("", "unmonitored") }
    val followed = c.followedBy.isNotEmpty()
    fun follow() = app.launch {
        if (followed) {
            if (app.ask(w.stopSure(c.name), null, Choice(w.stop, true, Kind.PRIMARY)) != true) return@launch
            app.client.delete("/collections/${c.id}/follow")
            app.toast(w.stopped(c.name))
        } else {
            if (app.ask(w.followSure(c.name), w.followText, Choice(w.follow, true, Kind.PRIMARY)) != true) return@launch
            val added = app.client.put("/collections/${c.id}/follow").jsonObject["added"]?.jsonPrimitive?.intOrNull ?: 0
            app.toast(if (added > 0) w.followingAdded(Count.movies(added)) else w.following)
        }
    }
    Column(Modifier.padding(top = 40.dp, bottom = 14.dp), Arrangement.spacedBy(10.dp)) {
        Column {
            SectionTitle(c.name)
            Txt(w.have(c.parts.count { it.status == "available" }, Count.movies(c.parts.size)) + if (followed) w.followedBy(c.followedBy) else "", Modifier.padding(top = 4.dp), color = colours.muted)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (app.can(Permission.REQUEST) && missing.isNotEmpty()) Btn(w.requestMissing, kind = Kind.PRIMARY, icon = "plus") { app.requestParts(c.name, missing) }
            if (app.can(Permission.LIBRARY)) Btn(if (followed) w.stop else w.follow) { follow() }
        }
    }
    Scroller("collection", c.parts) { p -> HitCard(if (p.requested && p.status == "unmonitored") p.copy(status = "wanted") else p) }
}

private fun App.requestParts(name: String, parts: List<Found>) = show { sheet ->
    val today = format.today().toString()
    fun isOut(p: Found) = p.releaseDate.isNotEmpty() && p.releaseDate <= today
    var picked by remember { mutableStateOf(parts.filter(::isOut).map { it.tmdbId }) }
    fun request() = launch {
        sheet.busy = true
        val left = parts.filter { it.tmdbId in picked }.toMutableList()
        val n = left.size
        try {
            // One by one: each is a normal request, and the weekly limit can stop it halfway.
            while (left.isNotEmpty()) {
                client.post("/requests", buildJsonObject { put("type", MOVIE); put("tmdbId", left[0].tmdbId); put("seasons", numberList(emptyList())) })
                left.removeAt(0)
            }
            toast(Monitor.requested(user))
            sheet.close()
        } catch (e: ApiError) {
            if (left.size < n) toast(w.partly(n - left.size, Count.movies(n)))
            picked = left.map { it.tmdbId }
            throw e
        } finally { sheet.busy = false }
    }
    SheetFrame(
        sheet, w.requestTitle, name,
        foot = {
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(16.dp), Alignment.CenterVertically) {
                Strong(if (picked.isEmpty()) Strings.Files.nothingChosen else Count.movies(picked.size), Modifier.weight(1f))
                Btn(if (sheet.busy) Strings.Common.working else Strings.Title.request, kind = Kind.PRIMARY, enabled = !sheet.busy && picked.isNotEmpty()) { request() }
            }
        },
    ) {
        parts.forEach { p ->
            val on = p.tmdbId in picked
            Row(
                Modifier.fillMaxWidth().lineTop(colours.line).tap(role = Role.Checkbox) { picked = if (on) picked - p.tmdbId else picked + p.tmdbId }.padding(vertical = 10.dp),
                Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
            ) {
                CheckMark(on)
                Thumb(p.posterPath)
                Column(Modifier.weight(1f)) {
                    Strong(p.title)
                    Small(if (p.releaseDate.isEmpty()) Strings.Title.noDate else if (isOut(p)) yearText(p.year) else w.outOn(format.day(p.releaseDate)))
                }
            }
        }
    }
}
