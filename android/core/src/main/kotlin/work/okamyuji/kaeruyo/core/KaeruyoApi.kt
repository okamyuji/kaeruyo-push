package work.okamyuji.kaeruyo.core

sealed class KaeruyoException(message: String) : Exception(message) {
    class InvalidName : KaeruyoException("name must be 1-${KaeruyoApi.MAX_NAME} characters")

    class Server(val status: Int, serverMessage: String?) :
        KaeruyoException(if (serverMessage.isNullOrEmpty()) "HTTP $status" else "HTTP $status: $serverMessage")
}

/** kaeruyo-pushのAPIの本文を組み立て、応答を判定する。通信と応答のJSONの読み取りはアプリ側が行う */
object KaeruyoApi {
    const val MAX_NAME = 20

    fun registerBody(token: String): String = obj("platform" to "android", "token" to token)

    fun sendBody(endpointArn: String, name: String): String {
        validateName(name)
        return obj("endpointArn" to endpointArn, "name" to name)
    }

    /** サーバーはUnicodeのコードポイント数で数えるので、UTF-16の長さでなくcodePointCountで数える */
    fun validateName(name: String) {
        if (name.codePointCount(0, name.length) !in 1..MAX_NAME) throw KaeruyoException.InvalidName()
    }

    /** 成功なら値を返し、失敗ならサーバーのerrorの文言を持つ例外を投げる */
    fun result(status: Int, value: String?, error: String?): String {
        if (status !in 200..299 || value.isNullOrEmpty()) throw KaeruyoException.Server(status, error)
        return value
    }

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
