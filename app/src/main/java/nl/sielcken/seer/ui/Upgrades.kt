package nl.sielcken.seer.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.encodeToJsonElement
import nl.sielcken.seer.core.model.ChangeUpgrades
import nl.sielcken.seer.core.model.MOVIE
import nl.sielcken.seer.core.model.SERIES
import nl.sielcken.seer.core.model.SeerJson
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.Upgradable
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.yearText

private val w = Strings.Upgrades

/** Which titles in the library seer may replace the files of when it finds a better version. It is saved by itself. */
@Composable
fun UpgradesSetting() {
    val app = LocalApp.current
    val list = fetchList<Upgradable>("/upgrades").data
    val hint = if (list == null) null else if (list.isEmpty()) w.nothing else w.count(list.count { it.on }, list.size)
    Labelled(w.title, hint = hint) { Btn(w.choose) { app.chooseUpgrades() } }
}

fun App.chooseUpgrades() = show { sheet -> Choose(sheet) }

@Composable
private fun Choose(sheet: Sheet) {
    val app = LocalApp.current
    val answer = fetchList<Upgradable>("/upgrades", fresh = true)
    val list = answer.data.orEmpty()
    var picked by remember { mutableStateOf<Set<Long>?>(null) }
    val ids = picked ?: list.filter { it.on }.map { it.id }.toSet()
    fun toggle(some: List<Upgradable>) { val own = some.map { it.id }.toSet(); picked = if (ids.containsAll(own)) ids - own else ids + own }
    val change = ChangeUpgrades(list.filter { it.id in ids && !it.on }.map { it.id }, list.filter { it.id !in ids && it.on }.map { it.id })
    fun save() = app.launch {
        sheet.busy = true
        try {
            app.client.put("/upgrades", SeerJson.encodeToJsonElement(change))
            app.toast(w.saved)
            sheet.close()
        } finally { sheet.busy = false }
    }
    SheetFrame(
        sheet, w.title, w.about,
        foot = if (list.isEmpty()) null else ({
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Strong(w.count(ids.size, list.size), Modifier.weight(1f), size = Size.t2)
                Btn(if (sheet.busy) Strings.Common.saving else Strings.Common.save, kind = Kind.PRIMARY, enabled = !sheet.busy && change != ChangeUpgrades()) { save() }
            }
        }),
    ) {
        answer.error?.let { ErrorBox(it) }
        if (answer.waiting) Spinner(Modifier.align(Alignment.CenterHorizontally))
        if (answer.data == null) return@SheetFrame
        listOf(MOVIE to Strings.Types.movies, SERIES to Strings.Types.series).forEach { (type, label) ->
            val some = list.filter { it.type == type }
            if (some.isEmpty()) return@forEach
            val n = some.count { it.id in ids }
            CheckRow(label, n == some.size, Modifier.lineTop(colours.edge, 2.dp), partly = n in 1..<some.size, end = { Small(w.count(n, some.size), lines = 1) }) { toggle(some) }
            some.forEach { u -> TitleRow(u, u.id in ids) { toggle(listOf(u)) } }
        }
        Small(if (list.isEmpty()) w.nothing else w.listed, Modifier.padding(top = 14.dp))
    }
}

@Composable
private fun TitleRow(u: Upgradable, on: Boolean, onTap: () -> Unit) = Row(
    Modifier.fillMaxWidth().lineTop(colours.line).tap(role = Role.Checkbox, onTap = onTap).semantics { toggleableState = ToggleableState(on) }.padding(vertical = 10.dp),
    Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
) {
    CheckMark(on)
    Thumb(u.posterPath)
    Column(Modifier.weight(1f)) {
        Txt(buildAnnotatedString {
            withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(u.title) }
            withStyle(SpanStyle(colours.muted)) { append(" ${yearText(u.year)}") }
        })
        Small(u.line)
    }
}
