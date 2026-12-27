import SwiftUI
import AppKit
import Foundation

/// NOAA National Hurricane Center (NHC) Tropical Cyclone & Invest Tracker Console.
struct TropicsView: View {
    @EnvironmentObject var store: WeatherStore

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                // Header & Refresh Action
                HStack(alignment: .center, spacing: 8) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("NOAA NATIONAL HURRICANE CENTER · TROPICAL TRACKER")
                            .font(.system(size: 11, weight: .bold, design: .rounded))
                            .foregroundStyle(WxGlassTheme.cyan)

                        if let payload = store.tropicsPayload?.tropics {
                            let count = payload.totalActive
                            let text = count > 0 ? "\(count) active tropical cyclone\(count == 1 ? "" : "s")" : "All basins quiet"
                            Text(text)
                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                .foregroundStyle(count > 0 ? WxGlassTheme.waitingText : WxGlassTheme.nominalGreen)
                        } else {
                            Text("Scanning Atlantic & Pacific basins…")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textSecondary)
                        }
                    }

                    Spacer()

                    if let refreshed = store.lastTropicsRefreshed {
                        Text("Updated \(WxDateFormatters.formatShortTime(refreshed))")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textMuted)
                    }

                    Button {
                        Task {
                            await store.refreshTropics()
                        }
                    } label: {
                        HStack(spacing: 4) {
                            if store.isTropicsLoading {
                                ProgressView().controlSize(.small).tint(WxGlassTheme.cyan)
                            } else {
                                Image(systemName: "arrow.clockwise")
                            }
                            Text(store.isTropicsLoading ? "Scanning…" : "Scan Basins")
                        }
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.cyan)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 28)
                        .wxFrostedCapsule(accent: WxGlassTheme.cyan, active: true)
                    }
                    .buttonStyle(.plain)
                    .disabled(store.isTropicsLoading)
                    .accessibilityLabel("Scan Basins")
                }
                .padding(.horizontal, 4)

                // Error banner
                if let err = store.tropicsErrorMessage {
                    HStack(spacing: 8) {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .foregroundStyle(WxGlassTheme.conditionRed)
                        Text(err)
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundStyle(WxGlassTheme.conditionRed)
                    }
                    .padding(10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(WxGlassTheme.conditionRed.opacity(0.12), in: WxGlassTheme.nestedShape())
                    .overlay(WxGlassTheme.nestedShape().strokeBorder(WxGlassTheme.conditionRed.opacity(0.35), lineWidth: 0.8))
                }

                // Active Storms List
                if let storms = store.tropicsPayload?.tropics?.storms, !storms.isEmpty {
                    VStack(alignment: .leading, spacing: 14) {
                        ForEach(Array(storms.enumerated()), id: \.element.id) { index, storm in
                            TropicalStormCard(storm: storm, rank: index + 1)
                        }
                    }
                } else if store.isTropicsLoading {
                    VStack(spacing: 8) {
                        ProgressView().controlSize(.regular).tint(WxGlassTheme.cyan)
                        Text("Scanning NOAA NHC advisories…")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.cyan)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 32)
                } else {
                    // Empty quiet state
                    WxGlassCard(title: "Tropical Outlook", tag: nil, accent: WxGlassTheme.nominalGreen) {
                        HStack(spacing: 12) {
                            Image(systemName: "shield.lefthalf.filled.badge.checkmark")
                                .font(.system(size: 28))
                                .foregroundStyle(WxGlassTheme.nominalGreen)
                            VStack(alignment: .leading, spacing: 4) {
                                Text("Atlantic & Pacific Basins Quiet")
                                    .font(.system(size: 14, weight: .bold, design: .rounded))
                                    .foregroundStyle(WxGlassTheme.nominalGreen)
                                Text("No active tropical depressions, storms, or hurricanes currently monitored.")
                                    .font(.system(size: 12))
                                    .foregroundStyle(WxGlassTheme.textSecondary)
                            }
                        }
                        .padding(.vertical, 6)
                    }
                }

                // Disturbances Section (Invest areas from TWO)
                if let disturbances = store.tropicsPayload?.tropics?.disturbances, !disturbances.isEmpty {
                    disturbancesSection(disturbances: disturbances)
                }

                // Basin 7-Day Graphical Maps Links
                basinMapsFooter
            }
            .padding(14)
        }
        .task {
            if store.tropicsPayload == nil && !store.isTropicsLoading {
                await store.refreshTropics()
            }
        }
    }

    @ViewBuilder
    private func disturbancesSection(disturbances: [TropicalDisturbanceDTO]) -> some View {
        SNWConsoleCard(
            title: "TROPICAL WEATHER OUTLOOK · INVEST DISTURBANCES",
            tag: "\(disturbances.count) ACTIVE INVESTS",
            statusColor: WxTheme.snwAmber
        ) {
            VStack(alignment: .leading, spacing: 10) {
                ForEach(disturbances) { d in
                    VStack(alignment: .leading, spacing: 5) {
                        HStack(spacing: 6) {
                            Text("[\(d.id)]")
                                .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.waitingText)
                            Text(d.name)
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            Text("· \(d.basin) Basin")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textSecondary)
                            Spacer()
                        }

                        HStack(spacing: 8) {
                            formationPill(label: "48-hour", chance: d.chance48h, cat: d.category48h)
                            formationPill(label: "7-day", chance: d.chance7d, cat: d.category7d)
                        }

                        if let summary = d.summary, !summary.isEmpty {
                            Text(summary)
                                .font(.system(size: 11.5))
                                .foregroundStyle(WxGlassTheme.textSecondary)
                                .lineLimit(3)
                        }
                    }
                    .padding(10)
                    .background(WxGlassTheme.surfaceGrouped, in: WxGlassTheme.nestedShape())
                    .overlay(WxGlassTheme.nestedShape().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
                }
            }
        }
    }

    @ViewBuilder
    private func formationPill(label: String, chance: Int, cat: String) -> some View {
        let color = chanceColor(chance)
        HStack(spacing: 5) {
            Text(label)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(WxGlassTheme.textSecondary)
            Text("\(chance)% · \(cat)")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(color)
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 3.5)
        .background(color.opacity(0.14), in: Capsule())
        .overlay(Capsule().strokeBorder(color.opacity(0.42), lineWidth: 1))
    }

    private func chanceColor(_ chance: Int) -> Color {
        if chance >= 60 { return WxTheme.snwRed }
        if chance >= 40 { return WxTheme.snwAmber }
        if chance >= 20 { return WxTheme.snwGold }
        return WxTheme.snwGreen
    }

    @ViewBuilder
    private var basinMapsFooter: some View {
        if let tropics = store.tropicsPayload?.tropics {
            HStack(spacing: 10) {
                if let urlStr = tropics.atlanticOutlookUrl, let url = URL(string: urlStr) {
                    Button {
                        NSWorkspace.shared.open(url)
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "map.fill")
                            Text("Atlantic 7-Day Outlook")
                        }
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.cyan)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 28)
                        .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                    }
                    .buttonStyle(.plain)
                }

                if let urlStr = tropics.pacificOutlookUrl, let url = URL(string: urlStr) {
                    Button {
                        NSWorkspace.shared.open(url)
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "map.fill")
                            Text("East Pacific 7-Day Outlook")
                        }
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.cyan)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 28)
                        .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                    }
                    .buttonStyle(.plain)
                }

                Spacer()
            }
            .padding(.top, 4)
        }
    }
}

/// Storm telemetry card for individual tropical cyclones.
struct TropicalStormCard: View {
    @EnvironmentObject var store: WeatherStore
    let storm: TropicalStormDTO
    let rank: Int

    private var statusColor: Color {
        switch storm.category {
        case 5: return Color(red: 1.0, green: 0.0, blue: 1.0) // Magenta
        case 4: return WxTheme.snwRed
        case 3: return WxTheme.snwAmber
        case 1, 2: return WxTheme.snwGold
        default:
            if storm.classification.uppercased() == "TS" {
                return WxTheme.snwCyan
            }
            return WxTheme.snwGreen
        }
    }

    private var cardTitle: String {
        var t = "#\(rank)  \(storm.classificationName ?? "CYCLONE") \(storm.name.uppercased())"
        if let adv = storm.advisoryNumber {
            t += " #\(adv)"
        }
        return t
    }

    private var cardTag: String {
        storm.categoryLabel?.uppercased() ?? storm.classification.uppercased()
    }

    var body: some View {
        SNWConsoleCard(title: cardTitle, tag: cardTag, statusColor: statusColor) {
            VStack(alignment: .leading, spacing: 10) {
                // Top row with Position & External Graphics Action
                HStack(alignment: .top) {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 6) {
                            Text("Position: \(storm.locationText)")
                                .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            if let dist = storm.distanceMiles {
                                Text("· \(Int(dist)) mi away")
                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(WxGlassTheme.cyan)
                            }
                        }

                        if let prox = storm.proximityText, !prox.isEmpty {
                            Text(prox)
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(WxGlassTheme.textSecondary)
                        }
                    }

                    Spacer()

                    HStack(spacing: 6) {
                        if let gUrl = storm.graphicsUrl, let url = URL(string: gUrl) {
                            Button {
                                NSWorkspace.shared.open(url)
                            } label: {
                                HStack(spacing: 4) {
                                    Image(systemName: "hurricane")
                                        .font(.system(size: 11, weight: .semibold))
                                    Text("Track & Cone")
                                        .font(.system(size: 11, weight: .semibold))
                                }
                                .padding(.horizontal, 10)
                                .frame(minHeight: 28)
                                .background(statusColor.opacity(0.14), in: Capsule())
                                .overlay(Capsule().strokeBorder(statusColor.opacity(0.5), lineWidth: 1))
                                .foregroundStyle(statusColor)
                            }
                            .buttonStyle(.plain)
                            .help("Open NOAA NHC track and cone of uncertainty graphics")
                        }

                        Button {
                            store.jumpToRadar(latitude: storm.latitude, longitude: storm.longitude)
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "scope")
                                    .font(.system(size: 11, weight: .semibold))
                                Text("Radar")
                                    .font(.system(size: 11, weight: .semibold))
                            }
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .wxFrostedCapsule(accent: WxGlassTheme.cyan)
                            .foregroundStyle(WxGlassTheme.cyan)
                        }
                        .buttonStyle(.plain)
                        .help("Focus Doppler Radar on cyclone coordinates")
                    }
                }

                // 4-cell Metric Grid (respecting Imperial / Metric units)
                let isMetric = (store.units == "metric")
                let maxWindText = isMetric
                    ? "\(storm.windSpeedKmh) km/h (\(storm.intensityKt) kt)"
                    : "\(storm.windSpeedMph) mph (\(storm.intensityKt) kt)"
                let moveText = isMetric
                    ? "\(storm.movementCompass) @ \(storm.movementSpeedKmh) km/h"
                    : "\(storm.movementCompass) @ \(storm.movementSpeedMph) mph"

                LazyVGrid(columns: [
                    GridItem(.flexible()),
                    GridItem(.flexible()),
                    GridItem(.flexible()),
                    GridItem(.flexible())
                ], spacing: 8) {
                    tropicsMetricCell(label: "MAX WINDS", val: maxWindText, highlight: storm.intensityKt >= 64)
                    tropicsMetricCell(label: "PRESSURE", val: storm.pressureMb > 0 ? "\(storm.pressureMb) mb" : "N/A", highlight: storm.pressureMb > 0 && storm.pressureMb <= 980)
                    tropicsMetricCell(label: "MOVEMENT", val: moveText, highlight: false)
                    tropicsMetricCell(label: "HEADING", val: "\(storm.movementDir)°", highlight: false)
                }

                // Headline if present
                if let headline = storm.headline, !headline.isEmpty {
                    HStack(spacing: 6) {
                        Image(systemName: "bolt.fill")
                            .font(.system(size: 11))
                            .foregroundStyle(WxGlassTheme.waitingText)
                        Text(headline)
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundStyle(WxGlassTheme.textPrimary)
                            .lineLimit(2)
                    }
                    .padding(9)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(WxGlassTheme.amber.opacity(0.10), in: WxGlassTheme.nestedShape())
                    .overlay(WxGlassTheme.nestedShape().strokeBorder(WxGlassTheme.amber.opacity(0.32), lineWidth: 0.8))
                }

                // Active Watches & Warnings if present
                if let watches = storm.watchesWarnings, !watches.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 5) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .font(.system(size: 11))
                                .foregroundStyle(WxGlassTheme.conditionRed)
                            Text("Active Coastal Watches / Warnings")
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.conditionRed)
                        }
                        ForEach(watches, id: \.self) { w in
                            Text("• \(w)")
                                .font(.system(size: 11))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                        }
                    }
                    .padding(9)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(WxGlassTheme.conditionRed.opacity(0.10), in: WxGlassTheme.nestedShape())
                    .overlay(WxGlassTheme.nestedShape().strokeBorder(WxGlassTheme.conditionRed.opacity(0.32), lineWidth: 1))
                }

                // Bulletins Links
                HStack(spacing: 10) {
                    if let pUrl = storm.publicAdvisoryUrl, let url = URL(string: pUrl) {
                        Button {
                            NSWorkspace.shared.open(url)
                        } label: {
                            HStack(spacing: 4) {
                                Text("Public Advisory")
                                Image(systemName: "arrow.up.right.square")
                            }
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(WxGlassTheme.surfaceGrouped, in: Capsule())
                            .overlay(Capsule().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
                        }
                        .buttonStyle(.plain)
                    }

                    if let dUrl = storm.forecastDiscussionUrl, let url = URL(string: dUrl) {
                        Button {
                            NSWorkspace.shared.open(url)
                        } label: {
                            HStack(spacing: 4) {
                                Text("Forecast Discussion")
                                Image(systemName: "arrow.up.right.square")
                            }
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 28)
                            .background(WxGlassTheme.surfaceGrouped, in: Capsule())
                            .overlay(Capsule().strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
                        }
                        .buttonStyle(.plain)
                    }

                    Spacer()
                }
            }
        }
    }

    @ViewBuilder
    private func tropicsMetricCell(label: String, val: String, highlight: Bool) -> some View {
        WxSensorCapsule(
            label: label,
            value: val,
            accent: highlight ? statusColor : WxGlassTheme.cyan,
            compact: true
        )
    }
}
