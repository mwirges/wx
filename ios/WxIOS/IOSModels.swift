import Foundation

enum TacticalSubTab: String, CaseIterable, Identifiable {
    case sensors = "Sensors"
    case climate = "Climate"
    case outlooks = "Outlooks"
    case sounding = "Sounding"

    var id: String { rawValue }

    var symbol: String {
        switch self {
        case .sensors: return "safari.fill"
        case .climate: return "chart.line.uptrend.xyaxis"
        case .outlooks: return "calendar.badge.clock"
        case .sounding: return "wind"
        }
    }
}

/// Decodes outdoor_window from either the top-level forecast JSON or nested forecast object
/// using shared OutdoorWindowDTO from WeatherModels.swift.
struct IOSForecastExtrasEnvelope: Decodable, Sendable {
    struct ForecastWindowOnly: Decodable, Sendable {
        var outdoorWindow: OutdoorWindowDTO?

        enum CodingKeys: String, CodingKey {
            case outdoorWindow = "outdoor_window"
        }
    }

    var outdoorWindow: OutdoorWindowDTO?
    var forecast: ForecastWindowOnly?

    enum CodingKeys: String, CodingKey {
        case outdoorWindow = "outdoor_window"
        case forecast
    }

    var resolvedOutdoorWindow: OutdoorWindowDTO? {
        outdoorWindow ?? forecast?.outdoorWindow
    }
}
