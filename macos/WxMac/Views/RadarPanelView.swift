import SwiftUI
import AppKit

struct RadarProductOption: Identifiable {
    let id: String
    let label: String
    let fullName: String
    let hint: String
}

private let radarProducts: [RadarProductOption] = [
    RadarProductOption(id: "composite-reflectivity", label: "Composite", fullName: "Composite Reflectivity", hint: "Max reflectivity across all tilts (MRMS mosaic)"),
    RadarProductOption(id: "base-reflectivity", label: "Base", fullName: "Base Reflectivity", hint: "Lowest 0.5° scan tilt (MRMS mosaic)"),
    RadarProductOption(id: "echo-tops", label: "Echo Tops", fullName: "Echo Tops", hint: "Storm cloud top heights (MRMS mosaic)"),
    RadarProductOption(id: "precip-type", label: "Precip Type", fullName: "Precipitation Type", hint: "Surface precipitation classification (MRMS)")
]

struct RadarProductMenu: View {
    @EnvironmentObject var store: WeatherStore

    private var selectedOption: RadarProductOption {
        radarProducts.first(where: { $0.id == store.selectedRadarProduct }) ?? radarProducts[0]
    }

    var body: some View {
        Menu {
            Picker("Radar Product", selection: $store.selectedRadarProduct) {
                ForEach(radarProducts) { prod in
                    Text("\(prod.fullName.uppercased())  —  \(prod.hint)").tag(prod.id)
                }
            }
            .pickerStyle(.inline)
        } label: {
            HStack(spacing: 5) {
                Image(systemName: "antenna.radiowaves.left.and.right")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WxGlassTheme.cyan)
                Text(selectedOption.label)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WxGlassTheme.textPrimary)
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WxGlassTheme.cyan.opacity(0.85))
            }
            .padding(.horizontal, 10)
            .frame(minHeight: 28)
            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .onChange(of: store.selectedRadarProduct) { _, _ in
            Task { await store.refreshRadar() }
        }
    }
}

struct RadarCoverageOption: Identifiable {
    let id: Double
    let label: String
    let fullName: String
    let hint: String
}

private let radarCoverages: [RadarCoverageOption] = [
    RadarCoverageOption(id: 0, label: "Auto", fullName: "Auto (Viewport)", hint: "Dynamically fit to map window & zoom"),
    RadarCoverageOption(id: 150, label: "Local", fullName: "Local (150 km)", hint: "Single-station high-resolution NEXRAD scan"),
    RadarCoverageOption(id: 250, label: "Metro", fullName: "Metro (250 km)", hint: "Near-field dual-pol composite"),
    RadarCoverageOption(id: 500, label: "Regional", fullName: "Regional (500 km)", hint: "Multi-radar composite mosaic (MRMS)"),
    RadarCoverageOption(id: 1000, label: "Synoptic", fullName: "Synoptic (1000 km)", hint: "Multi-state sector mosaic"),
    RadarCoverageOption(id: 2000, label: "CONUS", fullName: "CONUS (2000 km)", hint: "Seamless continental US national mosaic"),
]

struct RadarCoverageMenu: View {
    @EnvironmentObject var store: WeatherStore

    private var selectedOption: RadarCoverageOption {
        if store.currentRadarBBox != nil || store.selectedRadarRadius == 0 {
            return radarCoverages[0]
        }
        return radarCoverages.filter { $0.id > 0 }.min(by: { abs($0.id - store.selectedRadarRadius) < abs($1.id - store.selectedRadarRadius) }) ?? radarCoverages[0]
    }

    var body: some View {
        Menu {
            Picker("Coverage Scale", selection: $store.selectedRadarRadius) {
                ForEach(radarCoverages) { cov in
                    Text("\(cov.fullName.uppercased())  —  \(cov.hint)").tag(cov.id)
                }
            }
            .pickerStyle(.inline)
        } label: {
            HStack(spacing: 5) {
                Image(systemName: (store.currentRadarBBox != nil || store.selectedRadarRadius > 200) ? "circle.grid.cross.fill" : "circle.circle")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle((store.currentRadarBBox != nil || store.selectedRadarRadius > 200) ? WxGlassTheme.nominalGreen : WxGlassTheme.cyan)
                Text("Scale · \(selectedOption.label)")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WxGlassTheme.textPrimary)
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WxGlassTheme.cyan.opacity(0.85))
            }
            .padding(.horizontal, 10)
            .frame(minHeight: 28)
            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .onChange(of: store.selectedRadarRadius) { _, newRadius in
            store.setRadarRadius(newRadius)
        }
    }
}

struct RadarPanelView: View {
    @EnvironmentObject var store: WeatherStore
    var fullScreen: Bool = false
    var flexibleHeight: Bool = false

    private var formattedValidTime: String? {
        let iso: String
        if store.radarFrames.indices.contains(store.activeFrameIndex) {
            iso = store.radarFrames[store.activeFrameIndex].validTime
        } else if let payloadIso = store.radarPayload?.validTime {
            iso = payloadIso
        } else {
            return nil
        }
        if let date = WxDateFormatters.parseISO8601(iso) {
            return WxDateFormatters.formatShortTime(date)
        }
        return iso
    }

    private var footerRadiusLabel: String {
        let radius = store.radarPayload?.radiusKm ?? (store.selectedRadarRadius > 0 ? store.selectedRadarRadius : 200)
        if store.currentRadarBBox != nil {
            return "MRMS Sensor Array · Viewport (\(Int(round(radius))) km) · WGS84 Vector Overlay"
        }
        return "MRMS Sensor Array · \(Int(round(radius))) km Scan Radius · WGS84 Vector Overlay"
    }

    var body: some View {
        Group {
            if fullScreen {
                fullScreenRadarBody
            } else {
                compactRadarBody
            }
        }
        .onAppear {
            if store.radarImage == nil && !store.isRadarLoading {
                Task { await store.refreshRadar() }
            }
        }
    }

    // ── Full Screen Edge-to-Edge Radar View ─────────────────────────────────────────

    @ViewBuilder
    private var fullScreenRadarBody: some View {
        ZStack(alignment: .top) {
            // 1. Edge-to-edge interactive MapKit radar view
            if let img = store.radarImage, let payload = store.radarPayload, payload.bbox != nil, payload.center != nil {
                RadarMapView(payload: payload, image: img, recenterID: store.radarViewportRevision, onBBoxNeedsUpdate: { newBBox in
                    Task { await store.refreshRadar(bbox: newBBox) }
                })
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let img = store.radarImage {
                Image(nsImage: img)
                    .resizable()
                    .aspectRatio(contentMode: .fit)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if store.isRadarLoading {
                VStack(spacing: 8) {
                    ProgressView().controlSize(.regular).tint(WxGlassTheme.cyan)
                    Text("Loading radar…")
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(WxGlassTheme.surfaceCard)
            } else if let err = store.radarErrorMessage {
                VStack(spacing: 10) {
                    Image(systemName: "exclamationmark.triangle")
                        .font(.title2)
                        .foregroundStyle(WxGlassTheme.conditionRed)
                    Text("Couldn't load radar: \(err)")
                        .font(.system(size: 12))
                        .foregroundStyle(WxGlassTheme.conditionRed)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, 20)
                    Button("Retry") {
                        Task { await store.refreshRadar() }
                    }
                    .buttonStyle(.bordered)
                    .frame(minHeight: 28)
                    .font(.system(size: 11, weight: .semibold))
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(WxGlassTheme.surfaceCard)
            } else {
                VStack(spacing: 10) {
                    Image(systemName: "dot.radiowaves.left.and.right")
                        .font(.system(size: 32))
                        .foregroundStyle(WxGlassTheme.cyan.opacity(0.7))
                    Text("Radar ready")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                    Button("Load Radar") {
                        Task { await store.refreshRadar() }
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(WxGlassTheme.cyan)
                    .frame(minHeight: 28)
                    .font(.system(size: 11, weight: .semibold))
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(WxGlassTheme.surfaceCard)
            }

            // 2. Floating Top Frosted Glass HUD Bar
            VStack(spacing: 0) {
                HStack(spacing: 8) {
                    // Product Selector Menu
                    RadarProductMenu()

                    // Coverage Scale Menu
                    RadarCoverageMenu()

                    // Recenter button
                    Button {
                        Task { await store.recenterRadar() }
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "scope")
                                .font(.system(size: 11, weight: .semibold))
                            Text("Recenter")
                                .font(.system(size: 11, weight: .semibold))
                        }
                        .padding(.horizontal, 10)
                        .frame(minHeight: 28)
                        .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                        .foregroundStyle(WxGlassTheme.textPrimary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("wx.radar.recenter")
                    .accessibilityLabel("Recenter Radar")
                    .help("Recenter radar on target location (⌘L)")

                    Spacer()

                    // Retrieved timestamp readout
                    if let refreshed = store.lastRadarRefreshed {
                        TimelineView(.periodic(from: .now, by: 5.0)) { timeline in
                            let relText = WxDateFormatters.relativeAgeText(from: refreshed, now: timeline.date)
                            HStack(spacing: 5) {
                                Image(systemName: "clock.arrow.circlepath")
                                    .font(.system(size: 11))
                                    .foregroundStyle(WxGlassTheme.cyan)
                                Text("\(WxDateFormatters.formatShortTime(refreshed)) (\(relText))")
                                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                            }
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                        }
                    }

                    // Live badge / Multi-radar composite indicator
                    let isComp = (store.radarPayload?.isComposite ?? false) || store.selectedRadarRadius > 200 || store.currentRadarBBox != nil
                    let stationList = store.radarPayload?.stations ?? []
                    HStack(spacing: 5) {
                        Circle()
                            .fill(WxGlassTheme.nominalGreen)
                            .frame(width: 6, height: 6)
                        if isComp && stationList.count > 1 {
                            Text("MRMS Mosaic · \(stationList.count) Sites")
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.cyanSoft)
                                .help("Contributing NEXRAD radars: " + stationList.joined(separator: ", "))
                        } else if isComp {
                            Text("MRMS Composite")
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.cyanSoft)
                        } else {
                            Text("MRMS Live")
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                        }
                    }
                    .padding(.horizontal, 10)
                    .frame(minHeight: 28)
                    .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                }
                .padding(.horizontal, 14)
                .padding(.top, 10)

                Spacer()

                // 3. Floating Bottom HUD: Scale Bar & Metadata + Radar Transport Bar
                HStack(alignment: .bottom, spacing: 10) {
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            if let loc = store.radarPayload?.location {
                                Text(loc)
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(WxGlassTheme.textPrimary)
                            }
                            if let st = store.radarPayload?.station, !st.isEmpty {
                                Text("· \(st)")
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                            }
                            Spacer()
                            if let vt = formattedValidTime {
                                Text("Valid \(vt)")
                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(WxGlassTheme.cyan)
                            }
                        }

                        scaleBarView
                    }
                    .padding(12)
                    .background(WxGlassTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1)
                    )
                    .shadow(color: Color.black.opacity(0.22), radius: 12, y: 4)
                    .frame(maxWidth: 420)

                    RadarTransportBar(compact: false)
                        .frame(maxWidth: 500)

                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.bottom, 14)
            }

            // Updating overlay indicator
            if store.isRadarLoading && store.radarImage != nil {
                VStack {
                    Spacer()
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small).tint(WxGlassTheme.cyan)
                        Text("Updating radar…")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textPrimary)
                    }
                    .padding(.horizontal, 14)
                    .frame(minHeight: 28)
                    .background(WxGlassTheme.surfaceCard, in: Capsule())
                    .overlay(Capsule().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
                    .padding(.bottom, 80)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // ── Compact Radar Card View (Used in Dual Console) ──────────────────────────────

    @ViewBuilder
    private var compactRadarBody: some View {
        VStack(alignment: .leading, spacing: 10) {
            // Product selector bar
            HStack(spacing: 8) {
                RadarProductMenu()
                RadarCoverageMenu()

                Spacer(minLength: 4)

                if let refreshed = store.lastRadarRefreshed {
                    TimelineView(.periodic(from: .now, by: 5.0)) { timeline in
                        let relText = WxDateFormatters.relativeAgeText(from: refreshed, now: timeline.date)
                        HStack(spacing: 4) {
                            Image(systemName: "clock.arrow.circlepath")
                                .font(.system(size: 11))
                                .foregroundStyle(WxGlassTheme.cyan)
                            Text("\(WxDateFormatters.formatShortTime(refreshed)) · \(relText)")
                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textSecondary)
                                .lineLimit(1)
                        }
                        .padding(.horizontal, 9)
                        .frame(minHeight: 28)
                        .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                    }
                }
            }

            // Radar Map Display Area
            ZStack {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(WxGlassTheme.surfaceGrouped)

                if let img = store.radarImage, let payload = store.radarPayload, payload.bbox != nil, payload.center != nil {
                    ZStack(alignment: .top) {
                        RadarMapView(payload: payload, image: img, recenterID: store.radarViewportRevision, onBBoxNeedsUpdate: { newBBox in
                            Task { await store.refreshRadar(bbox: newBBox) }
                        })
                        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))

                        // Floating HUD controls
                        HStack {
                            Button {
                                Task { await store.recenterRadar() }
                            } label: {
                                HStack(spacing: 4) {
                                    Image(systemName: "scope")
                                        .font(.system(size: 11))
                                    Text("Recenter")
                                        .font(.system(size: 11, weight: .semibold))
                                }
                                .padding(.horizontal, 10)
                                .frame(minHeight: 28)
                                .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("wx.radar.recenter")
                            .accessibilityLabel("Recenter Radar")
                            .help("Recenter radar on target location (⌘L)")

                            Spacer()

                            let isComp = (store.radarPayload?.isComposite ?? false) || store.selectedRadarRadius > 200 || store.currentRadarBBox != nil
                            let stationList = store.radarPayload?.stations ?? []
                            HStack(spacing: 5) {
                                Circle()
                                    .fill(WxGlassTheme.nominalGreen)
                                    .frame(width: 6, height: 6)
                                if isComp && stationList.count > 1 {
                                    Text("MRMS Mosaic (\(stationList.count))")
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.cyanSoft)
                                        .help("Contributing NEXRAD radars: " + stationList.joined(separator: ", "))
                                } else if isComp {
                                    Text("MRMS Composite")
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.cyanSoft)
                                } else {
                                    Text("MRMS Live")
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.textPrimary)
                                }
                            }
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                        }
                        .padding(10)

                        if store.isRadarLoading {
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .fill(WxGlassTheme.surfaceCard.opacity(0.75))
                            VStack(spacing: 6) {
                                ProgressView()
                                    .tint(WxGlassTheme.cyan)
                                Text("Updating radar…")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(WxGlassTheme.textPrimary)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if let img = store.radarImage {
                    ZStack {
                        Image(nsImage: img)
                            .resizable()
                            .aspectRatio(contentMode: .fit)
                            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))

                        if store.isRadarLoading {
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .fill(WxGlassTheme.surfaceCard.opacity(0.75))
                            ProgressView("Updating radar…")
                                .tint(WxGlassTheme.cyan)
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if store.isRadarLoading {
                    VStack(spacing: 8) {
                        ProgressView()
                            .controlSize(.regular)
                            .tint(WxGlassTheme.cyan)
                        Text("Loading radar…")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if let err = store.radarErrorMessage {
                    VStack(spacing: 8) {
                        Image(systemName: "exclamationmark.triangle")
                            .font(.title2)
                            .foregroundStyle(WxGlassTheme.conditionRed)
                        Text("Couldn't load radar: \(err)")
                            .font(.system(size: 11.5))
                            .foregroundStyle(WxGlassTheme.conditionRed)
                            .multilineTextAlignment(.center)
                            .padding(.horizontal, 16)
                        Button("Retry") {
                            Task { await store.refreshRadar() }
                        }
                        .buttonStyle(.bordered)
                        .frame(minHeight: 28)
                        .font(.system(size: 11, weight: .semibold))
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    VStack(spacing: 8) {
                        Image(systemName: "dot.radiowaves.left.and.right")
                            .font(.title)
                            .foregroundStyle(WxGlassTheme.cyan.opacity(0.7))
                        Text("Radar ready")
                            .font(.system(size: 11.5, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                        Button("Load Radar") {
                            Task { await store.refreshRadar() }
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(WxGlassTheme.cyan)
                        .frame(minHeight: 28)
                        .font(.system(size: 11, weight: .semibold))
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .frame(maxWidth: .infinity)
            .frame(height: flexibleHeight ? nil : 380)
            .frame(maxHeight: flexibleHeight ? .infinity : 380)
            .overlay(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1)
            )

            // Radar Transport Playback Bar
            RadarTransportBar(compact: !flexibleHeight)
                .frame(maxWidth: .infinity)

            // Metadata footer & legend
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    if let loc = store.radarPayload?.location {
                        Text(loc)
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textPrimary)
                    }
                    if let st = store.radarPayload?.station, !st.isEmpty {
                        Text("· \(st)")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                    }
                    Spacer()
                    if let vt = formattedValidTime {
                        Text("Valid \(vt)")
                            .font(.system(size: 11, weight: .semibold, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.cyanSoft)
                    }
                }

                scaleBarView

                Text(footerRadiusLabel)
                    .font(.system(size: 11))
                    .foregroundStyle(WxGlassTheme.textMuted)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .frame(maxWidth: .infinity)
        .frame(maxHeight: flexibleHeight ? .infinity : nil)
    }

    // ── Shared Scale Bar Component ──────────────────────────────────────────────────

    @ViewBuilder
    private var scaleBarView: some View {
        let nested = WxGlassTheme.nestedShape()
        if store.selectedRadarProduct == "echo-tops" {
            // Echo Tops Scale (kft)
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 2) {
                    Text("10 kft").font(.system(size: 11, design: .monospaced)).foregroundStyle(WxGlassTheme.textSecondary)
                    Spacer()
                    Text("Echo Tops · Cloud Height")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                    Spacer()
                    Text("60+ kft").font(.system(size: 11, design: .monospaced)).foregroundStyle(WxGlassTheme.textSecondary)
                }

                LinearGradient(
                    colors: [
                        Color(red: 0.1, green: 0.3, blue: 0.8),
                        Color(red: 0.1, green: 0.7, blue: 0.8),
                        Color(red: 0.1, green: 0.8, blue: 0.2),
                        Color(red: 0.9, green: 0.9, blue: 0.1),
                        Color(red: 1.0, green: 0.4, blue: 0.1),
                        Color(red: 0.9, green: 0.1, blue: 0.1),
                        Color(red: 0.8, green: 0.1, blue: 0.8)
                    ],
                    startPoint: .leading,
                    endPoint: .trailing
                )
                .frame(height: 6)
                .clipShape(Capsule())
                .overlay(Capsule().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 0.5))

                HStack {
                    Text("Low Tops")
                    Spacer()
                    Text("Mid Level")
                    Spacer()
                    Text("Convective Core")
                }
                .font(.system(size: 11))
                .foregroundStyle(WxGlassTheme.textMuted)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(WxGlassTheme.surfaceGrouped, in: nested)
            .overlay(nested.strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
        } else {
            // dBZ Reflectivity Scale Bar
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 2) {
                    Text("15 dBZ").font(.system(size: 11, design: .monospaced)).foregroundStyle(WxGlassTheme.textSecondary)
                    Spacer()
                    Text("Reflectivity · dBZ")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                    Spacer()
                    Text("70+ dBZ").font(.system(size: 11, design: .monospaced)).foregroundStyle(WxGlassTheme.textSecondary)
                }

                LinearGradient(
                    colors: [
                        Color(red: 0.1, green: 0.8, blue: 0.2),
                        Color(red: 0.0, green: 0.6, blue: 0.1),
                        Color(red: 0.9, green: 0.9, blue: 0.1),
                        Color(red: 1.0, green: 0.5, blue: 0.0),
                        Color(red: 0.9, green: 0.1, blue: 0.1),
                        Color(red: 0.8, green: 0.0, blue: 0.8),
                        Color(red: 0.9, green: 0.6, blue: 0.9)
                    ],
                    startPoint: .leading,
                    endPoint: .trailing
                )
                .frame(height: 6)
                .clipShape(Capsule())
                .overlay(Capsule().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 0.5))

                HStack {
                    Text("Light")
                    Spacer()
                    Text("Moderate")
                    Spacer()
                    Text("Heavy / Severe")
                }
                .font(.system(size: 11))
                .foregroundStyle(WxGlassTheme.textMuted)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(WxGlassTheme.surfaceGrouped, in: nested)
            .overlay(nested.strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
        }
    }
}

struct RadarTransportBar: View {
    @EnvironmentObject var store: WeatherStore
    var compact: Bool = false

    @State private var exportToast: String?

    private var hasFrames: Bool {
        store.radarFrames.count > 1
    }

    private var activeFrame: DecodedRadarFrame? {
        guard store.radarFrames.indices.contains(store.activeFrameIndex) else { return nil }
        return store.radarFrames[store.activeFrameIndex]
    }

    private var currentFrameImage: NSImage? {
        activeFrame?.image ?? store.radarImage
    }

    private var exportBaseName: String {
        let loc = store.locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        let name = loc.isEmpty ? "radar" : loc
        let time = activeFrame?.validTime ?? "latest"
        return "\(name)-\(time)"
    }

    private var formattedTime: String {
        guard let frame = activeFrame else {
            return store.radarPayload?.validTime ?? "--:--"
        }
        if let d = frame.date {
            return d.formatted(date: .omitted, time: .shortened)
        }
        return frame.validTime
    }

    private func triggerToast(_ msg: String) {
        exportToast = msg
        Task {
            try? await Task.sleep(nanoseconds: 1_800_000_000)
            exportToast = nil
        }
    }

    var body: some View {
        ViewThatFits(in: .horizontal) {
            singleRowBar
            twoRowBar
        }
        .padding(.horizontal, compact ? 10 : 12)
        .padding(.vertical, compact ? 8 : 9)
        .background(WxGlassTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
    }

    private var singleRowBar: some View {
        HStack(spacing: 8) {
            playPauseButton
            stepBackwardButton
            stepForwardButton
            if hasFrames {
                timelineTicks(flexible: false)
                    .padding(.horizontal, 4)
            }
            Spacer(minLength: 8)
            timeLabel
            liveBadgeButton
            refreshIconButton
            speedToggleButton
            exportMenuButton
        }
    }

    private var twoRowBar: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                playPauseButton
                stepBackwardButton
                stepForwardButton
                if hasFrames {
                    timelineTicks(flexible: true)
                        .padding(.horizontal, 4)
                } else {
                    Spacer(minLength: 4)
                }
                timeLabel
                liveBadgeButton
            }
            HStack(spacing: 8) {
                speedToggleButton
                refreshLabeledButton
                Spacer(minLength: 8)
                exportMenuButton
            }
        }
    }

    private var playPauseButton: some View {
        Button {
            store.toggleLoop()
        } label: {
            HStack(spacing: 4) {
                Image(systemName: store.isLoopPlaying ? "pause.fill" : "play.fill")
                    .font(.system(size: 11, weight: .bold))
                Text(store.isLoopPlaying ? "Pause" : "Loop")
                    .font(.system(size: 11, weight: .semibold))
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
            }
            .foregroundStyle(store.isLoopPlaying ? WxGlassTheme.activityText : WxGlassTheme.cyan)
            .padding(.horizontal, 12)
            .frame(minHeight: 28)
            .background(
                store.isLoopPlaying ? WxGlassTheme.activityFill : WxGlassTheme.surfaceGrouped,
                in: Capsule()
            )
            .overlay(
                Capsule()
                    .strokeBorder(store.isLoopPlaying ? WxGlassTheme.activityText.opacity(0.55) : WxGlassTheme.surfaceDivider, lineWidth: 1)
            )
        }
        .buttonStyle(.plain)
        .fixedSize()
        .disabled(!hasFrames)
        .accessibilityLabel(store.isLoopPlaying ? "Pause Radar Loop" : "Play Radar Loop")
    }

    private var stepBackwardButton: some View {
        Button {
            store.stepFrameBackward()
        } label: {
            Image(systemName: "backward.frame.fill")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textSecondary)
                .frame(width: 28, height: 28)
                .background(WxGlassTheme.surfaceGrouped, in: Circle())
                .overlay(Circle().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .fixedSize()
        .disabled(!hasFrames)
        .accessibilityLabel("Previous Radar Frame")
    }

    private var stepForwardButton: some View {
        Button {
            store.stepFrameForward()
        } label: {
            Image(systemName: "forward.frame.fill")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textSecondary)
                .frame(width: 28, height: 28)
                .background(WxGlassTheme.surfaceGrouped, in: Circle())
                .overlay(Circle().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .fixedSize()
        .disabled(!hasFrames)
        .accessibilityLabel("Next Radar Frame")
    }

    private func timelineTicks(flexible: Bool) -> some View {
        HStack(spacing: 3) {
            ForEach(store.radarFrames) { f in
                let isSelected = (f.id == store.activeFrameIndex)
                Button {
                    store.seekFrame(to: f.id)
                } label: {
                    Capsule()
                        .fill(isSelected ? WxGlassTheme.cyan : (f.isLive ? WxGlassTheme.nominalGreen.opacity(0.75) : WxGlassTheme.surfaceDivider))
                        .frame(
                            minWidth: flexible ? 8 : 16,
                            maxWidth: flexible ? .infinity : 16,
                            minHeight: isSelected ? 8 : 5,
                            maxHeight: isSelected ? 8 : 5
                        )
                        .frame(minHeight: 20)
                        .contentShape(Rectangle())
                        .animation(.spring(response: 0.2, dampingFraction: 0.7), value: isSelected)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Radar Frame \(f.label)")
                .accessibilityAddTraits(isSelected ? .isSelected : [])
            }
        }
        .frame(maxWidth: flexible ? .infinity : nil)
    }

    private var timeLabel: some View {
        Text(formattedTime)
            .font(.system(size: 11, weight: .semibold, design: .monospaced))
            .foregroundStyle(WxGlassTheme.textPrimary)
            .lineLimit(1)
            .fixedSize(horizontal: true, vertical: false)
    }

    private var liveBadgeButton: some View {
        let isLive = activeFrame?.isLive ?? true
        return Button {
            store.jumpToLive()
        } label: {
            HStack(spacing: 4) {
                Circle()
                    .fill(isLive ? WxGlassTheme.nominalGreen : WxGlassTheme.cyan)
                    .frame(width: 6, height: 6)
                Text(activeFrame?.label ?? "Live")
                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    .foregroundStyle(isLive ? WxGlassTheme.nominalGreen : WxGlassTheme.cyan)
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
            }
            .padding(.horizontal, 9)
            .frame(minHeight: 28)
            .background(
                isLive ? WxGlassTheme.nominalFill : WxGlassTheme.activityFill,
                in: Capsule()
            )
            .overlay(
                Capsule().strokeBorder((isLive ? WxGlassTheme.nominalGreen : WxGlassTheme.cyan).opacity(0.42), lineWidth: 1)
            )
        }
        .buttonStyle(.plain)
        .fixedSize()
    }

    private var refreshIconButton: some View {
        Button {
            Task { await store.refreshRadar() }
        } label: {
            Group {
                if store.isRadarLoading {
                    ProgressView().controlSize(.mini)
                } else {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11, weight: .semibold))
                }
            }
            .foregroundStyle(WxGlassTheme.cyan)
            .frame(width: 28, height: 28)
            .background(WxGlassTheme.surfaceGrouped, in: Circle())
            .overlay(Circle().strokeBorder(WxGlassTheme.cyan.opacity(0.38), lineWidth: 1))
        }
        .buttonStyle(.plain)
        .fixedSize()
        .disabled(store.isRadarLoading)
        .accessibilityLabel("Refresh Radar")
        .help("Refresh radar now")
    }

    private var refreshLabeledButton: some View {
        Button {
            Task { await store.refreshRadar() }
        } label: {
            HStack(spacing: 5) {
                if store.isRadarLoading {
                    ProgressView().controlSize(.mini)
                } else {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11, weight: .semibold))
                }
                Text(store.isRadarLoading ? "Refreshing" : "Refresh")
                    .font(.system(size: 11, weight: .semibold))
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
            }
            .foregroundStyle(WxGlassTheme.cyan)
            .padding(.horizontal, 10)
            .frame(minHeight: 28)
            .background(WxGlassTheme.surfaceGrouped, in: Capsule())
            .overlay(Capsule().strokeBorder(WxGlassTheme.cyan.opacity(0.38), lineWidth: 1))
        }
        .buttonStyle(.plain)
        .fixedSize()
        .disabled(store.isRadarLoading)
        .accessibilityLabel("Refresh Radar")
        .help("Refresh radar now")
    }

    private var speedToggleButton: some View {
        let fast = (store.loopStepMs == 190)
        return Button {
            store.loopStepMs = fast ? 380 : 190
        } label: {
            Text(fast ? "2×" : "1×")
                .font(.system(size: 11, weight: .semibold))
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)
                .foregroundStyle(fast ? WxGlassTheme.activityText : WxGlassTheme.textSecondary)
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .background(fast ? WxGlassTheme.activityFill : WxGlassTheme.surfaceGrouped, in: Capsule())
                .overlay(Capsule().strokeBorder(fast ? WxGlassTheme.cyan.opacity(0.55) : WxGlassTheme.surfaceDivider, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .fixedSize()
        .accessibilityLabel("Loop Speed \(fast ? "2x" : "1x")")
    }

    private var exportMenuButton: some View {
        Menu {
            Button {
                if let img = currentFrameImage {
                    RadarExportService.copyImageToPasteboard(img)
                    triggerToast("Copied")
                }
            } label: {
                Label("Copy Frame to Clipboard", systemImage: "doc.on.doc")
            }
            .disabled(currentFrameImage == nil)

            Button {
                if let img = currentFrameImage {
                    RadarExportService.saveImageAsPNG(img, suggestedFilename: "wx-radar-\(exportBaseName)")
                }
            } label: {
                Label("Save Frame (PNG)...", systemImage: "arrow.down.doc")
            }
            .disabled(currentFrameImage == nil)

            Button {
                let images = store.radarFrames.map { $0.image }
                if !images.isEmpty {
                    let delay = Double(store.loopStepMs) / 1000.0
                    RadarExportService.exportLoopAsGIF(
                        images: images,
                        frameDelay: delay,
                        suggestedFilename: "wx-radar-loop-\(exportBaseName)"
                    )
                }
            } label: {
                Label("Export Loop (\(max(1, store.radarFrames.count))-Frame GIF)...", systemImage: "film")
            }
            .disabled(store.radarFrames.isEmpty)
        } label: {
            HStack(spacing: 4) {
                if let toast = exportToast {
                    Text(toast)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.nominalGreen)
                        .lineLimit(1)
                        .fixedSize(horizontal: true, vertical: false)
                } else {
                    Image(systemName: "square.and.arrow.up")
                        .font(.system(size: 11, weight: .semibold))
                    Text("Export")
                        .font(.system(size: 11, weight: .semibold))
                        .lineLimit(1)
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
            .foregroundStyle(exportToast != nil ? WxGlassTheme.nominalGreen : WxGlassTheme.cyan)
            .padding(.horizontal, 10)
            .frame(minHeight: 28)
            .background(WxGlassTheme.surfaceGrouped, in: Capsule())
            .overlay(Capsule().strokeBorder(WxGlassTheme.cyan.opacity(0.42), lineWidth: 1))
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help("Export radar: Copy PNG, save PNG, or export animated GIF loop")
    }
}

