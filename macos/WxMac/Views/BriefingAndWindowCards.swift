import SwiftUI

struct OutdoorWindowCardView: View {
    @EnvironmentObject var store: WeatherStore

    private let activities: [(id: String, label: String, icon: String)] = [
        ("general", "General", "figure.stand"),
        ("run", "Run", "figure.run"),
        ("walk", "Walk", "figure.walk"),
        ("golf", "Golf", "figure.golf"),
        ("bike", "Bike", "bicycle")
    ]

    private var isMetric: Bool {
        store.units == "metric"
    }

    var body: some View {
        let report = store.windowReport
        let best = report?.bestWindow
        let accent = best.map { scoreColor($0.score) } ?? WxGlassTheme.cyan

        WxGlassCard(
            title: "Best Outdoor Window",
            tag: best.map { "\($0.score)/100 · \($0.rating.uppercased())" } ?? "WX.WINDOW",
            accent: accent
        ) {
            VStack(alignment: .leading, spacing: 10) {
                activityPickerBar

                if let report {
                    Text(report.headline)
                        .font(.system(size: 13, weight: .bold, design: .rounded))
                        .foregroundStyle(WxGlassTheme.textPrimary)
                        .fixedSize(horizontal: false, vertical: true)

                    if let best {
                        bestWindowHighlight(best)
                    }

                    let alternates = Array(report.windows.dropFirst().prefix(2))
                    if !alternates.isEmpty {
                        VStack(alignment: .leading, spacing: 5) {
                            Text("OTHER RANKED WINDOWS")
                                .font(.system(size: 8.5, weight: .bold, design: .rounded))
                                .foregroundStyle(WxGlassTheme.textMuted)
                            ForEach(alternates) { win in
                                compactWindowRow(win)
                            }
                        }
                    }
                } else if store.isWindowLoading {
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small).tint(WxGlassTheme.cyan)
                        Text("Scoring upcoming outdoor activity windows…")
                            .font(.system(size: 11, weight: .medium, design: .rounded))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                    }
                    .padding(.vertical, 6)
                } else if let err = store.windowErrorMessage {
                    HStack(spacing: 8) {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(WxGlassTheme.conditionRed)
                        Text(err)
                            .font(.system(size: 11, design: .rounded))
                            .foregroundStyle(WxGlassTheme.conditionRed)
                            .lineLimit(2)
                        Spacer()
                        Button("Retry") {
                            Task { await store.refreshWindow() }
                        }
                        .font(.system(size: 10.5, weight: .semibold, design: .rounded))
                        .foregroundStyle(WxGlassTheme.cyan)
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private var activityPickerBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 5) {
                ForEach(activities, id: \.id) { act in
                    let isSelected = (store.selectedWindowActivity == act.id)
                    Button {
                        Task { await store.refreshWindow(activity: act.id) }
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: act.icon)
                                .font(.system(size: 9.5, weight: .semibold))
                            Text(act.label)
                                .font(.system(size: 10, weight: .semibold, design: .rounded))
                        }
                        .padding(.horizontal, 9)
                        .padding(.vertical, 4)
                        .wxFrostedCapsule(accent: WxGlassTheme.cyan, active: isSelected)
                        .foregroundStyle(isSelected ? WxGlassTheme.textPrimary : WxGlassTheme.textSecondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Activity \(act.label)")
                    .accessibilityAddTraits(isSelected ? .isSelected : [])
                }
            }
        }
    }

    @ViewBuilder
    private func bestWindowHighlight(_ win: OutdoorWindowDTO) -> some View {
        let shape = WxGlassTheme.nestedShape()
        let tint = scoreColor(win.score)

        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 8) {
                Text(timeRangeText(start: win.startTime, end: win.endTime))
                    .font(.system(size: 12, weight: .bold, design: .monospaced))
                    .foregroundStyle(tint)

                if win.isGoldenHour == true {
                    Label("Golden Hour", systemImage: "sun.horizon.fill")
                        .font(.system(size: 9, weight: .bold, design: .rounded))
                        .foregroundStyle(WxGlassTheme.gold)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 2.5)
                        .background(WxGlassTheme.gold.opacity(0.16), in: Capsule())
                }

                Spacer()

                Text("\(win.durationMinutes)m · \(win.score)/100")
                    .font(.system(size: 10, weight: .bold, design: .monospaced))
                    .foregroundStyle(tint)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(tint.opacity(0.16), in: Capsule())
            }

            HStack(spacing: 10) {
                let tempStr = isMetric ? String(format: "%.0f°C", win.tempC) : String(format: "%.0f°F", win.tempF)
                let windStr = isMetric ? String(format: "%.0f km/h", win.windKph) : String(format: "%.0f mph", win.windMph)
                Label(tempStr, systemImage: "thermometer.medium")
                Label(windStr, systemImage: "wind")
                Label(String(format: "%.0f%%", win.precipProbability), systemImage: "drop.fill")
                if let aqi = win.aqi {
                    Label("AQI \(aqi)", systemImage: "aqi.medium")
                }
            }
            .font(.system(size: 10.5, weight: .semibold, design: .rounded))
            .foregroundStyle(WxGlassTheme.textSecondary)

            if !win.summary.isEmpty {
                Text(win.summary)
                    .font(.system(size: 11))
                    .foregroundStyle(WxGlassTheme.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(10)
        .background(tint.opacity(0.09), in: shape)
        .overlay(shape.strokeBorder(tint.opacity(0.35), lineWidth: 0.8))
    }

    @ViewBuilder
    private func compactWindowRow(_ win: OutdoorWindowDTO) -> some View {
        let tint = scoreColor(win.score)
        let tempStr = isMetric ? String(format: "%.0f°", win.tempC) : String(format: "%.0f°", win.tempF)
        let windStr = isMetric ? String(format: "%.0f km/h", win.windKph) : String(format: "%.0f mph", win.windMph)
        HStack(spacing: 8) {
            Text(timeRangeText(start: win.startTime, end: win.endTime))
                .font(.system(size: 10, weight: .semibold, design: .monospaced))
                .foregroundStyle(WxGlassTheme.textPrimary)
            Spacer()
            Text("\(tempStr) · \(windStr)")
                .font(.system(size: 10, weight: .medium, design: .rounded))
                .foregroundStyle(WxGlassTheme.textSecondary)
            Text("\(win.score)")
                .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                .foregroundStyle(tint)
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(tint.opacity(0.15), in: Capsule())
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 5)
        .background(Color.white.opacity(0.04), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
    }

    private func timeRangeText(start: String, end: String) -> String {
        let s = WxDateFormatters.formatIsoShortTime(start) ?? start
        let e = WxDateFormatters.formatIsoShortTime(end) ?? end
        return "\(s) – \(e)"
    }

    private func scoreColor(_ score: Int) -> Color {
        if score >= 80 { return WxGlassTheme.nominalGreen }
        if score >= 60 { return WxGlassTheme.cyan }
        if score >= 40 { return WxGlassTheme.amber }
        return WxGlassTheme.conditionRed
    }
}

struct WFOBriefingCardView: View {
    @EnvironmentObject var store: WeatherStore
    @State private var showFullDiscussion = false

    var body: some View {
        let payload = store.briefingPayload
        let hasHWOHazards = (payload?.hwo?.noHazards == false)
        let accent = hasHWOHazards ? WxGlassTheme.amber : WxGlassTheme.cyan

        if payload != nil || store.isBriefingLoading || store.briefingErrorMessage != nil {
            WxGlassCard(
                title: "WFO Forecaster Briefing",
                tag: payload.map { "WFO.\($0.wfo.uppercased())" } ?? "NOAA.AFD",
                accent: accent
            ) {
                if let payload {
                    VStack(alignment: .leading, spacing: 10) {
                        if let hwo = payload.hwo {
                            hwoSection(hwo)
                        }

                        if let afd = payload.afd {
                            afdSection(afd)
                        }

                        if let warnings = payload.warnings, !warnings.isEmpty {
                            Text(warnings.joined(separator: " · "))
                                .font(.system(size: 10, design: .rounded))
                                .foregroundStyle(WxGlassTheme.amber)
                        }
                    }
                } else if store.isBriefingLoading {
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small).tint(WxGlassTheme.cyan)
                        Text("Fetching NWS WFO discussion & hazardous outlook…")
                            .font(.system(size: 11, weight: .medium, design: .rounded))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                    }
                    .padding(.vertical, 6)
                } else if let err = store.briefingErrorMessage {
                    HStack(spacing: 8) {
                        Image(systemName: "doc.text.magnifyingglass")
                            .foregroundStyle(WxGlassTheme.textSecondary)
                        Text(err)
                            .font(.system(size: 11, design: .rounded))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                            .lineLimit(2)
                        Spacer()
                        Button("Retry") {
                            Task { await store.refreshBriefing() }
                        }
                        .font(.system(size: 10.5, weight: .semibold, design: .rounded))
                        .foregroundStyle(WxGlassTheme.cyan)
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func hwoSection(_ hwo: HWOReportDTO) -> some View {
        let shape = WxGlassTheme.nestedShape()
        let tint = hwo.noHazards ? WxGlassTheme.nominalGreen : WxGlassTheme.amber

        VStack(alignment: .leading, spacing: 5) {
            HStack(spacing: 6) {
                Circle().fill(tint).frame(width: 6, height: 6)
                Text("HAZARDOUS WEATHER OUTLOOK (HWO)")
                    .font(.system(size: 9, weight: .bold, design: .rounded))
                    .foregroundStyle(tint)
                Spacer()
                if let issued = WxDateFormatters.formatIsoShortTime(hwo.issuedAt) {
                    Text(issued)
                        .font(.system(size: 9, design: .monospaced))
                        .foregroundStyle(WxGlassTheme.textMuted)
                }
            }

            if hwo.noHazards {
                Text("No hazardous weather is expected at this time.")
                    .font(.system(size: 11.5))
                    .foregroundStyle(WxGlassTheme.textSecondary)
            } else {
                if let day1 = hwo.day1, !day1.isEmpty {
                    Text(day1)
                        .font(.system(size: 11.5))
                        .foregroundStyle(WxGlassTheme.textPrimary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let d27 = hwo.days2To7, !d27.isEmpty {
                    Text(d27)
                        .font(.system(size: 11))
                        .foregroundStyle(WxGlassTheme.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .padding(10)
        .background(tint.opacity(0.08), in: shape)
        .overlay(shape.strokeBorder(tint.opacity(0.32), lineWidth: 0.8))
    }

    @ViewBuilder
    private func afdSection(_ afd: AFDReportDTO) -> some View {
        let shape = WxGlassTheme.nestedShape()
        VStack(alignment: .leading, spacing: 7) {
            HStack {
                Text("AREA FORECAST DISCUSSION (AFD)")
                    .font(.system(size: 9, weight: .bold, design: .rounded))
                    .foregroundStyle(WxGlassTheme.cyan)
                Spacer()
                if let office = afd.issuingOffice, !office.isEmpty {
                    Text(office)
                        .font(.system(size: 9, weight: .medium, design: .rounded))
                        .foregroundStyle(WxGlassTheme.textMuted)
                        .lineLimit(1)
                }
            }

            if let km = afd.keyMessages, !km.isEmpty {
                briefingBlock("KEY MESSAGES", text: km)
            }
            if let syn = afd.synopsis, !syn.isEmpty {
                briefingBlock("SYNOPSIS", text: syn)
            }

            let hasDetails = !(afd.shortTerm ?? "").isEmpty || !(afd.longTerm ?? "").isEmpty
            if hasDetails {
                DisclosureGroup(isExpanded: $showFullDiscussion) {
                    VStack(alignment: .leading, spacing: 6) {
                        if let st = afd.shortTerm, !st.isEmpty {
                            briefingBlock("SHORT TERM", text: st)
                        }
                        if let lt = afd.longTerm, !lt.isEmpty {
                            briefingBlock("LONG TERM", text: lt)
                        }
                        if let fc = afd.forecaster, !fc.isEmpty {
                            Text("Forecaster: \(fc)")
                                .font(.system(size: 9.5, weight: .semibold, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textMuted)
                        }
                    }
                    .padding(.top, 4)
                } label: {
                    Text(showFullDiscussion ? "Hide Short & Long Term Discussion" : "Read Short & Long Term Discussion")
                        .font(.system(size: 10.5, weight: .semibold, design: .rounded))
                        .foregroundStyle(WxGlassTheme.cyan)
                }
                .tint(WxGlassTheme.cyan)
            }
        }
        .padding(10)
        .background(Color.white.opacity(0.05), in: shape)
        .overlay(shape.strokeBorder(Color.white.opacity(0.10), lineWidth: 0.7))
    }

    private func briefingBlock(_ title: String, text: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.system(size: 8.5, weight: .bold, design: .monospaced))
                .foregroundStyle(WxGlassTheme.textMuted)
            Text(text)
                .font(.system(size: 11.5))
                .foregroundStyle(WxGlassTheme.textPrimary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
