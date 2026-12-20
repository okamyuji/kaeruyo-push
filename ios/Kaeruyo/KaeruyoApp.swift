import KaeruyoCore
import SwiftUI
import UIKit
import UserNotifications

@main
struct KaeruyoApp: App {
    @UIApplicationDelegateAdaptor private var delegate: AppDelegate
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            ContentView(model: delegate.model)
        }
        .onChange(of: phase) { _, now in
            // 離れている間の参加や削除を、戻ったときに一覧へ反映する
            if now == .active, delegate.model.credentials != nil { Task { await delegate.model.refresh() } }
        }
    }
}

@MainActor
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    let model = AppModel()

    func application(_ application: UIApplication, didFinishLaunchingWithOptions _: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        Task {
            let granted = (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) ?? false
            if granted {
                application.registerForRemoteNotifications()
            } else {
                model.notificationsDenied()
            }
        }
        return true
    }

    func application(_: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        let name = UserDefaults.standard.string(forKey: "name") ?? UIDevice.current.name
        Task { await model.register(token: KaeruyoAPI.hexToken(deviceToken), name: name) }
    }

    func application(_: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        model.registrationFailed(error)
    }

    // Without this, iOS drops notifications that arrive while the app is in the foreground.
    nonisolated func userNotificationCenter(_: UNUserNotificationCenter, willPresent _: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .sound]
    }
}
