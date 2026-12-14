import Foundation

/// Single swappable weather backend boundary for the Mac (and future) shells.
/// Today: `WxCLIBackend` shells out to Go `wx --json`.
/// Later: c-shared / GTK host must expose the same JSON contract — not a second NWS client.
protocol WeatherBackend: Sendable {
    func fetch(location: String?, units: String?, priority: TaskPriority, hourly: Bool) async throws -> WxPayload
    func fetchRadar(location: String?, product: String?, radiusKm: Double?, bbox: RadarBBox?, raw: Bool, loop: Bool, frames: Int, priority: TaskPriority) async throws -> RadarPayload
    func fetchCPC(location: String?) async throws -> CPCPayloadDTO
    func fetchSPC(location: String?) async throws -> SPCPayloadDTO
    func fetchChase() async throws -> ChasePayloadDTO
    func fetchHistory(location: String?, days: Int, units: String?) async throws -> HistoryPayloadDTO
    func fetchNowcast(location: String?, units: String?) async throws -> NowcastPayloadDTO
    func fetchClimate(location: String?, units: String?) async throws -> ClimatePayloadDTO
    func fetchSounding(location: String?, station: String?, units: String?) async throws -> SoundingPayloadDTO
    func fetchTropics(location: String?, storm: String?, units: String?) async throws -> TropicsPayloadDTO
    func fetchBriefing(location: String?) async throws -> BriefingPayloadDTO
    func fetchWindow(location: String?, activity: String?, units: String?) async throws -> WindowReportDTO
    func persistConfig(location: String?, units: String?) async throws
    var isAvailable: Bool { get }
}

extension WeatherBackend {
    func fetch(location: String?, units: String?) async throws -> WxPayload {
        try await fetch(location: location, units: units, priority: .userInitiated, hourly: false)
    }

    func fetchRadar(location: String?, product: String?, radiusKm: Double?, bbox: RadarBBox? = nil, raw: Bool = true, loop: Bool = true, frames: Int = 8) async throws -> RadarPayload {
        try await fetchRadar(location: location, product: product, radiusKm: radiusKm, bbox: bbox, raw: raw, loop: loop, frames: frames, priority: .userInitiated)
    }

    func fetchHistory(location: String?, days: Int = 14, units: String? = nil) async throws -> HistoryPayloadDTO {
        try await fetchHistory(location: location, days: days, units: units)
    }

    func fetchSounding(location: String? = nil, station: String? = nil, units: String? = nil) async throws -> SoundingPayloadDTO {
        try await fetchSounding(location: location, station: station, units: units)
    }

    func fetchTropics(location: String? = nil, storm: String? = nil, units: String? = nil) async throws -> TropicsPayloadDTO {
        try await fetchTropics(location: location, storm: storm, units: units)
    }
}

/// PATH-based Go CLI adapter (data path A).
struct WxCLIBackend: WeatherBackend {
    var isAvailable: Bool { WxCLI.locateBinary() != nil }

    private static func runCancellable<T: Sendable>(
        priority: TaskPriority = .userInitiated,
        _ work: @escaping @Sendable (WxProcessToken) throws -> T
    ) async throws -> T {
        let token = WxProcessToken()
        return try await withTaskCancellationHandler {
            try await Task.detached(priority: priority) {
                try Task.checkCancellation()
                return try work(token)
            }.value
        } onCancel: {
            token.cancel()
        }
    }

    func fetch(location: String?, units: String?, priority: TaskPriority, hourly: Bool) async throws -> WxPayload {
        try await Self.runCancellable(priority: priority) { token in
            try WxCLI.fetch(location: location, units: units, hourly: hourly, token: token)
        }
    }

    func fetchRadar(location: String?, product: String?, radiusKm: Double?, bbox: RadarBBox? = nil, raw: Bool = true, loop: Bool = true, frames: Int = 8, priority: TaskPriority = .userInitiated) async throws -> RadarPayload {
        try await Self.runCancellable(priority: priority) { token in
            try WxCLI.fetchRadar(location: location, product: product, radiusKm: radiusKm, bbox: bbox, raw: raw, loop: loop, frames: frames, token: token)
        }
    }

    func fetchCPC(location: String?) async throws -> CPCPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchCPC(location: location, token: token)
        }
    }

    func fetchSPC(location: String?) async throws -> SPCPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchSPC(location: location, token: token)
        }
    }

    func fetchChase() async throws -> ChasePayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchChase(token: token)
        }
    }

    func fetchHistory(location: String?, days: Int = 14, units: String? = nil) async throws -> HistoryPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchHistory(location: location, days: days, units: units, token: token)
        }
    }

    func fetchNowcast(location: String?, units: String?) async throws -> NowcastPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchNowcast(location: location, units: units, token: token)
        }
    }

    func fetchClimate(location: String?, units: String?) async throws -> ClimatePayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchClimate(location: location, units: units, token: token)
        }
    }

    func fetchSounding(location: String?, station: String?, units: String?) async throws -> SoundingPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchSounding(location: location, station: station, units: units, token: token)
        }
    }

    func fetchTropics(location: String?, storm: String?, units: String?) async throws -> TropicsPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchTropics(location: location, storm: storm, units: units, token: token)
        }
    }

    func fetchBriefing(location: String?) async throws -> BriefingPayloadDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchBriefing(location: location, token: token)
        }
    }

    func fetchWindow(location: String?, activity: String?, units: String?) async throws -> WindowReportDTO {
        try await Self.runCancellable { token in
            try WxCLI.fetchWindow(location: location, activity: activity, units: units, token: token)
        }
    }

    func persistConfig(location: String?, units: String?) async throws {
        try await Task.detached(priority: .userInitiated) {
            _ = try WxConfig.persist(location: location, units: units)
        }.value
    }
}
