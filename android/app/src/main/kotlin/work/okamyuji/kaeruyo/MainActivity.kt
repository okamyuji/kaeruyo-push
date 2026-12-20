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
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import work.okamyuji.kaeruyo.core.KaeruyoApi
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.google.firebase.messaging.FirebaseMessaging
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning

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
            // 失敗した Task の result を読むと例外になるので、成功を確かめてから読む
            if (task.isSuccessful) {
                Kaeruyo.registerLater(task.result)
            } else {
                Kaeruyo.status = "FCMのトークンを取得できませんでした（${task.exception?.message}）"
            }
        }
    }
}

@Composable
private fun KaeruyoScreen(onPermission: (Boolean) -> Unit) {
    val context = LocalContext.current
    var name by rememberSaveable { mutableStateOf(Kaeruyo.name) }
    var removing by rememberSaveable { mutableStateOf<String?>(null) }
    var confirmLeave by rememberSaveable { mutableStateOf(false) }
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission(), onPermission)
    val ready = Kaeruyo.credentials != null && !Kaeruyo.busy

    LaunchedEffect(Unit) {
        // Android 12 and below have no runtime permission; the user may still have turned notifications off.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            onPermission(NotificationManagerCompat.from(context).areNotificationsEnabled())
        }
    }
    // 離れている間の参加や削除を、戻ったときに一覧へ反映する
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        if (Kaeruyo.credentials != null) Kaeruyo.refresh()
    }

    Column(
        Modifier.safeDrawingPadding().padding(24.dp).fillMaxSize().verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        val focus = LocalFocusManager.current
        val canRename = name.isNotBlank() && name.trim() != Kaeruyo.members.find { it.self }?.name
        val rename = {
            focus.clearFocus()
            if (canRename) {
                Kaeruyo.name = name.trim()
                Kaeruyo.registerLater(done = "名前を変更しました")
            }
        }
        // キーボードの完了キーだけでは確定の操作が見えないので、押せるボタンも置く
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(
                value = name,
                onValueChange = { name = it },
                label = { Text("通知に出す名前") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { rename() }),
                modifier = Modifier.weight(1f),
            )
            OutlinedButton(onClick = rename, enabled = canRename) { Text("変更") }
        }
        val alone = Kaeruyo.members.size <= 1
        Button(onClick = Kaeruyo::send, enabled = ready && !alone, modifier = Modifier.fillMaxWidth().height(100.dp)) {
            Text("帰るよ", fontSize = 40.sp, fontWeight = FontWeight.Bold)
        }
        if (Kaeruyo.credentials != null && alone) {
            Text(KaeruyoApi.ALONE_HINT, style = MaterialTheme.typography.bodySmall)
        }
        // 結果は押したボタンのすぐ下に出す。一覧が長いと最下部は見えない
        Text(Kaeruyo.status, style = MaterialTheme.typography.bodyLarge)

        Text("メンバー", style = MaterialTheme.typography.titleMedium)
        for (m in Kaeruyo.members) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(m.name + (if (m.self) "（自分）" else "") + (if (m.owner) " ・オーナー" else ""), Modifier.weight(1f))
                if (Kaeruyo.isOwner && !m.self) {
                    TextButton(onClick = { removing = m.id }, enabled = ready) { Text("外す") }
                }
            }
        }

        OutlinedButton(onClick = Kaeruyo::createInvite, enabled = ready, modifier = Modifier.fillMaxWidth()) { Text("招待QRを表示") }
        OutlinedButton(
            onClick = {
                val options = GmsBarcodeScannerOptions.Builder().setBarcodeFormats(Barcode.FORMAT_QR_CODE).build()
                GmsBarcodeScanning.getClient(context, options).startScan()
                    .addOnSuccessListener { it.rawValue?.let(Kaeruyo::scanned) }
                    .addOnFailureListener { Kaeruyo.status = "QRを読み取れませんでした（${it.message}）" }
            },
            enabled = ready,
            modifier = Modifier.fillMaxWidth(),
        ) { Text("QRを読み取る") }
        OutlinedButton(
            onClick = { confirmLeave = true },
            enabled = ready && Kaeruyo.members.size > 1,
            modifier = Modifier.fillMaxWidth(),
        ) { Text("グループを抜ける") }
    }

    Kaeruyo.invite?.let { InviteDialog(it) { Kaeruyo.invite = null } }

    Kaeruyo.pending?.let { p ->
        Confirm(
            title = "${p.inviterName}さんのグループに参加しますか",
            text = "メンバー：" + p.members.joinToString("、") + if (p.closesGroup) "\n今のグループは解散します" else "",
            ok = "参加する",
            onOk = { Kaeruyo.join(p.code) },
            onDismiss = { Kaeruyo.pending = null },
        )
    }

    Kaeruyo.members.find { it.id == removing }?.let { m ->
        Confirm("${m.name}さんをグループから外しますか", null, "外す", { Kaeruyo.remove(m) }) { removing = null }
    }

    if (confirmLeave) {
        Confirm(if (Kaeruyo.isOwner) "抜けるとグループは解散します" else "グループを抜けますか", null, "抜ける", Kaeruyo::leave) {
            confirmLeave = false
        }
    }
}

@Composable
private fun Confirm(title: String, text: String?, ok: String, onOk: () -> Unit, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = text?.let { { Text(it) } },
        confirmButton = {
            TextButton(onClick = {
                onDismiss()
                onOk()
            }) { Text(ok) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("やめる") } },
    )
}
