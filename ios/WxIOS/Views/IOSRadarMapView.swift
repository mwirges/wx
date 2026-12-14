import MapKit
import SwiftUI
import UIKit

/// Pure geometric helpers for radar map regions, bbox coverage checks, and key derivation.
enum IOSRadarMapGeometry {
    static func locationKey(for payload: RadarPayload) -> String {
        payload.location.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static func region(
        center: RadarCenter,
        payloadRadiusKm: Double?,
        targetRadiusKm: Double,
        bbox: RadarBBox?
    ) -> MKCoordinateRegion {
        let centerCoord = CLLocationCoordinate2D(latitude: center.lat, longitude: center.lon)
        let resolvedKm: Double
        if let r = payloadRadiusKm, r > 0 {
            resolvedKm = max(80.0, r)
        } else if targetRadiusKm > 0 {
            resolvedKm = max(80.0, targetRadiusKm)
        } else if let bbox {
            let latKm = max(80.0, abs(bbox.maxLat - bbox.minLat) * 111.0 / 2.0)
            resolvedKm = latKm
        } else {
            resolvedKm = 200.0
        }
        let diameterMeters = resolvedKm * 2.0 * 1000.0
        return MKCoordinateRegion(
            center: centerCoord,
            latitudinalMeters: diameterMeters,
            longitudinalMeters: diameterMeters
        )
    }

    static func needsRefetch(visibleRegion: MKCoordinateRegion, overlayBBox: RadarBBox) -> Bool {
        guard visibleRegion.span.latitudeDelta > 0.001, visibleRegion.span.longitudeDelta > 0.001 else {
            return false
        }
        let visMinLat = visibleRegion.center.latitude - visibleRegion.span.latitudeDelta / 2.0
        let visMaxLat = visibleRegion.center.latitude + visibleRegion.span.latitudeDelta / 2.0
        let visMinLon = visibleRegion.center.longitude - visibleRegion.span.longitudeDelta / 2.0
        let visMaxLon = visibleRegion.center.longitude + visibleRegion.span.longitudeDelta / 2.0

        let marginLat = visibleRegion.span.latitudeDelta * 0.02
        let marginLon = visibleRegion.span.longitudeDelta * 0.02
        let uncovered = (visMinLat < overlayBBox.minLat - marginLat) ||
            (visMaxLat > overlayBBox.maxLat + marginLat) ||
            (visMinLon < overlayBBox.minLon - marginLon) ||
            (visMaxLon > overlayBBox.maxLon + marginLon)
        let overzoomed = visibleRegion.span.latitudeDelta < (overlayBBox.maxLat - overlayBBox.minLat) * 0.35
        return uncovered || overzoomed
    }

    static func paddedBBox(for region: MKCoordinateRegion) -> RadarBBox {
        let padLat = region.span.latitudeDelta * 0.20
        let padLon = region.span.longitudeDelta * 0.20
        return RadarBBox(
            minLat: max(-85.0, region.center.latitude - region.span.latitudeDelta / 2.0 - padLat),
            minLon: max(-179.0, region.center.longitude - region.span.longitudeDelta / 2.0 - padLon),
            maxLat: min(85.0, region.center.latitude + region.span.latitudeDelta / 2.0 + padLat),
            maxLon: min(179.0, region.center.longitude + region.span.longitudeDelta / 2.0 + padLon)
        )
    }
}

final class IOSRadarMapOverlay: NSObject, MKOverlay {
    let coordinate: CLLocationCoordinate2D
    let boundingMapRect: MKMapRect
    var cgImage: CGImage
    let bbox: RadarBBox

    init(cgImage: CGImage, bbox: RadarBBox, center: RadarCenter) {
        self.cgImage = cgImage
        self.bbox = bbox
        self.coordinate = CLLocationCoordinate2D(latitude: center.lat, longitude: center.lon)

        let topLeft = MKMapPoint(CLLocationCoordinate2D(latitude: bbox.maxLat, longitude: bbox.minLon))
        let bottomRight = MKMapPoint(CLLocationCoordinate2D(latitude: bbox.minLat, longitude: bbox.maxLon))

        self.boundingMapRect = MKMapRect(
            x: min(topLeft.x, bottomRight.x),
            y: min(topLeft.y, bottomRight.y),
            width: abs(bottomRight.x - topLeft.x),
            height: abs(bottomRight.y - topLeft.y)
        )
        super.init()
    }
}

final class IOSRadarMapOverlayRenderer: MKOverlayRenderer {
    override func draw(_ mapRect: MKMapRect, zoomScale: MKZoomScale, in context: CGContext) {
        guard let radarOverlay = self.overlay as? IOSRadarMapOverlay else { return }
        let rect = self.rect(for: radarOverlay.boundingMapRect)

        context.saveGState()
        context.translateBy(x: rect.origin.x, y: rect.origin.y + rect.size.height)
        context.scaleBy(x: 1.0, y: -1.0)
        context.draw(radarOverlay.cgImage, in: CGRect(x: 0, y: 0, width: rect.size.width, height: rect.size.height))
        context.restoreGState()
    }
}

/// Custom MKMapView that records user touches and notifies on initial layout or size changes
/// (rotation, iPad multitasking split resize) so the viewport can refit cleanly.
final class IOSWxMapView: MKMapView {
    var userInteracted = false
    var onBoundsChanged: ((_ isInitial: Bool) -> Void)?
    private var lastLayoutSize: CGSize = .zero

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        userInteracted = true
        super.touchesBegan(touches, with: event)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let size = bounds.size
        guard size.width > 30, size.height > 30 else { return }
        if abs(size.width - lastLayoutSize.width) > 4 || abs(size.height - lastLayoutSize.height) > 4 {
            let isInitial = (lastLayoutSize == .zero)
            lastLayoutSize = size
            onBoundsChanged?(isInitial)
        }
    }
}

struct IOSRadarMapView: UIViewRepresentable {
    let payload: RadarPayload
    let cgImage: CGImage
    let recenterID: Int
    var viewportRevision: Int = 0
    var targetRadiusKm: Double = 200
    var onBBoxNeedsUpdate: ((RadarBBox) -> Void)? = nil

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeUIView(context: Context) -> IOSWxMapView {
        let mapView = IOSWxMapView()
        mapView.delegate = context.coordinator
        mapView.overrideUserInterfaceStyle = .dark

        let config = MKStandardMapConfiguration(elevationStyle: .flat, emphasisStyle: .muted)
        config.pointOfInterestFilter = .excludingAll
        mapView.preferredConfiguration = config

        mapView.isPitchEnabled = false
        mapView.isRotateEnabled = false
        mapView.showsCompass = false
        mapView.showsScale = false

        let coord = context.coordinator
        mapView.onBoundsChanged = { [weak coord, weak mapView] isInitial in
            guard let coord, let mv = mapView else { return }
            coord.handleBoundsChanged(mapView: mv, isInitial: isInitial)
        }

        context.coordinator.update(
            mapView: mapView,
            payload: payload,
            cgImage: cgImage,
            forceCenter: true,
            animatedRegion: false
        )
        return mapView
    }

    func updateUIView(_ mapView: IOSWxMapView, context: Context) {
        context.coordinator.parent = self
        let recentered = context.coordinator.lastRecenterID != recenterID
        let revChanged = context.coordinator.lastViewportRevision != viewportRevision
        context.coordinator.lastRecenterID = recenterID
        context.coordinator.lastViewportRevision = viewportRevision
        context.coordinator.update(
            mapView: mapView,
            payload: payload,
            cgImage: cgImage,
            forceCenter: recentered || revChanged,
            animatedRegion: !recentered && revChanged
        )
    }

    static func dismantleUIView(_ uiView: IOSWxMapView, coordinator: Coordinator) {
        coordinator.debounceWorkItem?.cancel()
        coordinator.debounceWorkItem = nil
        coordinator.pendingRegionToken = nil
        coordinator.isSettingRegion = false
        uiView.onBoundsChanged = nil
        uiView.delegate = nil
    }

    final class Coordinator: NSObject, MKMapViewDelegate {
        var parent: IOSRadarMapView
        var currentOverlay: IOSRadarMapOverlay?
        var currentPin: MKPointAnnotation?
        var lastLocationKey: String = ""
        var lastRecenterID: Int
        var lastViewportRevision: Int
        var isSettingRegion = false
        var debounceWorkItem: DispatchWorkItem?
        var regionToken = 0
        var pendingRegionToken: Int?

        init(_ parent: IOSRadarMapView) {
            self.parent = parent
            self.lastRecenterID = parent.recenterID
            self.lastViewportRevision = parent.viewportRevision
        }

        func handleBoundsChanged(mapView: IOSWxMapView, isInitial: Bool) {
            if isInitial || !mapView.userInteracted {
                applyRegionIfPossible(mapView: mapView, animated: false)
            } else {
                checkCoverageAndScheduleUpdateIfNeeded(mapView: mapView)
            }
        }

        func update(
            mapView: IOSWxMapView,
            payload: RadarPayload,
            cgImage: CGImage,
            forceCenter: Bool,
            animatedRegion: Bool
        ) {
            guard let bbox = payload.bbox, let center = payload.center else { return }

            // Exclude product from locationKey so switching radar products preserves pan/zoom.
            let locationKey = IOSRadarMapGeometry.locationKey(for: payload)
            let locationChanged = (lastLocationKey != locationKey)
            lastLocationKey = locationKey

            if let existing = currentOverlay,
               !locationChanged,
               abs(existing.coordinate.latitude - center.lat) < 0.0001,
               abs(existing.coordinate.longitude - center.lon) < 0.0001,
               abs(existing.bbox.minLat - bbox.minLat) < 0.0001,
               abs(existing.bbox.maxLat - bbox.maxLat) < 0.0001,
               abs(existing.bbox.minLon - bbox.minLon) < 0.0001,
               abs(existing.bbox.maxLon - bbox.maxLon) < 0.0001 {
                existing.cgImage = cgImage
                if let renderer = mapView.renderer(for: existing) as? IOSRadarMapOverlayRenderer {
                    renderer.setNeedsDisplay()
                }
            } else {
                if let existing = currentOverlay {
                    mapView.removeOverlay(existing)
                }
                let overlay = IOSRadarMapOverlay(cgImage: cgImage, bbox: bbox, center: center)
                currentOverlay = overlay
                mapView.addOverlay(overlay, level: .aboveRoads)
            }

            let pinCoordsChanged: Bool
            if let pin = currentPin {
                pinCoordsChanged = abs(pin.coordinate.latitude - center.lat) >= 0.0001
                    || abs(pin.coordinate.longitude - center.lon) >= 0.0001
                    || pin.title != payload.location
            } else {
                pinCoordsChanged = true
            }

            if locationChanged || pinCoordsChanged {
                if let existingPin = currentPin {
                    mapView.removeAnnotation(existingPin)
                }
                let pin = MKPointAnnotation()
                pin.coordinate = CLLocationCoordinate2D(latitude: center.lat, longitude: center.lon)
                pin.title = payload.location
                currentPin = pin
                mapView.addAnnotation(pin)
            }

            if forceCenter || locationChanged {
                mapView.userInteracted = false
                debounceWorkItem?.cancel()
                debounceWorkItem = nil
                applyRegionIfPossible(mapView: mapView, animated: animatedRegion)
            }
        }

        func applyRegionIfPossible(mapView: IOSWxMapView, animated: Bool) {
            guard mapView.bounds.width > 30, mapView.bounds.height > 30 else { return }
            guard let center = parent.payload.center else { return }

            regionToken += 1
            let token = regionToken
            pendingRegionToken = token
            isSettingRegion = true

            let region = IOSRadarMapGeometry.region(
                center: center,
                payloadRadiusKm: parent.payload.radiusKm,
                targetRadiusKm: parent.targetRadiusKm,
                bbox: parent.payload.bbox
            )
            mapView.setRegion(region, animated: animated)

            // Safety release only if MapKit coalesces a no-op setRegion without invoking regionDidChangeAnimated.
            let safetyTimeout: TimeInterval = animated ? 1.5 : 0.5
            DispatchQueue.main.asyncAfter(deadline: .now() + safetyTimeout) { [weak self] in
                guard let self, self.pendingRegionToken == token else { return }
                self.pendingRegionToken = nil
                self.isSettingRegion = false
            }
        }

        func mapView(_ mapView: MKMapView, regionWillChangeAnimated animated: Bool) {
            if let wxMap = mapView as? IOSWxMapView, wxMap.userInteracted, isSettingRegion {
                isSettingRegion = false
                pendingRegionToken = nil
            }
        }

        func mapView(_ mapView: MKMapView, regionDidChangeAnimated animated: Bool) {
            if isSettingRegion {
                isSettingRegion = false
                pendingRegionToken = nil
                if let wxMap = mapView as? IOSWxMapView, !wxMap.userInteracted {
                    return
                }
            }
            guard let wxMap = mapView as? IOSWxMapView, wxMap.userInteracted else { return }
            checkCoverageAndScheduleUpdateIfNeeded(mapView: wxMap)
        }

        private func checkCoverageAndScheduleUpdateIfNeeded(mapView: IOSWxMapView) {
            guard !isSettingRegion, parent.onBBoxNeedsUpdate != nil else { return }
            guard mapView.bounds.width > 30, mapView.bounds.height > 30 else { return }

            let region = mapView.region
            if let overlay = currentOverlay,
               !IOSRadarMapGeometry.needsRefetch(visibleRegion: region, overlayBBox: overlay.bbox) {
                return
            }

            debounceWorkItem?.cancel()
            let item = DispatchWorkItem { [weak self, weak mapView] in
                guard let self, let mv = mapView else { return }
                let newBBox = IOSRadarMapGeometry.paddedBBox(for: mv.region)
                self.parent.onBBoxNeedsUpdate?(newBBox)
            }
            debounceWorkItem = item
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.35, execute: item)
        }

        func mapView(_ mapView: MKMapView, rendererFor overlay: MKOverlay) -> MKOverlayRenderer {
            if let radarOverlay = overlay as? IOSRadarMapOverlay {
                return IOSRadarMapOverlayRenderer(overlay: radarOverlay)
            }
            return MKOverlayRenderer(overlay: overlay)
        }

        func mapView(_ mapView: MKMapView, viewFor annotation: MKAnnotation) -> MKAnnotationView? {
            guard !(annotation is MKUserLocation) else { return nil }
            let id = "IOSRadarTargetPin"
            let view = (mapView.dequeueReusableAnnotationView(withIdentifier: id) as? MKMarkerAnnotationView)
                ?? MKMarkerAnnotationView(annotation: annotation, reuseIdentifier: id)
            view.annotation = annotation
            view.canShowCallout = true
            view.markerTintColor = UIColor(red: 0.22, green: 0.88, blue: 1.0, alpha: 1.0)
            view.glyphImage = UIImage(systemName: "location.fill")
            return view
        }
    }
}
