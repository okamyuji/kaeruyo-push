package work.okamyuji.kaeruyo.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class KaeruyoApiTest {
    @Test
    fun `registerBody returns platform android and token`() {
        assertEquals("""{"platform":"android","token":"fcm:Tok_en-1"}""", KaeruyoApi.registerBody("fcm:Tok_en-1"))
    }

    @Test
    fun `sendBody escapes quotes backslashes and control chars`() {
        assertEquals(
            """{"endpointArn":"arn:x","name":"a\"b\\c\n\t\u0001ゆ😀"}""",
            KaeruyoApi.sendBody("arn:x", "a\"b\\c\n\t\u0001ゆ😀"),
        )
    }

    @Test
    fun `jsonString escapes every control char below 0x20 and leaves 0x20 as is`() {
        assertEquals("\"\\u001f \\r\\u0008\\u000c\"", jsonString("\u001f \r\b\u000c"))
    }

    @Test
    fun `validateName accepts 1 and 20 code points including emoji`() {
        for (name in listOf("a", "a".repeat(20), "😀".repeat(20))) {
            KaeruyoApi.validateName(name)
            KaeruyoApi.sendBody("arn:x", name)
        }
    }

    @Test
    fun `validateName rejects empty and 21 code points`() {
        for (name in listOf("", "a".repeat(21), "😀".repeat(21))) {
            assertFailsWith<KaeruyoException.InvalidName> { KaeruyoApi.validateName(name) }
            assertFailsWith<KaeruyoException.InvalidName> { KaeruyoApi.sendBody("arn:x", name) }
        }
    }

    @Test
    fun `result returns value on 2xx`() {
        assertEquals("arn:e", KaeruyoApi.result(200, "arn:e", null))
        assertEquals("arn:e", KaeruyoApi.result(299, "arn:e", null))
    }

    @Test
    fun `result throws server message outside 2xx or without value`() {
        for ((status, value) in listOf(199 to "v", 300 to "v", 400 to "v", 200 to null, 200 to "")) {
            val e = assertFailsWith<KaeruyoException.Server> { KaeruyoApi.result(status, value, "bad") }
            assertEquals(status, e.status)
            assertEquals("HTTP $status: bad", e.message)
        }
        assertEquals("HTTP 502", assertFailsWith<KaeruyoException.Server> { KaeruyoApi.result(502, null, null) }.message)
        assertEquals("HTTP 502", assertFailsWith<KaeruyoException.Server> { KaeruyoApi.result(502, null, "") }.message)
    }
}
