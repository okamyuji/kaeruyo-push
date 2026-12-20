import SwiftUI
import VisionKit

/// VisionKitのカメラでQRを1つ読み、その文字列を返す
struct QRScanner: UIViewControllerRepresentable {
    let onScan: (String) -> Void

    @MainActor static var isAvailable: Bool {
        DataScannerViewController.isSupported && DataScannerViewController.isAvailable
    }

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let vc = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], isHighlightingEnabled: true)
        vc.delegate = context.coordinator
        try? vc.startScanning()
        return vc
    }

    func updateUIViewController(_: DataScannerViewController, context _: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(onScan: onScan) }

    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        private var onScan: ((String) -> Void)?

        init(onScan: @escaping (String) -> Void) { self.onScan = onScan }

        func dataScanner(_: DataScannerViewController, didAdd items: [RecognizedItem], allItems _: [RecognizedItem]) {
            for case let .barcode(code) in items {
                guard let text = code.payloadStringValue, let onScan else { continue }
                // 同じQRを続けて認識しても1回だけ渡す
                self.onScan = nil
                onScan(text)
                return
            }
        }
    }
}
