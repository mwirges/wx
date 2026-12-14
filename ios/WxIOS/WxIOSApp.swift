import SwiftUI
import UIKit

final class WxAppDelegate: NSObject, UIApplicationDelegate {
    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        BackgroundRefreshManager.register()
        return true
    }
}

@main
struct WxIOSApp: App {
    @UIApplicationDelegateAdaptor(WxAppDelegate.self) private var appDelegate
    @StateObject private var store = IOSStore()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            IOSRootView()
                .environmentObject(store)
                .preferredColorScheme(.dark)
                .task {
                    WxBridge.prepareCacheDir()
                    await store.boot()
                }
                .onChange(of: scenePhase) { _, phase in
                    store.noteForeground(phase == .active)
                    if phase == .background {
                        BackgroundRefreshManager.scheduleNextRefresh()
                    }
                }
        }
    }
}
