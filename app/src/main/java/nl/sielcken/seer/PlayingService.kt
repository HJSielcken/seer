package nl.sielcken.seer

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Looper
import androidx.annotation.OptIn
import androidx.core.app.NotificationManagerCompat
import androidx.media3.common.C
import androidx.media3.common.DeviceInfo
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.Player
import androidx.media3.common.SimpleBasePlayer
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.CommandButton
import androidx.media3.session.DefaultMediaNotificationProvider
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import androidx.media3.session.SessionCommand
import androidx.media3.session.SessionResult
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import kotlin.math.roundToInt
import nl.sielcken.seer.core.model.Strings
import nl.sielcken.seer.ui.NowPlaying
import nl.sielcken.seer.ui.PlayingControls
import nl.sielcken.seer.ui.PlayingTV

private const val NEXT = "nl.sielcken.seer.NEXT"
private const val STOP = "nl.sielcken.seer.STOP"

/** Has [MainActivity] open the remote of the TV. */
const val OPEN_REMOTE = "nl.sielcken.seer.REMOTE"

/**
 * The media notification, which is also on the lock screen: for the video on this phone and for a TV alike. Android asks no
 * permission for one that belongs to a media session.
 */
@OptIn(UnstableApi::class)
class PlayingNotification(private val context: Context) {
    val player = ShownPlayer()
    internal var service: PlayingService? = null

    fun show(now: NowPlaying?, controls: PlayingControls?) {
        player.show(now, controls)
        val running = service
        if (running != null) running.refresh()
        // Android only lets an app that is on the screen start this, which is where playing starts.
        else if (now != null) runCatching { context.startService(Intent(context, PlayingService::class.java)) }
    }
}

/** Exists while something plays. It also keeps the app going behind other apps, for the sound or to steer the TV. */
@OptIn(UnstableApi::class)
class PlayingService : MediaSessionService() {
    private val shown get() = (application as SeerApplication).platform.playing
    private var session: MediaSession? = null
    private var buttons: Pair<Boolean, String?>? = null

    override fun onCreate() {
        super.onCreate()
        setMediaNotificationProvider(DefaultMediaNotificationProvider(this).apply { setSmallIcon(R.drawable.ic_notification) })
        shown.service = this
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        refresh()
        super.onStartCommand(intent, flags, startId)
        return START_NOT_STICKY
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo) = session

    /** Follows what [ShownPlayer] has now. */
    fun refresh() {
        val now = shown.player.now
        if (now == null) {
            shown.service = null // the next video starts another
            close()
            stopSelf()
            return
        }
        val kind = (now.tv != null) to now.next
        val old = session
        if (old == null) {
            session = MediaSession.Builder(this, shown.player).setCallback(Commands()).setSessionActivity(opens(now)).setMediaButtonPreferences(buttonsOf(now)).build().also(::addSession)
        } else if (kind != buttons) {
            old.setSessionActivity(opens(now))
            old.setMediaButtonPreferences(buttonsOf(now))
        }
        buttons = kind
    }

    private fun close() {
        session?.let { removeSession(it); it.release() }
        session = null
        // After a long pause the notification is no longer the service's, and would stay.
        stopForeground(STOP_FOREGROUND_REMOVE)
        NotificationManagerCompat.from(this).cancel(DefaultMediaNotificationProvider.DEFAULT_NOTIFICATION_ID)
    }

    override fun onDestroy() {
        if (shown.service === this) shown.service = null
        close()
        super.onDestroy()
    }

    /** What a tap on the notification opens: the app as it was, with the remote when it is about a TV. */
    private fun opens(now: NowPlaying): PendingIntent {
        val intent = Intent(this, MainActivity::class.java)
        if (now.tv != null) intent.action = OPEN_REMOTE
        return PendingIntent.getActivity(this, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    private fun buttonsOf(now: NowPlaying): List<CommandButton> {
        fun button(icon: Int, name: String, slot: Int) = CommandButton.Builder(icon).setDisplayName(name).setSlots(slot)
        return listOfNotNull(
            button(CommandButton.ICON_SKIP_BACK_10, Strings.Play.back10, CommandButton.SLOT_BACK).setPlayerCommand(Player.COMMAND_SEEK_BACK).build(),
            button(CommandButton.ICON_SKIP_FORWARD_30, Strings.Play.on30, CommandButton.SLOT_FORWARD).setPlayerCommand(Player.COMMAND_SEEK_FORWARD).build(),
            now.next?.let { button(CommandButton.ICON_NEXT, Strings.Play.next(it), CommandButton.SLOT_OVERFLOW).setSessionCommand(SessionCommand(NEXT, Bundle.EMPTY)).build() },
            if (now.tv == null) null else button(CommandButton.ICON_STOP, Strings.Play.stop, CommandButton.SLOT_OVERFLOW).setSessionCommand(SessionCommand(STOP, Bundle.EMPTY)).build(),
        )
    }

    /** The buttons that Android itself doesn't have. */
    private inner class Commands : MediaSession.Callback {
        override fun onConnectAsync(session: MediaSession, controller: MediaSession.ControllerInfo): ListenableFuture<MediaSession.ConnectionResult> {
            val commands = MediaSession.ConnectionResult.DEFAULT_SESSION_COMMANDS.buildUpon().add(SessionCommand(NEXT, Bundle.EMPTY)).add(SessionCommand(STOP, Bundle.EMPTY)).build()
            return Futures.immediateFuture(MediaSession.ConnectionResult.AcceptedResultBuilder(session, controller).setAvailableSessionCommands(commands).build())
        }

        override fun onCustomCommand(session: MediaSession, controller: MediaSession.ControllerInfo, customCommand: SessionCommand, args: Bundle): ListenableFuture<SessionResult> {
            when (customCommand.customAction) { NEXT -> shown.player.controls?.next(); STOP -> shown.player.controls?.stop() }
            return Futures.immediateFuture(SessionResult(SessionResult.RESULT_SUCCESS))
        }
    }
}

/** Plays nothing itself: it has the shape Android wants of what plays, and passes the buttons on. */
@OptIn(UnstableApi::class)
class ShownPlayer : SimpleBasePlayer(Looper.getMainLooper()) {
    var now: NowPlaying? = null
        private set
    var controls: PlayingControls? = null
        private set
    private var position: PositionSupplier = PositionSupplier.ZERO

    fun show(now: NowPlaying?, controls: PlayingControls?) {
        this.controls = controls
        use(now)
        invalidateState()
    }

    private fun use(to: NowPlaying?) {
        now = to
        val at = ((to?.position ?: 0.0) * 1000).toLong()
        position = if (to?.playing == true && !to.loading) PositionSupplier.getExtrapolating(at, 1f) else PositionSupplier.getConstant(at)
    }

    /** Shows at once what a button does; the player or the TV then says how it really is. */
    private fun soon(to: NowPlaying): ListenableFuture<*> { use(to); return Futures.immediateVoidFuture() }
    private fun moved(now: NowPlaying) = now.copy(position = position.get() / 1000.0)

    override fun getState(): State {
        val now = now ?: return State.Builder().build()
        val about = MediaMetadata.Builder().setTitle(now.title).setArtist(now.about).setArtworkUri(now.picture?.let(Uri::parse)).setMediaType(MediaMetadata.MEDIA_TYPE_VIDEO).build()
        val item = MediaItemData.Builder("${now.title} ${now.about}").setMediaItem(MediaItem.Builder().setMediaMetadata(about).build())
            .setDurationUs(if (now.duration > 0) (now.duration * 1_000_000).toLong() else C.TIME_UNSET).setIsSeekable(true).build()
        val commands = Player.Commands.Builder().addAll(
            Player.COMMAND_PLAY_PAUSE, Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM, Player.COMMAND_SEEK_BACK, Player.COMMAND_SEEK_FORWARD, Player.COMMAND_GET_CURRENT_MEDIA_ITEM, Player.COMMAND_GET_TIMELINE, Player.COMMAND_GET_METADATA,
        )
        val state = State.Builder().setPlaylist(listOf(item)).setPlaybackState(if (now.loading) Player.STATE_BUFFERING else Player.STATE_READY)
            .setPlayWhenReady(now.playing, Player.PLAY_WHEN_READY_CHANGE_REASON_USER_REQUEST).setContentPositionMs(position)
            .setSeekBackIncrementMs(10_000).setSeekForwardIncrementMs(30_000)
        now.tv?.let { tv ->
            commands.add(Player.COMMAND_GET_DEVICE_VOLUME)
            // With a TV the phone's volume buttons are for the TV.
            if (tv.volume != null) commands.addAll(Player.COMMAND_SET_DEVICE_VOLUME_WITH_FLAGS, Player.COMMAND_ADJUST_DEVICE_VOLUME_WITH_FLAGS)
            state.setDeviceInfo(DeviceInfo.Builder(DeviceInfo.PLAYBACK_TYPE_REMOTE).setMaxVolume(STEPS).build()).setDeviceVolume(tv.steps)
        }
        return state.setAvailableCommands(commands.build()).build()
    }

    private val PlayingTV.steps get() = ((volume ?: 0.0) * STEPS).roundToInt().coerceIn(0, STEPS)

    override fun handleSetPlayWhenReady(playWhenReady: Boolean): ListenableFuture<*> {
        controls?.play(playWhenReady)
        return now?.let { soon(moved(it).copy(playing = playWhenReady)) } ?: Futures.immediateVoidFuture()
    }

    override fun handleSeek(mediaItemIndex: Int, positionMs: Long, seekCommand: Int): ListenableFuture<*> {
        val to = if (positionMs == C.TIME_UNSET) 0.0 else positionMs / 1000.0
        controls?.seek(to)
        return now?.let { soon(it.copy(position = to)) } ?: Futures.immediateVoidFuture()
    }

    override fun handleSetDeviceVolume(deviceVolume: Int, flags: Int): ListenableFuture<*> {
        val now = now ?: return Futures.immediateVoidFuture()
        val level = deviceVolume.coerceIn(0, STEPS) / STEPS.toDouble()
        controls?.volume(level)
        return soon(moved(now).copy(tv = now.tv?.copy(volume = level)))
    }

    override fun handleIncreaseDeviceVolume(flags: Int) = handleSetDeviceVolume((now?.tv?.steps ?: 0) + 1, flags)
    override fun handleDecreaseDeviceVolume(flags: Int) = handleSetDeviceVolume((now?.tv?.steps ?: 0) - 1, flags)

    private companion object { const val STEPS = 20 }
}
