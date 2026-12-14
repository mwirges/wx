import SwiftUI

@main
struct WxMacApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var appDelegate

    var body: some Scene {
        // Desk and Settings are AppDelegate NSWindows. This scene placeholder avoids
        // building an unreachable Settings scene (issue #81). ⌘, is on the wx menu.
        Settings {
            EmptyView()
        }
    }
}
