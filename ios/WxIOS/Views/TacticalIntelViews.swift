import SwiftUI

// MARK: - Climate Normals & Records View

struct ClimateView: View {
    @EnvironmentObject private var store: IOSStore

    var body: some View {
        ScrollView(showsIndicators: false) {
            VStack(alignment: .leading, spacing: 14) {
                if store.climateLoading {
                    loadingCard("Loading NOAA 30-year climate normals…")
                }

                if let error = store.climateError, !error.isEmpty {
                    WxErrorBanner(message: error) {
                        await store.loadClimate()
                    }
                }

                if let report = store.climate?.climate {
                    climateHeader(report)

                    if let dep = report.departure {
                        departureCard(dep)
                    }

                    if let today = report.todayNormals {
                        todayNormalsCard(today, period: report.normalsPeriod)
                    }

                    if let records = report.records {
                        recordsCard(records)
                    }

                    if let monthly = report.monthlyNormals {
                        monthlyCard(monthly)
                    }
                } else if !store.climateLoading && store.climateError == nil {
                    emptyCard("No climate report loaded yet.", actionTitle: "Load Climate") {
                        await store.loadClimate()
                    }
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 6)
            .padding(.bottom, 8)
            .accessibilityElement(children: .contain)
        }
        .refreshable {
            await store.refreshVisible()
        }
        .wxDockScrollClearance()
        .accessibilityIdentifier("climate.root")
    }

    private func climateHeader(_ report: ClimateReportDTO) -> some View {
        let station = [report.stationId, report.stationName]
            .compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")

        return WxGlassCard(
            title: "NOAA Climate Normals",
            tag: report.normalsPeriod ?? "1991–2020",
            accent: WxGlassTheme.cyan
        ) {
            VStack(alignment: .leading, spacing: 4) {
                Text(report.location ?? store.place)
                    .font(.system(size: 16, weight: .bold, design: .rounded))
                    .foregroundStyle(WxGlassTheme.textPrimary)
                if !station.isEmpty {
                    Text(station)
                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }
            }
        }
    }

    private func departureCard(_ dep: ClimateDepartureDTO) -> some View {
        let isWarm = (dep.departureCurrentF ?? dep.departureCurrentC ?? 0) >= 0
        let accent = isWarm ? WxGlassTheme.gold : WxGlassTheme.cyan
        return WxGlassCard(title: "Observed Departure", tag: "ANOMALY", accent: accent) {
            VStack(alignment: .leading, spacing: 6) {
                if let summary = dep.summary, !summary.isEmpty {
                    Text(summary)
                        .font(.system(size: 15, weight: .bold, design: .rounded))
                        .foregroundStyle(accent)
                }
                if let obs = formatTemp(f: dep.observedCurrentF, c: dep.observedCurrentC) {
                    Text("Current observed: \(obs)")
                        .font(.system(size: 12.5))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }
            }
        }
    }

    private func todayNormalsCard(_ n: DailyNormalsDTO, period: String?) -> some View {
        WxGlassCard(title: "Today's Normals", tag: period ?? "30-YR", accent: WxGlassTheme.cyan) {
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                WxSensorCapsule(
                    label: "Normal High",
                    value: formatTemp(f: n.normalHighF, c: n.normalHighC) ?? "—",
                    symbol: "thermometer.sun.fill",
                    accent: WxGlassTheme.gold,
                    compact: true
                )
                WxSensorCapsule(
                    label: "Normal Low",
                    value: formatTemp(f: n.normalLowF, c: n.normalLowC) ?? "—",
                    symbol: "thermometer.snowflake",
                    accent: WxGlassTheme.periwinkle,
                    compact: true
                )
                WxSensorCapsule(
                    label: "Daily Mean",
                    value: formatTemp(f: n.normalMeanF, c: n.normalMeanC) ?? "—",
                    symbol: "thermometer.medium",
                    accent: WxGlassTheme.cyan,
                    compact: true
                )
                WxSensorCapsule(
                    label: "Normal Precip",
                    value: formatPrecip(inches: n.normalPrecipIn, mm: n.normalPrecipMm),
                    symbol: "drop.fill",
                    accent: WxGlassTheme.cyanSoft,
                    compact: true
                )
            }
        }
    }

    private func recordsCard(_ r: DailyRecordsDTO) -> some View {
        WxGlassCard(
            title: "Daily Station Records",
            tag: r.periodOfRecord ?? "EXTREMES",
            accent: WxGlassTheme.gold
        ) {
            VStack(spacing: 8) {
                if let rec = r.recordHigh {
                    recordRow("Record High", value: formatTemp(f: rec.valueF, c: rec.valueC) ?? "—", years: rec.years, color: WxGlassTheme.conditionRed)
                }
                if let rec = r.recordLow {
                    recordRow("Record Low", value: formatTemp(f: rec.valueF, c: rec.valueC) ?? "—", years: rec.years, color: WxGlassTheme.cyan)
                }
                if let rec = r.coldestHigh {
                    recordRow("Coldest High", value: formatTemp(f: rec.valueF, c: rec.valueC) ?? "—", years: rec.years, color: WxGlassTheme.periwinkle)
                }
                if let rec = r.warmestLow {
                    recordRow("Warmest Low", value: formatTemp(f: rec.valueF, c: rec.valueC) ?? "—", years: rec.years, color: WxGlassTheme.amber)
                }
                if let rec = r.recordPrecip {
                    recordRow("Record Precip", value: formatPrecip(inches: rec.valueIn, mm: rec.valueMm), years: rec.years, color: WxGlassTheme.cyanSoft)
                }
            }
        }
    }

    private func recordRow(_ label: String, value: String, years: [Int]?, color: Color) -> some View {
        let yearsText = (years ?? []).map(String.init).joined(separator: ", ")
        return HStack {
            Text(label)
                .font(.system(size: 13, weight: .semibold, design: .rounded))
                .foregroundStyle(WxGlassTheme.textSecondary)
            Spacer()
            if !yearsText.isEmpty {
                Text(yearsText)
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundStyle(WxGlassTheme.textMuted)
            }
            Text(value)
                .font(.system(size: 14, weight: .bold, design: .rounded))
                .foregroundStyle(color)
                .frame(minWidth: 52, alignment: .trailing)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background(Color.white.opacity(0.05), in: WxGlassTheme.nestedShape())
    }

    private func monthlyCard(_ m: MonthlyNormalsDTO) -> some View {
        WxGlassCard(title: "\(m.monthName ?? "Monthly") Normals", tag: "MONTHLY", accent: WxGlassTheme.periwinkle) {
            HStack(spacing: 10) {
                WxSensorCapsule(
                    label: "Avg High",
                    value: formatTemp(f: m.normalAvgHighF, c: m.normalAvgHighC) ?? "—",
                    accent: WxGlassTheme.gold,
                    compact: true
                )
                WxSensorCapsule(
                    label: "Avg Low",
                    value: formatTemp(f: m.normalAvgLowF, c: m.normalAvgLowC) ?? "—",
                    accent: WxGlassTheme.periwinkle,
                    compact: true
                )
                WxSensorCapsule(
                    label: "Total Precip",
                    value: formatPrecip(inches: m.normalTotalPrecipIn, mm: m.normalTotalPrecipMm),
                    accent: WxGlassTheme.cyan,
                    compact: true
                )
            }
        }
    }

    private func formatTemp(f: Double?, c: Double?) -> String? {
        let txt = IOSFormat.temperature(f: f, c: c, units: store.units)
        return txt == "—" ? nil : txt
    }

    private func formatPrecip(inches: Double?, mm: Double?) -> String {
        if store.units == "metric", let mm {
            return String(format: "%.1f mm", mm)
        }
        if let inches {
            return String(format: "%.2f in", inches)
        }
        if let mm {
            return String(format: "%.1f mm", mm)
        }
        return "—"
    }
}

// MARK: - Outlooks (CPC Long-Range + WFO AFD/HWO Briefing) View

struct OutlooksView: View {
    @EnvironmentObject private var store: IOSStore

    var body: some View {
        ScrollView(showsIndicators: false) {
            VStack(alignment: .leading, spacing: 14) {
                if store.outlooksLoading {
                    loadingCard("Syncing CPC outlooks & WFO briefing…")
                }

                if let error = store.outlooksError, !error.isEmpty {
                    WxErrorBanner(message: error) {
                        await store.loadOutlooksAndBriefing()
                    }
                }

                if let cpc = store.cpcOutlook {
                    cpcSection(cpc)
                }

                if let briefingError = store.briefingError, !briefingError.isEmpty {
                    WxErrorBanner(message: briefingError) {
                        await store.loadOutlooksAndBriefing()
                    }
                }

                if let briefing = store.briefing {
                    briefingSection(briefing)
                }

                if store.cpcOutlook == nil && store.briefing == nil && !store.outlooksLoading && store.outlooksError == nil {
                    emptyCard("No outlooks or briefings loaded yet.", actionTitle: "Load Outlooks") {
                        await store.loadOutlooksAndBriefing()
                    }
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 6)
            .padding(.bottom, 8)
            .accessibilityElement(children: .contain)
        }
        .refreshable {
            await store.refreshVisible()
        }
        .wxDockScrollClearance()
        .accessibilityIdentifier("outlooks.root")
    }

    @ViewBuilder
    private func cpcSection(_ cpc: CPCPayloadDTO) -> some View {
        WxGlassCard(
            title: "CPC Long-Range Outlook",
            tag: cpc.drought?.status ?? "NOAA.CPC",
            accent: WxGlassTheme.gold
        ) {
            VStack(alignment: .leading, spacing: 10) {
                if cpc.patternShift.hasShift || !cpc.patternShift.summary.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 6) {
                            Image(systemName: "bolt.horizontal.fill")
                                .font(.system(size: 12, weight: .bold))
                                .foregroundStyle(WxGlassTheme.gold)
                            Text("Pattern Shift")
                                .font(.system(size: 13, weight: .bold, design: .rounded))
                                .foregroundStyle(WxGlassTheme.gold)
                            if let conf = cpc.patternShift.confidence, !conf.isEmpty {
                                Text(conf.uppercased())
                                    .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 2)
                                    .background(Color.white.opacity(0.08), in: Capsule())
                            }
                        }
                        Text(cpc.patternShift.summary)
                            .font(.system(size: 12.5))
                            .foregroundStyle(WxGlassTheme.textPrimary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(10)
                    .background(WxGlassTheme.gold.opacity(0.10), in: WxGlassTheme.nestedShape())
                }

                ForEach(cpc.outlooks) { item in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text(item.horizon)
                                .font(.system(size: 14, weight: .bold, design: .rounded))
                                .foregroundStyle(WxGlassTheme.cyan)
                            Spacer()
                            Text("\(shortDate(item.startDate)) – \(shortDate(item.endDate))")
                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textMuted)
                        }
                        HStack(spacing: 8) {
                            WxSensorCapsule(
                                label: "Temp",
                                value: "\(item.tempCategory) \(Int(item.tempProbability.rounded()))%",
                                symbol: "thermometer.medium",
                                accent: item.tempCategory.lowercased().contains("above") ? WxGlassTheme.amber : WxGlassTheme.cyan,
                                compact: true
                            )
                            WxSensorCapsule(
                                label: "Precip",
                                value: "\(item.precipCategory) \(Int(item.precipProbability.rounded()))%",
                                symbol: "cloud.rain.fill",
                                accent: item.precipCategory.lowercased().contains("above") ? WxGlassTheme.nominalGreen : WxGlassTheme.gold,
                                compact: true
                            )
                        }
                    }
                    .padding(10)
                    .background(Color.white.opacity(0.05), in: WxGlassTheme.nestedShape())
                }
            }
        }
    }

    @ViewBuilder
    private func briefingSection(_ briefing: BriefingPayloadDTO) -> some View {
        if let hwo = briefing.hwo {
            WxGlassCard(
                title: "Hazardous Weather Outlook",
                tag: "WFO \(hwo.wfo)",
                accent: hwo.noHazards ? WxGlassTheme.nominalGreen : WxGlassTheme.gold
            ) {
                VStack(alignment: .leading, spacing: 10) {
                    if hwo.noHazards {
                        Label("No hazardous weather expected.", systemImage: "checkmark.shield.fill")
                            .font(.system(size: 13.5, weight: .semibold, design: .rounded))
                            .foregroundStyle(WxGlassTheme.nominalGreen)
                    }
                    briefingTextBlock("Day 1", hwo.day1)
                    briefingTextBlock("Days 2–7", hwo.days2To7)
                    briefingTextBlock("Spotter Info", hwo.spotter)
                }
            }
        }

        if let afd = briefing.afd {
            WxGlassCard(
                title: "Area Forecast Discussion",
                tag: "WFO \(afd.wfo)",
                accent: WxGlassTheme.cyan
            ) {
                VStack(alignment: .leading, spacing: 10) {
                    briefingTextBlock("Key Messages", afd.keyMessages)
                    briefingTextBlock("Synopsis", afd.synopsis)
                    briefingTextBlock("Short Term", afd.shortTerm)
                    briefingTextBlock("Long Term", afd.longTerm)
                    briefingTextBlock("Aviation", afd.aviation)
                    if let forecaster = afd.forecaster, !forecaster.isEmpty {
                        Text("Forecaster: \(forecaster)")
                            .font(.system(size: 11.5, weight: .medium, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textMuted)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func briefingTextBlock(_ title: String, _ text: String?) -> some View {
        if let trimmed = text?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Text(title.uppercased())
                    .font(.system(size: 10.5, weight: .bold, design: .rounded))
                    .foregroundStyle(WxGlassTheme.cyanSoft)
                Text(trimmed)
                    .font(.system(size: 12.5))
                    .foregroundStyle(WxGlassTheme.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.white.opacity(0.05), in: WxGlassTheme.nestedShape())
        }
    }

    private func shortDate(_ iso: String) -> String {
        guard let d = WxPublishISO.date(iso) else { return iso }
        let fmt = DateFormatter()
        fmt.dateFormat = "MMM d"
        return fmt.string(from: d)
    }
}

// MARK: - Upper-Air Sounding & Convective Indices View

struct SoundingView: View {
    @EnvironmentObject private var store: IOSStore

    var body: some View {
        ScrollView(showsIndicators: false) {
            VStack(alignment: .leading, spacing: 14) {
                if store.soundingLoading {
                    loadingCard("Fetching upper-air radiosonde sounding…")
                }

                if let error = store.soundingError, !error.isEmpty {
                    WxErrorBanner(message: error) {
                        await store.loadSounding()
                    }
                }

                if let snd = store.sounding?.sounding {
                    soundingHeader(snd)
                    if let idx = snd.indices {
                        indicesCard(idx)
                    }
                    if let levels = snd.levels, !levels.isEmpty {
                        levelsCard(levels)
                    }
                } else if !store.soundingLoading && store.soundingError == nil {
                    emptyCard("No upper-air sounding loaded yet.", actionTitle: "Load Sounding") {
                        await store.loadSounding()
                    }
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 6)
            .padding(.bottom, 8)
            .accessibilityElement(children: .contain)
        }
        .refreshable {
            await store.refreshVisible()
        }
        .wxDockScrollClearance()
        .accessibilityIdentifier("sounding.root")
    }

    private func soundingHeader(_ snd: SoundingReportDTO) -> some View {
        let risk = snd.indices?.convectiveRisk ?? "SOUNDING"
        let accent: Color = {
            let u = risk.uppercased()
            if u.contains("HIGH") || u.contains("EXTREME") || u.contains("TORNADO") { return WxGlassTheme.conditionRed }
            if u.contains("MODERATE") || u.contains("ENH") || u.contains("SUPERCELL") { return WxGlassTheme.gold }
            return WxGlassTheme.cyan
        }()

        return WxGlassCard(
            title: "Upper-Air Sounding",
            tag: snd.stationId ?? snd.provider ?? "RAOB",
            accent: accent
        ) {
            VStack(alignment: .leading, spacing: 6) {
                Text(snd.stationName ?? snd.location ?? store.place)
                    .font(.system(size: 16, weight: .bold, design: .rounded))
                    .foregroundStyle(WxGlassTheme.textPrimary)

                if let summary = snd.indices?.instabilitySummary, !summary.isEmpty {
                    Text(summary)
                        .font(.system(size: 13.5, weight: .semibold, design: .rounded))
                        .foregroundStyle(accent)
                }

                if let shear = snd.indices?.shearSummary, !shear.isEmpty {
                    Text(shear)
                        .font(.system(size: 12.5))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                }
            }
        }
    }

    private func indicesCard(_ idx: ConvectiveIndicesDTO) -> some View {
        WxGlassCard(title: "Convective Indices", tag: idx.convectiveRisk ?? "THERMO", accent: WxGlassTheme.gold) {
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                WxSensorCapsule(
                    label: "SBCAPE",
                    value: idx.sbcapeJkg.map { String(format: "%.0f J/kg", $0) } ?? "—",
                    accent: (idx.sbcapeJkg ?? 0) >= 1500 ? WxGlassTheme.conditionRed : WxGlassTheme.gold,
                    compact: true
                )
                WxSensorCapsule(
                    label: "MLCAPE",
                    value: idx.mlcapeJkg.map { String(format: "%.0f J/kg", $0) } ?? "—",
                    accent: (idx.mlcapeJkg ?? 0) >= 1000 ? WxGlassTheme.amber : WxGlassTheme.cyan,
                    compact: true
                )
                WxSensorCapsule(
                    label: "SBCIN",
                    value: idx.sbcinJkg.map { String(format: "%.0f J/kg", $0) } ?? "—",
                    accent: WxGlassTheme.periwinkle,
                    compact: true
                )
                WxSensorCapsule(
                    label: "0-6km Shear",
                    value: idx.bulkShear06Kt.map { String(format: "%.0f kt", $0) } ?? "—",
                    accent: (idx.bulkShear06Kt ?? 0) >= 40 ? WxGlassTheme.gold : WxGlassTheme.cyan,
                    compact: true
                )
                WxSensorCapsule(
                    label: "0-1km SRH",
                    value: idx.srh01M2s2.map { String(format: "%.0f m²/s²", $0) } ?? "—",
                    accent: WxGlassTheme.cyanSoft,
                    compact: true
                )
                WxSensorCapsule(
                    label: "PWAT",
                    value: pwatText(idx),
                    accent: WxGlassTheme.nominalGreen,
                    compact: true
                )
                WxSensorCapsule(
                    label: "STP",
                    value: idx.stp.map { String(format: "%.1f", $0) } ?? "—",
                    accent: (idx.stp ?? 0) >= 1.0 ? WxGlassTheme.conditionRed : WxGlassTheme.textSecondary,
                    compact: true
                )
                WxSensorCapsule(
                    label: "Lifted Index",
                    value: idx.sbliC.map { String(format: "%.1f °C", $0) } ?? "—",
                    accent: WxGlassTheme.cyan,
                    compact: true
                )
            }
        }
    }

    private func levelsCard(_ levels: [SoundingLevelDTO]) -> some View {
        WxGlassCard(title: "Mandatory Pressure Levels", tag: "\(levels.count) LVLS", accent: WxGlassTheme.cyan) {
            VStack(spacing: 6) {
                HStack {
                    Text("hPa").frame(width: 46, alignment: .leading)
                    Text("Alt").frame(maxWidth: .infinity, alignment: .leading)
                    Text("Temp").frame(width: 48, alignment: .trailing)
                    Text("Dew").frame(width: 48, alignment: .trailing)
                    Text("Wind").frame(width: 68, alignment: .trailing)
                }
                .font(.system(size: 10.5, weight: .bold, design: .monospaced))
                .foregroundStyle(WxGlassTheme.textMuted)

                ForEach(levels.prefix(12)) { lvl in
                    HStack {
                        Text("\(Int(lvl.pressureHpa))")
                            .font(.system(size: 12, weight: .bold, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.cyan)
                            .frame(width: 46, alignment: .leading)

                        Text(altitudeText(lvl))
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                            .frame(maxWidth: .infinity, alignment: .leading)

                        Text(IOSFormat.temperature(f: lvl.tempF, c: lvl.tempC, units: store.units))
                            .font(.system(size: 12, weight: .semibold, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textPrimary)
                            .frame(width: 48, alignment: .trailing)

                        Text(IOSFormat.temperature(f: lvl.dewpointF, c: lvl.dewpointC, units: store.units))
                            .font(.system(size: 12, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.cyanSoft)
                            .frame(width: 48, alignment: .trailing)

                        Text(levelWind(lvl))
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                            .frame(width: 68, alignment: .trailing)
                    }
                    .padding(.vertical, 4)
                    .padding(.horizontal, 6)
                    .background(Color.white.opacity(0.04), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                }
            }
        }
    }

    private func pwatText(_ idx: ConvectiveIndicesDTO) -> String {
        if store.units == "metric", let mm = idx.pwatMm {
            return String(format: "%.1f mm", mm)
        }
        if let inch = idx.pwatIn {
            return String(format: "%.2f in", inch)
        }
        if let mm = idx.pwatMm {
            return String(format: "%.1f mm", mm)
        }
        return "—"
    }

    private func altitudeText(_ lvl: SoundingLevelDTO) -> String {
        if store.units == "metric", let m = lvl.heightM {
            return String(format: "%.0f m", m)
        }
        if let ft = lvl.heightFt {
            return String(format: "%.0f ft", ft)
        }
        if let m = lvl.heightM {
            return String(format: "%.0f m", m)
        }
        return "—"
    }

    private func levelWind(_ lvl: SoundingLevelDTO) -> String {
        let dir = lvl.windDirDeg.map { String(format: "%.0f°", $0) } ?? "—"
        if let kt = lvl.windSpeedKt {
            return "\(dir)/\(Int(kt.rounded()))kt"
        }
        return dir
    }
}

// MARK: - Shared Loading / Empty Helpers

private func loadingCard(_ text: String) -> some View {
    HStack(spacing: 10) {
        ProgressView().tint(WxGlassTheme.cyan)
        Text(text)
            .font(.system(size: 13, weight: .medium, design: .rounded))
            .foregroundStyle(WxGlassTheme.textSecondary)
    }
    .padding(14)
    .frame(maxWidth: .infinity, alignment: .leading)
    .background(Color.white.opacity(0.06), in: WxGlassTheme.cardShape())
}

private func emptyCard(_ text: String, actionTitle: String, action: @escaping () async -> Void) -> some View {
    WxGlassCard(title: "Status", tag: "READY", accent: WxGlassTheme.cyan) {
        HStack {
            Text(text)
                .font(.system(size: 13))
                .foregroundStyle(WxGlassTheme.textSecondary)
            Spacer()
            Button {
                Task { await action() }
            } label: {
                Text(actionTitle)
                    .font(.system(size: 12, weight: .bold, design: .rounded))
                    .foregroundStyle(Color(red: 0.03, green: 0.07, blue: 0.14))
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(WxGlassTheme.cyan, in: Capsule())
            }
            .buttonStyle(.plain)
        }
    }
}
