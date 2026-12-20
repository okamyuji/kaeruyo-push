import CoreImage.CIFilterBuiltins
import KaeruyoCore
import SwiftUI

/// 招待QRと残り時間を出す。失効したら閉じる
struct InviteSheet: View {
    let invite: Invite
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let left = Int(invite.expiresAt.timeIntervalSince(context.date).rounded(.up))
            VStack(spacing: 24) {
                Text("参加する人に読み取ってもらってください").font(.headline)
                if let image = Self.qr(KaeruyoAPI.inviteURL(code: invite.code)) {
                    Image(uiImage: image)
                        .interpolation(.none)
                        .resizable()
                        .scaledToFit()
                        .frame(maxWidth: 280)
                        .accessibilityLabel("招待のQRコード")
                        .accessibilityIdentifier("invite-\(invite.code)")
                }
                Text("残り \(max(left, 0)) 秒 ・ 1人だけ使えます").monospacedDigit()
                Button("閉じる") { dismiss() }
            }
            .padding()
            .onChange(of: left <= 0) { _, expired in
                if expired { dismiss() }
            }
        }
    }

    private static func qr(_ text: String) -> UIImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let output = filter.outputImage,
              let cg = CIContext().createCGImage(output, from: output.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}
