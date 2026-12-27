import AppKit
import SwiftUI
import UserNotifications

/// Whether ordering the desk may take keyboard focus from another app.
enum DeskFocus {
    /// Launch, Dock reopen, and any path that is not an explicit desk request.
    /// Uses `orderFront` and never `activate(ignoringOtherApps:)`.
    case passive
    /// Status-menu Open Desk, app menus, notification click, and other explicit requests.
    case userRequested
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, UNUserNotificationCenterDelegate {
    let store = WeatherStore()
    private var statusController: StatusItemController?
    private var deskWindow: NSWindow?
    private var popoverQAWindow: NSWindow?
    private var openObserver: NSObjectProtocol?
    private var openRadarObserver: NSObjectProtocol?
    private var settingsObserver: NSObjectProtocol?
    private var keyMonitor: Any?
    private var settingsController: SettingsWindowController?

    func applicationDidFinishLaunching(_ notification: Notification) {
        // Full Mac app activation policy: displays system menu bar and Dock icon.
        NSApp.setActivationPolicy(.regular)
        NSApp.appearance = WxAppPreferences.appearance.nsAppearance
        if let icon = NSImage(named: "AppIcon") ?? Bundle.main.image(forResource: "AppIcon") ?? Bundle.main.path(forResource: "AppIcon", ofType: "icns").flatMap({ NSImage(contentsOfFile: $0) }) {
            NSApp.applicationIconImage = icon
        }
        DispatchQueue.main.async { [weak self] in
            self?.installMainMenu()
        }

        // Set up native severe weather notifications. UI tests skip the system prompt.
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        let openRadarAction = UNNotificationAction(
            identifier: WeatherStore.openRadarNotificationActionID,
            title: "Open Radar",
            options: [.foreground]
        )
        let viewAdvisoryAction = UNNotificationAction(
            identifier: WeatherStore.viewAdvisoryNotificationActionID,
            title: "View Advisory",
            options: [.foreground]
        )
        let severeCategory = UNNotificationCategory(
            identifier: WeatherStore.severeNotificationCategoryID,
            actions: [openRadarAction, viewAdvisoryAction],
            intentIdentifiers: [],
            options: []
        )
        center.setNotificationCategories([severeCategory])
        if ProcessInfo.processInfo.environment["WX_UI_TEST"] != "1" {
            center.requestAuthorization(options: [.alert, .sound, .badge]) { granted, error in
                if let error {
                    print("[UserNotifications] Authorization error: \(error.localizedDescription)")
                }
            }
        }

        let status = StatusItemController(store: store)
        status.install()
        statusController = status

        openObserver = NotificationCenter.default.addObserver(
            forName: .wxOpenDeskWindow,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in self?.showDeskWindow(focus: .userRequested) }
        }

        openRadarObserver = NotificationCenter.default.addObserver(
            forName: .wxOpenDeskRadar,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                self?.store.selectedDeskTab = .radar
                self?.showDeskWindow(focus: .userRequested)
                if self?.store.radarImage == nil {
                    await self?.store.refreshRadar()
                }
            }
        }

        settingsObserver = NotificationCenter.default.addObserver(
            forName: .wxOpenSettings,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                self?.presentSettingsForUserAction()
            }
        }

        store.start()
        if ProcessInfo.processInfo.environment["WX_DESK_TAB"] == "radar" {
            store.selectedDeskTab = .radar
            Task { await store.refreshRadar() }
        }
        // Launch shows the desk without ignoringOtherApps. A frontmost app keeps the keyboard.
        showDeskWindow(focus: .passive)
        if ProcessInfo.processInfo.environment["WX_QA_POPOVER"] == "1" {
            showPopoverQAWindow()
        }
        installRadarKeyboardMonitor()
        MCPServerSupervisor.shared.startIfEnabled()
    }

    private func installRadarKeyboardMonitor() {
        keyMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            guard let self else { return event }
            guard let desk = self.deskWindow, desk.isKeyWindow else { return event }
            guard self.store.selectedDeskTab == .radar else { return event }
            if desk.firstResponder is NSText {
                return event
            }
            let disallowed: NSEvent.ModifierFlags = [.command, .option, .control]
            guard event.modifierFlags.intersection(disallowed).isEmpty else { return event }

            switch event.keyCode {
            case 49: // Space
                self.store.toggleLoop()
                return nil
            case 123: // Left Arrow
                self.store.stepFrameBackward()
                return nil
            case 124: // Right Arrow
                self.store.stepFrameForward()
                return nil
            default:
                return event
            }
        }
    }

    // ── UNUserNotificationCenterDelegate ──────────────────────────────────────────

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        // Present banner and sound even when the app is in the foreground
        completionHandler([.banner, .sound, .badge])
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse,
        withCompletionHandler completionHandler: @escaping () -> Void
    ) {
        let actionID = response.actionIdentifier
        Task { @MainActor [weak self] in
            guard let self else { return }
            if actionID == WeatherStore.openRadarNotificationActionID {
                self.store.selectedDeskTab = .radar
                self.showDeskWindow(focus: .userRequested)
                if self.store.radarImage == nil {
                    await self.store.refreshRadar()
                }
            } else {
                self.store.selectedDeskTab = .weather
                self.showDeskWindow(focus: .userRequested)
            }
        }
        completionHandler()
    }

    func applicationWillTerminate(_ notification: Notification) {
        MCPServerSupervisor.shared.stopForQuit()
        store.stop()
        statusController?.tearDown()
        if let keyMonitor {
            NSEvent.removeMonitor(keyMonitor)
            self.keyMonitor = nil
        }
        if let openObserver {
            NotificationCenter.default.removeObserver(openObserver)
        }
        if let openRadarObserver {
            NotificationCenter.default.removeObserver(openRadarObserver)
        }
        if let settingsObserver {
            NotificationCenter.default.removeObserver(settingsObserver)
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !flag {
            // Dock reopen. The system already decided activation. Do not steal with ignoringOtherApps.
            showDeskWindow(focus: .passive)
        }
        return true
    }

    // ── Full Standard macOS Main Menu Bar ──────────────────────────────────────────

    private func installMainMenu() {
        let mainMenu = NSMenu()

        // 1. wx Application Menu
        let appMenuItem = NSMenuItem()
        let appMenu = NSMenu(title: "wx")
        let aboutItem = NSMenuItem(title: "About wx", action: #selector(showAbout(_:)), keyEquivalent: "")
        aboutItem.target = self
        appMenu.addItem(aboutItem)
        appMenu.addItem(.separator())

        let settingsItem = NSMenuItem(title: "Settings…", action: #selector(openSettings(_:)), keyEquivalent: ",")
        settingsItem.target = self
        appMenu.addItem(settingsItem)
        appMenu.addItem(.separator())

        let servicesItem = NSMenuItem(title: "Services", action: nil, keyEquivalent: "")
        let servicesMenu = NSMenu(title: "Services")
        servicesItem.submenu = servicesMenu
        NSApp.servicesMenu = servicesMenu
        appMenu.addItem(servicesItem)
        appMenu.addItem(.separator())

        let hideItem = NSMenuItem(title: "Hide wx", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        appMenu.addItem(hideItem)

        let hideOthersItem = NSMenuItem(title: "Hide Others", action: #selector(NSApplication.hideOtherApplications(_:)), keyEquivalent: "h")
        hideOthersItem.keyEquivalentModifierMask = [.command, .option]
        appMenu.addItem(hideOthersItem)

        let showAllItem = NSMenuItem(title: "Show All", action: #selector(NSApplication.unhideAllApplications(_:)), keyEquivalent: "")
        appMenu.addItem(showAllItem)
        appMenu.addItem(.separator())

        let quitItem = NSMenuItem(title: "Quit wx", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        appMenu.addItem(quitItem)
        appMenuItem.submenu = appMenu
        mainMenu.addItem(appMenuItem)

        // 2. File Menu
        let fileMenuItem = NSMenuItem()
        let fileMenu = NSMenu(title: "File")
        let openDeskItem = NSMenuItem(title: "Open Desk Window", action: #selector(showDeskWindowAction(_:)), keyEquivalent: "d")
        openDeskItem.target = self
        fileMenu.addItem(openDeskItem)

        let refreshItem = NSMenuItem(title: "Refresh Telemetry", action: #selector(refreshAction(_:)), keyEquivalent: "r")
        refreshItem.target = self
        fileMenu.addItem(refreshItem)

        let refreshAllItem = NSMenuItem(title: "Refresh All Telemetry", action: #selector(refreshAllAction(_:)), keyEquivalent: "r")
        refreshAllItem.keyEquivalentModifierMask = [.command, .option]
        refreshAllItem.target = self
        fileMenu.addItem(refreshAllItem)
        fileMenu.addItem(.separator())

        let closeItem = NSMenuItem(title: "Close Window", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        fileMenu.addItem(closeItem)
        fileMenuItem.submenu = fileMenu
        mainMenu.addItem(fileMenuItem)

        // 3. Edit Menu (Standard Responder shortcuts for text fields)
        let editMenuItem = NSMenuItem()
        let editMenu = NSMenu(title: "Edit")
        editMenu.addItem(withTitle: "Undo", action: Selector(("undo:")), keyEquivalent: "z")
        let redoItem = NSMenuItem(title: "Redo", action: Selector(("redo:")), keyEquivalent: "Z")
        editMenu.addItem(redoItem)
        editMenu.addItem(.separator())
        editMenu.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        editMenu.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        editMenu.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        editMenu.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        editMenu.addItem(.separator())
        let findItem = NSMenuItem(title: "Find Location…", action: #selector(focusLocationSearchAction(_:)), keyEquivalent: "f")
        findItem.target = self
        editMenu.addItem(findItem)
        editMenuItem.submenu = editMenu
        mainMenu.addItem(editMenuItem)

        // 4. View Menu
        let viewMenuItem = NSMenuItem()
        let viewMenu = NSMenu(title: "View")
        let toggleSidebarItem = NSMenuItem(title: "Toggle Sidebar", action: #selector(toggleSidebarAction(_:)), keyEquivalent: "s")
        toggleSidebarItem.keyEquivalentModifierMask = [.command, .control]
        toggleSidebarItem.target = self
        viewMenu.addItem(toggleSidebarItem)
        viewMenu.addItem(.separator())

        let dualModeItem = NSMenuItem(title: "Tactical", action: #selector(selectDualTab(_:)), keyEquivalent: "1")
        dualModeItem.target = self
        viewMenu.addItem(dualModeItem)

        let weatherModeItem = NSMenuItem(title: "Surface", action: #selector(selectWeatherTab(_:)), keyEquivalent: "2")
        weatherModeItem.target = self
        viewMenu.addItem(weatherModeItem)

        let radarModeItem = NSMenuItem(title: "Radar", action: #selector(selectRadarTab(_:)), keyEquivalent: "3")
        radarModeItem.target = self
        viewMenu.addItem(radarModeItem)

        let outlooksModeItem = NSMenuItem(title: "Outlooks", action: #selector(selectOutlooksTab(_:)), keyEquivalent: "4")
        outlooksModeItem.target = self
        viewMenu.addItem(outlooksModeItem)

        let chaseModeItem = NSMenuItem(title: "Chase", action: #selector(selectChaseTab(_:)), keyEquivalent: "5")
        chaseModeItem.target = self
        viewMenu.addItem(chaseModeItem)

        let climateModeItem = NSMenuItem(title: "Climate", action: #selector(selectClimateTab(_:)), keyEquivalent: "6")
        climateModeItem.target = self
        viewMenu.addItem(climateModeItem)

        let tropicsModeItem = NSMenuItem(title: "Tropics", action: #selector(selectTropicsTab(_:)), keyEquivalent: "7")
        tropicsModeItem.target = self
        viewMenu.addItem(tropicsModeItem)

        let gridModeItem = NSMenuItem(title: "Grid", action: #selector(selectGridTab(_:)), keyEquivalent: "8")
        gridModeItem.target = self
        viewMenu.addItem(gridModeItem)
        viewMenu.addItem(.separator())

        let imperialItem = NSMenuItem(title: "Units: Imperial (°F)", action: #selector(setUnitsImperial(_:)), keyEquivalent: "")
        imperialItem.target = self
        viewMenu.addItem(imperialItem)

        let metricItem = NSMenuItem(title: "Units: Metric (°C)", action: #selector(setUnitsMetric(_:)), keyEquivalent: "")
        metricItem.target = self
        viewMenu.addItem(metricItem)
        viewMenu.addItem(.separator())

        let radarProductsMenuItem = NSMenuItem(title: "Radar Product", action: nil, keyEquivalent: "")
        let radarProductsSubmenu = NSMenu(title: "Radar Product")
        let products: [(String, String)] = [
            ("composite-reflectivity", "Composite Reflectivity"),
            ("base-reflectivity", "Base Reflectivity"),
            ("echo-tops", "Echo Tops"),
            ("precip-type", "Precipitation Type")
        ]
        for (id, name) in products {
            let item = NSMenuItem(title: name, action: #selector(selectRadarProductAction(_:)), keyEquivalent: "")
            item.target = self
            item.representedObject = id
            radarProductsSubmenu.addItem(item)
        }
        radarProductsMenuItem.submenu = radarProductsSubmenu
        viewMenu.addItem(radarProductsMenuItem)
        viewMenu.addItem(.separator())

        let recenterItem = NSMenuItem(title: "Recenter Radar Array", action: #selector(recenterRadarAction(_:)), keyEquivalent: "l")
        recenterItem.target = self
        viewMenu.addItem(recenterItem)
        viewMenu.addItem(.separator())

        let locationItem = NSMenuItem(title: "Use Current Location", action: #selector(useCurrentLocationAction(_:)), keyEquivalent: "L")
        locationItem.keyEquivalentModifierMask = [.command, .shift]
        locationItem.target = self
        viewMenu.addItem(locationItem)

        let favsMenuItem = NSMenuItem(title: "Favorite & Recent Locations", action: nil, keyEquivalent: "")
        let favsSubmenu = NSMenu(title: "Favorite Locations")
        favsSubmenu.delegate = self
        favsMenuItem.submenu = favsSubmenu
        viewMenu.addItem(favsMenuItem)

        viewMenuItem.submenu = viewMenu
        mainMenu.addItem(viewMenuItem)

        // 5. Window Menu
        let windowMenuItem = NSMenuItem()
        let windowMenu = NSMenu(title: "Window")
        let minItem = NSMenuItem(title: "Minimize", action: #selector(NSWindow.performMiniaturize(_:)), keyEquivalent: "m")
        windowMenu.addItem(minItem)
        let zoomItem = NSMenuItem(title: "Zoom", action: #selector(NSWindow.performZoom(_:)), keyEquivalent: "")
        windowMenu.addItem(zoomItem)
        windowMenu.addItem(.separator())
        let frontItem = NSMenuItem(title: "Bring All to Front", action: #selector(NSApplication.arrangeInFront(_:)), keyEquivalent: "")
        windowMenu.addItem(frontItem)
        windowMenuItem.submenu = windowMenu
        mainMenu.addItem(windowMenuItem)
        NSApp.windowsMenu = windowMenu

        // 6. Help Menu
        let helpMenuItem = NSMenuItem()
        let helpMenu = NSMenu(title: "Help")
        let helpDocs = NSMenuItem(title: "NWS Meteorological Documentation", action: #selector(openNWSHelp(_:)), keyEquivalent: "")
        helpDocs.target = self
        helpMenu.addItem(helpDocs)
        helpMenuItem.submenu = helpMenu
        mainMenu.addItem(helpMenuItem)
        NSApp.helpMenu = helpMenu

        NSApp.mainMenu = mainMenu
    }

    // ── Menu Action Handlers ──────────────────────────────────────────────────────

    @objc private func showAbout(_ sender: Any?) {
        let alert = NSAlert()
        alert.messageText = "wx — Advanced Meteorological Console"
        let version = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.1.0"
        let build = Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1"
        alert.informativeText = "Version \(version) (Build \(build))\n\nHigh-Resolution MRMS Doppler Radar & Surface Telemetry\nNational Weather Service (NWS) & NOAA MRMS Array"
        alert.alertStyle = .informational
        if let icon = NSApp.applicationIconImage {
            alert.icon = icon
        }
        alert.addButton(withTitle: "Acknowledge")
        alert.runModal()
    }

    /// wx → Settings… and ⌘,. `showSettingsWindow:` does not present on this shell.
    @objc private func openSettings(_ sender: Any?) {
        presentSettingsForUserAction()
    }

    /// Status-menu Settings… posts `.wxOpenSettings`, which also lands here.
    /// Activation happens only inside this user-action path.
    private func presentSettingsForUserAction() {
        if settingsController == nil {
            settingsController = SettingsWindowController(store: store)
        }
        settingsController?.presentForUserAction()
    }

    @objc private func showDeskWindowAction(_ sender: Any?) {
        showDeskWindow(focus: .userRequested)
    }

    @objc private func focusLocationSearchAction(_ sender: Any?) {
        showDeskWindow(focus: .userRequested)
        NotificationCenter.default.post(name: .wxFocusLocationSearch, object: nil)
    }

    @objc private func toggleSidebarAction(_ sender: Any?) {
        showDeskWindow(focus: .userRequested)
        NotificationCenter.default.post(name: .wxToggleSidebar, object: nil)
    }

    @objc private func refreshAction(_ sender: Any?) {
        Task {
            await store.refreshActiveSurface()
        }
    }

    @objc private func refreshAllAction(_ sender: Any?) {
        Task {
            await store.refreshAll()
        }
    }

    @objc private func selectDualTab(_ sender: Any?) {
        store.selectedDeskTab = .dual
        showDeskWindow(focus: .userRequested)
        if store.radarImage == nil && !store.isRadarLoading {
            Task { await store.refreshRadar() }
        }
    }

    @objc private func selectWeatherTab(_ sender: Any?) {
        store.selectedDeskTab = .weather
        showDeskWindow(focus: .userRequested)
        if store.briefingPayload == nil && !store.isBriefingLoading {
            Task { await store.refreshBriefing() }
        }
        if store.windowReport == nil && !store.isWindowLoading {
            Task { await store.refreshWindow() }
        }
    }

    @objc private func selectRadarTab(_ sender: Any?) {
        store.selectedDeskTab = .radar
        showDeskWindow(focus: .userRequested)
        if store.radarImage == nil && !store.isRadarLoading {
            Task { await store.refreshRadar() }
        }
    }

    @objc private func selectOutlooksTab(_ sender: Any?) {
        store.selectedDeskTab = .outlooks
        showDeskWindow(focus: .userRequested)
        if store.cpcPayload == nil && !store.isCPCLoading {
            Task { await store.refreshCPC() }
        }
    }

    @objc private func selectChaseTab(_ sender: Any?) {
        store.selectedDeskTab = .chase
        showDeskWindow(focus: .userRequested)
        if store.chasePayload == nil && !store.isChaseLoading {
            Task { await store.refreshChase() }
        }
    }

    @objc private func selectClimateTab(_ sender: Any?) {
        store.selectedDeskTab = .climate
        showDeskWindow(focus: .userRequested)
        if store.historyPayload == nil && !store.isHistoryLoading {
            Task { await store.refreshHistory() }
        }
        if store.climatePayload == nil && !store.isClimateLoading {
            Task { await store.refreshClimate() }
        }
    }

    @objc private func selectTropicsTab(_ sender: Any?) {
        store.selectedDeskTab = .tropics
        showDeskWindow(focus: .userRequested)
        if store.tropicsPayload == nil && !store.isTropicsLoading {
            Task { await store.refreshTropics() }
        }
    }

    @objc private func selectGridTab(_ sender: Any?) {
        store.selectedDeskTab = .grid
        showDeskWindow(focus: .userRequested)
        if store.gridCards.isEmpty && !store.isGridLoading {
            Task { await store.refreshGrid() }
        }
    }

    @objc private func setUnitsImperial(_ sender: Any?) {
        store.units = "imperial"
        Task { await store.applyLocationAndUnits() }
    }

    @objc private func setUnitsMetric(_ sender: Any?) {
        store.units = "metric"
        Task { await store.applyLocationAndUnits() }
    }

    @objc private func recenterRadarAction(_ sender: Any?) {
        store.selectedDeskTab = .radar
        showDeskWindow(focus: .userRequested)
        Task { await store.recenterRadar() }
    }

    @objc private func selectRadarProductAction(_ sender: NSMenuItem) {
        if let productId = sender.representedObject as? String {
            store.selectedRadarProduct = productId
            Task { await store.refreshRadar() }
        }
    }

    @objc private func openNWSHelp(_ sender: Any?) {
        if let url = URL(string: "https://www.weather.gov/documentation/services-web-api") {
            NSWorkspace.shared.open(url)
        }
    }

    @objc private func useCurrentLocationAction(_ sender: Any?) {
        store.useCurrentLocation()
    }

    @objc private func selectFavoriteAction(_ sender: NSMenuItem) {
        if let loc = sender.representedObject as? String {
            store.selectLocation(loc)
        }
    }

    @objc private func clearRecentsAction(_ sender: Any?) {
        store.clearRecents()
    }

    // ── Window Management ─────────────────────────────────────────────────────────

    func showDeskWindow(focus: DeskFocus = .passive) {
        // Activation policy is set once at launch. Repeating it here can activate the app.
        store.deskWindowOpen = true
        if let deskWindow {
            orderDesk(deskWindow, focus: focus)
            return
        }
        let hosting = NSHostingController(rootView: DeskWindowView().environmentObject(store))
        hosting.sizingOptions = []
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1180, height: 760),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered,
            defer: false
        )
        window.minSize = NSSize(width: 520, height: 600)
        window.title = "wx"
        window.titleVisibility = .hidden
        window.titlebarAppearsTransparent = true
        window.isMovableByWindowBackground = true
        window.backgroundColor = .clear
        window.contentViewController = hosting
        window.setContentSize(NSSize(width: 1180, height: 760))
        window.delegate = self
        if !window.setFrameUsingName("wxDeskWindowV3") {
            window.center()
        }
        window.setFrameAutosaveName("wxDeskWindowV3")
        window.isReleasedWhenClosed = false
        deskWindow = window
        orderDesk(window, focus: focus)

        if store.selectedDeskTab == .dual || store.selectedDeskTab == .radar {
            if store.radarImage == nil && !store.isRadarLoading {
                Task { await store.refreshRadar() }
            }
        }
    }

    /// User requests take key focus. Launch, reopen, and background orders do not.
    private func orderDesk(_ window: NSWindow, focus: DeskFocus) {
        switch focus {
        case .userRequested:
            window.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
        case .passive:
            // Visible in our window list only. No ignoringOtherApps, so another
            // frontmost app keeps the keyboard and stays in front.
            // makeKey only when we are already active (the user launched us, or
            // the Dock click already focused us) so ⌘W works without a steal.
            window.orderFront(nil)
            if NSApp.isActive {
                window.makeKey()
            }
        }
    }

    func windowWillClose(_ notification: Notification) {
        guard let window = notification.object as? NSWindow, window === deskWindow else { return }
        store.deskWindowOpen = false
        store.isLoopPlaying = false
        store.stopLoopTimer()
        deskWindow = nil
    }

    /// Env-gated (`WX_QA_POPOVER=1`) fixed 420×620 surface matching menu popover — for QA screenshots only.
    func showPopoverQAWindow() {
        if let popoverQAWindow {
            popoverQAWindow.makeKeyAndOrderFront(nil)
            return
        }
        let hosting = NSHostingController(rootView: PopoverView().environmentObject(store))
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 420, height: 620),
            styleMask: [.titled, .closable],
            backing: .buffered,
            defer: false
        )
        window.title = "wx Popover QA"
        window.contentViewController = hosting
        window.setContentSize(NSSize(width: 420, height: 620))
        window.center()
        window.isReleasedWhenClosed = false
        window.makeKeyAndOrderFront(nil)
        popoverQAWindow = window
    }
}

// MARK: - NSMenuItemValidation

extension AppDelegate: NSMenuItemValidation {
    func validateMenuItem(_ menuItem: NSMenuItem) -> Bool {
        if let productId = menuItem.representedObject as? String {
            menuItem.state = (store.selectedRadarProduct == productId) ? .on : .off
            return true
        }
        if menuItem.action == #selector(refreshAction(_:)) || menuItem.action == #selector(refreshAllAction(_:)) {
            return !store.isActiveTabRefreshing
        }
        if menuItem.action == #selector(selectDualTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .dual) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectWeatherTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .weather) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectRadarTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .radar) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectOutlooksTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .outlooks) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectChaseTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .chase) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectClimateTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .climate) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectTropicsTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .tropics) ? .on : .off
            return true
        }
        if menuItem.action == #selector(selectGridTab(_:)) {
            menuItem.state = (store.selectedDeskTab == .grid) ? .on : .off
            return true
        }
        if menuItem.action == #selector(setUnitsImperial(_:)) {
            menuItem.state = (store.units == "imperial") ? .on : .off
            return true
        }
        if menuItem.action == #selector(setUnitsMetric(_:)) {
            menuItem.state = (store.units == "metric") ? .on : .off
            return true
        }
        if menuItem.action == #selector(useCurrentLocationAction(_:)) {
            return !store.isLocating
        }
        return true
    }
}

// MARK: - NSMenuDelegate

extension AppDelegate: NSMenuDelegate {
    func menuNeedsUpdate(_ menu: NSMenu) {
        if menu.title == "Favorite Locations" {
            menu.removeAllItems()
            store.reloadConfig()

            if store.favorites.isEmpty {
                let empty = NSMenuItem(title: "No Favorites Configured", action: nil, keyEquivalent: "")
                empty.isEnabled = false
                menu.addItem(empty)
            } else {
                for fav in store.favorites {
                    let item = NSMenuItem(
                        title: "★ \(fav.name) (\(fav.value))",
                        action: #selector(selectFavoriteAction(_:)),
                        keyEquivalent: ""
                    )
                    item.target = self
                    item.representedObject = fav.value
                    if store.locationInput.caseInsensitiveCompare(fav.value) == .orderedSame ||
                       store.locationInput.caseInsensitiveCompare(fav.name) == .orderedSame {
                        item.state = .on
                    }
                    menu.addItem(item)
                }
            }

            if !store.recentLocations.isEmpty {
                menu.addItem(.separator())
                let recentHeader = NSMenuItem(title: "Recent Locations", action: nil, keyEquivalent: "")
                recentHeader.isEnabled = false
                menu.addItem(recentHeader)

                for recent in store.recentLocations {
                    let item = NSMenuItem(
                        title: recent,
                        action: #selector(selectFavoriteAction(_:)),
                        keyEquivalent: ""
                    )
                    item.target = self
                    item.representedObject = recent
                    if store.locationInput.caseInsensitiveCompare(recent) == .orderedSame {
                        item.state = .on
                    }
                    menu.addItem(item)
                }

                menu.addItem(.separator())
                let clearItem = NSMenuItem(title: "Clear Recent History", action: #selector(clearRecentsAction(_:)), keyEquivalent: "")
                clearItem.target = self
                menu.addItem(clearItem)
            }
        }
    }
}

