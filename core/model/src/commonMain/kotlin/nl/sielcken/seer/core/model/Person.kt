package nl.sielcken.seer.core.model

import kotlinx.serialization.Serializable

private val w = Strings.Person

/** `/api/tmdb/person/{id}`: an actor or director, with the movies and series they made. */
@Serializable
data class Person(
    val id: Long = 0,
    val name: String = "",
    val biography: String = "",
    val birthday: String = "",
    val deathday: String = "",
    val birthplace: String = "",
    val profilePath: String = "",
    val knownFor: String = "",
    val age: Int = 0,
    val links: PersonLinks = PersonLinks(),
    val work: List<Work> = emptyList(),
) {
    val job get() = when (knownFor) { "Acting" -> w.actor; "Directing" -> w.director; else -> knownFor }

    /** When and where they were born, and when they died: the name of each with what it is. */
    fun facts(format: Format): List<Pair<String, String>> {
        fun withAge(date: String) = if (age > 0) w.withAge(format.day(date), age) else format.day(date)
        return listOf(
            w.born to if (birthday.isEmpty() || deathday.isNotEmpty()) format.day(birthday) else withAge(birthday),
            w.died to if (deathday.isEmpty()) "" else withAge(deathday),
            w.birthplace to birthplace,
        ).filter { it.second.isNotEmpty() }
    }
}

@Serializable
data class PersonLinks(val tmdb: String = "", val imdb: String = "")

/** The titles somebody acts in or directs. What they are known for comes first. */
@Serializable
data class Work(val role: String = ACTING, val titles: List<Found> = emptyList()) {
    val label get() = if (role == DIRECTING) w.directed else w.actedIn
}

const val ACTING = "acting"
const val DIRECTING = "directing"

/** The address of somebody's page, with what they did to show first. */
fun personRoute(id: Long, role: String) = "/person/$id?show=$role"
