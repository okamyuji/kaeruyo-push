import Foundation

public enum KaeruyoError: LocalizedError, Equatable {
    case invalidName
    case server(status: Int, message: String)

    public var errorDescription: String? {
        switch self {
        case .invalidName: "名前が不正です"
        case let .server(status, message): message.isEmpty ? "HTTP \(status)" : "HTTP \(status): \(message)"
        }
    }
}

/// kaeruyo-pushのAPIへの要求を組み立て、応答を読む。通信そのものは呼び出し側のURLSessionが行う
public struct KaeruyoAPI: Sendable {
    public static let maxName = 20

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

    public func registerRequest(token: String) -> URLRequest {
        post("devices", ["platform": "ios", "token": token])
    }

    public func sendRequest(endpointArn: String, name: String) throws -> URLRequest {
        try Self.validateName(name)
        return post("kaeruyo", ["endpointArn": endpointArn, "name": name])
    }

    /// 成功なら本文の key の値を返し、失敗ならサーバーの error の文言を持つエラーを投げる
    public static func value(from data: Data, status: Int, key: String) throws -> String {
        let body = (try? JSONDecoder().decode([String: String].self, from: data)) ?? [:]
        guard (200..<300).contains(status), let value = body[key] else {
            throw KaeruyoError.server(status: status, message: body["error"] ?? "")
        }
        return value
    }

    private func post(_ path: String, _ body: [String: String]) -> URLRequest {
        var req = URLRequest(url: baseURL.appending(path: path))
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue(apiKey, forHTTPHeaderField: "x-api-key")
        // [String: String] always encodes, so this cannot fail.
        req.httpBody = try! JSONEncoder().encode(body)
        return req
    }
}
