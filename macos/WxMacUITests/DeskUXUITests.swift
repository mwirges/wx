import XCTest

/// End-to-end UI tests for Refresh UX, unit toggles, radar recenter, and Briefing/Window cards.
final class DeskUXUITests: XCTestCase {
    private var scratch: URL!
    private var logURL: URL!
    private var configURL: URL!
    private var app: XCUIApplication?

    override func setUpWithError() throws {
        continueAfterFailure = false
        scratch = URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
            .appendingPathComponent("wx-ui-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
        logURL = scratch.appendingPathComponent("stub.log")
        configURL = scratch.appendingPathComponent("config.json")
        FileManager.default.createFile(atPath: logURL.path, contents: Data())
        try "{}".write(to: configURL, atomically: true, encoding: .utf8)
    }

    override func tearDownWithError() throws {
        app?.terminate()
        app = nil
        if let scratch {
            try? FileManager.default.removeItem(at: scratch)
        }
    }

    func testRefreshButtonAndCommandRRefreshActiveSurface() throws {
        let app = try launch()
        let window = app.windows["wx"]
        XCTAssertTrue(window.waitForExistence(timeout: 8))
        XCTAssertTrue(app.staticTexts["Tonight"].waitForExistence(timeout: 8), debugLog())

        let freshness = window.descendants(matching: .any).matching(identifier: "wx.freshness").firstMatch
        XCTAssertTrue(freshness.waitForExistence(timeout: 5), "freshness pill missing")

        let refreshBtn = window.buttons["wx.refresh"].firstMatch
        XCTAssertTrue(refreshBtn.waitForExistence(timeout: 5), "wx.refresh button missing")
        XCTAssertEqual(refreshBtn.label, "Refresh")

        let beforeClick = surfaceFetchCount()
        refreshBtn.click()
        try waitUntil(timeout: 8) {
            self.surfaceFetchCount() > beforeClick
        }

        let beforeCmdR = surfaceFetchCount()
        app.activate()
        app.typeKey("r", modifierFlags: .command)
        try waitUntil(timeout: 8) {
            self.surfaceFetchCount() > beforeCmdR
        }
    }

    func testUnitToggleSwitchesBetweenFahrenheitAndCelsius() throws {
        let app = try launch()
        let window = app.windows["wx"]
        XCTAssertTrue(window.waitForExistence(timeout: 8))
        XCTAssertTrue(app.staticTexts["72°"].waitForExistence(timeout: 8), "initial 72° missing")

        let metricBtn = window.radioButtons["°C"].firstMatch
        if metricBtn.waitForExistence(timeout: 3) {
            metricBtn.click()
        } else {
            window.buttons["°C"].firstMatch.click()
        }

        try waitUntil(timeout: 8) {
            self.stubLines().contains { $0.contains("--units metric") }
        }
        XCTAssertTrue(app.staticTexts["22°"].waitForExistence(timeout: 6), "metric 22° did not appear")

        let impBtn = window.radioButtons["°F"].firstMatch
        if impBtn.waitForExistence(timeout: 3) {
            impBtn.click()
        } else {
            window.buttons["°F"].firstMatch.click()
        }

        try waitUntil(timeout: 8) {
            self.stubLines().contains { $0.contains("--units imperial") }
        }
    }

    func testRadarRecenterClearsBBoxAndRefetches() throws {
        let app = try launch(deskTab: "radar")
        let window = app.windows["wx"]
        XCTAssertTrue(window.waitForExistence(timeout: 8))

        let recenter = window.buttons["wx.radar.recenter"].firstMatch
        XCTAssertTrue(recenter.waitForExistence(timeout: 8), "wx.radar.recenter missing. \(debugLog())")

        let before = radarFetchCount()
        recenter.click()
        try waitUntil(timeout: 8) {
            self.radarFetchCount() > before
        }

        let beforeCmdL = radarFetchCount()
        app.activate()
        app.typeKey("l", modifierFlags: .command)
        try waitUntil(timeout: 8) {
            self.radarFetchCount() > beforeCmdL
        }
    }

    func testBriefingAndOutdoorWindowCardsRenderOnDesk() throws {
        let app = try launch()
        let window = app.windows["wx"]
        XCTAssertTrue(window.waitForExistence(timeout: 8))

        XCTAssertTrue(app.staticTexts["Best Outdoor Window"].waitForExistence(timeout: 10), "Best Outdoor Window card missing. \(debugLog())")
        XCTAssertTrue(app.staticTexts["WFO Forecaster Briefing"].waitForExistence(timeout: 10), "WFO Forecaster Briefing card missing. \(debugLog())")
    }

    func testSidebarNavigationAndToggle() throws {
        let app = try launch()
        let window = app.windows["wx"]
        XCTAssertTrue(window.waitForExistence(timeout: 8))

        let surfaceTab = window.buttons["wx.tab.surface"].firstMatch
        let gridTab = window.buttons["wx.tab.grid"].firstMatch
        let tacticalTab = window.buttons["wx.tab.tactical"].firstMatch
        let toggle = window.buttons["wx.sidebar.toggle"].firstMatch

        XCTAssertTrue(surfaceTab.waitForExistence(timeout: 5), "sidebar surface row missing")
        XCTAssertTrue(toggle.waitForExistence(timeout: 5), "sidebar toggle missing")

        surfaceTab.click()
        XCTAssertTrue(app.staticTexts["Current Conditions"].waitForExistence(timeout: 5))

        gridTab.click()
        XCTAssertTrue(app.staticTexts["Command Grid · Sensor Matrix"].waitForExistence(timeout: 5))

        tacticalTab.click()
        XCTAssertTrue(app.staticTexts["Radar"].waitForExistence(timeout: 5))

        toggle.click()
        XCTAssertFalse(surfaceTab.waitForExistence(timeout: 2), "sidebar did not collapse after toggle")

        toggle.click()
        XCTAssertTrue(surfaceTab.waitForExistence(timeout: 3), "sidebar did not reopen after toggle")
    }

    private func launch(deskTab: String? = nil) throws -> XCUIApplication {
        let stub = try stubBinary()
        let app = XCUIApplication()
        app.launchEnvironment = [
            "WX_UI_TEST": "1",
            "WX_BINARY": stub,
            "WX_STUB_LOG": logURL.path,
            "WX_CONFIG": configURL.path,
            "WX_RADAR_REFRESH_SECONDS": "600",
            "WX_REFRESH_SECONDS": "600",
        ]
        if let deskTab {
            app.launchEnvironment["WX_DESK_TAB"] = deskTab
        }
        self.app = app
        app.launch()
        return app
    }

    private func stubBinary() throws -> String {
        let bundle = Bundle(for: DeskUXUITests.self)
        let url = bundle.url(forResource: "wx-stub", withExtension: nil)
            ?? bundle.url(forResource: "wx-stub", withExtension: nil, subdirectory: "Fixtures")
        guard let url else {
            XCTFail("wx-stub is not in the test bundle")
            return ""
        }
        return url.path
    }

    private func stubLines() -> [String] {
        guard let text = try? String(contentsOf: logURL, encoding: .utf8) else { return [] }
        return text.split(separator: "\n", omittingEmptySubsequences: true).map(String.init)
    }

    private func surfaceFetchCount() -> Int {
        stubLines().filter { $0.contains("--json") && $0.contains("--forecast") && $0.contains("--alerts") }.count
    }

    private func radarFetchCount() -> Int {
        stubLines().filter { $0.contains("radar") }.count
    }

    private func waitUntil(timeout: TimeInterval, _ condition: () -> Bool) throws {
        let deadline = Date().addingTimeInterval(timeout)
        while !condition() && Date() < deadline {
            Thread.sleep(forTimeInterval: 0.15)
        }
        XCTAssertTrue(condition(), "timed out. stub log:\n\(debugLog())")
    }

    private func debugLog() -> String {
        stubLines().joined(separator: "\n")
    }
}
