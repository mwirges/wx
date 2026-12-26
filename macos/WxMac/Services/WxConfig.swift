import Darwin
import Foundation
import Security
#if os(macOS)
import AppKit
#endif

enum WxConfigError: LocalizedError {
    case message(String)

    var errorDescription: String? {
        switch self {
        case .message(let msg): return msg
        }
    }
}

struct WxLocationEntry: Codable, Identifiable, Hashable, Sendable {
    var id: String { name }
    var name: String
    var value: String
}

struct WxPerLocationSettings: Codable, Sendable {
    var units: String?
    var provider: String?
    var defaultRadarProduct: String?
    var defaultRadarRadius: Double?
    var radarStation: String?

    enum CodingKeys: String, CodingKey {
        case units
        case provider
        case defaultRadarProduct = "default_radar_product"
        case defaultRadarRadius = "default_radar_radius"
        case radarStation = "radar_station"
    }
}

struct WxMCPSettings: Codable, Sendable, Equatable {
    var enabled: Bool?
    var port: Int?
    var requireToken: Bool?
    var tokenFile: String?

    enum CodingKeys: String, CodingKey {
        case enabled
        case port
        case requireToken = "require_token"
        case tokenFile = "token_file"
    }
}

struct WxConfigFile: Codable, Sendable {
    var defaultLocation: String?
    var units: String?
    var provider: String?
    var notifications: Bool?
    var menuBarFormat: String?
    var favorites: [WxLocationEntry]?
    var recentLocations: [String]?
    var perLocation: [String: WxPerLocationSettings]?
    var mcp: WxMCPSettings?

    enum CodingKeys: String, CodingKey {
        case defaultLocation = "default_location"
        case units
        case provider
        case notifications
        case menuBarFormat = "menu_bar_format"
        case favorites
        case recentLocations = "recent_locations"
        case perLocation = "per_location"
        case mcp
    }
}

enum WxMCPTokenError: LocalizedError {
    case symlink
    case unreadable
    case mode
    case random
    case io

    var errorDescription: String? {
        switch self {
        case .symlink:
            return "The MCP token file is a symlink. Refusing to use it."
        case .unreadable:
            return "The MCP token file is missing or empty."
        case .mode:
            return "The MCP token file must be mode 0600."
        case .random:
            return "Could not generate an MCP token."
        case .io:
            return "Could not write the MCP token file."
        }
    }
}

enum WxConfig {
    static var configURL: URL {
        if let override = ProcessInfo.processInfo.environment["WX_CONFIG"]?
            .trimmingCharacters(in: .whitespacesAndNewlines), !override.isEmpty {
            return URL(fileURLWithPath: override)
        }
        #if os(iOS)
        // homeDirectoryForCurrentUser is unavailable in the iOS sandbox.
        let base = FileManager.default.urls(for: .documentDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
        return base.appendingPathComponent("wx-config.json")
        #else
        return FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".config/wx/config.json")
        #endif
    }

    static func load() -> WxConfigFile {
        guard let data = try? Data(contentsOf: configURL), !data.isEmpty,
              let decoded = try? JSONDecoder().decode(WxConfigFile.self, from: data) else {
            return WxConfigFile(defaultLocation: nil, units: "imperial", provider: nil, notifications: nil, favorites: [], recentLocations: [])
        }
        return decoded
    }

    private static func loadForMutation() throws -> WxConfigFile {
        guard FileManager.default.fileExists(atPath: configURL.path) else {
            return WxConfigFile(defaultLocation: nil, units: "imperial", provider: nil, notifications: nil, favorites: [], recentLocations: [])
        }
        let data = try Data(contentsOf: configURL)
        if data.isEmpty {
            return WxConfigFile(defaultLocation: nil, units: "imperial", provider: nil, notifications: nil, favorites: [], recentLocations: [])
        }
        do {
            return try JSONDecoder().decode(WxConfigFile.self, from: data)
        } catch {
            throw WxConfigError.message("Malformed config.json at \(configURL.path); refusing to overwrite.")
        }
    }

    static func save(_ config: WxConfigFile) {
        try? saveThrowing(config)
    }

    static func saveThrowing(_ config: WxConfigFile) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        let data: Data
        do {
            data = try encoder.encode(config)
        } catch {
            throw WxConfigError.message("Failed to encode config: \(error.localizedDescription)")
        }
        let dir = configURL.deletingLastPathComponent()
        do {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try data.write(to: configURL, options: .atomic)
        } catch {
            throw WxConfigError.message("Failed to write config: \(error.localizedDescription)")
        }
    }

    private static func applyRecent(_ location: String, to cfg: inout WxConfigFile) {
        let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        var recents = cfg.recentLocations ?? []
        recents.removeAll(where: { $0.caseInsensitiveCompare(clean) == .orderedSame })
        recents.insert(clean, at: 0)
        if recents.count > 10 {
            recents = Array(recents.prefix(10))
        }
        cfg.recentLocations = recents
    }

    static func addFavorite(name: String, value: String) {
        guard var cfg = try? loadForMutation() else { return }
        var favs = cfg.favorites ?? []
        let cleanName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanVal = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanName.isEmpty && !cleanVal.isEmpty else { return }

        if let idx = favs.firstIndex(where: { $0.name.caseInsensitiveCompare(cleanName) == .orderedSame }) {
            favs[idx] = WxLocationEntry(name: cleanName, value: cleanVal)
        } else {
            favs.append(WxLocationEntry(name: cleanName, value: cleanVal))
        }
        cfg.favorites = favs
        save(cfg)
    }

    static func removeFavorite(nameOrValue: String) {
        guard var cfg = try? loadForMutation() else { return }
        var favs = cfg.favorites ?? []
        favs.removeAll(where: {
            $0.name.caseInsensitiveCompare(nameOrValue) == .orderedSame ||
            $0.value.caseInsensitiveCompare(nameOrValue) == .orderedSame
        })
        cfg.favorites = favs
        save(cfg)
    }

    static func restoreFavorites(_ favs: [WxLocationEntry]) {
        guard var cfg = try? loadForMutation() else { return }
        cfg.favorites = favs
        save(cfg)
    }

    static func addRecent(location: String) {
        let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        guard var cfg = try? loadForMutation() else { return }
        applyRecent(clean, to: &cfg)
        save(cfg)
    }

    static func clearRecents() {
        guard var cfg = try? loadForMutation() else { return }
        cfg.recentLocations = []
        save(cfg)
    }

    static func restoreRecents(_ recents: [String]) {
        guard var cfg = try? loadForMutation() else { return }
        cfg.recentLocations = recents
        save(cfg)
    }

    static func setMenuBarFormat(_ format: String) {
        guard var cfg = try? loadForMutation() else { return }
        cfg.menuBarFormat = format
        save(cfg)
    }

    /// Persist default location, units, and optional provider via single atomic save without clobbering recents.
    @discardableResult
    static func persist(
        location: String?,
        units: String?,
        provider: String? = nil,
        wxBinary: String? = nil
    ) throws -> String {
        _ = wxBinary
        var cfg = try loadForMutation()
        if let location {
            let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
            if !clean.isEmpty {
                cfg.defaultLocation = clean
                applyRecent(clean, to: &cfg)
            }
        }
        if let units, !units.isEmpty {
            cfg.units = units
        }
        if let provider {
            let cleanProv = provider.trimmingCharacters(in: .whitespacesAndNewlines)
            cfg.provider = cleanProv.isEmpty ? nil : cleanProv
        }
        try saveThrowing(cfg)
        return "saved"
    }

    static func updateGeneralSettings(
        defaultLocation: String?,
        units: String,
        provider: String?,
        notifications: Bool
    ) throws {
        var cfg = try loadForMutation()
        if let loc = defaultLocation?.trimmingCharacters(in: .whitespacesAndNewlines) {
            cfg.defaultLocation = loc.isEmpty ? nil : loc
        }
        cfg.units = (units == "metric") ? "metric" : "imperial"
        if let prov = provider?.trimmingCharacters(in: .whitespacesAndNewlines) {
            cfg.provider = prov.isEmpty ? nil : prov
        } else {
            cfg.provider = nil
        }
        cfg.notifications = notifications
        try saveThrowing(cfg)
    }

    static func updateMCP(_ mutate: (inout WxMCPSettings) -> Void) {
        guard var cfg = try? loadForMutation() else { return }
        var mcp = cfg.mcp ?? WxMCPSettings()
        mutate(&mcp)
        cfg.mcp = mcp
        save(cfg)
    }

    static func mcpTokenURL() -> URL {
        let cfg = load()
        if let custom = cfg.mcp?.tokenFile?.trimmingCharacters(in: .whitespacesAndNewlines), !custom.isEmpty {
            if custom.hasPrefix("/") {
                return URL(fileURLWithPath: custom)
            }
            return configURL.deletingLastPathComponent().appendingPathComponent(custom)
        }
        return configURL.deletingLastPathComponent().appendingPathComponent("mcp.token")
    }

    /// Creates mcp.token (mode 0600) when it is missing. Does not print the token.
    static func ensureMCPToken() throws -> String {
        let url = mcpTokenURL()
        if let existing = try? readTokenFile(url), !existing.isEmpty {
            return existing
        }
        var bytes = [UInt8](repeating: 0, count: 32)
        let status = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        guard status == errSecSuccess else { throw WxMCPTokenError.random }
        let token = bytes.map { String(format: "%02x", $0) }.joined()
        try writeTokenFile(url, token: token)
        return token
    }

    static func readMCPToken() throws -> String {
        let token = try readTokenFile(mcpTokenURL())
        if token.isEmpty { throw WxMCPTokenError.unreadable }
        return token
    }

    private static func readTokenFile(_ url: URL) throws -> String {
        let values = try url.resourceValues(forKeys: [.isSymbolicLinkKey])
        if values.isSymbolicLink == true {
            throw WxMCPTokenError.symlink
        }
        let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
        let mode = (attrs[.posixPermissions] as? NSNumber)?.uint16Value ?? 0
        if mode & 0o077 != 0 {
            throw WxMCPTokenError.mode
        }
        let text = try String(contentsOf: url, encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if text.isEmpty || text.contains(" ") || text.contains("\n") {
            throw WxMCPTokenError.unreadable
        }
        return text
    }

    /// Replaces `url` with `token` plus a trailing newline.
    ///
    /// A temp file in the same directory is created with
    /// `open(O_CREAT|O_EXCL|O_WRONLY, 0o600)` so mode 0600 is set before
    /// rename publishes the destination name. The mode is not adjusted
    /// after open. On failure the temp is removed. A destination whose
    /// mode is not 0600 after rename is removed. The token is not logged.
    ///
    /// `beforeRename`, when set, runs while the temp is still unpublished.
    static func writeTokenFile(
        _ url: URL,
        token: String,
        beforeRename: ((URL) -> Void)? = nil
    ) throws {
        if let values = try? url.resourceValues(forKeys: [.isSymbolicLinkKey]), values.isSymbolicLink == true {
            throw WxMCPTokenError.symlink
        }
        let dir = url.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)

        let tmpURL = dir.appendingPathComponent(".\(url.lastPathComponent).\(UUID().uuidString).tmp")
        let tmpPath = tmpURL.path
        let fd = tmpPath.withCString { Darwin.open($0, O_CREAT | O_EXCL | O_WRONLY | O_CLOEXEC, mode_t(0o600)) }
        if fd < 0 {
            throw WxMCPTokenError.io
        }
        var fdOpen = true
        func closeTemp() throws {
            guard fdOpen else { return }
            while true {
                if Darwin.close(fd) == 0 {
                    fdOpen = false
                    return
                }
                if errno == EINTR { continue }
                fdOpen = false
                throw WxMCPTokenError.io
            }
        }
        func discardTemp() {
            if fdOpen {
                fdOpen = false
                while Darwin.close(fd) != 0 && errno == EINTR {}
            }
            _ = tmpPath.withCString { unlink($0) }
        }

        var created = stat()
        if Darwin.fstat(fd, &created) != 0 || !isMode0600(created.st_mode) {
            discardTemp()
            throw WxMCPTokenError.mode
        }
        do {
            try writeFully(fd, Data((token + "\n").utf8))
            try closeTemp()
        } catch {
            discardTemp()
            throw error
        }
        guard isMode0600(tmpURL) else {
            discardTemp()
            throw WxMCPTokenError.mode
        }

        beforeRename?(tmpURL)

        guard isMode0600(tmpURL) else {
            discardTemp()
            throw WxMCPTokenError.mode
        }
        let renamed = tmpPath.withCString { tmp in
            url.path.withCString { dest in
                Darwin.rename(tmp, dest)
            }
        }
        if renamed != 0 {
            discardTemp()
            throw WxMCPTokenError.io
        }
        if !isMode0600(url) {
            _ = url.path.withCString { unlink($0) }
            throw WxMCPTokenError.mode
        }
    }

    private static func writeFully(_ fd: Int32, _ data: Data) throws {
        try data.withUnsafeBytes { raw in
            guard raw.count > 0, let base = raw.baseAddress else { return }
            var off = 0
            while off < raw.count {
                let n = Darwin.write(fd, base.advanced(by: off), raw.count - off)
                if n < 0 {
                    if errno == EINTR { continue }
                    throw WxMCPTokenError.io
                }
                if n == 0 {
                    throw WxMCPTokenError.io
                }
                off += n
            }
        }
    }

    private static func isMode0600(_ mode: mode_t) -> Bool {
        (mode & mode_t(0o777)) == mode_t(0o600)
    }

    private static func isMode0600(_ url: URL) -> Bool {
        var st = stat()
        let rc = url.path.withCString { lstat($0, &st) }
        if rc != 0 { return false }
        return isMode0600(st.st_mode)
    }
}

enum WxAlertSeverityFilter: String, CaseIterable, Identifiable, Sendable {
    case warningsOnly = "warnings"
    case watchesAndWarnings = "watches"
    case all = "all"

    var id: String { rawValue }

    var label: String {
        switch self {
        case .warningsOnly: return "Warnings & Extreme/Severe Only"
        case .watchesAndWarnings: return "Watches, Warnings & Severe"
        case .all: return "All NWS Alerts & Advisories"
        }
    }

    func matches(_ alert: Alert) -> Bool {
        switch self {
        case .warningsOnly:
            return alert.isWarning
        case .watchesAndWarnings:
            return alert.isWarning || alert.isWatch
        case .all:
            return true
        }
    }
}

enum WxAppearance: String, CaseIterable, Identifiable, Sendable {
    case system
    case light
    case dark

    var id: String { rawValue }

    var label: String {
        switch self {
        case .system: return "Match Mac"
        case .light: return "Light"
        case .dark: return "Dark"
        }
    }

    #if os(macOS)
    var nsAppearance: NSAppearance? {
        switch self {
        case .system: return nil
        case .light: return NSAppearance(named: .aqua)
        case .dark: return NSAppearance(named: .darkAqua)
        }
    }
    #endif
}

enum WxAppPreferences {
    private static let appearanceKey = "wx.appearance"
    private static let weatherIntervalKey = "wx.weatherRefreshSeconds"
    private static let radarIntervalKey = "wx.radarRefreshSeconds"
    private static let alertFilterKey = "wx.alertSeverityFilter"
    private static let notifiedAlertsKey = "wx.notifiedAlertIDs"

    static var appearance: WxAppearance {
        get {
            guard let raw = UserDefaults.standard.string(forKey: appearanceKey),
                  let parsed = WxAppearance(rawValue: raw) else {
                return .system
            }
            return parsed
        }
        set {
            UserDefaults.standard.set(newValue.rawValue, forKey: appearanceKey)
        }
    }

    static var weatherRefreshSeconds: TimeInterval {
        get {
            let val = UserDefaults.standard.double(forKey: weatherIntervalKey)
            return val > 0 ? val : 5 * 60
        }
        set {
            UserDefaults.standard.set(newValue, forKey: weatherIntervalKey)
        }
    }

    static var radarRefreshSeconds: TimeInterval {
        get {
            let val = UserDefaults.standard.double(forKey: radarIntervalKey)
            return val > 0 ? val : 2 * 60
        }
        set {
            UserDefaults.standard.set(newValue, forKey: radarIntervalKey)
        }
    }

    static var alertSeverityFilter: WxAlertSeverityFilter {
        get {
            guard let raw = UserDefaults.standard.string(forKey: alertFilterKey),
                  let parsed = WxAlertSeverityFilter(rawValue: raw) else {
                return .warningsOnly
            }
            return parsed
        }
        set {
            UserDefaults.standard.set(newValue.rawValue, forKey: alertFilterKey)
        }
    }

    static func loadNotifiedAlertIDs() -> [String] {
        UserDefaults.standard.stringArray(forKey: notifiedAlertsKey) ?? []
    }

    static func saveNotifiedAlertIDs(_ ids: [String]) {
        let pruned = Array(ids.suffix(100))
        UserDefaults.standard.set(pruned, forKey: notifiedAlertsKey)
    }
}
