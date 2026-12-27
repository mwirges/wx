import SwiftUI

struct PopoverView: View {
    @EnvironmentObject var store: WeatherStore

    private var hasConditionAlerts: Bool {
        (store.payload?.alerts ?? []).contains { ConditionBand.from(severity: $0.severity) != nil }
    }

    private var periodLimit: Int { hasConditionAlerts ? 3 : 4 }

    private var updatedSubtitle: String? {
        store.lastRefreshed.map { WxDateFormatters.formatShortTime($0) }
    }

    private var statusDotColor: Color {
        if store.errorMessage != nil {
            return WxGlassTheme.conditionRed
        }
        if let last = store.lastRefreshed, Date().timeIntervalSince(last) < 15 * 60 {
            return WxGlassTheme.nominalGreen
        }
        return WxGlassTheme.waitingText
    }

    private var currentSize: CGSize {
        WxTheme.popoverSize(for: store.menuBarFormat)
    }

    var body: some View {
        VStack(spacing: 0) {
            switch store.menuBarFormat {
            case .compact:
                compactHUD
            case .standard:
                standardHUD
            case .tactical:
                tacticalHUD
            }
        }
        .frame(width: currentSize.width, height: currentSize.height)
        .accessibilityIdentifier("wx.hud")
        .background(WxGlassTheme.surfaceCanvas)
    }

    private func popoverSection<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textHeaderMeta)
            content()
        }
    }

    // MARK: - Mode 1: Compact HUD (350 × 320, glanceable)

    private var compactHUD: some View {
        let c = store.payload?.conditions
        let isMetric = store.units == "metric"
        let tempStr = store.displayTemp
        let feelsStr: String? = {
            if isMetric, let fc = c?.feelsLikeC {
                let r = fc.rounded()
                return String(format: "%.0f°", r == 0 ? 0.0 : r)
            }
            if !isMetric, let ff = c?.feelsLikeF {
                let r = ff.rounded()
                return String(format: "%.0f°", r == 0 ? 0.0 : r)
            }
            return nil
        }()
        let sym = store.statusSymbol
        let symTint = ConditionSymbol.tint(for: sym, isNight: store.isNight)
        let desc = store.resolvedConditionDescription
        let compactPeriodCap = store.activeAlerts.isEmpty ? 3 : 2

        return VStack(spacing: 0) {
            hudTopHeader()

            sectionDivider

            ScrollView(showsIndicators: false) {
                VStack(alignment: .leading, spacing: 10) {
                    if let err = store.errorMessage {
                        hudErrorBanner(err)
                    }

                    if let leadAlert = store.activeAlerts.first {
                        let isWarn = leadAlert.isWarning
                        Button {
                            NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: isWarn ? "exclamationmark.triangle.fill" : "bolt.shield.fill")
                                    .font(.system(size: 11, weight: .bold))
                                Text(leadAlert.event)
                                    .font(.system(size: 11, weight: .semibold))
                                    .lineLimit(1)
                                Spacer(minLength: 4)
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 11, weight: .semibold))
                            }
                            .foregroundStyle(isWarn ? Color.white : WxGlassTheme.waitingText)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(isWarn ? WxGlassTheme.warningBannerFill : WxGlassTheme.waitingFill, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        }
                        .buttonStyle(.plain)
                    }

                    HStack(spacing: 10) {
                        Image(systemName: sym)
                            .font(.system(size: 32, weight: .medium))
                            .symbolRenderingMode(.hierarchical)
                            .foregroundStyle(symTint)
                            .frame(width: 38)

                        VStack(alignment: .leading, spacing: 2) {
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                Text(tempStr)
                                    .font(.system(size: 28, weight: .bold, design: .rounded))
                                    .monospacedDigit()
                                    .foregroundStyle(WxGlassTheme.textPrimary)

                                if let feels = feelsStr {
                                    let feelsPrefix = c?.feelsLikeLabel == "Wind Chill" ? "Wind Chill" : "Feels"
                                    Text("\(feelsPrefix) \(feels)")
                                        .font(.system(size: 11, weight: .medium))
                                        .foregroundStyle(WxGlassTheme.textSecondary)
                                }
                            }

                            if let desc, !desc.isEmpty {
                                Text(desc)
                                    .font(.system(size: 11.5, weight: .medium))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                                    .lineLimit(1)
                            }
                        }

                        Spacer(minLength: 0)

                        hudRefreshButton
                    }

                    sectionDivider

                    NowBlockView(compact: true, popoverMetrics: true)

                    sectionDivider

                    HourlyStripView()
                    PeriodsListView(limit: compactPeriodCap, compactRows: true)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
            }

            sectionDivider

            hudFooterBar(showRefresh: false)
        }
    }

    // MARK: - Mode 2: Standard HUD (380 × 460) — Flat sections

    private var standardHUD: some View {
        VStack(spacing: 0) {
            hudTopHeader()

            sectionDivider

            ScrollView(showsIndicators: false) {
                VStack(alignment: .leading, spacing: 12) {
                    if let err = store.errorMessage {
                        hudErrorBanner(err)
                    }

                    popoverSection("Current Conditions") {
                        NowBlockView(compact: true, popoverMetrics: true)
                    }

                    if let nc = store.nowcastPayload?.nowcast ?? store.payload?.conditions?.nowcast ?? store.payload?.nowcast,
                       (nc.isActivePrecip == true || nc.nextPrecipTime != nil || (nc.totalLiquidMm ?? 0) > 0.1) {
                        sectionDivider
                        popoverSection("Next 6 Hours") {
                            Text(nc.headline ?? "No precipitation expected")
                                .font(.system(size: 12, weight: .medium))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            if let summary = nc.summary, !summary.isEmpty {
                                Text(summary)
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                            }
                        }
                    }

                    if hasConditionAlerts {
                        sectionDivider
                        popoverSection("Active Alerts") {
                            AlertsListView(popoverMode: true)
                        }
                    }

                    sectionDivider

                    popoverSection("Forecast") {
                        HourlyStripView()
                        PeriodsListView(limit: periodLimit, compactRows: true)
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }

            sectionDivider

            hudFooterBar(showRefresh: true)
        }
    }

    // MARK: - Mode 3: Tactical HUD (410 × 540) — Flat sections

    private var tacticalHUD: some View {
        VStack(spacing: 0) {
            hudTopHeader()

            sectionDivider

            ScrollView(showsIndicators: false) {
                VStack(alignment: .leading, spacing: 12) {
                    popoverSection("Location & Units") {
                        ControlsBar(showOpenWindow: true, compact: true)
                    }

                    if !store.gridCards.isEmpty {
                        sectionDivider
                        popoverSection("Pinned Stations") {
                            PopoverGridPreviewBar()
                        }
                    }

                    if let shift = store.cpcPayload?.patternShift, shift.hasShift {
                        sectionDivider
                        Button {
                            store.selectedDeskTab = .outlooks
                            NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
                        } label: {
                            HStack(spacing: 8) {
                                Image(systemName: "exclamationmark.bubble.fill")
                                    .font(.system(size: 12))
                                    .foregroundStyle(WxGlassTheme.waitingText)
                                Text("Regime Shift: \(shift.summary)")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(WxGlassTheme.textPrimary)
                                    .lineLimit(1)
                                Spacer()
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(WxGlassTheme.cyan)
                            }
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(WxGlassTheme.waitingFill, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        }
                        .buttonStyle(.plain)
                    }

                    if let chase = store.chasePayload, chase.totalClusters > 0 {
                        Button {
                            store.selectedDeskTab = .chase
                            NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
                        } label: {
                            HStack(spacing: 8) {
                                Image(systemName: "bolt.shield.fill")
                                    .font(.system(size: 12))
                                    .foregroundStyle(WxGlassTheme.waitingText)
                                Text("Storm Chase: \(chase.totalClusters) Active Clusters")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(WxGlassTheme.textPrimary)
                                    .lineLimit(1)
                                Spacer()
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(WxGlassTheme.cyan)
                            }
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(WxGlassTheme.surfaceGrouped, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        }
                        .buttonStyle(.plain)
                    }

                    sectionDivider

                    popoverSection("Current Conditions") {
                        NowBlockView(compact: true, popoverMetrics: true)
                    }

                    if let nc = store.nowcastPayload?.nowcast ?? store.payload?.conditions?.nowcast ?? store.payload?.nowcast,
                       (nc.isActivePrecip == true || nc.nextPrecipTime != nil || (nc.totalLiquidMm ?? 0) > 0.1) {
                        sectionDivider
                        popoverSection("Next 6 Hours") {
                            Text(nc.headline ?? "No precipitation expected")
                                .font(.system(size: 12, weight: .medium))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            if let summary = nc.summary, !summary.isEmpty {
                                Text(summary)
                                    .font(.system(size: 11.5))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                            }
                        }
                    }

                    if hasConditionAlerts {
                        sectionDivider
                        popoverSection("Active Alerts") {
                            AlertsListView(popoverMode: true)
                        }
                    }

                    sectionDivider

                    popoverSection("Forecast") {
                        HourlyStripView()
                        PeriodsListView(limit: periodLimit, compactRows: true)
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }

            sectionDivider

            HStack {
                Text("NOAA · NWS · MRMS")
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(WxGlassTheme.textMuted)
                Spacer()
                if let sub = updatedSubtitle {
                    Text("Updated \(sub)")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(WxGlassTheme.surfaceNavigation)
        }
    }

    // MARK: - Shared Chrome

    private func hudTopHeader() -> some View {
        HStack(spacing: 8) {
            Circle()
                .fill(statusDotColor)
                .frame(width: 7, height: 7)

            Text(store.payload?.conditions?.location ?? "wx")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textPrimary)
                .lineLimit(1)

            Spacer(minLength: 4)

            if let sub = updatedSubtitle {
                Text(sub)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(WxGlassTheme.textMuted)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(WxGlassTheme.surfaceNavigation)
    }

    private func hudFooterBar(showRefresh: Bool) -> some View {
        HStack(spacing: 8) {
            Picker("Units", selection: $store.units) {
                Text("°F").tag("imperial")
                Text("°C").tag("metric")
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .frame(width: 64)
            .onChange(of: store.units) { _, _ in
                Task { await store.applyLocationAndUnits() }
            }

            if showRefresh {
                hudRefreshButton
            }

            Spacer(minLength: 4)

            Button {
                NotificationCenter.default.post(name: .wxOpenDeskRadar, object: nil)
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: "dot.radiowaves.left.and.right")
                        .font(.system(size: 11))
                    Text("Radar")
                        .font(.system(size: 11, weight: .semibold))
                }
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                .foregroundStyle(WxGlassTheme.cyan)
            }
            .buttonStyle(.plain)
            .help("Open Radar (⌘3)")

            Button {
                NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: "macwindow")
                        .font(.system(size: 11))
                    Text("Desk")
                        .font(.system(size: 11, weight: .semibold))
                }
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                .foregroundStyle(WxGlassTheme.cyan)
            }
            .buttonStyle(.plain)
            .help("Open Tactical (⌘1)")
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(WxGlassTheme.surfaceNavigation)
    }

    private var hudRefreshButton: some View {
        Button {
            Task { await store.refresh() }
        } label: {
            Group {
                if store.isLoading {
                    ProgressView()
                        .controlSize(.small)
                        .frame(width: 14, height: 14)
                } else {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.cyan)
                }
            }
            .padding(.horizontal, 9)
            .frame(minHeight: 28)
            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Refresh")
        .help("Refresh (⌘R)")
        .disabled(store.isLoading)
    }

    @ViewBuilder
    private func hudErrorBanner(_ err: String) -> some View {
        let shape = WxGlassTheme.nestedShape()
        HStack(spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 11))
                .foregroundStyle(WxGlassTheme.conditionRed)
            Text(err)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(WxGlassTheme.conditionRed)
                .lineLimit(2)
            Spacer(minLength: 4)
            if err == LocationManagerError.accessOffMessage {
                Button("Settings") {
                    store.openLocationSettings()
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .frame(minHeight: 28)
                .font(.system(size: 11, weight: .semibold))
                .accessibilityIdentifier("wx.open-location-settings")
            } else {
                Button("Retry") {
                    Task { await store.refresh() }
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .frame(minHeight: 28)
                .font(.system(size: 11, weight: .semibold))
                .disabled(store.isLoading)
                .accessibilityIdentifier("wx.hud.retry")
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(WxGlassTheme.conditionRed.opacity(0.12), in: shape)
        .overlay(shape.strokeBorder(WxGlassTheme.conditionRed.opacity(0.38), lineWidth: 1))
    }

    private var sectionDivider: some View {
        Rectangle()
            .fill(WxGlassTheme.surfaceDivider)
            .frame(height: 1)
    }
}

struct PopoverGridPreviewBar: View {
    @EnvironmentObject var store: WeatherStore

    private var isMetric: Bool {
        store.units == "metric"
    }

    var body: some View {
        VStack(spacing: 6) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(store.gridCards) { card in
                        let isCurrent = (store.locationInput.caseInsensitiveCompare(card.locationKey) == .orderedSame) ||
                            (store.payload?.conditions?.location?.caseInsensitiveCompare(card.displayName) == .orderedSame)

                        let tempStr: String = {
                            guard let c = card.payload?.conditions else { return "--" }
                            let t = isMetric ? c.temperatureC : c.temperatureF
                            return t.map { String(format: "%.0f°", $0) } ?? "--"
                        }()

                        let sym = ConditionSymbol.resolvedSystemName(for: card.payload)
                        let cardNight = ConditionSymbol.isNight(for: card.payload)
                        let windStr: String = {
                            guard let c = card.payload?.conditions else { return "" }
                            let w = isMetric ? c.windKph.map { String(format: "%.0f km/h", $0) } : c.windMph.map { String(format: "%.0f mph", $0) }
                            guard let w else { return "" }
                            let arrow = WeatherStore.windArrow(for: c.windDirection)
                            return "\(arrow)\(w)"
                        }()

                        let hasWarning = (card.payload?.alerts ?? []).contains { $0.isWarning }
                        let hasWatch = !hasWarning && (card.payload?.alerts ?? []).contains { $0.isWatch || $0.isAdvisory }

                        Button {
                            store.selectLocation(card.locationKey)
                        } label: {
                            VStack(alignment: .leading, spacing: 4) {
                                HStack(spacing: 4) {
                                    if isCurrent {
                                        Circle().fill(WxGlassTheme.cyan).frame(width: 5, height: 5)
                                    }
                                    Text(card.displayName)
                                        .font(.system(size: 11, weight: isCurrent ? .bold : .semibold))
                                        .foregroundStyle(isCurrent ? WxGlassTheme.cyan : WxGlassTheme.textPrimary)
                                        .lineLimit(1)
                                    Spacer(minLength: 0)
                                    if hasWarning {
                                        Circle().fill(WxGlassTheme.conditionRed).frame(width: 6, height: 6)
                                    } else if hasWatch {
                                        Circle().fill(WxGlassTheme.waitingText).frame(width: 6, height: 6)
                                    }
                                }

                                HStack(spacing: 5) {
                                    Image(systemName: sym)
                                        .font(.system(size: 12))
                                        .symbolRenderingMode(.hierarchical)
                                        .foregroundStyle(ConditionSymbol.tint(for: sym, isNight: cardNight))
                                    Text(tempStr)
                                        .font(.system(size: 13, weight: .bold, design: .rounded))
                                        .monospacedDigit()
                                        .foregroundStyle(WxGlassTheme.textPrimary)
                                    if !windStr.isEmpty {
                                        Text(windStr)
                                            .font(.system(size: 11, design: .monospaced))
                                            .foregroundStyle(WxGlassTheme.textMuted)
                                            .lineLimit(1)
                                    }
                                }
                            }
                            .padding(.horizontal, 10)
                            .padding(.vertical, 7)
                            .frame(minWidth: 140, alignment: .leading)
                            .background(
                                isCurrent ? WxGlassTheme.activityFill : WxGlassTheme.surfaceGrouped,
                                in: WxGlassTheme.nestedShape()
                            )
                            .overlay(
                                WxGlassTheme.nestedShape()
                                    .strokeBorder(
                                        isCurrent ? WxGlassTheme.cyan.opacity(0.6) : WxGlassTheme.surfaceDivider,
                                        lineWidth: 1
                                    )
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.vertical, 2)
            }

            HStack {
                Text("\(store.gridCards.count) pinned stations")
                    .font(.system(size: 11))
                    .foregroundStyle(WxGlassTheme.textMuted)
                Spacer()
                Button {
                    store.selectedDeskTab = .grid
                    NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
                } label: {
                    HStack(spacing: 3) {
                        Text("Command Grid")
                            .font(.system(size: 11, weight: .semibold))
                        Image(systemName: "chevron.right")
                            .font(.system(size: 11, weight: .semibold))
                    }
                    .foregroundStyle(WxGlassTheme.cyan)
                    .frame(minHeight: 28)
                }
                .buttonStyle(.plain)
            }
        }
    }
}
