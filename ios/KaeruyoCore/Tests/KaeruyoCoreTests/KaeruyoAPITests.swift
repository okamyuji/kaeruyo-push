import Foundation
import Testing

@testable import KaeruyoCore

private let api = KaeruyoAPI(baseURL: URL(string: "https://example.test/prod")!, apiKey: "not-a-real-key")

private func jsonBody(_ request: URLRequest) throws -> [String: String] {
    try JSONDecoder().decode([String: String].self, from: #require(request.httpBody))
}

@Test func hexTokenFormatsEachByteAsTwoLowercaseDigits() {
    #expect(KaeruyoAPI.hexToken(Data([0x0a, 0xff, 0x00])) == "0aff00")
    #expect(KaeruyoAPI.hexToken(Data()) == "")
}

@Test func registerRequestPostsJSONWithAPIKey() throws {
    let req = api.registerRequest(token: "0aff")

    #expect(req.url?.absoluteString == "https://example.test/prod/devices")
    #expect(req.httpMethod == "POST")
    #expect(req.value(forHTTPHeaderField: "x-api-key") == "not-a-real-key")
    #expect(req.value(forHTTPHeaderField: "Content-Type") == "application/json")
    #expect(try jsonBody(req) == ["platform": "ios", "token": "0aff"])
}

@Test func sendRequestCarriesSenderAndName() throws {
    let req = try api.sendRequest(endpointArn: "arn:x", name: "ゆうじ \"\\")

    #expect(req.url?.absoluteString == "https://example.test/prod/kaeruyo")
    #expect(req.httpMethod == "POST")
    #expect(req.value(forHTTPHeaderField: "x-api-key") == "not-a-real-key")
    #expect(try jsonBody(req) == ["endpointArn": "arn:x", "name": "ゆうじ \"\\"])
}

@Test(arguments: [String(repeating: "a", count: 20), String(repeating: "😀", count: 20), "a"])
func validateNameAcceptsOneToTwentyCodePoints(name: String) throws {
    try KaeruyoAPI.validateName(name)
    _ = try api.sendRequest(endpointArn: "arn:x", name: name)
}

@Test(arguments: ["", String(repeating: "a", count: 21), String(repeating: "😀", count: 21)])
func validateNameRejectsOutsideOneToTwenty(name: String) {
    #expect(throws: KaeruyoError.invalidName) { try KaeruyoAPI.validateName(name) }
    #expect(throws: KaeruyoError.invalidName) { try api.sendRequest(endpointArn: "arn:x", name: name) }
}

@Test func validateNameCountsUnicodeScalarsLikeTheServer() throws {
    // "👨‍👩‍👧" is one grapheme but five Unicode scalars; the server counts scalars.
    let family = "👨‍👩‍👧"
    try KaeruyoAPI.validateName(String(repeating: family, count: 4))
    #expect(throws: KaeruyoError.invalidName) { try KaeruyoAPI.validateName(String(repeating: family, count: 5)) }
}

@Test func valueReturnsFieldOn200() throws {
    let data = Data(#"{"endpointArn":"arn:e"}"#.utf8)
    #expect(try KaeruyoAPI.value(from: data, status: 200, key: "endpointArn") == "arn:e")
}

@Test func valueThrowsServerMessageOnError() {
    let data = Data(#"{"error":"name must be 1-20 characters"}"#.utf8)
    #expect(throws: KaeruyoError.server(status: 400, message: "name must be 1-20 characters")) {
        try KaeruyoAPI.value(from: data, status: 400, key: "messageId")
    }
}

@Test func valueThrowsWhenBodyIsNotTheExpectedJSON() {
    #expect(throws: KaeruyoError.server(status: 502, message: "")) {
        try KaeruyoAPI.value(from: Data("<html>".utf8), status: 502, key: "messageId")
    }
    #expect(throws: KaeruyoError.server(status: 200, message: "")) {
        try KaeruyoAPI.value(from: Data("{}".utf8), status: 200, key: "messageId")
    }
}

@Test func statusBoundariesAroundSuccess() {
    let ok = Data(#"{"messageId":"m"}"#.utf8)
    #expect((try? KaeruyoAPI.value(from: ok, status: 299, key: "messageId")) == "m")
    #expect((try? KaeruyoAPI.value(from: ok, status: 199, key: "messageId")) == nil)
    #expect((try? KaeruyoAPI.value(from: ok, status: 300, key: "messageId")) == nil)
}

@Test func errorDescriptionsShowStatusAndServerMessage() {
    #expect(KaeruyoError.invalidName.localizedDescription == "名前が不正です")
    #expect(KaeruyoError.server(status: 400, message: "bad").localizedDescription == "HTTP 400: bad")
    #expect(KaeruyoError.server(status: 502, message: "").localizedDescription == "HTTP 502")
}
