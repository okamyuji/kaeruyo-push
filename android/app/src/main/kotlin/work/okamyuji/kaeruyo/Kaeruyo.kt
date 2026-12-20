package work.okamyuji.kaeruyo

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject
import work.okamyuji.kaeruyo.core.ApiCall
import work.okamyuji.kaeruyo.core.Credentials
import work.okamyuji.kaeruyo.core.KaeruyoApi
import work.okamyuji.kaeruyo.core.KaeruyoException
import java.net.HttpURLConnection
import java.net.URL
import java.time.LocalTime
import java.time.format.DateTimeFormatter

const val CHANNEL_ID = "kaeruyo"
private const val PREFS = "kaeruyo"

data class Member(val id: String, val name: String, val self: Boolean, val owner: Boolean)

data class Invite(val code: String, val expiresAtMillis: Long)

data class Pending(val code: String, val inviterName: String, val members: List<String>, val closesGroup: Boolean)

/** 画面と通知サービスが共有する状態と操作。どちらも同じプロセスで動く */
object Kaeruyo {
    var status by mutableStateOf("通知の許可を確認しています")
    var busy by mutableStateOf(false)
        private set
    var members by mutableStateOf(emptyList<Member>())
        private set
    var invite by mutableStateOf<Invite?>(null)
    var pending by mutableStateOf<Pending?>(null)
    var credentials by mutableStateOf<Credentials?>(null)
        private set

    val isOwner get() = members.any { it.self && it.owner }

    // 画面の回転やActivityの破棄で取り消されないよう、操作はアプリの寿命のスコープで動かす
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private lateinit var prefs: SharedPreferences
    private var token: String? = null
    // FCMのサービスと画面が同時に初回登録すると端末が2つ作られるので、後の方は前の結果の認証で更新に回す
    private val registering = Mutex()

    fun load(context: Context) {
        prefs = context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val id = prefs.getString("deviceId", null)
        val secret = prefs.getString("secret", null)
        credentials = if (id != null && secret != null) Credentials(id, secret) else null
    }

    var name: String
        get() = prefs.getString("name", null) ?: android.os.Build.MODEL
        set(value) = prefs.edit().putString("name", value).apply()

    fun notificationsDenied() {
        status = "通知が許可されていません。設定アプリで通知を許可してください"
    }

    /** トークンを受け取ったときと名前を確定したときに呼ぶ。初回は端末を作り、以後は更新する。
     *  一覧の更新と重なっても捨てないよう、連打よけの対象にしない */
    suspend fun register(newToken: String? = null, done: String = "登録しました") = registering.withLock {
        newToken?.let { token = it }
        val t = token ?: return@withLock
        perform(guarded = false) {
            val reg = try {
                call(KaeruyoApi.register(t, name), credentials)
            } catch (e: KaeruyoException) {
                if (!KaeruyoApi.shouldReRegister(e, credentials)) throw e
                saveCredentials(null)
                call(KaeruyoApi.register(t, name), null)
            }
            if (reg.has("secret")) saveCredentials(Credentials(reg.getString("deviceId"), reg.getString("secret")))
            reloadGroup()
            done
        }
    }

    /** 画面から呼ぶ。Activityが破棄されても登録を続ける */
    fun registerLater(newToken: String? = null, done: String = "登録しました") {
        scope.launch { register(newToken, done) }
    }

    /** 画面に戻るたびに呼ぶ。利用者の操作と重なっても捨てないよう、連打よけの対象にしない */
    fun refresh() {
        scope.launch { perform(guarded = false) { reloadGroup(); null } }
    }

    fun send() = launch {
        val r = call(KaeruyoApi.send)
        val sent = r.getInt("sent")
        val skipped = r.getInt("skipped")
        val time = LocalTime.now().format(DateTimeFormatter.ofPattern("HH:mm"))
        if (sent == 0 && skipped == 0) {
            "ほかのメンバーがいません。招待QRで仲間を加えてください"
        } else {
            "${sent}人に送りました（$time）" + if (skipped > 0) "。${skipped}人には届けられませんでした" else ""
        }
    }

    fun createInvite() = launch {
        val r = call(KaeruyoApi.createInvite)
        invite = Invite(r.getString("code"), r.getLong("expiresAt") * 1000)
        null
    }

    fun scanned(text: String) {
        val code = KaeruyoApi.inviteCode(text) ?: run {
            status = "このQRは帰るよの招待ではありません"
            return
        }
        launch {
            val r = call(KaeruyoApi.previewInvite(code))
            pending = Pending(code, r.getString("inviterName"), r.getJSONArray("members").strings(), r.getBoolean("closesGroup"))
            null
        }
    }

    /** code は確認画面を出したときの値を渡す。画面を閉じると pending は先に消える */
    fun join(code: String) {
        pending = null
        launch {
            call(KaeruyoApi.join(code))
            reloadGroup()
            "グループに参加しました"
        }
    }

    fun remove(member: Member) = launch {
        call(KaeruyoApi.remove(member.id))
        reloadGroup()
        "${member.name}さんを外しました"
    }

    fun leave() = launch {
        call(KaeruyoApi.leave)
        reloadGroup()
        "グループを抜けました"
    }

    private fun launch(op: suspend () -> String?) {
        scope.launch { perform(guarded = true, op) }
    }

    /** 利用者の操作（guarded）は1つずつ流し、実行中の連打は無視する。登録と一覧の更新は何度流しても
     *  結果が同じなので、連打よけの対象にせず busy にも触れない。失敗はサーバーの文言で status に出す */
    private suspend fun perform(guarded: Boolean, op: suspend () -> String?) {
        if (guarded) {
            if (busy) return
            busy = true
        }
        try {
            op()?.let { status = it }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            status = e.message ?: "通信に失敗しました"
        } finally {
            if (guarded) busy = false
        }
    }

    private suspend fun reloadGroup() {
        val arr = call(KaeruyoApi.group).getJSONArray("members")
        val latest = (0 until arr.length()).map { i ->
            arr.getJSONObject(i).let { Member(it.getString("id"), it.getString("name"), it.getBoolean("self"), it.getBoolean("owner")) }
        }
        // 招待QRを出している間に人が増えたら、その招待は使われたので閉じる
        if (invite != null && latest.size > members.size) invite = null
        members = latest
    }

    private fun saveCredentials(c: Credentials?) {
        prefs.edit().putString("deviceId", c?.id).putString("secret", c?.secret).apply()
        credentials = c
    }

    private suspend fun call(api: ApiCall, cred: Credentials? = credentials ?: throw KaeruyoException.Server(401, null)): JSONObject =
        withContext(Dispatchers.IO) {
            val conn = URL("${BuildConfig.API_URL}/${api.path}").openConnection() as HttpURLConnection
            try {
                conn.requestMethod = api.method
                conn.connectTimeout = 10_000
                conn.readTimeout = 10_000
                KaeruyoApi.headers(BuildConfig.API_KEY, cred).forEach(conn::setRequestProperty)
                api.body?.let { body ->
                    conn.doOutput = true
                    conn.outputStream.use { it.write(body.toByteArray()) }
                }
                val status = conn.responseCode
                val text = (if (status < 400) conn.inputStream else conn.errorStream)?.bufferedReader()?.use { it.readText() }.orEmpty()
                val json = runCatching { JSONObject(text) }.getOrNull()
                KaeruyoApi.check(status, json?.optString("error"))
                json ?: throw KaeruyoException.Server(status, null)
            } finally {
                conn.disconnect()
            }
        }
}

private fun org.json.JSONArray.strings() = (0 until length()).map(::getString)

fun ensureChannel(context: Context) {
    val channel = NotificationChannel(CHANNEL_ID, "帰るよ", NotificationManager.IMPORTANCE_HIGH)
    context.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
}
