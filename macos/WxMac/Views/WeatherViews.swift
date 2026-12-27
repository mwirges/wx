import SwiftUI

struct NowBlockView: View {
    @EnvironmentObject var store: WeatherStore
    var compact: Bool = false
    /// Popover: concise telemetry table.
    var popoverMetrics: Bool = false

    private var isMetric: Bool { store.units == "metric" }

    private var todayRangeSummary: String? {
        guard let first = store.payload?.forecast?.synopticRows(units: store.units).first else { return nil }
        var parts: [String] = []
        if let hi = first.highText { parts.append("High \(hi)") }
        if let lo = first.lowText { parts.append("Low \(lo)") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private func feelsSummary(_ c: Conditions?) -> String? {
        guard let c else { return nil }
        let temp = isMetric ? c.feelsLikeC : c.feelsLikeF
        guard let temp else { return nil }
        let rounded = temp.rounded()
        let val = String(format: "%.0f°", rounded == 0 ? 0.0 : rounded)
        return "\(c.feelsLikeLabel) \(val)"
    }

    var body: some View {
        let c = store.payload?.conditions
        let sym = store.statusSymbol
        let symTint = ConditionSymbol.tint(for: sym, isNight: store.isNight)
        let desc = store.resolvedConditionDescription
        VStack(alignment: .leading, spacing: compact ? 8 : 12) {
            if compact {
                HStack(alignment: .center, spacing: 10) {
                    Image(systemName: sym)
                        .font(.system(size: 32, weight: .medium))
                        .symbolRenderingMode(.hierarchical)
                        .foregroundStyle(symTint)

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            Text(store.displayTemp)
                                .font(.system(size: 28, weight: .bold, design: .rounded))
                                .monospacedDigit()
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            if let desc, !desc.isEmpty {
                                Text(desc)
                                    .font(.system(size: 13, weight: .medium))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                                    .lineLimit(1)
                            }
                        }
                        if let feels = feelsSummary(c) {
                            Text(feels)
                                .font(.system(size: 11.5))
                                .foregroundStyle(WxGlassTheme.textSecondary)
                                .lineLimit(1)
                        } else if let loc = c?.location {
                            Text(loc)
                                .font(.system(size: 11.5, weight: .medium))
                                .foregroundStyle(WxGlassTheme.textMuted)
                                .lineLimit(1)
                        }
                    }

                    Spacer()
                }
            } else {
                HStack(alignment: .center, spacing: 14) {
                    Image(systemName: sym)
                        .font(.system(size: 40, weight: .medium))
                        .symbolRenderingMode(.hierarchical)
                        .foregroundStyle(symTint)

                    Text(store.displayTemp)
                        .font(.system(size: 48, weight: .bold, design: .rounded))
                        .monospacedDigit()
                        .foregroundStyle(WxGlassTheme.textPrimary)

                    VStack(alignment: .leading, spacing: 3) {
                        if let desc, !desc.isEmpty {
                            Text(desc)
                                .font(.system(size: 14, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                                .lineLimit(2)
                        }
                        let metaParts = [feelsSummary(c), todayRangeSummary].compactMap { $0 }
                        if !metaParts.isEmpty {
                            Text(metaParts.joined(separator: " · "))
                                .font(.system(size: 12))
                                .monospacedDigit()
                                .foregroundStyle(WxGlassTheme.textSecondary)
                                .lineLimit(2)
                        }
                    }

                    Spacer(minLength: 0)
                }

                HStack(spacing: 6) {
                    if let loc = c?.location, !loc.isEmpty {
                        Text(loc)
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textHeaderMeta)
                            .lineLimit(1)
                    }
                    if let station = c?.station {
                        let localTime = WxDateFormatters.formatIsoShortTime(c?.observedAt)
                        let label = localTime.map { "\(station.uppercased()) · Updated \($0)" } ?? station.uppercased()
                        if c?.location?.isEmpty == false {
                            Text("·")
                                .foregroundStyle(WxGlassTheme.textMuted)
                        }
                        Text(label)
                            .font(.system(size: 11, weight: .medium, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textMuted)
                            .lineLimit(1)
                    }
                }
            }

            if popoverMetrics {
                compactReadingsTable(c)
            } else {
                deskReadingsTable(c)
            }
        }
    }

    private func readingPairs(_ c: Conditions?) -> [(left: (String, String), right: (String, String))] {
        let humStr = c?.humidityPct.map { String(format: "%.0f%%", $0) } ?? "—"
        let dpStr: String = {
            if isMetric { return c?.dewPointC.map { String(format: "%.0f°", $0) } ?? "—" }
            return c?.dewPointF.map { String(format: "%.0f°", $0) } ?? "—"
        }()
        let windStr: String = {
            let dir = c?.windDirection.map { " \($0)" } ?? ""
            if isMetric, let w = c?.windKph { return String(format: "%.0f km/h%@", w, dir) }
            if !isMetric, let w = c?.windMph { return String(format: "%.0f mph%@", w, dir) }
            return "—"
        }()
        let gustStr: String = {
            if isMetric, let g = c?.windGustKph, g > 0 { return String(format: "%.0f km/h", g) }
            if !isMetric, let g = c?.windGustMph, g > 0 { return String(format: "%.0f mph", g) }
            return "—"
        }()
        let pressureStr: String = {
            if isMetric, let p = c?.pressureHpa { return String(format: "%.0f hPa", p) }
            if !isMetric, let p = c?.pressureInhg { return String(format: "%.2f inHg", p) }
            return "—"
        }()
        let visStr: String = {
            if isMetric, let v = c?.visibilityM { return String(format: "%.1f km", v / 1000) }
            if !isMetric, let v = c?.visibilityMi { return String(format: "%.1f mi", v) }
            return "—"
        }()

        var rows: [(left: (String, String), right: (String, String))] = [
            (("Humidity", humStr), ("Dew point", dpStr)),
            (("Wind", windStr), ("Gusts", gustStr)),
            (("Pressure", pressureStr), ("Visibility", visStr))
        ]

        if let aq = c?.airQuality ?? store.payload?.airQuality,
           aq.aqi != nil || aq.uvIndex != nil {
            let aqiStr: String = {
                guard let aqi = aq.aqi else { return "—" }
                if let cat = aq.category, !cat.isEmpty { return "\(aqi), \(cat)" }
                return "\(aqi)"
            }()
            let uvStr: String = {
                guard let uv = aq.uvIndex else { return "—" }
                if let cat = aq.uvCategory, !cat.isEmpty { return String(format: "%.1f, %@", uv, cat) }
                return String(format: "%.1f", uv)
            }()
            rows.append((("Air quality", aqiStr), ("UV index", uvStr)))
        }

        return rows
    }

    @ViewBuilder
    private func deskReadingsTable(_ c: Conditions?) -> some View {
        let rows = readingPairs(c)
        VStack(spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.offset) { idx, pair in
                if idx > 0 {
                    Divider().overlay(WxGlassTheme.surfaceDivider)
                }
                HStack(spacing: 16) {
                    readingCell(label: pair.left.0, value: pair.left.1)
                    readingCell(label: pair.right.0, value: pair.right.1)
                }
                .padding(.vertical, 6)
            }
        }
    }

    @ViewBuilder
    private func compactReadingsTable(_ c: Conditions?) -> some View {
        let humStr = c?.humidityPct.map { String(format: "%.0f%%", $0) } ?? "—"
        let dpStr: String = {
            if isMetric { return c?.dewPointC.map { String(format: "%.0f°", $0) } ?? "—" }
            return c?.dewPointF.map { String(format: "%.0f°", $0) } ?? "—"
        }()
        let windStr: String = {
            let dir = c?.windDirection.map { " \($0)" } ?? ""
            if isMetric {
                if let w = c?.windKph {
                    if let g = c?.windGustKph, g > 0 { return String(format: "%.0fG%.0f km/h%@", w, g, dir) }
                    return String(format: "%.0f km/h%@", w, dir)
                } else if let g = c?.windGustKph, g > 0 {
                    return String(format: "G%.0f km/h", g)
                }
            } else {
                if let w = c?.windMph {
                    if let g = c?.windGustMph, g > 0 { return String(format: "%.0fG%.0f mph%@", w, g, dir) }
                    return String(format: "%.0f mph%@", w, dir)
                } else if let g = c?.windGustMph, g > 0 {
                    return String(format: "G%.0f mph", g)
                }
            }
            return "—"
        }()
        let fourthPair: (String, String) = {
            if isMetric, let p = c?.pressureHpa { return ("Pressure", String(format: "%.0f hPa", p)) }
            if !isMetric, let p = c?.pressureInhg { return ("Pressure", String(format: "%.2f inHg", p)) }
            if isMetric, let v = c?.visibilityM { return ("Visibility", String(format: "%.1f km", v / 1000)) }
            if !isMetric, let v = c?.visibilityMi { return ("Visibility", String(format: "%.1f mi", v)) }
            return ("Pressure", "—")
        }()

        VStack(spacing: 0) {
            HStack(spacing: 12) {
                readingCell(label: "Humidity", value: humStr, compact: true)
                readingCell(label: "Dew point", value: dpStr, compact: true)
            }
            .padding(.vertical, 5)
            Divider().overlay(WxGlassTheme.surfaceDivider)
            HStack(spacing: 12) {
                readingCell(label: "Wind", value: windStr, compact: true)
                readingCell(label: fourthPair.0, value: fourthPair.1, compact: true)
            }
            .padding(.vertical, 5)
        }
    }

    private func readingCell(label: String, value: String, compact: Bool = false) -> some View {
        HStack(spacing: 6) {
            Text(label)
                .font(.system(size: compact ? 11 : 12))
                .foregroundStyle(WxGlassTheme.textSecondary)
                .lineLimit(1)
            Spacer(minLength: 4)
            Text(value)
                .font(.system(size: compact ? 11 : 12, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(WxGlassTheme.textPrimary)
                .lineLimit(1)
                .minimumScaleFactor(0.85)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct MetricChip: View {
    let label: String
    let value: String
    var symbol: String? = nil

    var body: some View {
        WxSensorCapsule(label: label, value: value, symbol: symbol, compact: true)
    }
}

struct FlowMetrics<Content: View>: View {
    var isPopover: Bool = false
    @ViewBuilder var content: Content

    var body: some View {
        if isPopover {
            LazyVGrid(
                columns: [GridItem(.flexible(), spacing: 6), GridItem(.flexible(), spacing: 6), GridItem(.flexible(), spacing: 6)],
                alignment: .leading,
                spacing: 6
            ) {
                content
            }
        } else {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 102), spacing: 7)], alignment: .leading, spacing: 7) {
                content
            }
        }
    }
}

struct PeriodsListView: View {
    @EnvironmentObject var store: WeatherStore
    var limit: Int?
    /// Popover: fixed rows, no disclosure.
    var compactRows: Bool = false

    var body: some View {
        let cap = limit ?? Int.max
        let allRows = store.payload?.forecast?.synopticRows(units: store.units) ?? []
        let rows = Array(allRows.prefix(cap))
        let allTemps = allRows.flatMap { [$0.lowValue, $0.highValue].compactMap { $0 } }
        let weekMin = allTemps.min() ?? 40
        let weekMax = max(weekMin + 1, allTemps.max() ?? 80)

        if rows.isEmpty {
            EmptyView()
        } else {
            VStack(alignment: .leading, spacing: compactRows ? 4 : 6) {
                ForEach(rows) { row in
                    if compactRows {
                        rowSummary(row, weekMin: weekMin, weekMax: weekMax, compact: true)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 5)
                            .background(WxGlassTheme.surfaceGrouped, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                    } else {
                        DisclosureGroup {
                            VStack(alignment: .leading, spacing: 6) {
                                periodDetailBlock(row.primaryPeriod, heading: row.secondaryPeriod != nil ? row.primaryPeriod.name : nil)
                                if let night = row.secondaryPeriod {
                                    Divider().overlay(WxGlassTheme.surfaceDivider)
                                    periodDetailBlock(night, heading: night.name)
                                }
                            }
                            .padding(.vertical, 4)
                        } label: {
                            rowSummary(row, weekMin: weekMin, weekMax: weekMax, compact: false)
                        }
                        .tint(WxGlassTheme.cyan)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(WxGlassTheme.surfaceGrouped, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func rowSummary(_ row: SynopticForecastRow, weekMin: Double, weekMax: Double, compact: Bool) -> some View {
        let p = row.primaryPeriod
        HStack(spacing: compact ? 6 : 8) {
            Image(systemName: periodSymbol(p))
                .font(.system(size: compact ? 11.5 : 13, weight: .medium))
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(periodTint(p))
                .frame(width: compact ? 16 : 18)

            Text(row.name)
                .font(.system(size: compact ? 12 : 13.5, weight: .semibold, design: .rounded))
                .foregroundStyle(WxGlassTheme.textPrimary)
                .lineLimit(1)
                .minimumScaleFactor(0.82)
                .frame(maxWidth: .infinity, alignment: .leading)

            if let pop = row.precipPct, pop > 0 {
                HStack(spacing: 2) {
                    Image(systemName: "drop.fill")
                        .font(.system(size: 11))
                    Text(String(format: "%.0f%%", pop))
                        .font(.system(size: 11, weight: .semibold))
                        .monospacedDigit()
                }
                .foregroundStyle(WxGlassTheme.activityText)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(WxGlassTheme.activityFill, in: Capsule())
            }

            switch row.kind {
            case .paired:
                Text(row.lowText ?? "—")
                    .font(.system(size: compact ? 11.5 : 12.5, weight: .semibold))
                    .monospacedDigit()
                    .foregroundStyle(WxGlassTheme.textMuted)
                    .frame(width: compact ? 28 : 30, alignment: .trailing)

                if let lo = row.lowValue, let hi = row.highValue {
                    WxThermalRangeBar(
                        dayLow: min(lo, hi),
                        dayHigh: max(lo, hi),
                        weekMin: weekMin,
                        weekMax: weekMax
                    )
                    .frame(width: compact ? 46 : 56)
                }

                Text(row.highText ?? "—")
                    .font(.system(size: compact ? 12.5 : 14, weight: .bold))
                    .monospacedDigit()
                    .foregroundStyle(WxGlassTheme.textPrimary)
                    .frame(width: compact ? 30 : 32, alignment: .trailing)

            case .nightOnly:
                HStack(spacing: 4) {
                    Text("Low")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.periwinkle)
                    Text(row.lowText ?? "—")
                        .font(.system(size: compact ? 12 : 13.5, weight: .bold))
                        .monospacedDigit()
                        .foregroundStyle(WxGlassTheme.textPrimary)
                }
                .padding(.horizontal, compact ? 7 : 9)
                .padding(.vertical, 2)
                .background(WxGlassTheme.periwinkle.opacity(0.12), in: Capsule())
                .overlay(Capsule().strokeBorder(WxGlassTheme.periwinkle.opacity(0.32), lineWidth: 0.8))

            case .dayOnly:
                HStack(spacing: 4) {
                    Text("High")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.gold)
                    Text(row.highText ?? "—")
                        .font(.system(size: compact ? 12 : 13.5, weight: .bold))
                        .monospacedDigit()
                        .foregroundStyle(WxGlassTheme.textPrimary)
                }
                .padding(.horizontal, compact ? 7 : 9)
                .padding(.vertical, 2)
                .background(WxGlassTheme.gold.opacity(0.12), in: Capsule())
                .overlay(Capsule().strokeBorder(WxGlassTheme.gold.opacity(0.32), lineWidth: 0.8))
            }

            if !compact, let blurb = row.shortDescription, !blurb.isEmpty {
                Text(blurb)
                    .font(.system(size: 11))
                    .foregroundStyle(WxGlassTheme.textSecondary)
                    .lineLimit(1)
                    .frame(maxWidth: 110, alignment: .trailing)
            }
        }
    }

    @ViewBuilder
    private func periodDetailBlock(_ p: Period, heading: String?) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            if let heading {
                Text(heading)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WxGlassTheme.textMuted)
            }
            if let detail = p.detailedDescription {
                Text(detail)
                    .font(.system(size: 12))
                    .foregroundStyle(WxGlassTheme.textSecondary)
                    .padding(.vertical, 1)
            }
            HStack(spacing: 12) {
                if let pop = p.probabilityOfPrecipitation {
                    Label(String(format: "Precip %.0f%%", pop), systemImage: "drop.fill")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.activityText)
                }
                if let wind = windSummary(p) {
                    Label(wind, systemImage: "wind")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }
                if let dp = p.dewPointF, store.units != "metric" {
                    Text("Dew Point \(Int(dp))°")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(WxGlassTheme.textMuted)
                } else if let dp = p.dewPointC, store.units == "metric" {
                    Text("Dew Point \(Int(dp))°")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(WxGlassTheme.textMuted)
                }
            }
        }
    }

    private func periodSymbol(_ p: Period) -> String {
        ConditionSymbol.periodSymbol(for: p)
    }

    private func periodTint(_ p: Period) -> Color {
        ConditionSymbol.tint(for: periodSymbol(p), isNight: !p.resolvedIsDaytime)
    }

    private func windSummary(_ p: Period) -> String? {
        let dir = p.windDirection ?? ""
        if store.units == "metric", let w = p.windKph {
            return String(format: "%.0f km/h %@", w, dir).trimmingCharacters(in: .whitespaces)
        } else if let w = p.windMph {
            return String(format: "%.0f mph %@", w, dir).trimmingCharacters(in: .whitespaces)
        }
        return nil
    }
}

struct AlertsListView: View {
    @EnvironmentObject var store: WeatherStore
    var popoverMode: Bool = false

    var body: some View {
        let alerts = store.payload?.alerts ?? []
        let withBand: [(Alert, ConditionBand)] = alerts.compactMap { a in
            guard let b = ConditionBand.from(severity: a.severity) else { return nil }
            return (a, b)
        }
        if withBand.isEmpty {
            EmptyView()
        } else if popoverMode {
            let shown = Array(withBand.prefix(1))
            let extra = withBand.count - shown.count
            VStack(alignment: .leading, spacing: 8) {
                ForEach(shown, id: \.0.id) { item in
                    compactRow(alert: item.0, band: item.1, badgeSize: 88)
                }
                if extra > 0 {
                    Button {
                        NotificationCenter.default.post(name: .wxOpenDeskWindow, object: nil)
                    } label: {
                        Text("+\(extra) more in Desk")
                            .font(.system(size: 11.5, weight: .semibold, design: .rounded))
                            .foregroundStyle(WxGlassTheme.cyan)
                    }
                    .buttonStyle(.plain)
                }
            }
        } else {
            WxGlassCard(title: "Active Alerts", tag: "\(withBand.count)", accent: WxGlassTheme.conditionRed) {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(withBand, id: \.0.id) { item in
                        DisclosureGroup {
                            VStack(alignment: .leading, spacing: 6) {
                                if let d = item.0.description {
                                    Text(d)
                                        .font(.system(size: 11.5))
                                        .foregroundStyle(WxGlassTheme.textPrimary)
                                }
                                if let i = item.0.instruction {
                                    Text(i)
                                        .font(.system(size: 11.5))
                                        .foregroundStyle(WxGlassTheme.textSecondary)
                                }
                            }
                            .padding(.top, 4)
                        } label: {
                            compactRow(alert: item.0, band: item.1, badgeSize: 96)
                        }
                        .tint(WxGlassTheme.periwinkle)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func compactRow(alert: Alert, band: ConditionBand, badgeSize: CGFloat) -> some View {
        let alertColor = (band == .red ? WxGlassTheme.conditionRed : WxGlassTheme.gold)
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)

        HStack(alignment: .center, spacing: 10) {
            ConditionPanel(band: band, size: badgeSize)
            VStack(alignment: .leading, spacing: 3) {
                Text(alert.event.uppercased())
                    .font(.system(size: 12, weight: .bold, design: .rounded))
                    .foregroundStyle(alertColor)
                    .lineLimit(1)
                if let h = alert.headline {
                    Text(h)
                        .font(.system(size: 11.5))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                        .lineLimit(popoverMode ? 1 : 2)
                } else if let exp = alert.expires {
                    Text("Expires \(WxDateFormatters.formatIsoShortTime(exp) ?? exp)")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(WxGlassTheme.textMuted)
                        .lineLimit(1)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(9)
        .background(alertColor.opacity(0.10), in: shape)
        .overlay(shape.strokeBorder(alertColor.opacity(0.42), lineWidth: 0.9))
    }
}

struct ControlsBar: View {
    @EnvironmentObject var store: WeatherStore
    var showOpenWindow: Bool = false
    var compact: Bool = false

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            if compact {
                LocationBarView(isHUD: true)

                HStack(spacing: 6) {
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

                    refreshButton

                    Spacer(minLength: 4)

                    if showOpenWindow {
                        openRadarButton
                        openDeskButton
                    }
                }
            } else {
                HStack(spacing: 6) {
                    LocationBarView()

                    Picker("Units", selection: $store.units) {
                        Text("°F").tag("imperial")
                        Text("°C").tag("metric")
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .frame(width: 72)
                    .onChange(of: store.units) { _, _ in
                        Task { await store.applyLocationAndUnits() }
                    }

                    refreshButton

                    if showOpenWindow {
                        openRadarButton
                        openDeskButton
                    }
                }
            }

            if !store.favorites.isEmpty {
                FavoritesQuickBarView()
            }

            if let err = store.errorMessage {
                if err == LocationManagerError.accessOffMessage {
                    locationAccessOffNotice
                } else {
                    Text(err)
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(WxGlassTheme.conditionRed)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityElement(children: .ignore)
                        .accessibilityIdentifier("wx.location-alert")
                        .accessibilityLabel(err)
                }
            } else if let warn = store.payload?.warning, !warn.isEmpty {
                Text(warn)
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(WxGlassTheme.waitingText)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private var locationAccessOffNotice: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(LocationManagerError.accessOffMessage)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(WxGlassTheme.conditionRed)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityElement(children: .ignore)
                .accessibilityIdentifier("wx.location-denied")
                .accessibilityLabel(LocationManagerError.accessOffMessage)
            Button {
                store.openLocationSettings()
            } label: {
                Text("Open Location Services Settings")
                    .font(.system(size: 11, weight: .semibold))
                    .underline()
                    .foregroundStyle(WxGlassTheme.cyan)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("wx.open-location-settings")
            .accessibilityLabel("Open Location Services Settings")
        }
    }

    private var refreshButton: some View {
        Button {
            Task { await store.refreshActiveSurface() }
        } label: {
            Group {
                if store.isLoading {
                    ProgressView()
                        .controlSize(.small)
                        .frame(width: 14, height: 14)
                } else {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(WxGlassTheme.cyan)
                }
            }
            .padding(.horizontal, 10)
            .frame(minHeight: 28)
            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Refresh")
        .help("Refresh (⌘R)")
        .disabled(store.isLoading)
    }

    private var openRadarButton: some View {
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
    }

    private var openDeskButton: some View {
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
}

func wxPeriodSymbol(_ p: Period) -> String {
    ConditionSymbol.periodSymbol(for: p)
}

/// One horizontal hour row. Draws nothing when hourly data is missing.
struct HourlyStripView: View {
    @EnvironmentObject var store: WeatherStore

    var body: some View {
        let hours = store.payload?.forecast?.activeHourlyPeriods() ?? []
        if hours.isEmpty {
            EmptyView()
        } else {
            Group {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 7) {
                        ForEach(hours) { p in
                            hourCell(p)
                        }
                    }
                    .padding(.horizontal, 2)
                }
                .frame(height: 68)
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("wx.hourly.strip")
            .accessibilityLabel(hours.map { "\(hourLabel($0)) \(tempText($0))" }.joined(separator: ", "))
        }
    }

    private func hourCell(_ p: Period) -> some View {
        let hour = hourLabel(p)
        let temp = tempText(p)
        let sym = wxPeriodSymbol(p)
        let iconTint = ConditionSymbol.tint(for: sym, isNight: !p.resolvedIsDaytime)

        return VStack(spacing: 3) {
            Text(hour)
                .font(.system(size: 11, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(WxGlassTheme.textSecondary)
            Image(systemName: sym)
                .font(.system(size: 13, weight: .medium))
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(iconTint)
            Text(temp)
                .font(.system(size: 12, weight: .bold))
                .monospacedDigit()
                .foregroundStyle(WxGlassTheme.textPrimary)
            if let pop = p.probabilityOfPrecipitation, pop > 0 {
                Text(String(format: "%.0f%%", pop))
                    .font(.system(size: 11, weight: .semibold))
                    .monospacedDigit()
                    .foregroundStyle(WxGlassTheme.activityText)
            }
        }
        .frame(minWidth: 50)
        .padding(.vertical, 6)
        .padding(.horizontal, 5)
        .background(WxGlassTheme.surfaceGrouped, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(hour) \(temp)")
    }

    private func hourLabel(_ p: Period) -> String {
        p.formattedHourLabel
    }

    private func tempText(_ p: Period) -> String {
        p.formattedTemperature(units: store.units)
    }
}
