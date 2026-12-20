import Foundation
import Testing

@testable import KaeruyoCore

private let api = KaeruyoAPI(baseURL: URL(string: "https://example.test/prod")!, apiKey: "not-a-real-key")
private let me = Credentials(id: "DEVICE", secret: "not-a-real-secret")
private let code = "ABCDEFGHIJKLMNOPQRSTUVW234"

private func jsonBody(_ request: URLRequest) throws -> [String: String] {
    try JSONDecoder().decode([String: String].self, from: #require(request.httpBody))
}

private func expectAuthenticated(_ req: URLRequest, _ method: String, _ path: String) {
    #expect(req.url?.absoluteString == "https://example.test/prod/" + path)
    #expect(req.httpMethod == method)
    #expect(req.value(forHTTPHeaderField: "x-api-key") == "not-a-real-key")
    #expect(req.value(forHTTPHeaderField: "x-device-id") == "DEVICE")
    #expect(req.value(forHTTPHeaderField: "x-device-secret") == "not-a-real-secret")
}

@Test func hexTokenFormatsEachByteAsTwoLowercaseDigits() {
    #expect(KaeruyoAPI.hexToken(Data([0x0a, 0xff, 0x00])) == "0aff00")
    #expect(KaeruyoAPI.hexToken(Data()) == "")
}

@Test func productionBuildsRegisterOnProductionAPNs() throws {
    let req = try api.register(token: "0aff", name: "とーちゃん", as: nil, production: true)

    #expect(try jsonBody(req) == ["platform": "ios-production", "token": "0aff", "name": "とーちゃん"])
}

@Test func firstRegistrationSendsNoDeviceHeaders() throws {
    let req = try api.register(token: "0aff", name: "ゆうじ \"\\", as: nil)

    #expect(req.url?.absoluteString == "https://example.test/prod/devices")
    #expect(req.httpMethod == "POST")
    #expect(req.value(forHTTPHeaderField: "x-api-key") == "not-a-real-key")
    #expect(req.value(forHTTPHeaderField: "Content-Type") == "application/json")
    #expect(req.value(forHTTPHeaderField: "x-device-id") == nil)
    #expect(req.value(forHTTPHeaderField: "x-device-secret") == nil)
    #expect(try jsonBody(req) == ["platform": "ios", "token": "0aff", "name": "ゆうじ \"\\"])
}

@Test func reRegistrationCarriesCredentials() throws {
    let req = try api.register(token: "0aff", name: "ゆうじ", as: me)
    expectAuthenticated(req, "POST", "devices")
}

@Test func authenticatedRequestsUseTheirRoutes() {
    expectAuthenticated(api.createInvite(as: me), "POST", "invites")
    expectAuthenticated(api.previewInvite(code: code, as: me), "GET", "invites/" + code)
    expectAuthenticated(api.join(code: code, as: me), "POST", "invites/\(code)/join")
    expectAuthenticated(api.group(as: me), "GET", "group")
    expectAuthenticated(api.remove(memberID: "M1", as: me), "POST", "group/members/M1/remove")
    expectAuthenticated(api.leave(as: me), "POST", "group/leave")
    expectAuthenticated(api.send(as: me), "POST", "notifications")
    #expect(api.group(as: me).httpBody == nil)
}

@Test(arguments: [String(repeating: "a", count: 20), String(repeating: "😀", count: 20), "a"])
func validateNameAcceptsOneToTwentyCodePoints(name: String) throws {
    try KaeruyoAPI.validateName(name)
    _ = try api.register(token: "0a", name: name, as: nil)
}

@Test(arguments: ["", String(repeating: "a", count: 21), String(repeating: "👨‍👩‍👧", count: 5)])
func validateNameRejectsOutOfRange(name: String) {
    #expect(throws: KaeruyoError.invalidName) { try api.register(token: "0a", name: name, as: nil) }
}

@Test func decodesEveryResponseShape() throws {
    let ok = 200
    let reg = try KaeruyoAPI.decode(Registration.self, data: Data(#"{"deviceId":"D","secret":"S"}"#.utf8), status: ok)
    #expect(reg == Registration(deviceId: "D", secret: "S"))
    let update = try KaeruyoAPI.decode(Registration.self, data: Data(#"{"deviceId":"D"}"#.utf8), status: ok)
    #expect(update.secret == nil)
    let inv = try KaeruyoAPI.decode(Invite.self, data: Data(#"{"code":"C","expiresAt":1766221800}"#.utf8), status: ok)
    #expect(inv.id == "C")
    #expect(inv == Invite(code: "C", expiresAt: Date(timeIntervalSince1970: 1_766_221_800)))
    let preview = try KaeruyoAPI.decode(InvitePreview.self, data: Data(#"{"inviterName":"A","members":["A","B"],"closesGroup":true}"#.utf8), status: ok)
    #expect(preview == InvitePreview(inviterName: "A", members: ["A", "B"], closesGroup: true))
    let names = try KaeruyoAPI.decode(MemberNames.self, data: Data(#"{"members":["A"]}"#.utf8), status: ok)
    #expect(names.members == ["A"])
    let group = try KaeruyoAPI.decode(GroupList.self, data: Data(#"{"members":[{"id":"1","name":"A","platform":"ios","self":true,"owner":false}]}"#.utf8), status: ok)
    #expect(group.members == [Member(id: "1", name: "A", platform: "ios", isSelf: true, isOwner: false)])
    let sent = try KaeruyoAPI.decode(SendResult.self, data: Data(#"{"sent":2,"skipped":1}"#.utf8), status: 299)
    #expect(sent == SendResult(sent: 2, skipped: 1))
}

@Test(arguments: [199, 300, 410])
func nonSuccessStatusThrowsServerError(status: Int) {
    #expect(throws: KaeruyoError.server(status: status, message: "invite unavailable")) {
        try KaeruyoAPI.decode(MemberNames.self, data: Data(#"{"error":"invite unavailable"}"#.utf8), status: status)
    }
}

@Test func errorWithoutJSONBodyStillCarriesStatus() {
    #expect(throws: KaeruyoError.server(status: 502, message: "")) {
        try KaeruyoAPI.decode(MemberNames.self, data: Data("Bad Gateway".utf8), status: 502)
    }
}

@Test func successWithWrongShapeThrowsDecodingError() {
    #expect(throws: DecodingError.self) {
        try KaeruyoAPI.decode(MemberNames.self, data: Data("{}".utf8), status: 200)
    }
}

@Test(arguments: [
    (KaeruyoError.invalidName, "名前は1〜20文字で入れてください"),
    (.server(status: 400, message: "already a member"), "すでにこのグループのメンバーです"),
    (.server(status: 400, message: "invalid invite code"), "このQRは帰るよの招待ではありません"),
    (.server(status: 400, message: "name must be 1-20 characters"), "入力が正しくありません（name must be 1-20 characters）"),
    (.server(status: 401, message: "unauthorized"), "端末の確認に失敗しました。アプリを開き直してください"),
    (.server(status: 403, message: "only the owner can remove members"), "メンバーを外せるのは管理者だけです"),
    (.server(status: 404, message: "member not found"), "そのメンバーはもうグループにいません"),
    (.server(status: 409, message: "group full"), "グループは10人までです"),
    (.server(status: 409, message: "conflict"), "ほかの操作と重なりました。もう一度お試しください"),
    (.server(status: 410, message: "invite unavailable"), "この招待は使えません。新しいQRを出してもらってください"),
    (.server(status: 429, message: ""), "混み合っています。少し待ってからお試しください"),
    (.server(status: 502, message: "upstream"), "通信に失敗しました（HTTP 502）"),
])
func errorsReadAsFriendlyJapanese(error: KaeruyoError, text: String) {
    #expect(error.errorDescription == text)
}

@Test func inviteQRRoundTrips() {
    #expect(KaeruyoAPI.inviteURL(code: code) == "kaeruyo://join?code=" + code)
    #expect(KaeruyoAPI.inviteCode(from: KaeruyoAPI.inviteURL(code: code)) == code)
}

@Test(arguments: [
    "https://join?code=ABCDEFGHIJKLMNOPQRSTUVW234",
    "kaeruyo://other?code=ABCDEFGHIJKLMNOPQRSTUVW234",
    "kaeruyo://join?id=ABCDEFGHIJKLMNOPQRSTUVW234",
    "kaeruyo://join?code=ABCDEFGHIJKLMNOPQRSTUVW23",
    "kaeruyo://join?code=ABCDEFGHIJKLMNOPQRSTUVW2345",
    "kaeruyo://join?code=abcdefghijklmnopqrstuvw234",
    "kaeruyo://join?code=ABCDEFGHIJKLMNOPQRSTUVW891",
    "ABCDEFGHIJKLMNOPQRSTUVW234",
    "",
])
func inviteCodeRejectsAnythingElse(scanned: String) {
    #expect(KaeruyoAPI.inviteCode(from: scanned) == nil)
}

@Test func reRegistersOnlyAfter401WithSavedCredentials() {
    let saved = Credentials(id: "d", secret: "s")
    #expect(KaeruyoAPI.shouldReRegister(KaeruyoError.server(status: 401, message: "unauthorized"), saved: saved))
    #expect(!KaeruyoAPI.shouldReRegister(KaeruyoError.server(status: 401, message: "unauthorized"), saved: nil))
    #expect(!KaeruyoAPI.shouldReRegister(KaeruyoError.server(status: 403, message: "x"), saved: saved))
    #expect(!KaeruyoAPI.shouldReRegister(KaeruyoError.invalidName, saved: saved))
    #expect(!KaeruyoAPI.shouldReRegister(URLError(.timedOut), saved: saved))
}
