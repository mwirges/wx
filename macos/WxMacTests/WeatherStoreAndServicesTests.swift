import AppKit
import CoreLocation
import MapKit
import XCTest

private final class MockWeatherBackend: WeatherBackend, @unchecked Sendable {
    private let lock = NSLock()
    var available = true
    var fetchDelayNs: UInt64 = 0
    var fetchByLocation: [String: WxPayload] = [:]
    var radarPayloadFactory: (@Sendable (String?, RadarBBox?, Double?) -> RadarPayload)?
    var recordedPersistLocations: [String?] = []
    var recordedPersistUnits: [String?] = []
    var fetchCallCount = 0
    var radarCallCount = 0
    var cpcCallCount = 0
    var chaseCallCount = 0
    var spcCallCount = 0
    var historyCallCount = 0
    var climateCallCount = 0
    var tropicsCallCount = 0
    var briefingCallCount = 0
    var windowCallCount = 0
    var radarDelayNs: UInt64 = 0
    var perLocationDelayNs: [String: UInt64] = [:]

    var isAvailable: Bool { available }

    func fetch(location: String?, units: String?, priority: TaskPriority, hourly: Bool) async throws -> WxPayload {
        let key = location ?? ""
        let delay: UInt64 = lock.withLock {
            fetchCallCount += 1
            return perLocationDelayNs[key] ?? fetchDelayNs
        }
        if delay > 0 {
            try await Task.sleep(nanoseconds: delay)
        }
        try Task.checkCancellation()
        return lock.withLock {
            if let explicit = fetchByLocation[key] {
                return explicit
            }
            return MockWeatherBackend.makePayload(location: key.isEmpty ? "Default" : key, tempF: 70)
        }
    }

    func fetchRadar(location: String?, product: String?, radiusKm: Double?, bbox: RadarBBox?, raw: Bool, loop: Bool, frames: Int, priority: TaskPriority) async throws -> RadarPayload {
        let delay: UInt64 = lock.withLock {
            radarCallCount += 1
            return radarDelayNs
        }
        if delay > 0 {
            try await Task.sleep(nanoseconds: delay)
        }
        try Task.checkCancellation()
        if let factory = lock.withLock({ radarPayloadFactory }) {
            return factory(location, bbox, radiusKm)
        }
        return MockWeatherBackend.makeRadarPayload(location: location ?? "Default", bbox: bbox, radiusKm: radiusKm ?? 200)
    }

    func fetchCPC(location: String?) async throws -> CPCPayloadDTO {
        lock.withLock { cpcCallCount += 1 }
        return try JSONDecoder().decode(
            CPCPayloadDTO.self,
            from: Data(#"{"location":"Test","fetched_at":"2026-10-02T18:00:00Z","outlooks":[],"pattern_shift":{"has_shift":false,"summary":"OK"}}"#.utf8)
        )
    }

    func fetchSPC(location: String?) async throws -> SPCPayloadDTO {
        lock.withLock { spcCallCount += 1 }
        return SPCPayloadDTO(location: location, coordinates: nil, fetchedAt: nil, day1: nil, day2: nil, day3: nil, activeMCDs: nil, activeWatches: nil, maxNationalRisk: nil, convectiveSummary: nil)
    }

    func fetchChase() async throws -> ChasePayloadDTO {
        lock.withLock { chaseCallCount += 1 }
        return ChasePayloadDTO(generatedAt: "2026-10-02T18:00:00Z", totalAlerts: 0, totalClusters: 0, spc: nil, clusters: [])
    }

    func fetchHistory(location: String?, days: Int, units: String?) async throws -> HistoryPayloadDTO {
        lock.withLock { historyCallCount += 1 }
        return HistoryPayloadDTO(location: location, latitude: 41.0, longitude: -85.0, elevationM: nil, days: [], summary: HistorySummaryDTO(daysCount: days))
    }

    func fetchNowcast(location: String?, units: String?) async throws -> NowcastPayloadDTO {
        NowcastPayloadDTO(location: location, nowcast: nil)
    }

    func fetchClimate(location: String?, units: String?) async throws -> ClimatePayloadDTO {
        lock.withLock { climateCallCount += 1 }
        return ClimatePayloadDTO(location: location, climate: nil)
    }

    func fetchSounding(location: String?, station: String?, units: String?) async throws -> SoundingPayloadDTO {
        SoundingPayloadDTO(location: location, sounding: nil)
    }

    func fetchTropics(location: String?, storm: String?, units: String?) async throws -> TropicsPayloadDTO {
        lock.withLock { tropicsCallCount += 1 }
        return TropicsPayloadDTO(location: location, tropics: nil)
    }

    func fetchBriefing(location: String?) async throws -> BriefingPayloadDTO {
        lock.withLock { briefingCallCount += 1 }
        return BriefingPayloadDTO(location: location ?? "Test", latitude: 41.0, longitude: -85.0, wfo: "IWX", fetchedAt: "2026-10-02T18:00:00Z", afd: nil, hwo: nil, warnings: nil)
    }

    func fetchWindow(location: String?, activity: String?, units: String?) async throws -> WindowReportDTO {
        lock.withLock { windowCallCount += 1 }
        return WindowReportDTO(location: location ?? "Test", latitude: 41.0, longitude: -85.0, activity: activity ?? "general", generatedAt: "2026-10-02T18:00:00Z", headline: "Great", bestWindow: nil, windows: [])
    }

    func persistConfig(location: String?, units: String?) async throws {
        lock.withLock {
            recordedPersistLocations.append(location)
            recordedPersistUnits.append(units)
        }
    }

    static func makePayload(location: String, tempF: Double) -> WxPayload {
        let json = """
        {"conditions":{"station":"KFWA","location":"\(location)","temperature_f":\(tempF),"temperature_c":\((tempF - 32) * 5 / 9)},"alerts":[]}
        """
        return try! JSONDecoder().decode(WxPayload.self, from: Data(json.utf8))
    }

    static func makeRadarPayload(location: String, bbox: RadarBBox?, radiusKm: Double, frameCount: Int = 3) -> RadarPayload {
        // 1x1 transparent PNG
        let pngB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
        let frames = (0..<frameCount).map { i in
            RadarFrame(validTime: "2026-10-02T18:0\(i):00Z", imageBase64: pngB64)
        }
        let bb = bbox ?? RadarBBox(minLat: 39.0, minLon: -87.0, maxLat: 43.0, maxLon: -83.0)
        return RadarPayload(
            product: "composite-reflectivity",
            productLabel: "Composite",
            location: location,
            station: "KIWX",
            validTime: "2026-10-02T18:0\(max(0, frameCount - 1)):00Z",
            imageBase64: pngB64,
            radiusKm: radiusKm,
            raw: true,
            isComposite: false,
            bbox: bb,
            center: RadarCenter(lat: 41.07, lon: -85.14),
            viewportCenter: nil,
            frames: frames,
            stations: ["KIWX"]
        )
    }
}

private extension RadarPayload {
    init(
        product: String,
        productLabel: String,
        location: String,
        station: String?,
        validTime: String,
        imageBase64: String,
        radiusKm: Double?,
        raw: Bool?,
        isComposite: Bool?,
        bbox: RadarBBox?,
        center: RadarCenter?,
        viewportCenter: RadarCenter?,
        frames: [RadarFrame],
        stations: [String]?
    ) {
        let frameJSON = frames.map { "{\"valid_time\":\"\($0.validTime ?? "")\",\"image_base64\":\"\($0.imageBase64)\"}" }.joined(separator: ",")
        let bboxJSON = bbox.map { "\"bbox\":{\"min_lat\":\($0.minLat),\"min_lon\":\($0.minLon),\"max_lat\":\($0.maxLat),\"max_lon\":\($0.maxLon)}," } ?? ""
        let centerJSON = center.map { "\"center\":{\"lat\":\($0.lat),\"lon\":\($0.lon)}," } ?? ""
        let json = """
        {"product":"\(product)","product_label":"\(productLabel)","location":"\(location)","station":"\(station ?? "")","valid_time":"\(validTime)","image_base64":"\(imageBase64)","radius_km":\(radiusKm ?? 200),"raw":\(raw ?? true),"is_composite":\(isComposite ?? false),\(bboxJSON)\(centerJSON)"frames":[\(frameJSON)]}
        """
        self = try! JSONDecoder().decode(RadarPayload.self, from: Data(json.utf8))
    }
}

final class WeatherStoreAndServicesTests: XCTestCase {
    private var scratch: URL!
    private var previousConfigEnv: String?

    override func setUpWithError() throws {
        scratch = URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
            .appendingPathComponent("wx-unit-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
        previousConfigEnv = ProcessInfo.processInfo.environment["WX_CONFIG"]
        setenv("WX_CONFIG", scratch.appendingPathComponent("config.json").path, 1)
    }

    override func tearDownWithError() throws {
        if let previousConfigEnv {
            setenv("WX_CONFIG", previousConfigEnv, 1)
        } else {
            unsetenv("WX_CONFIG")
        }
        if let scratch {
            try? FileManager.default.removeItem(at: scratch)
        }
    }

    // MARK: - WeatherStore Concurrency, Refresh & Radar Tests

    @MainActor
    func testLocationSwitchCancelsStaleWeatherFetchWithoutOverwritingNewCity() async throws {
        let backend = MockWeatherBackend()
        backend.perLocationDelayNs["SlowCity"] = 400_000_000
        backend.perLocationDelayNs["FastCity"] = 20_000_000
        backend.fetchByLocation["SlowCity"] = MockWeatherBackend.makePayload(location: "SlowCity", tempF: 44)
        backend.fetchByLocation["FastCity"] = MockWeatherBackend.makePayload(location: "FastCity", tempF: 88)

        let store = WeatherStore(backend: backend)
        store.locationInput = "SlowCity"
        let slowTask = Task { await store.refresh() }
        try await Task.sleep(nanoseconds: 50_000_000)

        store.locationInput = "FastCity"
        await store.refresh()
        await slowTask.value

        XCTAssertEqual(store.payload?.conditions?.location, "FastCity")
        XCTAssertEqual(store.payload?.conditions?.temperatureF, 88)
        XCTAssertFalse(store.isLoading)
    }

    @MainActor
    func testChaseAndTropicsJumpDoNotOverwriteDefaultLocation() async throws {
        try #"{"default_location":"New Haven, IN","units":"imperial"}"#
            .write(to: WxConfig.configURL, atomically: true, encoding: .utf8)

        let backend = MockWeatherBackend()
        let store = WeatherStore(backend: backend)
        XCTAssertEqual(store.locationInput, "New Haven, IN")

        store.jumpToRadar(latitude: 27.5, longitude: -80.2)
        try await Task.sleep(nanoseconds: 150_000_000)

        let reloaded = WxConfig.load()
        XCTAssertEqual(reloaded.defaultLocation, "New Haven, IN", "transient radar jump overwrote default_location")
        XCTAssertTrue(backend.recordedPersistLocations.allSatisfy { $0 == nil })
    }

    @MainActor
    func testRecenterAndRadiusChangeClearBBoxAndBumpViewportRevision() async throws {
        let backend = MockWeatherBackend()
        let store = WeatherStore(backend: backend)
        store.currentRadarBBox = RadarBBox(minLat: 35, minLon: -90, maxLat: 39, maxLon: -86)
        let initialRev = store.radarViewportRevision

        await store.recenterRadar()
        XCTAssertGreaterThan(store.radarViewportRevision, initialRev)
        XCTAssertEqual(store.currentRadarBBox, RadarBBox(minLat: 39.0, minLon: -87.0, maxLat: 43.0, maxLon: -83.0))

        let revBeforeRadius = store.radarViewportRevision
        store.setRadarRadius(500)
        try await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertEqual(store.selectedRadarRadius, 500)
        XCTAssertGreaterThan(store.radarViewportRevision, revBeforeRadius)
    }

    @MainActor
    func testRadarLoopPreservesPausedFrameIndexAcrossBackgroundRefresh() async throws {
        let backend = MockWeatherBackend()
        let store = WeatherStore(backend: backend)
        store.deskWindowOpen = true
        store.selectedDeskTab = .radar

        await store.refreshRadar()
        XCTAssertEqual(store.radarFrames.count, 3)
        XCTAssertEqual(store.activeFrameIndex, 2)

        store.seekFrame(to: 0)
        XCTAssertFalse(store.isLoopPlaying)
        XCTAssertEqual(store.activeFrameIndex, 0)

        await store.refreshRadar(priority: .utility)
        XCTAssertEqual(store.activeFrameIndex, 0, "background refresh reset paused frame index")
    }

    @MainActor
    func testRefreshActiveSurfaceAndRefreshAll() async {
        let backend = MockWeatherBackend()
        let store = WeatherStore(backend: backend)
        store.favorites = [WxLocationEntry(name: "Home", value: "46802")]

        store.selectedDeskTab = .climate
        await store.refreshActiveSurface()
        XCTAssertEqual(backend.historyCallCount, 1)
        XCTAssertEqual(backend.climateCallCount, 1)
        XCTAssertEqual(backend.tropicsCallCount, 0)

        await store.refreshAll()
        XCTAssertEqual(backend.tropicsCallCount, 1)
        XCTAssertEqual(backend.cpcCallCount, 1)
        XCTAssertEqual(backend.chaseCallCount, 1)
        XCTAssertEqual(backend.briefingCallCount, 1)
        XCTAssertEqual(backend.windowCallCount, 1)
    }

    // MARK: - WxConfig Tests

    func testWxConfigPersistPreservesRecentLocations() throws {
        WxConfig.addRecent(location: "Chicago, IL")
        try WxConfig.persist(location: "Fort Wayne, IN", units: "metric")

        let cfg = WxConfig.load()
        XCTAssertEqual(cfg.defaultLocation, "Fort Wayne, IN")
        XCTAssertEqual(cfg.units, "metric")
        XCTAssertEqual(cfg.recentLocations, ["Fort Wayne, IN", "Chicago, IL"])
    }

    func testWxConfigRefusesToOverwriteMalformedJSON() throws {
        let malformed = "{ not valid json"
        try malformed.write(to: WxConfig.configURL, atomically: true, encoding: .utf8)

        WxConfig.addRecent(location: "Chicago, IL")
        XCTAssertThrowsError(try WxConfig.persist(location: "46802", units: "imperial"))

        let raw = try String(contentsOf: WxConfig.configURL, encoding: .utf8)
        XCTAssertEqual(raw, malformed)
    }

    func testWxConfigFavoriteAddAndRemove() {
        WxConfig.addFavorite(name: "Work", value: "46802")
        WxConfig.addFavorite(name: "Lake", value: "46755")
        XCTAssertEqual(WxConfig.load().favorites?.count, 2)

        WxConfig.removeFavorite(nameOrValue: "46802")
        let remaining = WxConfig.load().favorites ?? []
        XCTAssertEqual(remaining.map(\.name), ["Lake"])
    }

    // MARK: - WxCLI & Error & Cancellation Tests

    func testWxCLIArgBuildingAndDynamicTimeoutMessage() {
        let fetchArgs = WxCLI.buildFetchArgs(location: " New Haven, IN ", units: "metric", hourly: true)
        XCTAssertEqual(fetchArgs, ["--json", "--forecast", "--alerts", "--hourly", "--hours", "24", "--location", "New Haven, IN", "--units", "metric"])

        let bbox = RadarBBox(minLat: 40.0, minLon: -86.0, maxLat: 42.0, maxLon: -84.0)
        let radarArgs = WxCLI.buildRadarArgs(location: "46802", product: "base-reflectivity", radiusKm: 500, bbox: bbox, raw: true, loop: true, frames: 8)
        XCTAssertTrue(radarArgs.contains("--bbox"))
        XCTAssertFalse(radarArgs.contains("--radius"), "bbox should suppress --radius")

        XCTAssertEqual(WxCLIError.timeout(45).errorDescription, "wx timed out after 45s.")
        XCTAssertEqual(WxCLIError.timeout(20).errorDescription, "wx timed out after 20s.")
    }

    func testWxProcessTokenTerminatesChildOnCancel() async throws {
        let token = WxProcessToken()
        let sleepArgs = ["10"]
        let task = Task.detached {
            let proc = Process()
            proc.executableURL = URL(fileURLWithPath: "/bin/sleep")
            proc.arguments = sleepArgs
            try token.attach(proc)
            defer { token.detach() }
            try proc.run()
            proc.waitUntilExit()
            return proc.terminationReason
        }
        try await Task.sleep(nanoseconds: 100_000_000)
        token.cancel()
        let reason = try await task.value
        XCTAssertEqual(reason, .uncaughtSignal)
    }

    // MARK: - LocationManager Tests

    @MainActor
    func testLocationManagerCoordinateFormattingAndTimeout() async {
        XCTAssertEqual(
            LocationManager.formatCoordinates(CLLocationCoordinate2D(latitude: 41.07061, longitude: -84.97394)),
            "41.0706,-84.9739"
        )

        let manager = LocationManager(requestTimeoutSeconds: 0.15)
        let exp = expectation(description: "location timeout or completion")
        var resolvedResult: Result<String, Error>?
        manager.simulateAuthorizedHardwareWaitForTesting { res in
            resolvedResult = res
            exp.fulfill()
        }
        await fulfillment(of: [exp], timeout: 2.0)
        XCTAssertFalse(manager.isLocating)
        if case .failure(let err) = resolvedResult, let locErr = err as? LocationManagerError {
            XCTAssertEqual(LocationManagerError.message(for: locErr), LocationManagerError.locationUnknown.errorDescription)
        } else {
            XCTFail("Expected .locationUnknown timeout failure, got \(String(describing: resolvedResult))")
        }
    }

    // MARK: - Wave 1 DTOs (Briefing & Window) + Formatters

    func testBriefingAndWindowDecodingAndFormatters() throws {
        let briefingJSON = """
        {"location":"New Haven, IN","latitude":41.07,"longitude":-85.01,"wfo":"IWX","fetched_at":"2026-10-02T18:00:00Z","afd":{"product_id":"AFDIWX","wfo":"IWX","issued_at":"2026-10-02T17:30:00Z","synopsis":"Dry pattern."},"hwo":{"product_id":"HWOIWX","wfo":"IWX","issued_at":"2026-10-02T12:00:00Z","no_hazards":true}}
        """
        let briefing = try JSONDecoder().decode(BriefingPayloadDTO.self, from: Data(briefingJSON.utf8))
        XCTAssertEqual(briefing.wfo, "IWX")
        XCTAssertEqual(briefing.afd?.synopsis, "Dry pattern.")
        XCTAssertEqual(briefing.hwo?.noHazards, true)

        let windowJSON = """
        {"location":"New Haven, IN","latitude":41.07,"longitude":-85.01,"activity":"run","generated_at":"2026-10-02T18:00:00Z","headline":"Best window 5–6 PM","best_window":{"start_time":"2026-10-02T17:00:00-04:00","end_time":"2026-10-02T18:00:00-04:00","duration_minutes":60,"activity":"run","score":91,"rating":"Excellent","temperature_c":20,"temperature_f":68,"feels_like_c":20,"feels_like_f":68,"wind_kph":10,"wind_mph":6,"precip_probability":0,"precip_rate_mmh":0,"is_daylight":true,"is_golden_hour":true,"summary":"Cool and dry"},"windows":[]}
        """
        let report = try JSONDecoder().decode(WindowReportDTO.self, from: Data(windowJSON.utf8))
        XCTAssertEqual(report.activity, "run")
        XCTAssertEqual(report.bestWindow?.score, 91)
        XCTAssertEqual(report.bestWindow?.isGoldenHour, true)

        XCTAssertNotNil(WxDateFormatters.parseISO8601("2026-10-02T18:00:00.123Z"))
        XCTAssertNotNil(WxDateFormatters.parseISO8601("2026-10-02T18:00:00Z"))
        XCTAssertEqual(WxDateFormatters.formatMonthDay("2026-10-02T18:00:00Z"), "OCT 2")
    }

    func testAppearancePreferencePersistence() {
        let prev = WxAppPreferences.appearance
        defer { WxAppPreferences.appearance = prev }

        WxAppPreferences.appearance = .light
        XCTAssertEqual(WxAppPreferences.appearance, .light)
        XCTAssertEqual(WxAppPreferences.appearance.nsAppearance?.name, .aqua)

        WxAppPreferences.appearance = .dark
        XCTAssertEqual(WxAppPreferences.appearance, .dark)
        XCTAssertEqual(WxAppPreferences.appearance.nsAppearance?.name, .darkAqua)

        WxAppPreferences.appearance = .system
        XCTAssertEqual(WxAppPreferences.appearance, .system)
        XCTAssertNil(WxAppPreferences.appearance.nsAppearance)
    }

    @MainActor
    func testRemoveFavoriteAndClearRecentsUndo() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("wx-undo-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let cfgURL = dir.appendingPathComponent("undo-config.json")
        setenv("WX_CONFIG", cfgURL.path, 1)
        defer { unsetenv("WX_CONFIG") }

        WxConfig.restoreFavorites([
            WxLocationEntry(name: "Fort Wayne, IN", value: "46802"),
            WxLocationEntry(name: "Chicago, IL", value: "60601"),
        ])
        WxConfig.restoreRecents(["46802", "60601"])

        let store = WeatherStore(backend: MockWeatherBackend())
        XCTAssertEqual(store.favorites.count, 2)
        store.removeFavorite("46802")
        XCTAssertEqual(store.favorites.count, 1)
        XCTAssertEqual(store.undoBanner?.message, "Removed Fort Wayne, IN")
        store.undoLastAction()
        XCTAssertEqual(store.favorites.count, 2)
        XCTAssertNil(store.undoBanner)

        store.clearRecents()
        XCTAssertTrue(store.recentLocations.isEmpty)
        XCTAssertEqual(store.undoBanner?.message, "Cleared recent locations")
        store.undoLastAction()
        XCTAssertEqual(store.recentLocations, ["46802", "60601"])
        XCTAssertNil(store.undoBanner)
    }

    @MainActor
    func testActiveFeedStatusesAndStaleSummary() {
        let store = WeatherStore(backend: MockWeatherBackend())
        let now = Date(timeIntervalSince1970: 1_760_000_000)

        store.selectedDeskTab = .dual
        store.lastRefreshed = now.addingTimeInterval(-60)
        store.lastRadarRefreshed = now.addingTimeInterval(-120)
        store.lastNowcastRefreshed = now.addingTimeInterval(-90)
        XCTAssertEqual(store.activeFeedStatuses(now: now).map(\.name), ["Conditions", "Radar", "Nowcast"])
        XCTAssertNil(store.staleFeedSummary(now: now))

        // Single stale feed names the feed and age in minutes
        store.lastRadarRefreshed = now.addingTimeInterval(-18 * 60)
        XCTAssertEqual(store.staleFeedSummary(now: now), "Radar 18m old")

        // Multiple stale feeds
        store.lastRefreshed = now.addingTimeInterval(-20 * 60)
        XCTAssertEqual(store.staleFeedSummary(now: now), "Conditions & Radar stale")

        // Error takes precedence and names the failing feed
        store.nowcastErrorMessage = "timeout"
        XCTAssertEqual(store.staleFeedSummary(now: now), "Nowcast failed")

        store.selectedDeskTab = .radar
        store.radarErrorMessage = "offline"
        XCTAssertEqual(store.staleFeedSummary(now: now), "Radar failed")
    }

    func testMenuBarFormatPersistenceViaWxConfig() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("wx-menubar-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let cfgURL = dir.appendingPathComponent("config.json")
        setenv("WX_CONFIG", cfgURL.path, 1)
        defer { unsetenv("WX_CONFIG") }

        WxConfig.setMenuBarFormat(MenuBarFormat.tactical.rawValue)
        XCTAssertEqual(WxConfig.load().menuBarFormat, "tactical")

        WxConfig.setMenuBarFormat(MenuBarFormat.compact.rawValue)
        XCTAssertEqual(WxConfig.load().menuBarFormat, "compact")
    }

    func testRadarInscribedMapRectFitsWithinBBox() {
        let bboxRect = MKMapRect(x: 1000, y: 2000, width: 4000, height: 4000)

        let landscape = RadarMapView.inscribedMapRect(within: bboxRect, viewSize: CGSize(width: 520, height: 310))
        XCTAssertTrue(bboxRect.contains(landscape), "landscape rect must stay inside bbox")
        XCTAssertEqual(landscape.midX, bboxRect.midX, accuracy: 0.01)
        XCTAssertEqual(landscape.midY, bboxRect.midY, accuracy: 0.01)
        XCTAssertEqual(landscape.width / landscape.height, 520.0 / 310.0, accuracy: 0.001)

        let portrait = RadarMapView.inscribedMapRect(within: bboxRect, viewSize: CGSize(width: 300, height: 500))
        XCTAssertTrue(bboxRect.contains(portrait), "portrait rect must stay inside bbox")
        XCTAssertEqual(portrait.midX, bboxRect.midX, accuracy: 0.01)
        XCTAssertEqual(portrait.midY, bboxRect.midY, accuracy: 0.01)
        XCTAssertEqual(portrait.width / portrait.height, 300.0 / 500.0, accuracy: 0.001)

        let degenerate = RadarMapView.inscribedMapRect(within: bboxRect, viewSize: .zero)
        XCTAssertEqual(degenerate.origin.x, bboxRect.origin.x)
        XCTAssertEqual(degenerate.size.width, bboxRect.size.width)
    }
}
