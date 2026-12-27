import AppKit
import SwiftUI

@MainActor
final class StatusItemController: NSObject, NSMenuItemValidation {
    private var statusItem: NSStatusItem?
    private var popover: NSPopover?
    private var statusMenu: NSMenu?
    private let store: WeatherStore
    private var updateObserver: NSObjectProtocol?

    init(store: WeatherStore) {
        self.store = store
        super.init()
    }

    func install() {
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        statusItem = item
        if let button = item.button {
            button.target = self
            button.action = #selector(statusItemClick(_:))
            button.sendAction(on: [.leftMouseUp, .rightMouseUp])
        }

        statusMenu = buildMenu()

        let pop = NSPopover()
        pop.behavior = .transient
        pop.contentSize = WxTheme.popoverSize(for: store.menuBarFormat)
        pop.contentViewController = NSHostingController(rootView: PopoverView().environmentObject(store))
        popover = pop

        updateObserver = NotificationCenter.default.addObserver(
            forName: .wxWeatherDidUpdate,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor in
                self?.refreshButton()
                self?.updatePopoverSize()
            }
        }
        // UI tests cannot click the status item without XCTest activating the app,
        // and that activation orders the desk forward by itself. The test posts
        // this name instead, which runs the same togglePopover path.
        if ProcessInfo.processInfo.environment["WX_UI_TEST"] == "1" {
            DistributedNotificationCenter.default().addObserver(
                self,
                selector: #selector(uiTestTogglePopover(_:)),
                name: .wxUITestTogglePopover,
                object: nil,
                suspensionBehavior: .deliverImmediately
            )
        }
        refreshButton()
    }

    func tearDown() {
        if ProcessInfo.processInfo.environment["WX_UI_TEST"] == "1" {
            DistributedNotificationCenter.default().removeObserver(self)
        }
        if let updateObserver {
            NotificationCenter.default.removeObserver(updateObserver)
        }
        popover?.performClose(nil)
        if let statusItem {
            NSStatusBar.system.removeStatusItem(statusItem)
        }
        statusItem = nil
        popover = nil
        statusMenu = nil
    }

    // ── Hazard Alert Pip ─────────────────────────────────────────────────────────

    /// Steady mark while a hazard is active. No timer.
    private var pipGlyph: String {
        if store.hasActiveWarning {
            return "▲ "
        } else if store.hasActiveWatchOrAdvisory {
            return "◆ "
        }
        return ""
    }

    private var pipSymbolName: String? {
        if store.hasActiveWarning {
            return "exclamationmark.triangle.fill"
        } else if store.hasActiveWatchOrAdvisory {
            return "exclamationmark.circle"
        }
        return nil
    }

    // ── Status Item Rendering ───────────────────────────────────────────────────

    private func refreshButton() {
        guard let button = statusItem?.button else { return }

        if store.errorMessage != nil && store.payload?.conditions == nil {
            button.image = NSImage(systemSymbolName: "exclamationmark.icloud", accessibilityDescription: "wx unavailable")
            button.imagePosition = .imageLeading
            button.title = " --"
            button.setAccessibilityLabel("wx unavailable")
            return
        }

        let pip = pipGlyph
        let hazardDesc: String? = store.hasActiveWarning
            ? "Weather warning"
            : (store.hasActiveWatchOrAdvisory ? "Weather watch" : nil)
        let a11yLabel: String = store.hasActiveWarning
            ? "wx warning \(store.displayTemp)"
            : (store.hasActiveWatchOrAdvisory ? "wx watch \(store.displayTemp)" : "wx \(store.displayTemp)")

        switch store.menuBarFormat {
        case .compact:
            button.image = pipSymbolName.flatMap { NSImage(systemSymbolName: $0, accessibilityDescription: hazardDesc) }
            button.imagePosition = .imageLeading
            button.title = button.image == nil ? store.displayTemp : " \(store.displayTemp)"

        case .standard:
            let symbol = pipSymbolName ?? store.statusSymbol
            button.image = NSImage(systemSymbolName: symbol, accessibilityDescription: hazardDesc ?? "wx")
            button.imagePosition = .imageLeading
            button.title = " \(store.displayTemp)"

        case .tactical:
            button.image = pipSymbolName.flatMap { NSImage(systemSymbolName: $0, accessibilityDescription: hazardDesc) }
            button.imagePosition = .imageLeading
            button.title = button.image == nil ? "\(pip)\(store.tacticalStatusText)" : " \(store.tacticalStatusText)"
        }
        button.setAccessibilityLabel(a11yLabel)
    }

    // ── Dropdown Menu ───────────────────────────────────────────────────────────

    private func buildMenu() -> NSMenu {
        let menu = NSMenu()

        // 1. Active Location Header
        if let current = store.payload?.conditions?.location {
            let activeItem = NSMenuItem(
                title: "Active · \(current) (\(store.displayTemp))",
                action: nil,
                keyEquivalent: ""
            )
            activeItem.isEnabled = false
            menu.addItem(activeItem)
            menu.addItem(.separator())
        }

        // 2. Command Grid / Pinned Locations Header
        let gridHeader = NSMenuItem(title: "Pinned Stations", action: nil, keyEquivalent: "")
        gridHeader.isEnabled = false
        menu.addItem(gridHeader)

        let cards = store.gridCards
        if cards.isEmpty {
            let emptyItem = NSMenuItem(title: "  No pinned locations (add in Command Grid)", action: nil, keyEquivalent: "")
            emptyItem.isEnabled = false
            menu.addItem(emptyItem)
        } else {
            for card in cards {
                let isCurrent = (store.locationInput.caseInsensitiveCompare(card.locationKey) == .orderedSame) ||
                    (store.payload?.conditions?.location?.caseInsensitiveCompare(card.displayName) == .orderedSame)

                let cardItem = NSMenuItem()
                let hostingView = NSHostingView(
                    rootView: MenuBarGridCardView(
                        card: card,
                        units: store.units,
                        isCurrent: isCurrent,
                        onSelect: { [weak self] in
                            self?.selectLocation(card.locationKey)
                        }
                    )
                )
                hostingView.frame = NSRect(x: 0, y: 0, width: 300, height: 44)
                cardItem.view = hostingView
                cardItem.representedObject = card.locationKey
                cardItem.target = self
                cardItem.action = #selector(didSelectPinnedLocationItem(_:))
                menu.addItem(cardItem)
            }
        }

        let manageGrid = NSMenuItem(title: "Manage Command Grid...", action: #selector(openCommandGrid(_:)), keyEquivalent: "g")
        manageGrid.keyEquivalentModifierMask = [.command]
        manageGrid.target = self
        menu.addItem(manageGrid)

        menu.addItem(.separator())

        // 3. Menu Bar Format Submenu
        let formatMenu = NSMenu(title: "Menu Bar Format")
        for fmt in MenuBarFormat.allCases {
            let item = NSMenuItem(title: fmt.displayName, action: #selector(selectMenuBarFormatItem(_:)), keyEquivalent: "")
            item.target = self
            item.representedObject = fmt
            item.state = (store.menuBarFormat == fmt) ? .on : .off
            formatMenu.addItem(item)
        }
        let formatParent = NSMenuItem(title: "Menu Bar Format", action: nil, keyEquivalent: "")
        formatParent.submenu = formatMenu
        menu.addItem(formatParent)

        menu.addItem(.separator())

        // 4. Open Desk
        let openDesk = NSMenuItem(
            title: "Open Desk Window",
            action: #selector(openDesk(_:)),
            keyEquivalent: "d"
        )
        openDesk.keyEquivalentModifierMask = [.command]
        openDesk.target = self
        menu.addItem(openDesk)

        // 5. Refresh Telemetry
        let refreshItem = NSMenuItem(
            title: "Refresh Telemetry",
            action: #selector(refreshAllTelemetry(_:)),
            keyEquivalent: "r"
        )
        refreshItem.keyEquivalentModifierMask = [.command]
        refreshItem.target = self
        menu.addItem(refreshItem)

        // ⌘, stays on the app menu. This popup only opens Settings on click.
        let settings = NSMenuItem(
            title: "Settings…",
            action: #selector(openSettings(_:)),
            keyEquivalent: ""
        )
        settings.target = self
        settings.identifier = NSUserInterfaceItemIdentifier("wx.status.settings")
        settings.setAccessibilityIdentifier("wx.status.settings")
        menu.addItem(settings)

        menu.addItem(.separator())

        // 6. Quit
        let quit = NSMenuItem(
            title: "Quit wx",
            action: #selector(quitWx(_:)),
            keyEquivalent: "q"
        )
        quit.keyEquivalentModifierMask = [.command]
        quit.target = self
        menu.addItem(quit)

        return menu
    }

    // ── Interaction Actions ─────────────────────────────────────────────────────

    @objc private func statusItemClick(_ sender: Any?) {
        guard let event = NSApp.currentEvent else {
            togglePopover(sender)
            return
        }
        switch event.type {
        case .rightMouseUp:
            showStatusMenu()
        default:
            togglePopover(sender)
        }
    }

    private func showStatusMenu() {
        guard let button = statusItem?.button else { return }
        popover?.performClose(nil)
        statusMenu = buildMenu()
        guard let menu = statusMenu else { return }
        let point = NSPoint(x: button.bounds.midX, y: button.bounds.maxY + 2)
        menu.popUp(positioning: nil, at: point, in: button)
    }

    @objc private func uiTestTogglePopover(_ notification: Notification) {
        togglePopover(nil)
    }

    @objc private func togglePopover(_ sender: Any?) {
        guard let button = statusItem?.button, let popover else { return }
        if popover.isShown {
            popover.performClose(sender)
        } else {
            updatePopoverSize()
            popover.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
            // Do not activate. The desk stays AXMain while another app is frontmost,
            // and activating the app orders that desk forward. The HUD is the status item only.
        }
    }

    private func updatePopoverSize() {
        guard let popover else { return }
        let target = WxTheme.popoverSize(for: store.menuBarFormat)
        if popover.contentSize != target {
            popover.contentSize = target
        }
    }

    private func selectLocation(_ locationKey: String) {
        statusMenu?.cancelTracking()
        popover?.performClose(nil)
        store.selectLocation(locationKey)
    }

    @objc private func didSelectPinnedLocationItem(_ sender: NSMenuItem) {
        guard let key = sender.representedObject as? String else { return }
        selectLocation(key)
    }

    @objc private func openCommandGrid(_ sender: Any?) {
        statusMenu?.cancelTracking()
        popover?.performClose(nil)
        store.selectedDeskTab = .grid
        NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
    }

    @objc private func selectMenuBarFormatItem(_ sender: NSMenuItem) {
        guard let format = sender.representedObject as? MenuBarFormat else { return }
        store.setMenuBarFormat(format)
        refreshButton()
    }

    @objc private func refreshAllTelemetry(_ sender: Any?) {
        Task {
            await store.refreshActiveSurface()
        }
    }

    func validateMenuItem(_ menuItem: NSMenuItem) -> Bool {
        if menuItem.action == #selector(refreshAllTelemetry(_:)) {
            return !store.isActiveTabRefreshing
        }
        return true
    }

    @objc private func openDesk(_ sender: Any?) {
        popover?.performClose(nil)
        NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
    }

    @objc private func openSettings(_ sender: Any?) {
        statusMenu?.cancelTracking()
        popover?.performClose(nil)
        NotificationCenter.default.post(name: .wxOpenSettings, object: nil)
    }

    @objc private func quitWx(_ sender: Any?) {
        NSApp.terminate(nil)
    }
}

extension Notification.Name {
    /// WX_UI_TEST only. Posted cross-process so the HUD opens without XCTest activating wx.
    static let wxUITestTogglePopover = Notification.Name("wx.uitest.togglePopover")
}

// ── Dropdown Menu Quick Preview Card ──────────────────────────────────────────

struct MenuBarGridCardView: View {
    let card: LocationGridCardData
    let units: String
    let isCurrent: Bool
    let onSelect: () -> Void

    @State private var isHovered = false

    private var tempString: String {
        guard let c = card.payload?.conditions else { return "--" }
        if units == "metric" {
            if let t = c.temperatureC { return String(format: "%.0f°", t) }
        } else {
            if let t = c.temperatureF { return String(format: "%.0f°", t) }
        }
        return "--"
    }

    private var symbol: String {
        ConditionSymbol.resolvedSystemName(for: card.payload)
    }

    private var isNight: Bool {
        ConditionSymbol.isNight(for: card.payload)
    }

    private var resolvedDescription: String? {
        ConditionSymbol.resolvedDescription(for: card.payload)
    }

    private var windString: String {
        guard let c = card.payload?.conditions else { return "" }
        let speed: String
        if units == "metric" {
            guard let w = c.windKph else { return "" }
            speed = String(format: "%.0fkm/h", w)
        } else {
            guard let w = c.windMph else { return "" }
            speed = String(format: "%.0fmph", w)
        }
        let arrow = WeatherStore.windArrow(for: c.windDirection)
        return "\(arrow)\(speed)"
    }

    private var alertBadge: (text: String, color: Color)? {
        guard let alerts = card.payload?.alerts, !alerts.isEmpty else { return nil }
        if alerts.contains(where: { $0.isWarning }) {
            return ("WARN", WxTheme.snwRed)
        } else if alerts.contains(where: { $0.isWatch || $0.isAdvisory }) {
            return ("WATCH", WxTheme.snwAmber)
        }
        return nil
    }

    var body: some View {
        Button(action: onSelect) {
            HStack(spacing: 8) {
                // Current station active dot
                if isCurrent {
                    Circle()
                        .fill(WxTheme.snwCyan)
                        .frame(width: 5, height: 5)
                        .shadow(color: WxTheme.snwCyan.opacity(0.8), radius: 2)
                } else {
                    Circle()
                        .fill(WxTheme.snwSilver.opacity(0.3))
                        .frame(width: 5, height: 5)
                }

                // Station / Location Name
                VStack(alignment: .leading, spacing: 1) {
                    Text(card.displayName)
                        .font(.system(size: 11, weight: isCurrent ? .bold : .medium, design: .rounded))
                        .foregroundStyle(isCurrent ? WxGlassTheme.cyan : WxGlassTheme.textPrimary)
                        .lineLimit(1)

                    if let desc = resolvedDescription, !desc.isEmpty {
                        Text(desc)
                            .font(.system(size: 11))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                            .lineLimit(1)
                    }
                }

                Spacer(minLength: 4)

                // Warning / Watch Badge
                if let badge = alertBadge {
                    HStack(spacing: 3) {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .font(.system(size: 11))
                        Text(badge.text)
                            .font(.system(size: 11, weight: .semibold))
                    }
                    .foregroundStyle(badge.color)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(badge.color.opacity(0.16), in: Capsule())
                    .overlay(Capsule().strokeBorder(badge.color.opacity(0.45), lineWidth: 1))
                }

                // Wind Telemetry
                if !windString.isEmpty {
                    Text(windString)
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }

                // Weather Symbol + Temp
                HStack(spacing: 4) {
                    if card.isLoading && card.payload == nil {
                        ProgressView().controlSize(.mini).tint(WxGlassTheme.cyan)
                    } else {
                        Image(systemName: symbol)
                            .font(.system(size: 12))
                            .symbolRenderingMode(.hierarchical)
                            .foregroundStyle(ConditionSymbol.tint(for: symbol, isNight: isNight))
                        Text(tempString)
                            .font(.system(size: 12, weight: .bold, design: .rounded))
                            .monospacedDigit()
                            .foregroundStyle(WxGlassTheme.textPrimary)
                    }
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(
                isHovered
                    ? WxGlassTheme.activityFill
                    : (isCurrent ? WxGlassTheme.surfaceGrouped : Color.clear),
                in: RoundedRectangle(cornerRadius: 8, style: .continuous)
            )
            .overlay(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .strokeBorder(
                        isCurrent ? WxGlassTheme.cyan.opacity(0.45) : (isHovered ? WxGlassTheme.surfaceDivider : .clear),
                        lineWidth: 1
                    )
            )
            .padding(.horizontal, 4)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering in
            isHovered = hovering
        }
    }
}
