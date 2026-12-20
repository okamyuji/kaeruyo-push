import Foundation

public enum KaeruyoError: LocalizedError, Equatable {
    case invalidName
    case server(status: Int, message: String)

    /// 画面にそのまま出せる、次に何をすればよいかが分かる文言
    public var errorDescription: String? {
        switch self {
        case .invalidName: "名前は1〜\(KaeruyoAPI.maxName)文字で入れてください"
        case let .server(status, message): Self.describe(status: status, message: message)
        }
    }

    private static let byMessage = [
        "already a member": "すでにこのグループのメンバーです",
        "invalid invite code": "このQRは帰るよの招待ではありません",
        "group full": "グループは10人までです",
    ]

    private static let byStatus = [
        401: "端末の確認に失敗しました。アプリを開き直してください",
        403: "メンバーを外せるのは管理者だけです",
        404: "そのメンバーはもうグループにいません",
        409: "ほかの操作と重なりました。もう一度お試しください",
        410: "この招待は使えません。新しいQRを出してもらってください",
        429: "混み合っています。少し待ってからお試しください",
    ]

    private static func describe(status: Int, message: String) -> String {
        if let text = byMessage[message] ?? byStatus[status] { return text }
        return status == 400 ? "入力が正しくありません（\(message)）" : "通信に失敗しました（HTTP \(status)）"
    }
}

public struct Credentials: Codable, Equatable, Sendable {
    public let id: String
    public let secret: String

    public init(id: String, secret: String) {
        self.id = id
        self.secret = secret
    }
}

public struct Registration: Decodable, Equatable, Sendable {
    public let deviceId: String
    public let secret: String?
}

public struct Invite: Decodable, Equatable, Sendable, Identifiable {
    public let code: String
    public let expiresAt: Date
    public var id: String { code }
}

public struct InvitePreview: Decodable, Equatable, Sendable {
    public let inviterName: String
    public let members: [String]
    public let closesGroup: Bool
}

public struct MemberNames: Decodable, Equatable, Sendable {
    public let members: [String]
}

public struct Member: Decodable, Equatable, Sendable, Identifiable {
    public let id: String
    public let name: String
    public let platform: String
    public let isSelf: Bool
    public let isOwner: Bool

    enum CodingKeys: String, CodingKey {
        case id, name, platform
        case isSelf = "self"
        case isOwner = "owner"
    }
}

public struct GroupList: Decodable, Equatable, Sendable {
    public let members: [Member]
}

public struct SendResult: Decodable, Equatable, Sendable {
    public let sent: Int
    public let skipped: Int
}

/// kaeruyo-pushのAPIへの要求を組み立て、応答を読む。通信そのものは呼び出し側のURLSessionが行う
public struct KaeruyoAPI: Sendable {
    public static let maxName = 20
    /// 1人のときは帰るよを押せないので、その理由を画面に出す
    public static let aloneHint = "ほかのメンバーがいないので押せません。招待QRで仲間を加えてください"

    let baseURL: URL
    let apiKey: String

    public init(baseURL: URL, apiKey: String) {
        self.baseURL = baseURL
        self.apiKey = apiKey
    }

    public static func hexToken(_ token: Data) -> String {
        token.map { String(format: "%02x", $0) }.joined()
    }

    /// サーバーはUnicodeのコードポイント数で数えるので、書記素でなくunicodeScalarsで数える
    public static func validateName(_ name: String) throws {
        guard (1...maxName).contains(name.unicodeScalars.count) else { throw KaeruyoError.invalidName }
    }

    /// credentials が nil なら新しい端末として登録し、あれば名前とトークンを更新する。
    /// production はTestFlightのビルドで真にする。トークンはAPNsの本番の経路でしか使えない
    public func register(token: String, name: String, as credentials: Credentials?, production: Bool = false) throws -> URLRequest {
        try Self.validateName(name)
        // [String: String] always encodes, so this cannot fail.
        let body = try! JSONEncoder().encode(["platform": production ? "ios-production" : "ios", "token": token, "name": name])
        return request("POST", "devices", credentials, body: body)
    }

    public func createInvite(as c: Credentials) -> URLRequest { request("POST", "invites", c) }
    public func previewInvite(code: String, as c: Credentials) -> URLRequest { request("GET", "invites/\(code)", c) }
    public func join(code: String, as c: Credentials) -> URLRequest { request("POST", "invites/\(code)/join", c) }
    public func group(as c: Credentials) -> URLRequest { request("GET", "group", c) }
    public func remove(memberID: String, as c: Credentials) -> URLRequest { request("POST", "group/members/\(memberID)/remove", c) }
    public func leave(as c: Credentials) -> URLRequest { request("POST", "group/leave", c) }
    public func send(as c: Credentials) -> URLRequest { request("POST", "notifications", c) }

    /// 成功なら本文を T として読み、失敗ならサーバーの error の文言を持つエラーを投げる
    public static func decode<T: Decodable>(_: T.Type, data: Data, status: Int) throws -> T {
        guard (200..<300).contains(status) else {
            let message = (try? JSONDecoder().decode([String: String].self, from: data))?["error"] ?? ""
            throw KaeruyoError.server(status: status, message: message)
        }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .secondsSince1970
        return try decoder.decode(T.self, from: data)
    }

    /// サーバーがこの端末を消していたら（別の端末IDが同じトークンで登録した等）、新しい端末として登録し直す
    public static func shouldReRegister(_ error: Error, saved: Credentials?) -> Bool {
        guard case KaeruyoError.server(status: 401, _)? = error as? KaeruyoError else { return false }
        return saved != nil
    }

    public static func inviteURL(code: String) -> String { "kaeruyo://join?code=\(code)" }

    /// 読み取ったQRの文字列から招待コードを取り出す。帰るよの招待でなければ nil
    public static func inviteCode(from scanned: String) -> String? {
        guard let url = URLComponents(string: scanned), url.scheme == "kaeruyo", url.host == "join",
              let code = url.queryItems?.first(where: { $0.name == "code" })?.value,
              code.count == 26, code.allSatisfy({ ("A"..."Z").contains($0) || ("2"..."7").contains($0) })
        else { return nil }
        return code
    }

    private func request(_ method: String, _ path: String, _ credentials: Credentials?, body: Data? = nil) -> URLRequest {
        var req = URLRequest(url: baseURL.appending(path: path))
        req.httpMethod = method
        req.httpBody = body
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue(apiKey, forHTTPHeaderField: "x-api-key")
        if let credentials {
            req.setValue(credentials.id, forHTTPHeaderField: "x-device-id")
            req.setValue(credentials.secret, forHTTPHeaderField: "x-device-secret")
        }
        return req
    }
}
