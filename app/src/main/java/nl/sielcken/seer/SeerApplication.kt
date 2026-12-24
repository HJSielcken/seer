package nl.sielcken.seer

import android.app.Application
import coil3.ImageLoader
import coil3.SingletonImageLoader
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.crossfade
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import nl.sielcken.seer.ui.App
import okhttp3.OkHttpClient

/** Holds what outlives the screen: the state of the app and its connection. */
class SeerApplication : Application(), SingletonImageLoader.Factory {
    private val http by lazy {
        OkHttpClient.Builder().connectTimeout(15, TimeUnit.SECONDS).readTimeout(60, TimeUnit.SECONDS).build()
    }
    val platform by lazy { AndroidPlatform(this, http) }
    val app by lazy { App(platform, CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)).also { it.start() } }

    override fun onCreate() {
        super.onCreate()
        CrashReports.start(this)
    }

    // Pictures never go with the session cookie: this client has none.
    override fun newImageLoader(context: coil3.PlatformContext): ImageLoader =
        ImageLoader.Builder(context).components { add(OkHttpNetworkFetcherFactory(callFactory = { http })) }.crossfade(true).build()
}
