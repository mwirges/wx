import Foundation
import UserNotifications

/// Schedules local UNUserNotificationCenter alerts for severe NWS warnings/watches.
/// Persists seen alert IDs in Caches JSON (never UserDefaults) to satisfy privacy manifest rules.
enum AlertNotificationManager {
    private struct SeenStore: Codable {
        var ids: [String]
    }

    private static var storeURL: URL {
        let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSTemporaryDirectory(), isDirectory: true)
        return caches.appendingPathComponent("wx", isDirectory: true).appendingPathComponent("notified-alerts.json")
    }

    static func newAlertsToNotify(
        alerts: [Alert],
        alreadyNotifiedIDs: Set<String>
    ) -> [Alert] {
        alerts.filter { alert in
            guard alert.isWarning || alert.isWatch else { return false }
            return !alreadyNotifiedIDs.contains(alert.id)
        }
    }

    static func notificationBody(for alert: Alert, location: String) -> (title: String, body: String) {
        let title = location.isEmpty ? alert.event : "\(alert.event) · \(location)"
        let rawBody = [alert.headline, alert.area, alert.instruction]
            .compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }
            .first(where: { !$0.isEmpty }) ?? "Check the Severe tab for full NWS alert details."
        return (title, rawBody)
    }

    static func requestPermissionIfNeeded() async -> Bool {
        let env = ProcessInfo.processInfo.environment
        if env["WX_UI_TEST"] == "1" || env["WX_FIXTURE"] == "1" {
            return false
        }
        let center = UNUserNotificationCenter.current()
        let settings = await center.notificationSettings()
        switch settings.authorizationStatus {
        case .authorized, .provisional, .ephemeral:
            return true
        case .notDetermined:
            return (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) ?? false
        case .denied:
            return false
        @unknown default:
            return false
        }
    }

    static func notifyNewSevereAlerts(
        _ alerts: [Alert],
        location: String,
        enabled: Bool,
        seenFileURL: URL? = nil
    ) async {
        guard enabled, !alerts.isEmpty else { return }
        let env = ProcessInfo.processInfo.environment
        if env["WX_UI_TEST"] == "1" || env["WX_FIXTURE"] == "1" {
            return
        }

        let fileURL = seenFileURL ?? storeURL
        var seen = loadSeenIDs(from: fileURL)
        let pending = newAlertsToNotify(alerts: alerts, alreadyNotifiedIDs: seen)
        guard !pending.isEmpty else { return }

        let granted = await requestPermissionIfNeeded()
        guard granted else { return }

        let center = UNUserNotificationCenter.current()
        for alert in pending {
            let content = UNMutableNotificationContent()
            let text = notificationBody(for: alert, location: location)
            content.title = text.title
            content.body = text.body
            content.sound = .default
            content.interruptionLevel = alert.isWarning ? .timeSensitive : .active

            let identifier = "wx.alert.\(safeIdentifier(alert.id))"
            let request = UNNotificationRequest(identifier: identifier, content: content, trigger: nil)
            do {
                try await center.add(request)
                seen.insert(alert.id)
            } catch {
                // Keep unseen so a subsequent refresh can retry.
            }
        }
        saveSeenIDs(Array(seen.suffix(64)), to: fileURL)
    }

    static func loadSeenIDs(from url: URL? = nil) -> Set<String> {
        let target = url ?? storeURL
        guard let data = try? Data(contentsOf: target),
              let decoded = try? JSONDecoder().decode(SeenStore.self, from: data) else {
            return []
        }
        return Set(decoded.ids)
    }

    static func saveSeenIDs(_ ids: [String], to url: URL? = nil) {
        let target = url ?? storeURL
        let dir = target.deletingLastPathComponent()
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        if let data = try? JSONEncoder().encode(SeenStore(ids: ids)) {
            try? data.write(to: target, options: .atomic)
        }
    }

    private static func safeIdentifier(_ raw: String) -> String {
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: ".-_"))
        return raw.unicodeScalars.map { allowed.contains($0) ? String($0) : "_" }.joined()
    }
}
