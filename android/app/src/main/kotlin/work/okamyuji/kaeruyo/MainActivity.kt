package work.okamyuji.kaeruyo

import android.Manifest
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.lifecycleScope
import com.google.firebase.messaging.FirebaseMessaging
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        ensureChannel(this)
        Kaeruyo.load(this)
        setContent {
            MaterialTheme {
                Surface(Modifier.fillMaxSize()) { KaeruyoScreen(onPermission = ::onPermission) }
            }
        }
    }

    private fun onPermission(granted: Boolean) {
        if (!granted) return Kaeruyo.notificationsDenied()
        FirebaseMessaging.getInstance().token.addOnCompleteListener { task ->
            val token = task.result
            if (task.isSuccessful && token != null) {
                lifecycleScope.launch { Kaeruyo.register(applicationContext, token) }
            } else {
                Kaeruyo.status = "FCMのトークンを取得できませんでした（${task.exception?.message}）"
            }
        }
    }
}

@Composable
private fun KaeruyoScreen(onPermission: (Boolean) -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val prefs = remember(context) { context.getSharedPreferences("kaeruyo", 0) }
    var name by rememberSaveable { mutableStateOf(prefs.getString("name", null) ?: Build.MODEL) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission(), onPermission)

    LaunchedEffect(Unit) {
        // Android 12 and below have no runtime permission; the user may still have turned notifications off.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            onPermission(NotificationManagerCompat.from(context).areNotificationsEnabled())
        }
    }

    Column(
        Modifier.safeDrawingPadding().padding(24.dp).fillMaxSize(),
        verticalArrangement = Arrangement.spacedBy(32.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        OutlinedTextField(
            value = name,
            onValueChange = {
                name = it
                prefs.edit().putString("name", it).apply()
            },
            label = { Text("通知に出す名前") },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        Button(
            onClick = { scope.launch { Kaeruyo.send(name) } },
            enabled = Kaeruyo.endpointArn != null && !Kaeruyo.sending,
            modifier = Modifier.fillMaxWidth().height(120.dp),
        ) {
            Text("帰るよ", fontSize = 40.sp, fontWeight = FontWeight.Bold)
        }
        Text(Kaeruyo.status, style = MaterialTheme.typography.bodyLarge)
    }
}
