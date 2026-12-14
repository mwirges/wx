import BackgroundTasks
import Foundation
import UIKit

/// Manages iOS BGAppRefreshTask scheduling & execution for WidgetKit cache,
/// Nowcast Live Activities, and local severe weather alert notifications.
enum BackgroundRefreshManager {
    static let taskIdentifier = "com.mwirges.wx.ios.refresh"
    static let minimumInterval: TimeInterval = 15 * 60

    static func register() {
        let env = ProcessInfo.processInfo.environment
        if env["WX_UI_TEST"] == "1" || env["WX_FIXTURE"] == "1" {
            return
        }
        BGTaskScheduler.shared.register(forTaskWithIdentifier: taskIdentifier, using: nil) { task in
            guard let appRefreshTask = task as? BGAppRefreshTask else {
                task.setTaskCompleted(success: false)
                return
            }
            handle(task: appRefreshTask)
        }
    }

    static func scheduleNextRefresh() {
        let env = ProcessInfo.processInfo.environment
        if env["WX_UI_TEST"] == "1" || env["WX_FIXTURE"] == "1" {
            return
        }
        let request = BGAppRefreshTaskRequest(identifier: taskIdentifier)
        request.earliestBeginDate = Date(timeIntervalSinceNow: minimumInterval)
        try? BGTaskScheduler.shared.submit(request)
    }

    static func handle(task: BGAppRefreshTask) {
        scheduleNextRefresh()

        let work = Task {
            let success = await performBackgroundRefresh()
            task.setTaskCompleted(success: success)
        }

        task.expirationHandler = {
            work.cancel()
        }
    }

    @discardableResult
    static func performBackgroundRefresh(
        client: (any IOSWeatherClient)? = nil,
        now: Date = Date()
    ) async -> Bool {
        WxBridge.prepareCacheDir()
        let cfg = WxConfig.load()
        let place = (cfg.defaultLocation ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !place.isEmpty else {
            return true
        }
        let units = cfg.units == "metric" ? "metric" : "imperial"
        let provider = cfg.provider?.trimmingCharacters(in: .whitespacesAndNewlines)
        let weatherClient = client ?? IOSClients.make()

        var forecastArgs = [
            "forecast", "--hourly", "--hours", "24", "--alerts",
            "--units", units, "--location", place,
        ]
        if let provider, !provider.isEmpty, provider.lowercased() != "auto" {
            forecastArgs += ["--provider", provider]
        }

        let forecastResult = await fetchIOSWeather(weatherClient, args: forecastArgs)
        guard case .success(let forecastRaw) = forecastResult,
              let payload = try? BridgeJSON.decode(WxPayload.self, from: forecastRaw) else {
            return false
        }

        let resolvedNowcast = payload.conditions?.nowcast ?? payload.nowcast
        let nowcastDTO = resolvedNowcast.map {
            NowcastPayloadDTO(location: payload.conditions?.location ?? place, nowcast: $0)
        }

        // Fetch single low-res radar frame for the widget thumbnail within mobile memory limits.
        let radarArgs = [
            "radar", "--raw", "--frames", "1", "--pixels", "400",
            "--location", place, "--product", "composite-reflectivity",
        ]
        let radarBase64: String?
        if case .success(let radarRaw) = await fetchIOSWeather(weatherClient, args: radarArgs),
           let radar = try? BridgeJSON.decode(RadarPayload.self, from: radarRaw) {
            radarBase64 = radar.frames.first?.imageBase64 ?? (radar.imageBase64.isEmpty ? nil : radar.imageBase64)
        } else {
            radarBase64 = nil
        }

        let snapshot = WidgetPublish.snapshot(
            place: place,
            units: units,
            payload: payload,
            nowcast: nowcastDTO,
            now: now
        )
        try? WidgetPublish.store(snapshot, radarBase64: radarBase64)

        let shouldSync = await MainActor.run {
            snapshot.cue.shouldRun || NowcastLiveActivitySync.hasRunningActivities
        }
        if shouldSync {
            _ = await NowcastLiveActivitySync.sync(cue: snapshot.cue, now: now)
        }

        let locationLabel = payload.conditions?.location ?? place
        await AlertNotificationManager.notifyNewSevereAlerts(
            payload.alerts,
            location: locationLabel,
            enabled: cfg.notifications ?? true
        )
        return true
    }
}
