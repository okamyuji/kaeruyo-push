package work.okamyuji.kaeruyo

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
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

    // FCMが通知を自分で出すのはアプリが裏にいるときだけなので、開いている間はここで出す。
    // 参加や脱退の知らせのこともあるので、一覧も読み直す
    override fun onMessageReceived(message: RemoteMessage) {
        val n = message.notification ?: return
        if (Kaeruyo.credentials != null) Kaeruyo.refresh()
        ensureChannel(this)
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val notification = Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(n.title)
            .setContentText(n.body)
            .setContentIntent(open)
            .setAutoCancel(true)
            .build()
        getSystemService(NotificationManager::class.java).notify(System.currentTimeMillis().toInt(), notification)
    }
}
