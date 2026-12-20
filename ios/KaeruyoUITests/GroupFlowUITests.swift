import KaeruyoCore
import XCTest

private let partnerName = "E2E相手"
private let timeout: TimeInterval = 20

/// デプロイ済みのAPIを相手に、QRを読んでから参加、送信、脱退までを画面の操作で通す。
/// 相手役の端末はテストがAPIで登録する。カメラは使わず、スキャナーが返す文字列を起動時の環境変数で渡す
final class GroupFlowUITests: XCTestCase {
    private lazy var api: KaeruyoAPI = {
        let info = Bundle(for: Self.self)
        let url = URL(string: info.object(forInfoDictionaryKey: "KaeruyoAPIURL") as! String)!
        return KaeruyoAPI(baseURL: url, apiKey: info.object(forInfoDictionaryKey: "KaeruyoAPIKey") as! String)
    }()

    @MainActor
    func testJoinsPartnersGroupSendsAndLeaves() async throws {
        // 固定の偽トークンで登録するので、何度流しても同じSNSエンドポイントを使い回す
        let reg = try await Self.call(Registration.self, api.register(token: String(repeating: "e2", count: 32), name: partnerName, as: nil))
        let partner = Credentials(id: reg.deviceId, secret: reg.secret!)
        let invite = try await Self.call(Invite.self, api.createInvite(as: partner))

        let app = XCUIApplication()
        app.launchEnvironment["KAERUYO_E2E_SCAN"] = KaeruyoAPI.inviteURL(code: invite.code)
        app.launch()

        let join = app.buttons["参加する"]
        XCTAssertTrue(join.waitForExistence(timeout: timeout), "確認画面が出ない")
        join.tap()
        XCTAssertTrue(app.staticTexts["グループに参加しました"].waitForExistence(timeout: timeout))
        XCTAssertTrue(app.staticTexts[partnerName].exists)

        app.buttons["帰るよ"].tap()
        let sent = app.staticTexts.containing(NSPredicate(format: "label BEGINSWITH '1人に送りました'")).firstMatch
        XCTAssertTrue(sent.waitForExistence(timeout: timeout))

        app.buttons["グループを抜ける"].tap()
        app.buttons["抜ける"].tap()
        XCTAssertTrue(app.staticTexts["グループを抜けました"].waitForExistence(timeout: timeout))
        XCTAssertFalse(app.staticTexts[partnerName].exists)
    }

    private nonisolated static func call<T: Decodable>(_: T.Type, _ request: URLRequest) async throws -> T {
        let (data, response) = try await URLSession.shared.data(for: request)
        return try KaeruyoAPI.decode(T.self, data: data, status: (response as? HTTPURLResponse)?.statusCode ?? 0)
    }
}
