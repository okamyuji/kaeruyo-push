package work.okamyuji.kaeruyo

import android.Manifest
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.rule.GrantPermissionRule
import org.junit.Rule
import org.junit.Test
import org.junit.rules.RuleChain
import org.junit.runner.RunWith

private const val TIMEOUT = 20_000L

/** 名前の欄を書き換えて「変更」を押すと、メンバー一覧の自分の名前が変わる。最後に元の名前へ戻す */
@OptIn(ExperimentalTestApi::class)
@RunWith(AndroidJUnit4::class)
class RenameTest {
    private val compose = createAndroidComposeRule<MainActivity>()

    @get:Rule
    val rules: RuleChain = RuleChain
        .outerRule(GrantPermissionRule.grant(Manifest.permission.POST_NOTIFICATIONS))
        .around(compose)

    @Test
    fun renamingWithButtonShowsNewNameInMemberList() {
        compose.waitUntilAtLeastOneExists(hasText("（自分）", substring = true), TIMEOUT)
        val original = Kaeruyo.name
        compose.onNodeWithText("変更").assertIsNotEnabled()

        // 末尾の空白はIMEで入りやすい。送る前に除かないと、一覧の名前と比べてボタンが押せるまま残る
        rename("E2E改名 ")
        compose.waitUntilAtLeastOneExists(hasText("E2E改名（自分）", substring = true), TIMEOUT)
        compose.onNodeWithText("名前を変更しました").assertExists()
        compose.onNodeWithText("変更").assertIsNotEnabled()
        compose.onNode(hasSetTextAction()).assertIsNotFocused()

        rename(original)
        compose.waitUntilAtLeastOneExists(hasText("$original（自分）", substring = true), TIMEOUT)
    }

    private fun rename(name: String) {
        compose.onNode(hasSetTextAction()).performClick()
        compose.onNode(hasSetTextAction()).performTextReplacement(name)
        compose.onNodeWithText("変更").performClick()
    }
}
