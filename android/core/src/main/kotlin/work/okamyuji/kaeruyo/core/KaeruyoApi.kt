package work.okamyuji.kaeruyo.core

/** 画面にそのまま出せる、次に何をすればよいかが分かる文言を message に持つ */
sealed class KaeruyoException(message: String) : Exception(message) {
    class InvalidName : KaeruyoException("名前は1〜${KaeruyoApi.MAX_NAME}文字で入れてください")

    class Server(val status: Int, serverMessage: String?) : KaeruyoException(describe(status, serverMessage.orEmpty()))

    private companion object {
        val byMessage = mapOf(
            "already a member" to "すでにこのグループのメンバーです",
            "invalid invite code" to "このQRは帰るよの招待ではありません",
            "group full" to "グループは10人までです",
        )
        val byStatus = mapOf(
            401 to "端末の確認に失敗しました。アプリを開き直してください",
            403 to "メンバーを外せるのは管理者だけです",
            404 to "そのメンバーはもうグループにいません",
            409 to "ほかの操作と重なりました。もう一度お試しください",
            410 to "この招待は使えません。新しいQRを出してもらってください",
            429 to "混み合っています。少し待ってからお試しください",
        )

        fun describe(status: Int, message: String): String =
            byMessage[message] ?: byStatus[status]
                ?: if (status == 400) "入力が正しくありません（$message）" else "通信に失敗しました（HTTP $status）"
    }
}

data class Credentials(val id: String, val secret: String)

data class ApiCall(val method: String, val path: String, val body: String? = null)

/** kaeruyo-pushのAPIへの要求を組み立てる。通信と応答のJSONの読み取りはアプリ側が行う */
object KaeruyoApi {
    const val MAX_NAME = 20
    /** 1人のときは帰るよを押せないので、その理由を画面に出す */
    const val ALONE_HINT = "ほかのメンバーがいないので押せません。招待QRで仲間を加えてください"
    private const val CODE_LENGTH = 26
    private const val INVITE_PREFIX = "kaeruyo://join?"

    val createInvite = ApiCall("POST", "invites")
    val group = ApiCall("GET", "group")
    val leave = ApiCall("POST", "group/leave")
    val send = ApiCall("POST", "notifications")

    fun previewInvite(code: String) = ApiCall("GET", "invites/$code")

    fun join(code: String) = ApiCall("POST", "invites/$code/join")

    fun remove(memberId: String) = ApiCall("POST", "group/members/$memberId/remove")

    /** サーバーはUnicodeのコードポイント数で数えるので、UTF-16の長さでなくcodePointCountで数える */
    fun register(token: String, name: String): ApiCall {
        if (name.codePointCount(0, name.length) !in 1..MAX_NAME) throw KaeruyoException.InvalidName()
        return ApiCall("POST", "devices", obj("platform" to "android", "token" to token, "name" to name))
    }

    fun headers(apiKey: String, credentials: Credentials?): Map<String, String> =
        buildMap {
            put("Content-Type", "application/json")
            put("x-api-key", apiKey)
            credentials?.let {
                put("x-device-id", it.id)
                put("x-device-secret", it.secret)
            }
        }

    /** 2xx以外はサーバーの error の文言を持つ例外にする */
    fun check(status: Int, error: String?) {
        if (status !in 200..299) throw KaeruyoException.Server(status, error)
    }

    /** サーバーがこの端末を消していたら（別の端末IDが同じトークンで登録した等）、新しい端末として登録し直す */
    fun shouldReRegister(e: KaeruyoException, saved: Credentials?): Boolean =
        e is KaeruyoException.Server && e.status == 401 && saved != null

    fun inviteUrl(code: String) = "${INVITE_PREFIX}code=$code"

    /** 読み取ったQRの文字列から招待コードを取り出す。帰るよの招待でなければ null */
    fun inviteCode(scanned: String): String? =
        scanned.removePrefix(INVITE_PREFIX).takeIf { it != scanned }
            ?.split('&')
            ?.firstNotNullOfOrNull { it.removePrefix("code=").takeIf { v -> v != it } }
            ?.takeIf { it.length == CODE_LENGTH && it.all { c -> c in 'A'..'Z' || c in '2'..'7' } }

    private fun obj(vararg fields: Pair<String, String>): String =
        fields.joinToString(",", "{", "}") { (k, v) -> "${jsonString(k)}:${jsonString(v)}" }
}

private const val HEX = "0123456789abcdef"

internal fun jsonString(s: String): String = buildString {
    append('"')
    for (c in s) {
        when {
            c == '"' -> append("\\\"")
            c == '\\' -> append("\\\\")
            c == '\n' -> append("\\n")
            c == '\r' -> append("\\r")
            c == '\t' -> append("\\t")
            c < ' ' -> append("\\u00${HEX[c.code shr 4]}${HEX[c.code and 0xf]}")
            else -> append(c)
        }
    }
    append('"')
}
