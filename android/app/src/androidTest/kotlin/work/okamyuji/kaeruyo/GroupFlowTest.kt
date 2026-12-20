package work.okamyuji.kaeruyo

import android.Manifest
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import org.json.JSONObject
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import work.okamyuji.kaeruyo.core.ApiCall
import work.okamyuji.kaeruyo.core.Credentials
import work.okamyuji.kaeruyo.core.KaeruyoApi
import java.net.HttpURLConnection
import java.net.URL

private const val PARTNER = "E2E相手"
private const val TIMEOUT = 20_000L
private const val JOINER = "E2E参加者"

/**
 * デプロイ済みのAPIを相手に、QRを読んでから参加、送信、脱退までを画面の操作で通す。
 * 相手役の端末はテストがAPIで登録する。カメラは使わず、スキャナーが返す文字列をアプリへ渡す
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(AndroidJUnit4::class)
class GroupFlowTest {
    private val compose = createAndroidComposeRule<MainActivity>()

    @get:Rule
    val rules: RuleChain = RuleChain
        .outerRule(GrantPermissionRule.grant(Manifest.permission.POST_NOTIFICATIONS))
        .around(compose)

    @Test
    fun joinsPartnersGroupBySendingAndLeaving() {
        compose.waitUntilAtLeastOneExists(hasText("（自分）", substring = true), TIMEOUT)
        val partner = registerPartner()
        val code = call(KaeruyoApi.createInvite, partner).getString("code")

        compose.runOnUiThread { Kaeruyo.scanned(KaeruyoApi.inviteUrl(code)) }

        compose.waitUntilAtLeastOneExists(hasText("${PARTNER}さんのグループに参加しますか"), TIMEOUT)
        compose.onNodeWithText("参加する").performClick()
        compose.waitUntilAtLeastOneExists(hasText("グループに参加しました"), TIMEOUT)
        compose.onNodeWithText("$PARTNER ・オーナー").assertExists()

        compose.onNodeWithText("帰るよ").performClick()
        compose.waitUntilAtLeastOneExists(hasText("1人に送りました", substring = true), TIMEOUT)
        val sentTop = compose.onNodeWithText("1人に送りました", substring = true).fetchSemanticsNode().boundsInRoot.top
        val partnerTop = compose.onNodeWithText("$PARTNER ・オーナー").fetchSemanticsNode().boundsInRoot.top
        assertTrue("結果がボタンの近くに出ない", sentTop < partnerTop)

        compose.onNodeWithText("グループを抜ける").performClick()
        compose.onNodeWithText("抜ける").performClick()
        compose.waitUntilAtLeastOneExists(hasText("グループを抜けました"), TIMEOUT)
        compose.waitUntilDoesNotExist(hasText("$PARTNER ・オーナー"), TIMEOUT)
        compose.onNodeWithText("帰るよ").assertIsNotEnabled()
        compose.onNodeWithText(KaeruyoApi.ALONE_HINT).assertExists()
    }

    @Test
    fun inviteDialogClosesWhenSomeoneJoins() {
        compose.waitUntilAtLeastOneExists(hasText("（自分）", substring = true), TIMEOUT)
        compose.onNodeWithText("招待QRを表示").performClick()
        compose.waitUntilAtLeastOneExists(hasText("参加する人に読み取ってもらってください"), TIMEOUT)
        val code = Kaeruyo.invite!!.code

        val r = call(KaeruyoApi.register("e2e-joiner-token", JOINER), null)
        val joiner = Credentials(r.getString("deviceId"), r.getString("secret"))
        call(KaeruyoApi.join(code), joiner)

        compose.waitUntilAtLeastOneExists(hasText(JOINER), TIMEOUT)
        compose.waitUntilDoesNotExist(hasText("参加する人に読み取ってもらってください"), TIMEOUT)
        call(KaeruyoApi.leave, joiner)
    }

    /** 固定の偽トークンで登録するので、何度流しても同じSNSエンドポイントを使い回す */
    private fun registerPartner(): Credentials {
        val r = call(KaeruyoApi.register("e2e-partner-token", PARTNER), null)
        return Credentials(r.getString("deviceId"), r.getString("secret"))
    }

    private fun call(api: ApiCall, cred: Credentials?): JSONObject {
        val conn = URL("${BuildConfig.API_URL}/${api.path}").openConnection() as HttpURLConnection
        try {
            conn.requestMethod = api.method
            KaeruyoApi.headers(BuildConfig.API_KEY, cred).forEach(conn::setRequestProperty)
            api.body?.let { body ->
                conn.doOutput = true
                conn.outputStream.use { it.write(body.toByteArray()) }
            }
            val status = conn.responseCode
            val text = (if (status < 400) conn.inputStream else conn.errorStream).bufferedReader().use { it.readText() }
            check(status in 200..299) { "HTTP $status: $text" }
            return JSONObject(text)
        } finally {
            conn.disconnect()
        }
    }
}
