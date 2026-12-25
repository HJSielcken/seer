package nl.sielcken.seer

import android.content.Context
import androidx.core.content.edit
import androidx.core.content.pm.PackageInfoCompat
import io.sentry.Breadcrumb
import io.sentry.Sentry
import io.sentry.SentryEvent
import io.sentry.android.core.SentryAndroid
import nl.sielcken.seer.core.model.Scrub

/**
 * Reports errors of the app to Sentry, when the server it is used with has an address for it (SEER_SENTRY_DSN). The
 * address is kept, so a crash while the app starts is reported too.
 *
 * Only errors, and nothing about who it was; [Scrub] takes secrets out of the text.
 */
object CrashReports {
    private const val DSN = "sentry dsn"
    private var now: String? = null

    private fun kept(context: Context) = context.getSharedPreferences("seer", Context.MODE_PRIVATE)

    fun start(context: Context) = use(context, kept(context).getString(DSN, null))

    fun sendTo(context: Context, dsn: String?) {
        val wanted = dsn?.ifEmpty { null }
        if (wanted == now) return
        kept(context).edit { if (wanted == null) remove(DSN) else putString(DSN, wanted) }
        use(context, wanted)
    }

    fun report(e: Throwable) { Sentry.captureException(e) }

    private fun use(context: Context, dsn: String?) {
        if (dsn == now) return
        now = dsn
        if (dsn == null) return Sentry.close()
        // An address that is none must not keep the app from starting.
        runCatching {
            SentryAndroid.init(context) { options ->
                options.dsn = dsn
                options.environment = "android"
                options.release = "${BuildConfig.APPLICATION_ID}@${BuildConfig.VERSION_NAME}+${versionCode(context)}"
                // Who it was stays out by itself, as long as nothing of options.dataCollection is set: one
                // choice there turns the rest of it on.
                options.isEnableAutoSessionTracking = false
                options.isAttachScreenshot = false
                options.isAttachViewHierarchy = false
                options.setBeforeSend { event, _ -> clean(event) }
                options.setBeforeBreadcrumb { crumb, _ -> clean(crumb) }
            }
        }
    }

    // CI sets it in the manifest only, so BuildConfig doesn't have it.
    private fun versionCode(context: Context): Long =
        PackageInfoCompat.getLongVersionCode(context.packageManager.getPackageInfo(context.packageName, 0))

    private fun clean(event: SentryEvent): SentryEvent {
        event.user = null
        event.message?.let { m ->
            m.formatted = m.formatted?.let(Scrub::text)
            m.message = m.message?.let(Scrub::text)
        }
        event.exceptions?.forEach { x -> x.value = x.value?.let(Scrub::text) }
        event.breadcrumbs?.forEach(::clean)
        return event
    }

    private fun clean(crumb: Breadcrumb): Breadcrumb {
        crumb.message = crumb.message?.let(Scrub::text)
        crumb.data.entries.forEach { e -> (e.value as? String)?.let { e.setValue(Scrub.text(it)) } }
        return crumb
    }
}
