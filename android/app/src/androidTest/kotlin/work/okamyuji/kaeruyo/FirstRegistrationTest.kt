package work.okamyuji.kaeruyo

import android.content.Context
import android.content.SharedPreferences
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import java.util.UUID

/**
 * 初回の起動では、FCMのサービスと画面の両方が同時に登録を始める。
 * どちらも認証を持たないまま新規登録すると、同じエンドポイントの端末がサーバーに2つ残る
 */
@RunWith(AndroidJUnit4::class)
class FirstRegistrationTest {
    @Test
    fun concurrentFirstRegistrationsCreateOneDevice() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val prefs = context.getSharedPreferences("kaeruyo", Context.MODE_PRIVATE)
        prefs.edit().clear().commit()
        Kaeruyo.load(context)
        val issued = mutableSetOf<String>()
        val listener = SharedPreferences.OnSharedPreferenceChangeListener { p, key ->
            if (key == "deviceId") p.getString(key, null)?.let { synchronized(issued) { issued += it } }
        }
        prefs.registerOnSharedPreferenceChangeListener(listener)
        val token = "e2e-first-${UUID.randomUUID()}"

        runBlocking(Dispatchers.Main) {
            listOf(async { Kaeruyo.register(token) }, async { Kaeruyo.register(token) }).awaitAll()
        }

        prefs.unregisterOnSharedPreferenceChangeListener(listener)
        assertEquals("新規登録で発行された端末ID", 1, issued.size)
    }
}
