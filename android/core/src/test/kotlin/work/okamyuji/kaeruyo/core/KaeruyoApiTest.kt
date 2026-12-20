package work.okamyuji.kaeruyo.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

private const val CODE = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

class KaeruyoApiTest {
    private val cred = Credentials("dev1", "sec1")

    @Test
    fun `register posts platform token and escaped name`() {
        val call = KaeruyoApi.register("fcm:Tok_en-1", "a\"b\\c\n\t\u0001ゆ😀")
        assertEquals("POST", call.method)
        assertEquals("devices", call.path)
        assertEquals("""{"platform":"android","token":"fcm:Tok_en-1","name":"a\"b\\c\n\t\u0001ゆ😀"}""", call.body)
    }

    @Test
    fun `jsonString escapes every control char below 0x20 and leaves 0x20 as is`() {
        assertEquals("\"\\u001f \\r\\u0008\\u000c\"", jsonString("\u001f \r\b\u000c"))
    }

    @Test
    fun `authenticated calls use their routes without body`() {
        assertEquals(
            listOf(
                ApiCall("POST", "invites"),
                ApiCall("GET", "invites/$CODE"),
                ApiCall("POST", "invites/$CODE/join"),
                ApiCall("GET", "group"),
                ApiCall("POST", "group/members/m1/remove"),
                ApiCall("POST", "group/leave"),
                ApiCall("POST", "notifications"),
            ),
            listOf(
                KaeruyoApi.createInvite,
                KaeruyoApi.previewInvite(CODE),
                KaeruyoApi.join(CODE),
                KaeruyoApi.group,
                KaeruyoApi.remove("m1"),
                KaeruyoApi.leave,
                KaeruyoApi.send,
            ),
        )
    }

    @Test
    fun `headers carry api key and device credentials only when present`() {
        assertEquals(mapOf("Content-Type" to "application/json", "x-api-key" to "k"), KaeruyoApi.headers("k", null))
        assertEquals(
            mapOf("Content-Type" to "application/json", "x-api-key" to "k", "x-device-id" to "dev1", "x-device-secret" to "sec1"),
            KaeruyoApi.headers("k", cred),
        )
    }

    @Test
    fun `validateName accepts 1 and 20 code points including emoji`() {
        for (name in listOf("a", "a".repeat(20), "😀".repeat(20))) {
            KaeruyoApi.register("t", name)
        }
    }

    @Test
    fun `validateName rejects empty and 21 code points`() {
        for (name in listOf("", "a".repeat(21), "😀".repeat(21))) {
            val e = assertFailsWith<KaeruyoException.InvalidName> { KaeruyoApi.register("t", name) }
            assertEquals("名前は1〜20文字で入れてください", e.message)
        }
    }

    @Test
    fun `check passes 2xx and throws server error outside`() {
        KaeruyoApi.check(200, null)
        KaeruyoApi.check(299, null)
        for (status in listOf(199, 300, 502)) {
            assertEquals(status, assertFailsWith<KaeruyoException.Server> { KaeruyoApi.check(status, "x") }.status)
        }
    }

    @Test
    fun `re-register as a new device only after 401 with saved credentials`() {
        val cred = Credentials("d", "s")
        assertEquals(true, KaeruyoApi.shouldReRegister(KaeruyoException.Server(401, "unauthorized"), cred))
        assertEquals(false, KaeruyoApi.shouldReRegister(KaeruyoException.Server(401, "unauthorized"), null))
        assertEquals(false, KaeruyoApi.shouldReRegister(KaeruyoException.Server(400, "x"), cred))
        assertEquals(false, KaeruyoApi.shouldReRegister(KaeruyoException.Server(403, "x"), cred))
        assertEquals(false, KaeruyoApi.shouldReRegister(KaeruyoException.InvalidName(), cred))
    }

    @Test
    fun `server errors become actionable japanese`() {
        val cases = mapOf(
            (400 to "already a member") to "すでにこのグループのメンバーです",
            (400 to "invalid invite code") to "このQRは帰るよの招待ではありません",
            (409 to "group full") to "グループは10人までです",
            (401 to "unauthorized") to "端末の確認に失敗しました。アプリを開き直してください",
            (403 to "x") to "メンバーを外せるのは管理者だけです",
            (404 to "x") to "そのメンバーはもうグループにいません",
            (409 to "conflict") to "ほかの操作と重なりました。もう一度お試しください",
            (410 to "invite unavailable") to "この招待は使えません。新しいQRを出してもらってください",
            (429 to null) to "混み合っています。少し待ってからお試しください",
            (400 to "name too long") to "入力が正しくありません（name too long）",
            (502 to "upstream") to "通信に失敗しました（HTTP 502）",
        )
        for ((input, want) in cases) {
            assertEquals(want, KaeruyoException.Server(input.first, input.second).message, "$input")
        }
    }

    @Test
    fun `invite url round trips through inviteCode`() {
        assertEquals("kaeruyo://join?code=$CODE", KaeruyoApi.inviteUrl(CODE))
        assertEquals(CODE, KaeruyoApi.inviteCode(KaeruyoApi.inviteUrl(CODE)))
        assertEquals("234567ABCDEFGHIJKLMNOPQRST", KaeruyoApi.inviteCode("kaeruyo://join?x=1&code=234567ABCDEFGHIJKLMNOPQRST"))
    }

    @Test
    fun `inviteCode rejects anything that is not a kaeruyo invite`() {
        for (scanned in listOf(
            "https://join?code=$CODE",
            "kaeruyo://other?code=$CODE",
            "kaeruyo://join?id=$CODE",
            "kaeruyo://join",
            "kaeruyo://join?code=${CODE.dropLast(1)}",
            "kaeruyo://join?code=${CODE}A",
            "kaeruyo://join?code=${CODE.dropLast(1)}1",
            "kaeruyo://join?code=${CODE.dropLast(1)}a",
            "kaeruyo://join?code=${CODE.dropLast(1)}8",
            "kaeruyo://join?code=${CODE.dropLast(1)}[",
            "kaeruyo://join?code=${CODE.dropLast(1)}@",
            "not a uri ::",
            "",
        )) {
            assertNull(KaeruyoApi.inviteCode(scanned), scanned)
        }
    }
}
