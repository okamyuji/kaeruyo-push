// 上げたビルドの処理が終わるのを待ち、TestFlightの外部グループに付けてベータ審査に出す。
// 外部グループには新しいビルドが自動で配られないため、これがないと90日で家族のアプリが切れる。
// DRY_RUN=1 なら読むだけで書き込まない
import CryptoKit
import Foundation

// Actions のログはパイプなので、待ちの表示がすぐ出るよう行ごとに書き出す
setvbuf(stdout, nil, _IOLBF, 0)

func env(_ name: String) -> String {
    guard let v = ProcessInfo.processInfo.environment[name], !v.isEmpty else {
        fail("環境変数 \(name) がありません")
    }
    return v
}

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

let keyPath = env("ASC_KEY_PATH")
let keyID = env("ASC_KEY_ID")
let issuerID = env("ASC_ISSUER_ID")
let bundleID = env("BUNDLE_ID")
let buildNumber = env("BUILD_NUMBER")
let groupName = env("BETA_GROUP")
let dryRun = ProcessInfo.processInfo.environment["DRY_RUN"] == "1"

let signer: P256.Signing.PrivateKey
do {
    let pem = try String(contentsOfFile: keyPath, encoding: .utf8)
    signer = try P256.Signing.PrivateKey(pemRepresentation: pem)
} catch {
    fail("APIキーを読めません: \(error)")
}

func base64url(_ data: Data) -> String {
    data.base64EncodedString().replacingOccurrences(of: "+", with: "-")
        .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
}

// トークンの有効期限は最長20分なので、待ちが長くなっても切れないよう要求ごとに作り直す
func token() -> String {
    let now = Int(Date().timeIntervalSince1970)
    let header = #"{"alg":"ES256","kid":"\#(keyID)","typ":"JWT"}"#
    let claims = #"{"iss":"\#(issuerID)","iat":\#(now),"exp":\#(now + 600),"aud":"appstoreconnect-v1"}"#
    let input = base64url(Data(header.utf8)) + "." + base64url(Data(claims.utf8))
    guard let signature = try? signer.signature(for: Data(input.utf8)) else { fail("署名に失敗しました") }
    return input + "." + base64url(signature.rawRepresentation)
}

@discardableResult
func request(_ method: String, _ path: String, query: [String: String] = [:], body: [String: Any]? = nil) -> [String: Any] {
    var components = URLComponents(string: "https://api.appstoreconnect.apple.com" + path)
    if !query.isEmpty { components?.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) } }
    guard let url = components?.url else { fail("URLが不正です: \(path)") }
    var req = URLRequest(url: url)
    req.httpMethod = method
    req.setValue("Bearer " + token(), forHTTPHeaderField: "Authorization")
    if let body {
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try? JSONSerialization.data(withJSONObject: body)
    }
    var result: (Data?, URLResponse?, Error?)
    let done = DispatchSemaphore(value: 0)
    URLSession.shared.dataTask(with: req) { result = ($0, $1, $2); done.signal() }.resume()
    done.wait()
    let (data, response, error) = result
    let status = (response as? HTTPURLResponse)?.statusCode ?? 0
    guard error == nil, (200..<300).contains(status) else {
        let detail = data.map { String(decoding: $0, as: UTF8.self) } ?? String(describing: error)
        fail("\(method) \(path) が失敗しました（\(status)）: \(detail)")
    }
    guard let data, !data.isEmpty else { return [:] }
    return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] ?? [:]
}

func items(_ json: [String: Any]) -> [[String: Any]] { json["data"] as? [[String: Any]] ?? [] }

guard let appID = items(request("GET", "/v1/apps", query: ["filter[bundleId]": bundleID])).first?["id"] as? String else {
    fail("Bundle ID \(bundleID) のアプリがありません")
}

let pollSeconds: UInt32 = 30
let maxPolls = 120
func waitForBuild(_ attempt: Int = 1) -> String {
    let build = items(request("GET", "/v1/builds", query: ["filter[app]": appID, "filter[version]": buildNumber])).first
    let attributes = build?["attributes"] as? [String: Any]
    let state = attributes?["processingState"] as? String ?? "未登録"
    if state == "VALID", let id = build?["id"] as? String { return id }
    if state == "FAILED" || state == "INVALID" { fail("ビルド \(buildNumber) の処理が \(state) で終わりました") }
    if attempt >= maxPolls { fail("ビルド \(buildNumber) の処理が終わりません（状態: \(state)）") }
    print("ビルド \(buildNumber) の処理を待っています（状態: \(state)）")
    sleep(pollSeconds)
    return waitForBuild(attempt + 1)
}
let buildID = waitForBuild()

let groups = items(request("GET", "/v1/apps/\(appID)/betaGroups", query: ["limit": "200"]))
guard let groupID = groups.first(where: { ($0["attributes"] as? [String: Any])?["name"] as? String == groupName })?["id"] as? String else {
    fail("TestFlightのグループ「\(groupName)」がありません")
}

if dryRun {
    print("DRY_RUN: ビルド \(buildNumber)（\(buildID)）をグループ「\(groupName)」（\(groupID)）に付けて審査に出します")
    exit(0)
}

request("POST", "/v1/betaGroups/\(groupID)/relationships/builds", body: ["data": [["type": "builds", "id": buildID]]])
request("POST", "/v1/betaAppReviewSubmissions", body: [
    "data": ["type": "betaAppReviewSubmissions", "relationships": ["build": ["data": ["type": "builds", "id": buildID]]]],
])
print("ビルド \(buildNumber) をグループ「\(groupName)」に付けて、ベータ審査に出しました")
