import AppIntents
import WidgetKit

/// Reloads widget timelines from the shared App Group cache without linking WxCore.
struct WxRefreshWidgetIntent: AppIntent {
    static var title: LocalizedStringResource = "Refresh Weather Widget"
    static var description = IntentDescription("Reloads the widget from the latest cached forecast snapshot.")

    init() {}

    func perform() async throws -> some IntentResult {
        WidgetCenter.shared.reloadTimelines(ofKind: "com.mwirges.wx.ios.conditions")
        return .result()
    }
}
