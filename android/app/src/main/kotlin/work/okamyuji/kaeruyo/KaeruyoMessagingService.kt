package work.okamyuji.kaeruyo

import android.app.Notification
import android.app.NotificationManager
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

class KaeruyoMessagingService : FirebaseMessagingService() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    // FCM rotates tokens; registering the new one keeps this device reachable and reuses the same SNS endpoint flow.
    override fun onNewToken(token: String) {
        scope.launch { Kaeruyo.register(applicationContext, token) }
    }

    // FCM shows notification messages itself only while the app is in the background.
    override fun onMessageReceived(message: RemoteMessage) {
        val n = message.notification ?: return
        ensureChannel(this)
        val notification = Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.ic_dialog_info)
            .setContentTitle(n.title)
            .setContentText(n.body)
            .setAutoCancel(true)
            .build()
        getSystemService(NotificationManager::class.java).notify(System.currentTimeMillis().toInt(), notification)
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }
}
