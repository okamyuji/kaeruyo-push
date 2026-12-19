import SwiftUI
import UIKit

struct ContentView: View {
    let model: AppModel
    @AppStorage("name") private var name = UIDevice.current.name

    var body: some View {
        VStack(spacing: 32) {
            TextField("名前", text: $name)
                .textFieldStyle(.roundedBorder)
                .font(.title2)
                .accessibilityLabel("通知に出す名前")

            Button {
                Task { await model.send(name: name) }
            } label: {
                Text("帰るよ")
                    .font(.largeTitle.bold())
                    .frame(maxWidth: .infinity, minHeight: 120)
            }
            .buttonStyle(.borderedProminent)
            .disabled(model.endpointArn == nil || model.sending)

            Text(model.status)
                .font(.body)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
        .padding(24)
    }
}
