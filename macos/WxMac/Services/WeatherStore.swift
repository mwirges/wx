import Foundation
import Combine
import CoreLocation
import AppKit
import UserNotifications

struct WxUndoAction: Identifiable {
    let id = UUID()
    let message: String
    let undo: () -> Void
}

struct LocationGridCardData: Identifiable, Sendable {
    var id: String { locationKey }
    var locationKey: String
    var displayName: String
    var payload: WxPayload?
    var isLoading: Bool
    var errorMessage: String?
    var lastUpdated: Date?
}

struct DecodedRadarFrame: Identifiable, Sendable {
    let id: Int
    let validTime: String
    let date: Date?
    let image: NSImage
    let label: String
    let isLive: Bool
}

enum DeskTab: String, CaseIterable, Identifiable {
    case dual = "Tactical"
    case weather = "Weather"
    case radar = "Radar"
    case outlooks = "Outlooks"
    case chase = "Storm Chase"
    case climate = "Climate"
    case tropics = "Tropics"
    case grid = "Grid"

    var id: String { rawValue }
}

/// Presentation store. Fetches only through `WeatherBackend` (default: WxCLI).
/// Views stay dumb — no provider/cache/NWS policy here.
@MainActor
final class WeatherStore: ObservableObject {
    @Published var payload: WxPayload?
    @Published var isLoading = false
    @Published var errorMessage: String?
    @Published var locationInput: String = ""
    @Published var units: String = "imperial"
    @Published var menuBarFormat: MenuBarFormat = .standard
    @Published var lastRefreshed: Date?
    @Published var deskWindowOpen = false {
        didSet { syncRadarPowerState() }
    }
    @Published var selectedDeskTab: DeskTab = .dual {
        didSet { syncRadarPowerState() }
    }

    @Published var radarPayload: RadarPayload?
    @Published var radarImage: NSImage?
    @Published var radarFrames: [DecodedRadarFrame] = []
    @Published var activeFrameIndex: Int = 0
    @Published var isLoopPlaying: Bool = false
    @Published var loopStepMs: Int = 380
    @Published var loopDwellMs: Int = 1100
    @Published var isRadarLoading = false
    @Published var radarErrorMessage: String?
    @Published var selectedRadarProduct: String = "composite-reflectivity"
    @Published var selectedRadarRadius: Double = 200
    @Published var currentRadarBBox: RadarBBox? = nil
    @Published var lastRadarRefreshed: Date? = nil

    @Published var cpcPayload: CPCPayloadDTO?
    @Published var isCPCLoading = false
    @Published var cpcErrorMessage: String?

    @Published var chasePayload: ChasePayloadDTO?
    @Published var isChaseLoading = false
    @Published var chaseErrorMessage: String?

    @Published var spcPayload: SPCPayloadDTO?
    @Published var isSPCLoading = false
    @Published var spcErrorMessage: String?

    @Published var historyPayload: HistoryPayloadDTO?
    @Published var isHistoryLoading = false
    @Published var historyErrorMessage: String?
    @Published var historyDaysCount: Int = 14

    @Published var nowcastPayload: NowcastPayloadDTO?
    @Published var isNowcastLoading = false
    @Published var nowcastErrorMessage: String?

    @Published var climatePayload: ClimatePayloadDTO?
    @Published var isClimateLoading = false
    @Published var climateErrorMessage: String?

    @Published var soundingPayload: SoundingPayloadDTO?
    @Published var isSoundingLoading = false
    @Published var soundingErrorMessage: String?

    @Published var tropicsPayload: TropicsPayloadDTO?
    @Published var isTropicsLoading = false
    @Published var tropicsErrorMessage: String?

    @Published var briefingPayload: BriefingPayloadDTO?
    @Published var isBriefingLoading = false
    @Published var briefingErrorMessage: String?

    @Published var windowReport: WindowReportDTO?
    @Published var isWindowLoading = false
    @Published var windowErrorMessage: String?
    @Published var selectedWindowActivity: String = "general"

    @Published var lastCPCRefreshed: Date?
    @Published var lastChaseRefreshed: Date?
    @Published var lastHistoryRefreshed: Date?
    @Published var lastClimateRefreshed: Date?
    @Published var lastTropicsRefreshed: Date?
    @Published var lastGridRefreshed: Date?
    @Published var lastBriefingRefreshed: Date?
    @Published var lastWindowRefreshed: Date?
    @Published var lastNowcastRefreshed: Date?
    @Published var lastSPCRefreshed: Date?
    @Published var radarViewportRevision: Int = 0

    @Published var favorites: [WxLocationEntry] = []
    @Published var recentLocations: [String] = []
    @Published var gridCards: [LocationGridCardData] = []
    @Published var isGridLoading = false
    @Published var isLocating = false
    @Published var appearance: WxAppearance = WxAppPreferences.appearance
    @Published var undoBanner: WxUndoAction? = nil

    private var undoDismissTask: Task<Void, Never>?

    private var notifiedAlertIDs: Set<String> = []
    private var notifiedAlertOrder: [String] = []
    private var loopTask: Task<Void, Never>?

    let locationManager = LocationManager()

    private let backend: WeatherBackend
    private var refreshTask: Task<Void, Never>?
    private var refreshInterval: TimeInterval
    private var radarRefreshTask: Task<Void, Never>?
    private var radarRefreshInterval: TimeInterval
    private var wakeObserver: NSObjectProtocol?

    private var lastRadarLocation: String = ""
    private var lastContentLocation: String = ""
    private var lastUnits: String = ""
    private var pendingViewportRecenter = false

    // Per-lane in-flight tasks and monotonic generation tokens to prevent stale overwrites.
    private var weatherFetchTask: Task<Void, Never>?
    private var weatherGen: UInt64 = 0
    private var radarFetchTask: Task<Void, Never>?
    private var radarGen: UInt64 = 0
    private var cpcFetchTask: Task<Void, Never>?
    private var cpcGen: UInt64 = 0
    private var chaseFetchTask: Task<Void, Never>?
    private var chaseGen: UInt64 = 0
    private var spcFetchTask: Task<Void, Never>?
    private var spcGen: UInt64 = 0
    private var historyFetchTask: Task<Void, Never>?
    private var historyGen: UInt64 = 0
    private var climateFetchTask: Task<Void, Never>?
    private var climateGen: UInt64 = 0
    private var tropicsFetchTask: Task<Void, Never>?
    private var tropicsGen: UInt64 = 0
    private var nowcastFetchTask: Task<Void, Never>?
    private var nowcastGen: UInt64 = 0
    private var soundingFetchTask: Task<Void, Never>?
    private var soundingGen: UInt64 = 0
    private var briefingFetchTask: Task<Void, Never>?
    private var briefingGen: UInt64 = 0
    private var windowFetchTask: Task<Void, Never>?
    private var windowGen: UInt64 = 0
    private var gridFetchTask: Task<Void, Never>?
    private var gridGen: UInt64 = 0

    static let rawSupportedRadarProducts: Set<String> = [
        "composite-reflectivity",
        "base-reflectivity",
        "echo-tops",
        "precip-type"
    ]

    init(backend: WeatherBackend = WxCLIBackend()) {
        self.backend = backend
        let cfg = WxConfig.load()
        let initialLoc = (cfg.defaultLocation ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        locationInput = initialLoc
        lastRadarLocation = initialLoc
        lastContentLocation = initialLoc
        let u = (cfg.units ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedUnits = (u == "metric") ? "metric" : "imperial"
        units = resolvedUnits
        lastUnits = resolvedUnits
        if let fmt = cfg.menuBarFormat, let parsed = MenuBarFormat(rawValue: fmt.lowercased()) {
            menuBarFormat = parsed
        } else {
            menuBarFormat = .standard
        }
        favorites = cfg.favorites ?? []
        recentLocations = cfg.recentLocations ?? []
        refreshInterval = Self.secondsOverride("WX_REFRESH_SECONDS", fallback: WxAppPreferences.weatherRefreshSeconds)
        radarRefreshInterval = Self.secondsOverride("WX_RADAR_REFRESH_SECONDS", fallback: WxAppPreferences.radarRefreshSeconds)
        if ProcessInfo.processInfo.environment["WX_UI_TEST"] != "1" {
            let persisted = WxAppPreferences.loadNotifiedAlertIDs()
            notifiedAlertOrder = persisted
            notifiedAlertIDs = Set(persisted)
        }
        locationManager.onAuthorizationStatusChange = { [weak self] status in
            self?.clearStaleLocationDenial(status)
        }
    }

    /// Drop the location-off banner once access is granted again. A later GPS tap
    /// must not sit under a leftover denial alert.
    private func clearStaleLocationDenial(_ status: CLAuthorizationStatus) {
        // macOS has no .authorizedWhenInUse. Raw value 4 is that case if it ever appears.
        guard status == .authorizedAlways || status.rawValue == 4 else { return }
        guard errorMessage == LocationManagerError.accessOffMessage else { return }
        errorMessage = nil
        updateStatusItemChrome()
    }

    func openLocationSettings() {
        let url = LocationManagerError.settingsURL
        if let log = ProcessInfo.processInfo.environment["WX_OPEN_URL_LOG"]?
            .trimmingCharacters(in: .whitespacesAndNewlines), !log.isEmpty {
            let line = Data((url.absoluteString + "\n").utf8)
            if FileManager.default.fileExists(atPath: log),
               let handle = FileHandle(forWritingAtPath: log) {
                do {
                    try handle.seekToEnd()
                    try handle.write(contentsOf: line)
                    try handle.close()
                } catch {
                    try? handle.close()
                }
            } else {
                FileManager.default.createFile(atPath: log, contents: line)
            }
        }
        NSWorkspace.shared.open(url)
    }

    /// Test-only. Unset, zero, or junk keeps the production interval.
    private static func secondsOverride(_ name: String, fallback: TimeInterval) -> TimeInterval {
        guard let raw = ProcessInfo.processInfo.environment[name]?
            .trimmingCharacters(in: .whitespacesAndNewlines),
              let value = TimeInterval(raw), value > 0 else {
            return fallback
        }
        return value
    }

    func reloadConfig() {
        let cfg = WxConfig.load()
        favorites = cfg.favorites ?? []
        recentLocations = cfg.recentLocations ?? []
    }

    func isFavorite(_ loc: String) -> Bool {
        let clean = loc.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return false }
        return favorites.contains {
            $0.name.caseInsensitiveCompare(clean) == .orderedSame ||
            $0.value.caseInsensitiveCompare(clean) == .orderedSame
        }
    }

    func toggleFavorite(_ loc: String) {
        let clean = loc.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        if isFavorite(clean) {
            removeFavorite(clean)
        } else {
            let displayName = payload?.conditions?.location ?? clean
            WxConfig.addFavorite(name: displayName, value: clean)
            reloadConfig()
        }
    }

    func addFavorite(name: String, value: String) {
        WxConfig.addFavorite(name: name, value: value)
        reloadConfig()
    }

    func removeFavorite(_ nameOrValue: String) {
        let previous = favorites
        guard let removed = previous.first(where: {
            $0.name.caseInsensitiveCompare(nameOrValue) == .orderedSame ||
            $0.value.caseInsensitiveCompare(nameOrValue) == .orderedSame
        }) else {
            WxConfig.removeFavorite(nameOrValue: nameOrValue)
            reloadConfig()
            return
        }
        WxConfig.removeFavorite(nameOrValue: nameOrValue)
        reloadConfig()
        let shouldRefreshGrid = !gridCards.isEmpty
        showUndoBanner(message: "Removed \(removed.name)") { [weak self] in
            WxConfig.restoreFavorites(previous)
            self?.reloadConfig()
            if shouldRefreshGrid, let self {
                Task { await self.refreshGrid() }
            }
        }
    }

    func clearRecents() {
        let previous = recentLocations
        WxConfig.clearRecents()
        reloadConfig()
        guard !previous.isEmpty else { return }
        showUndoBanner(message: "Cleared recent locations") { [weak self] in
            WxConfig.restoreRecents(previous)
            self?.reloadConfig()
        }
    }

    func setAppearance(_ mode: WxAppearance) {
        appearance = mode
        WxAppPreferences.appearance = mode
        NSApp?.appearance = mode.nsAppearance
    }

    func showUndoBanner(message: String, undo: @escaping () -> Void) {
        undoDismissTask?.cancel()
        undoBanner = WxUndoAction(message: message, undo: undo)
        NSApp?.keyWindow?.undoManager?.registerUndo(withTarget: self) { target in
            Task { @MainActor in
                target.undoLastAction()
            }
        }
        undoDismissTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 8_000_000_000)
            guard !Task.isCancelled else { return }
            self?.undoBanner = nil
        }
    }

    func undoLastAction() {
        guard let action = undoBanner else { return }
        undoDismissTask?.cancel()
        undoDismissTask = nil
        undoBanner = nil
        action.undo()
    }

    func dismissUndoBanner() {
        undoDismissTask?.cancel()
        undoDismissTask = nil
        undoBanner = nil
    }

    func selectLocation(_ loc: String, persistDefault: Bool = false, recordRecent: Bool = true) {
        let clean = loc.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        locationInput = clean
        currentRadarBBox = nil
        pendingViewportRecenter = true
        if recordRecent {
            WxConfig.addRecent(location: clean)
            reloadConfig()
        }
        Task {
            await applyLocationAndUnits(persistDefaultLocation: persistDefault, recordRecent: recordRecent)
        }
    }

    func useCurrentLocation() {
        isLocating = true
        errorMessage = nil
        locationManager.requestLocation { [weak self] result in
            guard let self else { return }
            self.isLocating = false
            switch result {
            case .success(let loc):
                self.selectLocation(loc)
            case .failure(let err):
                self.errorMessage = LocationManagerError.message(for: err)
            }
        }
    }

    func start() {
        Task {
            async let weatherTask: Void = refresh()
            async let extrasTask: Void = refreshDeskExtras()
            if (selectedDeskTab == .dual || selectedDeskTab == .radar),
               radarImage == nil, !isRadarLoading {
                async let radarTask: Void = refreshRadar()
                _ = await (weatherTask, extrasTask, radarTask)
            } else {
                _ = await (weatherTask, extrasTask)
            }
        }
        startTimers()
        installWakeObserver()
    }

    private func startTimers() {
        refreshTask?.cancel()
        let interval = refreshInterval
        refreshTask = Task(priority: .utility) { [weak self] in
            while !Task.isCancelled {
                do {
                    try await Task.sleep(nanoseconds: UInt64(interval * 1_000_000_000))
                } catch {
                    return
                }
                guard !Task.isCancelled else { return }
                await self?.refresh(priority: .utility)
                await self?.refreshDeskExtras()
            }
        }

        radarRefreshTask?.cancel()
        let radarInterval = radarRefreshInterval
        radarRefreshTask = Task(priority: .utility) { [weak self] in
            while !Task.isCancelled {
                do {
                    try await Task.sleep(nanoseconds: UInt64(radarInterval * 1_000_000_000))
                } catch {
                    return
                }
                guard !Task.isCancelled else { return }
                guard let self = self else { return }
                if self.deskWindowOpen && (self.selectedDeskTab == .dual || self.selectedDeskTab == .radar) {
                    await self.refreshRadar(priority: .utility)
                }
            }
        }
    }

    private func installWakeObserver() {
        if let wakeObserver {
            NSWorkspace.shared.notificationCenter.removeObserver(wakeObserver)
        }
        wakeObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.didWakeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                await self?.refreshActiveSurface()
            }
        }
    }

    func reloadPreferencesAndRestartTimers() {
        let cfg = WxConfig.load()
        favorites = cfg.favorites ?? []
        recentLocations = cfg.recentLocations ?? []
        refreshInterval = Self.secondsOverride("WX_REFRESH_SECONDS", fallback: WxAppPreferences.weatherRefreshSeconds)
        radarRefreshInterval = Self.secondsOverride("WX_RADAR_REFRESH_SECONDS", fallback: WxAppPreferences.radarRefreshSeconds)
        startTimers()
    }

    /// Outlook, chase, briefing, window, and the favorites grid are desk-only.
    private func refreshDeskExtras() async {
        guard deskWindowOpen else { return }
        async let cpcTask: Void = refreshCPC()
        async let chaseTask: Void = refreshChase()
        async let briefingTask: Void = refreshBriefing()
        async let windowTask: Void = refreshWindow()
        if !favorites.isEmpty {
            async let gridTask: Void = refreshGrid()
            _ = await (cpcTask, chaseTask, briefingTask, windowTask, gridTask)
        } else {
            _ = await (cpcTask, chaseTask, briefingTask, windowTask)
        }
    }

    func stop() {
        refreshTask?.cancel()
        refreshTask = nil
        radarRefreshTask?.cancel()
        radarRefreshTask = nil
        if let wakeObserver {
            NSWorkspace.shared.notificationCenter.removeObserver(wakeObserver)
            self.wakeObserver = nil
        }
        stopLoopTimer()
    }

    private func syncRadarPowerState() {
        let radarVisible = deskWindowOpen && (selectedDeskTab == .dual || selectedDeskTab == .radar)
        if radarVisible {
            if isLoopPlaying && radarFrames.count > 1 && loopTask == nil {
                startLoopTimer()
            }
        } else {
            stopLoopTimer()
        }
    }

    func applyLocationAndUnits(persistDefaultLocation: Bool = false, recordRecent: Bool = true) async {
        let clean = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let locationChanged = (clean.caseInsensitiveCompare(lastContentLocation) != .orderedSame)
        let unitsChanged = (units != lastUnits)

        if locationChanged {
            lastRadarLocation = clean
            lastContentLocation = clean
            currentRadarBBox = nil
            pendingViewportRecenter = true
            radarPayload = nil
            radarImage = nil
            radarFrames = []
            radarErrorMessage = nil
        }

        if locationChanged || unitsChanged {
            lastUnits = units
            clearLocationAndUnitDependentState(clearCPCAndTropics: locationChanged)
        }

        do {
            let locToPersist: String? = (persistDefaultLocation && !clean.isEmpty) ? clean : nil
            if recordRecent && !clean.isEmpty {
                WxConfig.addRecent(location: clean)
                reloadConfig()
            }
            if locToPersist != nil || unitsChanged {
                try await backend.persistConfig(
                    location: locToPersist,
                    units: units
                )
            }
        } catch {
            errorMessage = error.localizedDescription
        }

        await refreshActiveSurface()
    }

    private func clearLocationAndUnitDependentState(clearCPCAndTropics: Bool) {
        historyPayload = nil
        historyErrorMessage = nil
        climatePayload = nil
        climateErrorMessage = nil
        spcPayload = nil
        spcErrorMessage = nil
        nowcastPayload = nil
        nowcastErrorMessage = nil
        soundingPayload = nil
        soundingErrorMessage = nil
        briefingPayload = nil
        briefingErrorMessage = nil
        windowReport = nil
        windowErrorMessage = nil
        if clearCPCAndTropics {
            cpcPayload = nil
            cpcErrorMessage = nil
            tropicsPayload = nil
            tropicsErrorMessage = nil
        }
    }

    /// Unified refresh for the active Desk tab + Surface telemetry (concurrently).
    func refreshActiveSurface() async {
        async let surfaceTask: Void = refresh()

        switch selectedDeskTab {
        case .dual:
            async let radarTask: Void = refreshRadar()
            async let cpcTask: Void = refreshCPC()
            async let chaseTask: Void = refreshChase()
            async let briefingTask: Void = refreshBriefing()
            async let windowTask: Void = refreshWindow()
            _ = await (surfaceTask, radarTask, cpcTask, chaseTask, briefingTask, windowTask)
        case .weather:
            async let nowcastTask: Void = refreshNowcast()
            async let briefingTask: Void = refreshBriefing()
            async let windowTask: Void = refreshWindow()
            _ = await (surfaceTask, nowcastTask, briefingTask, windowTask)
        case .radar:
            async let radarTask: Void = refreshRadar()
            _ = await (surfaceTask, radarTask)
        case .outlooks:
            async let cpcTask: Void = refreshCPC()
            _ = await (surfaceTask, cpcTask)
        case .chase:
            async let chaseTask: Void = refreshChase()
            async let spcTask: Void = refreshSPC()
            _ = await (surfaceTask, chaseTask, spcTask)
        case .climate:
            async let historyTask: Void = refreshHistory()
            async let climateTask: Void = refreshClimate()
            _ = await (surfaceTask, historyTask, climateTask)
        case .tropics:
            async let tropicsTask: Void = refreshTropics()
            _ = await (surfaceTask, tropicsTask)
        case .grid:
            async let gridTask: Void = refreshGrid()
            _ = await (surfaceTask, gridTask)
        }
    }

    /// Refreshes all telemetry lanes concurrently (`⌥⌘R`).
    func refreshAll() async {
        async let s: Void = refresh()
        async let r: Void = refreshRadar()
        async let cpc: Void = refreshCPC()
        async let ch: Void = refreshChase()
        async let spc: Void = refreshSPC()
        async let hist: Void = refreshHistory()
        async let clim: Void = refreshClimate()
        async let trop: Void = refreshTropics()
        async let brf: Void = refreshBriefing()
        async let win: Void = refreshWindow()
        async let grd: Void = refreshGrid()
        _ = await (s, r, cpc, ch, spc, hist, clim, trop, brf, win, grd)
    }

    var isActiveTabRefreshing: Bool {
        switch selectedDeskTab {
        case .dual:
            return isLoading || isRadarLoading
        case .weather:
            return isLoading || isNowcastLoading || isBriefingLoading || isWindowLoading
        case .radar:
            return isRadarLoading
        case .outlooks:
            return isCPCLoading
        case .chase:
            return isChaseLoading || isSPCLoading
        case .climate:
            return isHistoryLoading || isClimateLoading
        case .tropics:
            return isTropicsLoading
        case .grid:
            return isGridLoading
        }
    }

    var activeTabLastRefreshed: Date? {
        switch selectedDeskTab {
        case .dual, .weather:
            return lastRefreshed
        case .radar:
            return lastRadarRefreshed ?? lastRefreshed
        case .outlooks:
            return lastCPCRefreshed ?? lastRefreshed
        case .chase:
            return lastChaseRefreshed ?? lastRefreshed
        case .climate:
            return lastClimateRefreshed ?? lastHistoryRefreshed ?? lastRefreshed
        case .tropics:
            return lastTropicsRefreshed ?? lastRefreshed
        case .grid:
            return lastGridRefreshed ?? lastRefreshed
        }
    }

    var activeTabErrorMessage: String? {
        switch selectedDeskTab {
        case .dual:
            return errorMessage ?? radarErrorMessage
        case .weather:
            return errorMessage
        case .radar:
            return radarErrorMessage ?? errorMessage
        case .outlooks:
            return cpcErrorMessage ?? errorMessage
        case .chase:
            return chaseErrorMessage ?? spcErrorMessage ?? errorMessage
        case .climate:
            return historyErrorMessage ?? climateErrorMessage ?? errorMessage
        case .tropics:
            return tropicsErrorMessage ?? errorMessage
        case .grid:
            return errorMessage
        }
    }

    struct FeedFreshness: Identifiable, Equatable {
        let id: String
        let name: String
        let updatedAt: Date?
        let error: String?

        func isStale(now: Date = Date(), threshold: TimeInterval = 15 * 60) -> Bool {
            guard let updatedAt else { return true }
            return now.timeIntervalSince(updatedAt) >= threshold
        }
    }

    func activeFeedStatuses(now: Date = Date()) -> [FeedFreshness] {
        _ = now
        switch selectedDeskTab {
        case .dual:
            return [
                FeedFreshness(id: "conditions", name: "Conditions", updatedAt: lastRefreshed, error: errorMessage),
                FeedFreshness(id: "radar", name: "Radar", updatedAt: lastRadarRefreshed, error: radarErrorMessage),
                FeedFreshness(id: "nowcast", name: "Nowcast", updatedAt: lastNowcastRefreshed, error: nowcastErrorMessage)
            ]
        case .weather:
            return [
                FeedFreshness(id: "conditions", name: "Conditions", updatedAt: lastRefreshed, error: errorMessage),
                FeedFreshness(id: "nowcast", name: "Nowcast", updatedAt: lastNowcastRefreshed, error: nowcastErrorMessage),
                FeedFreshness(id: "briefing", name: "Briefing", updatedAt: lastBriefingRefreshed, error: briefingErrorMessage)
            ]
        case .radar:
            return [
                FeedFreshness(id: "radar", name: "Radar", updatedAt: lastRadarRefreshed, error: radarErrorMessage)
            ]
        case .outlooks:
            return [
                FeedFreshness(id: "outlooks", name: "Outlooks", updatedAt: lastCPCRefreshed, error: cpcErrorMessage)
            ]
        case .chase:
            return [
                FeedFreshness(id: "chase", name: "Storm Chase", updatedAt: lastChaseRefreshed, error: chaseErrorMessage),
                FeedFreshness(id: "spc", name: "SPC", updatedAt: lastSPCRefreshed, error: spcErrorMessage)
            ]
        case .climate:
            return [
                FeedFreshness(id: "climate", name: "Climate", updatedAt: lastClimateRefreshed, error: climateErrorMessage),
                FeedFreshness(id: "history", name: "History", updatedAt: lastHistoryRefreshed, error: historyErrorMessage)
            ]
        case .tropics:
            return [
                FeedFreshness(id: "tropics", name: "Tropics", updatedAt: lastTropicsRefreshed, error: tropicsErrorMessage)
            ]
        case .grid:
            return [
                FeedFreshness(id: "grid", name: "Grid", updatedAt: lastGridRefreshed, error: errorMessage)
            ]
        }
    }

    func staleFeedSummary(now: Date = Date(), staleThreshold: TimeInterval = 15 * 60) -> String? {
        let feeds = activeFeedStatuses(now: now)
        let failed = feeds.filter { $0.error != nil }
        if failed.count == 1 {
            return "\(failed[0].name) failed"
        } else if failed.count > 1 {
            let names = failed.prefix(2).map(\.name).joined(separator: " & ")
            return "\(names) failed"
        }

        let stale = feeds.filter { $0.updatedAt != nil && $0.isStale(now: now, threshold: staleThreshold) }
        if stale.count == 1, let updated = stale[0].updatedAt {
            let mins = max(1, Int(now.timeIntervalSince(updated) / 60))
            return "\(stale[0].name) \(mins)m old"
        } else if stale.count > 1 {
            let names = stale.prefix(2).map(\.name).joined(separator: " & ")
            return "\(names) stale"
        }

        return nil
    }

    func parseRadarDate(_ str: String) -> Date? {
        WxDateFormatters.parseISO8601(str)
    }

    func startLoopTimer() {
        loopTask?.cancel()
        guard isLoopPlaying, radarFrames.count > 1 else { return }
        guard deskWindowOpen && (selectedDeskTab == .dual || selectedDeskTab == .radar) else { return }
        loopTask = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                guard let self = self,
                      self.isLoopPlaying,
                      self.deskWindowOpen,
                      (self.selectedDeskTab == .dual || self.selectedDeskTab == .radar),
                      self.radarFrames.count > 1 else { break }
                let isLast = (self.activeFrameIndex == self.radarFrames.count - 1)
                let dwell = isLast ? self.loopDwellMs : self.loopStepMs
                try? await Task.sleep(nanoseconds: UInt64(dwell) * 1_000_000)
                guard !Task.isCancelled,
                      self.isLoopPlaying,
                      self.deskWindowOpen,
                      (self.selectedDeskTab == .dual || self.selectedDeskTab == .radar),
                      self.radarFrames.count > 1 else { break }
                let nextIdx = (self.activeFrameIndex + 1) % self.radarFrames.count
                self.activeFrameIndex = nextIdx
                self.radarImage = self.radarFrames[nextIdx].image
            }
        }
    }

    func stopLoopTimer() {
        loopTask?.cancel()
        loopTask = nil
    }

    func toggleLoop() {
        isLoopPlaying.toggle()
        if isLoopPlaying {
            startLoopTimer()
        } else {
            stopLoopTimer()
        }
    }

    func stepFrameForward() {
        stopLoopTimer()
        isLoopPlaying = false
        guard !radarFrames.isEmpty else { return }
        activeFrameIndex = (activeFrameIndex + 1) % radarFrames.count
        radarImage = radarFrames[activeFrameIndex].image
    }

    func stepFrameBackward() {
        stopLoopTimer()
        isLoopPlaying = false
        guard !radarFrames.isEmpty else { return }
        activeFrameIndex = (activeFrameIndex - 1 + radarFrames.count) % radarFrames.count
        radarImage = radarFrames[activeFrameIndex].image
    }

    func seekFrame(to index: Int) {
        stopLoopTimer()
        isLoopPlaying = false
        guard !radarFrames.isEmpty else { return }
        let clamped = max(0, min(radarFrames.count - 1, index))
        activeFrameIndex = clamped
        radarImage = radarFrames[clamped].image
    }

    func jumpToLive() {
        guard !radarFrames.isEmpty else { return }
        seekFrame(to: radarFrames.count - 1)
    }

    func recenterRadar() async {
        currentRadarBBox = nil
        pendingViewportRecenter = true
        radarViewportRevision &+= 1
        await refreshRadar()
    }

    func refreshRadar(bbox: RadarBBox? = nil, priority: TaskPriority = .userInitiated) async {
        radarFetchTask?.cancel()
        radarGen &+= 1
        let gen = radarGen

        isRadarLoading = true
        radarErrorMessage = nil

        guard backend.isAvailable else {
            radarErrorMessage = WxCLIError.binaryMissing.errorDescription
            isRadarLoading = false
            return
        }

        if !Self.rawSupportedRadarProducts.contains(selectedRadarProduct) {
            selectedRadarProduct = "composite-reflectivity"
        }

        let targetBBox = bbox ?? currentRadarBBox
        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let product = selectedRadarProduct
        let radiusKm: Double? = (targetBBox == nil && selectedRadarRadius > 0) ? selectedRadarRadius : nil
        let shouldRecenterAfterFetch = pendingViewportRecenter && (targetBBox == nil)

        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.radarGen == gen {
                    self.isRadarLoading = false
                }
            }

            do {
                let res = try await self.backend.fetchRadar(
                    location: loc.isEmpty ? nil : loc,
                    product: product,
                    radiusKm: radiusKm,
                    bbox: targetBBox,
                    raw: true,
                    loop: true,
                    frames: 8,
                    priority: priority
                )
                guard !Task.isCancelled, self.radarGen == gen else { return }

                let wasPaused = !self.isLoopPlaying
                let previousIndex = self.activeFrameIndex
                let previousCount = self.radarFrames.count
                let wasAtLive = (previousCount == 0 || previousIndex >= previousCount - 1)

                var decoded: [DecodedRadarFrame] = []
                if !res.frames.isEmpty {
                    for (idx, f) in res.frames.enumerated() {
                        guard let data = Data(base64Encoded: f.imageBase64),
                              let img = NSImage(data: data) else { continue }
                        let valid = f.validTime ?? res.validTime
                        let d = self.parseRadarDate(valid)
                        let isLive = (idx == res.frames.count - 1)
                        let label: String
                        if let date = d {
                            let mins = Int(round(Date().timeIntervalSince(date) / 60.0))
                            label = (isLive || mins <= 2) ? "LIVE" : "-\(mins)m"
                        } else {
                            label = isLive ? "LIVE" : "F\(idx + 1)"
                        }
                        decoded.append(DecodedRadarFrame(
                            id: idx,
                            validTime: valid,
                            date: d,
                            image: img,
                            label: label,
                            isLive: isLive
                        ))
                    }
                } else if let data = Data(base64Encoded: res.imageBase64),
                          let img = NSImage(data: data) {
                    decoded = [DecodedRadarFrame(
                        id: 0,
                        validTime: res.validTime,
                        date: self.parseRadarDate(res.validTime),
                        image: img,
                        label: "LIVE",
                        isLive: true
                    )]
                }

                self.radarPayload = res
                self.currentRadarBBox = res.bbox ?? targetBBox
                self.lastRadarRefreshed = Date()
                if shouldRecenterAfterFetch {
                    self.pendingViewportRecenter = false
                    self.radarViewportRevision &+= 1
                }

                if !decoded.isEmpty {
                    self.radarFrames = decoded
                    let targetIndex: Int
                    if wasPaused && !wasAtLive && previousCount > 0 {
                        targetIndex = min(previousIndex, decoded.count - 1)
                    } else {
                        targetIndex = decoded.count - 1
                    }
                    self.activeFrameIndex = targetIndex
                    self.radarImage = decoded[targetIndex].image
                    if self.isLoopPlaying && decoded.count > 1 && self.deskWindowOpen && (self.selectedDeskTab == .dual || self.selectedDeskTab == .radar) {
                        self.startLoopTimer()
                    }
                } else {
                    self.radarFrames = []
                    self.radarImage = nil
                    self.radarErrorMessage = "Failed to decode radar frame telemetry"
                }
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.radarGen == gen else { return }
                self.radarErrorMessage = error.localizedDescription
            }
        }
        radarFetchTask = task
        await task.value
    }

    func refreshCPC() async {
        cpcFetchTask?.cancel()
        cpcGen &+= 1
        let gen = cpcGen

        isCPCLoading = true
        cpcErrorMessage = nil

        guard backend.isAvailable else {
            cpcErrorMessage = WxCLIError.binaryMissing.errorDescription
            isCPCLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.cpcGen == gen {
                    self.isCPCLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchCPC(location: loc.isEmpty ? nil : loc)
                guard !Task.isCancelled, self.cpcGen == gen else { return }
                self.cpcPayload = res
                self.lastCPCRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.cpcGen == gen else { return }
                self.cpcErrorMessage = error.localizedDescription
            }
        }
        cpcFetchTask = task
        await task.value
    }

    func refreshChase() async {
        chaseFetchTask?.cancel()
        chaseGen &+= 1
        let gen = chaseGen

        isChaseLoading = true
        chaseErrorMessage = nil

        guard backend.isAvailable else {
            chaseErrorMessage = WxCLIError.binaryMissing.errorDescription
            isChaseLoading = false
            return
        }

        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.chaseGen == gen {
                    self.isChaseLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchChase()
                guard !Task.isCancelled, self.chaseGen == gen else { return }
                self.chasePayload = res
                self.lastChaseRefreshed = Date()
                if let spc = res.spc {
                    self.spcPayload = spc
                }
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.chaseGen == gen else { return }
                self.chaseErrorMessage = error.localizedDescription
            }
        }
        chaseFetchTask = task
        await task.value
    }

    func refreshSPC() async {
        spcFetchTask?.cancel()
        spcGen &+= 1
        let gen = spcGen

        isSPCLoading = true
        spcErrorMessage = nil

        guard backend.isAvailable else {
            spcErrorMessage = WxCLIError.binaryMissing.errorDescription
            isSPCLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.spcGen == gen {
                    self.isSPCLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchSPC(location: loc.isEmpty ? nil : loc)
                guard !Task.isCancelled, self.spcGen == gen else { return }
                self.spcPayload = res
                self.lastSPCRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.spcGen == gen else { return }
                self.spcErrorMessage = error.localizedDescription
            }
        }
        spcFetchTask = task
        await task.value
    }

    func refreshNowcast() async {
        nowcastFetchTask?.cancel()
        nowcastGen &+= 1
        let gen = nowcastGen

        isNowcastLoading = true
        nowcastErrorMessage = nil

        guard backend.isAvailable else {
            nowcastErrorMessage = WxCLIError.binaryMissing.errorDescription
            isNowcastLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.nowcastGen == gen {
                    self.isNowcastLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchNowcast(location: loc.isEmpty ? nil : loc, units: currentUnits)
                guard !Task.isCancelled, self.nowcastGen == gen else { return }
                self.nowcastPayload = res
                self.lastNowcastRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.nowcastGen == gen else { return }
                self.nowcastErrorMessage = error.localizedDescription
            }
        }
        nowcastFetchTask = task
        await task.value
    }

    func chaseCluster(_ cluster: StormClusterDTO) {
        let coord = String(format: "%.4f,%.4f", cluster.centerLat, cluster.centerLon)
        selectedDeskTab = .radar
        selectedRadarRadius = 250
        selectLocation(coord, persistDefault: false, recordRecent: false)
    }

    func jumpToRadar(latitude: Double, longitude: Double) {
        let coord = String(format: "%.4f,%.4f", latitude, longitude)
        selectedDeskTab = .radar
        selectedRadarRadius = 250
        selectLocation(coord, persistDefault: false, recordRecent: false)
    }

    func setRadarRadius(_ radius: Double) {
        guard selectedRadarRadius != radius else { return }
        selectedRadarRadius = radius
        currentRadarBBox = nil
        pendingViewportRecenter = true
        Task {
            await refreshRadar()
        }
    }

    func refreshHistory() async {
        historyFetchTask?.cancel()
        historyGen &+= 1
        let gen = historyGen

        isHistoryLoading = true
        historyErrorMessage = nil

        guard backend.isAvailable else {
            historyErrorMessage = WxCLIError.binaryMissing.errorDescription
            isHistoryLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let days = historyDaysCount
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.historyGen == gen {
                    self.isHistoryLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchHistory(
                    location: loc.isEmpty ? nil : loc,
                    days: days,
                    units: currentUnits
                )
                guard !Task.isCancelled, self.historyGen == gen else { return }
                self.historyPayload = res
                self.lastHistoryRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.historyGen == gen else { return }
                self.historyErrorMessage = error.localizedDescription
            }
        }
        historyFetchTask = task
        await task.value
    }

    func refreshClimate() async {
        climateFetchTask?.cancel()
        climateGen &+= 1
        let gen = climateGen

        isClimateLoading = true
        climateErrorMessage = nil

        guard backend.isAvailable else {
            climateErrorMessage = WxCLIError.binaryMissing.errorDescription
            isClimateLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.climateGen == gen {
                    self.isClimateLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchClimate(
                    location: loc.isEmpty ? nil : loc,
                    units: currentUnits
                )
                guard !Task.isCancelled, self.climateGen == gen else { return }
                self.climatePayload = res
                self.lastClimateRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.climateGen == gen else { return }
                self.climateErrorMessage = error.localizedDescription
            }
        }
        climateFetchTask = task
        await task.value
    }

    func refreshSounding(station: String? = nil) async {
        soundingFetchTask?.cancel()
        soundingGen &+= 1
        let gen = soundingGen

        isSoundingLoading = true
        soundingErrorMessage = nil

        guard backend.isAvailable else {
            soundingErrorMessage = WxCLIError.binaryMissing.errorDescription
            isSoundingLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.soundingGen == gen {
                    self.isSoundingLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchSounding(
                    location: loc.isEmpty ? nil : loc,
                    station: station,
                    units: currentUnits
                )
                guard !Task.isCancelled, self.soundingGen == gen else { return }
                self.soundingPayload = res
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.soundingGen == gen else { return }
                self.soundingErrorMessage = error.localizedDescription
            }
        }
        soundingFetchTask = task
        await task.value
    }

    func refreshTropics(storm: String? = nil) async {
        tropicsFetchTask?.cancel()
        tropicsGen &+= 1
        let gen = tropicsGen

        isTropicsLoading = true
        tropicsErrorMessage = nil

        guard backend.isAvailable else {
            tropicsErrorMessage = WxCLIError.binaryMissing.errorDescription
            isTropicsLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.tropicsGen == gen {
                    self.isTropicsLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchTropics(
                    location: loc.isEmpty ? nil : loc,
                    storm: storm,
                    units: currentUnits
                )
                guard !Task.isCancelled, self.tropicsGen == gen else { return }
                self.tropicsPayload = res
                self.lastTropicsRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.tropicsGen == gen else { return }
                self.tropicsErrorMessage = error.localizedDescription
            }
        }
        tropicsFetchTask = task
        await task.value
    }

    func refreshBriefing() async {
        briefingFetchTask?.cancel()
        briefingGen &+= 1
        let gen = briefingGen

        isBriefingLoading = true
        briefingErrorMessage = nil

        guard backend.isAvailable else {
            briefingErrorMessage = WxCLIError.binaryMissing.errorDescription
            isBriefingLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.briefingGen == gen {
                    self.isBriefingLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchBriefing(location: loc.isEmpty ? nil : loc)
                guard !Task.isCancelled, self.briefingGen == gen else { return }
                self.briefingPayload = res
                self.lastBriefingRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.briefingGen == gen else { return }
                self.briefingErrorMessage = error.localizedDescription
            }
        }
        briefingFetchTask = task
        await task.value
    }

    func refreshWindow(activity: String? = nil) async {
        windowFetchTask?.cancel()
        windowGen &+= 1
        let gen = windowGen
        if let activity {
            selectedWindowActivity = activity
        }

        isWindowLoading = true
        windowErrorMessage = nil

        guard backend.isAvailable else {
            windowErrorMessage = WxCLIError.binaryMissing.errorDescription
            isWindowLoading = false
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let act = selectedWindowActivity
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.windowGen == gen {
                    self.isWindowLoading = false
                }
            }
            do {
                let res = try await self.backend.fetchWindow(
                    location: loc.isEmpty ? nil : loc,
                    activity: act,
                    units: currentUnits
                )
                guard !Task.isCancelled, self.windowGen == gen else { return }
                self.windowReport = res
                self.lastWindowRefreshed = Date()
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.windowGen == gen else { return }
                self.windowErrorMessage = error.localizedDescription
            }
        }
        windowFetchTask = task
        await task.value
    }

    func refreshGrid() async {
        gridFetchTask?.cancel()
        gridGen &+= 1
        let gen = gridGen

        isGridLoading = true

        guard backend.isAvailable else {
            isGridLoading = false
            return
        }

        let favs = favorites
        guard !favs.isEmpty else {
            gridCards = []
            isGridLoading = false
            return
        }

        let currentCards = gridCards
        var updatedCards: [LocationGridCardData] = []
        for f in favs {
            let key = f.value.isEmpty ? f.name : f.value
            let name = f.name.isEmpty ? f.value : f.name
            if let existing = currentCards.first(where: { $0.locationKey.caseInsensitiveCompare(key) == .orderedSame }) {
                var c = existing
                c.isLoading = true
                updatedCards.append(c)
            } else {
                updatedCards.append(LocationGridCardData(
                    locationKey: key,
                    displayName: name,
                    payload: nil,
                    isLoading: true,
                    errorMessage: nil,
                    lastUpdated: nil
                ))
            }
        }
        gridCards = updatedCards

        let currentUnits = self.units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.gridGen == gen {
                    self.isGridLoading = false
                }
            }

            let maxConcurrent = 4
            var nextIndex = 0

            await withTaskGroup(of: (String, Result<WxPayload, Error>).self) { group in
                let initialCount = min(maxConcurrent, favs.count)
                for _ in 0..<initialCount {
                    let f = favs[nextIndex]
                    nextIndex += 1
                    let key = f.value.isEmpty ? f.name : f.value
                    group.addTask { [backend = self.backend] in
                        do {
                            let p = try await backend.fetch(location: key, units: currentUnits)
                            return (key, .success(p))
                        } catch {
                            return (key, .failure(error))
                        }
                    }
                }

                for await (key, res) in group {
                    guard !Task.isCancelled, self.gridGen == gen else {
                        group.cancelAll()
                        return
                    }
                    if let idx = self.gridCards.firstIndex(where: { $0.locationKey.caseInsensitiveCompare(key) == .orderedSame }) {
                        self.gridCards[idx].isLoading = false
                        switch res {
                        case .success(let p):
                            self.gridCards[idx].payload = p
                            self.gridCards[idx].lastUpdated = Date()
                            self.gridCards[idx].errorMessage = nil
                            if let locName = p.conditions?.location, !locName.isEmpty {
                                self.gridCards[idx].displayName = locName
                            }
                        case .failure(let err):
                            if !(err is CancellationError) {
                                self.gridCards[idx].errorMessage = err.localizedDescription
                            }
                        }
                    }
                    if nextIndex < favs.count {
                        let f = favs[nextIndex]
                        nextIndex += 1
                        let nextKey = f.value.isEmpty ? f.name : f.value
                        group.addTask { [backend = self.backend] in
                            do {
                                let p = try await backend.fetch(location: nextKey, units: currentUnits)
                                return (nextKey, .success(p))
                            } catch {
                                return (nextKey, .failure(error))
                            }
                        }
                    }
                }
            }
            if !Task.isCancelled, self.gridGen == gen {
                self.lastGridRefreshed = Date()
            }
        }
        gridFetchTask = task
        await task.value
    }

    func refreshSingleGridCard(_ locationKey: String) async {
        guard let idx = gridCards.firstIndex(where: { $0.locationKey.caseInsensitiveCompare(locationKey) == .orderedSame }) else { return }
        gridCards[idx].isLoading = true
        let currentUnits = self.units
        do {
            let p = try await backend.fetch(location: locationKey, units: currentUnits)
            gridCards[idx].payload = p
            gridCards[idx].lastUpdated = Date()
            gridCards[idx].errorMessage = nil
            if let locName = p.conditions?.location, !locName.isEmpty {
                gridCards[idx].displayName = locName
            }
        } catch {
            gridCards[idx].errorMessage = error.localizedDescription
        }
        gridCards[idx].isLoading = false
    }

    func refresh(priority: TaskPriority = .userInitiated) async {
        weatherFetchTask?.cancel()
        weatherGen &+= 1
        let gen = weatherGen

        isLoading = true
        // A weather refresh must not wipe the location-off notice. That banner
        // stays until authorization becomes allowed.
        let keepLocationOff = errorMessage == LocationManagerError.accessOffMessage
        if !keepLocationOff {
            errorMessage = nil
        }

        guard backend.isAvailable else {
            if !keepLocationOff {
                errorMessage = WxCLIError.binaryMissing.errorDescription
            }
            isLoading = false
            updateStatusItemChrome()
            return
        }

        let loc = locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let currentUnits = units
        let task = Task { @MainActor [weak self] in
            guard let self else { return }
            defer {
                if self.weatherGen == gen {
                    self.isLoading = false
                }
            }
            do {
                let result = try await self.backend.fetch(
                    location: loc.isEmpty ? nil : loc,
                    units: currentUnits,
                    priority: priority,
                    hourly: true
                )
                guard !Task.isCancelled, self.weatherGen == gen else { return }
                self.payload = result
                self.lastRefreshed = Date()
                self.updateStatusItemChrome()
                self.notifySevereAlertsIfNeeded(result.alerts)
            } catch is CancellationError {
                return
            } catch {
                guard !Task.isCancelled, self.weatherGen == gen else { return }
                if !keepLocationOff {
                    self.errorMessage = error.localizedDescription
                }
                self.updateStatusItemChrome()
            }
        }
        weatherFetchTask = task
        await task.value
    }

    static let severeNotificationCategoryID = "WX_SEVERE_ALERT"
    static let openRadarNotificationActionID = "WX_OPEN_RADAR"
    static let viewAdvisoryNotificationActionID = "WX_VIEW_ADVISORY"

    private func notifySevereAlertsIfNeeded(_ alerts: [Alert]) {
        guard Bundle.main.bundleURL.pathExtension == "app" else { return }
        let cfg = WxConfig.load()
        if cfg.notifications == false {
            return
        }
        let filter = WxAppPreferences.alertSeverityFilter
        let center = UNUserNotificationCenter.current()
        var addedAny = false
        for alert in alerts {
            guard !notifiedAlertIDs.contains(alert.id) else { continue }
            guard filter.matches(alert) else { continue }

            notifiedAlertIDs.insert(alert.id)
            notifiedAlertOrder.append(alert.id)
            if notifiedAlertOrder.count > 100 {
                let evicted = notifiedAlertOrder.removeFirst()
                notifiedAlertIDs.remove(evicted)
            }
            addedAny = true

            let content = UNMutableNotificationContent()
            content.title = "⚠️ " + alert.event.uppercased()
            if let area = alert.area, !area.isEmpty {
                content.subtitle = area
            } else if let loc = payload?.conditions?.location {
                content.subtitle = loc
            }
            content.body = alert.headline ?? alert.description ?? "Severe weather warning in effect."
            content.sound = alert.isWarning ? .defaultCritical : .default
            content.categoryIdentifier = Self.severeNotificationCategoryID
            content.userInfo = ["alertID": alert.id]

            let request = UNNotificationRequest(
                identifier: alert.id,
                content: content,
                trigger: nil
            )
            center.add(request) { err in
                if let err {
                    print("[Severe Alert Notification Error] \(err.localizedDescription)")
                }
            }
        }
        if addedAny && ProcessInfo.processInfo.environment["WX_UI_TEST"] != "1" {
            WxAppPreferences.saveNotifiedAlertIDs(notifiedAlertOrder)
        }
    }

    func setMenuBarFormat(_ format: MenuBarFormat) {
        menuBarFormat = format
        WxConfig.setMenuBarFormat(format.rawValue)
        updateStatusItemChrome()
    }

    var activeAlerts: [Alert] {
        payload?.alerts ?? []
    }

    var hasActiveWarning: Bool {
        activeAlerts.contains { $0.isWarning }
    }

    var hasActiveWatchOrAdvisory: Bool {
        activeAlerts.contains { $0.isWatch || $0.isAdvisory }
    }

    var tacticalStationTag: String {
        if let st = payload?.conditions?.station, !st.isEmpty {
            let upper = st.uppercased()
            if upper.count == 4 && upper.hasPrefix("K") {
                return String(upper.dropFirst())
            }
            if upper.count <= 4 && upper != "OPENMETEO" {
                return upper
            }
        }
        if let loc = payload?.conditions?.location, !loc.isEmpty {
            let words = loc.split(separator: " ")
            if let first = words.first {
                let letters = first.filter { $0.isLetter }.prefix(3).uppercased()
                if !letters.isEmpty {
                    return String(letters)
                }
            }
        }
        return "WX"
    }

    static func windArrow(for direction: String?) -> String {
        guard let dir = direction?.uppercased().trimmingCharacters(in: .whitespacesAndNewlines) else { return "" }
        switch dir {
        case "N": return "↓"
        case "NNE", "NE": return "↙"
        case "ENE", "E": return "←"
        case "ESE", "SE": return "↖"
        case "SSE", "S": return "↑"
        case "SSW", "SW": return "↗"
        case "WSW", "W": return "→"
        case "WNW", "NW": return "↘"
        case "NNW": return "↓"
        default: return ""
        }
    }

    var tacticalWindString: String {
        guard let c = payload?.conditions else { return "" }
        let speed: String
        if units == "metric" {
            guard let w = c.windKph else { return "" }
            speed = String(format: "%.0fkm/h", w)
        } else {
            guard let w = c.windMph else { return "" }
            speed = String(format: "%.0fmph", w)
        }
        let arrow = Self.windArrow(for: c.windDirection)
        return "\(arrow)\(speed)"
    }

    var tacticalStatusText: String {
        let tag = tacticalStationTag
        let temp = displayTemp
        let wind = tacticalWindString
        if wind.isEmpty {
            return "[\(tag)] \(temp)"
        }
        return "[\(tag)] \(temp) \(wind)"
    }

    var displayTemp: String {
        guard let c = payload?.conditions else { return "--" }
        if units == "metric" {
            if let t = c.temperatureC { return String(format: "%.0f°", t) }
        } else {
            if let t = c.temperatureF { return String(format: "%.0f°", t) }
        }
        return "--"
    }

    var statusSymbol: String {
        ConditionSymbol.resolvedSystemName(
            for: payload,
            nowcast: nowcastPayload?.nowcast
        )
    }

    var isNight: Bool {
        ConditionSymbol.isNight(for: payload)
    }

    var resolvedConditionDescription: String? {
        ConditionSymbol.resolvedDescription(for: payload)
    }

    private func updateStatusItemChrome() {
        NotificationCenter.default.post(name: .wxWeatherDidUpdate, object: nil)
    }
}

extension Notification.Name {
    static let wxWeatherDidUpdate = Notification.Name("wxWeatherDidUpdate")
    static let wxOpenDeskWindow = Notification.Name("wxOpenDeskWindow")
    static let wxOpenDeskRadar = Notification.Name("wxOpenDeskRadar")
    /// Posted by the status-menu Settings… item. AppDelegate presents Settings.
    static let wxOpenSettings = Notification.Name("wxOpenSettings")
    static let wxFocusLocationSearch = Notification.Name("wxFocusLocationSearch")
    static let wxToggleSidebar = Notification.Name("wxToggleSidebar")
    static let wxPreferencesDidChange = Notification.Name("wxPreferencesDidChange")
}
