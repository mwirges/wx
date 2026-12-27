import SwiftUI
import AppKit
import MapKit

/// Overlay representing a geographic radar frame image over an exact WGS84 bounding box.
final class RadarMapOverlay: NSObject, MKOverlay {
    let coordinate: CLLocationCoordinate2D
    let boundingMapRect: MKMapRect
    var image: NSImage
    let bbox: RadarBBox

    init(image: NSImage, bbox: RadarBBox, center: RadarCenter) {
        self.image = image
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

/// Renderer that draws the transparent radar image onto the map rect.
final class RadarMapOverlayRenderer: MKOverlayRenderer {
    override func draw(_ mapRect: MKMapRect, zoomScale: MKZoomScale, in context: CGContext) {
        guard let radarOverlay = self.overlay as? RadarMapOverlay else { return }
        var imageRect = CGRect(x: 0, y: 0, width: radarOverlay.image.size.width, height: radarOverlay.image.size.height)
        guard let cgImage = radarOverlay.image.cgImage(forProposedRect: &imageRect, context: nil, hints: nil) else { return }

        let rect = self.rect(for: radarOverlay.boundingMapRect)

        context.saveGState()
        // Quartz 2D drawing coordinates have origin at bottom-left; flip vertically to align
        // top-down raster coordinates with MapKit's Mercator projection.
        context.translateBy(x: rect.origin.x, y: rect.origin.y + rect.size.height)
        context.scaleBy(x: 1.0, y: -1.0)
        context.draw(cgImage, in: CGRect(x: 0, y: 0, width: rect.size.width, height: rect.size.height))
        context.restoreGState()
    }
}

/// Custom MKMapView subclass that tracks genuine user interaction and end-of-live-resize
/// so programmatic layout passes and animations never emit spurious bbox updates.
final class WxMapView: MKMapView {
    var onViewportChanged: (() -> Void)?
    var onInitialLayout: (() -> Void)?
    var userInteracted = false

    override func layout() {
        super.layout()
        if bounds.width > 30 && bounds.height > 30 {
            onInitialLayout?()
        }
    }

    override func mouseDown(with event: NSEvent) {
        userInteracted = true
        super.mouseDown(with: event)
    }

    override func rightMouseDown(with event: NSEvent) {
        userInteracted = true
        super.rightMouseDown(with: event)
    }

    override func scrollWheel(with event: NSEvent) {
        userInteracted = true
        super.scrollWheel(with: event)
    }

    override func magnify(with event: NSEvent) {
        userInteracted = true
        super.magnify(with: event)
    }

    override func rotate(with event: NSEvent) {
        userInteracted = true
        super.rotate(with: event)
    }

    override func viewDidEndLiveResize() {
        super.viewDidEndLiveResize()
        if bounds.width > 30 && bounds.height > 30 {
            onViewportChanged?()
        }
    }
}

/// High-resolution vector map view displaying transparent radar overlays with Apple Maps basemap.
/// Automatically expands the radar composite overlay to cover 100% of the visible map viewport.
struct RadarMapView: NSViewRepresentable {
    let payload: RadarPayload
    let image: NSImage
    let recenterID: Int
    var onBBoxNeedsUpdate: ((RadarBBox) -> Void)? = nil

    /// Returns the largest `MKMapRect` centered inside `bboxRect` matching `viewSize`'s aspect ratio,
    /// inset by `insetFactor` so MapKit zoom rounding never exposes uncovered edges.
    static func inscribedMapRect(within bboxRect: MKMapRect, viewSize: CGSize, insetFactor: Double = 0.86) -> MKMapRect {
        guard viewSize.width > 1, viewSize.height > 1,
              bboxRect.size.width > 0, bboxRect.size.height > 0 else {
            return bboxRect
        }
        let aspect = Double(viewSize.width / viewSize.height)
        let bw = bboxRect.size.width
        let bh = bboxRect.size.height
        let fitW: Double
        let fitH: Double
        if bw / bh > aspect {
            fitH = bh * insetFactor
            fitW = fitH * aspect
        } else {
            fitW = bw * insetFactor
            fitH = fitW / aspect
        }
        return MKMapRect(
            x: bboxRect.midX - fitW / 2.0,
            y: bboxRect.midY - fitH / 2.0,
            width: fitW,
            height: fitH
        )
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeNSView(context: Context) -> WxMapView {
        let mapView = WxMapView()
        mapView.delegate = context.coordinator

        let config = MKStandardMapConfiguration(elevationStyle: .flat, emphasisStyle: .muted)
        config.pointOfInterestFilter = .excludingAll
        mapView.preferredConfiguration = config

        mapView.isPitchEnabled = false
        mapView.isRotateEnabled = false
        mapView.showsZoomControls = true
        mapView.showsCompass = false
        mapView.showsScale = false
        mapView.autoresizingMask = [.width, .height]

        let coordinator = context.coordinator
        mapView.onViewportChanged = { [weak coordinator, weak mapView] in
            guard let coordinator = coordinator, let mv = mapView else { return }
            coordinator.checkViewportCoverage(mv)
        }
        mapView.onInitialLayout = { [weak coordinator, weak mapView] in
            guard let coordinator = coordinator, let mv = mapView else { return }
            coordinator.applyPendingFitIfNeeded(mv)
        }

        context.coordinator.update(mapView: mapView, payload: payload, image: image, forceCenter: true)
        return mapView
    }

    func updateNSView(_ mapView: WxMapView, context: Context) {
        context.coordinator.parent = self
        let shouldForceCenter = context.coordinator.lastRecenterID != recenterID
        context.coordinator.lastRecenterID = recenterID
        context.coordinator.update(mapView: mapView, payload: payload, image: image, forceCenter: shouldForceCenter)
    }

    final class Coordinator: NSObject, MKMapViewDelegate {
        var parent: RadarMapView
        var currentOverlay: RadarMapOverlay?
        var currentLocationAnnotation: MKPointAnnotation?
        var lastLocationKey: String = ""
        var lastRecenterID: Int = 0
        var debounceWorkItem: DispatchWorkItem?
        var isSettingRegion: Bool = false
        var regionGeneration: UInt64 = 0
        var pendingFitOverlay: RadarMapOverlay? = nil

        init(_ parent: RadarMapView) {
            self.parent = parent
            self.lastRecenterID = parent.recenterID
        }

        func applyPendingFitIfNeeded(_ mapView: WxMapView) {
            guard let overlay = pendingFitOverlay else { return }
            guard mapView.bounds.width > 30 && mapView.bounds.height > 30 else { return }
            pendingFitOverlay = nil
            fitMapToOverlay(mapView: mapView, overlay: overlay)
        }

        private func fitMapToOverlay(mapView: WxMapView, overlay: RadarMapOverlay) {
            debounceWorkItem?.cancel()
            debounceWorkItem = nil
            regionGeneration &+= 1
            let gen = regionGeneration
            isSettingRegion = true
            mapView.userInteracted = false

            let targetRect = RadarMapView.inscribedMapRect(within: overlay.boundingMapRect, viewSize: mapView.bounds.size)
            mapView.setVisibleMapRect(targetRect, edgePadding: NSEdgeInsetsZero, animated: false)
            DispatchQueue.main.async { [weak self] in
                guard let self, self.regionGeneration == gen else { return }
                self.isSettingRegion = false
            }
        }

        func update(mapView: WxMapView, payload: RadarPayload, image: NSImage, forceCenter: Bool) {
            guard let bbox = payload.bbox, let center = payload.center else { return }

            // Product changes (e.g. Composite -> Velocity) keep the same locationKey so pan/zoom stay intact.
            let locationKey = String(format: "%@|%.4f,%.4f", payload.location, center.lat, center.lon)
            let locationChanged = (lastLocationKey != locationKey)
            lastLocationKey = locationKey

            // If the overlay exists and spatial bounds match, update image in-place for flicker-free frame transitions.
            if let existing = currentOverlay,
               !locationChanged,
               abs(existing.coordinate.latitude - center.lat) < 0.0001,
               abs(existing.coordinate.longitude - center.lon) < 0.0001,
               abs(existing.bbox.minLat - bbox.minLat) < 0.0001,
               abs(existing.bbox.maxLat - bbox.maxLat) < 0.0001,
               abs(existing.bbox.minLon - bbox.minLon) < 0.0001,
               abs(existing.bbox.maxLon - bbox.maxLon) < 0.0001 {
                existing.image = image
                if let renderer = mapView.renderer(for: existing) as? RadarMapOverlayRenderer {
                    renderer.setNeedsDisplay()
                }
            } else {
                if let existing = currentOverlay {
                    mapView.removeOverlay(existing)
                }
                let newOverlay = RadarMapOverlay(image: image, bbox: bbox, center: center)
                currentOverlay = newOverlay
                mapView.addOverlay(newOverlay, level: .aboveRoads)
            }

            // Keep target location pin synced when coordinates, title, or station change.
            let expectedSubtitle = (payload.station.map { $0.isEmpty ? nil : "Radar Station: \($0)" } ?? nil)
            let pinNeedsSync: Bool = {
                guard let pin = currentLocationAnnotation else { return true }
                if abs(pin.coordinate.latitude - center.lat) >= 0.0001 ||
                    abs(pin.coordinate.longitude - center.lon) >= 0.0001 {
                    return true
                }
                if pin.title != payload.location || pin.subtitle != expectedSubtitle {
                    return true
                }
                return false
            }()

            if pinNeedsSync {
                if let existingAnnotation = currentLocationAnnotation {
                    mapView.removeAnnotation(existingAnnotation)
                }
                let pin = MKPointAnnotation()
                pin.coordinate = CLLocationCoordinate2D(latitude: center.lat, longitude: center.lon)
                pin.title = payload.location
                pin.subtitle = expectedSubtitle
                currentLocationAnnotation = pin
                mapView.addAnnotation(pin)
            }

            if forceCenter || locationChanged {
                if let overlay = currentOverlay {
                    if mapView.bounds.width > 30 && mapView.bounds.height > 30 {
                        pendingFitOverlay = nil
                        fitMapToOverlay(mapView: mapView, overlay: overlay)
                    } else {
                        pendingFitOverlay = overlay
                    }
                }
            }
        }

        func mapView(_ mapView: MKMapView, regionWillChangeAnimated animated: Bool) {
            guard !isSettingRegion else { return }
            guard let wxMap = mapView as? WxMapView else { return }
            if let eventType = NSApp.currentEvent?.type {
                switch eventType {
                case .leftMouseDown, .leftMouseDragged, .leftMouseUp,
                     .rightMouseDown, .rightMouseDragged,
                     .scrollWheel, .magnify, .rotate, .swipe, .keyDown:
                    wxMap.userInteracted = true
                default:
                    break
                }
            }
        }

        func mapView(_ mapView: MKMapView, regionDidChangeAnimated animated: Bool) {
            guard !isSettingRegion else { return }
            guard let wxMap = mapView as? WxMapView, wxMap.userInteracted else { return }
            checkViewportCoverage(mapView)
        }

        func checkViewportCoverage(_ mapView: MKMapView) {
            guard !isSettingRegion else { return }
            guard mapView.bounds.width > 30, mapView.bounds.height > 30 else { return }

            let visibleRegion = mapView.convert(mapView.bounds, toRegionFrom: mapView)
            guard visibleRegion.span.latitudeDelta > 0.001, visibleRegion.span.longitudeDelta > 0.001 else { return }

            let visMinLat = visibleRegion.center.latitude - visibleRegion.span.latitudeDelta / 2.0
            let visMaxLat = visibleRegion.center.latitude + visibleRegion.span.latitudeDelta / 2.0
            let visMinLon = visibleRegion.center.longitude - visibleRegion.span.longitudeDelta / 2.0
            let visMaxLon = visibleRegion.center.longitude + visibleRegion.span.longitudeDelta / 2.0

            if let overlay = currentOverlay {
                // Buffer margin check: if visible map is completely enclosed within overlay bounds with safety margin, no update needed
                let marginLat = visibleRegion.span.latitudeDelta * 0.02
                let marginLon = visibleRegion.span.longitudeDelta * 0.02
                let isUncovered = (visMinLat < overlay.bbox.minLat - marginLat) ||
                                  (visMaxLat > overlay.bbox.maxLat + marginLat) ||
                                  (visMinLon < overlay.bbox.minLon - marginLon) ||
                                  (visMaxLon > overlay.bbox.maxLon + marginLon)
                let isOverzoomed = (visibleRegion.span.latitudeDelta < (overlay.bbox.maxLat - overlay.bbox.minLat) * 0.28)

                if !isUncovered && !isOverzoomed {
                    return
                }
            }

            debounceWorkItem?.cancel()
            let gen = regionGeneration
            let item = DispatchWorkItem { [weak self, weak mapView] in
                guard let self = self, let mv = mapView else { return }
                guard !self.isSettingRegion, self.regionGeneration == gen else { return }
                guard mv.bounds.width > 30, mv.bounds.height > 30 else { return }
                let curRegion = mv.convert(mv.bounds, toRegionFrom: mv)
                guard curRegion.span.latitudeDelta > 0.001, curRegion.span.longitudeDelta > 0.001 else { return }

                // Padded bounding box: 20% margin around all 4 edges so panning doesn't immediately uncover edge
                let padLat = curRegion.span.latitudeDelta * 0.20
                let padLon = curRegion.span.longitudeDelta * 0.20

                let newBBox = RadarBBox(
                    minLat: max(-85.0, curRegion.center.latitude - curRegion.span.latitudeDelta / 2.0 - padLat),
                    minLon: max(-179.0, curRegion.center.longitude - curRegion.span.longitudeDelta / 2.0 - padLon),
                    maxLat: min(85.0, curRegion.center.latitude + curRegion.span.latitudeDelta / 2.0 + padLat),
                    maxLon: min(179.0, curRegion.center.longitude + curRegion.span.longitudeDelta / 2.0 + padLon)
                )
                self.parent.onBBoxNeedsUpdate?(newBBox)
            }
            debounceWorkItem = item
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.35, execute: item)
        }

        func mapView(_ mapView: MKMapView, rendererFor overlay: MKOverlay) -> MKOverlayRenderer {
            if let radarOverlay = overlay as? RadarMapOverlay {
                return RadarMapOverlayRenderer(overlay: radarOverlay)
            }
            return MKOverlayRenderer(overlay: overlay)
        }

        func mapView(_ mapView: MKMapView, viewFor annotation: MKAnnotation) -> MKAnnotationView? {
            guard !(annotation is MKUserLocation) else { return nil }
            let identifier = "RadarTargetLocation"
            var view = mapView.dequeueReusableAnnotationView(withIdentifier: identifier) as? MKMarkerAnnotationView
            if view == nil {
                view = MKMarkerAnnotationView(annotation: annotation, reuseIdentifier: identifier)
                view?.canShowCallout = true
                view?.markerTintColor = NSColor(calibratedRed: 0.12, green: 0.60, blue: 1.0, alpha: 1.0)
                view?.glyphImage = NSImage(systemSymbolName: "location.fill", accessibilityDescription: "Target Location")
                view?.displayPriority = .required
            } else {
                view?.annotation = annotation
            }
            return view
        }
    }
}
