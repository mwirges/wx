import ActivityKit
import Foundation

struct LiveActivitySyncResult: Equatable {
    var status: String
    var id: String
}

enum LiveActivitySyncAction: Equatable {
    case none
    case endAll
    case update(id: String)
    case cycle
    case startNew
}

/// Starts, updates, cycles, and ends one local nowcast activity. `pushType` stays nil.
@MainActor
enum NowcastLiveActivitySync {
    static let defaultStaleInterval: TimeInterval = 30 * 60

    static var hasRunningActivities: Bool {
        !Activity<NowcastAttributes>.activities.isEmpty
    }

    static func decideAction(
        cue: LiveActivityCue,
        runningActivities: [(id: String, location: String)]
    ) -> LiveActivitySyncAction {
        if !cue.shouldRun {
            return runningActivities.isEmpty ? .none : .endAll
        }
        guard let first = runningActivities.first else {
            return .startNew
        }
        let sameLocation = first.location.caseInsensitiveCompare(cue.location) == .orderedSame
        return sameLocation ? .update(id: first.id) : .cycle
    }

    static func content(for cue: LiveActivityCue, now: Date = Date()) -> ActivityContent<NowcastAttributes.ContentState> {
        let state = NowcastAttributes.ContentState(
            headline: cue.headline,
            phase: cue.phase,
            minutesLabel: cue.minutesLabel,
            sparkline: cue.sparkline,
            temperatureText: cue.temperatureText,
            detail: cue.detail,
            cessationText: cue.cessationText
        )
        return ActivityContent(
            state: state,
            staleDate: now.addingTimeInterval(defaultStaleInterval)
        )
    }

    static func sync(cue: LiveActivityCue, now: Date = Date()) async -> LiveActivitySyncResult {
        guard ActivityAuthorizationInfo().areActivitiesEnabled else {
            return LiveActivitySyncResult(status: "unavailable", id: "none")
        }
        let activityContent = content(for: cue, now: now)
        let running = Activity<NowcastAttributes>.activities
        let action = decideAction(
            cue: cue,
            runningActivities: running.map { (id: $0.id, location: $0.attributes.location) }
        )

        switch action {
        case .none:
            return LiveActivitySyncResult(status: "inactive", id: "none")

        case .endAll:
            for activity in running {
                await activity.end(nil, dismissalPolicy: .immediate)
            }
            let leftover = Activity<NowcastAttributes>.activities
            if leftover.isEmpty {
                return LiveActivitySyncResult(status: "ended", id: "none")
            }
            return LiveActivitySyncResult(status: "failed: activity still running", id: leftover[0].id)

        case .update(let targetID):
            if let current = running.first(where: { $0.id == targetID }) {
                await current.update(activityContent)
                for extra in running where extra.id != current.id {
                    await extra.end(nil, dismissalPolicy: .immediate)
                }
                return LiveActivitySyncResult(status: "active", id: current.id)
            }
            return await requestNew(cue: cue, content: activityContent)

        case .cycle:
            for activity in running {
                await activity.end(nil, dismissalPolicy: .immediate)
            }
            return await requestNew(cue: cue, content: activityContent)

        case .startNew:
            return await requestNew(cue: cue, content: activityContent)
        }
    }

    private static func requestNew(
        cue: LiveActivityCue,
        content: ActivityContent<NowcastAttributes.ContentState>
    ) async -> LiveActivitySyncResult {
        do {
            let activity = try Activity.request(
                attributes: NowcastAttributes(location: cue.location),
                content: content,
                pushType: nil
            )
            return LiveActivitySyncResult(status: "active", id: activity.id)
        } catch {
            return LiveActivitySyncResult(status: classify(error), id: "none")
        }
    }

    private static func classify(_ error: Error) -> String {
        let ns = error as NSError
        let text = ns.localizedDescription.lowercased()
        if text.contains("disabled") || text.contains("unavailable") || text.contains("not available") || text.contains("unsupported") {
            return "unavailable"
        }
        if ns.domain.contains("ActivityKit") {
            return "unavailable"
        }
        return "failed: \(ns.domain) \(ns.code) \(ns.localizedDescription)"
    }
}
