import Foundation
import KaeruyoCore
import Observation

@MainActor @Observable
final class AppModel {
    private static let endpointKey = "endpointArn"

    var status = "通知の許可を確認しています"
    var sending = false
    private(set) var endpointArn = UserDefaults.standard.string(forKey: endpointKey)

    private let api: KaeruyoAPI

    init(bundle: Bundle = .main) {
        // Info.plist gets these from Config.xcconfig, written by scripts/write-app-config.sh.
        guard let url = (bundle.object(forInfoDictionaryKey: "KaeruyoAPIURL") as? String).flatMap(URL.init(string:)),
              let key = bundle.object(forInfoDictionaryKey: "KaeruyoAPIKey") as? String, !key.isEmpty
        else { fatalError("KaeruyoAPIURL/KaeruyoAPIKey missing: run scripts/write-app-config.sh before building") }
        api = KaeruyoAPI(baseURL: url, apiKey: key)
    }

    func notificationsDenied() {
        status = "通知が許可されていません。設定アプリで通知を許可してください"
    }

    func registrationFailed(_ error: Error) {
        status = "端末の登録に失敗しました（\(error.localizedDescription)）"
    }

    func register(deviceToken: Data) async {
        do {
            let arn = try await call(api.registerRequest(token: KaeruyoAPI.hexToken(deviceToken)), key: "endpointArn")
            endpointArn = arn
            UserDefaults.standard.set(arn, forKey: Self.endpointKey)
            status = "登録しました。ボタンを押すと相手に通知します"
        } catch {
            registrationFailed(error)
        }
    }

    func send(name: String) async {
        guard let endpointArn else { return }
        sending = true
        defer { sending = false }
        do {
            _ = try await call(api.sendRequest(endpointArn: endpointArn, name: name), key: "messageId")
            status = "送りました（\(Date.now.formatted(date: .omitted, time: .shortened))）"
        } catch KaeruyoError.invalidName {
            status = "名前は1〜\(KaeruyoAPI.maxName)文字で入れてください"
        } catch {
            status = "送信に失敗しました（\(error.localizedDescription)）"
        }
    }

    private func call(_ request: URLRequest, key: String) async throws -> String {
        let (data, response) = try await URLSession.shared.data(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        return try KaeruyoAPI.value(from: data, status: status, key: key)
    }
}
