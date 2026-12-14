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

struct OutdoorWindowDTO: Decodable, Sendable, Equatable {
    var startTime: String
    var endTime: String
    var durationMinutes: Int
    var activity: String
    var score: Int
    var rating: String
    var tempC: Double
    var tempF: Double
    var feelsLikeC: Double
    var feelsLikeF: Double
    var windKph: Double
    var windMph: Double
    var gustKph: Double?
    var gustMph: Double?
    var humidityPct: Double?
    var precipProb: Double
    var precipRateMmh: Double
    var aqi: Int?
    var uvIndex: Double?
    var isDaylight: Bool
    var isGoldenHour: Bool?
    var summary: String
    var reasons: [String]?

    enum CodingKeys: String, CodingKey {
        case startTime = "start_time"
        case endTime = "end_time"
        case durationMinutes = "duration_minutes"
        case activity, score, rating
        case tempC = "temperature_c"
        case tempF = "temperature_f"
        case feelsLikeC = "feels_like_c"
        case feelsLikeF = "feels_like_f"
        case windKph = "wind_kph"
        case windMph = "wind_mph"
        case gustKph = "gust_kph"
        case gustMph = "gust_mph"
        case humidityPct = "humidity_pct"
        case precipProb = "precip_probability"
        case precipRateMmh = "precip_rate_mmh"
        case aqi
        case uvIndex = "uv_index"
        case isDaylight = "is_daylight"
        case isGoldenHour = "is_golden_hour"
        case summary, reasons
    }
}

/// Decodes outdoor_window from either the top-level forecast JSON or nested forecast object
/// without modifying shared macOS WeatherModels.swift.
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

struct BriefingSectionDTO: Decodable, Identifiable, Sendable {
    var id: String { name }
    var name: String
    var body: String
}

struct AFDReportDTO: Decodable, Sendable {
    var productId: String
    var wfo: String
    var issuingOffice: String?
    var issuedAt: String
    var keyMessages: String?
    var synopsis: String?
    var shortTerm: String?
    var longTerm: String?
    var aviation: String?
    var spotter: String?
    var forecaster: String?
    var sections: [BriefingSectionDTO]?
    var rawText: String?

    enum CodingKeys: String, CodingKey {
        case productId = "product_id"
        case wfo
        case issuingOffice = "issuing_office"
        case issuedAt = "issued_at"
        case keyMessages = "key_messages"
        case synopsis
        case shortTerm = "short_term"
        case longTerm = "long_term"
        case aviation, spotter, forecaster, sections
        case rawText = "raw_text"
    }
}

struct HWOReportDTO: Decodable, Sendable {
    var productId: String
    var wfo: String
    var issuingOffice: String?
    var issuedAt: String
    var day1: String?
    var days2To7: String?
    var spotter: String?
    var noHazards: Bool
    var sections: [BriefingSectionDTO]?
    var rawText: String?

    enum CodingKeys: String, CodingKey {
        case productId = "product_id"
        case wfo
        case issuingOffice = "issuing_office"
        case issuedAt = "issued_at"
        case day1
        case days2To7 = "days_2_to_7"
        case spotter
        case noHazards = "no_hazards"
        case sections
        case rawText = "raw_text"
    }
}

struct BriefingPayloadDTO: Decodable, Sendable {
    var location: String
    var latitude: Double
    var longitude: Double
    var wfo: String
    var fetchedAt: String
    var afd: AFDReportDTO?
    var hwo: HWOReportDTO?
    var warnings: [String]?

    enum CodingKeys: String, CodingKey {
        case location, latitude, longitude, wfo
        case fetchedAt = "fetched_at"
        case afd, hwo, warnings
    }
}
