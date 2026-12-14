import CoreLocation
import MapKit
import XCTest
@testable import wx

// MARK: - Mock Weather Client

private actor RecordedWeatherClient: IOSWeatherClient {
    struct Call: Sendable {
        let args: [String]
    }

    private var calls: [Call] = []
    private let handler: @Sendable ([String]) async throws -> String

    init(handler: @escaping @Sendable ([String]) async throws -> String) {
        self.handler = handler
    }

    func run(args: [String]) async throws -> String {
        calls.append(Call(args: args))
        return try await handler(args)
    }

    func recordedCalls() -> [[String]] {
        calls.map(\.args)
    }
}

// MARK: - IOSStore Tests

@MainActor
final class IOSStoreTests: XCTestCase {
    private var scratchConfigPath: String!
    private var previousConfigEnv: String?

    override func setUp() async throws {
        scratchConfigPath = "/tmp/wx-ios-unit-\(UUID().uuidString).json"
        previousConfigEnv = ProcessInfo.processInfo.environment["WX_CONFIG"]
        setenv("WX_CONFIG", scratchConfigPath, 1)
    }

    override func tearDown() async throws {
        if let previousConfigEnv {
            setenv("WX_CONFIG", previousConfigEnv, 1)
        } else {
            unsetenv("WX_CONFIG")
        }
        try? FileManager.default.removeItem(atPath: scratchConfigPath)
    }

    func testBootLoadsSavedLocationImmediatelyAndCombinesForecastCall() async throws {
        var cfg = WxConfig.load()
        cfg.defaultLocation = "New Haven, IN"
        cfg.units = "imperial"
        WxConfig.save(cfg)

        let client = RecordedWeatherClient { args in
            switch args.first {
            case "forecast":
                return Self.sampleForecastJSON(tempF: 72, location: "New Haven, IN")
            case "radar":
                return Self.sampleRadarJSON(product: "composite-reflectivity", location: "New Haven, IN", radiusKm: 200)
            default:
                XCTFail("Unexpected separate CLI call: \(args)")
                return "{}"
            }
        }
        let clock = AdjustableClock(Date(timeIntervalSince1970: 1_761_422_400))
        let store = IOSStore(client: client, clock: clock, radarPixelLimit: 800)

        await store.boot()

        XCTAssertEqual(store.place, "New Haven, IN")
        XCTAssertEqual(store.payload?.conditions?.temperatureF, 72)
        XCTAssertEqual(store.nowcast?.nowcast?.headline, "Dry next 6h")
        XCTAssertEqual(store.outdoorWindow?.score, 90)
        XCTAssertEqual(store.outdoorWindow?.rating, "Excellent")

        let calls = await client.recordedCalls()
        XCTAssertEqual(calls.count, 2, "Should combine forecast+nowcast+alerts into one call plus one radar call")
        let forecastCall = try XCTUnwrap(calls.first(where: { $0.first == "forecast" }))
        XCTAssertTrue(forecastCall.contains("--hourly"))
        XCTAssertTrue(forecastCall.contains("--hours"))
        XCTAssertTrue(forecastCall.contains("24"))
        XCTAssertTrue(forecastCall.contains("--alerts"))
        XCTAssertTrue(forecastCall.contains("New Haven, IN"))

        let radarCall = try XCTUnwrap(calls.first(where: { $0.first == "radar" }))
        XCTAssertTrue(radarCall.contains("--pixels"))
        XCTAssertTrue(radarCall.contains("800"))
    }

    func testRadarRadiusBumpsViewportRevisionAfterLoadCompletes() async throws {
        let client = RecordedWeatherClient { args in
            if args.first == "radar" {
                let idx = args.firstIndex(of: "--radius").map { args[$0 + 1] }
                let km = Double(idx ?? "200") ?? 200
                return Self.sampleRadarJSON(product: "composite-reflectivity", location: "New Haven, IN", radiusKm: km)
            }
            return Self.sampleForecastJSON(tempF: 72, location: "New Haven, IN")
        }
        let store = IOSStore(client: client, clock: AdjustableClock(Date(timeIntervalSince1970: 1_761_422_400)), radarPixelLimit: 800)
        store.place = "New Haven, IN"

        let before = store.radarViewportRevision
        await store.loadRadar(recenterAfter: true)
        XCTAssertEqual(store.radarViewportRevision, before + 1)
        XCTAssertEqual(store.radar?.radiusKm, 200)

        store.setRadarRadius(500)
        try await Task.sleep(nanoseconds: 100_000_000)
        XCTAssertEqual(store.radarViewportRevision, before + 2)
        XCTAssertEqual(store.radar?.radiusKm, 500)
    }

    func testAutoRadiusNeverSendsZeroRadiusToGo() {
        let store = IOSStore(client: RecordedWeatherClient { _ in "{}" }, radarPixelLimit: 1024)
        let args = store.buildRadarArgs(location: "New Haven, IN", product: "composite-reflectivity", radius: 0, bbox: nil)
        XCTAssertFalse(args.contains("0"))
        XCTAssertTrue(args.contains("1024"))
    }

    func testLoadRadarGenerationGuardDiscardsStaleResponse() async throws {
        let client = RecordedWeatherClient { args in
            let prodIdx = args.firstIndex(of: "--product").map { args[$0 + 1] } ?? "composite-reflectivity"
            if prodIdx == "base-reflectivity" {
                try await Task.sleep(nanoseconds: 150_000_000)
                return Self.sampleRadarJSON(product: "base-reflectivity", location: "New Haven, IN", radiusKm: 200)
            }
            return Self.sampleRadarJSON(product: "echo-tops", location: "New Haven, IN", radiusKm: 200)
        }
        let store = IOSStore(client: client, radarPixelLimit: 800)
        store.place = "New Haven, IN"
        store.selectedRadarProduct = "base-reflectivity"
        let firstTask = Task { await store.loadRadar() }
        try await Task.sleep(nanoseconds: 20_000_000)

        store.selectedRadarProduct = "echo-tops"
        await store.loadRadar()
        await firstTask.value

        XCTAssertEqual(store.radar?.product, "echo-tops", "Stale slower radar response must not overwrite newer response")
    }

    func testRefreshSurfaceGenerationGuardDiscardsStaleResponse() async throws {
        let client = RecordedWeatherClient { args in
            let locIdx = args.firstIndex(of: "--location").map { args[$0 + 1] } ?? ""
            if locIdx == "Slow City, IN" {
                try await Task.sleep(nanoseconds: 150_000_000)
                return args.first == "radar"
                    ? Self.sampleRadarJSON(product: "composite-reflectivity", location: "Slow City, IN", radiusKm: 200)
                    : Self.sampleForecastJSON(tempF: 50, location: "Slow City, IN")
            }
            return args.first == "radar"
                ? Self.sampleRadarJSON(product: "composite-reflectivity", location: "Fast City, IN", radiusKm: 200)
                : Self.sampleForecastJSON(tempF: 75, location: "Fast City, IN")
        }
        let store = IOSStore(client: client, radarPixelLimit: 800)
        store.place = "Slow City, IN"
        let slowTask = Task { await store.refreshSurface() }
        try await Task.sleep(nanoseconds: 20_000_000)

        store.place = "Fast City, IN"
        await store.refreshSurface()
        await slowTask.value

        XCTAssertEqual(store.payload?.conditions?.location, "Fast City, IN")
        XCTAssertEqual(store.payload?.conditions?.temperatureF, 75)
    }

    func testPublishSharedCacheSkipsWhenPayloadNil() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("wx-cache-skip-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }

        let valid = WxWidgetSnapshot(
            updatedAt: Date(timeIntervalSince1970: 1_761_422_400),
            location: "New Haven, IN",
            units: "imperial",
            temperatureText: "72°",
            condition: "Clear",
            highText: "75°",
            lowText: "52°",
            precipHeadline: "Dry",
            precipSummary: "",
            sparkline: "",
            hours: [],
            days: [],
            cue: .idle
        )
        try WxWidgetCache.write(valid, radarPNG: nil, to: dir)

        let store = IOSStore(client: RecordedWeatherClient { _ in "{}" })
        store.place = "New Haven, IN"
        store.payload = nil
        await store.publishSharedCache(to: dir)

        let (readBack, _) = WxWidgetCache.read(from: dir)
        XCTAssertEqual(readBack.temperatureText, "72°", "Valid widget cache must not be overwritten on failed fetch")
        XCTAssertEqual(readBack.condition, "Clear")
    }

    func testRefreshVisibleRefreshesActiveTabAndTacticalSubTab() async throws {
        let client = RecordedWeatherClient { args in
            switch args.first {
            case "forecast": return Self.sampleForecastJSON(tempF: 72, location: "New Haven, IN")
            case "radar": return Self.sampleRadarJSON(product: "composite-reflectivity", location: "New Haven, IN", radiusKm: 200)
            case "spc": return #"{"location":"New Haven, IN","convective_summary":"Marginal"}"#
            case "climate": return #"{"location":"New Haven, IN","climate":{"station_id":"KFWA","station_name":"Fort Wayne","normals_period":"1991-2020"}}"#
            default: return "{}"
            }
        }
        let store = IOSStore(client: client)
        store.place = "New Haven, IN"
        store.tab = .severe
        await store.refreshVisible()
        XCTAssertEqual(store.spc?.convectiveSummary, "Marginal")

        store.tab = .tactical
        store.tacticalSubTab = .climate
        await store.refreshVisible()
        XCTAssertEqual(store.climate?.climate?.stationId, "KFWA")
    }

    func testRadarLoopStateIsIsolatedFromIOSStorePublishedTicks() {
        let store = IOSStore(client: RecordedWeatherClient { _ in "{}" })
        var storeDidChange = 0
        let cancellable = store.objectWillChange.sink { _ in
            storeDidChange += 1
        }
        defer { cancellable.cancel() }

        store.radarLoop.loopFrame = 1
        store.radarLoop.loopTicks += 1
        XCTAssertEqual(storeDidChange, 0, "10fps radar loop ticks must not trigger IOSStore objectWillChange")
    }

    // MARK: - Fixtures

    nonisolated private static func sampleForecastJSON(tempF: Double, location: String) -> String {
        """
        {
          "conditions": {
            "station": "KFWA",
            "observed_at": "2026-10-25T18:00:00Z",
            "location": "\(location)",
            "description": "Sunny",
            "temperature_f": \(tempF),
            "nowcast": {
              "headline": "Dry next 6h",
              "is_active_precip": false,
              "primary_phase": "none"
            }
          },
          "forecast": {
            "periods": [
              { "name": "Today", "is_daytime": true, "temperature_f": \(tempF) }
            ],
            "hourly": [
              { "name": "15:00", "is_daytime": true, "temperature_f": \(tempF) }
            ],
            "outdoor_window": {
              "start_time": "2026-10-25T19:00:00Z",
              "end_time": "2026-10-25T20:30:00Z",
              "duration_minutes": 90,
              "activity": "general",
              "score": 90,
              "rating": "Excellent",
              "temperature_c": 22,
              "temperature_f": \(tempF),
              "feels_like_c": 22,
              "feels_like_f": \(tempF),
              "wind_kph": 10,
              "wind_mph": 6,
              "precip_probability": 0,
              "precip_rate_mmh": 0,
              "is_daylight": true,
              "summary": "Great outdoor window"
            }
          },
          "alerts": []
        }
        """
    }

    nonisolated private static func sampleRadarJSON(product: String, location: String, radiusKm: Double) -> String {
        """
        {
          "product": "\(product)",
          "product_label": "\(product)",
          "location": "\(location)",
          "station": "KIND",
          "valid_time": "2026-10-25T18:00:00Z",
          "image_base64": "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEUlEQVR4nGN4tkUOK2IYWhIALU1uAZxzUEsAAAAASUVORK5CYII=",
          "radius_km": \(radiusKm),
          "raw": true,
          "frames": []
        }
        """
    }
}

// MARK: - IOSLocation Tests

@MainActor
final class IOSLocationTests: XCTestCase {
    func testPermissionVsTransientErrorClassification() {
        XCTAssertTrue(IOSLocationError.denied.isPermissionError)
        XCTAssertTrue(IOSLocationError.restricted.isPermissionError)
        XCTAssertFalse(IOSLocationError.timeout.isPermissionError)
        XCTAssertFalse(IOSLocationError.network.isPermissionError)
        XCTAssertFalse(IOSLocationError.notAvailable.isPermissionError)

        XCTAssertEqual(IOSLocationError.classify(NSError(domain: kCLErrorDomain, code: CLError.denied.rawValue)), .denied)
        XCTAssertEqual(IOSLocationError.classify(NSError(domain: kCLErrorDomain, code: CLError.network.rawValue)), .network)
        XCTAssertEqual(IOSLocationError.classify(NSError(domain: kCLErrorDomain, code: CLError.locationUnknown.rawValue)), .notAvailable)
    }

    func testPOSIXCoordinateFormatting() {
        let formatted = IOSLocation.formatCoordinates(latitude: 41.07064, longitude: -85.01442)
        XCTAssertEqual(formatted, "41.0706,-85.0144")
    }
}

// MARK: - IOSRadarMapView Geometry Tests

final class IOSRadarMapGeometryTests: XCTestCase {
    func testLocationKeyExcludesProduct() throws {
        let json1 = """
        {"product":"composite-reflectivity","product_label":"Composite","location":"New Haven, IN","valid_time":"2026-10-25T18:00:00Z","image_base64":""}
        """
        let json2 = """
        {"product":"storm-relative-velocity","product_label":"Velocity","location":"New Haven, IN","valid_time":"2026-10-25T18:00:00Z","image_base64":""}
        """
        let p1 = try JSONDecoder().decode(RadarPayload.self, from: Data(json1.utf8))
        let p2 = try JSONDecoder().decode(RadarPayload.self, from: Data(json2.utf8))
        XCTAssertEqual(IOSRadarMapGeometry.locationKey(for: p1), IOSRadarMapGeometry.locationKey(for: p2))
    }

    func testMetricRegionAdjustsLongitudeDeltaForLatitude() {
        let equator = IOSRadarMapGeometry.region(
            center: RadarCenter(lat: 0.0, lon: -85.0),
            payloadRadiusKm: 200,
            targetRadiusKm: 200,
            bbox: nil
        )
        let highLat = IOSRadarMapGeometry.region(
            center: RadarCenter(lat: 60.0, lon: -85.0),
            payloadRadiusKm: 200,
            targetRadiusKm: 200,
            bbox: nil
        )
        // At 60° latitude, cos(60°) = 0.5, so longitudeDelta for 400km is ~2x the equator longitudeDelta.
        XCTAssertGreaterThan(highLat.span.longitudeDelta, equator.span.longitudeDelta * 1.7)
        XCTAssertEqual(highLat.span.latitudeDelta, equator.span.latitudeDelta, accuracy: 0.25)
    }

    func testPaddedBBoxClampsCoordinatesAndAddsMargin() {
        let region = MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: 83.0, longitude: 176.0),
            span: MKCoordinateSpan(latitudeDelta: 6.0, longitudeDelta: 10.0)
        )
        let bbox = IOSRadarMapGeometry.paddedBBox(for: region)
        XCTAssertLessThanOrEqual(bbox.maxLat, 85.0)
        XCTAssertLessThanOrEqual(bbox.maxLon, 179.0)
        XCTAssertEqual(bbox.minLat, 83.0 - 3.0 - 1.2, accuracy: 0.01)
    }

    func testNeedsRefetchDetectsUncoveredAndOverzoomed() {
        let overlay = RadarBBox(minLat: 39.0, minLon: -87.0, maxLat: 43.0, maxLon: -83.0)
        let inside = MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: 41.0, longitude: -85.0),
            span: MKCoordinateSpan(latitudeDelta: 2.5, longitudeDelta: 2.5)
        )
        XCTAssertFalse(IOSRadarMapGeometry.needsRefetch(visibleRegion: inside, overlayBBox: overlay))

        let pannedOut = MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: 42.5, longitude: -85.0),
            span: MKCoordinateSpan(latitudeDelta: 3.0, longitudeDelta: 3.0)
        )
        XCTAssertTrue(IOSRadarMapGeometry.needsRefetch(visibleRegion: pannedOut, overlayBBox: overlay))

        let zoomedIn = MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: 41.0, longitude: -85.0),
            span: MKCoordinateSpan(latitudeDelta: 0.8, longitudeDelta: 0.8)
        )
        XCTAssertTrue(IOSRadarMapGeometry.needsRefetch(visibleRegion: zoomedIn, overlayBBox: overlay))
    }
}

// MARK: - NowcastLiveActivitySync & AlertNotificationManager Tests

@MainActor
final class NowcastLiveActivitySyncTests: XCTestCase {
    func testDecideActionEndsWhenDryAndRunning() {
        var cue = LiveActivityCue.idle
        cue.shouldRun = false
        cue.location = "New Haven, IN"

        XCTAssertEqual(
            NowcastLiveActivitySync.decideAction(cue: cue, runningActivities: [(id: "act-1", location: "New Haven, IN")]),
            .endAll
        )
        XCTAssertEqual(
            NowcastLiveActivitySync.decideAction(cue: cue, runningActivities: []),
            .none
        )
    }

    func testDecideActionUpdatesOrCyclesByLocation() {
        var cue = LiveActivityCue.idle
        cue.shouldRun = true
        cue.location = "Chicago, IL"

        XCTAssertEqual(
            NowcastLiveActivitySync.decideAction(cue: cue, runningActivities: []),
            .startNew
        )
        XCTAssertEqual(
            NowcastLiveActivitySync.decideAction(cue: cue, runningActivities: [(id: "act-1", location: "Chicago, IL")]),
            .update(id: "act-1")
        )
        XCTAssertEqual(
            NowcastLiveActivitySync.decideAction(cue: cue, runningActivities: [(id: "act-1", location: "New Haven, IN")]),
            .cycle
        )
    }

    func testContentSetsFutureStaleDate() {
        let now = Date(timeIntervalSince1970: 1_761_422_400)
        var cue = LiveActivityCue.idle
        cue.shouldRun = true
        cue.location = "New Haven, IN"
        cue.headline = "Rain in 15m"

        let content = NowcastLiveActivitySync.content(for: cue, now: now)
        XCTAssertEqual(content.staleDate, now.addingTimeInterval(NowcastLiveActivitySync.defaultStaleInterval))
    }

    func testAlertNotificationDeduplication() {
        let warn = Alert(event: "Tornado Warning", headline: "Take shelter", severity: "Extreme", urgency: "Immediate", effective: "2026-10-25T18:00:00Z", expires: "2026-10-25T19:00:00Z", area: "Allen County", description: "Radar indicated", instruction: "Go to basement")
        let advisory = Alert(event: "Wind Advisory", headline: "Gusty", severity: "Minor", urgency: "Expected", effective: "2026-10-25T18:00:00Z", expires: "2026-10-25T21:00:00Z", area: "Allen County", description: nil, instruction: nil)

        let first = AlertNotificationManager.newAlertsToNotify(alerts: [warn, advisory], alreadyNotifiedIDs: [])
        XCTAssertEqual(first.map(\.event), ["Tornado Warning"])

        let second = AlertNotificationManager.newAlertsToNotify(alerts: [warn, advisory], alreadyNotifiedIDs: [warn.id])
        XCTAssertTrue(second.isEmpty)
    }
}
