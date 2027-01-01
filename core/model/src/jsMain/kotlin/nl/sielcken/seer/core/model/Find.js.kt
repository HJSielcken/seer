package nl.sielcken.seer.core.model

internal actual fun apart(text: String): String = text.asDynamic().normalize("NFD") as String
