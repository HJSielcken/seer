package nl.sielcken.seer.core.model

import java.text.Normalizer

internal actual fun apart(text: String): String = Normalizer.normalize(text, Normalizer.Form.NFD)
