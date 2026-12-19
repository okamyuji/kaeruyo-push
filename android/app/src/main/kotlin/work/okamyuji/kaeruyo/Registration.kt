package work.okamyuji.kaeruyo

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import work.okamyuji.kaeruyo.core.KaeruyoApi
import work.okamyuji.kaeruyo.core.KaeruyoException
import java.net.HttpURLConnection
import java.net.URL
import java.time.LocalTime
import java.time.format.DateTimeFormatter

const val CHANNEL_ID = "kaeruyo"
private const val PREFS = "kaeruyo"
private const val KEY_ENDPOINT = "endpointArn"

/** 画面と通知サービスが共有する状態。どちらも同じプロセスで動く */
object Kaeruyo {
    var status by mutableStateOf("通知の許可を確認しています")
    var endpointArn by mutableStateOf<String?>(null)
        private set
    var sending by mutableStateOf(false)
        private set

    fun load(context: Context) {
        endpointArn = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY_ENDPOINT, null)
    }

    fun notificationsDenied() {
        status = "通知が許可されていません。設定アプリで通知を許可してください"
    }

    suspend fun register(context: Context, token: String) {
        try {
            val arn = post("devices", KaeruyoApi.registerBody(token), "endpointArn")
            context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY_ENDPOINT, arn).apply()
            endpointArn = arn
            status = "登録しました。ボタンを押すと相手に通知します"
        } catch (e: Exception) {
            status = "端末の登録に失敗しました（${e.message}）"
        }
    }

    suspend fun send(name: String) {
        val arn = endpointArn ?: return
        sending = true
        try {
            post("kaeruyo", KaeruyoApi.sendBody(arn, name), "messageId")
            status = "送りました（${LocalTime.now().format(DateTimeFormatter.ofPattern("HH:mm"))}）"
        } catch (_: KaeruyoException.InvalidName) {
            status = "名前は1〜${KaeruyoApi.MAX_NAME}文字で入れてください"
        } catch (e: Exception) {
            status = "送信に失敗しました（${e.message}）"
        } finally {
            sending = false
        }
    }

    private suspend fun post(path: String, body: String, key: String): String = withContext(Dispatchers.IO) {
        val conn = URL("${BuildConfig.API_URL}/$path").openConnection() as HttpURLConnection
        try {
            conn.requestMethod = "POST"
            conn.connectTimeout = 10_000
            conn.readTimeout = 10_000
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "application/json")
            conn.setRequestProperty("x-api-key", BuildConfig.API_KEY)
            conn.outputStream.use { it.write(body.toByteArray()) }
            val status = conn.responseCode
            val text = (if (status < 400) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() }.orEmpty()
            val json = runCatching { JSONObject(text) }.getOrNull()
            KaeruyoApi.result(status, json?.optString(key), json?.optString("error"))
        } finally {
            conn.disconnect()
        }
    }
}

fun ensureChannel(context: Context) {
    val channel = NotificationChannel(CHANNEL_ID, "帰るよ", NotificationManager.IMPORTANCE_HIGH)
    context.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
}
