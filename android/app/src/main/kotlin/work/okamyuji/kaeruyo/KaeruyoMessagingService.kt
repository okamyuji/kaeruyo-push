package work.okamyuji.kaeruyo

import android.app.Notification
import android.app.NotificationManager
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.runBlocking

class KaeruyoMessagingService : FirebaseMessagingService() {
    // FCM rotates tokens; registering the new one keeps this device reachable.
    // This runs on a worker thread and the service stops when it returns, so wait for the registration to finish.
    override fun onNewToken(token: String) {
        Kaeruyo.load(applicationContext)
        runBlocking { Kaeruyo.register(token) }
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
}
