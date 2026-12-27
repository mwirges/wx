import SwiftUI

struct DeskWindowView: View {
    @EnvironmentObject var store: WeatherStore
    @State private var showFreshnessPopover = false
    @State private var sidebarOverride: Bool? = nil

    private var currentRegime: WxAtmosphereRegime {
        WxAtmosphereRegime.resolve(
            conditions: store.payload?.conditions,
            alerts: store.activeAlerts,
            astronomy: store.payload?.conditions?.astronomy ?? store.payload?.astronomy,
            nowcast: store.nowcastPayload?.nowcast ?? store.payload?.conditions?.nowcast ?? store.payload?.nowcast,
            forecast: store.payload?.forecast
        )
    }

    private var activeFavoriteTarget: String {
        let input = store.locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        if !input.isEmpty { return input }
        return store.payload?.conditions?.location?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    private var isCurrentFavorite: Bool {
        let target = activeFavoriteTarget
        return !target.isEmpty && store.isFavorite(target)
    }

    private var activeLocationTitle: String {
        if let loc = store.payload?.conditions?.location, !loc.isEmpty {
            return loc
        }
        let input = store.locationInput.trimmingCharacters(in: .whitespacesAndNewlines)
        if !input.isEmpty { return input }
        return "Current Location"
    }

    var body: some View {
        GeometryReader { outerGeo in
            let showSidebar = sidebarOverride ?? (outerGeo.size.width >= 1000)

            HStack(spacing: 0) {
                if showSidebar {
                    sidebarColumn(showSidebar: showSidebar)
                        .frame(width: 220)
                        .frame(maxHeight: .infinity)
                        .background(WxGlassTheme.surfaceNavigation)
                        .overlay(alignment: .trailing) {
                            Rectangle()
                                .fill(WxGlassTheme.surfaceDivider)
                                .frame(width: 1)
                        }
                }

                VStack(spacing: 0) {
                    splitToolbarHeader(showSidebar: showSidebar)

                    toolbarLocationNotice

                    AlertBannerView()

                    deskContentArea
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .onReceive(NotificationCenter.default.publisher(for: .wxToggleSidebar)) { _ in
                withAnimation(.easeInOut(duration: 0.16)) {
                    sidebarOverride = !showSidebar
                }
            }
        }
        .frame(minWidth: 520, idealWidth: 1180, maxWidth: .infinity, minHeight: 600, idealHeight: 760, maxHeight: .infinity)
        .background(WarpGlassBackground(regime: currentRegime))
        .overlay(alignment: .bottom) {
            if let banner = store.undoBanner {
                HStack(spacing: 12) {
                    Text(banner.message)
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(WxGlassTheme.textPrimary)
                    Button("Undo") {
                        store.undoLastAction()
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .tint(WxGlassTheme.cyan)
                    Button {
                        store.dismissUndoBanner()
                    } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Dismiss")
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(WxGlassTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
                .shadow(color: Color.black.opacity(0.22), radius: 12, y: 4)
                .padding(.bottom, 16)
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("wx.undo-banner")
            }
        }
        .onAppear {
            if (store.selectedDeskTab == .dual || store.selectedDeskTab == .radar) && store.radarImage == nil && !store.isRadarLoading {
                Task { await store.refreshRadar() }
            }
            if store.selectedDeskTab == .dual || store.selectedDeskTab == .weather {
                if store.briefingPayload == nil && !store.isBriefingLoading {
                    Task { await store.refreshBriefing() }
                }
                if store.windowReport == nil && !store.isWindowLoading {
                    Task { await store.refreshWindow() }
                }
            }
        }
    }

    // MARK: - Main Content Area

    private var deskContentArea: some View {
        GeometryReader { geo in
            let isWide = geo.size.width >= 720
            if store.selectedDeskTab == .dual && isWide {
                let leftWidth = max(380, min(470, geo.size.width * 0.42))
                HStack(alignment: .top, spacing: 14) {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            WxGlassCard(
                                title: "Current Conditions",
                                tag: store.payload?.conditions?.station
                            ) {
                                NowBlockView(compact: false, popoverMetrics: false)
                            }

                            AlertsListView(popoverMode: false)

                            ephemerisCard

                            airQualityCard

                            nowcastCard

                            OutdoorWindowCardView()

                            WFOBriefingCardView()

                            tacticalSignalsCard

                            if !(store.payload?.forecast?.hourly ?? []).isEmpty {
                                WxGlassCard(title: "Hourly", tag: "Next 24 hours") {
                                    HourlyStripView()
                                }
                            }

                            WxGlassCard(title: "Forecast", tag: "National Weather Service") {
                                PeriodsListView(limit: nil, compactRows: false)
                            }
                        }
                        .padding(.vertical, 10)
                        .padding(.leading, 14)
                        .padding(.trailing, 2)
                    }
                    .frame(width: leftWidth, height: geo.size.height)

                    VStack(alignment: .leading, spacing: 0) {
                        WxGlassCard(title: "Radar", tag: "MRMS") {
                            RadarPanelView(fullScreen: false, flexibleHeight: true)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                    .padding(.vertical, 10)
                    .padding(.leading, 2)
                    .padding(.trailing, 14)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                .frame(width: geo.size.width, height: geo.size.height)
            } else if store.selectedDeskTab == .radar {
                RadarPanelView(fullScreen: true)
                    .frame(width: geo.size.width, height: geo.size.height)
            } else if store.selectedDeskTab == .outlooks {
                CPCOutlookView()
                    .frame(width: geo.size.width, height: geo.size.height)
            } else if store.selectedDeskTab == .chase {
                StormChaseView()
                    .frame(width: geo.size.width, height: geo.size.height)
            } else if store.selectedDeskTab == .climate {
                ClimateTrendsView()
                    .frame(width: geo.size.width, height: geo.size.height)
            } else if store.selectedDeskTab == .tropics {
                TropicsView()
                    .frame(width: geo.size.width, height: geo.size.height)
            } else if store.selectedDeskTab == .grid {
                CommandGridView()
                    .frame(width: geo.size.width, height: geo.size.height)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        WxGlassCard(
                            title: "Current Conditions",
                            tag: store.payload?.conditions?.station
                        ) {
                            NowBlockView(compact: false, popoverMetrics: false)
                        }

                        AlertsListView(popoverMode: false)

                        ephemerisCard

                        airQualityCard

                        nowcastCard

                        OutdoorWindowCardView()

                        WFOBriefingCardView()

                        tacticalSignalsCard

                        if !(store.payload?.forecast?.hourly ?? []).isEmpty {
                            WxGlassCard(title: "Hourly", tag: "Next 24 hours") {
                                HourlyStripView()
                            }
                        }

                        WxGlassCard(title: "Forecast", tag: "National Weather Service") {
                            PeriodsListView(limit: nil, compactRows: false)
                        }

                        if store.selectedDeskTab == .dual {
                            WxGlassCard(title: "Radar", tag: "MRMS") {
                                RadarPanelView(fullScreen: false)
                            }
                        }
                    }
                    .padding(14)
                }
            }
        }
    }

    // MARK: - Left Sidebar (Views + Pinned Stations)

    private func sidebarColumn(showSidebar: Bool) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Color.clear.frame(width: 72, height: 28)
                Spacer()
                sidebarToggleButton(showSidebar: showSidebar)
            }
            .padding(.horizontal, 10)
            .frame(height: 52)

            ScrollView(showsIndicators: false) {
                VStack(alignment: .leading, spacing: 16) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("VIEWS")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textMuted)
                            .padding(.horizontal, 10)
                            .padding(.bottom, 4)

                        sidebarViewRow(tab: .dual, label: "Tactical", icon: "rectangle.split.2x1", shortcut: "⌘1")
                        sidebarViewRow(tab: .weather, label: "Surface", icon: "thermometer.sun", shortcut: "⌘2")
                        sidebarViewRow(tab: .radar, label: "Radar", icon: "dot.radiowaves.left.and.right", shortcut: "⌘3")
                        sidebarViewRow(tab: .outlooks, label: "Outlooks", icon: "chart.line.uptrend.xyaxis", shortcut: "⌘4")
                        sidebarViewRow(tab: .chase, label: "Chase", icon: "bolt.shield", shortcut: "⌘5")
                        sidebarViewRow(tab: .climate, label: "Climate", icon: "calendar.day.timeline.left", shortcut: "⌘6")
                        sidebarViewRow(tab: .tropics, label: "Tropics", icon: "hurricane", shortcut: "⌘7")
                        sidebarViewRow(tab: .grid, label: "Grid", icon: "square.grid.2x2", shortcut: "⌘8")
                    }

                    VStack(alignment: .leading, spacing: 2) {
                        Text("PINNED STATIONS")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textMuted)
                            .padding(.horizontal, 10)
                            .padding(.bottom, 4)

                        if !isCurrentFavorite {
                            sidebarActiveLocationRow
                        }

                        ForEach(store.favorites) { fav in
                            sidebarFavoriteRow(fav)
                        }

                        if store.favorites.isEmpty {
                            Button {
                                let target = activeFavoriteTarget
                                guard !target.isEmpty else { return }
                                store.toggleFavorite(target)
                            } label: {
                                HStack(spacing: 6) {
                                    Image(systemName: "pin")
                                        .font(.system(size: 11, weight: .medium))
                                    Text("Pin current location")
                                        .font(.system(size: 11, weight: .medium))
                                }
                                .foregroundStyle(WxGlassTheme.cyan)
                                .padding(.horizontal, 10)
                                .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
                            }
                            .buttonStyle(.plain)
                            .disabled(activeFavoriteTarget.isEmpty)
                        }
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
            }
        }
    }

    private func sidebarToggleButton(showSidebar: Bool) -> some View {
        Button {
            withAnimation(.easeInOut(duration: 0.16)) {
                sidebarOverride = !showSidebar
            }
        } label: {
            Image(systemName: "sidebar.leading")
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(WxGlassTheme.textSecondary)
                .frame(width: 28, height: 28)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("wx.sidebar.toggle")
        .accessibilityLabel("Toggle Sidebar")
        .help("Toggle Sidebar (⌃⌘S)")
    }

    private func sidebarViewRow(tab: DeskTab, label: String, icon: String, shortcut: String) -> some View {
        let isSelected = (store.selectedDeskTab == tab)
        return Button {
            selectDeskTab(tab)
        } label: {
            HStack(spacing: 8) {
                Image(systemName: icon)
                    .font(.system(size: 13, weight: isSelected ? .semibold : .regular))
                    .foregroundStyle(isSelected ? WxGlassTheme.cyan : WxGlassTheme.textSecondary)
                    .frame(width: 18)

                Text(label)
                    .font(.system(size: 13, weight: isSelected ? .semibold : .medium))
                    .foregroundStyle(WxGlassTheme.textPrimary)
                    .lineLimit(1)

                Spacer(minLength: 4)

                Text(shortcut)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(WxGlassTheme.textMuted)
            }
            .padding(.horizontal, 10)
            .frame(minHeight: 30)
            .background(isSelected ? WxGlassTheme.selectedRow : Color.clear, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("wx.tab.\(label.lowercased())")
        .accessibilityLabel(label)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private var sidebarActiveLocationRow: some View {
        HStack(spacing: 8) {
            Image(systemName: "location.fill")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(WxGlassTheme.cyan)
                .frame(width: 16)
            Text(activeLocationTitle)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textPrimary)
                .lineLimit(1)
            Spacer(minLength: 4)
            Text(store.displayTemp)
                .font(.system(size: 12, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(WxGlassTheme.textSecondary)
        }
        .padding(.horizontal, 10)
        .frame(minHeight: 30)
        .background(WxGlassTheme.surfaceCard, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(WxGlassTheme.surfaceDivider, lineWidth: 1))
    }

    private func sidebarFavoriteRow(_ fav: WxLocationEntry) -> some View {
        let isSelected = store.locationInput.caseInsensitiveCompare(fav.value) == .orderedSame ||
                         store.locationInput.caseInsensitiveCompare(fav.name) == .orderedSame ||
                         (store.payload?.conditions?.location?.caseInsensitiveCompare(fav.name) == .orderedSame)
        let card = store.gridCards.first {
            $0.locationKey.caseInsensitiveCompare(fav.value) == .orderedSame ||
            $0.displayName.caseInsensitiveCompare(fav.name) == .orderedSame
        }
        let tempText: String = {
            if isSelected { return store.displayTemp }
            guard let c = card?.payload?.conditions else { return "—" }
            let val = (store.units == "metric") ? c.temperatureC : c.temperatureF
            return val.map { String(format: "%.0f°", $0) } ?? "—"
        }()
        let hasWarning = (card?.payload?.alerts ?? []).contains { $0.isWarning }
        let hasWatch = !hasWarning && (card?.payload?.alerts ?? []).contains { $0.isWatch || $0.isAdvisory }

        return Button {
            store.selectLocation(fav.value)
        } label: {
            HStack(spacing: 8) {
                Image(systemName: isSelected ? "location.fill" : "pin")
                    .font(.system(size: 11, weight: isSelected ? .semibold : .regular))
                    .foregroundStyle(isSelected ? WxGlassTheme.cyan : WxGlassTheme.textSecondary)
                    .frame(width: 16)

                Text(fav.name)
                    .font(.system(size: 12, weight: isSelected ? .semibold : .medium))
                    .foregroundStyle(WxGlassTheme.textPrimary)
                    .lineLimit(1)

                Spacer(minLength: 4)

                if hasWarning {
                    Circle().fill(WxGlassTheme.conditionRed).frame(width: 6, height: 6)
                } else if hasWatch {
                    Circle().fill(WxGlassTheme.waitingText).frame(width: 6, height: 6)
                }

                Text(tempText)
                    .font(.system(size: 12, weight: .medium))
                    .monospacedDigit()
                    .foregroundStyle(isSelected ? WxGlassTheme.textPrimary : WxGlassTheme.textSecondary)
            }
            .padding(.horizontal, 10)
            .frame(minHeight: 30)
            .background(isSelected ? WxGlassTheme.selectedRow : Color.clear, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button("Switch to \(fav.name)") {
                store.selectLocation(fav.value)
            }
            Button("Set as Default Location") {
                Task {
                    store.locationInput = fav.value
                    await store.applyLocationAndUnits(persistDefaultLocation: true)
                }
            }
            Divider()
            Button("Remove Favorite", role: .destructive) {
                store.removeFavorite(fav.name)
            }
        }
    }

    private func selectDeskTab(_ tab: DeskTab) {
        store.selectedDeskTab = tab
        if tab == .dual || tab == .weather {
            if store.briefingPayload == nil && !store.isBriefingLoading {
                Task { await store.refreshBriefing() }
            }
            if store.windowReport == nil && !store.isWindowLoading {
                Task { await store.refreshWindow() }
            }
        }
        if (tab == .dual || tab == .radar) && store.radarImage == nil && !store.isRadarLoading {
            Task { await store.refreshRadar() }
        }
        if tab == .outlooks && store.cpcPayload == nil && !store.isCPCLoading {
            Task { await store.refreshCPC() }
        }
        if tab == .chase && store.chasePayload == nil && !store.isChaseLoading {
            Task { await store.refreshChase() }
        }
        if tab == .climate {
            if store.historyPayload == nil && !store.isHistoryLoading {
                Task { await store.refreshHistory() }
            }
            if store.climatePayload == nil && !store.isClimateLoading {
                Task { await store.refreshClimate() }
            }
        }
        if tab == .tropics && store.tropicsPayload == nil && !store.isTropicsLoading {
            Task { await store.refreshTropics() }
        }
        if tab == .grid && store.gridCards.isEmpty && !store.isGridLoading {
            Task { await store.refreshGrid() }
        }
    }

    // MARK: - Split Toolbar Header

    private func splitToolbarHeader(showSidebar: Bool) -> some View {
        HStack(spacing: 10) {
            if !showSidebar {
                Color.clear.frame(width: 72, height: 28)
                sidebarToggleButton(showSidebar: showSidebar)
            }

            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 4) {
                    Text(activeLocationTitle)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.textPrimary)
                        .lineLimit(1)
                        .accessibilityIdentifier("wx.current-location")

                    Button {
                        let target = activeFavoriteTarget
                        guard !target.isEmpty else { return }
                        store.toggleFavorite(target)
                    } label: {
                        Image(systemName: isCurrentFavorite ? "star.fill" : "star")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(isCurrentFavorite ? WxGlassTheme.gold : WxGlassTheme.textMuted)
                            .frame(width: 28, height: 28)
                    }
                    .buttonStyle(.plain)
                    .disabled(activeFavoriteTarget.isEmpty)
                    .accessibilityLabel(isCurrentFavorite ? "Remove from Favorites" : "Add to Favorites")
                    .help(isCurrentFavorite ? "Remove from Favorites" : "Add current location to Favorites")

                    Button {
                        store.useCurrentLocation()
                    } label: {
                        if store.isLocating {
                            ProgressView()
                                .controlSize(.small)
                                .frame(width: 28, height: 28)
                        } else {
                            Image(systemName: "location.fill")
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.cyan)
                                .frame(width: 28, height: 28)
                        }
                    }
                    .buttonStyle(.plain)
                    .disabled(store.isLocating)
                    .accessibilityIdentifier("wx.use-current-location")
                    .accessibilityLabel("Use Current Location")
                    .help("Use Current Location (⌘⇧L)")
                }

                TimelineView(.periodic(from: .now, by: 15.0)) { timeline in
                    let station = store.payload?.conditions?.station?.uppercased()
                    let updated: String? = {
                        if let last = store.lastRefreshed {
                            return "updated \(WxDateFormatters.relativeAgeText(from: last, now: timeline.date))"
                        }
                        if let obs = WxDateFormatters.formatIsoShortTime(store.payload?.conditions?.observedAt) {
                            return "observed \(obs)"
                        }
                        return nil
                    }()
                    let parts = [station, updated].compactMap { $0 }
                    if !parts.isEmpty {
                        Text(parts.joined(separator: " · "))
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(WxGlassTheme.textMuted)
                            .lineLimit(1)
                    }
                }
            }

            Spacer(minLength: 8)

            toolbarRightControls
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 52)
        .background(WxGlassTheme.surfaceNavigation)
        .overlay(alignment: .bottom) {
            Rectangle()
                .fill(WxGlassTheme.surfaceDivider)
                .frame(height: 1)
        }
    }

    private var toolbarRightControls: some View {
        HStack(spacing: 8) {
            DeskLocationSearchField()
                .frame(minWidth: 160, idealWidth: 210, maxWidth: 250)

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

            freshnessPill

            Button {
                Task { await store.refreshActiveSurface() }
            } label: {
                HStack(spacing: 5) {
                    if store.isActiveTabRefreshing {
                        ProgressView()
                            .controlSize(.small)
                            .tint(WxGlassTheme.cyan)
                    } else {
                        Image(systemName: "arrow.clockwise")
                            .font(.system(size: 11, weight: .bold))
                            .foregroundStyle(WxGlassTheme.cyan)
                    }
                    Text(store.isActiveTabRefreshing ? "Refreshing" : "Refresh")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(WxGlassTheme.textPrimary)
                }
                .padding(.horizontal, 10)
                .frame(minHeight: 28)
                .wxFrostedCapsule(accent: WxGlassTheme.cyan, active: true)
            }
            .buttonStyle(.plain)
            .disabled(store.isActiveTabRefreshing)
            .accessibilityIdentifier("wx.refresh")
            .accessibilityLabel("Refresh")
            .help("Refresh Active Telemetry (⌘R)")
        }
    }

    @ViewBuilder
    private var freshnessPill: some View {
        TimelineView(.periodic(from: .now, by: 15.0)) { timeline in
            let now = timeline.date
            let feeds = store.activeFeedStatuses(now: now)
            let summary = store.staleFeedSummary(now: now)
            let hasError = feeds.contains { $0.error != nil }
            let last = store.activeTabLastRefreshed
            let isStale = summary != nil && !hasError
            let dotColor: Color = hasError
                ? WxGlassTheme.conditionRed
                : (isStale ? WxGlassTheme.waitingText : WxGlassTheme.nominalGreen)
            let pillFill: Color = hasError
                ? WxGlassTheme.conditionRed.opacity(0.12)
                : (isStale ? WxGlassTheme.waitingFill : WxGlassTheme.surfaceGrouped)
            let textColor: Color = hasError
                ? WxGlassTheme.conditionRed
                : (isStale ? WxGlassTheme.waitingText : WxGlassTheme.textSecondary)
            let labelText: String = {
                if let summary { return summary }
                guard let last else { return "Pending" }
                return WxDateFormatters.relativeAgeText(from: last, now: now)
            }()

            Button {
                showFreshnessPopover.toggle()
            } label: {
                HStack(spacing: 5) {
                    Circle()
                        .fill(dotColor)
                        .frame(width: 6, height: 6)
                    Text(labelText)
                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                        .foregroundStyle(textColor)
                        .lineLimit(1)
                }
                .padding(.horizontal, 9)
                .frame(minHeight: 28)
                .background(pillFill, in: Capsule())
                .overlay(Capsule().strokeBorder(hasError || isStale ? dotColor.opacity(0.45) : WxGlassTheme.surfaceDivider, lineWidth: 1))
            }
            .buttonStyle(.plain)
            .help("Inspect feed freshness")
            .accessibilityIdentifier("wx.freshness")
            .accessibilityLabel("Feed status: \(labelText)")
            .popover(isPresented: $showFreshnessPopover, arrowEdge: .bottom) {
                feedStatusPopover(feeds: feeds, now: now)
            }
        }
    }

    private func feedStatusPopover(feeds: [WeatherStore.FeedFreshness], now: Date) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Feed Status")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(WxGlassTheme.textPrimary)

            VStack(spacing: 0) {
                ForEach(Array(feeds.enumerated()), id: \.element.id) { idx, feed in
                    if idx > 0 {
                        Divider().overlay(WxGlassTheme.surfaceDivider)
                    }
                    let stale = feed.updatedAt != nil && feed.isStale(now: now)
                    let dotColor: Color = feed.error != nil
                        ? WxGlassTheme.conditionRed
                        : (stale ? WxGlassTheme.waitingText : (feed.updatedAt != nil ? WxGlassTheme.nominalGreen : WxGlassTheme.textMuted))
                    HStack(alignment: .top, spacing: 8) {
                        Circle()
                            .fill(dotColor)
                            .frame(width: 7, height: 7)
                            .padding(.top, 4)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(feed.name)
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(WxGlassTheme.textPrimary)
                            if let err = feed.error {
                                Text(err)
                                    .font(.system(size: 11))
                                    .foregroundStyle(WxGlassTheme.conditionRed)
                                    .fixedSize(horizontal: false, vertical: true)
                            } else if let updated = feed.updatedAt {
                                let age = WxDateFormatters.relativeAgeText(from: updated, now: now)
                                Text("\(WxDateFormatters.formatShortTime(updated)) · \(age)")
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundStyle(stale ? WxGlassTheme.waitingText : WxGlassTheme.textSecondary)
                            } else {
                                Text("Not loaded yet")
                                    .font(.system(size: 11))
                                    .foregroundStyle(WxGlassTheme.textMuted)
                            }
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(.vertical, 6)
                }
            }

            Divider().overlay(WxGlassTheme.surfaceDivider)

            HStack {
                Spacer()
                Button("Refresh All") {
                    showFreshnessPopover = false
                    Task { await store.refreshActiveSurface() }
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .tint(WxGlassTheme.cyan)
            }
        }
        .padding(14)
        .frame(width: 280)
        .background(WxGlassTheme.surfaceCard)
    }

    @ViewBuilder
    private var toolbarLocationNotice: some View {
        if let err = store.errorMessage {
            Group {
                if err == LocationManagerError.accessOffMessage {
                    HStack(spacing: 10) {
                        Image(systemName: "location.slash.fill")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.conditionRed)
                        Text(LocationManagerError.accessOffMessage)
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(WxGlassTheme.conditionRed)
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
                        Spacer()
                    }
                } else {
                    Text(err)
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(WxGlassTheme.conditionRed)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityElement(children: .ignore)
                        .accessibilityIdentifier("wx.location-alert")
                        .accessibilityLabel(err)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 6)
            .background(WxGlassTheme.surfaceNavigation)
            .overlay(alignment: .bottom) {
                Rectangle().fill(WxGlassTheme.surfaceDivider).frame(height: 1)
            }
        } else if let warn = store.payload?.warning, !warn.isEmpty {
            Text(warn)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(WxGlassTheme.waitingText)
                .lineLimit(1)
                .help(warn)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 14)
                .padding(.vertical, 5)
                .background(WxGlassTheme.waitingFill)
        }
    }

    // MARK: - Sub-Cards

    @ViewBuilder
    private var tacticalSignalsCard: some View {
        let hasShift = store.cpcPayload?.patternShift.hasShift == true
        let hasChase = (store.chasePayload?.totalClusters ?? 0) > 0

        if hasShift || hasChase {
            WxGlassCard(title: "Synoptic Signals", tag: nil, accent: WxGlassTheme.amber) {
                VStack(alignment: .leading, spacing: 10) {
                    if let shift = store.cpcPayload?.patternShift, shift.hasShift {
                        HStack(alignment: .top, spacing: 8) {
                            Image(systemName: "exclamationmark.bubble.fill")
                                .font(.system(size: 14))
                                .foregroundStyle(WxGlassTheme.waitingText)
                            VStack(alignment: .leading, spacing: 4) {
                                HStack {
                                    Text("Regime Shift")
                                        .font(.system(size: 12, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.waitingText)
                                    Spacer()
                                    Button {
                                        store.selectedDeskTab = .outlooks
                                    } label: {
                                        HStack(spacing: 3) {
                                            Text("Outlooks")
                                            Image(systemName: "arrow.right")
                                        }
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.cyan)
                                        .padding(.horizontal, 9)
                                        .frame(minHeight: 24)
                                        .background(WxGlassTheme.activityFill, in: Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                                Text(shift.summary)
                                    .font(.system(size: 12))
                                    .foregroundStyle(WxGlassTheme.textPrimary)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                    }

                    if hasShift && hasChase {
                        Divider().overlay(WxGlassTheme.surfaceDivider)
                    }

                    if let chase = store.chasePayload, chase.totalClusters > 0 {
                        HStack(alignment: .top, spacing: 8) {
                            Image(systemName: "bolt.shield.fill")
                                .font(.system(size: 14))
                                .foregroundStyle(WxGlassTheme.waitingText)
                            VStack(alignment: .leading, spacing: 4) {
                                HStack {
                                    Text("Storm Chase · \(chase.totalClusters) Active Clusters")
                                        .font(.system(size: 12, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.waitingText)
                                    Spacer()
                                    Button {
                                        store.selectedDeskTab = .chase
                                    } label: {
                                        HStack(spacing: 3) {
                                            Text("Open Chase")
                                            Image(systemName: "arrow.right")
                                        }
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(WxGlassTheme.cyan)
                                        .padding(.horizontal, 9)
                                        .frame(minHeight: 24)
                                        .background(WxGlassTheme.activityFill, in: Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                                if let top = chase.clusters.first {
                                    Text("Top: \(top.name) (\(top.totalAlerts) warnings, score \(top.score))")
                                        .font(.system(size: 11.5))
                                        .foregroundStyle(WxGlassTheme.textSecondary)
                                        .lineLimit(1)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var ephemerisCard: some View {
        if let astro = store.payload?.conditions?.astronomy ?? store.payload?.astronomy {
            EphemerisCardView(astronomy: astro)
        }
    }

    @ViewBuilder
    private var airQualityCard: some View {
        if let aq = store.payload?.conditions?.airQuality ?? store.payload?.airQuality {
            AirQualityCardView(airQuality: aq)
        }
    }

    @ViewBuilder
    private var nowcastCard: some View {
        if let nc = store.nowcastPayload?.nowcast ?? store.payload?.conditions?.nowcast ?? store.payload?.nowcast {
            NowcastCardView(nowcast: nc)
        } else if let err = store.nowcastErrorMessage {
            WxGlassCard(title: "Next 6 Hours", tag: nil, accent: WxGlassTheme.conditionRed) {
                HStack(alignment: .center, spacing: 10) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(WxGlassTheme.conditionRed)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Couldn't load precipitation nowcast.")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(WxGlassTheme.textPrimary)
                        Text(err)
                            .font(.system(size: 11.5))
                            .foregroundStyle(WxGlassTheme.textSecondary)
                    }
                    Spacer()
                    Button("Retry") {
                        Task { await store.refreshNowcast() }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .frame(minHeight: 28)
                    .font(.system(size: 11, weight: .semibold))
                }
            }
        }
    }
}
