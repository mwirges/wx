import CoreLocation
import Foundation

enum IOSLocationError: LocalizedError, Equatable {
    case denied
    case restricted
    case timeout
    case network
    case notAvailable

    var isPermissionError: Bool {
        switch self {
        case .denied, .restricted:
            return true
        case .timeout, .network, .notAvailable:
            return false
        }
    }

    var errorDescription: String? {
        switch self {
        case .denied:
            return "Location access denied."
        case .restricted:
            return "Location access restricted."
        case .timeout:
            return "Location request timed out."
        case .network:
            return "Location service unavailable over the network."
        case .notAvailable:
            return "Unable to determine the current place."
        }
    }

    static func classify(_ error: Error) -> IOSLocationError {
        if let locErr = error as? IOSLocationError {
            return locErr
        }
        let ns = error as NSError
        if ns.domain == kCLErrorDomain, let code = CLError.Code(rawValue: ns.code) {
            switch code {
            case .denied:
                return .denied
            case .network:
                return .network
            default:
                return .notAvailable
            }
        }
        return .notAvailable
    }
}

/// When-In-Use, one shot. Never requests Always and never starts significant-change updates.
/// Passes POSIX `lat,lon` cleanly so Go resolves coordinates directly without Nominatim round-trips.
@MainActor
final class IOSLocation: NSObject, CLLocationManagerDelegate {
    private let manager = CLLocationManager()
    private var pending: CheckedContinuation<String, Error>?
    private var timeout: Task<Void, Never>?

    override init() {
        super.init()
        manager.delegate = self
        manager.desiredAccuracy = kCLLocationAccuracyHundredMeters
    }

    nonisolated static func formatCoordinates(latitude: Double, longitude: Double) -> String {
        String(format: "%.4f,%.4f", locale: Locale(identifier: "en_US_POSIX"), latitude, longitude)
    }

    func oneShot(timeoutSeconds: UInt64 = 20) async throws -> String {
        if ProcessInfo.processInfo.environment["WX_LOCATION_MODE"] == "denied" {
            throw IOSLocationError.denied
        }
        return try await withCheckedThrowingContinuation { continuation in
            if pending != nil {
                continuation.resume(throwing: IOSLocationError.notAvailable)
                return
            }
            pending = continuation
            timeout = Task { [weak self] in
                try? await Task.sleep(nanoseconds: timeoutSeconds * 1_000_000_000)
                guard !Task.isCancelled else { return }
                self?.finish(.failure(IOSLocationError.timeout))
            }
            start()
        }
    }

    private func start() {
        switch manager.authorizationStatus {
        case .notDetermined:
            manager.requestWhenInUseAuthorization()
        case .authorizedWhenInUse, .authorizedAlways:
            manager.requestLocation()
        case .denied:
            finish(.failure(IOSLocationError.denied))
        case .restricted:
            finish(.failure(IOSLocationError.restricted))
        @unknown default:
            finish(.failure(IOSLocationError.notAvailable))
        }
    }

    private func finish(_ result: Result<String, Error>) {
        guard let continuation = pending else { return }
        pending = nil
        timeout?.cancel()
        timeout = nil
        continuation.resume(with: result)
    }

    nonisolated func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        let status = manager.authorizationStatus
        Task { @MainActor in
            guard self.pending != nil else { return }
            switch status {
            case .authorizedWhenInUse, .authorizedAlways:
                manager.requestLocation()
            case .denied:
                self.finish(.failure(IOSLocationError.denied))
            case .restricted:
                self.finish(.failure(IOSLocationError.restricted))
            case .notDetermined:
                break
            @unknown default:
                self.finish(.failure(IOSLocationError.notAvailable))
            }
        }
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        guard let location = locations.last else { return }
        let coords = Self.formatCoordinates(
            latitude: location.coordinate.latitude,
            longitude: location.coordinate.longitude
        )
        Task { @MainActor in
            self.finish(.success(coords))
        }
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) {
        let mapped = IOSLocationError.classify(error)
        Task { @MainActor in
            self.finish(.failure(mapped))
        }
    }
}
