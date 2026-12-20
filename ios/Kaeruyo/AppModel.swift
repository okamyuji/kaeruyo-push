import Foundation
import KaeruyoCore
import Observation

@MainActor @Observable
final class AppModel {
    // 開発用の署名はAPNsのsandbox、TestFlightに出すReleaseのビルドは本番の経路のトークンになる
    #if DEBUG
        private static let production = false
    #else
        private static let production = true
    #endif
    var status = "通知の許可を確認しています"
    var busy = false
    var members: [Member] = []
    var invite: Invite?
    var pending: (code: String, preview: InvitePreview)?
    private(set) var credentials = Keychain.load()
    private var token: String?

    private let api: KaeruyoAPI

    init(bundle: Bundle = .main) {
        // Info.plist gets these from Config.xcconfig, written by scripts/write-app-config.sh.
        guard let url = (bundle.object(forInfoDictionaryKey: "KaeruyoAPIURL") as? String).flatMap(URL.init(string:)),
              let key = bundle.object(forInfoDictionaryKey: "KaeruyoAPIKey") as? String, !key.isEmpty
        else { fatalError("KaeruyoAPIURL/KaeruyoAPIKey missing: run scripts/write-app-config.sh before building") }
        api = KaeruyoAPI(baseURL: url, apiKey: key)
    }

    var isOwner: Bool { members.contains { $0.isSelf && $0.isOwner } }
    var hasOthers: Bool { members.count > 1 }

    func notificationsDenied() {
        status = "通知が許可されていません。設定アプリで通知を許可してください"
    }

    func registrationFailed(_ error: Error) {
        status = "端末の登録に失敗しました（\(error.localizedDescription)）"
    }

    /// トークンを受け取ったときと、名前を確定したときに呼ぶ。初回は端末を作り、以後は更新する
    func register(token newToken: String? = nil, name: String, done: String = "登録しました") async {
        if let newToken { token = newToken }
        guard let token else { return }
        // 起動時の一覧の更新と重なっても捨てないよう、連打よけの対象にしない
        await run(guarded: false) { [self] in
            let reg: Registration
            do {
                reg = try await call(Registration.self, api.register(token: token, name: name, as: credentials, production: Self.production))
            } catch where KaeruyoAPI.shouldReRegister(error, saved: credentials) {
                Keychain.delete()
                credentials = nil
                reg = try await call(Registration.self, api.register(token: token, name: name, as: nil, production: Self.production))
            }
            if let secret = reg.secret {
                let created = Credentials(id: reg.deviceId, secret: secret)
                try Keychain.save(created)
                credentials = created
            }
            try await reloadGroup()
            return done
        }
    }

    /// 画面に戻るたびに呼ぶ。利用者の操作と重なっても捨てないよう、連打よけの対象にしない
    func refresh() async {
        await run(guarded: false) { [self] in
            try await reloadGroup()
            return nil
        }
    }

    func send() async {
        await run { [self] in
            let r = try await call(SendResult.self, api.send(as: needCredentials()))
            let time = Date.now.formatted(date: .omitted, time: .shortened)
            return r.sent == 0 && r.skipped == 0 ? "ほかのメンバーがいません。招待QRで仲間を加えてください"
                : "\(r.sent)人に送りました（\(time)）" + (r.skipped > 0 ? "。\(r.skipped)人には届けられませんでした" : "")
        }
    }

    func createInvite() async {
        await run { [self] in
            invite = try await call(Invite.self, api.createInvite(as: needCredentials()))
            return nil
        }
    }

    func scanned(_ text: String) async {
        guard let code = KaeruyoAPI.inviteCode(from: text) else {
            status = "このQRは帰るよの招待ではありません"
            return
        }
        await run { [self] in
            pending = (code, try await call(InvitePreview.self, api.previewInvite(code: code, as: needCredentials())))
            return nil
        }
    }

    /// code は確認画面を出したときの値を渡す。画面を閉じると pending は先に消える
    func join(code: String) async {
        pending = nil
        await run { [self] in
            _ = try await call(MemberNames.self, api.join(code: code, as: needCredentials()))
            try await reloadGroup()
            return "グループに参加しました"
        }
    }

    func remove(_ member: Member) async {
        await run { [self] in
            _ = try await call(MemberNames.self, api.remove(memberID: member.id, as: needCredentials()))
            try await reloadGroup()
            return "\(member.name)さんを外しました"
        }
    }

    func leave() async {
        await run { [self] in
            _ = try await call(MemberNames.self, api.leave(as: needCredentials()))
            try await reloadGroup()
            return "グループを抜けました"
        }
    }

    /// 利用者の操作（guarded）は1つずつ流し、実行中の連打は無視する。登録と一覧の更新は何度流しても
    /// 結果が同じなので、連打よけの対象にせず busy にも触れない。失敗はサーバーの文言で status に出す
    private func run(guarded: Bool = true, _ op: @MainActor () async throws -> String?) async {
        if guarded {
            guard !busy else { return }
            busy = true
        }
        defer { if guarded { busy = false } }
        do {
            if let message = try await op() { status = message }
        } catch {
            status = error.localizedDescription
        }
    }

    private func reloadGroup() async throws {
        let latest = try await call(GroupList.self, api.group(as: needCredentials())).members
        // 招待QRを出している間に人が増えたら、その招待は使われたので閉じる
        if invite != nil, latest.count > members.count { invite = nil }
        members = latest
    }

    private func needCredentials() throws -> Credentials {
        guard let credentials else { throw URLError(.userAuthenticationRequired) }
        return credentials
    }

    private func call<T: Decodable>(_: T.Type, _ request: URLRequest) async throws -> T {
        let (data, response) = try await URLSession.shared.data(for: request)
        return try KaeruyoAPI.decode(T.self, data: data, status: (response as? HTTPURLResponse)?.statusCode ?? 0)
    }
}
