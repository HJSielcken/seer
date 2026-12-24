package nl.sielcken.seer.core.model

import java.util.Locale

actual fun languageName(code: String): String =
    Locale.forLanguageTag(code).getDisplayName(Locale.ENGLISH).ifEmpty { code.uppercase() }
