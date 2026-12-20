package work.okamyuji.kaeruyo

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.google.zxing.BarcodeFormat
import com.google.zxing.qrcode.QRCodeWriter
import kotlinx.coroutines.delay
import work.okamyuji.kaeruyo.core.KaeruyoApi

/** 招待QRと残り時間を出す。失効したら閉じる */
@Composable
fun InviteDialog(invite: Invite, onClose: () -> Unit) {
    val bitmap = remember(invite.code) { qr(KaeruyoApi.inviteUrl(invite.code)) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    val left = ((invite.expiresAtMillis - now + 999) / 1000).coerceAtLeast(0)

    LaunchedEffect(invite.code) {
        while (System.currentTimeMillis() < invite.expiresAtMillis) {
            delay(1000)
            now = System.currentTimeMillis()
        }
        onClose()
    }

    AlertDialog(
        onDismissRequest = onClose,
        title = { Text("参加する人に読み取ってもらってください") },
        text = {
            Column {
                Image(
                    bitmap.asImageBitmap(),
                    contentDescription = null,
                    filterQuality = FilterQuality.None,
                    modifier = Modifier.size(260.dp).semantics { contentDescription = "招待のQRコード" },
                )
                Text("残り $left 秒 ・ 1人だけ使えます")
            }
        },
        confirmButton = { TextButton(onClick = onClose) { Text("閉じる") } },
    )
}

private fun qr(text: String): Bitmap {
    val m = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0)
    val bmp = Bitmap.createBitmap(m.width, m.height, Bitmap.Config.ARGB_8888)
    for (x in 0 until m.width) for (y in 0 until m.height) {
        bmp.setPixel(x, y, if (m[x, y]) 0xFF000000.toInt() else 0xFFFFFFFF.toInt())
    }
    return bmp
}
