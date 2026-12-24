package nl.sielcken.seer.core.model

private val names: dynamic = js("new Intl.DisplayNames('en', { type: 'language' })")

actual fun languageName(code: String): String = try { names.of(code) as String } catch (e: Throwable) { code.uppercase() }
