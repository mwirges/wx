import Combine
import Foundation
import UIKit

enum IOSTab: String, CaseIterable, Identifiable {
    case surface = "Surface"
    case tactical = "Tactical"
    case radar = "Radar"
    case severe = "Severe"
    case tropics = "Tropics"
    case config = "Config"

    var id: String { rawValue }

    var symbol: String {
        switch self {
        case .surface: return "sun.max.fill"
        case .tactical: return "safari.fill"
        case .radar: return "dot.radiowaves.left.and.right"
        case .severe: return "bolt.fill"
        case .tropics: return "hurricane"
        case .config: return "slider.horizontal.3"
        }
    }
}

enum IOSFreshnessTone: Equatable {
    case nominal
    case stale
    case error
}

struct IOSRadarPicture: Identifiable {
    let id: Int
    let image: CGImage
    let validTime: String
}

/// Isolates 10 Hz radar frame ticks from IOSStore so SurfaceView does not re-render
/// at 10 fps on iPad split view.
@MainActor
final class IOSRadarLoopState: ObservableObject {
    @Published var loopFrame = 0
    @Published var loopTicks = 0
    @Published var loopPlaying = false
    @Published var ticksAtPause = 0
    @Published var ticksWhilePaused = 0
    @Published var pauseCount = 0
    @Published private(set) var pictures: [IOSRadarPicture] = []

    var currentImage: CGImage? {
        guard pictures.indices.contains(loopFrame) else { return nil }
        return pictures[loopFrame].image
    }

    func currentValidTime(fallback: String?) -> String? {
        if pictures.indices.contains(loopFrame) {
            return pictures[loopFrame].validTime
        }
        return fallback
    }

    func replacePictures(_ next: [IOSRadarPicture]) {
        pictures = next
        if pictures.isEmpty || loopFrame >= pictures.count {
            loopFrame = 0
        }
    }

    func reset() {
        pictures = []
        loopFrame = 0
    }
}

@MainActor
final class IOSStore: ObservableObject {
    @Published var tab: IOSTab = .surface
    @Published var tacticalSubTab: TacticalSubTab = .sensors
    @Published var place: String = ""
    @Published var units: String = "imperial"
    @Published var providerPreference: String = "auto"
    @Published var notificationsEnabled: Bool = true
    @Published var payload: WxPayload?
    @Published var nowcast: NowcastPayloadDTO?
    @Published var outdoorWindow: OutdoorWindowDTO?
    @Published var radar: RadarPayload?
    @Published var spc: SPCPayloadDTO?
    @Published var tropics: TropicsPayloadDTO?
    @Published var climate: ClimatePayloadDTO?
    @Published var cpcOutlook: CPCPayloadDTO?
    @Published var briefing: BriefingPayloadDTO?
    @Published var sounding: SoundingPayloadDTO?
    @Published var isLoading = false
    @Published var isLocating = false
    @Published var radarLoading = false
    @Published var severeLoading = false
    @Published var tropicsLoading = false
    @Published var climateLoading = false
    @Published var outlooksLoading = false
    @Published var soundingLoading = false
    @Published var surfaceError: String?
    @Published var radarError: String?
    @Published var severeError: String?
    @Published var tropicsError: String?
    @Published var climateError: String?
    @Published var outlooksError: String?
    @Published var briefingError: String?
    @Published var soundingError: String?
    @Published var locationNote: String?
    @Published var lastRefreshed: Date?
    @Published private(set) var foreground = true
    @Published private(set) var userPausedRadarLoop = false
    @Published var selectedRadarProduct: String = "composite-reflectivity"
    /// `0` means Auto (Viewport); positive values are km radii (150, 200, 500, 1000, 2000).
    @Published var selectedRadarRadius: Double = 200
    @Published private(set) var radarViewportRevision = 0
    @Published private(set) var radarHasCustomBBox = false
    @Published var favorites: [WxLocationEntry] = []
    @Published var recentLocations: [String] = []
    /// True while the iPad split keeps the radar pane on screen. iPhone leaves this false,
    /// so the loop still runs only on the Radar tab there.
    @Published private(set) var radarPaneOnScreen = false
    @Published private(set) var refreshCount = 0
    @Published private(set) var liveStatus = "pending"
    @Published private(set) var liveActivityID = "none"

    let radarLoop = IOSRadarLoopState()
    let showsPowerProbe: Bool
    let showsLiveProbe: Bool
    let client: any IOSWeatherClient
    let staleAfter: TimeInterval = 5 * 60
    private let clock: any IOSClock
    private let locator = IOSLocation()
    private let pixelOverride: Int?
    private var didBoot = false
    private let loopIntervalMs: Int
    private var loopTask: Task<Void, Never>?
    private var refreshTask: Task<Void, Never>?
    private var asyncLocationTask: Task<Void, Never>?
    private var didConsiderActivity = false
    private var surfaceRequestGeneration = 0
    private var radarRequestGeneration = 0
    private var severeRequestGeneration = 0
    private var tropicsRequestGeneration = 0
    private var climateRequestGeneration = 0
    private var outlooksRequestGeneration = 0
    private var soundingRequestGeneration = 0
    private var currentRadarBBox: RadarBBox?
    private var lastPublishedLocation: String = ""

    init(
        client: (any IOSWeatherClient)? = nil,
        clock: (any IOSClock)? = nil,
        radarPixelLimit: Int? = nil
    ) {
        let resolved = clock ?? IOSClocks.make()
        self.clock = resolved
        self.showsPowerProbe = resolved is AdjustableClock
        self.showsLiveProbe = ProcessInfo.processInfo.environment["WX_LIVE_ACTIVITY_TEST"] == "1"
        self.client = client ?? IOSClients.make()
        self.loopIntervalMs = IOSLoopTiming.intervalMilliseconds()
        self.pixelOverride = radarPixelLimit
    }

    var radarPixelLimit: Int {
        if let pixelOverride { return pixelOverride }
        return UIDevice.current.userInterfaceIdiom == .pad ? 1024 : 800
    }

    var atmosphereRegime: WxAtmosphereRegime {
        WxAtmosphereRegime.resolve(
            conditions: payload?.conditions,
            alerts: payload?.alerts ?? [],
            astronomy: payload?.conditions?.astronomy ?? payload?.astronomy,
            nowcast: resolvedNowcast,
            forecast: payload?.forecast,
            now: clock.now()
        )
    }

    var resolvedNowcast: NowcastDTO? {
        nowcast?.nowcast ?? payload?.conditions?.nowcast ?? payload?.nowcast
    }

    var nowcastHeadline: String? {
        if let headline = resolvedNowcast?.headline, !headline.isEmpty {
            return headline
        }
        return nil
    }

    var isAnyLoading: Bool {
        isLoading || radarLoading || severeLoading || tropicsLoading || climateLoading || outlooksLoading || soundingLoading
    }

    var activeTabError: String? {
        switch tab {
        case .surface, .config:
            return surfaceError
        case .tactical:
            switch tacticalSubTab {
            case .sensors: return surfaceError
            case .climate: return climateError
            case .outlooks: return outlooksError ?? briefingError
            case .sounding: return soundingError
            }
        case .radar:
            return radarError
        case .severe:
            return severeError
        case .tropics:
            return tropicsError
        }
    }

    func currentTime() -> Date {
        clock.now()
    }

    func isStale(at now: Date? = nil) -> Bool {
        guard let lastRefreshed else { return false }
        return (now ?? clock.now()).timeIntervalSince(lastRefreshed) > staleAfter
    }

    func freshnessTone(at now: Date? = nil) -> IOSFreshnessTone {
        if activeTabError != nil || surfaceError != nil {
            return .error
        }
        guard let lastRefreshed else {
            return .nominal
        }
        let age = (now ?? clock.now()).timeIntervalSince(lastRefreshed)
        if age > 30 * 60 {
            return .error
        }
        if age > staleAfter {
            return .stale
        }
        return .nominal
    }

    func freshnessText(at now: Date? = nil) -> String {
        if isLoading {
            return "Syncing…"
        }
        guard let lastRefreshed else {
            return surfaceError != nil ? "Offline" : "No data"
        }
        let age = max(0, (now ?? clock.now()).timeIntervalSince(lastRefreshed))
        if age < 60 {
            return "Just now"
        }
        if age < 3600 {
            return "\(Int(age / 60))m ago"
        }
        return "\(Int(age / 3600))h ago"
    }

    var refreshedLabel: String {
        freshnessText()
    }

    // MARK: - Radar Transport & Controls

    func toggleRadarPlayback() {
        guard radarLoop.pictures.count > 1 else { return }
        userPausedRadarLoop.toggle()
        syncRadarLoop()
    }

    func stepRadarFrame(by delta: Int) {
        guard !radarLoop.pictures.isEmpty else { return }
        userPausedRadarLoop = true
        syncRadarLoop()
        let count = radarLoop.pictures.count
        radarLoop.loopFrame = ((radarLoop.loopFrame + delta) % count + count) % count
    }

    func seekRadarFrame(to index: Int) {
        guard radarLoop.pictures.indices.contains(index) else { return }
        userPausedRadarLoop = true
        syncRadarLoop()
        radarLoop.loopFrame = index
    }

    func setRadarProduct(_ product: String) {
        guard selectedRadarProduct != product else { return }
        selectedRadarProduct = product
        let activeBBox = radarHasCustomBBox ? currentRadarBBox : nil
        Task { await loadRadar(bbox: activeBBox) }
    }

    func setRadarRadius(_ radius: Double) {
        if selectedRadarRadius == radius && !radarHasCustomBBox {
            radarViewportRevision += 1
            return
        }
        selectedRadarRadius = radius
        radarHasCustomBBox = false
        currentRadarBBox = nil
        Task {
            await loadRadar(recenterAfter: true)
        }
    }

    func recenterRadar() {
        if radarHasCustomBBox || radar == nil {
            radarHasCustomBBox = false
            currentRadarBBox = nil
            Task {
                await loadRadar(recenterAfter: true)
            }
        } else {
            radarViewportRevision += 1
        }
    }

    // MARK: - Favorites & Config

    func reloadSavedStations() {
        let cfg = WxConfig.load()
        favorites = cfg.favorites ?? []
        recentLocations = cfg.recentLocations ?? []
    }

    func isFavorite(_ location: String) -> Bool {
        let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return false }
        let matchesDirect = favorites.contains {
            $0.name.caseInsensitiveCompare(clean) == .orderedSame ||
            $0.value.caseInsensitiveCompare(clean) == .orderedSame
        }
        if matchesDirect {
            return true
        }
        if clean.caseInsensitiveCompare(place.trimmingCharacters(in: .whitespacesAndNewlines)) == .orderedSame,
           let resolved = payload?.conditions?.location?.trimmingCharacters(in: .whitespacesAndNewlines),
           !resolved.isEmpty {
            return favorites.contains {
                $0.name.caseInsensitiveCompare(resolved) == .orderedSame ||
                $0.value.caseInsensitiveCompare(resolved) == .orderedSame
            }
        }
        return false
    }

    func toggleFavorite(_ location: String) {
        let clean = location.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        let isActivePlace = clean.caseInsensitiveCompare(place.trimmingCharacters(in: .whitespacesAndNewlines)) == .orderedSame
        let resolvedName = isActivePlace
            ? (payload?.conditions?.location?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            : nil
        if isFavorite(clean) {
            WxConfig.removeFavorite(nameOrValue: clean)
            if let resolvedName {
                WxConfig.removeFavorite(nameOrValue: resolvedName)
            }
        } else {
            WxConfig.addFavorite(name: resolvedName ?? clean, value: clean)
        }
        reloadSavedStations()
    }

    func removeFavorite(_ nameOrValue: String) {
        WxConfig.removeFavorite(nameOrValue: nameOrValue)
        reloadSavedStations()
    }

    func applyConfigPreferences(provider: String, notifications: Bool) {
        let cleanProvider = provider.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let storedProvider = (cleanProvider.isEmpty || cleanProvider == "auto") ? nil : cleanProvider
        var cfg = WxConfig.load()
        cfg.provider = storedProvider
        cfg.notifications = notifications
        WxConfig.save(cfg)
        providerPreference = storedProvider ?? "auto"
        notificationsEnabled = notifications
        if notifications {
            Task { _ = await AlertNotificationManager.requestPermissionIfNeeded() }
        }
        Task { await refreshVisible() }
    }

    // MARK: - Test Probes

    func advanceTestClock(by seconds: TimeInterval = 6 * 60) {
        guard let adjustable = clock as? AdjustableClock else { return }
        adjustable.advance(by: seconds)
    }

    func injectLiveOnset() async {
        await injectLive(onsetMinutes: 20)
    }

    func injectLiveDry() async {
        await injectLive(onsetMinutes: nil)
    }

    // MARK: - Boot & Lifecycle

    func boot() async {
        guard !didBoot else { return }
        didBoot = true
        seedFromEnvironment()
        let cfg = WxConfig.load()
        units = cfg.units == "metric" ? "metric" : "imperial"
        providerPreference = (cfg.provider?.isEmpty == false) ? cfg.provider! : "auto"
        notificationsEnabled = cfg.notifications ?? true
        favorites = cfg.favorites ?? []
        recentLocations = cfg.recentLocations ?? []
        let saved = (cfg.defaultLocation ?? "").trimmingCharacters(in: .whitespacesAndNewlines)

        // Load saved defaultLocation immediately without blocking up to 20s on GPS.
        if !saved.isEmpty {
            applyPerLocationOverrides(for: saved, from: cfg)
            place = saved
            await refreshSurface()
            return
        }

        let env = ProcessInfo.processInfo.environment
        if env["WX_SKIP_LOCATION"] == "1" || env["WX_UI_TEST"] == "1" {
            surfaceError = "Set a place in Config."
            return
        }
        if env["WX_LOCATION_MODE"] == "denied" {
            locationNote = "Location denied. Set a place in Config."
            surfaceError = locationNote
            return
        }

        // No saved location: resolve GPS asynchronously without blocking initial render.
        asyncLocationTask?.cancel()
        asyncLocationTask = Task { [weak self] in
            await self?.resolveInitialLocationAsynchronously()
        }
    }

    private func resolveInitialLocationAsynchronously() async {
        isLocating = true
        defer { isLocating = false }
        do {
            let found = try await locator.oneShot()
            guard !Task.isCancelled else { return }
            locationNote = nil
            save(place: found, units: units)
        } catch {
            guard !Task.isCancelled else { return }
            let mapped = IOSLocationError.classify(error)
            locationNote = locationFailureMessage(mapped, hasSaved: false)
            if place.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                surfaceError = locationNote
            }
        }
    }

    func noteForeground(_ active: Bool) {
        if active == foreground {
            syncRadarLoop()
            if active {
                considerStaleRefresh()
            }
            return
        }
        if !active {
            foreground = false
            syncRadarLoop()
            return
        }
        if radarLoop.loopTicks > radarLoop.ticksAtPause {
            radarLoop.ticksWhilePaused += radarLoop.loopTicks - radarLoop.ticksAtPause
        }
        radarLoop.ticksAtPause = radarLoop.loopTicks
        foreground = true
        syncRadarLoop()
        considerStaleRefresh()
    }

    func setRadarPaneOnScreen(_ onScreen: Bool) {
        if radarPaneOnScreen != onScreen {
            radarPaneOnScreen = onScreen
        }
        syncRadarLoop()
    }

    func syncRadarLoop() {
        if !wantsRadarLoop {
            userPausedRadarLoop = false
        }
        if foreground && wantsRadarLoop && !userPausedRadarLoop && radarLoop.pictures.count > 1 {
            startRadarLoop()
        } else {
            stopRadarLoop()
        }
    }

    private var wantsRadarLoop: Bool {
        tab == .radar || radarPaneOnScreen
    }

    func ensure(_ tab: IOSTab) async {
        syncRadarLoop()
        switch tab {
        case .surface, .config:
            if payload == nil, !place.isEmpty, !isLoading {
                await refreshSurface()
            }
        case .tactical:
            if payload == nil, !place.isEmpty, !isLoading {
                await refreshSurface()
            }
            await ensureTacticalSubTab(tacticalSubTab)
        case .radar:
            if radar == nil, !radarLoading {
                await loadRadar()
            }
        case .severe:
            if spc == nil, !severeLoading {
                await loadSevere()
            }
        case .tropics:
            if tropics == nil, !tropicsLoading {
                await loadTropics()
            }
        }
    }

    func ensureTacticalSubTab(_ subTab: TacticalSubTab) async {
        switch subTab {
        case .sensors:
            if payload == nil, !place.isEmpty, !isLoading {
                await refreshSurface()
            }
        case .climate:
            if climate == nil, !climateLoading {
                await loadClimate()
            }
        case .outlooks:
            if (cpcOutlook == nil || briefing == nil), !outlooksLoading {
                await loadOutlooksAndBriefing()
            }
        case .sounding:
            if sounding == nil, !soundingLoading {
                await loadSounding()
            }
        }
    }

    func selectTacticalSubTab(_ subTab: TacticalSubTab) {
        tacticalSubTab = subTab
        Task { await ensureTacticalSubTab(subTab) }
    }

    func save(place: String, units: String) {
        asyncLocationTask?.cancel()
        let clean = place.trimmingCharacters(in: .whitespacesAndNewlines)
        let nextUnits = units == "metric" ? "metric" : "imperial"
        var cfg = WxConfig.load()
        cfg.defaultLocation = clean.isEmpty ? nil : clean
        cfg.units = nextUnits
        WxConfig.save(cfg)
        if !clean.isEmpty {
            WxConfig.addRecent(location: clean)
        }
        reloadSavedStations()
        self.place = clean
        self.units = nextUnits
        if !clean.isEmpty {
            applyPerLocationOverrides(for: clean, from: cfg)
        }
        locationNote = nil
        invalidate()
        Task { await refreshVisible() }
    }

    func useCurrentLocation() async {
        isLocating = true
        defer { isLocating = false }
        do {
            let found = try await locator.oneShot()
            locationNote = nil
            save(place: found, units: units)
        } catch {
            let mapped = IOSLocationError.classify(error)
            let saved = place.trimmingCharacters(in: .whitespacesAndNewlines)
            let msg = locationFailureMessage(mapped, hasSaved: !saved.isEmpty)
            locationNote = msg
            if saved.isEmpty {
                surfaceError = msg
            }
        }
    }

    private func locationFailureMessage(_ err: IOSLocationError, hasSaved: Bool) -> String {
        let suffix = hasSaved ? "Using saved place." : "Set a place in Config."
        switch err {
        case .denied, .restricted:
            return "Location denied. \(suffix)"
        case .timeout:
            return "Location timed out. \(suffix)"
        case .network:
            return "Location network unavailable. \(suffix)"
        case .notAvailable:
            return "Location unavailable. \(suffix)"
        }
    }

    // MARK: - Weather Fetches

    func refreshVisible() async {
        guard !place.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            surfaceError = "Set a place in Config."
            return
        }
        await refreshSurface()
        switch tab {
        case .severe:
            await loadSevere()
        case .tropics:
            await loadTropics()
        case .tactical:
            switch tacticalSubTab {
            case .sensors:
                break
            case .climate:
                await loadClimate()
            case .outlooks:
                await loadOutlooksAndBriefing()
            case .sounding:
                await loadSounding()
            }
        case .radar:
            if radarHasCustomBBox, let bbox = currentRadarBBox {
                await loadRadar(bbox: bbox)
            }
        case .surface, .config:
            break
        }
    }

    func refreshSurface() async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else {
            surfaceError = "Set a place in Config."
            return
        }

        surfaceRequestGeneration += 1
        let surfaceGen = surfaceRequestGeneration
        radarRequestGeneration += 1
        let radarGen = radarRequestGeneration

        isLoading = true
        radarLoading = true
        surfaceError = nil
        radarError = nil
        radarHasCustomBBox = false
        currentRadarBBox = nil
        refreshCount += 1

        let client = self.client
        let units = self.units
        let forecastArgs = buildForecastArgs(location: whereTo, units: units)
        let radarArgs = buildRadarArgs(
            location: whereTo,
            product: selectedRadarProduct,
            radius: selectedRadarRadius,
            bbox: nil
        )

        // Single combined forecast call (conditions, AQI, astronomy, nowcast, hourly, outdoor_window, alerts)
        // plus radar call in parallel.
        async let forecastRaw = fetchIOSWeather(client, args: forecastArgs)
        async let radarRaw = fetchIOSWeather(client, args: radarArgs)

        let forecastResult = await forecastRaw
        let radarResult = await radarRaw

        guard surfaceGen == surfaceRequestGeneration else {
            if radarGen == radarRequestGeneration {
                radarLoading = false
            }
            return
        }

        switch forecastResult {
        case .success(let raw):
            do {
                let decoded = try BridgeJSON.decode(WxPayload.self, from: raw)
                payload = decoded
                let nc = decoded.conditions?.nowcast ?? decoded.nowcast
                nowcast = nc.map { NowcastPayloadDTO(location: decoded.conditions?.location ?? whereTo, nowcast: $0) }
                outdoorWindow = (try? BridgeJSON.decode(IOSForecastExtrasEnvelope.self, from: raw))?.resolvedOutdoorWindow
                lastRefreshed = clock.now()
            } catch {
                surfaceError = error.localizedDescription
            }
        case .failure(let error):
            surfaceError = error.localizedDescription
        }

        if radarGen == radarRequestGeneration {
            switch radarResult {
            case .success(let raw):
                do {
                    try applyRadar(raw)
                } catch {
                    radarError = error.localizedDescription
                }
            case .failure(let error):
                radarError = error.localizedDescription
            }
            radarLoading = false
        }

        isLoading = false
        syncRadarLoop()
        await publishSharedCache()

        if let alerts = payload?.alerts, !alerts.isEmpty {
            let locLabel = payload?.conditions?.location ?? whereTo
            await AlertNotificationManager.notifyNewSevereAlerts(
                alerts,
                location: locLabel,
                enabled: notificationsEnabled
            )
        }
    }

    func loadRadar(bbox: RadarBBox? = nil, recenterAfter: Bool = false) async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else { return }

        radarRequestGeneration += 1
        let gen = radarRequestGeneration
        radarLoading = true
        radarError = nil

        let args = buildRadarArgs(
            location: whereTo,
            product: selectedRadarProduct,
            radius: selectedRadarRadius,
            bbox: bbox
        )

        let result = await fetchIOSWeather(client, args: args)
        guard gen == radarRequestGeneration else { return }
        radarLoading = false

        switch result {
        case .success(let raw):
            do {
                try applyRadar(raw)
                radarHasCustomBBox = (bbox != nil)
                currentRadarBBox = bbox
                if bbox != nil && selectedRadarRadius > 0 {
                    selectedRadarRadius = 0
                }
                if recenterAfter {
                    radarViewportRevision += 1
                }
            } catch {
                radarError = error.localizedDescription
            }
        case .failure(let error):
            radarError = error.localizedDescription
        }
        syncRadarLoop()
        // Only publish home-station radar frames to the Home Screen widget cache.
        if bbox == nil {
            await publishSharedCache()
        }
    }

    func loadSevere() async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else { return }
        severeRequestGeneration += 1
        let gen = severeRequestGeneration
        severeLoading = true
        severeError = nil
        let result = await fetchIOSWeather(client, args: ["spc", "--location", whereTo])
        guard gen == severeRequestGeneration else { return }
        severeLoading = false
        switch result {
        case .success(let raw):
            do {
                spc = try BridgeJSON.decode(SPCPayloadDTO.self, from: raw)
            } catch {
                severeError = error.localizedDescription
            }
        case .failure(let error):
            severeError = error.localizedDescription
        }
    }

    func loadTropics() async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else { return }
        tropicsRequestGeneration += 1
        let gen = tropicsRequestGeneration
        tropicsLoading = true
        tropicsError = nil
        let result = await fetchIOSWeather(client, args: ["tropics", "--location", whereTo])
        guard gen == tropicsRequestGeneration else { return }
        tropicsLoading = false
        switch result {
        case .success(let raw):
            do {
                tropics = try BridgeJSON.decode(TropicsPayloadDTO.self, from: raw)
            } catch {
                tropicsError = error.localizedDescription
            }
        case .failure(let error):
            tropicsError = error.localizedDescription
        }
    }

    func loadClimate() async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else { return }
        climateRequestGeneration += 1
        let gen = climateRequestGeneration
        climateLoading = true
        climateError = nil
        let result = await fetchIOSWeather(client, args: [
            "climate", "--units", units, "--location", whereTo,
        ])
        guard gen == climateRequestGeneration else { return }
        climateLoading = false
        switch result {
        case .success(let raw):
            do {
                climate = try BridgeJSON.decode(ClimatePayloadDTO.self, from: raw)
            } catch {
                climateError = error.localizedDescription
            }
        case .failure(let error):
            climateError = error.localizedDescription
        }
    }

    func loadOutlooksAndBriefing() async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else { return }
        outlooksRequestGeneration += 1
        let gen = outlooksRequestGeneration
        outlooksLoading = true
        outlooksError = nil
        briefingError = nil

        let client = self.client
        async let cpcRaw = fetchIOSWeather(client, args: ["outlook", "--location", whereTo])
        async let briefingRaw = fetchIOSWeather(client, args: ["briefing", "--location", whereTo])

        let cpcResult = await cpcRaw
        let briefingResult = await briefingRaw

        guard gen == outlooksRequestGeneration else { return }
        outlooksLoading = false

        switch cpcResult {
        case .success(let raw):
            do {
                cpcOutlook = try BridgeJSON.decode(CPCPayloadDTO.self, from: raw)
            } catch {
                outlooksError = error.localizedDescription
            }
        case .failure(let error):
            outlooksError = error.localizedDescription
        }

        switch briefingResult {
        case .success(let raw):
            do {
                briefing = try BridgeJSON.decode(BriefingPayloadDTO.self, from: raw)
            } catch {
                briefingError = error.localizedDescription
            }
        case .failure(let error):
            briefingError = error.localizedDescription
        }
    }

    func loadSounding() async {
        let whereTo = place.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !whereTo.isEmpty else { return }
        soundingRequestGeneration += 1
        let gen = soundingRequestGeneration
        soundingLoading = true
        soundingError = nil
        let result = await fetchIOSWeather(client, args: [
            "sounding", "--units", units, "--location", whereTo,
        ])
        guard gen == soundingRequestGeneration else { return }
        soundingLoading = false
        switch result {
        case .success(let raw):
            do {
                sounding = try BridgeJSON.decode(SoundingPayloadDTO.self, from: raw)
            } catch {
                soundingError = error.localizedDescription
            }
        case .failure(let error):
            soundingError = error.localizedDescription
        }
    }

    // MARK: - Command Arg Builders (Testable)

    func buildForecastArgs(location: String, units: String) -> [String] {
        var args = [
            "forecast", "--hourly", "--hours", "24", "--alerts",
            "--units", units, "--location", location,
        ]
        let prov = providerPreference.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if !prov.isEmpty && prov != "auto" {
            args += ["--provider", prov]
        }
        return args
    }

    func buildRadarArgs(
        location: String,
        product: String,
        radius: Double,
        bbox: RadarBBox?
    ) -> [String] {
        var args = [
            "radar", "--raw", "--loop", "--frames", "6",
            "--pixels", "\(radarPixelLimit)",
            "--location", location, "--product", product,
        ]
        if let bbox {
            args += [
                "--bbox",
                String(
                    format: "%.4f,%.4f,%.4f,%.4f",
                    locale: Locale(identifier: "en_US_POSIX"),
                    bbox.minLat, bbox.minLon, bbox.maxLat, bbox.maxLon
                ),
            ]
        } else if radius > 0 {
            args += ["--radius", String(format: "%.0f", locale: Locale(identifier: "en_US_POSIX"), radius)]
        } else {
            args += ["--radius", "200"]
        }
        return args
    }

    // MARK: - Shared Cache & Live Activity Sync

    func publishSharedCache(to directory: URL? = nil) async {
        // Never overwrite valid widget-snapshot.json / radar-thumb.png when fetch failed.
        guard let validPayload = payload else {
            return
        }

        let snapshot = WidgetPublish.snapshot(
            place: place,
            units: units,
            payload: validPayload,
            nowcast: nowcast,
            now: clock.now()
        )
        let sameStation = lastPublishedLocation.caseInsensitiveCompare(snapshot.location) == .orderedSame
        let radarImageB64: String?
        if let base64 = radar?.imageBase64, !base64.isEmpty {
            radarImageB64 = base64
        } else if sameStation, radarError != nil, let dir = directory ?? Optional(WxWidgetCache.liveDirectory()),
                  let existingRadar = WxWidgetCache.read(from: dir).1 {
            radarImageB64 = existingRadar.base64EncodedString()
        } else {
            radarImageB64 = nil
        }

        var cacheError: String?
        do {
            try WidgetPublish.store(snapshot, radarBase64: radarImageB64, to: directory)
            lastPublishedLocation = snapshot.location
        } catch {
            cacheError = error.localizedDescription
        }

        // Sync whenever onset is in the window OR a Live Activity is already running (so it ends when dry).
        let shouldSync = snapshot.cue.shouldRun
            || NowcastLiveActivitySync.hasRunningActivities
            || showsLiveProbe
            || !didConsiderActivity
        didConsiderActivity = true
        guard shouldSync else {
            if let cacheError, showsLiveProbe {
                liveStatus = "failed: cache \(cacheError)"
            }
            return
        }
        let result = await NowcastLiveActivitySync.sync(cue: snapshot.cue, now: clock.now())
        liveActivityID = result.id
        if let cacheError {
            liveStatus = "failed: cache \(cacheError)"
        } else {
            liveStatus = result.status
        }
    }

    private func injectLive(onsetMinutes: Double?) async {
        let now = clock.now()
        let next = onsetMinutes.map { now.addingTimeInterval($0 * 60) }
        let sample = NowcastWindowSample(
            now: now,
            isActivePrecip: false,
            nextPrecipTime: next,
            intervals: []
        )
        let headline = onsetMinutes.map { "Rain starting in ~\(Int($0))m" } ?? "Dry next 6h"
        let cue = LiveActivityCue.make(
            sample: sample,
            location: place.isEmpty ? "New Haven, IN" : place,
            headline: headline,
            phase: onsetMinutes == nil ? "none" : "rain",
            sparkline: onsetMinutes == nil ? "" : " ▂▄▆",
            temperatureText: IOSFormat.observation(payload?.conditions, units: units),
            detail: headline,
            cessationText: ""
        )
        let result = await NowcastLiveActivitySync.sync(cue: cue, now: now)
        liveStatus = result.status
        liveActivityID = result.id
    }

    private func considerStaleRefresh() {
        guard refreshTask == nil else { return }
        guard didBoot, let last = lastRefreshed else { return }
        guard clock.now().timeIntervalSince(last) > staleAfter else { return }
        refreshTask = Task { @MainActor [weak self] in
            await self?.refreshVisible()
            self?.refreshTask = nil
        }
    }

    private func invalidate() {
        surfaceRequestGeneration += 1
        radarRequestGeneration += 1
        severeRequestGeneration += 1
        tropicsRequestGeneration += 1
        climateRequestGeneration += 1
        outlooksRequestGeneration += 1
        soundingRequestGeneration += 1

        payload = nil
        nowcast = nil
        outdoorWindow = nil
        radar = nil
        radarLoop.reset()
        radarHasCustomBBox = false
        currentRadarBBox = nil
        radarViewportRevision += 1
        spc = nil
        tropics = nil
        climate = nil
        cpcOutlook = nil
        briefing = nil
        sounding = nil
        lastRefreshed = nil
        surfaceError = nil
        radarError = nil
        severeError = nil
        tropicsError = nil
        climateError = nil
        outlooksError = nil
        briefingError = nil
        soundingError = nil
        stopRadarLoop()
    }

    private func applyPerLocationOverrides(for location: String, from cfg: WxConfigFile) {
        guard let perLoc = cfg.perLocation else { return }
        let match = perLoc.first { $0.key.caseInsensitiveCompare(location) == .orderedSame }?.value
        guard let match else { return }
        if let u = match.units, u == "metric" || u == "imperial" {
            units = u
        }
        if let p = match.provider, !p.isEmpty {
            providerPreference = p
        }
        if let prod = match.defaultRadarProduct, !prod.isEmpty {
            selectedRadarProduct = prod
        }
        if let rad = match.defaultRadarRadius, rad >= 0 {
            selectedRadarRadius = rad
        }
    }

    private func seedFromEnvironment() {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["WX_DEFAULT_LOCATION"]?.trimmingCharacters(in: .whitespacesAndNewlines),
              !raw.isEmpty else {
            return
        }
        var cfg = WxConfig.load()
        cfg.defaultLocation = raw
        if let units = env["WX_UNITS"], units == "metric" || units == "imperial" {
            cfg.units = units
        }
        WxConfig.save(cfg)
    }

    private func applyRadar(_ raw: String) throws {
        let decoded = try BridgeJSON.decode(RadarPayload.self, from: raw)
        radar = decoded
        radarLoop.replacePictures(pictures(from: decoded))
    }

    private func pictures(from radar: RadarPayload) -> [IOSRadarPicture] {
        var sources: [(String, String)] = radar.frames.map { frame in
            (frame.validTime ?? radar.validTime, frame.imageBase64)
        }
        if sources.isEmpty, !radar.imageBase64.isEmpty {
            sources = [(radar.validTime, radar.imageBase64)]
        }
        var pictures: [IOSRadarPicture] = []
        pictures.reserveCapacity(sources.count)
        for (index, source) in sources.enumerated() {
            autoreleasepool {
                guard let data = Data(base64Encoded: source.1, options: .ignoreUnknownCharacters),
                      let image = UIImage(data: data) else {
                    return
                }
                let decoded = image.preparingForDisplay() ?? image
                guard let cgImage = decoded.cgImage else { return }
                pictures.append(IOSRadarPicture(id: index, image: cgImage, validTime: source.0))
            }
        }
        return pictures
    }

    private func startRadarLoop() {
        guard radarLoop.pictures.count > 1 else {
            stopRadarLoop()
            return
        }
        guard loopTask == nil else {
            radarLoop.loopPlaying = true
            return
        }
        radarLoop.loopPlaying = true
        let intervalNs = UInt64(loopIntervalMs) * 1_000_000
        loopTask = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: intervalNs)
                guard let self, !Task.isCancelled else { return }
                let wanted = self.tab == .radar || self.radarPaneOnScreen
                guard self.foreground, wanted, !self.userPausedRadarLoop, self.radarLoop.pictures.count > 1 else {
                    self.stopRadarLoop()
                    return
                }
                self.radarLoop.loopFrame = (self.radarLoop.loopFrame + 1) % self.radarLoop.pictures.count
                self.radarLoop.loopTicks += 1
            }
        }
    }

    private func stopRadarLoop() {
        let wasPlaying = loopTask != nil || radarLoop.loopPlaying
        if wasPlaying {
            radarLoop.ticksAtPause = radarLoop.loopTicks
            radarLoop.pauseCount += 1
        }
        radarLoop.loopPlaying = false
        loopTask?.cancel()
        loopTask = nil
    }
}

enum IOSFormat {
    static func temperature(f: Double?, c: Double?, units: String) -> String {
        WxTemperature.text(f: f, c: c, units: units)
    }

    static func observation(_ conditions: Conditions?, units: String) -> String {
        temperature(f: conditions?.temperatureF, c: conditions?.temperatureC, units: units)
    }

    static func period(_ period: Period, units: String) -> String {
        period.formattedTemperature(units: units)
    }

    static func hourLabel(_ period: Period) -> String {
        period.formattedHourLabel
    }
}
