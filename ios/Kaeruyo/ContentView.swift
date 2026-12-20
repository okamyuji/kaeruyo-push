import KaeruyoCore
import SwiftUI
import UIKit

struct ContentView: View {
    @Bindable var model: AppModel
    @AppStorage("name") private var name = UIDevice.current.name
    @State private var scanning = false
    @State private var removing: Member?
    @State private var confirmLeave = false

    var body: some View {
        List {
            Section {
                // 改行キーだけでは確定の操作が見えないので、押せるボタンも置く
                HStack {
                    TextField("名前", text: $name)
                        .font(.title2)
                        .accessibilityLabel("通知に出す名前")
                        .onSubmit { Task { await model.register(name: name) } }
                    Button("変更") { Task { await model.register(name: name) } }
                        .buttonStyle(.bordered)
                }
                Button {
                    Task { await model.send() }
                } label: {
                    Text("帰るよ")
                        .font(.largeTitle.bold())
                        .frame(maxWidth: .infinity, minHeight: 100)
                }
                .buttonStyle(.borderedProminent)
                .disabled(model.credentials == nil || model.busy)
            }

            Section("メンバー") {
                ForEach(model.members) { member in
                    HStack {
                        Text(member.name + (member.isSelf ? "（自分）" : ""))
                        if member.isOwner {
                            Image(systemName: "crown.fill").accessibilityLabel("オーナー")
                        }
                        Spacer()
                        if model.isOwner && !member.isSelf {
                            Button("外す", role: .destructive) { removing = member }
                        }
                    }
                }
            }

            Section {
                Button("招待QRを表示") { Task { await model.createInvite() } }
                Button("QRを読み取る") {
                    if QRScanner.isAvailable {
                        scanning = true
                    } else {
                        model.status = "カメラを使えません。設定アプリで帰るよのカメラを許可してください"
                    }
                }
                Button("グループを抜ける", role: .destructive) { confirmLeave = true }
                    .disabled(!model.hasOthers)
            }
            .disabled(model.credentials == nil || model.busy)

            Section {
                Text(model.status).foregroundStyle(.secondary)
            }
        }
        .refreshable { await model.refresh() }
        #if DEBUG
            // E2Eテスト（KaeruyoUITests）はカメラを使えないので、スキャナーが返す文字列を起動時の環境変数で渡す
            .task(id: model.credentials?.id) {
                if model.credentials != nil, let scanned = ProcessInfo.processInfo.environment["KAERUYO_E2E_SCAN"] {
                    await model.scanned(scanned)
                }
            }
        #endif
        .sheet(item: $model.invite) { InviteSheet(invite: $0) }
        .sheet(isPresented: $scanning) {
            QRScanner { text in
                scanning = false
                Task { await model.scanned(text) }
            }
            .ignoresSafeArea()
        }
        .confirmationDialog(joinTitle, isPresented: pendingShown, titleVisibility: .visible) {
            if let code = model.pending?.code {
                Button("参加する") { Task { await model.join(code: code) } }
            }
            Button("やめる", role: .cancel) { model.pending = nil }
        } message: {
            Text(joinMessage)
        }
        .confirmationDialog("\(removing?.name ?? "")さんをグループから外しますか", isPresented: removingShown, titleVisibility: .visible) {
            Button("外す", role: .destructive) {
                if let m = removing { Task { await model.remove(m) } }
            }
        }
        .confirmationDialog(model.isOwner ? "抜けるとグループは解散します" : "グループを抜けますか", isPresented: $confirmLeave, titleVisibility: .visible) {
            Button("抜ける", role: .destructive) { Task { await model.leave() } }
        }
    }

    private var joinTitle: String { "\(model.pending?.preview.inviterName ?? "")さんのグループに参加しますか" }

    private var joinMessage: String {
        guard let p = model.pending?.preview else { return "" }
        return "メンバー：" + p.members.joined(separator: "、") + (p.closesGroup ? "\n今のグループは解散します" : "")
    }

    private var pendingShown: Binding<Bool> {
        Binding(get: { model.pending != nil }, set: { if !$0 { model.pending = nil } })
    }

    private var removingShown: Binding<Bool> {
        Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })
    }
}
