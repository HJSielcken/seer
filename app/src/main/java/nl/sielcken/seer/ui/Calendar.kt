package nl.sielcken.seer.ui

//imports
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.datetime.DateTimeUnit
import kotlinx.datetime.LocalDate
import kotlinx.datetime.isoDayNumber
import kotlinx.datetime.minus
import kotlinx.datetime.plus
import nl.sielcken.seer.core.model.CalendarEntry
import nl.sielcken.seer.core.model.Entries
import nl.sielcken.seer.core.model.Page
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.core.model.by
import nl.sielcken.seer.core.model.byDay
import nl.sielcken.seer.core.model.heading
import nl.sielcken.seer.core.model.items
import nl.sielcken.seer.core.model.label
import nl.sielcken.seer.core.model.line
import nl.sielcken.seer.core.model.text


private val w = Strings.Calendar

/** Four weeks, day by day. It moves by one. */
@Composable
fun CalendarPage(route: String) {
    val app = LocalApp.current
    val format = app.format
    val today = format.today()
    fun monday() = today.minus(today.dayOfWeek.isoDayNumber - 1, DateTimeUnit.DAY)
    var from by rememberSaveable { mutableStateOf(runCatching { LocalDate.parse(param(route, "from")) }.getOrNull()?.toString().orEmpty()) }
    val start = if (from.isEmpty()) monday() else LocalDate.parse(from)
    val days = remember(start) { List(28) { start.plus(it, DateTimeUnit.DAY) } }
    val entries = fetch<Entries>("/calendar?from=$start&to=${days.last()}", 60_000, keep = true)
    val byDay = remember(entries.data) { entries.data?.entries.orEmpty().groupBy { it.date } }
    PageList {
        item {
            PageHead(Page.CALENDAR.label, bottom = 12.dp)
            Row(Modifier.padding(bottom = 12.dp), Arrangement.spacedBy(8.dp)) {
                BtnBox(label = w.previousWeek, onTap = { from = "${start.minus(7, DateTimeUnit.DAY)}" }) { Icon("left", 16.dp); Txt(w.week, weight = FontWeight.SemiBold) }
                Btn(w.today) { from = "" }
                BtnBox(label = w.nextWeek, onTap = { from = "${start.plus(7, DateTimeUnit.DAY)}" }) { Txt(w.week, weight = FontWeight.SemiBold); Icon("right", 16.dp) }
            }
            Txt(w.range(format.dayMonth(start), format.dayMonth(days.last())), Modifier.padding(bottom = 18.dp))
            Flow(Modifier.padding(bottom = 14.dp), 18.dp, 6.dp) {
                Legend(w.ready) { Modifier.background(colours.yellow) }
                Legend(w.wanted) { Modifier.background(colours.muted) }
                Legend(w.off) { Modifier.frame(colours.line, 1.5.dp) }
            }
            entries.error?.let { ErrorBox(it) }
            if (entries.waiting) SkeletonRows(5)
        }
        if (entries.data != null) items(days.filter { it == today || "$it" in byDay }, { "$it" }) { day -> CalendarDay(day, today, byDay["$day"].orEmpty()) }
    }
}

@Composable
private fun Legend(text: String, mark: @Composable () -> Modifier) = Row(horizontalArrangement = Arrangement.spacedBy(7.dp), verticalAlignment = Alignment.CenterVertically) {
    Box(Modifier.size(14.dp, 18.dp).clip(RoundedCornerShape(2.dp)).then(mark()))
    Small(text)
}

@Composable
private fun CalendarDay(day: LocalDate, today: LocalDate, entries: List<CalendarEntry>) {
    val app = LocalApp.current
    val c = colours
    val now = day == today
    Column(
        Modifier.fillMaxWidth().padding(bottom = 18.dp).lineTop(if (day < today) c.line else c.edge, if (now) 6.dp else 2.dp).padding(top = if (now) 8.dp else 7.dp),
        Arrangement.spacedBy(6.dp),
    ) {
        val ink = if (day < today) c.muted else c.text
        Row(Modifier.semantics(mergeDescendants = true) { heading() }, Arrangement.spacedBy(6.dp), Alignment.Bottom) {
            Head("${app.format.shortWeekday(day)} ${day.day}", size = Size.h4, color = ink)
            Small(app.format.month(day).take(3))
        }
        entries.forEach { e ->
            val off = !e.hasFile && !e.monitored
            Row(
                Modifier.fillMaxWidth().clip(rounded).then(if (off) Modifier.frame(c.line, 1.dp) else Modifier.background(c.card))
                    .lineStart(if (e.hasFile) c.yellow else if (e.monitored) c.muted else c.line, 5.dp).tap { app.go("/media/${e.mediaId}") }.padding(start = 12.dp, top = 7.dp, end = 7.dp, bottom = 7.dp),
                Arrangement.spacedBy(8.dp),
            ) {
                Thumb(e.posterPath, width = 28.dp)
                Column(Modifier.weight(1f)) {
                    Strong(e.title, size = Size.t2, leading = 1.25f)
                    Txt(e.label, Modifier.padding(top = 2.dp), Size.t1, color = c.muted, leading = 1.25f)
                }
            }
        }
        if (entries.isEmpty()) Small(w.nothing)
    }
}
