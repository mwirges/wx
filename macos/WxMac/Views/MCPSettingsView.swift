import AppKit
import ServiceManagement
import SwiftUI

struct WxSettingsView: View {
    var store: WeatherStore? = nil

    var body: some View {
        TabView {
            GeneralSettingsView(store: store)
                .tabItem {
                    Label("General", systemImage: "gearshape")
                }

            MCPSettingsView()
                .tabItem {
                    Label("MCP", systemImage: "network")
                }
        }
        .frame(minWidth: 560, minHeight: 520)
        .padding(8)
    }
}

struct GeneralSettingsView: View {
    var store: WeatherStore? = nil

    @State private var launchAtLogin = false
    @State private var loginStatusNote = ""
    @State private var defaultLocation = ""
    @State private var savedDefaultLocation = ""
    @State private var units = "imperial"
    @State private var provider = ""
    @State private var appearance: WxAppearance = .system
    @State private var menuBarFormat: MenuBarFormat = .standard
    @State private var weatherIntervalSeconds: TimeInterval = 300
    @State private var radarIntervalSeconds: TimeInterval = 120
    @State private var notificationsEnabled = true
    @State private var alertFilter: WxAlertSeverityFilter = .warningsOnly
    @State private var ready = false
    @State private var saveNote = ""
    @FocusState private var defaultLocationFocused: Bool

    private static var isUITest: Bool {
        ProcessInfo.processInfo.environment["WX_UI_TEST"] == "1"
    }

    var body: some View {
        Form {
            Section {
                Picker("Appearance", selection: $appearance) {
                    ForEach(WxAppearance.allCases) { mode in
                        Text(mode.label).tag(mode)
                    }
                }
                .accessibilityIdentifier("settings-appearance")

                Picker("Menu Bar Style", selection: $menuBarFormat) {
                    ForEach(MenuBarFormat.allCases) { fmt in
                        Text(fmt.displayName).tag(fmt)
                    }
                }
                .accessibilityIdentifier("settings-menubar-format")
            } header: {
                Text("Appearance & Menu Bar")
            }

            Section {
                Toggle("Launch wx at Login", isOn: $launchAtLogin)
                    .accessibilityIdentifier("settings-launch-at-login")
                if !loginStatusNote.isEmpty {
                    Text(loginStatusNote)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
            } header: {
                Text("Startup")
            }

            Section {
                TextField("Default Location", text: $defaultLocation, prompt: Text("City, ST, ZIP, or blank for auto").foregroundStyle(WxGlassTheme.textMuted))
                    .focused($defaultLocationFocused)
                    .accessibilityIdentifier("settings-default-location")
                    .onSubmit {
                        guard ready else { return }
                        applyGeneralConfig(refreshWeather: true)
                    }
                    .onChange(of: defaultLocationFocused) { _, isFocused in
                        guard ready, !isFocused, defaultLocation != savedDefaultLocation else { return }
                        applyGeneralConfig(refreshWeather: true)
                    }

                Picker("Units", selection: $units) {
                    Text("Imperial (°F, mph)").tag("imperial")
                    Text("Metric (°C, km/h)").tag("metric")
                }
                .accessibilityIdentifier("settings-units")

                Picker("Weather Provider", selection: $provider) {
                    Text("Auto (NWS for US, Open-Meteo global)").tag("")
                    Text("NWS (National Weather Service)").tag("nws")
                    Text("Open-Meteo").tag("openmeteo")
                }
                .accessibilityIdentifier("settings-provider")

                if !saveNote.isEmpty {
                    Text(saveNote)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
            } header: {
                Text("Location & Units")
            }

            Section {
                Picker("Weather Refresh", selection: $weatherIntervalSeconds) {
                    Text("Every 2 minutes").tag(TimeInterval(120))
                    Text("Every 5 minutes").tag(TimeInterval(300))
                    Text("Every 10 minutes").tag(TimeInterval(600))
                    Text("Every 15 minutes").tag(TimeInterval(900))
                    Text("Every 30 minutes").tag(TimeInterval(1800))
                }
                .accessibilityIdentifier("settings-weather-interval")

                Picker("Radar Refresh (when visible)", selection: $radarIntervalSeconds) {
                    Text("Every 1 minute").tag(TimeInterval(60))
                    Text("Every 2 minutes").tag(TimeInterval(120))
                    Text("Every 5 minutes").tag(TimeInterval(300))
                    Text("Every 10 minutes").tag(TimeInterval(600))
                }
                .accessibilityIdentifier("settings-radar-interval")
            } header: {
                Text("Background Polling")
            }

            Section {
                Toggle("Severe weather desktop notifications", isOn: $notificationsEnabled)
                    .accessibilityIdentifier("settings-notifications-toggle")

                Picker("Alert Severity Filter", selection: $alertFilter) {
                    ForEach(WxAlertSeverityFilter.allCases) { f in
                        Text(f.label).tag(f)
                    }
                }
                .disabled(!notificationsEnabled)
                .accessibilityIdentifier("settings-alert-filter")
            } header: {
                Text("Alerts & Notifications")
            }
        }
        .formStyle(.grouped)
        .onAppear(perform: load)
        .onChange(of: appearance) { _, newValue in
            guard ready else { return }
            if let store {
                store.setAppearance(newValue)
            } else {
                WxAppPreferences.appearance = newValue
                NSApp?.appearance = newValue.nsAppearance
            }
        }
        .onChange(of: menuBarFormat) { _, newValue in
            guard ready else { return }
            if let store {
                store.setMenuBarFormat(newValue)
            } else {
                WxConfig.setMenuBarFormat(newValue.rawValue)
            }
        }
        .onChange(of: launchAtLogin) { _, newValue in
            guard ready else { return }
            applyLaunchAtLogin(newValue)
        }
        .onChange(of: units) { _, _ in
            guard ready else { return }
            applyGeneralConfig(refreshWeather: true)
        }
        .onChange(of: provider) { _, _ in
            guard ready else { return }
            applyGeneralConfig(refreshWeather: true)
        }
        .onChange(of: weatherIntervalSeconds) { _, newValue in
            guard ready else { return }
            WxAppPreferences.weatherRefreshSeconds = newValue
            store?.reloadPreferencesAndRestartTimers()
        }
        .onChange(of: radarIntervalSeconds) { _, newValue in
            guard ready else { return }
            WxAppPreferences.radarRefreshSeconds = newValue
            store?.reloadPreferencesAndRestartTimers()
        }
        .onChange(of: notificationsEnabled) { _, _ in
            guard ready else { return }
            applyGeneralConfig(refreshWeather: false)
        }
        .onChange(of: alertFilter) { _, newValue in
            guard ready else { return }
            WxAppPreferences.alertSeverityFilter = newValue
        }
    }

    private func load() {
        ready = false
        let cfg = WxConfig.load()
        defaultLocation = cfg.defaultLocation ?? ""
        savedDefaultLocation = defaultLocation
        units = (cfg.units == "metric") ? "metric" : "imperial"
        provider = cfg.provider ?? ""
        notificationsEnabled = cfg.notifications ?? true
        weatherIntervalSeconds = WxAppPreferences.weatherRefreshSeconds
        radarIntervalSeconds = WxAppPreferences.radarRefreshSeconds
        alertFilter = WxAppPreferences.alertSeverityFilter
        appearance = store?.appearance ?? WxAppPreferences.appearance
        if let store {
            menuBarFormat = store.menuBarFormat
        } else if let raw = cfg.menuBarFormat, let parsed = MenuBarFormat(rawValue: raw.lowercased()) {
            menuBarFormat = parsed
        } else {
            menuBarFormat = .standard
        }
        if !Self.isUITest {
            launchAtLogin = (SMAppService.mainApp.status == .enabled)
        }
        saveNote = ""
        DispatchQueue.main.async {
            ready = true
        }
    }

    private func applyLaunchAtLogin(_ enabled: Bool) {
        guard !Self.isUITest else { return }
        do {
            if enabled {
                try SMAppService.mainApp.register()
            } else {
                try SMAppService.mainApp.unregister()
            }
            loginStatusNote = ""
        } catch {
            loginStatusNote = error.localizedDescription
            launchAtLogin = (SMAppService.mainApp.status == .enabled)
        }
    }

    private func applyGeneralConfig(refreshWeather: Bool) {
        do {
            try WxConfig.updateGeneralSettings(
                defaultLocation: defaultLocation,
                units: units,
                provider: provider,
                notifications: notificationsEnabled
            )
            savedDefaultLocation = defaultLocation
            saveNote = "Saved"
            if let store {
                store.units = units
                if refreshWeather {
                    let cleanLoc = defaultLocation.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !cleanLoc.isEmpty {
                        store.locationInput = cleanLoc
                    }
                    Task {
                        await store.applyLocationAndUnits(persistDefaultLocation: !cleanLoc.isEmpty, recordRecent: false)
                    }
                }
            }
        } catch {
            saveNote = error.localizedDescription
        }
    }
}

enum MCPEndpoint {
    static let defaultPort = 9742

    static func url(host: String, port: Int) -> String {
        "http://\(host):\(port)/mcp"
    }

    static func addLine(host: String, port: Int) -> String {
        "grok mcp add --transport http wx \(url(host: host, port: port))"
    }

    static func addLineWithHeader(host: String, port: Int, token: String) -> String {
        "\(addLine(host: host, port: port)) --header \"Authorization: Bearer \(token)\""
    }
}

struct MCPSettingsView: View {
    @ObservedObject private var supervisor = MCPServerSupervisor.shared
    @State private var enabled = false
    @State private var requireToken = false
    @State private var selectedHost = "127.0.0.1"
    @State private var ready = false
    @State private var copyNote = ""

    var body: some View {
        Form {
            Section {
                Toggle("Local MCP server", isOn: $enabled)
                    .accessibilityIdentifier("mcp-enabled-toggle")
                LabeledContent("Status") {
                    Text(statusTitle)
                        .accessibilityIdentifier("mcp-status")
                }
                Text(supervisor.statusDetail)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .accessibilityIdentifier("mcp-status-detail")
            } header: {
                Text("MCP")
            } footer: {
                Text("Off until you turn it on. The server listens on 127.0.0.1 only and stops when you turn it off or quit wx.")
            }

            Section {
                Picker("Host", selection: $selectedHost) {
                    Text("127.0.0.1").tag("127.0.0.1")
                    Text("localhost").tag("localhost")
                }
                .pickerStyle(.segmented)
                .accessibilityIdentifier("mcp-host-picker")

                LabeledContent("Endpoint") {
                    Text(MCPEndpoint.url(host: selectedHost, port: port))
                        .font(.system(.body, design: .monospaced))
                        .textSelection(.enabled)
                        .accessibilityIdentifier("mcp-url")
                }

                Toggle("Require token", isOn: $requireToken)
                    .accessibilityIdentifier("mcp-require-token")

                Text(previewCommand)
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .accessibilityIdentifier("mcp-command-preview")

                HStack(spacing: 10) {
                    Button("Copy Setup Command") {
                        copySetupCommand()
                    }
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("mcp-copy-command")

                    if !copyNote.isEmpty {
                        Text(copyNote)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                    }
                }
            } header: {
                Text("Setup")
            } footer: {
                Text("Off by default, so grok mcp add works with no header. On a shared Mac, turn on Require token; the token is stored in a mode 0600 file next to config and is not shown here.")
            }

            if supervisor.phase == .error {
                Button("Retry") {
                    supervisor.setEnabled(true)
                }
            }
        }
        .formStyle(.grouped)
        .frame(minWidth: 540, minHeight: 460)
        .padding(8)
        .onAppear(perform: load)
        .onChange(of: enabled) { _, newValue in
            guard ready else { return }
            WxConfig.updateMCP { $0.enabled = newValue }
            supervisor.setEnabled(newValue)
            copyNote = ""
        }
        .onChange(of: requireToken) { _, newValue in
            guard ready else { return }
            applyRequireToken(newValue)
        }
    }

    private var previewCommand: String {
        let base = MCPEndpoint.addLine(host: selectedHost, port: port)
        return requireToken ? "\(base) --header \"Authorization: Bearer <token>\"" : base
    }

    private var statusTitle: String {
        switch supervisor.phase {
        case .stopped:
            return "Stopped"
        case .running:
            return "Running"
        case .restarting:
            return "Restarting"
        case .error:
            return "Error"
        }
    }

    private var port: Int {
        supervisor.port == 0 ? MCPEndpoint.defaultPort : supervisor.port
    }

    private func load() {
        let mcp = WxConfig.load().mcp
        enabled = mcp?.enabled ?? false
        requireToken = mcp?.requireToken ?? false
        DispatchQueue.main.async {
            ready = true
        }
    }

    private func applyRequireToken(_ on: Bool) {
        if on {
            do {
                _ = try WxConfig.ensureMCPToken()
                WxConfig.updateMCP { $0.requireToken = true }
            } catch {
                copyNote = error.localizedDescription
                requireToken = false
                return
            }
        } else {
            WxConfig.updateMCP { $0.requireToken = false }
        }
        copyNote = ""
        if enabled {
            supervisor.restartForConfigChange()
        }
    }

    private func copySetupCommand() {
        if requireToken {
            do {
                let token = try WxConfig.readMCPToken()
                paste(
                    MCPEndpoint.addLineWithHeader(host: selectedHost, port: port, token: token),
                    note: "Copied command with Authorization header."
                )
            } catch {
                copyNote = error.localizedDescription
            }
        } else {
            paste(
                MCPEndpoint.addLine(host: selectedHost, port: port),
                note: "Copied setup command."
            )
        }
    }

    private func paste(_ text: String, note: String) {
        let board = NSPasteboard.general
        board.clearContents()
        board.setString(text, forType: .string)
        copyNote = note
    }
}
