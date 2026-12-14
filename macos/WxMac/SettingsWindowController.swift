import AppKit
import SwiftUI

/// Dedicated Settings window. SwiftUI `Settings` + `showSettingsWindow:` does not
/// present `MCPSettingsView` on this AppDelegate shell (issue #81).
@MainActor
final class SettingsWindowController: NSWindowController {
    convenience init(store: WeatherStore? = nil) {
        let hosting = NSHostingController(rootView: WxSettingsView(store: store))
        hosting.sizingOptions = []
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 600, height: 640),
            styleMask: [.titled, .closable, .miniaturizable, .resizable],
            backing: .buffered,
            defer: false
        )
        window.title = "Settings"
        window.identifier = NSUserInterfaceItemIdentifier("wx-settings-window")
        window.contentViewController = hosting
        window.minSize = NSSize(width: 560, height: 500)
        window.setContentSize(NSSize(width: 600, height: 640))
        if !window.setFrameUsingName("wxSettingsWindow") {
            window.center()
        }
        window.setFrameAutosaveName("wxSettingsWindow")
        self.init(window: window)
        // Closed window stays owned here so the next explicit open can order it front.
        window.isReleasedWhenClosed = false
    }

    /// Orders Settings in front. Callers must be an explicit user action
    /// (status-menu Settings…, the wx Settings menu item, or ⌘,).
    /// Do not call this from refresh, alerts, MCP restart, or location paths.
    func presentForUserAction() {
        guard let window else { return }
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
    }
}
